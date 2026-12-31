#!/usr/bin/env python3
"""Compare Foundry and Django serving the same blog. Needs Docker and wrk.

Both serve 20 posts from SQLite with the same templates and middleware, in
containers limited to the same CPUs, one at a time. Run it from anywhere:

    python3 tools/bench_django/run.py [--cpus 2] [--duration 10] [--json FILE]

Django runs under gunicorn with 2*CPUs+1 threaded workers, the Foundry binary
is built with the production tag. Django and gunicorn are installed in the
benchmark image only.
"""
import argparse
import json
import re
import shutil
import subprocess
import sys
import tempfile
import threading
import time
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
HERE = Path(__file__).resolve().parent
PATHS = ["/healthz", "/blog/"]
PORT = 18780
POSTS = 20


def run(*command, **kwargs):
    done = subprocess.run(command, capture_output=True, text=True, **kwargs)
    if done.returncode != 0:
        raise RuntimeError(f"{' '.join(command)} failed:\n{done.stdout}{done.stderr}")
    return done.stdout


def fixture():
    body = "Foundry and Django render this paragraph of a sample post. " * 4
    return [
        {"model": "blog.post", "pk": i, "fields": {
            "title": f"Post number {i}", "slug": f"post-{i}", "body": body,
            "published": True, "created": f"2026-01-{i:02d}T12:00:00Z",
        }}
        for i in range(1, POSTS + 1)
    ]


def memory_mb(container):
    text = run("docker", "stats", "--no-stream", "--format", "{{.MemUsage}}", container)
    value, unit = re.match(r"([\d.]+)(\w+)", text).groups()
    return float(value) * {"KiB": 1 / 1024, "MiB": 1, "GiB": 1024}[unit]


def get(url):
    with urllib.request.urlopen(url, timeout=5) as response:
        return response.read()


def wait(url):
    for _ in range(100):
        try:
            return get(url)
        except OSError:
            time.sleep(0.2)
    raise RuntimeError(f"no answer from {url}")


def latency_ms(output, percentile):
    value, unit = re.search(rf"\s{percentile}%\s+([\d.]+)(us|ms|s)", output).groups()
    return float(value) * {"us": 0.001, "ms": 1, "s": 1000}[unit]


def measure(image, setup, serve, args):
    results = {}
    with tempfile.TemporaryDirectory() as data:
        Path(data, "posts.json").write_text(json.dumps(fixture()))
        base = ["docker", "run", "--rm", "-v", f"{data}:/data", "-e", "HOME=/tmp"]
        for command in setup:
            run(*base, image, *command)
        for path in PATHS:
            name = f"foundry-bench-{int(time.time() * 1000)}"
            run(*base, "-d", "--name", name, "--network", "host", f"--cpus={args.cpus}", image, *serve)
            try:
                url = f"http://127.0.0.1:{PORT}{path}"
                size = len(wait(url))
                time.sleep(1)
                idle = memory_mb(name)
                samples, done = [], threading.Event()

                def sample():
                    while not done.is_set():
                        samples.append(memory_mb(name))

                sampler = threading.Thread(target=sample)
                sampler.start()
                output = run("wrk", f"-t{args.threads}", f"-c{args.connections}",
                             f"-d{args.duration}s", "--latency", url)
                done.set()
                sampler.join()
                if "Non-2xx" in output:
                    raise RuntimeError(output)
                results[path] = {
                    "requests_per_sec": float(re.search(r"Requests/sec:\s+([\d.]+)", output)[1]),
                    "p50_ms": latency_ms(output, 50),
                    "p99_ms": latency_ms(output, 99),
                    "idle_mb": round(idle, 1),
                    "peak_mb": round(max(samples, default=idle), 1),
                    "response_bytes": size,
                }
            finally:
                subprocess.run(["docker", "rm", "-f", name], capture_output=True, check=False)
    return results


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--cpus", type=int, default=2)
    parser.add_argument("--threads", type=int, default=2)
    parser.add_argument("--connections", type=int, default=50)
    parser.add_argument("--duration", type=int, default=10)
    parser.add_argument("--json", default="")
    args = parser.parse_args()
    for tool in ("docker", "wrk"):
        if not shutil.which(tool):
            print(f"error: {tool} is required", file=sys.stderr)
            return 2
    for name in ("foundry", "django"):
        run("docker", "build", "-q", "-f", str(HERE / f"Dockerfile.{name}"), "-t", f"foundry-bench-{name}", str(ROOT))
    listen = f"127.0.0.1:{PORT}"
    report = {
        "settings": {"cpus": args.cpus, "connections": args.connections, "duration_s": args.duration},
        "django_version": run("docker", "run", "--rm", "foundry-bench-django", "django-admin", "--version").strip(),
        "foundry": measure("foundry-bench-foundry",
                           [["blog", "migrate"], ["blog", "loaddata", "/data/posts.json"]],
                           ["blog", "serve", "--addr", listen], args),
        "django": measure("foundry-bench-django",
                          [["django-admin", "migrate"], ["django-admin", "loaddata", "/data/posts.json"]],
                          ["gunicorn", "--bind", listen, "--worker-class", "gthread",
                           "--workers", str(2 * args.cpus + 1), "--threads", "4",
                           "django.core.wsgi:get_wsgi_application()"], args),
    }
    print(f"Django {report['django_version']}, {args.cpus} CPUs, {args.connections} connections")
    print(f"{'':10}{'path':10}{'req/s':>10}{'p50 ms':>9}{'p99 ms':>9}{'idle MiB':>10}{'peak MiB':>10}{'bytes':>8}")
    for name in ("foundry", "django"):
        for path, r in report[name].items():
            print(f"{name:10}{path:10}{r['requests_per_sec']:>10.0f}{r['p50_ms']:>9.2f}{r['p99_ms']:>9.2f}"
                  f"{r['idle_mb']:>10.1f}{r['peak_mb']:>10.1f}{r['response_bytes']:>8}")
    if args.json:
        Path(args.json).write_text(json.dumps(report, indent=2) + "\n")
    return 0


if __name__ == "__main__":
    sys.exit(main())
