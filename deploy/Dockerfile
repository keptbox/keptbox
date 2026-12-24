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

FROM alpine:3.22
# ffmpeg and poppler make pictures of videos and PDFs (ADR 0038), python3 with OpenCV finds faces (ADR 0039);
# the server works without them. Here they are Alpine's, so the server fetches none of its own (K1717: those
# are for glibc). PostgreSQL 17 is there for the setup's "KeptBox sets it up" (ADR 0048): one major
# version, named, so that a new image never meets a database it cannot read.
RUN apk add --no-cache ca-certificates tzdata su-exec ffmpeg poppler-utils python3 py3-opencv py3-numpy postgresql17 \
 && adduser -D -H -u 1000 kept \
 && mkdir /data && chown kept:kept /data
COPY --from=server /out/kept /usr/local/lib/keptbox/kept
# `kept` starts as root only to see who owns /data, then runs as that user (deploy/entrypoint.sh).
COPY deploy/entrypoint.sh /usr/local/bin/kept
# /data to start with; with the host's disks mounted under /mnt or /media (compose.yml), the setup asks
# which one the data goes on (KEPT_ASK_DISK).
ENV KEPT_DATA_DIR=/data KEPT_ASK_DISK=true KEPT_LISTEN=:8080 KEPT_HELPERS=off
VOLUME /data
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s CMD wget -qO- http://127.0.0.1:8080/api/v1/health || exit 1
ENTRYPOINT ["kept"]
CMD ["serve"]
