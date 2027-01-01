import { describe, expect, test } from '@jest/globals';
import { mdiAlarmBell, mdiSmokeDetector } from '@mdi/js';
import { deviceIcon, exposeIcon } from '@/components/ui/icons';
import { device, expose } from '../../helpers/devices';

describe('reading icons', () => {
  test('smoke readings use the smoke detector glyph', () => {
    expect(exposeIcon('smoke')).toBe(mdiSmokeDetector);
    expect(exposeIcon('smoke_concentration')).toBe(mdiSmokeDetector);
  });

  test('alarm readings and alarm-kind fallbacks use the alarm bell glyph', () => {
    expect(exposeIcon('alarm')).toBe(mdiAlarmBell);
    expect(exposeIcon('tamper')).toBe(mdiAlarmBell);
  });

  test('smoke devices keep the matching device-family glyph', () => {
    const smokeDetector = device('smoke', {}, [expose('smoke', { type: 'binary' as never })]);
    expect(deviceIcon(smokeDetector)).toBe(mdiSmokeDetector);
  });
});
