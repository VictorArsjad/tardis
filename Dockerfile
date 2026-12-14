# tardis container image (PRD A3, A8): a static, CGO_ENABLED=0 binary on
# gcr.io/distroless/static-debian12 (CA certificates included, no shell), so
# it can run as a `kubectl debug` ephemeral container sharing a Redis pod's
# network namespace. Once docs/followup/release.yml is installed as
# .github/workflows/release.yml, it publishes the image multi-arch to ghcr.io.
#
# VERSION is injected at build time WITHOUT the leading v: release.yml strips
# it from the v* tag (${GITHUB_REF_NAME#v}), and version.Text re-adds the v in
# `tardis --version` output via internal/version.Version.

FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS builder

ARG VERSION=dev
ARG TARGETOS
ARG TARGETARCH

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .

RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build \
      -trimpath \
      -ldflags="-s -w -X github.com/VictorArsjad/tardis/internal/version.Version=${VERSION}" \
      -o /tardis .

FROM gcr.io/distroless/static-debian12
COPY --from=builder /tardis /tardis
USER nonroot:nonroot
ENTRYPOINT ["/tardis"]
