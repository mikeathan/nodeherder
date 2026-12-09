import { afterEach, describe, expect, jest, test } from '@jest/globals';
import { fetchWithAuth } from '@/contracts/api';
import {
  backupDownloadFilename,
  discardStagedRestore,
  downloadBackup,
  getBackupStatus,
  MAX_BACKUP_UPLOAD_BYTES,
  saveBackupConfig,
  stageRestoreArchive,
  validateRestoreArchive,
} from '@/services/backup.service';

jest.mock('@/contracts/api', () => ({ fetchWithAuth: jest.fn() }));

const mockedFetch = fetchWithAuth as jest.MockedFunction<typeof fetchWithAuth>;

/** Minimal Response double covering the surface the service uses. */
function fakeResponse(init: {
  ok?: boolean;
  status?: number;
  json?: unknown;
  blobType?: string;
  disposition?: string;
}): Response {
  const body = {
    ok: init.ok ?? true,
    status: init.status ?? 200,
    headers: new Headers(init.disposition ? { 'content-disposition': init.disposition } : {}),
    json: async () => {
      if (init.json === undefined) throw new Error('no json body');
      return init.json;
    },
    text: async () => '',
    blob: async () => new Blob([init.blobType ?? 'archive'], { type: 'application/gzip' }),
    clone: () => body,
  };
  return body as unknown as Response;
}

const manifestPayload = {
  archiveVersion: 1,
  appVersion: '3.2.0',
  createdAt: '2026-12-09T00:00:00Z',
  includeKeys: false,
  sources: ['settings.db'],
};

function archiveFile(): File {
  // The Jest environment has no File constructor; the service only reads
  // size/name and passes the value through as the request body.
  return { name: 'nodeherder-backup.tar.gz', size: 13, type: 'application/gzip' } as unknown as File;
}

afterEach(() => {
  jest.restoreAllMocks();
  mockedFetch.mockReset();
});

describe('backup service', () => {
  test('download saves the hub filename as a blob and releases the object URL', async () => {
    mockedFetch.mockResolvedValue(fakeResponse({ disposition: 'attachment; filename="nodeherder-backup-3.2.0-20261209T000000Z.tar.gz"' }));
    jest.spyOn(URL, 'createObjectURL').mockReturnValue('blob:backup');
    const revoke = jest.spyOn(URL, 'revokeObjectURL').mockImplementation(() => undefined);
    jest.spyOn(document, 'createElement').mockReturnValue({ click: jest.fn() } as unknown as HTMLAnchorElement);

    await expect(downloadBackup()).resolves.toBe('nodeherder-backup-3.2.0-20261209T000000Z.tar.gz');
    expect(mockedFetch).toHaveBeenCalledWith('system/backup', { method: 'GET' });
    // Revocation is deferred to a macrotask for browser compatibility.
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(revoke).toHaveBeenCalledWith('blob:backup');
  });

  test('download maps busy and unavailable statuses to retryable messages', async () => {
    mockedFetch.mockResolvedValue(fakeResponse({ ok: false, status: 409 }));
    await expect(downloadBackup()).rejects.toThrow('already running');

    mockedFetch.mockResolvedValue(fakeResponse({ ok: false, status: 503 }));
    await expect(downloadBackup()).rejects.toThrow('temporarily unavailable');
  });

  test('download filename parsing rejects traversal shapes', () => {
    expect(backupDownloadFilename('attachment; filename="../evil.tar.gz"')).toBe('evil.tar.gz');
    expect(backupDownloadFilename('attachment; filename=".."')).toBe('nodeherder-backup.tar.gz');
    expect(backupDownloadFilename(null)).toBe('nodeherder-backup.tar.gz');
  });

  test('status payload shape is validated at the boundary', async () => {
    const payload = {
      schedule: {
        enabled: true,
        retentionCount: 3,
        running: false,
        lastRunAt: '2026-12-09T03:00:00Z',
        nextRunAt: null,
        lastError: '',
        scheduledCount: 2,
      },
      stagedRestore: { present: true, failedCount: 0 },
    };
    mockedFetch.mockResolvedValue(fakeResponse({ json: payload }));
    await expect(getBackupStatus()).resolves.toEqual(payload);

    mockedFetch.mockResolvedValue(fakeResponse({ json: { schedule: { enabled: 'yes' } } }));
    await expect(getBackupStatus()).rejects.toThrow('unexpected backup status');
  });

  test('config save posts JSON and returns the persisted values', async () => {
    mockedFetch.mockResolvedValue(fakeResponse({ json: { enabled: true, retentionCount: 3 } }));
    await expect(saveBackupConfig({ enabled: true, retentionCount: 3 })).resolves.toEqual({ enabled: true, retentionCount: 3 });
    expect(mockedFetch).toHaveBeenCalledWith('system/backup/config', {
      method: 'POST',
      body: JSON.stringify({ enabled: true, retentionCount: 3 }),
    });
  });

  test('validate uploads the raw file with a gzip content type', async () => {
    mockedFetch.mockResolvedValue(fakeResponse({ json: manifestPayload }));
    const file = archiveFile();
    await expect(validateRestoreArchive(file)).resolves.toMatchObject({ appVersion: '3.2.0' });
    const [endpoint, options] = mockedFetch.mock.calls[0] as unknown as [string, RequestInit & { headers?: Record<string, string> }];
    expect(endpoint).toBe('system/backup/restore/validate');
    expect(options.headers?.['Content-Type']).toBe('application/gzip');
    expect(options.body).toBe(file);
  });

  test('stage validates the staged flag instead of assuming it', async () => {
    mockedFetch.mockResolvedValue(fakeResponse({ json: { ...manifestPayload, staged: true } }));
    await expect(stageRestoreArchive(archiveFile())).resolves.toMatchObject({ staged: true, appVersion: '3.2.0' });

    mockedFetch.mockResolvedValue(fakeResponse({ json: manifestPayload }));
    await expect(stageRestoreArchive(archiveFile())).rejects.toThrow('unexpected staging result');

    mockedFetch.mockResolvedValue(fakeResponse({ json: { ...manifestPayload, staged: false } }));
    await expect(stageRestoreArchive(archiveFile())).rejects.toThrow('unexpected staging result');
  });

  test('stage maps the key-bearing refusal to offline guidance', async () => {
    mockedFetch.mockResolvedValue(fakeResponse({ ok: false, status: 409, json: { error: 'key_bearing_archive' } }));
    await expect(stageRestoreArchive(archiveFile())).rejects.toThrow('only supported offline');
  });

  test('oversize uploads are rejected before any request', async () => {
    const file = archiveFile();
    Object.defineProperty(file, 'size', { value: MAX_BACKUP_UPLOAD_BYTES + 1 });
    await expect(validateRestoreArchive(file)).rejects.toThrow('2 GiB');
    expect(mockedFetch).not.toHaveBeenCalled();
  });

  test('transport failures surface a connection message, not a raw TypeError', async () => {
    mockedFetch.mockRejectedValue(new TypeError('Failed to fetch'));
    await expect(getBackupStatus()).rejects.toThrow('could not be reached');
    await expect(discardStagedRestore()).rejects.toThrow('could not be reached');
    await expect(saveBackupConfig({ enabled: true, retentionCount: 3 })).rejects.toThrow('could not be reached');
  });

  test('discard issues DELETE against the staged endpoint', async () => {
    mockedFetch.mockResolvedValue(fakeResponse({ json: { staged: false } }));
    await discardStagedRestore();
    expect(mockedFetch).toHaveBeenCalledWith('system/backup/restore/staged', { method: 'DELETE' });
  });
});
