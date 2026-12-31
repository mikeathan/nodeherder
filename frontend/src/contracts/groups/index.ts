import type { DeviceGroupEntry, DeviceGroupsLayout } from '@/types/groups';
import { GROUPS_LIMITS, isGroupIconToken } from '@/domain/groups';

const encoder = new TextEncoder();

function readRecord(value: unknown): Record<string, unknown> {
  if (!value || typeof value !== 'object' || Array.isArray(value)) throw new Error('Invalid groups object');
  return value as Record<string, unknown>;
}

function readBoundedText(value: unknown, maxBytes: number): string {
  if (typeof value !== 'string' || !value || /\p{Cc}/u.test(value)) throw new Error('Invalid groups text');
  if (encoder.encode(value).length > maxBytes) throw new Error('Groups text exceeds its limit');
  return value;
}

function readGroupName(value: unknown): string {
  const name = readBoundedText(value, GROUPS_LIMITS.nameRunes * 4);
  if (name.trim() !== name || [...name].length > GROUPS_LIMITS.nameRunes) {
    throw new Error('Invalid group name');
  }
  return name;
}

function readGroup(value: unknown): DeviceGroupEntry {
  const raw = readRecord(value);
  const icon =
    raw.icon === undefined || raw.icon === null || raw.icon === ''
      ? undefined
      : readBoundedText(raw.icon, GROUPS_LIMITS.iconBytes);
  if (icon !== undefined && !isGroupIconToken(icon)) throw new Error('Invalid group icon');
  return {
    id: readBoundedText(raw.id, GROUPS_LIMITS.referenceBytes),
    name: readGroupName(raw.name),
    ...(icon ? { icon } : {}),
  };
}

/**
 * Decode one private groups layout at ingress. Reject malformed, duplicate, cross-referenced
 * or oversized state before it can reach Vuex or a save proposal.
 */
export function parseGroupsLayout(value: unknown): DeviceGroupsLayout {
  const raw = readRecord(value);
  const allowed = new Set(['version', 'revision', 'etag', 'groups', 'assignments']);
  if (Object.keys(raw).some((key) => !allowed.has(key))) throw new Error('Unexpected groups field');
  if (
    raw.version !== 1 ||
    !Number.isSafeInteger(raw.revision) ||
    Number(raw.revision) < 0 ||
    !Array.isArray(raw.groups) ||
    raw.groups.length > GROUPS_LIMITS.groups ||
    !raw.assignments ||
    typeof raw.assignments !== 'object' ||
    Array.isArray(raw.assignments)
  ) {
    throw new Error('Invalid groups layout');
  }
  const ids = new Set<string>();
  const names = new Set<string>();
  const groups = raw.groups.map((entry) => {
    const group = readGroup(entry);
    const key = group.name.toLowerCase();
    if (ids.has(group.id) || names.has(key)) throw new Error('Duplicate group identity or name');
    ids.add(group.id);
    names.add(key);
    return group;
  });
  const rawAssignments = raw.assignments as Record<string, unknown>;
  const entries = Object.entries(rawAssignments);
  if (entries.length > GROUPS_LIMITS.assignments) throw new Error('Too many group assignments');
  const assignments: Record<string, string> = Object.create(null);
  for (const [deviceId, groupId] of entries) {
    const id = readBoundedText(deviceId, GROUPS_LIMITS.referenceBytes);
    const group = readBoundedText(groupId, GROUPS_LIMITS.referenceBytes);
    if (!ids.has(group)) throw new Error('Assignment references an unknown group');
    assignments[id] = group;
  }
  const etag = readBoundedText(raw.etag, GROUPS_LIMITS.referenceBytes);
  return { version: 1, revision: Number(raw.revision), etag, groups, assignments };
}
