const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');

// Runs a copy of setup-backend.sh in a temporary tree with stubbed docker/openssl: no containers,
// no network and no real credentials (spec 075 AC-27).
const PASSWORD = 'c3R1YmJlZC9wYXNz+word==';

function fixture(t, { z2mConfig, envFile } = {}) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'nodeherder setup ')));
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  const scripts = path.join(root, 'backend', 'scripts');
  const bin = path.join(root, 'bin');
  const data = path.join(root, 'data');
  fs.mkdirSync(scripts, { recursive: true });
  fs.mkdirSync(bin);
  fs.copyFileSync(path.join(__dirname, 'setup-backend.sh'), path.join(scripts, 'setup-backend.sh'));
  fs.writeFileSync(path.join(bin, 'openssl'), `#!/bin/sh\nprintf '%s\\n' '${PASSWORD}'\n`, { mode: 0o755 });
  // The docker stub records its arguments and creates the password file the real container would.
  fs.writeFileSync(path.join(bin, 'docker'), `#!/bin/sh\nprintf '%s\\n' "$@" > "$DOCKER_ARGS_FILE"\ntouch "$DATA_ROOT/mqtt/config/password.txt"\n`, { mode: 0o755 });
  if (z2mConfig !== undefined) {
    fs.mkdirSync(path.join(data, 'zigbee2mqtt-data'), { recursive: true });
    fs.writeFileSync(path.join(data, 'zigbee2mqtt-data', 'configuration.yaml'), z2mConfig);
  }
  if (envFile !== undefined) fs.writeFileSync(path.join(root, 'backend', '.env'), envFile);
  const run = () => spawnSync('/bin/bash', [path.join(scripts, 'setup-backend.sh')], {
    cwd: root,
    env: { PATH: `${bin}${path.delimiter}${process.env.PATH}`, DATA_ROOT: data, Z2M_SERIAL_PORT: '/dev/ttyACM0', DOCKER_ARGS_FILE: path.join(root, 'docker-args') },
    encoding: 'utf8',
    timeout: 15000,
  });
  return {
    run,
    z2m: () => fs.readFileSync(path.join(data, 'zigbee2mqtt-data', 'configuration.yaml'), 'utf8'),
    env: () => fs.readFileSync(path.join(root, 'backend', '.env'), 'utf8'),
    dockerArgs: () => fs.readFileSync(path.join(root, 'docker-args'), 'utf8'),
  };
}

test('fresh install writes credentials without printing the password', t => {
  const f = fixture(t);
  const r = f.run();
  assert.equal(r.status, 0, r.stderr + r.stdout);
  assert.doesNotMatch(r.stdout + r.stderr, new RegExp(PASSWORD.replace(/[+/=]/g, '\\$&')));
  assert.match(f.env(), new RegExp(`^MQTT_PASS=${PASSWORD.replace(/[+/=]/g, '\\$&')}$`, 'm'));
  assert.match(f.env(), /^MQTT_USER=mqttuser$/m);
  assert.match(f.env(), /^MQTT_URL=tcp:\/\/mqtt:1883$/m);
  const z2m = f.z2m();
  assert.doesNotMatch(z2m, /permit_join/);
  assert.match(z2m, /^frontend:\n {2}port: 8080$/m);
  assert.match(z2m, /^serial:\n {2}port: \/dev\/ttyACM0$/m);
  // Credentials reach the container as environment variables, not inside the shell command.
  assert.doesNotMatch(f.dockerArgs().split('\n').filter(line => line.startsWith('touch')).join(''), /mqttuser|word==/);
});

test('existing configuration is patched section by section', t => {
  const f = fixture(t, {
    z2mConfig: [
      'homeassistant: false',
      'mqtt:',
      '  base_topic: zigbee2mqtt',
      '  server: mqtt://old:1883',
      '  user: olduser',
      '  password: oldpass',
      'serial:',
      '  port: /dev/ttyUSB0',
      '  adapter: ember',
      'frontend:',
      '  port: 8080',
      '  host: 0.0.0.0',
      'advanced:',
      '  network_key: [1, 2, 3]',
      '',
    ].join('\n'),
    envFile: 'APP_ENV=production\nMQTT_PASS=old\nOTHER=keep/this\\value\n',
  });
  const r = f.run();
  assert.equal(r.status, 0, r.stderr + r.stdout);
  const z2m = f.z2m();
  assert.match(z2m, /^mqtt:\n {2}base_topic: zigbee2mqtt\n {2}server: mqtt:\/\/mqtt:1883\n {2}user: mqttuser\n {2}password: c3R1/m);
  assert.match(z2m, /^serial:\n {2}port: \/dev\/ttyACM0\n {2}adapter: ember$/m);
  // The regression: frontend.port must stay a TCP port, not become the serial device.
  assert.match(z2m, /^frontend:\n {2}port: 8080\n {2}host: 0\.0\.0\.0$/m);
  assert.match(z2m, /^homeassistant: false$/m);
  assert.match(z2m, /^ {2}network_key: \[1, 2, 3\]$/m);
  const env = f.env();
  assert.match(env, /^APP_ENV=production$/m);
  assert.match(env, /^OTHER=keep\/this\\value$/m);
  assert.equal((env.match(/^MQTT_PASS=/gm) || []).length, 1);
});

test('missing keys and sections are added', t => {
  const f = fixture(t, { z2mConfig: 'mqtt:\n  base_topic: zigbee2mqtt\nfrontend:\n  port: 8080\n' });
  const r = f.run();
  assert.equal(r.status, 0, r.stderr + r.stdout);
  const z2m = f.z2m();
  assert.match(z2m, /^mqtt:\n(  .*\n)*  server: mqtt:\/\/mqtt:1883$/m);
  assert.match(z2m, /^ {2}user: mqttuser$/m);
  assert.match(z2m, /^serial:\n {2}port: \/dev\/ttyACM0$/m);
  assert.match(z2m, /^frontend:\n {2}port: 8080$/m);
});

test('missing DATA_ROOT stops before writing anything', t => {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'nodeherder setup ')));
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  fs.mkdirSync(path.join(root, 'backend', 'scripts'), { recursive: true });
  fs.copyFileSync(path.join(__dirname, 'setup-backend.sh'), path.join(root, 'backend', 'scripts', 'setup-backend.sh'));
  const r = spawnSync('/bin/bash', [path.join(root, 'backend', 'scripts', 'setup-backend.sh')], { env: { PATH: process.env.PATH }, encoding: 'utf8' });
  assert.notEqual(r.status, 0);
  assert.match(r.stdout, /DATA_ROOT env variable not set/);
  assert.equal(fs.existsSync(path.join(root, 'backend', '.env')), false);
});
