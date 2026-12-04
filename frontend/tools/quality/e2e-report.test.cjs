const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { summarize, render, load } = require('./e2e-report.cjs');

// Shape follows Playwright's JSON reporter: nested suites, specs, tests and per-attempt results.
const result = (status, duration) => ({ status, duration });
const report = (duration, specs) => ({
  stats: { duration, expected: specs.filter((s) => s.status === 'expected').length, unexpected: specs.filter((s) => s.status === 'unexpected').length, flaky: specs.filter((s) => s.status === 'flaky').length, skipped: specs.filter((s) => s.status === 'skipped').length },
  suites: [{ title: 'auth.spec.ts', file: 'auth.spec.ts', specs: [], suites: [{ title: 'sign in', specs: specs.map((s) => ({ title: s.title, file: 'auth.spec.ts', line: s.line, tests: [{ projectName: 'desktop', status: s.status, results: s.results }] })) }] }],
});

const shard1 = report(5000, [
  { title: 'fast', line: 1, status: 'expected', results: [result('passed', 100)] },
  { title: 'flaky | pipe', line: 2, status: 'flaky', results: [result('failed', 3000), result('passed', 900)] },
  { title: 'skipped', line: 3, status: 'skipped', results: [] },
]);
const shard2 = report(7000, [
  { title: 'broken', line: 4, status: 'unexpected', results: [result('failed', 2000), result('failed', 2100)] },
  { title: 'slow', line: 5, status: 'expected', results: [result('passed', 6000)] },
]);

test('summary merges shards, ranks slow tests and lists flaky and failed ones', () => {
  const summary = summarize([{ label: 'desktop-1', report: shard1 }, { label: 'desktop-2', report: shard2 }]);
  assert.deepEqual(summary.shards.map((s) => [s.label, s.passed, s.failed, s.flaky, s.skipped]), [['desktop-1', 1, 0, 1, 1], ['desktop-2', 1, 1, 0, 0]]);
  assert.deepEqual(summary.slowest.map((t) => t.title.split(' › ').pop()), ['slow', 'broken', 'flaky | pipe', 'fast']);
  assert.equal(summary.slowest[0].title, 'auth.spec.ts › sign in › slow');
  assert.deepEqual(summary.flaky.map((t) => t.line), [2]);
  assert.deepEqual(summary.failed.map((t) => t.line), [4]);
  assert.equal(summary.retries, 2);
});

test('markdown escapes table cells and reports empty sections', () => {
  const markdown = render(summarize([{ label: 'desktop-1', report: shard1 }]));
  assert.match(markdown, /\| desktop-1 \| 5\.0 s \| 1 \| 0 \| 1 \| 1 \|/);
  assert.match(markdown, /flaky \\\| pipe/);
  assert.match(markdown, /### Failed\n\nNone\./);
  assert.doesNotMatch(markdown, /skipped \|/);
});

test('unreadable report files are listed without losing the others', (t) => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'e2e-report-'));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  fs.mkdirSync(path.join(dir, 'playwright-timings-desktop-1'));
  fs.writeFileSync(path.join(dir, 'playwright-timings-desktop-1', 'timings.json'), JSON.stringify(shard1));
  fs.writeFileSync(path.join(dir, 'broken.json'), '{');
  const { reports, problems } = load([path.join(dir, 'playwright-timings-desktop-1', 'timings.json'), path.join(dir, 'broken.json')]);
  assert.equal(reports.length, 1);
  assert.equal(reports[0].label, 'playwright-timings-desktop-1');
  assert.equal(problems.length, 1);
});
