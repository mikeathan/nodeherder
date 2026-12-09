/*
 * Backup maintenance access (spec 103, FEAT-05). Every route is protected by the
 * hub session. Downloads buffer the archive as a blob so the live endpoint's
 * 409/503 failures stay inline instead of navigating the page away; uploads
 * stream the chosen file with fetch (no multipart convention exists yet).
 * This module owns payload validation at the browser boundary and object-URL
 * cleanup, mirroring services/logs.ts.
 */
import { fetchWithAuth } from '@/contracts/api';

/** Schedule portion of GET /system/backup/status. Times are RFC3339 UTC or null. */
export type BackupScheduleStatus = {
  enabled: boolean;
  retentionCount: number;
  running: boolean;
  lastRunAt: string | null;
  nextRunAt: string | null;
  lastError: string;
  scheduledCount: number;
};

/** Staged-restore portion of the status payload; counts/presence only, no paths. */
export type BackupStagedStatus = { present: boolean; failedCount: number };

/** Full GET /system/backup/status payload. */
export type BackupStatus = {
  schedule: BackupScheduleStatus;
  stagedRestore: BackupStagedStatus;
};

/** Persisted schedule settings echoed by the config save. */
export type BackupConfig = { enabled: boolean; retentionCount: number };

/** Manifest summary of a validated archive, shown before staging confirmation. */
export type BackupManifestSummary = {
  archiveVersion: number;
  appVersion: string;
  createdAt: string;
  includeKeys: boolean;
  sources: string[];
};

/** Stage response: the validated summary plus the staged flag. */
export type BackupStageResult = BackupManifestSummary & { staged: boolean };

/** Client-side mirror of the backend transport cap for restore uploads. */
export const MAX_BACKUP_UPLOAD_BYTES = 2 * 1024 * 1024 * 1024;

/** Retention bounds mirrored from the backend settings validation. */
export const BACKUP_RETENTION_MIN = 1;
export const BACKUP_RETENTION_MAX = 30;

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null;
}

function isTimeOrNull(value: unknown): boolean {
  return value === null || (typeof value === 'string' && Number.isFinite(Date.parse(value)));
}

function isScheduleStatus(value: unknown): value is BackupScheduleStatus {
  if (!isRecord(value)) return false;
  return (
    typeof value.enabled === 'boolean' &&
    typeof value.retentionCount === 'number' &&
    typeof value.running === 'boolean' &&
    isTimeOrNull(value.lastRunAt) &&
    isTimeOrNull(value.nextRunAt) &&
    typeof value.lastError === 'string' &&
    typeof value.scheduledCount === 'number'
  );
}

function isStagedStatus(value: unknown): value is BackupStagedStatus {
  return isRecord(value) && typeof value.present === 'boolean' && typeof value.failedCount === 'number';
}

function isManifestSummary(value: unknown): value is BackupManifestSummary {
  return (
    isRecord(value) &&
    typeof value.archiveVersion === 'number' &&
    typeof value.appVersion === 'string' &&
    typeof value.createdAt === 'string' &&
    typeof value.includeKeys === 'boolean' &&
    Array.isArray(value.sources) &&
    value.sources.every((source) => typeof source === 'string')
  );
}

/**
 * Reads a bounded `{error}` category from a JSON failure body, returning an
 * empty string when the body is not that shape (the download route replies
 * with plain text, for example).
 */
async function errorCategory(response: Response): Promise<string> {
  try {
    const payload: unknown = await response.clone().json();
    if (isRecord(payload) && typeof payload.error === 'string') return payload.error;
  } catch {
    // Plain-text failures fall through to the status-based message.
  }
  return '';
}

/** Builds the user-facing message for a failed backup request. */
async function failureMessage(response: Response, busyText: string, fallback: string): Promise<string> {
  const category = await errorCategory(response);
  if (category === 'too_many_requests') return 'Too many attempts. Wait a moment and try again.';
  if (category === 'key_bearing_archive') {
    return 'That archive includes managed keyrings. Restoring keys is only supported offline with the -restore command.';
  }
  if (category === 'invalid_archive') return 'That file is not a valid NodeHerder backup archive.';
  if (category === 'archive_too_large') return 'That archive is larger than the 2 GiB upload limit.';
  if (response.status === 409) return busyText;
  return `${fallback} (${response.status})`;
}

/** Extracts the download filename from Content-Disposition, with a safe fallback. */
export function backupDownloadFilename(disposition: string | null): string {
  const match = disposition?.match(/filename="?([^";]+)"?/);
  const name = match?.[1]?.split(/[\\/]/).pop();
  return name && name !== '.' && name !== '..' ? name : 'nodeherder-backup.tar.gz';
}

/**
 * Downloads one live backup archive and saves it under the hub-provided
 * filename. Resolves with the saved filename; rejects with a user-facing
 * message on busy (409), unavailable (503) or transport failure. The archive
 * is buffered in memory as a blob (spec 103 Q3).
 */
export async function downloadBackup(): Promise<string> {
  let response: Response;
  try {
    response = await fetchWithAuth('system/backup', { method: 'GET' });
  } catch {
    throw new Error('The backup could not be downloaded. Check the connection to the hub.');
  }
  if (!response.ok) {
    if (response.status === 409) throw new Error('Another backup is already running. Try again in a moment.');
    if (response.status === 503) throw new Error('Backup is temporarily unavailable. Try again in a moment.');
    throw new Error(await failureMessage(response, 'Another backup is already running. Try again in a moment.', 'The hub could not create the backup.'));
  }
  const filename = backupDownloadFilename(response.headers.get('content-disposition'));
  const blob = await response.blob();
  const url = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = url;
  link.download = filename;
  link.click();
  // Defer revocation: some browsers cancel a download if its blob URL is
  // revoked synchronously after click(). A macrotask keeps the tested
  // Chromium flow working and is safe elsewhere.
  setTimeout(() => URL.revokeObjectURL(url), 0);
  return filename;
}

/** fetchWithAuth with transport failures mapped to a user-facing connection message. */
async function fetchBackup(endpoint: string, options: Parameters<typeof fetchWithAuth>[1]): Promise<Response> {
  try {
    return await fetchWithAuth(endpoint, options);
  } catch {
    throw new Error('The hub could not be reached. Check the connection and try again.');
  }
}

/** Reads backup schedule and staged-restore status, validating the payload shape. */
export async function getBackupStatus(): Promise<BackupStatus> {
  const response = await fetchBackup('system/backup/status', { method: 'GET' });
  if (!response.ok) throw new Error(await failureMessage(response, '', 'Backup status could not be read.'));
  const payload: unknown = await response.json();
  if (!isRecord(payload) || !isScheduleStatus(payload.schedule) || !isStagedStatus(payload.stagedRestore)) {
    throw new Error('The hub returned an unexpected backup status.');
  }
  return { schedule: payload.schedule, stagedRestore: payload.stagedRestore };
}

/**
 * Persists scheduled-backup settings and returns the saved values. The caller
 * validates bounds first for inline field errors; the hub re-validates.
 */
export async function saveBackupConfig(config: BackupConfig): Promise<BackupConfig> {
  const response = await fetchBackup('system/backup/config', {
    method: 'POST',
    body: JSON.stringify(config),
  });
  if (!response.ok) throw new Error(await failureMessage(response, '', 'Backup settings could not be saved.'));
  const payload: unknown = await response.json();
  if (!isRecord(payload) || typeof payload.enabled !== 'boolean' || typeof payload.retentionCount !== 'number') {
    throw new Error('The hub returned an unexpected backup configuration.');
  }
  return { enabled: payload.enabled, retentionCount: payload.retentionCount };
}

/**
 * Streams one archive file to the validation endpoint and returns its manifest
 * summary. Nothing is staged; the temp copy on the hub is deleted after checks.
 */
export async function validateRestoreArchive(file: File): Promise<BackupManifestSummary> {
  const payload = await uploadRestoreArchive(file, 'system/backup/restore/validate');
  if (!isManifestSummary(payload)) {
    throw new Error('The hub returned an unexpected archive summary.');
  }
  return payload;
}

/**
 * Streams one archive file to the staging endpoint. Validation repeats
 * server-side; on success the archive waits for the next backend start. The
 * response's staged flag is validated, not assumed.
 */
export async function stageRestoreArchive(file: File): Promise<BackupStageResult> {
  const payload = await uploadRestoreArchive(file, 'system/backup/restore/stage');
  const staged = isRecord(payload) ? payload.staged : undefined;
  if (!isManifestSummary(payload) || staged !== true) {
    throw new Error('The hub returned an unexpected staging result.');
  }
  return { ...payload, staged: true };
}

/** Shared validate/stage upload: enforces the client size cap before sending and returns the raw payload for endpoint-specific validation. */
async function uploadRestoreArchive(file: File, endpoint: string): Promise<unknown> {
  if (file.size > MAX_BACKUP_UPLOAD_BYTES) {
    throw new Error('That archive is larger than the 2 GiB upload limit.');
  }
  let response: Response;
  try {
    response = await fetchWithAuth(endpoint, {
      method: 'POST',
      headers: { 'Content-Type': 'application/gzip' },
      body: file,
    });
  } catch {
    throw new Error('The archive could not be uploaded. Check the connection to the hub.');
  }
  if (!response.ok) {
    throw new Error(await failureMessage(response, '', 'The archive could not be checked.'));
  }
  return response.json();
}

/** Discards any staged restore archive. Idempotent on the hub. */
export async function discardStagedRestore(): Promise<void> {
  const response = await fetchBackup('system/backup/restore/staged', { method: 'DELETE' });
  if (!response.ok) throw new Error(await failureMessage(response, '', 'The staged restore could not be discarded.'));
}
