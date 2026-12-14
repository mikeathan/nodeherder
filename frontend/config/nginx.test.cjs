const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');

const config = fs.readFileSync(path.join(__dirname, 'nginx.conf'), 'utf8');

function locationBlock(header) {
  const start = config.indexOf(header);
  assert.notEqual(start, -1, `missing ${header}`);
  const open = config.indexOf('{', start);
  let depth = 0;
  for (let i = open; i < config.length; i += 1) {
    if (config[i] === '{') depth += 1;
    if (config[i] === '}') {
      depth -= 1;
      if (depth === 0) return config.slice(open, i + 1);
    }
  }
  throw new Error(`unterminated ${header}`);
}

test('API paths cannot be shadowed by static extensions', () => {
  assert.match(config, /location \^~ \/api\//);
  assert.doesNotMatch(config, /location\s+~\*?/, 'static regex locations must not compete with /api/');
  assert.doesNotMatch(config, /host\.docker\.internal/);
  assert.match(config, /upstream nodeherder_backend/);
  assert.match(config, /server backend:4110;/);
  assert.equal((config.match(/proxy_pass http:\/\/nodeherder_backend;/g) || []).length, 4);
});

test('Prometheus metrics is proxied with the standard auth headers', () => {
  const metrics = locationBlock('location = /metrics');
  assert.match(metrics, /proxy_pass http:\/\/nodeherder_backend;/);
  assert.match(metrics, /X-Forwarded-For \$remote_addr;/);
  assert.match(metrics, /proxy_set_header Host \$host;/);
});

test('only the hashed asset directory is long-cached and the shell revalidates', () => {
  assert.match(locationBlock('location ^~ /assets/'), /expires 1y;/);
  assert.match(locationBlock('location = /index.html'), /expires -1;/);
  assert.doesNotMatch(config, /expires max;/);
});

test('websocket upgrades derive Connection from the request', () => {
  assert.match(config, /map \$http_upgrade \$connection_upgrade/);
  const ws = locationBlock('location /ws');
  assert.match(ws, /Connection \$connection_upgrade;/);
  assert.match(ws, /proxy_read_timeout 120s;/);
});

test('MCP event stream disables buffering and uses a long timeout', () => {
  const events = locationBlock('location = /api/mcp/events');
  assert.match(events, /proxy_buffering off;/);
  assert.match(events, /proxy_read_timeout 1h;/);
  assert.match(events, /X-Accel-Buffering no;/);
});

test('security headers stay at server level so every location inherits them', () => {
  const firstLocation = config.indexOf('location ');
  for (const match of config.matchAll(/add_header/g)) {
    assert.ok(match.index < firstLocation, 'add_header inside a location would drop the server headers');
  }
  assert.match(config, /add_header X-Content-Type-Options "nosniff" always;/);
  assert.match(config, /add_header Referrer-Policy "same-origin" always;/);
});
