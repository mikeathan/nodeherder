
ARG APP_VERSION=dev
FROM golang:1.26 AS builder

WORKDIR /backend

# Copy go modules first
COPY go.mod go.sum ./
COPY third_party/esphome_api/go.mod third_party/esphome_api/go.sum ./third_party/esphome_api/
RUN go mod download

# Copy the rest
COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -o nodeherder .


FROM gcr.io/distroless/static-debian12
ARG APP_VERSION=dev

WORKDIR /backend
COPY --from=builder /backend/nodeherder .

EXPOSE 4110

# Environment variable placeholders
ENV APP_ENV=production
ENV APP_VERSION=${APP_VERSION}
ENV MQTT_URL=""

ENTRYPOINT ["./nodeherder"]
