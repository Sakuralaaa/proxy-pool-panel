# syntax=docker/dockerfile:1
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/proxy-pool-panel . \
 && mkdir -p /out/data

FROM gcr.io/distroless/static-debian12:nonroot
LABEL org.opencontainers.image.source="https://github.com/Sakuralaaa/proxy-pool-panel" \
      org.opencontainers.image.description="公开 SOCKS5 代理池：收集、检测、筛选与订阅面板" \
      org.opencontainers.image.licenses="MIT"
COPY --from=build /out/proxy-pool-panel /usr/local/bin/proxy-pool-panel
COPY --from=build --chown=65532:65532 /out/data /data
ENV DATA_DIR=/data PORT=8080
VOLUME ["/data"]
EXPOSE 8080
USER 65532:65532
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 CMD ["/usr/local/bin/proxy-pool-panel", "-healthcheck"]
ENTRYPOINT ["/usr/local/bin/proxy-pool-panel"]
