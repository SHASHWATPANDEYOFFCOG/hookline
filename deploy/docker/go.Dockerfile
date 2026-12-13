# syntax=docker/dockerfile:1.7
# One image per binary: docker build --build-arg BIN=api -f deploy/docker/go.Dockerfile .
# The compile stage runs on the build host's platform and cross-compiles (CGO is off), so a
# multi-arch build never runs the Go toolchain under emulation.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
ARG BIN=api
ARG TARGETOS TARGETARCH
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/app ./cmd/${BIN}

# Debian 13: the Debian 12 distroless images are no longer rebuilt.
FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /out/app /app
USER nonroot:nonroot
ENTRYPOINT ["/app"]
