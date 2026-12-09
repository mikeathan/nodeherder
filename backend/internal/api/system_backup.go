package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"node-herder/internal/backup"
	"node-herder/internal/ratelimiter"
	"node-herder/models/settings"
	"node-herder/utils"
	"os"
	"regexp"
	"strings"
	"time"
)

var archiveFilenameUnsafe = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// NewSystemBackupHandler streams a consistent household archive. The route is protected by
// the session middleware; a concurrent request is told to retry rather than sharing
// snapshot state, and a pre-stream failure is classified without exposing paths.
func NewSystemBackupHandler(service *backup.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		archive, err := service.Prepare()
		if errors.Is(err, backup.ErrBusy) {
			http.Error(w, "a backup is already running", http.StatusConflict)
			return
		}
		if err != nil {
			utils.LogErrorf("backup unavailable: %v", err)
			http.Error(w, "backup is temporarily unavailable", http.StatusServiceUnavailable)
			return
		}
		defer archive.Close()

		version := archiveFilenameUnsafe.ReplaceAllString(service.Version(), "_")
		filename := fmt.Sprintf("nodeherder-backup-%s-%s.tar.gz", version, time.Now().UTC().Format("20060102T150405Z"))
		w.Header().Set("Content-Type", "application/gzip")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		if err := archive.StreamTo(w); err != nil {
			// Headers are already sent; aborting the body is the only truthful signal. The
			// client keeps a truncated file, which restore rejects as an incomplete tar stream.
			utils.LogErrorf("backup stream failed: %v", err)
		}
	}
}

// MaxBackupUploadBytes bounds restore uploads (spec 103 Q4). The archive
// extraction ceiling inside backup.Restore (32 GiB) remains the integrity
// bound; this is the transport bound for one HTTP upload.
const MaxBackupUploadBytes = 2 << 30

// BackupMaintenance bundles the dependencies of the spec 103 backup routes:
// status, schedule configuration, and validate/stage/discard restore uploads.
// DataDir is the hub data directory; archives live under its backups/ folder.
// Validate and stage carry separate rate limiters: one shared token would make
// the normal validate → confirm → stage flow self-throttle (spec 103 review M1).
// UploadLimit overrides MaxBackupUploadBytes when positive (tests).
type BackupMaintenance struct {
	Scheduler       *backup.Scheduler
	Config          *settings.AppConfigCache
	ValidateLimiter *ratelimiter.WindowRateLimiter
	StageLimiter    *ratelimiter.WindowRateLimiter
	UploadLimit     int64
	DataDir         string
}

// NewBackupMaintenance builds the maintenance bundle. Scheduler and limiters
// may be nil in tests that exercise only configuration persistence; DataDir
// must be set.
func NewBackupMaintenance(scheduler *backup.Scheduler, config *settings.AppConfigCache, validateLimiter, stageLimiter *ratelimiter.WindowRateLimiter, dataDir string) *BackupMaintenance {
	return &BackupMaintenance{
		Scheduler:       scheduler,
		Config:          config,
		ValidateLimiter: validateLimiter,
		StageLimiter:    stageLimiter,
		DataDir:         dataDir,
	}
}

func (m *BackupMaintenance) backupsDir() string {
	return backup.BackupsDir(m.DataDir)
}

// BackupScheduleStatus is the schedule portion of the status response. Times
// are RFC3339 UTC or null; no filesystem paths are exposed.
type BackupScheduleStatus struct {
	Enabled        bool    `json:"enabled"`
	RetentionCount int     `json:"retentionCount"`
	Running        bool    `json:"running"`
	LastRunAt      *string `json:"lastRunAt"`
	NextRunAt      *string `json:"nextRunAt"`
	LastError      string  `json:"lastError"`
	ScheduledCount int     `json:"scheduledCount"`
}

// BackupStagedStatus reports staged-restore presence without paths.
type BackupStagedStatus struct {
	Present     bool `json:"present"`
	FailedCount int  `json:"failedCount"`
}

// BackupStatusResponse composes schedule and staged-restore state for the
// Storage settings Backup card.
type BackupStatusResponse struct {
	Schedule      BackupScheduleStatus `json:"schedule"`
	StagedRestore BackupStagedStatus   `json:"stagedRestore"`
}

// NewBackupStatusHandler reports schedule state and staged-restore presence.
func NewBackupStatusHandler(m *BackupMaintenance) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		schedule := BackupScheduleStatus{
			RetentionCount: settings.DefaultBackupRetentionCount,
		}
		if m.Scheduler != nil {
			state := m.Scheduler.State()
			schedule = BackupScheduleStatus{
				Enabled:        state.Enabled,
				RetentionCount: state.RetentionCount,
				Running:        state.Running,
				LastRunAt:      formatBackupTime(state.LastRunAt),
				NextRunAt:      formatBackupTime(state.NextRunAt),
				LastError:      state.LastError,
				ScheduledCount: state.ScheduledCount,
			}
		} else if m.Config != nil {
			cfg := m.Config.LoadBackupConfig()
			schedule.Enabled = cfg.Enabled
			schedule.RetentionCount = cfg.RetentionCount
		}

		staged := BackupStagedStatus{}
		if _, err := os.Stat(backup.StagedRestorePath(m.DataDir)); err == nil {
			staged.Present = true
		}
		if entries, err := os.ReadDir(m.backupsDir()); err == nil {
			for _, entry := range entries {
				if strings.HasPrefix(entry.Name(), backup.StagedRestoreFailedPrefix) {
					staged.FailedCount++
				}
			}
		}

		writeBackupJSON(w, http.StatusOK, BackupStatusResponse{Schedule: schedule, StagedRestore: staged})
	}
}

// BackupConfigRequest is the schedule-settings save payload. Pointer fields
// let the handler distinguish a missing field from a zero value (the OpenAPI
// schema marks both required).
type BackupConfigRequest struct {
	Enabled        *bool `json:"enabled"`
	RetentionCount *int  `json:"retentionCount"`
}

// NewBackupConfigHandler persists schedule settings and re-arms the scheduler.
func NewBackupConfigHandler(m *BackupMaintenance) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request BackupConfigRequest
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil || request.Enabled == nil || request.RetentionCount == nil {
			writeBackupError(w, http.StatusBadRequest, "invalid_backup_config")
			return
		}
		config := &settings.BackupConfig{
			Enabled:        *request.Enabled,
			RetentionCount: *request.RetentionCount,
		}
		if err := settings.ValidateBackupConfig(config); err != nil {
			writeBackupError(w, http.StatusBadRequest, "invalid_backup_config")
			return
		}
		if m.Config == nil {
			writeBackupError(w, http.StatusServiceUnavailable, "backup_config_unavailable")
			return
		}
		if err := m.Config.SaveBackupConfig(config); err != nil {
			utils.LogErrorf("backup config save failed: %v", err)
			writeBackupError(w, http.StatusInternalServerError, "backup_config_save_failed")
			return
		}
		if m.Scheduler != nil {
			m.Scheduler.Apply(backup.ScheduleConfig{
				Enabled:        config.Enabled,
				RetentionCount: config.RetentionCount,
			})
		}
		writeBackupJSON(w, http.StatusOK, BackupConfigResponse{
			Enabled:        config.Enabled,
			RetentionCount: config.RetentionCount,
		})
	}
}

// BackupConfigResponse echoes the persisted schedule settings.
type BackupConfigResponse struct {
	Enabled        bool `json:"enabled"`
	RetentionCount int  `json:"retentionCount"`
}

// BackupManifestSummary describes a validated archive for the confirmation
// dialog. It carries no household data beyond what the manifest itself holds.
type BackupManifestSummary struct {
	ArchiveVersion int      `json:"archiveVersion"`
	AppVersion     string   `json:"appVersion"`
	CreatedAt      string   `json:"createdAt"`
	IncludeKeys    bool     `json:"includeKeys"`
	Sources        []string `json:"sources"`
}

// BackupStageResponse reports a staged restore awaiting the next restart.
type BackupStageResponse struct {
	BackupManifestSummary
	Staged bool `json:"staged"`
}

// NewBackupRestoreValidateHandler streams an uploaded archive to a temp file,
// validates it with the shared restore rules, reports the manifest summary and
// deletes the temp file. Key-bearing archives are refused (409): keys stay an
// offline-CLI concern (spec 103).
func NewBackupRestoreValidateHandler(m *BackupMaintenance) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		summary, tempPath, ok := m.validateUpload(w, r, m.ValidateLimiter)
		if !ok {
			return
		}
		defer func() { _ = os.Remove(tempPath) }()
		writeBackupJSON(w, http.StatusOK, summary)
	}
}

// NewBackupRestoreStageHandler validates an uploaded archive like the validate
// handler, then atomically stages it for application at the next backend start.
func NewBackupRestoreStageHandler(m *BackupMaintenance) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		summary, tempPath, ok := m.validateUpload(w, r, m.StageLimiter)
		if !ok {
			return
		}
		stagedPath := backup.StagedRestorePath(m.DataDir)
		if err := os.Rename(tempPath, stagedPath); err != nil {
			_ = os.Remove(tempPath)
			utils.LogErrorf("stage restore archive failed: %v", err)
			writeBackupError(w, http.StatusInternalServerError, "stage_failed")
			return
		}
		if err := syncBackupDirectory(m.backupsDir()); err != nil {
			utils.LogWarnf("sync staged restore directory failed: %v", err)
		}
		writeBackupJSON(w, http.StatusOK, BackupStageResponse{BackupManifestSummary: summary, Staged: true})
	}
}

// NewBackupRestoreDiscardHandler removes any staged restore archive. It is
// idempotent: discarding when nothing is staged still succeeds.
func NewBackupRestoreDiscardHandler(m *BackupMaintenance) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		stagedPath := backup.StagedRestorePath(m.DataDir)
		if err := os.Remove(stagedPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			utils.LogErrorf("discard staged restore failed: %v", err)
			writeBackupError(w, http.StatusInternalServerError, "discard_failed")
			return
		}
		if err := syncBackupDirectory(m.backupsDir()); err != nil {
			utils.LogWarnf("sync backups directory after discard failed: %v", err)
		}
		writeBackupJSON(w, http.StatusOK, map[string]bool{"staged": false})
	}
}

// validateUpload streams the request body to a temp file under the upload cap,
// runs full archive validation, and classifies failures with bounded errors.
// On success the caller owns the temp file at the returned path. The limiter
// argument is the per-endpoint limiter (validate/stage are independent).
func (m *BackupMaintenance) validateUpload(w http.ResponseWriter, r *http.Request, limiter *ratelimiter.WindowRateLimiter) (BackupManifestSummary, string, bool) {
	if limiter != nil && !limiter.Allow() {
		writeBackupError(w, http.StatusTooManyRequests, "too_many_requests")
		return BackupManifestSummary{}, "", false
	}
	if err := os.MkdirAll(m.backupsDir(), 0o755); err != nil {
		utils.LogErrorf("create backups directory for upload: %v", err)
		writeBackupError(w, http.StatusInternalServerError, "upload_unavailable")
		return BackupManifestSummary{}, "", false
	}
	temp, err := os.CreateTemp(m.backupsDir(), ".upload-*")
	if err != nil {
		utils.LogErrorf("create restore upload temp file: %v", err)
		writeBackupError(w, http.StatusInternalServerError, "upload_unavailable")
		return BackupManifestSummary{}, "", false
	}
	tempPath := temp.Name()
	cleanup := func() {
		_ = temp.Close()
		_ = os.Remove(tempPath)
	}
	limit := m.UploadLimit
	if limit <= 0 {
		limit = MaxBackupUploadBytes
	}
	if _, err := io.Copy(temp, http.MaxBytesReader(w, r.Body, limit)); err != nil {
		cleanup()
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeBackupError(w, http.StatusRequestEntityTooLarge, "archive_too_large")
			return BackupManifestSummary{}, "", false
		}
		utils.LogErrorf("read restore upload: %v", err)
		writeBackupError(w, http.StatusBadRequest, "invalid_archive")
		return BackupManifestSummary{}, "", false
	}
	if err := temp.Sync(); err != nil {
		cleanup()
		utils.LogErrorf("sync restore upload: %v", err)
		writeBackupError(w, http.StatusInternalServerError, "upload_unavailable")
		return BackupManifestSummary{}, "", false
	}
	if err := temp.Close(); err != nil {
		_ = os.Remove(tempPath)
		utils.LogErrorf("close restore upload: %v", err)
		writeBackupError(w, http.StatusInternalServerError, "upload_unavailable")
		return BackupManifestSummary{}, "", false
	}

	manifest, hasKeys, err := backup.ValidateArchive(tempPath)
	if err != nil {
		_ = os.Remove(tempPath)
		utils.LogInfof("restore upload rejected: %v", err)
		writeBackupError(w, http.StatusBadRequest, "invalid_archive")
		return BackupManifestSummary{}, "", false
	}
	if manifest.IncludeKeys || hasKeys {
		_ = os.Remove(tempPath)
		writeBackupError(w, http.StatusConflict, "key_bearing_archive")
		return BackupManifestSummary{}, "", false
	}
	sources := manifest.Sources
	if sources == nil {
		// Normalise: Go validation accepts a manifest without sources, but the
		// browser contract requires an array (spec 103 review).
		sources = []string{}
	}
	summary := BackupManifestSummary{
		ArchiveVersion: manifest.ArchiveVersion,
		AppVersion:     manifest.AppVersion,
		CreatedAt:      manifest.CreatedAt,
		IncludeKeys:    manifest.IncludeKeys,
		Sources:        sources,
	}
	return summary, tempPath, true
}

func formatBackupTime(value *time.Time) *string {
	if value == nil {
		return nil
	}
	formatted := value.UTC().Format(time.RFC3339)
	return &formatted
}

func syncBackupDirectory(dir string) error {
	// #nosec G304 -- dir is the configured backups directory under DATA_DIR.
	handle, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer func() { _ = handle.Close() }()
	return handle.Sync()
}

func writeBackupJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeBackupError(w http.ResponseWriter, status int, category string) {
	writeBackupJSON(w, status, map[string]string{"error": category})
}
