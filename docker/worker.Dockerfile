FROM --platform=$BUILDPLATFORM golang:1.27.4-bookworm AS build
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/tgbot .

FROM python:3.13-slim-bookworm AS runtime
ENV APP_MODE=worker \
    APP_ENV=production \
    APP_DEBUG=false \
    PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    PYTHON_DOTENV_DISABLED=1 \
    TZ=UTC
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates ffmpeg tzdata \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --system --gid 10001 tgbot \
    && useradd --system --uid 10001 --gid tgbot --home-dir /app --no-create-home tgbot \
    && mkdir -p /app/backend /app/src /app/processing /data/staging \
    && chown -R tgbot:tgbot /app /data
WORKDIR /app
COPY requirements-worker.txt /app/requirements-worker.txt
RUN pip install --no-cache-dir --disable-pip-version-check -r /app/requirements-worker.txt
COPY --chown=tgbot:tgbot src/ /app/src/
COPY --chown=tgbot:tgbot processing/ /app/processing/
COPY --from=build --chown=tgbot:tgbot /out/tgbot /app/backend/server
COPY --from=build --chown=tgbot:tgbot /src/backend/go.mod /app/backend/go.mod
WORKDIR /app/backend
USER 10001:10001
ENTRYPOINT ["/app/backend/server"]
CMD ["queue:work", "--queue=media", "--concurrency=1", "--sleep=3"]
