const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');

const source = fs.readFileSync(path.join(__dirname, 'manage-stack.sh'), 'utf8');
const versionSource = fs.readFileSync(path.join(__dirname, '../frontend/scripts/get-version.cjs'), 'utf8');

function fixture(t) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'nodeherder stack ')));
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  for (const dir of ['scripts', 'frontend/scripts', 'backend', 'bin', 'elsewhere']) {
    fs.mkdirSync(path.join(root, dir), { recursive: true });
  }
  fs.writeFileSync(path.join(root, 'scripts/manage-stack.sh'), source);
  fs.writeFileSync(path.join(root, 'frontend/scripts/get-version.cjs'), versionSource);
  // Only explicitly supplied tools are visible: never fall through to real Docker/Node/Git.
  for (const tool of ['dirname', 'basename', 'sed', 'tr', 'mkdir', 'grep', 'date', 'id', 'head', 'rm', 'mv', 'tail']) {
    const found = spawnSync('/bin/sh', ['-c', `command -v ${tool}`], { encoding: 'utf8' });
    assert.equal(found.status, 0);
    fs.symlinkSync(found.stdout.trim(), path.join(root, 'bin', tool));
  }
  for (const file of ['compose.yml', 'docker-compose.tls.yml', 'docker-compose.connections.yml']) {
    fs.writeFileSync(path.join(root, file), 'services: {}\n');
  }
  fs.writeFileSync(path.join(root, 'frontend/package.json'), '{"version":"1.2.3"}\n');
  const dataRoot = path.join(root, 'data');
  fs.mkdirSync(path.join(dataRoot, 'mqtt/config'), { recursive: true });
  fs.mkdirSync(path.join(dataRoot, 'zigbee2mqtt-data'), { recursive: true });
  fs.writeFileSync(path.join(dataRoot, 'mqtt/config/mosquitto.conf'), 'allow_anonymous false\npassword_file /mosquitto/config/password.txt\nlistener 1883\n');
  fs.writeFileSync(path.join(dataRoot, 'mqtt/config/password.txt'), 'mqttuser:fixture-hash\n');
  fs.writeFileSync(path.join(dataRoot, 'zigbee2mqtt-data/configuration.yaml'), 'mqtt:\n  base_topic: zigbee2mqtt\n');
  fs.writeFileSync(path.join(root, 'backend/.env'), 'MQTT_USER=mqttuser\nMQTT_PASS=fixture-password\nMQTT_URL=tcp://mqtt:1883\n');
  fs.writeFileSync(path.join(root, 'bin/docker'), `#!/bin/bash
if [[ -n "\${MOCK_ENV_LOG:-}" ]]; then
  printf '%s|%s|%s\\n' "\${NODEHERDER_BACKEND_IMAGE:-}" "\${NODEHERDER_FRONTEND_IMAGE:-}" "\${NODEHERDER_IMAGE_TAG:-}" >> "$MOCK_ENV_LOG"
fi
if [[ -n "\${MOCK_TLS_ENV_LOG:-}" ]]; then
  printf '%s|%s|%s\\n' "\${FRONTEND_HTTP_PORT:-}" "\${NODEHERDER_HOSTNAME:-}" "\${TLS_MODE:-}" >> "$MOCK_TLS_ENV_LOG"
fi
printf '%s\\t' "$@" >> "$MOCK_LOG"
printf '\\n' >> "$MOCK_LOG"
if [[ " $* " == *" ps -q backend "* ]]; then
  if [[ "\${MOCK_BACKEND_RUNNING:-}" == "1" ]]; then printf 'backend-container-id\\n'; fi
  exit 0
fi
if [[ " $* " == *" ps -q --filter name=^/nodeherder-caddy$ "* ]]; then
  if [[ "\${MOCK_CADDY_RUNNING:-}" == "1" ]]; then printf 'caddy-container-id\\n'; fi
  exit 0
fi
if [[ -n "\${MOCK_FAIL:-}" && " $* " == *" $MOCK_FAIL "* ]]; then exit 17; fi
if [[ " $* " == *" exec -T caddy cat /data/caddy/pki/authorities/local/root.crt "* ]]; then
  if [[ "\${MOCK_EMPTY_CA:-}" == "1" ]]; then exit 0; fi
  printf '%s\\n' '-----BEGIN CERTIFICATE-----' 'fixture-certificate' '-----END CERTIFICATE-----'
  exit 0
fi
if [[ " $* " == *" chown -R 65532:65532 /data /logs "* ]]; then : > "$MOCK_OWNED"; fi
if [[ " $* " == *" config "* && " $* " != *" --quiet "* && -n "\${MOCK_PROJECT:-}" ]]; then printf 'name: %s\n' "$MOCK_PROJECT"; fi
`, { mode: 0o755 });
  const log = path.join(root, 'calls');
  return {
    root,
    installOwnershipTools(uid, mode = '755') {
      fs.writeFileSync(path.join(root, 'bin/uname'), '#!/bin/sh\necho Linux\n', { mode: 0o755 });
      fs.writeFileSync(path.join(root, 'bin/stat'), `#!/bin/sh
case "$2" in
  %u) if [ -f "${root}/owned" ]; then printf '%s\\n' '65532'; else printf '%s\\n' '${uid}'; fi ;;
  %a) printf '%s\\n' '${mode}' ;;
  *) exit 1 ;;
esac
`, { mode: 0o755 });
    },
    run(args, extra = {}) {
      fs.writeFileSync(log, '');
      const result = spawnSync('/bin/bash', [path.join(root, 'scripts/manage-stack.sh'), ...args], {
        cwd: path.join(root, 'elsewhere'), encoding: 'utf8',
        env: { ...process.env, APP_VERSION: '1.2.3', NO_COLOR: '1',
          PATH: `${root}/bin`, MOCK_LOG: log, MOCK_OWNED: path.join(root, 'owned'),
          DATA_ROOT: dataRoot, Z2M_DEVICE: '/dev/null', Z2M_SERIAL_PORT: '/dev/ttyUSB0',
          ...extra },
      });
      const calls = fs.readFileSync(log, 'utf8').trim().split('\n').filter(Boolean)
        .map(line => line.split('\t').filter(Boolean));
      return { ...result, calls, output: result.stdout + result.stderr };
    },
  };
}

const has = (r, value) => r.calls.some(args => args.includes(value));
const operation = (r, name) => r.calls.find(args => args.includes(name));

for (const action of ['start', 'rebuild', 'restart']) {
  test(`${action} stops on a fresh DATA_ROOT before pull/build/up`, t => {
    const f = fixture(t);
    fs.rmSync(path.join(f.root, 'data'), { recursive: true, force: true });
    const r = f.run([action, 'all']);
    assert.notEqual(r.status, 0);
    assert.match(r.output, /host setup is incomplete/);
    assert.match(r.output, /mqtt\/config\/mosquitto\.conf/);
    assert.match(r.output, /mqtt\/config\/password\.txt/);
    assert.match(r.output, /zigbee2mqtt-data\/configuration\.yaml/);
    assert.match(r.output, /\.\/backend\/scripts\/setup-backend\.sh/);
    for (const forbidden of ['pull', 'build', 'up', 'restart']) assert.equal(has(r, forbidden), false);
    assert.doesNotMatch(r.output, /Completed/);
  });
}

test('missing DATA_ROOT reports setup guidance before Docker mutations', t => {
  const f = fixture(t);
  const r = f.run(['start', 'backend'], { DATA_ROOT: '' });
  assert.notEqual(r.status, 0);
  assert.match(r.output, /DATA_ROOT is not set/);
  assert.match(r.output, /\.\/backend\/scripts\/setup-backend\.sh/);
  assert.equal(has(r, 'up'), false);
});

test('missing broker or Zigbee2MQTT bootstrap files block start', t => {
  const f = fixture(t);
  fs.rmSync(path.join(f.root, 'data/mqtt/config/password.txt'));
  fs.rmSync(path.join(f.root, 'data/zigbee2mqtt-data/configuration.yaml'));
  const r = f.run(['start', 'backend']);
  assert.notEqual(r.status, 0);
  assert.match(r.output, /password file is missing or empty/);
  assert.match(r.output, /Zigbee2MQTT configuration is missing/);
  assert.match(r.output, /\.\/backend\/scripts\/setup-backend\.sh/);
  assert.equal(has(r, 'pull'), false);
  assert.equal(has(r, 'up'), false);
});

test('missing backend MQTT keys are reported without credential values', t => {
  const f = fixture(t);
  fs.writeFileSync(path.join(f.root, 'backend/.env'), 'MQTT_USER=\nMQTT_PASS=do-not-print-this\n');
  const r = f.run(['start', 'backend']);
  assert.notEqual(r.status, 0);
  assert.match(r.output, /backend\/\.env is missing a non-empty MQTT_USER/);
  assert.match(r.output, /backend\/\.env is missing a non-empty MQTT_URL/);
  assert.doesNotMatch(r.output, /missing a non-empty MQTT_PASS/);
  assert.doesNotMatch(r.output, /do-not-print-this/);
  assert.equal(has(r, 'up'), false);
});

test('placeholder and missing Z2M_DEVICE paths are rejected with guidance', t => {
  const f = fixture(t);
  for (const [device, pattern] of [
    ['/dev/serial/by-id/your-zigbee-dongle', /example placeholder/],
    [path.join(f.root, 'absent-dongle'), /does not exist on this host/],
  ]) {
    const r = f.run(['start', 'all'], { Z2M_DEVICE: device });
    assert.notEqual(r.status, 0, device);
    assert.match(r.output, pattern);
    assert.match(r.output, /Set Z2M_DEVICE in \.env/);
    assert.match(r.output, /(Detected serial devices|No \/dev\/serial\/by-id devices)/);
    assert.equal(has(r, 'pull'), false, device);
    assert.equal(has(r, 'up'), false, device);
  }
});

test('combined setup and device problems are reported together', t => {
  const f = fixture(t);
  fs.rmSync(path.join(f.root, 'data'), { recursive: true, force: true });
  const r = f.run(['start', 'all'], { Z2M_DEVICE: '/dev/serial/by-id/your-zigbee-dongle' });
  assert.notEqual(r.status, 0);
  assert.match(r.output, /\.\/backend\/scripts\/setup-backend\.sh/);
  assert.match(r.output, /example placeholder/);
  assert.match(r.output, /Set Z2M_DEVICE in \.env/);
});

test('prerequisites honour environment overrides and root .env fallback', t => {
  const f = fixture(t);
  fs.writeFileSync(path.join(f.root, '.env'), 'DATA_ROOT=/nonexistent-env-data\nZ2M_DEVICE=/dev/serial/by-id/your-zigbee-dongle\n');
  const override = f.run(['start', 'backend']);
  assert.equal(override.status, 0, override.output);
  assert.ok(has(override, 'up'));

  const g = fixture(t);
  fs.writeFileSync(path.join(g.root, '.env'), `DATA_ROOT=${path.join(g.root, 'data')}\nZ2M_DEVICE=/dev/null\n`);
  const fallback = g.run(['start', 'backend'], { DATA_ROOT: '', Z2M_DEVICE: '' });
  assert.equal(fallback.status, 0, fallback.output);
  assert.ok(has(fallback, 'up'));
});

test('non-start lifecycle actions and dry-run bypass prerequisite preflight', t => {
  const f = fixture(t);
  fs.rmSync(path.join(f.root, 'data'), { recursive: true, force: true });
  for (const args of [
    ['start', '--dry-run'], ['status'], ['validate'], ['logs', 'backend'],
    ['stop', 'backend'], ['down', 'backend'], ['pull', 'backend'], ['build', 'backend'],
  ]) {
    const r = f.run(args);
    assert.equal(r.status, 0, `${args.join(' ')}: ${r.output}`);
    assert.doesNotMatch(r.output, /host setup is incomplete/);
  }
});

test('backend-only start uses the core profile from another directory', t => {
  const f = fixture(t), r = f.run(['start', 'backend']);
  assert.equal(r.status, 0, r.output);
  const up = operation(r, 'up');
  assert.deepEqual(up.slice(up.indexOf('up')), ['up', '-d', 'backend', 'mqtt', 'zigbee2mqtt']);
  assert.ok(up.includes(path.join(f.root, 'compose.yml')));
  assert.ok(up.includes('--profile') && up[up.indexOf('--profile') + 1] === 'core');
  assert.ok(!up.includes('ui'));
});

test('all uses core and ui profiles in one up command', t => {
  const f = fixture(t), r = f.run(['start']);
  assert.equal(r.status, 0, r.output);
  const up = operation(r, 'up');
  assert.ok(up.includes(path.join(f.root, 'compose.yml')));
  assert.equal(r.calls.filter(c => c.includes('up')).length, 1);
  assert.ok(up.includes('core') && up.includes('ui'));
  assert.deepEqual(up.slice(-4), ['backend', 'mqtt', 'zigbee2mqtt', 'frontend']);
});

test('frontend operations use only the ui profile', t => {
  const f = fixture(t), r = f.run(['start', 'frontend']);
  assert.equal(r.status, 0, r.output);
  assert.ok(r.calls.flat().includes(path.join(f.root, 'compose.yml')));
  const up = operation(r, 'up');
  assert.ok(up.includes('ui'));
  assert.ok(!up.includes('core'));
  assert.deepEqual(up.slice(-3), ['backend', 'mqtt', 'frontend']);
});

test('--tls adds the overlay, tls profile, Caddy and normalised hostname', t => {
  const f = fixture(t);
  const tlsLog = path.join(f.root, 'tls-env');
  const r = f.run(['start', 'all', '--tls'], {
    MOCK_TLS_ENV_LOG: tlsLog, NODEHERDER_HOSTNAME: 'Hub.Example.', TLS_MODE: 'internal',
  });
  assert.equal(r.status, 0, r.output);
  const up = operation(r, 'up');
  assert.ok(up.includes('tls'));
  assert.ok(up.includes(path.join(f.root, 'docker-compose.tls.yml')));
  assert.deepEqual(up.slice(-5), ['backend', 'mqtt', 'zigbee2mqtt', 'frontend', 'caddy']);
  assert.equal(fs.readFileSync(tlsLog, 'utf8').trim().split('\n').at(-1), '8080|hub.example|internal');
});

test('--tls rejects malformed hostnames before Docker', t => {
  for (const host of ['bad_host', '-leading.example', 'trailing-.example', 'a..b', '.leading']) {
    const r = fixture(t).run(['start', 'all', '--tls'], { NODEHERDER_HOSTNAME: host });
    assert.notEqual(r.status, 0, host);
    assert.match(r.output, /NODEHERDER_HOSTNAME/, host);
    assert.equal(r.calls.length, 0, host);
  }
});

test('--tls rejects invalid modes and incomplete ACME settings before Docker', t => {
  const cases = [
    [{ TLS_MODE: 'off' }, /TLS_MODE must be internal or acme/],
    [{ TLS_MODE: 'acme', NODEHERDER_HOSTNAME: 'hub.example', TLS_EMAIL: '' }, /TLS_EMAIL is required/],
    [{ TLS_MODE: 'acme', NODEHERDER_HOSTNAME: 'nodeherder.local', TLS_EMAIL: 'ops@example.com' }, /\.local/],
    [{ TLS_MODE: 'acme', NODEHERDER_HOSTNAME: '192.0.2.10', TLS_EMAIL: 'ops@example.com' }, /not an IP address/],
    [{ TLS_MODE: 'acme', NODEHERDER_HOSTNAME: 'hub.example', TLS_EMAIL: 'not-an-email' }, /not a valid email/],
  ];
  for (const [overrides, pattern] of cases) {
    const r = fixture(t).run(['start', 'all', '--tls'], overrides);
    assert.notEqual(r.status, 0, JSON.stringify(overrides));
    assert.match(r.output, pattern, JSON.stringify(overrides));
    assert.equal(r.calls.length, 0, JSON.stringify(overrides));
  }
});

test('--tls reads and validates TLS settings from the root .env', t => {
  const f = fixture(t);
  fs.writeFileSync(path.join(f.root, '.env'), 'TLS_MODE=off\n');
  const r = f.run(['start', 'all', '--tls'], { TLS_MODE: '' });
  assert.notEqual(r.status, 0);
  assert.match(r.output, /TLS_MODE must be internal or acme/);
  assert.equal(r.calls.length, 0);
});

test('tls-ca refuses an ACME deployment before Docker', t => {
  const f = fixture(t);
  const out = path.join(f.root, 'ca.crt');
  const r = f.run(['tls-ca', '--to', out], {
    TLS_MODE: 'acme', TLS_EMAIL: 'ops@example.com', NODEHERDER_HOSTNAME: 'hub.example',
  });
  assert.notEqual(r.status, 0);
  assert.match(r.output, /tls-ca only exports the internal CA/);
  assert.equal(r.calls.length, 0);
  assert.equal(fs.existsSync(out), false);
});

test('--tls rejects ports that collide with Caddy or are invalid', t => {
  for (const port of ['80', '080', '443', 'nope', '70000']) {
    const r = fixture(t).run(['start', 'all', '--tls'], { FRONTEND_HTTP_PORT: port });
    assert.notEqual(r.status, 0, port);
    assert.match(r.output, /FRONTEND_HTTP_PORT/, port);
    assert.equal(r.calls.length, 0, port);
  }
});

test('--tls needs the frontend stack', t => {
  const r = fixture(t).run(['start', 'backend', '--tls']);
  assert.notEqual(r.status, 0);
  assert.match(r.output, /--tls needs frontend or all/);
  assert.equal(r.calls.length, 0);
});

for (const [action, expected] of [
  ['stop', ['stop', 'backend', 'mqtt', 'zigbee2mqtt', 'frontend', 'caddy']],
  ['status', ['ps', '--all', 'backend', 'mqtt', 'zigbee2mqtt', 'frontend', 'caddy']],
  ['logs', ['logs', '--tail', '100', '--timestamps', 'backend', 'mqtt', 'zigbee2mqtt', 'frontend', 'caddy']],
]) {
  test(`--tls ${action} includes the Caddy service`, t => {
    const r = fixture(t).run([action, 'all', '--tls']);
    assert.equal(r.status, 0, r.output);
    const call = r.calls.find(args => args.includes('caddy') && args.includes(expected[0]));
    assert.ok(call, `missing ${action} call`);
    assert.deepEqual(call.slice(call.indexOf(expected[0])), expected);
  });
}

test('--tls build does not try to build the Caddy image', t => {
  const r = fixture(t).run(['build', 'all', '--tls']);
  assert.equal(r.status, 0, r.output);
  const build = operation(r, 'build');
  assert.ok(build.includes('backend'));
  assert.ok(build.includes('frontend'));
  assert.ok(build.includes('mqtt'));
  assert.ok(build.includes('zigbee2mqtt'));
  assert.ok(!build.includes('caddy'));
});

test('without --tls, a leftover Caddy container produces a warning', t => {
  const r = fixture(t).run(['status', 'all'], { MOCK_CADDY_RUNNING: '1' });
  assert.equal(r.status, 0, r.output);
  assert.match(r.output, /nodeherder-caddy is running from a previous --tls stack/);
});

test('tls-ca writes the internal root certificate and needs --to', t => {
  const f = fixture(t);
  const missing = f.run(['tls-ca']);
  assert.notEqual(missing.status, 0);
  assert.match(missing.output, /tls-ca needs --to FILE/);

  const out = path.join(f.root, 'nodeherder-ca.crt');
  const dry = f.run(['tls-ca', '--to', out, '--dry-run']);
  assert.equal(dry.status, 0, dry.output);
  assert.match(dry.output, /exec -T caddy cat \/data\/caddy\/pki\/authorities\/local\/root\.crt/);
  assert.equal(fs.existsSync(out), false);

  const r = f.run(['tls-ca', '--to', out]);
  assert.equal(r.status, 0, r.output);
  assert.ok(operation(r, 'exec').includes('caddy'));
  assert.match(fs.readFileSync(out, 'utf8'), /^-----BEGIN CERTIFICATE-----/);
});

test('tls-ca failure leaves no partial certificate', t => {
  const f = fixture(t);
  const out = path.join(f.root, 'nodeherder-ca.crt');
  const failed = f.run(['tls-ca', '--to', out], { MOCK_FAIL: 'exec' });
  assert.notEqual(failed.status, 0);
  assert.match(failed.output, /Could not read the internal CA/);
  assert.equal(fs.existsSync(out), false);

  const empty = f.run(['tls-ca', '--to', out], { MOCK_EMPTY_CA: '1' });
  assert.notEqual(empty.status, 0);
  assert.match(empty.output, /returned no certificate/);
  assert.equal(fs.existsSync(out), false);

  const dir = path.join(f.root, 'ca-dir');
  fs.mkdirSync(dir);
  const asDir = f.run(['tls-ca', '--to', dir]);
  assert.notEqual(asDir.status, 0);
  assert.match(asDir.output, /must be a file path/);
  assert.deepEqual(fs.readdirSync(f.root).filter(name => name.startsWith('nodeherder-ca.crt')), []);
});

test('linux backend storage owned by another UID blocks start with the chown fix', t => {
  const f = fixture(t);
  f.installOwnershipTools('1000');
  const r = f.run(['start', 'backend']);
  assert.notEqual(r.status, 0);
  assert.match(r.output, /owned by UID 1000/);
  assert.match(r.output, /sudo chown -R 65532:65532 .*backend\/data.*backend\/logs/);
  assert.equal(has(r, 'up'), false);
});

test('linux backend storage owned by the container user starts normally', t => {
  const f = fixture(t);
  f.installOwnershipTools('65532');
  const r = f.run(['start', 'backend']);
  assert.equal(r.status, 0, r.output);
  assert.match(r.output, /ownership matches the container user/);
  assert.ok(has(r, 'up'));
});

test('--fix-ownership repairs managed paths and continues start', t => {
  const f = fixture(t);
  f.installOwnershipTools('1000');
  const r = f.run(['start', 'backend', '--fix-ownership'], { MOCK_PROJECT: 'nodeherder' });
  assert.equal(r.status, 0, r.output);
  assert.match(r.output, /Repairing managed ownership/);
  assert.ok(r.calls.some((args) => args.some((arg) => String(arg).includes('chown -R 65532:65532'))));
  assert.ok(r.calls.some((args) => args.some((arg) => String(arg).includes('nodeherder_integration-secrets'))));
  assert.ok(has(r, 'up'));
});

test('--fix-ownership reports the manual command when the helper fails', t => {
  const f = fixture(t);
  f.installOwnershipTools('1000');
  const r = f.run(['start', 'backend', '--fix-ownership'], { MOCK_PROJECT: 'nodeherder', MOCK_FAIL: 'chown' });
  assert.notEqual(r.status, 0);
  assert.match(r.output, /Ownership repair failed/);
  assert.match(r.output, /sudo chown -R 65532:65532/);
  assert.equal(has(r, 'up'), false);
});

test('--fix-ownership dry-run previews repairs without Docker', t => {
  const f = fixture(t);
  f.installOwnershipTools('1000');
  const r = f.run(['start', 'backend', '--fix-ownership', '--dry-run']);
  assert.equal(r.status, 0, r.output);
  assert.equal(r.calls.length, 0);
  assert.match(r.output, /alpine:3\.24/);
  assert.match(r.output, /inspect and repair/);
});

test('--fix-ownership rejects non-build lifecycle actions before Docker', t => {
  const r = fixture(t).run(['restart', '--fix-ownership']);
  assert.notEqual(r.status, 0);
  assert.equal(r.calls.length, 0);
  assert.match(r.output, /--fix-ownership applies only to start\/rebuild/);
});

test('linux backend storage without owner write permission blocks start', t => {
  const f = fixture(t);
  f.installOwnershipTools('65532', '500');
  const r = f.run(['start', 'backend']);
  assert.notEqual(r.status, 0);
  assert.match(r.output, /not writable by its owner/);
  assert.match(r.output, /sudo chmod u\+w/);
  assert.equal(has(r, 'up'), false);
});

test('dry-run does not create or check backend storage', t => {
  const f = fixture(t);
  f.installOwnershipTools('1000');
  const r = f.run(['start', 'backend', '--dry-run']);
  assert.equal(r.status, 0, r.output);
  assert.equal(fs.existsSync(path.join(f.root, 'backend/data')), false);
  assert.match(r.output, /ownership checked on Linux/);
});

for (const args of [['start', 'unknown'], ['unknown'], ['start', 'all', 'extra'],
  ['stop', '--no-cache'], ['start', '--follow'], ['logs', '--tail'],
  ['logs', '--tail', '-1'], ['logs', '--tail', 'bad'], ['start', '--bad']]) {
  test(`invalid input ${args.join(' ')} fails before Docker`, t => {
    const r = fixture(t).run(args);
    assert.notEqual(r.status, 0);
    assert.equal(r.calls.length, 0);
  });
}

test('help does not invoke Docker', t => {
  for (const args of [[], ['help'], ['--help']]) {
    const r = fixture(t).run(args);
    assert.equal(r.status, 0, r.output);
    assert.equal(r.calls.length, 0);
    assert.match(r.output, /validate/);
  }
});

test('dry-run previews only, including rebuild, without invoking Docker', t => {
  const r = fixture(t).run(['rebuild', 'all', '--dry-run', '--no-cache']);
  assert.equal(r.status, 0, r.output);
  assert.equal(r.calls.length, 0);
  assert.match(r.output, /--no-cache/);
  assert.match(r.output, /APP_VERSION=1.2.3/);
  assert.match(r.output, /--no-build/);
  assert.doesNotMatch(r.output, /\x1b\[/);
});

for (const step of ['pull', 'build']) {
  test(`rebuild ${step} failure leaves containers untouched`, t => {
    const r = fixture(t).run(['rebuild'], { MOCK_FAIL: step });
    assert.equal(r.status, 17, r.output);
    for (const forbidden of ['stop', 'down', 'rm', 'up']) assert.equal(has(r, forbidden), false);
    assert.doesNotMatch(r.output, /Completed/);
  });
}

test('rebuild pulls/builds before replacement and uses cache by default', t => {
  const r = fixture(t).run(['rebuild']);
  assert.equal(r.status, 0, r.output);
  assert.ok(r.calls.indexOf(operation(r, 'pull')) < r.calls.indexOf(operation(r, 'build')));
  assert.ok(r.calls.indexOf(operation(r, 'build')) < r.calls.indexOf(operation(r, 'up')));
  assert.ok(operation(r, 'pull').includes('--ignore-buildable'));
  assert.ok(operation(r, 'build').includes('APP_VERSION=1.2.3'));
  assert.equal(has(r, '--no-cache'), false);
  for (const forbidden of ['stop', 'down', 'rm', '--volumes', '--remove-orphans', '--rmi']) {
    assert.equal(has(r, forbidden), false);
  }
});

test('partial down preserves the shared network and persistent data', t => {
  const r = fixture(t).run(['down', 'backend']);
  assert.equal(r.status, 0, r.output);
  assert.equal(has(r, 'down'), false);
  assert.deepEqual(operation(r, 'rm').slice(-4), ['--force', 'backend', 'mqtt', 'zigbee2mqtt']);
  assert.equal(has(r, '--volumes'), false);
});

test('all down uses one combined down, without deleting volumes/images/orphans', t => {
  const r = fixture(t).run(['down']);
  assert.equal(r.status, 0, r.output);
  assert.equal(r.calls.filter(c => c.includes('down')).length, 1);
  for (const flag of ['--volumes', '--rmi', '--remove-orphans']) assert.equal(has(r, flag), false);
});

test('logs accepts scoped follow and tail', t => {
  const r = fixture(t).run(['logs', 'frontend', '--follow', '--tail', '25']);
  assert.equal(r.status, 0, r.output);
  assert.deepEqual(operation(r, 'logs').slice(-5), ['--tail', '25', '--follow', '--timestamps', 'frontend']);
});

test('validate uses quiet config and needs no daemon', t => {
  const r = fixture(t).run(['validate'], { MOCK_FAIL: 'info' });
  assert.equal(r.status, 0, r.output);
  assert.ok(operation(r, 'config').includes('--quiet'));
  assert.equal(has(r, 'info'), false);
});

for (const step of ['config', 'info']) {
  test(`failed ${step} preflight prevents mutations`, t => {
    const r = fixture(t).run(['start'], { MOCK_FAIL: step });
    assert.notEqual(r.status, 0);
    assert.equal(has(r, 'up'), false);
  });
}

test('status includes stopped containers', t => {
  const r = fixture(t).run(['status', 'backend']);
  assert.equal(r.status, 0, r.output);
  assert.ok(r.calls.find(args => args.includes('ps') && args.includes('--all')).includes('--all'));
});

test('build works without host Node using package version fallback', t => {
  const r = fixture(t).run(['build', 'frontend'], { APP_VERSION: '' });
  assert.equal(r.status, 0, r.output);
  assert.ok(operation(r, 'build').includes('APP_VERSION=1.2.3'));
  assert.equal(has(r, 'up'), false);
});

test('explicit version is validated before Docker', t => {
  const r = fixture(t).run(['build'], { APP_VERSION: 'invalid version' });
  assert.notEqual(r.status, 0);
  assert.equal(r.calls.length, 0);
});

test('no-color disables escape codes', t => {
  const r = fixture(t).run(['status', '--no-color'], { NO_COLOR: '' });
  assert.equal(r.status, 0, r.output);
  assert.doesNotMatch(r.output, /\x1b\[/);
});

test('build forwards no-cache only when requested', t => {
  const r = fixture(t).run(['build', 'frontend', '--no-cache']);
  assert.equal(r.status, 0, r.output);
  assert.ok(operation(r, 'build').includes('--no-cache'));
});

test('Docker missing is actionable and fails before operations', t => {
  const f = fixture(t);
  fs.unlinkSync(path.join(f.root, 'bin/docker'));
  const r = f.run(['start']);
  assert.notEqual(r.status, 0);
  assert.match(r.output, /Docker is missing/);
  assert.equal(r.calls.length, 0);
});

test('Compose missing is actionable and fails before operations', t => {
  const r = fixture(t).run(['start'], { MOCK_FAIL: 'version' });
  assert.notEqual(r.status, 0);
  assert.match(r.output, /Compose v2 is unavailable/);
  assert.equal(has(r, 'up'), false);
});

test('dry-run works without Docker', t => {
  const f = fixture(t);
  fs.unlinkSync(path.join(f.root, 'bin/docker'));
  const r = f.run(['start', '--dry-run']);
  assert.equal(r.status, 0, r.output);
  assert.equal(r.calls.length, 0);
});

for (const [branch, expected] of [['main', '2.3.4'], ['feature/example', '2.3.4-dev'], ['', '2.3.4']]) {
  test(`version helper resolves repository cwd on branch ${branch || 'detached'}`, t => {
    const f = fixture(t);
    fs.writeFileSync(path.join(f.root, 'bin/git'), `#!/bin/bash
[[ "$PWD" == "$EXPECTED_ROOT" ]] || exit 9
case "$1" in describe) printf 'v2.3.4-2-gabcdef\\n';; branch) printf '%s\\n' "$TEST_BRANCH";; esac
`, { mode: 0o755 });
    const r = spawnSync(process.execPath, [path.join(f.root, 'frontend/scripts/get-version.cjs')], {
      cwd: path.join(f.root, 'elsewhere'), encoding: 'utf8',
      env: { ...process.env, PATH: path.join(f.root, 'bin'), EXPECTED_ROOT: f.root, TEST_BRANCH: branch },
    });
    assert.equal(r.status, 0, r.stderr);
    assert.equal(r.stdout.trim(), expected);
  });
}

test('version helper fallback prints only the package version', t => {
  const f = fixture(t);
  const r = spawnSync(process.execPath, [path.join(f.root, 'frontend/scripts/get-version.cjs')], {
    cwd: path.join(f.root, 'elsewhere'), encoding: 'utf8',
    env: { ...process.env, PATH: path.join(f.root, 'bin') },
  });
  assert.equal(r.status, 0, r.stderr);
  assert.equal(r.stdout, '1.2.3\n');
});

test('build uses git-aware version when host Node is available', t => {
  const f = fixture(t);
  fs.symlinkSync(process.execPath, path.join(f.root, 'bin/node'));
  const r = f.run(['build', 'frontend'], { APP_VERSION: '' });
  assert.equal(r.status, 0, r.output);
  assert.ok(operation(r, 'build').includes('APP_VERSION=1.2.3'));
});

for (const action of ['stop', 'restart']) {
  for (const scope of ['all', 'backend', 'frontend']) {
    test(`${action} ${scope} targets only selected services`, t => {
      const r = fixture(t).run([action, scope]);
      assert.equal(r.status, 0, r.output);
      const services = scope === 'frontend' ? ['frontend'] : ['backend', 'mqtt', 'zigbee2mqtt'];
      if (scope === 'all') services.push('frontend');
      const call = operation(r, action);
      assert.deepEqual(call.slice(call.indexOf(action) + 1), services);
      for (const forbidden of ['up', 'build', 'down', 'rm']) assert.equal(has(r, forbidden), false);
    });
  }
}

test('frontend down stops before removing only frontend', t => {
  const r = fixture(t).run(['down', 'frontend']);
  assert.equal(r.status, 0, r.output);
  assert.deepEqual(operation(r, 'stop').slice(-1), ['frontend']);
  assert.deepEqual(operation(r, 'rm').slice(-2), ['--force', 'frontend']);
  assert.ok(r.calls.indexOf(operation(r, 'stop')) < r.calls.indexOf(operation(r, 'rm')));
  assert.equal(has(r, 'down'), false);
});

test('failed partial stop prevents removal', t => {
  const r = fixture(t).run(['down', 'backend'], { MOCK_FAIL: 'stop' });
  assert.equal(r.status, 17, r.output);
  assert.equal(has(r, 'rm'), false);
  assert.doesNotMatch(r.output, /Completed/);
});

for (const action of ['down', 'rebuild']) {
  test(`failed ${action} final step preserves failure status`, t => {
    const r = fixture(t).run([action], { MOCK_FAIL: action === 'down' ? 'down' : 'up' });
    assert.equal(r.status, 17, r.output);
    assert.doesNotMatch(r.output, /Completed|Containers started/);
  });
}

for (const action of ['start', 'stop', 'down', 'restart', 'pull', 'build', 'rebuild', 'status', 'logs', 'validate']) {
  test(`${action} dry-run never invokes Docker`, t => {
    const f = fixture(t);
    fs.unlinkSync(path.join(f.root, 'bin/docker'));
    const r = f.run([action, '--dry-run']);
    assert.equal(r.status, 0, r.output);
    assert.equal(r.calls.length, 0);
    assert.match(r.output, /Preview complete/);
  });
}

test('every scoped compose command carries the selected profile', t => {
  for (const [scope, expected] of [['backend', 'core'], ['frontend', 'ui'], ['all', 'core']]) {
    const r = fixture(t).run(['status', scope]);
    assert.equal(r.status, 0, r.output);
    const ps = r.calls.find(args => args.includes('ps') && args.includes('--all'));
    assert.ok(ps.includes('--profile'));
    assert.ok(ps.includes(expected));
    if (scope === 'all') assert.ok(ps.includes('ui'));
    if (scope === 'frontend') assert.ok(!ps.includes('core'));
  }
});

test('Connections key mount is explicit and never affects frontend-only commands', t => {
  const f = fixture(t);
  const r = f.run(['start', 'backend', '--connections']);
  assert.equal(r.status, 0, r.output);
  assert.ok(operation(r, 'up').includes(path.join(f.root, 'docker-compose.connections.yml')));
  assert.ok(!operation(f.run(['start', 'backend']), 'up').includes(path.join(f.root, 'docker-compose.connections.yml')));
  const bad = f.run(['start', 'frontend', '--connections']);
  assert.notEqual(bad.status, 0);
  assert.equal(bad.calls.length, 0);
});

test('backup stops the backend, writes an archive and restarts it', t => {
  const f = fixture(t);
  const dest = path.join(f.root, 'backups');
  const r = f.run(['backup', 'backend', '--to', dest], { MOCK_BACKEND_RUNNING: '1' });
  assert.equal(r.status, 0, r.output);
  const stop = operation(r, 'stop'), run = operation(r, 'run'), start = operation(r, 'start');
  assert.ok(stop && run && start);
  assert.ok(r.calls.indexOf(stop) < r.calls.indexOf(run));
  assert.ok(r.calls.indexOf(run) < r.calls.indexOf(start));
  assert.ok(run.includes('-backup'));
  assert.equal(run[run.indexOf('--user') + 1], '0:0');
  assert.ok(run.some(arg => String(arg) === `${dest}:/backup`));
  assert.ok(r.calls.some(call => call.includes('chown')));
  assert.match(r.output, /Archive: .*nodeherder-1\.2\.3-\d{8}T\d{6}Z\.tar\.gz/);
});

test('backup --include-keys forwards the flag and restarts on failure', t => {
  const f = fixture(t);
  const dest = path.join(f.root, 'backups');
  const ok = f.run(['backup', '--to', dest, '--include-keys'], { MOCK_BACKEND_RUNNING: '1' });
  assert.equal(ok.status, 0, ok.output);
  assert.ok(operation(ok, 'run').includes('-include-keys'));

  const failed = f.run(['backup', '--to', dest], { MOCK_BACKEND_RUNNING: '1', MOCK_FAIL: '-backup' });
  assert.notEqual(failed.status, 0);
  assert.ok(has(failed, 'start'));
});

test('restore validates the archive and stops/restarts the backend', t => {
  const f = fixture(t);
  const archive = path.join(f.root, 'archive.tar.gz');
  fs.writeFileSync(archive, 'placeholder');
  const r = f.run(['restore', '--from', archive], { MOCK_BACKEND_RUNNING: '1' });
  assert.equal(r.status, 0, r.output);
  const run = operation(r, 'run');
  assert.ok(run.includes('-restore'));
  assert.ok(run.some(arg => String(arg).includes(`${path.dirname(archive)}:/backup:ro`)));
  assert.ok(has(r, 'stop') && has(r, 'start'));

  const missing = f.run(['restore', '--from', path.join(f.root, 'missing.tar.gz')]);
  assert.notEqual(missing.status, 0);
  assert.equal(has(missing, 'stop'), false);
  assert.match(missing.output, /Archive not found/);
});

test('compact stops the backend, runs the one-shot and restarts it', t => {
  const r = fixture(t).run(['compact'], { MOCK_BACKEND_RUNNING: '1' });
  assert.equal(r.status, 0, r.output);
  const run = operation(r, 'run');
  assert.ok(run.includes('-compact'));
  assert.equal(run.includes('--user'), false);
  assert.ok(has(r, 'stop') && has(r, 'start'));
});

for (const [args, extra] of [
  [['backup', '--dry-run'], {}],
  [['restore', '--from', 'placeholder.tar.gz', '--dry-run'], {}],
  [['compact', '--dry-run'], {}],
]) {
  test(`${args[0]} dry-run never invokes Docker`, t => {
    const f = fixture(t);
    fs.unlinkSync(path.join(f.root, 'bin/docker'));
    const r = f.run(args, extra);
    assert.equal(r.status, 0, r.output);
    assert.equal(r.calls.length, 0);
    assert.match(r.output, /Preview complete/);
  });
}

test('image mode starts published images without building', t => {
  const f = fixture(t);
  const envLog = path.join(f.root, 'env');
  const r = f.run(['start', 'backend', '--image-tag', '2.2.0', '--registry', 'ghcr.io/acme'], { MOCK_ENV_LOG: envLog });
  assert.equal(r.status, 0, r.output);
  assert.ok(operation(r, 'up').includes('--no-build'));
  const pull = operation(r, 'pull');
  assert.ok(pull.includes('backend') && pull.includes('mqtt') && pull.includes('zigbee2mqtt'));
  const values = fs.readFileSync(envLog, 'utf8').trim().split('\n')[0].split('|');
  assert.deepEqual(values, ['ghcr.io/acme/nodeherder-backend:2.2.0', 'ghcr.io/acme/nodeherder-frontend:2.2.0', '2.2.0']);
});

test('image mode pull fetches buildable application services', t => {
  const r = fixture(t).run(['pull', '--image-tag', '2.2.0', '--registry', 'ghcr.io/acme']);
  assert.equal(r.status, 0, r.output);
  const pull = operation(r, 'pull');
  assert.ok(!pull.includes('--ignore-buildable'));
  assert.ok(pull.includes('backend') && pull.includes('mqtt') && pull.includes('zigbee2mqtt'));
});

test('image mode rejects unsupported actions and invalid values before Docker', t => {
  for (const args of [
    ['rebuild', '--image-tag', '2.2.0', '--registry', 'ghcr.io/acme'],
    ['start', '--image-tag', 'bad tag', '--registry', 'ghcr.io/acme'],
    ['start', '--image-tag', '2.2.0', '--registry', 'bad registry'],
    ['start', '--image-tag', '2.2.0'],
    ['start', '--registry', 'ghcr.io/acme'],
  ]) {
    const r = fixture(t).run(args, { NODEHERDER_IMAGE_REGISTRY: '' });
    assert.notEqual(r.status, 0, `${args.join(' ')} was accepted`);
    assert.equal(r.calls.length, 0);
  }
});

test('maintenance actions reject frontend scope and misplaced flags', t => {
  const archive = path.join(fixture(t).root, 'archive.tar.gz');
  for (const args of [
    ['backup', 'frontend'],
    ['compact', 'frontend'],
    ['restore', 'frontend', '--from', archive],
    ['start', '--to', '/tmp/x'],
    ['backup', '--from', archive],
    ['restore', '--from', archive, '--include-keys'],
  ]) {
    const r = fixture(t).run(args);
    assert.notEqual(r.status, 0, `${args.join(' ')} was accepted`);
    assert.equal(r.calls.length, 0);
  }
});
