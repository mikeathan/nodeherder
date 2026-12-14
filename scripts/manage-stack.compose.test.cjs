const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');

// Opt-in: real Compose config only, never containers or production environment files.
test('real Compose configuration', {
  skip: process.env.NODEHERDER_COMPOSE_TESTS !== '1' && 'Set NODEHERDER_COMPOSE_TESTS=1 to enable',
}, async t => {
  function fixture(t) {
    const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'nodeherder compose ')));
    t.after(() => fs.rmSync(root, { recursive: true, force: true }));
    for (const dir of ['scripts', 'backend', 'frontend', 'elsewhere', 'bin', '.docker', 'deploy/caddy']) {
      fs.mkdirSync(path.join(root, dir), { recursive: true });
    }
    for (const file of ['scripts/manage-stack.sh', 'compose.yml', 'docker-compose.tls.yml', 'docker-compose.backend-dev.yml', 'docker-compose.connections.yml']) {
      fs.copyFileSync(path.join(__dirname, '..', file), path.join(root, file));
    }
    for (const file of ['entrypoint.sh', 'Caddyfile.internal.caddy', 'Caddyfile.acme.caddy']) {
      fs.copyFileSync(path.join(__dirname, '..', 'deploy/caddy', file), path.join(root, 'deploy/caddy', file));
    }
    fs.chmodSync(path.join(root, 'deploy/caddy/entrypoint.sh'), 0o755);
    fs.writeFileSync(path.join(root, 'backend/.env'), 'MQTT_USER=test\nMQTT_PASS=fixture-only\n');
    fs.writeFileSync(path.join(root, 'backend/.env.production'), 'APP_ENV=production\n');
    fs.writeFileSync(path.join(root, 'backend/.env.development'), 'APP_ENV=development\n');
    const env = {
      PATH: process.env.PATH, NO_COLOR: '1', COMPOSE_PROJECT_NAME: 'nodeherder-check',
      DOCKER_CONFIG: path.join(root, '.docker'), DOCKER_HOST: 'tcp://127.0.0.1:1',
      DATA_ROOT: path.join(root, 'data'), Z2M_DEVICE: '/dev/fixture-zigbee', Z2M_SERIAL_PORT: '/dev/ttyUSB0',
    };
    // Optional standalone binary adapter, useful when the Docker CLI lacks plugin discovery.
    if (process.env.NODEHERDER_COMPOSE_BINARY) {
      env.NODEHERDER_COMPOSE_BINARY = process.env.NODEHERDER_COMPOSE_BINARY;
      env.PATH = `${path.join(root, 'bin')}${path.delimiter}${env.PATH}`;
      fs.writeFileSync(path.join(root, 'bin/docker'), `#!/bin/sh
[ "$1" = compose ] || exit 91
shift
exec "$NODEHERDER_COMPOSE_BINARY" "$@"
`, { mode: 0o755 });
    }
    const run = (cmd, args, overrides = {}) => spawnSync(cmd, args, {
      cwd: path.join(root, 'elsewhere'), env: { ...env, ...overrides }, encoding: 'utf8', timeout: 15000,
    });
    const composeConfig = (overrides = {}, extraFiles = [], profiles = ['core', 'ui']) => run('docker', [
      'compose', '--project-directory', root,
      ...profiles.flatMap(profile => ['--profile', profile]),
      '-f', path.join(root, 'compose.yml'),
      ...extraFiles.flatMap(file => ['-f', path.join(root, file)]),
      'config', '--format', 'json',
    ], overrides);
    return {
      root, env, run, composeConfig,
      validate: (scope, overrides) => run('/bin/bash', [path.join(root, 'scripts/manage-stack.sh'), 'validate', scope], overrides),
    };
  }

  for (const scope of ['backend', 'frontend', 'all']) {
    await t.test(`${scope} validates from another directory without a daemon`, t => {
      const r = fixture(t).validate(scope);
      assert.equal(r.status, 0, r.stderr);
      assert.match(r.stdout, /Configuration valid/);
      assert.doesNotMatch(r.stdout, /fixture-only/);
    });
  }

  for (const name of ['DATA_ROOT', 'Z2M_DEVICE', 'Z2M_SERIAL_PORT']) {
    for (const value of ['', undefined]) {
      await t.test(`${name} rejects ${value === '' ? 'empty' : 'missing'} values`, t => {
        const r = fixture(t).validate('backend', { [name]: value });
        assert.notEqual(r.status, 0);
        assert.match(r.stderr, new RegExp(`Set ${name}`));
        assert.doesNotMatch(r.stdout, /Completed/);
      });
    }
  }

  await t.test('frontend validates without backend env files but needs the shared root variables', t => {
    const f = fixture(t);
    for (const file of ['.env', '.env.production']) fs.unlinkSync(path.join(f.root, 'backend', file));
    const r = f.validate('frontend');
    assert.equal(r.status, 0, r.stderr);
    const missing = fixture(t).validate('frontend', { Z2M_DEVICE: undefined });
    assert.notEqual(missing.status, 0, 'one compose file interpolates shared required variables');
  });

  await t.test('combined model uses profiles, fixed networks, no backend port and the existing data', t => {
    const f = fixture(t);
    const r = f.composeConfig();
    assert.equal(r.status, 0, r.stderr);
    const model = JSON.parse(r.stdout), services = model.services;
    assert.deepEqual(Object.keys(services).sort(), ['backend', 'frontend', 'mqtt', 'zigbee2mqtt']);
    assert.equal(model.name, 'nodeherder-check');
    assert.equal(model.networks.core.name, 'nodeherder-check_core');
    assert.equal(model.networks.edge.name, 'nodeherder-check_edge');
    assert.equal(model.networks.edge.ipam.config[0].subnet, '172.30.0.0/24');
    assert.deepEqual(services.backend.profiles, ['core']);
    assert.deepEqual(services.mqtt.profiles, ['core']);
    assert.deepEqual(services.zigbee2mqtt.profiles, ['core']);
    assert.deepEqual(services.frontend.profiles, ['ui']);
    assert.equal(services.backend.ports, undefined);
    assert.equal(String(services.frontend.ports[0].published), '80');
    assert.equal(String(services.mqtt.ports[0].published), '1883');
    assert.equal(String(services.zigbee2mqtt.ports[0].published), '8089');
    for (const name of ['backend', 'mqtt', 'zigbee2mqtt']) {
      assert.ok(Object.hasOwn(services[name].networks, 'core'));
    }
    for (const name of ['backend', 'frontend']) {
      assert.ok(Object.hasOwn(services[name].networks, 'edge'));
      assert.equal(services[name].build.context, path.join(f.root, name));
    }
    assert.ok(!Object.hasOwn(services.mqtt.networks, 'edge'));
    assert.ok(!Object.hasOwn(services.zigbee2mqtt.networks, 'edge'));
    // Spec 075 AC-30: broker and Zigbee2MQTT UI stay reachable on the LAN unless narrowed.
    for (const name of ['mqtt', 'zigbee2mqtt']) {
      assert.equal(services[name].ports[0].host_ip, '0.0.0.0');
    }
    assert.ok(services.backend.volumes.some(v => v.source === path.join(f.root, 'backend/data')));
    assert.ok(services.mqtt.volumes.some(v => v.source === path.join(f.env.DATA_ROOT, 'mqtt/data')));
    assert.ok(services.zigbee2mqtt.devices.some(d => d.source === f.env.Z2M_DEVICE && d.target === f.env.Z2M_SERIAL_PORT));
    // Spec 083: pinned runtime images, non-root backend, healthchecks and bounded logs.
    assert.equal(services.mqtt.image, 'eclipse-mosquitto:2.0.23');
    assert.equal(services.zigbee2mqtt.image, 'koenkk/zigbee2mqtt:2.14.4');
    assert.equal(services.backend.user, '65532:65532');
    assert.deepEqual(services.backend.healthcheck.test, ['CMD', '/backend/nodeherder', '-healthcheck']);
    assert.match(services.backend.healthcheck.start_period, /^(60s|1m0s)$/);
    assert.deepEqual(services.mqtt.healthcheck.test, ['CMD', 'nc', '-z', '127.0.0.1', '1883']);
    assert.equal(services.backend.depends_on.mqtt.condition, 'service_healthy');
    assert.equal(services.zigbee2mqtt.depends_on.mqtt.condition, 'service_healthy');
    assert.equal(services.frontend.depends_on, undefined);
    for (const name of ['backend', 'mqtt', 'zigbee2mqtt', 'frontend']) {
      assert.equal(services[name].logging.driver, 'json-file');
      assert.equal(services[name].logging.options['max-size'], '10m');
      assert.equal(services[name].logging.options['max-file'], '3');
      assert.equal(services[name].environment.TZ, 'UTC');
    }
    assert.equal(services.backend.environment.TRUSTED_PROXY_CIDRS, '172.30.0.0/24');
  });

  await t.test('local image tags follow APP_VERSION', t => {
    const f = fixture(t);
    const plain = JSON.parse(f.composeConfig().stdout).services;
    assert.equal(plain.backend.image, 'nodeherder-backend:local');
    assert.equal(plain.frontend.image, 'nodeherder-frontend:local');
    const versioned = JSON.parse(f.composeConfig({ NODEHERDER_IMAGE_TAG: '2.2.0' }).stdout).services;
    assert.equal(versioned.backend.image, 'nodeherder-backend:2.2.0');
    assert.equal(versioned.frontend.image, 'nodeherder-frontend:2.2.0');
  });

  await t.test('edge subnet and trusted proxy are overridable', t => {
    const f = fixture(t);
    const derived = f.composeConfig({ NODEHERDER_EDGE_SUBNET: '172.31.0.0/24' });
    assert.equal(derived.status, 0, derived.stderr);
    const derivedModel = JSON.parse(derived.stdout);
    assert.equal(derivedModel.networks.edge.ipam.config[0].subnet, '172.31.0.0/24');
    assert.equal(derivedModel.services.backend.environment.TRUSTED_PROXY_CIDRS, '172.31.0.0/24');

    const explicit = f.composeConfig({ TRUSTED_PROXY_CIDRS: '10.0.0.0/8' });
    assert.equal(explicit.status, 0, explicit.stderr);
    assert.equal(JSON.parse(explicit.stdout).services.backend.environment.TRUSTED_PROXY_CIDRS, '10.0.0.0/8');
  });

  await t.test('broker and Zigbee2MQTT UI bind addresses can be narrowed', t => {
    const f = fixture(t);
    const r = f.composeConfig({ MQTT_BIND_ADDRESS: '127.0.0.1', Z2M_BIND_ADDRESS: '127.0.0.1' });
    assert.equal(r.status, 0, r.stderr);
    const services = JSON.parse(r.stdout).services;
    assert.equal(services.mqtt.ports[0].host_ip, '127.0.0.1');
    assert.equal(services.zigbee2mqtt.ports[0].host_ip, '127.0.0.1');
  });

  for (const file of ['compose.yml', 'docker-compose.backend-dev.yml']) {
    await t.test(`${file} enables managed integration keys in a separate persistent volume`, t => {
      const f = fixture(t);
      const r = f.run('docker', ['compose', '--project-directory', f.root,
        ...(file === 'compose.yml' ? ['--profile', 'core'] : []),
        '-f', path.join(f.root, file), 'config', '--format', 'json']);
      assert.equal(r.status, 0, r.stderr);
      const model = JSON.parse(r.stdout);
      const backend = model.services.backend;
      const mount = backend.volumes.find(v => v.target === '/run/nodeherder-secrets');
      assert.ok(mount, 'the default backend must mount persistent key storage');
      assert.equal(mount.type, 'volume');
      assert.equal(mount.source, 'integration-secrets');
      assert.equal(mount.read_only ?? false, false);
      assert.equal(model.volumes['integration-secrets'].name, 'nodeherder-check_integration-secrets');
      assert.equal(backend.environment.INTEGRATION_KEYRING_FILE, '');
      assert.equal(backend.environment.INTEGRATION_KEYRING_DIR, '/run/nodeherder-secrets/managed');
    });
  }

  await t.test('Connections overlay mounts only the supplied external key directory read-only', t => {
    const f = fixture(t);
    const r = f.composeConfig({ NODEHERDER_SECRETS_DIR: path.join(f.root, 'secrets-fixture') }, ['docker-compose.connections.yml']);
    assert.equal(r.status, 0, r.stderr);
    const backend = JSON.parse(r.stdout).services.backend;
    const mount = backend.volumes.find(v => v.target === '/run/nodeherder-secrets');
    assert.equal(mount.read_only, true);
    assert.equal(mount.type, 'bind');
    assert.equal(backend.volumes.filter(v => v.target === '/run/nodeherder-secrets').length, 1);
    assert.match(fs.readFileSync(path.join(f.root, 'docker-compose.connections.yml'), 'utf8'), /create_host_path:\s*false/);
    assert.equal(mount.bind?.create_host_path ?? false, false);
    assert.equal(backend.environment.INTEGRATION_KEYRING_FILE, '/run/nodeherder-secrets/integration-keyring.json');
    assert.equal(backend.environment.INTEGRATION_KEYRING_DIR, '');
  });

  await t.test('nginx targets the backend service without host.docker.internal', () => {
    const nginx = fs.readFileSync(path.join(__dirname, '..', 'frontend', 'config', 'nginx.conf'), 'utf8');
    assert.doesNotMatch(nginx, /host\.docker\.internal/);
    assert.match(nginx, /upstream nodeherder_backend/);
    assert.equal((nginx.match(/proxy_pass http:\/\/nodeherder_backend;/g) || []).length, 4);
    assert.match(nginx, /location = \/metrics\s*\{[\s\S]*?proxy_pass http:\/\/nodeherder_backend;/);
  });

  await t.test('setup script shares the pinned broker image', () => {
    const compose = fs.readFileSync(path.join(__dirname, '..', 'compose.yml'), 'utf8');
    const image = compose.match(/^\s*image:\s*(eclipse-mosquitto:[^\s]+)\s*$/m)?.[1];
    assert.ok(image, 'mosquitto image must be pinned');
    const setup = fs.readFileSync(path.join(__dirname, '..', 'backend', 'scripts', 'setup-backend.sh'), 'utf8');
    assert.ok(setup.includes(image), `backend/scripts/setup-backend.sh must use ${image}`);
  });

  await t.test('Dockerfile and Compose backend healthcheck timings agree', () => {
    const dockerfile = fs.readFileSync(path.join(__dirname, '..', 'backend', 'Dockerfile'), 'utf8');
    const compose = fs.readFileSync(path.join(__dirname, '..', 'compose.yml'), 'utf8');
    const health = dockerfile.match(/HEALTHCHECK --interval=(\S+) --timeout=(\S+) --start-period=(\S+) --retries=(\d+)/);
    assert.ok(health, 'Dockerfile HEALTHCHECK must declare interval/timeout/start-period/retries');
    const [, interval, timeout, startPeriod, retries] = health;
    assert.match(compose, new RegExp(`interval: ${interval}`));
    assert.match(compose, new RegExp(`timeout: ${timeout}`));
    assert.match(compose, new RegExp(`start_period: ${startPeriod}`));
    assert.match(compose, new RegExp(`retries: ${retries}`));
  });

  await t.test('TLS overlay adds pinned Caddy, HTTPS backend origins and owns the frontend port', t => {
    const f = fixture(t);
    const r = f.composeConfig({
      NODEHERDER_HOSTNAME: 'hub.example', TLS_MODE: 'internal',
    }, ['docker-compose.tls.yml'], ['core', 'ui', 'tls']);
    assert.equal(r.status, 0, r.stderr);
    const model = JSON.parse(r.stdout), services = model.services;
    assert.deepEqual(services.caddy.profiles, ['tls']);
    assert.equal(services.caddy.image, 'caddy:2.10.2-alpine');
    assert.deepEqual(services.caddy.ports.map(p => String(p.published)).sort(), ['443', '80']);
    assert.ok(services.caddy.volumes.some(v => v.source === path.join(f.env.DATA_ROOT, 'caddy/data') && v.target === '/data'));
    assert.ok(services.caddy.volumes.some(v => v.target === '/etc/caddy' && v.read_only === true));
    assert.ok(services.caddy.depends_on.backend);
    assert.ok(services.caddy.depends_on.frontend);
    assert.ok(Object.hasOwn(services.caddy.networks, 'edge'));
    assert.equal(services.backend.environment.FRONTEND_BASE_URL, 'https://hub.example');
    assert.equal(services.backend.environment.FRONTEND_ALLOWED_ORIGINS, 'https://hub.example');
    assert.equal(services.backend.environment.OAUTH_CALLBACK_URL, 'https://hub.example/api/auth/callback');
    assert.equal(services.backend.environment.AUTH_COOKIE_SECURE, 'true');
    // The overlay replaces the base :80 publish even without manager env variables.
    assert.deepEqual(services.frontend.ports.map(p => `${p.host_ip}:${p.published}:${p.target}`), ['127.0.0.1:8080:80']);
    assert.equal(services.caddy.logging.driver, 'json-file');
    assert.equal(services.caddy.logging.options['max-size'], '10m');
  });

  await t.test('TLS Caddy configs keep routing, streaming and HSTS boundaries', () => {
    const dir = path.join(__dirname, '..', 'deploy', 'caddy');
    const internal = fs.readFileSync(path.join(dir, 'Caddyfile.internal.caddy'), 'utf8');
    const acme = fs.readFileSync(path.join(dir, 'Caddyfile.acme.caddy'), 'utf8');
    for (const [name, config] of [['internal', internal], ['acme', acme]]) {
      assert.match(config, /@events path \/api\/mcp\/events/, name);
      assert.match(config, /flush_interval -1/, name);
      assert.match(config, /@hub path \/api\/\* \/metrics \/ws/, name);
      assert.match(config, /reverse_proxy backend:4110/, name);
      assert.match(config, /reverse_proxy frontend:80/, name);
      assert.match(config, /header_up X-Real-IP \{remote_host\}/, name);
      assert.match(config, /encode zstd gzip/, name);
      assert.match(config, /X-Content-Type-Options nosniff/, name);
      assert.match(config, /Referrer-Policy same-origin/, name);
    }
    assert.match(internal, /tls internal/);
    assert.doesNotMatch(internal, /Strict-Transport-Security/);
    assert.match(acme, /email \{\$TLS_EMAIL\}/);
    assert.match(acme, /Strict-Transport-Security "max-age=31536000"/);
    assert.doesNotMatch(acme, /tls internal/);
  });

  await t.test('Caddy entrypoint rejects unsafe host/mode settings before serving', t => {
    const f = fixture(t);
    const log = path.join(f.root, 'caddy-args');
    fs.writeFileSync(path.join(f.root, 'bin/caddy'), `#!/bin/sh
printf '%s\\n' "$@" > "$MOCK_CADDY_LOG"
`, { mode: 0o755 });
    const runEntry = (overrides) => f.run('/bin/sh', [path.join(f.root, 'deploy/caddy/entrypoint.sh')], {
      PATH: `${path.join(f.root, 'bin')}:${process.env.PATH}`, MOCK_CADDY_LOG: log, ...overrides,
    });
    const badMode = runEntry({ NODEHERDER_HOSTNAME: 'hub.example', TLS_MODE: 'off', TLS_EMAIL: '' });
    assert.notEqual(badMode.status, 0);
    assert.match(badMode.stderr, /TLS_MODE must be internal or acme/);
    const badHost = runEntry({ NODEHERDER_HOSTNAME: 'https://hub.example', TLS_MODE: 'internal' });
    assert.notEqual(badHost.status, 0);
    assert.match(badHost.stderr, /lowercase DNS name/);
    for (const host of ['Hub.Example', 'hub.example.', 'bad_host', '-bad.example', 'bad-.example', 'a..b']) {
      const invalid = runEntry({ NODEHERDER_HOSTNAME: host, TLS_MODE: 'internal' });
      assert.notEqual(invalid.status, 0, host);
      assert.match(invalid.stderr, /NODEHERDER_HOSTNAME/, host);
    }
    const acmeLocal = runEntry({ NODEHERDER_HOSTNAME: 'nodeherder.local', TLS_MODE: 'acme', TLS_EMAIL: 'ops@example.com' });
    assert.notEqual(acmeLocal.status, 0);
    assert.match(acmeLocal.stderr, /\.local/);
    const acmeIp = runEntry({ NODEHERDER_HOSTNAME: '192.0.2.10', TLS_MODE: 'acme', TLS_EMAIL: 'ops@example.com' });
    assert.notEqual(acmeIp.status, 0);
    assert.match(acmeIp.stderr, /not an IP address/);
    const noEmail = runEntry({ NODEHERDER_HOSTNAME: 'hub.example', TLS_MODE: 'acme', TLS_EMAIL: '' });
    assert.notEqual(noEmail.status, 0);
    assert.match(noEmail.stderr, /TLS_EMAIL is required/);
    const badEmail = runEntry({ NODEHERDER_HOSTNAME: 'hub.example', TLS_MODE: 'acme', TLS_EMAIL: 'not-an-email' });
    assert.notEqual(badEmail.status, 0);
    assert.match(badEmail.stderr, /not a valid email/);
    const ok = runEntry({ NODEHERDER_HOSTNAME: 'hub.example', TLS_MODE: 'internal', TLS_EMAIL: '' });
    assert.equal(ok.status, 0, ok.stderr);
    assert.match(fs.readFileSync(log, 'utf8'), /run\n--config\n\/etc\/caddy\/Caddyfile\.internal\.caddy\n--adapter\ncaddyfile/);
  });
});
