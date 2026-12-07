import type { HistoryPoint, HistoryRequest, HistoryResolution, HistorySeries } from '@/domain/history/types';
import { HISTORY_LIMIT, resolutionWidth } from '@/domain/history/types';

type RecordValue = Record<string, unknown>;
function record(value: unknown): RecordValue {
  if (!value || typeof value !== 'object' || Array.isArray(value)) throw new Error('Invalid history response');
  return value as RecordValue;
}
function array(value: unknown): unknown[] {
  if (!Array.isArray(value)) throw new Error('Invalid history samples');
  return value;
}
function finiteNumber(value: unknown, message: string): number {
  if (typeof value !== 'number' || !Number.isFinite(value)) throw new Error(message);
  return value;
}
function optionalNumber(value: unknown, message: string): number | undefined {
  return value === undefined ? undefined : finiteNumber(value, message);
}
function point(value: unknown): HistoryPoint {
  const p = record(value);
  if (typeof p.timestamp !== 'number' || !Number.isFinite(p.timestamp)) throw new Error('Invalid history timestamp');
  const v = p.value;
  const min = optionalNumber(p.min, 'Invalid history minimum');
  const max = optionalNumber(p.max, 'Invalid history maximum');
  const last = optionalNumber(p.last, 'Invalid history last value');
  let count: number | undefined;
  if (p.count !== undefined) {
    if (typeof p.count !== 'number' || !Number.isInteger(p.count) || p.count < 0) throw new Error('Invalid history count');
    count = p.count;
  }
  if ((min === undefined) !== (max === undefined)) throw new Error('Incomplete history range');
  if (min !== undefined && max !== undefined && min > max) throw new Error('Inverted history range');
  const hasAggregate = min !== undefined || max !== undefined || last !== undefined || count !== undefined;
  const completeAggregate = min !== undefined && max !== undefined && last !== undefined && count !== undefined && count > 0;
  if (hasAggregate && !completeAggregate) throw new Error('Incomplete aggregate point');
  if (v === null || typeof v === 'boolean' || typeof v === 'string') return { timestamp: p.timestamp, value: v, min, max, count, last };
  if (typeof v === 'number' && Number.isFinite(v)) return { timestamp: p.timestamp, value: v, min, max, count, last };
  throw new Error('Invalid history value');
}
function seriesType(value: unknown): HistorySeries['type'] {
  if (value === 'numeric' || value === 'binary' || value === 'enum') return value;
  throw new Error('Unsupported history type');
}
function seriesResolution(value: unknown): HistoryResolution {
  if (value === undefined) return 'raw';
  if (value === 'raw' || value === '1m' || value === '1h') return value;
  throw new Error('Unsupported history resolution');
}
function typedPoint(value: unknown, kind: HistorySeries['type'], resolution: HistoryResolution): HistoryPoint {
  const result = point(value);
  const aggregated = result.count !== undefined && result.count > 0;
  if (aggregated && (kind !== 'numeric' || resolution === 'raw')) throw new Error('Aggregate point outside numeric rollups');
  if (aggregated && result.value === null) throw new Error('Aggregate point has no mean');
  if (result.value === null) return result;
  const expected = { numeric: 'number', binary: 'boolean', enum: 'string' }[kind];
  if (typeof result.value !== expected) throw new Error('History value does not match its type');
  return result;
}
function series(raw: unknown, unit: unknown, request: HistoryRequest): HistorySeries {
  const metadata = record(raw);
  if (!request.exposes.includes(String(metadata.name))) throw new Error('Unexpected history expose');
  if (metadata.from !== request.from || metadata.to !== request.to) throw new Error('Unexpected history range');
  const kind = seriesType(metadata.type);
  const resolution = seriesResolution(metadata.resolution);
  const data = array(metadata.data);
  if (data.length > HISTORY_LIMIT + 1) throw new Error('History response exceeds sample limit');
  const width = resolutionWidth(resolution);
  const points = data
    .map((rawPoint) => typedPoint(rawPoint, kind, resolution))
    // A bucket starting just before the requested range still contains in-range samples.
    .filter((p) => p.timestamp >= request.from - width && p.timestamp <= request.to);
  points.sort((a, b) => a.timestamp - b.timestamp);
  return {
    name: String(metadata.name),
    type: kind,
    unit: typeof unit === 'string' ? unit : '',
    from: request.from,
    to: request.to,
    data: points.slice(0, HISTORY_LIMIT),
    partial: metadata.partial === true || data.length > HISTORY_LIMIT,
    resolution,
  };
}
function group(raw: unknown, request: HistoryRequest): HistorySeries[] {
  const g = record(raw);
  if (!request.exposes.includes(String(g.expose))) throw new Error('Unexpected history group');
  const values = array(g.values);
  if (values.length > 1) throw new Error('Unexpected history device count');
  return values.map((rawValue) => {
    const v = record(rawValue);
    if (v.device_id !== request.deviceId) throw new Error('Unexpected history device');
    const result = series(v.value, v.unit, request);
    if (result.name !== g.expose) throw new Error('Mismatched history group');
    return result;
  });
}
export function decodeHistory(raw: unknown, request: HistoryRequest): HistorySeries[] {
  const groups = array(raw);
  if (groups.length > 32) throw new Error('Too many history series');
  return groups.flatMap((g) => group(g, request));
}
export function historyBody(request: HistoryRequest) {
  return {
    history: true,
    deviceIds: [request.deviceId],
    exposes: [...new Set(request.exposes)].sort(),
    time: { from: new Date(request.from).toISOString(), to: new Date(request.to).toISOString() },
    aggregation: '',
    filters: [],
    limit: HISTORY_LIMIT + 1,
    sortDesc: false,
    resolution: request.resolution ?? 'auto',
  };
}
