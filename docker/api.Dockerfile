FROM --platform=$BUILDPLATFORM golang:1.27.4-bookworm AS build
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/tgbot .

FROM debian:bookworm-slim AS runtime
ENV APP_MODE=api \
    APP_ENV=production \
    APP_DEBUG=false \
    SERVER_HOST=0.0.0.0 \
    SERVER_PORT=8080 \
    TZ=UTC
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl tzdata \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --system --gid 10001 tgbot \
    && useradd --system --uid 10001 --gid tgbot --home-dir /app --no-create-home tgbot \
    && mkdir -p /app/backend/storage/logs \
    && chown -R tgbot:tgbot /app
WORKDIR /app/backend
COPY --from=build --chown=tgbot:tgbot /out/tgbot /usr/local/bin/tgbot
COPY --from=build --chown=tgbot:tgbot /src/backend/go.mod ./go.mod
USER 10001:10001
EXPOSE 8080
HEALTHCHECK --interval=20s --timeout=3s --start-period=20s --retries=3 \
  CMD curl --fail --silent --max-time 2 http://127.0.0.1:8080/up >/dev/null || exit 1
ENTRYPOINT ["/usr/local/bin/tgbot"]
