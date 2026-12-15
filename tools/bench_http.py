#!/usr/bin/env python3
"""Measure HTTP throughput and server RSS for a running Foundry server.

Uses wrk for the load generator and /proc/<pid>/status for RSS sampling.
Start the server first, run one endpoint against a freshly started process so
the idle baseline is meaningful. Pass --json to save all measurements.

Example:
  python3 tools/bench_http.py --base-url http://127.0.0.1:18080 \
      --path /blog/ --pid 12345 --threads 4 --connections 100 --duration 10
"""
import argparse
import json
import re
import shutil
import statistics
import subprocess
import sys
import threading
import time
import urllib.request


def read_rss_kb(pid):
    try:
        with open(f"/proc/{pid}/status", encoding="utf-8") as handle:
            for line in handle:
                if line.startswith("VmRSS:"):
                    return int(line.split()[1])
    except OSError:
        pass
    output = subprocess.check_output(["ps", "-o", "rss=", "-p", str(pid)], text=True).strip()
    if not output:
        raise RuntimeError(f"cannot read RSS for pid {pid}")
    return int(output)


def unit_ms(value, unit):
    value = float(value)
    if unit == "us":
        return value / 1000.0
    if unit == "ms":
        return value
    if unit == "s":
        return value * 1000.0
    return value


def parse_latency_line(output, key):
    # Example: "Latency    12.34ms   1.23ms  45.67ms   80.00%"
    match = re.search(rf"{re.escape(key)}\s+([\d.]+)(us|ms|s)\s+([\d.]+)(us|ms|s)\s+([\d.]+)(us|ms|s)", output)
    if not match:
        return 0.0, 0.0
    return unit_ms(match.group(1), match.group(2)), unit_ms(match.group(5), match.group(6))


def parse_percentile(output, percentile):
    match = re.search(rf"{percentile}%\s+([\d.]+)(us|ms|s)", output)
    if not match:
        return 0.0
    return unit_ms(match.group(1), match.group(2))


def sample_rss(pid, stop, interval, samples):
    while not stop.is_set():
        try:
            samples.append(read_rss_kb(pid))
        except RuntimeError:
            pass
        time.sleep(interval)


def http_warmup(url):
    with urllib.request.urlopen(url, timeout=5) as response:
        response.read()


def run_wrk(wrk, url, threads, connections, duration):
    command = [wrk, "-t", str(threads), "-c", str(connections), "-d", f"{duration}s", "--latency", url]
    result = subprocess.run(command, capture_output=True, text=True, check=False)
    output = result.stdout + result.stderr
    if result.returncode != 0:
        raise RuntimeError(f"wrk failed ({result.returncode}):\n{output}")
    requests = re.search(r"Requests/sec:\s+([\d.]+)", output)
    transfer = re.search(r"Transfer/sec:\s+([\d.]+)(\w+)", output)
    if not requests:
        raise RuntimeError(f"could not parse wrk output:\n{output}")
    latency_avg, latency_max = parse_latency_line(output, "Latency")
    req_avg, _ = parse_latency_line(output, "Req/Sec")
    return {
        "requests_per_sec": float(requests.group(1)),
        "latency_avg_ms": latency_avg,
        "latency_p50_ms": parse_percentile(output, "50"),
        "latency_p99_ms": parse_percentile(output, "99"),
        "latency_max_ms": latency_max,
        "req_per_sec_avg": req_avg,
        "transfer_per_sec": (transfer.group(1) + transfer.group(2)) if transfer else "",
        "wrk_output": output,
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--base-url", default="http://127.0.0.1:8000")
    parser.add_argument("--path", action="append", default=None, help="path to benchmark; repeatable")
    parser.add_argument("--pid", type=int, default=0, help="server PID for RSS sampling")
    parser.add_argument("--threads", type=int, default=4)
    parser.add_argument("--connections", type=int, default=100)
    parser.add_argument("--duration", type=int, default=10)
    parser.add_argument("--settle", type=float, default=1.0)
    parser.add_argument("--sample-interval", type=float, default=0.02)
    parser.add_argument("--json", default="", help="write results as JSON to this path")
    args = parser.parse_args()

    wrk = shutil.which("wrk")
    if not wrk:
        print("error: wrk is required (install wrk or use the documented Python fallback)", file=sys.stderr)
        return 2
    paths = args.path or ["/healthz"]
    if args.pid <= 0:
        print("error: --pid is required to measure RSS", file=sys.stderr)
        return 2
    if args.duration <= 0 or args.connections <= 0 or args.threads <= 0:
        print("error: duration, connections and threads must be positive", file=sys.stderr)
        return 2

    base = args.base_url.rstrip("/")
    results = []
    for path in paths:
        url = base + path
        http_warmup(url)
        time.sleep(args.settle)
        idle_samples = [read_rss_kb(args.pid) for _ in range(7)]
        idle_rss_kb = int(statistics.median(idle_samples))

        stop = threading.Event()
        samples = []
        sampler = threading.Thread(target=sample_rss, args=(args.pid, stop, args.sample_interval, samples), daemon=True)
        sampler.start()
        started = time.time()
        metrics = run_wrk(wrk, url, args.threads, args.connections, args.duration)
        elapsed = time.time() - started
        stop.set()
        sampler.join(timeout=2)
        load_samples = samples or [read_rss_kb(args.pid)]
        result = {
            "path": path,
            "url": url,
            "threads": args.threads,
            "connections": args.connections,
            "duration_seconds": args.duration,
            "elapsed_seconds": round(elapsed, 3),
            "requests_per_sec": round(metrics["requests_per_sec"], 2),
            "latency_avg_ms": round(metrics["latency_avg_ms"], 3),
            "latency_p50_ms": round(metrics["latency_p50_ms"], 3),
            "latency_p99_ms": round(metrics["latency_p99_ms"], 3),
            "latency_max_ms": round(metrics["latency_max_ms"], 3),
            "transfer_per_sec": metrics["transfer_per_sec"],
            "rss_idle_kb": idle_rss_kb,
            "rss_load_avg_kb": int(statistics.mean(load_samples)),
            "rss_load_peak_kb": max(load_samples),
            "rss_samples": len(load_samples),
        }
        results.append(result)
        print(f"{path}: {result['requests_per_sec']:.2f} req/s, "
              f"latencia media {result['latency_avg_ms']:.2f} ms, p99 {result['latency_p99_ms']:.2f} ms, "
              f"RSS idle {result['rss_idle_kb']/1024:.1f} MiB, "
              f"RSS carga media {result['rss_load_avg_kb']/1024:.1f} MiB, "
              f"pico {result['rss_load_peak_kb']/1024:.1f} MiB")

    if args.json:
        with open(args.json, "w", encoding="utf-8") as handle:
            json.dump(results, handle, indent=2, ensure_ascii=False)
            handle.write("\n")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
