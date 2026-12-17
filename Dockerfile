# SeeAlso as one container: the server, the built web app and git.
# Postgres, and optionally an S3 store and Kroki, run beside it; see
# deploy/docker-compose.yml.
#
#   docker build -t seealso .

# ---- the web app ----------------------------------------------------------------
FROM node:22-alpine AS web
WORKDIR /src/web
# The browser test tool is a development dependency; its browsers are not needed to build.
ENV PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-fund --no-audit
COPY web/ ./
RUN npm run build

# ---- the server ---------------------------------------------------------------------
FROM golang:1.26-alpine AS server
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /seealso ./cmd/seealso

# ---- what runs ----------------------------------------------------------------------
FROM alpine:3.22
# git does the version control (2.38 or newer is needed); the server drives it.
# git-daemon holds git-http-backend, which serves clones and pushes.
RUN apk add --no-cache git git-daemon ca-certificates tzdata \
 && adduser -D -H -u 10001 seealso \
 && mkdir /data && chown seealso /data
COPY --from=server /seealso /usr/local/bin/seealso
COPY --from=web /src/web/dist /app/web
ENV SEEALSO_ADDR=0.0.0.0:7480 \
    SEEALSO_DATA_DIR=/data \
    SEEALSO_WEB_DIR=/app/web
USER seealso
VOLUME /data
EXPOSE 7480
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s CMD wget -qO- http://127.0.0.1:7480/api/health >/dev/null || exit 1
ENTRYPOINT ["/usr/local/bin/seealso"]
