# syntax=docker/dockerfile:1@sha256:572cebbc2b15e6f84c077742952674889cb63cd5e9b80abdffcbe587b6f19183
# penciled container image: one static binary on distroless, run as a
# non-root user, with the data folder at /data.
#
#   docker build -t penciled .
#   docker run -d -p 3003:3003 -v penciled-data:/data penciled
#
# Then open http://localhost:3003/admin to finish setup. See docs/install.md.

# Build on the host's platform and cross-compile for the target: no CGO, so
# one command builds every platform.
FROM --platform=$BUILDPLATFORM golang:1.27@sha256:6c84d962396dfb090cedb41e7ec9e9f979888641bb159a317a2bcb11c4f99bd5 AS build
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/penciled ./cmd/penciled \
 && mkdir -p /out/data

# distroless/static has CA certificates (for Google, ICS feeds and SMTP over
# TLS) and no shell. Time zones are embedded in the binary (time/tzdata), so
# the image needs no zoneinfo of its own.
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=build /out/penciled /penciled
COPY --from=build /src/LICENSE /src/THIRD_PARTY_NOTICES.md /licenses/
# An empty /data owned by the non-root user, so a new named volume starts
# out writable.
COPY --from=build --chown=65532:65532 /out/data /data
USER 65532:65532
ENV PENCILED_DATA=/data \
    PENCILED_ADDR=0.0.0.0:3003
VOLUME ["/data"]
EXPOSE 3003
# No shell in the image: the binary checks itself. Healthy while /healthz
# answers 200 (ok or degraded); unhealthy when nothing can be booked.
HEALTHCHECK --interval=30s --timeout=10s --start-period=60s --retries=3 \
  CMD ["/penciled", "healthcheck"]
ENTRYPOINT ["/penciled"]
CMD ["serve"]
