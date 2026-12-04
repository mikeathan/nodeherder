#!/usr/bin/env node
'use strict';
// Merges Playwright JSON reports (one per CI shard) into a Markdown run summary: per-shard
// duration and outcome counts, the slowest tests, flaky tests (passed on retry) and failures.
// Usage: node e2e-report.cjs <report.json>... (spec 075 AC-38)
const fs = require('node:fs');
const path = require('node:path');

const SLOWEST = 15;

/** Walks nested suites and yields one entry per test (spec x project). */
function* tests(suites, titles = []) {
  for (const suite of suites ?? []) {
    const trail = suite.title ? [...titles, suite.title] : titles;
    for (const spec of suite.specs ?? []) {
      for (const test of spec.tests ?? []) {
        const results = test.results ?? [];
        yield {
          title: [...trail, spec.title].filter(Boolean).join(' › '),
          file: spec.file ?? suite.file ?? '',
          line: spec.line,
          project: test.projectName ?? '',
          status: test.status, // expected | unexpected | flaky | skipped
          duration: results.reduce((sum, r) => sum + (r.duration ?? 0), 0),
          retries: Math.max(0, results.length - 1),
        };
      }
    }
    yield* tests(suite.suites, trail);
  }
}

/** Summarises parsed reports; label names each shard (usually its file or artifact name). */
function summarize(reports) {
  const shards = [];
  const all = [];
  for (const { label, report } of reports) {
    const entries = [...tests(report.suites)];
    all.push(...entries);
    const stats = report.stats ?? {};
    shards.push({
      label,
      duration: stats.duration ?? entries.reduce((sum, t) => sum + t.duration, 0),
      passed: stats.expected ?? entries.filter((t) => t.status === 'expected').length,
      failed: stats.unexpected ?? entries.filter((t) => t.status === 'unexpected').length,
      flaky: stats.flaky ?? entries.filter((t) => t.status === 'flaky').length,
      skipped: stats.skipped ?? entries.filter((t) => t.status === 'skipped').length,
    });
  }
  const ran = all.filter((t) => t.status !== 'skipped');
  return {
    shards,
    slowest: [...ran].sort((a, b) => b.duration - a.duration).slice(0, SLOWEST),
    flaky: ran.filter((t) => t.status === 'flaky'),
    failed: ran.filter((t) => t.status === 'unexpected'),
    retries: ran.reduce((sum, t) => sum + t.retries, 0),
  };
}

const seconds = (ms) => `${(ms / 1000).toFixed(1)} s`;
const cell = (text) => String(text).replace(/\|/g, '\\|').replace(/\r?\n/g, ' ');
const where = (t) => cell(`${t.file}${t.line ? ':' + t.line : ''}`);

function render(summary) {
  const lines = ['## Browser test run summary', ''];
  lines.push('| Shard | Duration | Passed | Failed | Flaky | Skipped |', '| --- | ---: | ---: | ---: | ---: | ---: |');
  for (const s of summary.shards) lines.push(`| ${cell(s.label)} | ${seconds(s.duration)} | ${s.passed} | ${s.failed} | ${s.flaky} | ${s.skipped} |`);
  lines.push('', `Retries used: ${summary.retries}`, '');
  const list = (heading, items, empty) => {
    lines.push(`### ${heading}`, '');
    if (items.length === 0) lines.push(empty);
    else for (const t of items) lines.push(`- ${cell(t.title)} (${cell(t.project)}, ${where(t)})`);
    lines.push('');
  };
  list('Failed', summary.failed, 'None.');
  list('Flaky (passed on retry)', summary.flaky, 'None.');
  lines.push(`### Slowest ${SLOWEST}`, '', '| Test | Project | Duration | Location |', '| --- | --- | ---: | --- |');
  for (const t of summary.slowest) lines.push(`| ${cell(t.title)} | ${cell(t.project)} | ${seconds(t.duration)} | ${where(t)} |`);
  return lines.join('\n') + '\n';
}

/** Reads report files; unreadable files are reported, not fatal, so a failed shard still gets a summary. */
function load(files) {
  const reports = [];
  const problems = [];
  for (const file of files) {
    try {
      reports.push({ label: path.basename(path.dirname(file)) || path.basename(file), report: JSON.parse(fs.readFileSync(file, 'utf8')) });
    } catch (error) {
      problems.push(`${file}: ${error.message}`);
    }
  }
  return { reports, problems };
}

function main(argv) {
  if (argv.length === 0) {
    process.stderr.write('usage: e2e-report.cjs <playwright-report.json>...\n');
    return 2;
  }
  const { reports, problems } = load(argv);
  let output = reports.length ? render(summarize(reports)) : '## Browser test run summary\n\nNo timing reports were found.\n';
  if (problems.length) output += `\nUnreadable reports:\n${problems.map((p) => `- ${cell(p)}`).join('\n')}\n`;
  process.stdout.write(output);
  return 0;
}

if (require.main === module) process.exitCode = main(process.argv.slice(2));

module.exports = { summarize, render, load, main };
