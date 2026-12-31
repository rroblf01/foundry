# syntax=docker/dockerfile:1
# A public demo of examples/blog that goes back to its initial state.
# Build from the repository root: docker build -f deploy/demo/Dockerfile .
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY . .
RUN cd examples/blog && \
    CGO_ENABLED=0 go build -trimpath -tags production -ldflags="-s -w" -o /out/blog . && \
    mkdir -p /out/app && \
    find . -type d -name templates -exec sh -c 'mkdir -p "/out/app/$1" && cp -R "$1/." "/out/app/$1/"' _ {} \; && \
    FOUNDRY_STATIC_ROOT=/out/app/staticfiles /out/blog collectstatic

FROM alpine:3.20
RUN addgroup -S -g 65532 foundry && adduser -S -u 65532 -G foundry foundry && \
    mkdir /data && chown foundry:foundry /data
COPY --from=build /out/blog /usr/local/bin/blog
COPY --from=build /out/app/ /app/
COPY --chmod=755 deploy/demo/run.sh /usr/local/bin/run-demo
WORKDIR /app
USER foundry
EXPOSE 8080
CMD ["/usr/local/bin/run-demo"]
