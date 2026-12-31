# syntax=docker/dockerfile:1
# Build from the repository root:  docker build -f deploy/Dockerfile .

# The web app and the program are made on the machine's own processor, whichever the image is for; only the
# last stage is the other one's.
FROM --platform=$BUILDPLATFORM node:26-alpine AS web
WORKDIR /src/web
RUN npm install -g pnpm@12
COPY web/package.json web/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN mkdir -p ../server/internal/web/dist && pnpm build

FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS server
WORKDIR /src/server
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
COPY --from=web /src/server/internal/web/dist/ ./internal/web/dist/
ARG VERSION=dev
ARG COMMIT=unknown
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
      -ldflags "-s -w -X github.com/keptbox/keptbox/server/internal/version.Version=${VERSION} -X github.com/keptbox/keptbox/server/internal/version.Commit=${COMMIT}" \
      -o /out/kept ./cmd/kept

# rclone takes backups to cloud services (ADR 0124). Its own release, by its sum, and not Alpine's: that one stays at an old
# version. `make audit` says when there is a newer one; the sums are in the release's SHA256SUMS, which is signed.
FROM --platform=$BUILDPLATFORM alpine:3.22 AS rclone
ARG TARGETARCH
ARG RCLONE_VERSION=1.76.1
RUN case "$TARGETARCH" in \
      amd64) sum=76e009a1d5d9325eeec3f9e0f6140c48f7b06a8cc66cec4d8ce8f1024ffa6c31 ;; \
      arm64) sum=3eef4b7ed3f71f9d8c37ab63939caafb35f61441819bb91c53b4ce5c1181c698 ;; \
      *) echo "no rclone for $TARGETARCH" >&2; exit 1 ;; \
    esac \
 && wget -qO /rclone.zip "https://github.com/rclone/rclone/releases/download/v$RCLONE_VERSION/rclone-v$RCLONE_VERSION-linux-$TARGETARCH.zip" \
 && echo "$sum  /rclone.zip" | sha256sum -c - \
 && unzip -p /rclone.zip "*/rclone" > /rclone && chmod 755 /rclone

FROM alpine:3.22
# ffmpeg and poppler make pictures of videos and PDFs (ADR 0038), python3 with OpenCV finds faces (ADR 0039);
# the server works without them. Here they are Alpine's, so the server fetches none of its own (K1717: those
# are for glibc). PostgreSQL 17 is there for the setup's "KeptBox sets it up" (ADR 0048): one major
# version, named, so that a new image never meets a database it cannot read.
# The base image comes out less often than Alpine's own corrections: `upgrade` takes those that are there by now.
RUN apk upgrade --no-cache \
 && apk add --no-cache ca-certificates tzdata su-exec ffmpeg poppler-utils python3 py3-opencv py3-numpy postgresql17 \
 && adduser -D -H -u 1000 kept \
 && mkdir /data /var/lib/keptbox && chown kept:kept /data && chmod 1777 /var/lib/keptbox
COPY --from=server /out/kept /usr/local/lib/keptbox/kept
COPY --from=rclone /rclone /usr/bin/rclone
# `kept` starts as root only to see who owns /data, then runs as that user (deploy/entrypoint.sh).
COPY deploy/entrypoint.sh /usr/local/bin/kept
# `rclone` is found here first: as the same user, with its settings beside the data (deploy/rclone.sh).
COPY deploy/rclone.sh /usr/local/bin/rclone
# /data to start with; with the host's disks mounted under /mnt or /media (compose.yml), the setup asks
# which one the data goes on (KEPT_ASK_DISK).
# KEPT_DATA_SEEN is not among the data: started while the disk behind /data is not mounted, the container does not begin a new server in the
# empty folder Docker makes for it (ADR 0132). In a volume of its own, which docker compose hands on when it makes the container anew for an update.
ENV KEPT_DATA_DIR=/data KEPT_ASK_DISK=true KEPT_LISTEN=:8080 KEPT_HELPERS=off KEPT_DATA_SEEN=/var/lib/keptbox/data-seen
VOLUME ["/data", "/var/lib/keptbox"]
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s CMD wget -qO- http://127.0.0.1:8080/api/v1/health || exit 1
ENTRYPOINT ["kept"]
CMD ["serve"]
