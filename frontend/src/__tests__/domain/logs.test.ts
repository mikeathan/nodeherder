import { describe, expect, it } from '@jest/globals';
import {
  canonicalLogLevel,
  countLogLevels,
  filterLogMessages,
  isProblemLogLevel,
  logWindow,
} from '@/domain/logs';
import type { LogMessageType } from '@/types/console.type';

function message(level: string, text: string, timestamp = 1): LogMessageType {
  return { level: level as LogMessageType['level'], message: text, timestamp };
}

const samples: LogMessageType[] = [
  message('debug', 'debug tick', 1),
  message('info', 'light turned on', 2),
  message('warning', 'battery low', 3),
  message('error', 'command failed', 4),
  message('critical', 'hub offline', 5),
];

describe('log helpers', () => {
  it('groups warning and critical into canonical levels', () => {
    expect(canonicalLogLevel('WARNING')).toBe('warn');
    expect(canonicalLogLevel('critical')).toBe('fatal');
    expect(canonicalLogLevel('info')).toBe('info');
    expect(canonicalLogLevel('custom')).toBeNull();
    expect(isProblemLogLevel('warning')).toBe(true);
    expect(isProblemLogLevel('critical')).toBe(true);
    expect(isProblemLogLevel('info')).toBe(false);
  });

  it('counts totals and canonical levels once per message', () => {
    expect(countLogLevels(samples)).toEqual({
      all: 5,
      trace: 0,
      debug: 1,
      info: 1,
      warn: 1,
      error: 1,
      fatal: 1,
    });
  });

  it('filters by canonical level, problems-only and query', () => {
    expect(filterLogMessages(samples, { level: 'warn', problemsOnly: false, query: '' })).toEqual([samples[2]]);
    expect(filterLogMessages(samples, { level: 'fatal', problemsOnly: false, query: '' })).toEqual([samples[4]]);
    expect(filterLogMessages(samples, { level: 'all', problemsOnly: true, query: '' })).toEqual([
      samples[2],
      samples[3],
      samples[4],
    ]);
    expect(filterLogMessages(samples, { level: 'all', problemsOnly: false, query: 'LIGHT' })).toEqual([samples[1]]);
  });

  it('returns the newest window and hidden count', () => {
    const window = logWindow(samples, 2);
    expect(window.visible).toEqual([samples[3], samples[4]]);
    expect(window.hidden).toBe(3);
    expect(logWindow(samples, 10)).toEqual({ visible: samples, hidden: 0 });
    expect(logWindow(samples, 0)).toEqual({ visible: [], hidden: 5 });
    expect(logWindow(samples, -3)).toEqual({ visible: [], hidden: 5 });
  });
});
