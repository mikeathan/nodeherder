import { execFileSync } from 'node:child_process';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

/**
 * Build the Go browser fixture once before workers start.
 *
 * Each worker spawns its own fixture, so a cold `go test` compile inside a worker would
 * exceed the 15 s test timeout. CI supplies E2E_HUB_BINARY; local runs use this cached
 * binary. External-server runs skip the build entirely.
 */
export default async function prepareBrowserFixture(): Promise<void> {
  if (process.env.E2E_EXTERNAL_SERVERS === '1' || process.env.E2E_HUB_BINARY) return;
  const moduleDir = path.dirname(fileURLToPath(import.meta.url));
  const backend = path.resolve(moduleDir, '../../../backend');
  const output = path.join(backend, process.platform === 'win32' ? 'e2e-hub.test.exe' : 'e2e-hub.test');
  execFileSync('go', ['test', '-c', '-o', output, './internal'], {
    cwd: backend,
    stdio: 'inherit',
  });
}
