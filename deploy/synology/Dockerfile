# syntax=docker/dockerfile:1
# Same image as deploy/docker/Dockerfile.levelrail-agent, but cross-compiled, so
# an Arm laptop can build for an amd64 NAS without emulating the compiler.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
ARG VERSION=dev
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
COPY kit/go.mod ./kit/
COPY coreapi/go.mod ./coreapi/
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
    -ldflags "-s -w -X github.com/glincker/levelrail/internal/version.Version=${VERSION}" \
    -o /levelrail-agent ./cmd/levelrail-agent
RUN mkdir -p /data/levelrail-agent

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /levelrail-agent /levelrail-agent
COPY --from=build /data/levelrail-agent /var/lib/levelrail-agent
COPY --from=build /src/brand.yaml /brand.yaml
# Root on purpose: the agent drives /var/run/docker.sock.
USER 0:0
WORKDIR /
ENTRYPOINT ["/levelrail-agent"]
