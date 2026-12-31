import { fetchWithAuth, type FetchOptions } from '@/contracts/api';
import { parseGroupsLayout } from '@/contracts/groups';
import type { DeviceGroupsFailure, DeviceGroupsLayout } from '@/types/groups';

/** Safe transport failure with no raw server internals or household payloads. */
export class GroupsError extends Error {
  constructor(
    public readonly failure: DeviceGroupsFailure,
    public readonly status = 0
  ) {
    super(failure.message);
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === 'object' && !Array.isArray(value);
}

function requestOptions(signal: AbortSignal, proposal?: DeviceGroupsLayout): FetchOptions {
  const headers: Record<string, string> = { 'X-NodeHerder-Request': '1' };
  const options: FetchOptions = { signal, method: 'GET', headers };
  if (proposal) {
    options.method = 'PUT';
    options.body = JSON.stringify(proposal);
    headers['If-Match'] = proposal.etag;
  }
  return options;
}

function failureFromEnvelope(envelope: unknown): DeviceGroupsFailure {
  const fallback = { code: 'request_failed', message: 'Device groups could not be loaded or saved.' };
  if (!isRecord(envelope) || !isRecord(envelope.error)) return fallback;
  const { code, message } = envelope.error;
  if (typeof code !== 'string' || typeof message !== 'string') return fallback;
  return { code, message };
}

async function decodeGroupsResponse(response: Response): Promise<DeviceGroupsLayout> {
  let envelope: unknown;
  try {
    envelope = await response.json();
  } catch {
    throw new GroupsError(
      { code: 'invalid_response', message: 'Device groups returned an unreadable response.' },
      response.status
    );
  }
  if (!response.ok) throw new GroupsError(failureFromEnvelope(envelope), response.status);
  if (!isRecord(envelope) || envelope.error !== null) {
    throw new GroupsError({ code: 'invalid_response', message: 'Device groups returned an invalid response.' });
  }
  try {
    return parseGroupsLayout(envelope.data);
  } catch {
    throw new GroupsError({
      code: 'invalid_response',
      message: 'Device groups returned an invalid layout. Existing device groups are kept.',
    });
  }
}

async function requestGroups(signal: AbortSignal, proposal?: DeviceGroupsLayout): Promise<DeviceGroupsLayout> {
  let response: Response;
  try {
    response = await fetchWithAuth('/groups', requestOptions(signal, proposal));
  } catch (cause) {
    if (signal.aborted || (isRecord(cause) && cause.name === 'AbortError')) throw cause;
    throw new GroupsError({ code: 'offline', message: 'NodeHerder could not be reached. Existing device groups are kept.' });
  }
  return decodeGroupsResponse(response);
}

/** Stateless authenticated groups transport; callers own cancellation and accepted state. */
export const groupsApi = {
  /** Read the private group allocation without creating state. */
  read(signal: AbortSignal): Promise<DeviceGroupsLayout> {
    return requestGroups(signal);
  },
  /** Save one complete proposal against its accepted ETag; conflicts are never retried silently. */
  save(proposal: DeviceGroupsLayout, signal: AbortSignal): Promise<DeviceGroupsLayout> {
    return requestGroups(signal, proposal);
  },
};
