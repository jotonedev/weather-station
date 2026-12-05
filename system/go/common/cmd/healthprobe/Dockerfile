# syntax=docker/dockerfile:1
# Build context: system root (run from ./system)
# Usage:
#   docker build -f go/common/cmd/healthprobe/Dockerfile -t weather-station/healthprobe .

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build-stage

ARG TARGETOS=linux
ARG TARGETARCH

ENV GOWORK=off

WORKDIR /workspace
COPY go/common/go.mod go/common/go.sum ./go/common/
COPY proto/gen/go/go.mod proto/gen/go/go.sum ./proto/gen/go/

RUN --mount=type=cache,target=/go/pkg/mod \
    (cd proto/gen/go && go mod download) && \
    (cd go/common && go mod download)

COPY go/common/ ./go/common/
COPY proto/gen/go/ ./proto/gen/go/

WORKDIR /workspace/go/common
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build \
    -trimpath \
    -ldflags="-s -w" \
    -o /grpc-health-probe \
    ./cmd/healthprobe

FROM scratch AS release-stage

COPY --from=build-stage /grpc-health-probe /grpc-health-probe

USER 65532:65532

ENTRYPOINT ["/grpc-health-probe"]
