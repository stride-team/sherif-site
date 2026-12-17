# Stride Hosting image: the Astro site (web/) is built into static files and
# served by the Go server (server/) from a distroless image on port 3000.
#
#   docker build -t sherif .
#   docker run --rm -p 3000:3000 sherif

# Used at build time (canonical URLs, sitemap.xml) and at run time by the server.
ARG PUBLIC_SITE_URL=https://sherif.stride.kg

# --- 1. Static site ----------------------------------------------------------
# Debian (glibc) instead of Alpine (musl): glibc is the primary target of the
# prebuilt native binaries the build needs (sharp/libvips, rolldown,
# lightningcss, the Astro compiler).
#
# web/package-lock.json was generated on Windows, but it does list the Linux
# packages (@img/sharp-linux-x64, @img/sharp-libvips-linux-x64, the arm64 and
# musl variants too), so `npm ci` installs them here. If a regenerated lockfile
# ever drops them (npm/cli#4828), the guard after `npm ci` installs sharp for
# this platform at the exact locked version instead of failing later inside
# `astro build`. It passes no --os/--cpu: inside the container npm already
# targets the container's own platform, which keeps arm64 builds working too.
FROM node:22-bookworm-slim AS web
ARG PUBLIC_SITE_URL
ENV PUBLIC_SITE_URL=${PUBLIC_SITE_URL} \
    ASTRO_TELEMETRY_DISABLED=1
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund \
 && if [ -d node_modules/sharp ] && ! node -e "require('sharp')" 2>/dev/null; then \
      v="$(node -p "require('./package-lock.json').packages['node_modules/sharp'].version")"; \
      echo "sharp has no binary for this platform, installing sharp@$v"; \
      npm install --no-save --no-audit --no-fund --include=optional "sharp@$v"; \
      node -e "require('sharp')"; \
    fi
COPY web/ ./
RUN npm run build

# --- 2. Go server ------------------------------------------------------------
FROM golang:1.27-alpine AS server
ENV CGO_ENABLED=0
WORKDIR /src
# Module files first so the download layer is cached until dependencies change.
# The go.sum* glob keeps the build working while the module has no dependencies.
COPY server/go.mod server/go.sum* ./
RUN go mod download
COPY server/ ./
RUN go build -trimpath -ldflags="-s -w" -o /out/sherif .

# --- 3. Runtime --------------------------------------------------------------
# No shell or package manager. Includes CA certificates (Telegram API) and tzdata.
FROM gcr.io/distroless/static-debian12:nonroot
ARG PUBLIC_SITE_URL
WORKDIR /app
COPY --from=server /out/sherif /app/sherif
COPY --from=web /web/dist/ /app/dist/
ENV PORT=3000 \
    STATIC_DIR=/app/dist \
    PREVIEW_MODE=true \
    PUBLIC_SITE_URL=${PUBLIC_SITE_URL}
EXPOSE 3000
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD ["/app/sherif", "-healthcheck"]
# The image's "nonroot" user, written as a number (like arkapro's USER 101:101)
# so that platforms enforcing runAsNonRoot can verify it.
USER 65532:65532
ENTRYPOINT ["/app/sherif"]
