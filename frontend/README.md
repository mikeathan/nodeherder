# Frontend

This is the frontend application for NodeHerder, a home automation and IoT device management system. The application is built with Vue.js 3, TypeScript, and Vite.

## Technology Stack

- **Vue.js 3** - Progressive JavaScript framework
- **TypeScript** - Type-safe JavaScript
- **Vite** - Fast build tool and development server
- **PrimeVue** - UI component library
- **Vuex** - State management
- **Vue Router** - Client-side routing
- **Chart.js** - Interactive charts and visualizations
- **PrimeFlex** - Utility CSS (with PrimeVue themes and components)

## Prerequisites

- Node.js from [`.nvmrc`](../.nvmrc)
- npm (comes with Node.js)

## Installation

Install dependencies:

```bash
npm ci
```

## Browser tests

Playwright drives the built bundle against an isolated Node mock and a Go fixture with in-memory
MQTT. Each Playwright worker owns its own mock and Go fixture; a loopback proxy on 4110 routes the
compiled app's traffic by worker cookie. Never point these commands at a household hub: they toggle
synthetic devices and save automations. Set `E2E_WORKERS=4` to run four isolated workers.

```bash
npm run test:e2e:desktop   # full desktop suite except @slow/@quarantine
npm run test:e2e:mobile    # only @responsive and @smoke cases
npm run test:e2e:changed   # changed test files since origin/main
npm run test:e2e:failed    # only cases that failed last time
npm run test:e2e           # build and run the PR suites (filtered)
```

`test:e2e:changed` runs the test files changed against `origin/main`; fetch that ref
first in a fresh clone. `test:e2e:failed` replays failures from the previous run, so it needs a
prior run with failures to be meaningful.
The mobile project is a focused layout/touch lane, not a second full run. `@slow` soak checks
run in the [nightly slow lane](../docs/ci.md#nightly-slow-lane); `@quarantine` cases need an issue,
an owner and a removal date (see [docs/ci.md](../docs/ci.md#flake-policy)). CI remains the merge
gate.

## Environment Configuration

The application uses environment variables for configuration. Two environment files are available:

- `.env.development` - Development environment settings
- `.env.production` - Production environment settings

Key environment variables:
- `VITE_API_BASE_URL` — API base including `/api`. Production defaults to the
  same-origin `/api`; set an absolute URL (for example `http://localhost:4110/api`) for a
  split API origin.
- `VITE_WS_BASE_URL` — WebSocket URL including `/ws`. The production default is empty:
  the browser derives `ws://` or `wss://` from the page origin (for example
  `ws://localhost:4110/ws` when set explicitly).

Set local overrides in `.env.development.local`/`.env.production.local`.
Vite embeds explicit values at build time. Docker lifecycle/nginx details: [setup guide](../docs/setup.md).
HTTP and WebSocket contracts: [API reference](../docs/api/README.md).

## Development

Start the development server with hot-reload:

```bash
npm run dev
```

The application will be available at `http://localhost:4100`; Vite sets its port in `vite.config.js`.

To run the native backend and frontend together, use `node scripts/dev.mjs` from
the repository root after installing dependencies. Ctrl+C stops both services;
frontend changes still hot reload. See [local development setup](../docs/setup.md#run-backend-and-frontend-together)
for backend prerequisites and local API/WebSocket configuration.

### Other Development Commands

- **Type checking** (watch mode):
  ```bash
  npm run type-check
  ```

- **Linting**:
  ```bash
  npm run lint
  ```

- **Auto-fix linting issues**:
  ```bash
  npm run lint:fix
  ```

- **Format code**:
  ```bash
  npm run format
  ```

- **Run tests**:
  ```bash
  npm test
  ```

- **Run test server** (mock backend):
  ```bash
  npm run test-server
  ```

## Shared reporting defaults

`src/domain/reporting-defaults.json` is a generated, checked-in build artifact used
by both the app and mock server. Edit only the canonical
[`backend/models/settings/reporting-defaults.json`](../backend/models/settings/reporting-defaults.json).
From the repository root, regenerate and check it with:

```bash
node scripts/sync-reporting-defaults.mjs --write
node scripts/sync-reporting-defaults.mjs --check
```

Commit both JSON files when defaults change. CI checks for drift and missing files;
it never silently regenerates them. Production builds need only `frontend/` and do
not run this repository-level generator or read backend files.

## Building for Production

Build the application for production:

```bash
npm run build
```

This will:
1. Run TypeScript type checking
2. Create an optimized production build in the `dist/` directory

### Preview Production Build

Preview the production build locally:

```bash
npm run preview
```

### Run Production Build

To serve the production build:

```bash
npm start
```

## Project Structure

```
frontend/
├── src/
│   ├── components/     # Shell, device, automation, settings and panel UI
│   ├── composables/    # Reusable Vue composition functions
│   ├── contracts/      # Validated WS/HTTP payload contracts
│   ├── domain/         # Pure domain logic (history, settings, dashboard)
│   ├── integrations/   # Integration-specific UI helpers
│   ├── modules/        # Feature modules
│   ├── router/         # Vue Router configuration
│   ├── services/       # API and auth services
│   ├── store/          # Vuex store modules
│   ├── theme/          # Design tokens and appearance
│   ├── types/          # TypeScript type definitions
│   ├── utils/          # Utility functions
│   ├── views/          # Page components
│   ├── App.vue         # Root component
│   └── main.ts         # Application entry point
├── e2e/                # Playwright specs and fixtures
├── public/             # Public static assets
├── scripts/            # Build/start scripts
├── tools/              # Mock server and development tools
├── config/             # nginx configuration for the container image
└── package.json        # Project dependencies and scripts
```

## Key Features

- Real-time device monitoring via WebSocket
- Dashboard with device groups
- Device management and configuration
- Automation rules and triggers
- Metrics visualization with charts
- Responsive design

## Browser Support

The application supports modern browsers:
- Chrome/Edge (last 2 versions)
- Firefox (last 2 versions)
- Safari (last 2 versions)

## Troubleshooting

### Port Already in Use

If port 4100 is already in use, pass `npm run dev -- --port 4101` or update `vite.config.js`.
Update backend allowed origins and callback/frontend URLs to match. `npm start` separately
uses `PORT` (default 9080) from `.env.production` for static serving.

### Type Checking Errors

Run type checking separately to see detailed errors:
```bash
npm run type-check
```

### Build Fails

Ensure all dependencies are installed:
```bash
rm -rf node_modules package-lock.json
npm install
```

## Contributing

See [CONTRIBUTING.md](../CONTRIBUTING.md) for the repository workflow. For frontend
changes:

1. Run linting before committing: `npm run lint:fix`
2. Ensure types are correct: `npm run type-check`
3. Format your code: `npm run format`
4. Run tests: `npm test -- --runInBand`
5. Run the affected browser specs (`npm run test:e2e:desktop`, plus
   `npm run test:e2e:mobile` for layout/touch work)
6. Follow the [frontend constitution](CONSTITUTION.md) and Vue/TypeScript rules

Resource limits, session cleanup and MCP compatibility: [runtime behavior](../docs/runtime-reliability.md).

### Spatial workspace

Provider devices with readable X/Y length coordinates and active flags offer Spatial
view within Controls. Map each target explicitly; live coordinates expire after five
seconds. The workspace includes Live dashboard, Zone editor, Room builder, Entry /
exit and Heatmap & analytics, each with contextual help.

Room layouts, sensor placement and detection/exclusion/entry overlays are stored in
existing per-device NodeHerder settings. Zone coordinates are sensor-relative mm;
room items are room-relative mm and rotation is degrees. Displayed distances use metres, with
millimetre precision. Spatial saves wait for a matching backend persistence reply;
failures and unknown-outcome timeouts preserve the draft and Undo. Changes made
while saving remain editable. Saving settings does not
configure firmware. Rectangles can explicitly map four distinct readable/writable
coordinate entities and apply exact values through normal device commands. These
writes are non-atomic; reports, not submission, confirm values. Polygon firmware
writes require the manufacturer's configurator. Entry controls use explicitly mapped
discovered entities and never infer people counts or crossing events.

Heatmaps and trails sample only this open Spatial tab, once a second, retaining at
most one hour / 3600 frames in memory. There is no historical backfill or browser
position persistence. Observation windows are 5/15/60 minutes; activity hours use the
browser's timezone. Offline/missing coordinates do not establish a clear room.
