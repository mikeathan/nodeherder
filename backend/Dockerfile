# Build on the native build platform and cross-compile for the target. Without this,
# Buildx runs `go build` under QEMU for arm64, which costs minutes per release.
FROM --platform=$BUILDPLATFORM golang:1.26.12 AS builder

WORKDIR /backend

# Copy go modules first
COPY go.mod go.sum ./
COPY third_party/esphome_api/go.mod third_party/esphome_api/go.sum ./third_party/esphome_api/
RUN go mod download

# Copy the rest
COPY . .

# Declared here so the module and source layers stay valid across version/platform
# changes; only the compile layer is rebuilt.
ARG APP_VERSION=dev
ARG TARGETOS=linux
ARG TARGETARCH

RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH:-$(go env GOARCH)} go build -trimpath -buildvcs=false \
    -ldflags "-s -w -X main.version=${APP_VERSION}" -o nodeherder .

# Writable mount points are pre-created with the runtime UID so Docker initialises a
# new named volume with the correct owner. Bind-mounted host directories still need
# their own ownership (scripts/manage-stack.sh checks that on Linux).
RUN mkdir -p /out/backend/data /out/backend/logs \
    /out/run/nodeherder-secrets/managed /out/run/nodeherder-device-keys/managed \
    && chmod 700 /out/run/nodeherder-secrets/managed /out/run/nodeherder-device-keys/managed


FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
ARG APP_VERSION=dev

WORKDIR /backend
COPY --from=builder --chown=65532:65532 /out/backend /backend
COPY --from=builder --chown=65532:65532 /out/run /run
COPY --from=builder --chown=65532:65532 /backend/nodeherder .

EXPOSE 4110

# Environment variable placeholders
ENV APP_ENV=production
ENV APP_VERSION=${APP_VERSION}
ENV MQTT_URL=""
LABEL org.opencontainers.image.version=${APP_VERSION}

# Run as the distroless non-root user. Bind-mounted data and log directories must be
# writable by this UID; scripts/manage-stack.sh checks and reports the fix on Linux.
USER nonroot:nonroot

# Distroless has no shell or curl, so the binary probes its own readiness route.
HEALTHCHECK --interval=15s --timeout=5s --start-period=60s --retries=3 \
    CMD ["/backend/nodeherder", "-healthcheck"]

ENTRYPOINT ["./nodeherder"]
