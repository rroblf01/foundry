# syntax=docker/dockerfile:1

ARG GO_VERSION=1.27
FROM golang:${GO_VERSION}-alpine AS build
WORKDIR /src
ARG APP=examples/blog
COPY . .
RUN cd "/src/${APP}" && \
    CGO_ENABLED=0 go build -trimpath -tags production -ldflags="-s -w" -o /out/foundry . && \
    mkdir -p /out/runtime && \
    find . -type d \( -name templates -o -name static \) -print0 | \
      while IFS= read -r -d "" dir; do \
        mkdir -p "/out/runtime/${dir}" && cp -R "${dir}/." "/out/runtime/${dir}/"; \
      done

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata && \
    addgroup -S -g 65532 foundry && \
    adduser -S -u 65532 -G foundry foundry
COPY --from=build /out/foundry /usr/local/bin/foundry
COPY --from=build /out/runtime/ /app/
WORKDIR /app
RUN chown -R foundry:foundry /app
USER foundry
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/foundry"]
CMD ["serve", "--addr", ":8080"]
