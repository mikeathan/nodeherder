# Backend

This is the backend server for NodeHerder, a home automation and IoT device management system. The backend is built with Go and provides REST API endpoints, WebSocket communication, and MQTT integration for managing IoT devices.

## Technology Stack

- **Go** - Toolchain declared in [go.mod](go.mod)
- **MQTT** - Message protocol for IoT device communication
- **WebSocket** - Real-time bidirectional communication
- **bbolt** - Embedded key-value database for metrics, settings and history
- **Melody/Gorilla WebSocket** - WebSocket transport
- **Logrus** - Structured logging

## Prerequisites

- Go toolchain from [go.mod](go.mod)
- MQTT broker (e.g., Mosquitto) - for device communication

## Installation

The backend uses Go modules for dependency management. Dependencies will be automatically downloaded when you build or run the application.

To manually download dependencies:

```bash
go mod download
```

## Environment Configuration

The application uses environment variables for configuration. Two environment files are available:

- `.env.development` - Development environment settings
- `.env.production` - Production environment settings

General configuration:

- `APP_ENV` - Application environment (`development` or `production`)
- `FRONTEND_BASE_URL` - Frontend URL for login redirects (required)
- `FRONTEND_ALLOWED_ORIGINS` - Comma-separated browser origins allowed by CORS
- `OFFLINE_STRICT_LOCAL` - `true` enables eligible local sign-in; `false` uses Google
- `TRUSTED_PROXY_CIDRS` - Explicit proxy IPs/CIDRs allowed to supply client IPs for
  local sign-in; configure before upgrading Nginx deployments ([rollout steps](../docs/runtime-reliability.md#nginx-trust-and-coordinated-upgrade))
- `AUTH_COOKIE_SECURE` - `true` for HTTPS termination; unset/`false` for local HTTP
  (direct HTTPS always sets Secure). See the [local/proxy settings](../docs/setup.md#local-and-proxy-settings).
- Optional hardening (`MCP_ACCESS`, `MCP_ALLOWED_CIDRS`, `LOCAL_SIGNIN_CIDRS`, `LOCAL_SIGNIN_PIN`,
  `HUB_TIMEZONE`, `LOG_STREAM_LEVEL`): see the [deployment settings](../docs/setup.md#deployment-and-access).

Full environment/authentication and Docker lifecycle instructions: [setup guide](../docs/setup.md).

Storage configuration:

- `DATA_DIR` - Directory for database files (default: `data`)
- `DEVICE_PROVIDER_KEYRING_FILE` - Optional path to an existing private device-provider keyring; takes precedence over the managed directory.
- `DEVICE_PROVIDER_KEYRING_DIR` - Absolute private directory for the managed device-provider keyring. Docker uses a separate persistent volume; native installs default to the `device-provider` subdirectory of the NodeHerder directory in the user configuration directory. A pre-2026-12 keyring at the parent is migrated there once. The managed directory is archived by `--include-keys` backups.
- `LOGS_DIR` - Directory for log files (default: `logs`)

Additional configuration may be required for MQTT broker connection, database paths, and other settings.

## Building

Build the backend binary:

```bash
go build -o ./nodeherder .
```

Or use the make target from the project root:

```bash
make build-backend
```

## Running

### Development

Run the backend with default settings:

```bash
./nodeherder
```

Or use the make target:

```bash
make run-backend
```

To build and run the backend together with the frontend in one terminal, run
`node scripts/dev.mjs` from the repository root. Ctrl+C stops both services;
backend edits require a restart. See [local development setup](../docs/setup.md#run-backend-and-frontend-together)
for prerequisites, environment configuration, and lifecycle details.

### Command-Line Arguments

The backend accepts several command-line arguments:

- `-port` - HTTP server port (default: `4110`)
- `-logLevel` - Logging level: `debug`, `info`, `warn`, `error` (default: `info`)
- `-healthcheck` - Probe the local `/readyz` endpoint and exit non-zero when not ready
- `-backup PATH` / `-restore PATH` - Offline archive operations; stop the backend first
- `-include-keys` - Include managed keyring volumes in an offline backup
- `-compact` - Compact the databases offline and exit
- `-buildType` - Deprecated and ignored; accepted only for existing service definitions

Example:

```bash
./nodeherder -port 4110 -logLevel debug
./nodeherder -healthcheck -port 4110
```

## API endpoints

The full HTTP and WebSocket contract is in the [API reference](../docs/api/README.md) and
[`docs/api/openapi.yaml`](../docs/api/openapi.yaml). The handlers under `internal/api`,
`internal/auth` and `internal/mcp` remain authoritative.

Route groups:

- Authentication (`/api/auth/*`) and service tokens.
- Hub state, Home layout, dashboard groups and settings.
- Device context, metrics query/history, spatial and observation history.
- Automations and manual triggers.
- Assistant conversation history and the external assistant proxy.
- Log archive listing/load/delete.
- System health, readiness, storage, compaction and backup.
- ESPHome enrollment/discovery and the Integrations catalog/setup/operations routes.
- MCP JSON-RPC and SSE (`/api/mcp`, `/api/mcp/events`), gated by `MCP_ACCESS`.

Most routes require a session cookie or a service bearer token. MCP/device-context routes
use `MCP_ACCESS` (default `local`) instead. See the
[security policy](../SECURITY.md) for the exposure model.

### WebSocket

Real-time updates are provided at `/ws`. The [WebSocket event catalogue](../docs/api/websocket-events.md)
lists request/response types, correlation and payloads.

### HTTP Data Collection

Devices can send data via HTTP POST to:

```
POST /api/collect
```

### Assistant Chat History

The backend persists multi-conversation chat history for the assistant. Messages are intercepted during the LLM proxy flow and stored in BoltDB.

| Method | Endpoint | Description |
|--------|----------|-------------|
| POST | `/api/assistant/message` | Send a message (proxied to LLM, both sides stored) |
| GET | `/api/assistant/conversations` | List all conversations (title + count) |
| GET | `/api/assistant/history/{id}` | Get full message history for a conversation |
| DELETE | `/api/assistant/history/{id}` | Delete a conversation |

## Project Structure

```
backend/
├── internal/
│   ├── api/             # HTTP handlers, router, health/backup/log routes
│   ├── auth/            # Sessions, JWT, service tokens, local sign-in
│   ├── automations/     # Automation engine, triggers and scheduler
│   ├── backup/          # Offline/online archive service
│   ├── controllers/     # Hub controller and device lifecycle
│   ├── deviceproviders/ # ESPHome and provider enrollment
│   ├── fs/              # Log-directory file operations
│   ├── integrations/    # Integration runtime, definitions and scheduler
│   ├── mcp/             # MCP server, resources, tools and transports
│   ├── metrics/         # Metrics query, storage and rollups
│   ├── mqtt/            # MQTT client, topic authority and handlers
│   ├── observations/    # Wireless observation and summary storage
│   ├── ratelimiter/     # Bounded/per-client rate limiting
│   ├── spatialhistory/  # Spatial history storage and queries
│   ├── systemhealth/    # Health collector and storage usage
│   ├── ws/              # WebSocket hub and event handlers
│   └── hub.go           # Wiring and route registration
├── models/              # Domain models (devices, settings, assistant, ...)
├── repository/          # Data access layer
├── store/               # Application state and database ownership
├── utils/               # Utilities, logging, storage and environment
├── testing/             # Test utilities and hub harness
├── mocks/               # Mock implementations
├── configs/             # Shipped automation/integration configuration
├── docs/                # Backend architecture notes
├── go.mod               # Go module definition
└── main.go              # Application entry point
```

## Key Features

- **Device Management**: Register, configure, and manage IoT devices
- **MQTT Integration**: Connect to MQTT broker for device communication
- **Metrics Storage**: Store and query device metrics using BoltDB
- **Automation Engine**: Create rules and automations for devices
- **Assistant Chat History**: Persistent, multi-conversation chat with LLM assistant
- **WebSocket Updates**: Real-time updates to connected clients
- **Rate Limiting**: API rate limiting for security
- **Structured Logging**: Comprehensive logging with rotation

## Testing

Run tests:

```bash
go test ./...
```

Run tests with coverage:

```bash
go test -cover ./...
```

Run tests for a specific package:

```bash
go test ./internal/api
```

## Database

The backend uses bbolt, an embedded key-value database, for storing:

- Metrics and long-range rollups (`metrics.db`)
- Application settings (`settings.db`)
- Assistant chat history (`assistant.db`)
- Spatial history (`spatial.db`)
- Observation summaries (`observation-summaries.db`)
- Integrations (`integrations.db`) and device-provider enrollments (`device-providers/`)
- Revoked sessions (`revoked-sessions.json`, hashes and expiry only)

Database files are stored in the directory specified by `DATA_DIR` (default: `data`).
Back up and restore all of `DATA_DIR` and `configs` with
`scripts/manage-stack.sh backup --to DIR` and `restore --from FILE`; `compact` rewrites
the databases after retention frees pages. Archives exclude the managed keyring volumes
unless `backup --include-keys` is used. See [Backup, restore and compaction](../docs/setup.md#backup-restore-and-compaction).

ESPHome enrollment credentials are encrypted in `DATA_DIR/device-providers/integrations.db`
using a separate device-provider keyring. Back up the database and its matching keyring
together; losing the keyring makes the encrypted credentials unrecoverable. Managed keyring
creation is restricted to first installation: an existing database with a missing key fails
closed. Keep the device-provider key volume when recreating Docker containers. Removing a
record does not securely erase old database pages or backups, and historical metrics use
their existing retention policy.

ESPHome discovery uses a short mDNS scan when requested. Multicast may not reach devices
through a Docker bridge, across subnets, or when mDNS is disabled; enter the private numeric
IP address and Native API port manually in those cases. Discovery does not enroll devices.
After adding a device, the ESPHome management dialog shows its connection status while
NodeHerder discovers entities. If the backend cannot connect, check network access from
the machine or container running the backend. On macOS, also check Local Network access
for the application responsible for starting it under Privacy & Security settings.
In Docker environments, this is typically mapped to `./backend/data`.

## Logging

Logs are written to both console and file:

- Log files are stored in the directory specified by `LOGS_DIR` (default: `logs`)
- In Docker environments, map `./backend/logs` to `/backend/logs` to persist logs on the host
- Log files are rotated automatically (rotation configured via `lumberjack`)
- Log level can be controlled via `-logLevel` flag or `LOG_LEVEL` environment variable
- Structured logging provides detailed context for debugging

## Development

### Code Formatting

Format code using Go's standard formatter:

```bash
go fmt ./...
```

### Linting

Use `golangci-lint` for comprehensive linting:

```bash
golangci-lint run
```

### Hot Reload (Optional)

For development with hot reload, you can use tools like:

- [air](https://github.com/cosmtrek/air)
- [realize](https://github.com/oxequa/realize)

## MQTT Configuration

The backend connects to an MQTT broker for device communication. Ensure your MQTT broker is:

1. Running and accessible
2. Configured with the correct host/port
3. Has appropriate authentication (if required)

Devices communicate through MQTT topics following the standard patterns.

## Troubleshooting

### MQTT Connection Issues

- Verify MQTT broker is running
- Check network connectivity to broker
- Verify credentials and permissions
- Check log output for connection errors

### Database Errors

- Ensure write permissions in the application directory
- Check disk space
- Verify BoltDB files are not corrupted

### Build Errors

Ensure Go modules are up to date:

```bash
go mod tidy
go mod download
```

## Contributing

See [CONTRIBUTING.md](../CONTRIBUTING.md) for the repository workflow. For backend
changes:

1. Format your code: `go fmt ./...`
2. Run tests: `go test ./...`
3. Run `go vet ./...`, `golangci-lint run` and `govulncheck ./...`
4. Follow the [backend constitution](CONSTITUTION.md) and Go engineering rules
5. Add regressions to the owning source file's companion `_test.go`

## Performance

The backend is designed to handle:

- Multiple concurrent device connections
- Real-time data streaming via WebSocket
- High-frequency metric collection
- Automation rule evaluation

For optimal performance:

- Use appropriate log levels in production (`info` or `warn`)
- Monitor BoltDB size and compact if needed
- Configure rate limiting based on your use case

Resource limits, session cleanup and MCP compatibility: [runtime behavior](../docs/runtime-reliability.md).
