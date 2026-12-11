# syntax=docker/dockerfile:1

# No BuildKit cache mounts: Railway refuses a cache mount without its own
# id format (s/<service id>-<path>). The modules live in the base layer,
# cached by go.mod and go.sum.

# Base: Go toolchain and module cache, shared by every stage.
FROM golang:1.27.5-alpine3.24@sha256:b06f2e2c1335c73a9a528db388690cf5190e2d93d1352bfe962ddd2cfc21b968 AS base
WORKDIR /src
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
COPY go.mod go.sum ./
RUN go mod download

# Dev: hot reload with air; the source is bind-mounted by docker compose.
FROM base AS dev
RUN go install github.com/air-verse/air@v1.67.4
EXPOSE 8080 9464
CMD ["air", "-c", ".air.toml"]

# Build: static, stripped binary with the version stamped in.
FROM base AS build
ARG VERSION=dev
COPY . .
RUN go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/api ./cmd/api

# Runtime: distroless, no shell, non-root.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5 AS runtime
COPY --from=build /out/api /api
USER nonroot:nonroot
EXPOSE 8080 9464
HEALTHCHECK --interval=15s --timeout=3s --start-period=20s --retries=3 CMD ["/api", "healthcheck"]
ENTRYPOINT ["/api"]
