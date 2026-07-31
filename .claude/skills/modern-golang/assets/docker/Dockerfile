# Production image: build a static binary, run it in distroless.
# The final stage has no shell, no package manager, no source — a few MB and
# very little attack surface.

# ---------- build ----------
FROM golang:1.25-alpine AS build
WORKDIR /src

# Cached layer: dependencies change far less often than code.
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY . .

ARG VERSION=dev
ARG COMMIT=unknown

# CGO_ENABLED=0 is what makes the binary runnable in a static image at all.
# -trimpath keeps build paths out of the binary, so builds are reproducible.
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=linux go build \
      -trimpath \
      -ldflags="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT}" \
      -o /out/api ./cmd/api

# ---------- runtime ----------
FROM gcr.io/distroless/static-debian12:nonroot AS runtime

COPY --from=build /out/api /api

USER nonroot:nonroot
EXPOSE 8080

ENV APP_MODE=production \
    HTTP_ADDR=:8080 \
    LOG_LEVEL=info

# No shell in distroless, so the binary probes itself. cmd/api MUST implement
# the flag: without it the binary treats the argument as unknown, starts a
# second server, fails to bind, and every replica reports unhealthy — which
# silently stops anything that waits on service_healthy.
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s \
  CMD ["/api", "-healthcheck"]

ENTRYPOINT ["/api"]
