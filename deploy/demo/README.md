# Public demo

`examples/blog` with an admin visitors can try: user `demo`, password `demo`. The
user can only manage posts, and the database starts again every hour.

```sh
docker build -f deploy/demo/Dockerfile -t foundry-demo .
docker run -p 8080:8080 -e FOUNDRY_ALLOWED_HOSTS=demo.example.com foundry-demo
```

Publish it behind a service that provides TLS. Variables:

| Variable | Meaning | Default |
| --- | --- | --- |
| `FOUNDRY_ALLOWED_HOSTS` | Host names served, comma separated. | `localhost,127.0.0.1` |
| `RESET_SECONDS` | How often the data starts again. | `3600` |
| `PORT` | Port to listen on. | `8080` |

What visitors write is public until the next reset: choose a short interval, or
remove the demo if it is abused.
