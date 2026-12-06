package api

import (
	"errors"
	"fmt"
	"net/http"
	"node-herder/internal/backup"
	"node-herder/utils"
	"regexp"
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
