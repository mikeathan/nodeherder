package devices

import (
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Firmware summary schema and bounds (spec 156). These values are display-only
// last-known facts and never authorize commands.
const (
	// FirmwareSchemaVersion is the current persisted firmware summary shape.
	FirmwareSchemaVersion = 1
	// FirmwareStateUnknown is the neutral state before any update report or for
	// unrecognised Zigbee2MQTT state values.
	FirmwareStateUnknown = "unknown"
	// FirmwareStateIdle means no update is available or in progress.
	FirmwareStateIdle = "idle"
	// FirmwareStateAvailable means an update is available for the device.
	FirmwareStateAvailable = "available"
	// FirmwareStateScheduled means an update waits for the next device request.
	FirmwareStateScheduled = "scheduled"
	// FirmwareStateUpdating means an update is in progress.
	FirmwareStateUpdating = "updating"

	// FirmwareCheckStatusIdle marks no check in progress and no failed attempt.
	FirmwareCheckStatusIdle = "idle"
	// FirmwareCheckStatusChecking is a transient in-memory check in progress.
	FirmwareCheckStatusChecking = "checking"
	// FirmwareCheckStatusFailed marks the last completed check attempt failed.
	FirmwareCheckStatusFailed = "failed"

	// FirmwareCheckErrorTimeout reports no matching check response in time.
	FirmwareCheckErrorTimeout = "timeout"
	// FirmwareCheckErrorDeviceError reports a Zigbee2MQTT error response.
	FirmwareCheckErrorDeviceError = "device_error"
	// FirmwareCheckErrorInvalidResponse reports a malformed correlated response.
	FirmwareCheckErrorInvalidResponse = "invalid_response"

	// FirmwareUpdateRequestStateRequesting marks an accepted install request
	// awaiting device-report/response confirmation; transient only.
	FirmwareUpdateRequestStateRequesting = "requesting"
	// FirmwareUpdateRequestStateAborting marks an accepted abort request;
	// transient only.
	FirmwareUpdateRequestStateAborting = "aborting"
	// FirmwareUpdateRequestStateFailed marks a transient failed install/abort
	// request outcome; the persisted firmware state remains report-driven.
	FirmwareUpdateRequestStateFailed = "failed"

	// FirmwareUpdateActionUpdate identifies an install-request overlay.
	FirmwareUpdateActionUpdate = "update"
	// FirmwareUpdateActionAbort identifies an abort-request overlay.
	FirmwareUpdateActionAbort = "abort"

	// MaxFirmwareVersionRunes bounds one version string.
	MaxFirmwareVersionRunes = 64
	// MaxFirmwareSourceRunes bounds the check response source URL/path.
	MaxFirmwareSourceRunes = 2048
	// MaxFirmwareReleaseNotesRunes bounds release notes text.
	MaxFirmwareReleaseNotesRunes = 4000
	// MaxFirmwareMetadataRunes bounds manufacturer and model display strings.
	MaxFirmwareMetadataRunes = 120
	// MaxFirmwareRemainingSeconds bounds the estimated remaining update time.
	MaxFirmwareRemainingSeconds = 604800
)

// FirmwareSummary is the bounded, persisted last-known firmware/OTA state for
// one Zigbee device. Missing optional fields mean unknown, never zero or false.
// Check status "checking" is transient and must not be persisted.
type FirmwareSummary struct {
	Version          int            `json:"version"`
	OTASupported     bool           `json:"otaSupported"`
	Manufacturer     string         `json:"manufacturer,omitempty"`
	Model            string         `json:"model,omitempty"`
	State            string         `json:"state"`
	InstalledVersion string         `json:"installedVersion,omitempty"`
	LatestVersion    string         `json:"latestVersion,omitempty"`
	Progress         *float64       `json:"progress,omitempty"`
	RemainingSeconds *int           `json:"remainingSeconds,omitempty"`
	ReportReceivedAt string         `json:"reportReceivedAt,omitempty"`
	Check            *FirmwareCheck `json:"check,omitempty"`
	// UpdateRequest is a transient operation overlay for install/abort
	// requests (spec 157). It is broadcast on deviceUpdated and never persisted.
	UpdateRequest *FirmwareUpdateRequest `json:"updateRequest,omitempty"`
}

// FirmwareUpdateRequest is the transient install/abort request status overlay
// attached only to broadcast summaries, never to the stored device record.
type FirmwareUpdateRequest struct {
	State  string `json:"state"`
	Action string `json:"action,omitempty"`
	Error  string `json:"error,omitempty"`
}

// FirmwareCheck is the last completed check outcome or the transient checking
// marker. UpdateAvailable nil means no successful check result is known.
type FirmwareCheck struct {
	Status          string `json:"status"`
	CheckedAt       string `json:"checkedAt,omitempty"`
	UpdateAvailable *bool  `json:"updateAvailable,omitempty"`
	Downgrade       bool   `json:"downgrade,omitempty"`
	Source          string `json:"source,omitempty"`
	ReleaseNotes    string `json:"releaseNotes,omitempty"`
	Error           string `json:"error,omitempty"`
}

// Clone returns a deep copy of the summary, preserving nil for a nil receiver.
func (f *FirmwareSummary) Clone() *FirmwareSummary {
	if f == nil {
		return nil
	}
	copySummary := *f
	if f.Progress != nil {
		progress := *f.Progress
		copySummary.Progress = &progress
	}
	if f.RemainingSeconds != nil {
		remaining := *f.RemainingSeconds
		copySummary.RemainingSeconds = &remaining
	}
	if f.Check != nil {
		check := *f.Check
		if f.Check.UpdateAvailable != nil {
			available := *f.Check.UpdateAvailable
			check.UpdateAvailable = &available
		}
		copySummary.Check = &check
	}
	if f.UpdateRequest != nil {
		request := *f.UpdateRequest
		copySummary.UpdateRequest = &request
	}
	return &copySummary
}

// WithUpdateRequest returns a cloned summary (creating an empty unknown one
// when the receiver is nil) carrying the transient update overlay, or clearing
// it when request is nil.
func (f *FirmwareSummary) WithUpdateRequest(request *FirmwareUpdateRequest) *FirmwareSummary {
	summary := f.Clone()
	if summary == nil {
		summary = &FirmwareSummary{Version: FirmwareSchemaVersion, State: FirmwareStateUnknown}
	}
	if request == nil {
		summary.UpdateRequest = nil
		return summary
	}
	copied := *request
	summary.UpdateRequest = &copied
	return summary
}

// Checking returns a display copy whose check status is checking. It never
// mutates the receiver and must only be used for transient broadcasts.
func (f *FirmwareSummary) Checking() *FirmwareSummary {
	summary := f.Clone()
	if summary == nil {
		summary = &FirmwareSummary{Version: FirmwareSchemaVersion, State: FirmwareStateUnknown}
	}
	summary.Check = &FirmwareCheck{Status: FirmwareCheckStatusChecking}
	return summary
}

// GetFirmware returns a copy of the device's persisted firmware summary under
// the device lock, or nil when none has been recorded.
func (d *Device) GetFirmware() *FirmwareSummary {
	if d == nil {
		return nil
	}
	d.mutex.RLock()
	defer d.mutex.RUnlock()
	return d.Firmware.Clone()
}

// ApplyBridgeFirmware records OTA capability and descriptive metadata from a
// Zigbee2MQTT bridge definition. It creates a summary with unknown state when
// absent and reports whether anything changed. Text is bounded and control
// characters are removed; nil devices and empty presentations are ignored.
func (d *Device) ApplyBridgeFirmware(otaSupported bool, manufacturer string, model string) (*FirmwareSummary, bool) {
	if d == nil {
		return nil, false
	}
	manufacturer = boundedMetadataText(manufacturer)
	model = boundedMetadataText(model)

	d.mutex.Lock()
	defer d.mutex.Unlock()
	current := d.Firmware.Clone()
	if current == nil {
		current = &FirmwareSummary{Version: FirmwareSchemaVersion, State: FirmwareStateUnknown}
	}
	changed := false
	if current.Version != FirmwareSchemaVersion {
		current.Version = FirmwareSchemaVersion
		changed = true
	}
	if current.State == "" {
		current.State = FirmwareStateUnknown
		changed = true
	}
	if current.OTASupported != otaSupported {
		current.OTASupported = otaSupported
		changed = true
	}
	if current.Manufacturer != manufacturer {
		current.Manufacturer = manufacturer
		changed = true
	}
	if current.Model != model {
		current.Model = model
		changed = true
	}
	if changed {
		d.Firmware = current
	}
	return current.Clone(), changed
}

// SetFirmwareCheck stores a completed or failed check outcome on the device.
// Callers must never pass the transient checking status here; it is reserved
// for broadcast copies. The check is cloned and bounded, and the returned
// summary is a copy safe for broadcast/persistence.
func (d *Device) SetFirmwareCheck(check FirmwareCheck) (*FirmwareSummary, bool) {
	if d == nil {
		return nil, false
	}
	nCheck := SanitizeFirmwareCheck(check)

	d.mutex.Lock()
	defer d.mutex.Unlock()
	current := d.Firmware.Clone()
	if current == nil {
		current = &FirmwareSummary{Version: FirmwareSchemaVersion, State: FirmwareStateUnknown}
	}
	if current.Version != FirmwareSchemaVersion {
		current.Version = FirmwareSchemaVersion
	}
	if firmwareChecksEqual(current.Check, &nCheck) {
		return current.Clone(), false
	}
	current.Check = &nCheck
	d.Firmware = current
	return current.Clone(), true
}

// MergeFirmwareReport applies the top-level Zigbee2MQTT "update" object to the
// device's firmware summary, merging partial fields and returning a copy. It
// reports false when the value is malformed, carries no recognised field, or
// changes nothing. now supplies the report timestamp (UTC RFC3339).
func (d *Device) MergeFirmwareReport(raw any, now time.Time) (*FirmwareSummary, bool) {
	if d == nil {
		return nil, false
	}
	report, ok := parseFirmwareReport(raw)
	if !ok {
		return d.GetFirmware(), false
	}

	d.mutex.Lock()
	defer d.mutex.Unlock()
	current := d.Firmware.Clone()
	if current == nil {
		current = &FirmwareSummary{Version: FirmwareSchemaVersion, State: FirmwareStateUnknown}
	}
	changed := applyFirmwareReport(current, report)
	if !changed {
		return current.Clone(), false
	}
	current.Version = FirmwareSchemaVersion
	current.ReportReceivedAt = now.UTC().Format(time.RFC3339)
	d.Firmware = current
	return current.Clone(), true
}

type firmwareReport struct {
	hasState     bool
	state        string
	hasInstalled bool
	installed    string
	hasLatest    bool
	latest       string
	hasProgress  bool
	progress     float64
	hasRemaining bool
	remaining    int
}

func parseFirmwareReport(raw any) (firmwareReport, bool) {
	object, ok := raw.(map[string]any)
	if !ok {
		return firmwareReport{}, false
	}
	var report firmwareReport
	if value, exists := object["state"]; exists {
		if state, ok := normalizeFirmwareState(value); ok {
			report.hasState = true
			report.state = state
		}
	}
	if value, exists := object["installed_version"]; exists {
		if version, ok := normalizeVersion(value); ok {
			report.hasInstalled = true
			report.installed = version
		}
	}
	if value, exists := object["latest_version"]; exists {
		if version, ok := normalizeVersion(value); ok {
			report.hasLatest = true
			report.latest = version
		}
	}
	if value, exists := object["progress"]; exists {
		if progress, ok := normalizeProgress(value); ok {
			report.hasProgress = true
			report.progress = progress
		}
	}
	if value, exists := object["remaining"]; exists {
		if remaining, ok := normalizeRemaining(value); ok {
			report.hasRemaining = true
			report.remaining = remaining
		}
	}
	return report, report.hasState || report.hasInstalled || report.hasLatest || report.hasProgress || report.hasRemaining
}

func applyFirmwareReport(summary *FirmwareSummary, report firmwareReport) bool {
	changed := false
	if report.hasState && summary.State != report.state {
		summary.State = report.state
		changed = true
	}
	if report.hasInstalled && summary.InstalledVersion != report.installed {
		// A changed firmware image invalidates the previous check result; clear
		// it so an old "update available" note cannot sit beside an updated version.
		if summary.InstalledVersion != "" && summary.Check != nil {
			summary.Check = nil
			changed = true
		}
		summary.InstalledVersion = report.installed
		changed = true
	}
	if report.hasLatest && summary.LatestVersion != report.latest {
		summary.LatestVersion = report.latest
		changed = true
	}

	// Progress and remaining time only have meaning while updating; any other
	// state clears stale values so they are never shown after completion.
	if summary.State != FirmwareStateUpdating {
		if summary.Progress != nil {
			summary.Progress = nil
			changed = true
		}
		if summary.RemainingSeconds != nil {
			summary.RemainingSeconds = nil
			changed = true
		}
		return changed
	}
	if report.hasProgress && (summary.Progress == nil || *summary.Progress != report.progress) {
		progress := report.progress
		summary.Progress = &progress
		changed = true
	}
	if report.hasRemaining && (summary.RemainingSeconds == nil || *summary.RemainingSeconds != report.remaining) {
		remaining := report.remaining
		summary.RemainingSeconds = &remaining
		changed = true
	}
	return changed
}

func normalizeFirmwareState(value any) (string, bool) {
	text, ok := value.(string)
	if !ok {
		return "", false
	}
	state := strings.ToLower(strings.TrimSpace(text))
	if state == "" {
		return "", false
	}
	switch state {
	case FirmwareStateIdle, FirmwareStateAvailable, FirmwareStateScheduled, FirmwareStateUpdating:
		return state, true
	default:
		// Future or malformed states are neutral: never imply an update.
		return FirmwareStateUnknown, true
	}
}

func normalizeVersion(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		text := strings.TrimSpace(typed)
		if text == "" || utf8.RuneCountInString(text) > MaxFirmwareVersionRunes || hasControl(text) {
			return "", false
		}
		return text, true
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) {
			return "", false
		}
		text := strconv.FormatFloat(typed, 'f', -1, 64)
		if utf8.RuneCountInString(text) > MaxFirmwareVersionRunes {
			return "", false
		}
		return text, true
	case int:
		return strconv.Itoa(typed), true
	case int64:
		return strconv.FormatInt(typed, 10), true
	default:
		return "", false
	}
}

func normalizeProgress(value any) (float64, bool) {
	number, ok := finiteNumber(value)
	if !ok || number < 0 || number > 100 {
		return 0, false
	}
	return number, true
}

func normalizeRemaining(value any) (int, bool) {
	number, ok := finiteNumber(value)
	if !ok || number < 0 || number > MaxFirmwareRemainingSeconds {
		return 0, false
	}
	return int(math.Round(number)), true
}

func finiteNumber(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) {
			return 0, false
		}
		return typed, true
	case float32:
		number := float64(typed)
		if math.IsNaN(number) || math.IsInf(number, 0) {
			return 0, false
		}
		return number, true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case int32:
		return float64(typed), true
	case uint:
		return float64(typed), true
	case uint64:
		return float64(typed), true
	default:
		return 0, false
	}
}

// SanitizeFirmwareCheck bounds check text, normalizes status/error categories
// and clears result metadata on failed checks. The checking status is transient
// and is never a valid stored check state.
func SanitizeFirmwareCheck(check FirmwareCheck) FirmwareCheck {
	switch check.Status {
	case FirmwareCheckStatusIdle, FirmwareCheckStatusFailed:
	default:
		// Only completed/failed results are persisted; unknown/checking values
		// collapse to idle so transient status can never be written by accident.
		check.Status = FirmwareCheckStatusIdle
	}
	switch check.Error {
	case "", FirmwareCheckErrorTimeout, FirmwareCheckErrorDeviceError, FirmwareCheckErrorInvalidResponse:
	default:
		check.Error = FirmwareCheckErrorDeviceError
	}
	check.Source = boundedSingleLine(check.Source, MaxFirmwareSourceRunes)
	check.ReleaseNotes = boundedText(check.ReleaseNotes, MaxFirmwareReleaseNotesRunes)
	if check.CheckedAt != "" && !validTimestamp(check.CheckedAt) {
		check.CheckedAt = ""
	}
	if check.Status != FirmwareCheckStatusFailed {
		check.Error = ""
	}
	if check.Status == FirmwareCheckStatusFailed {
		check.UpdateAvailable = nil
		check.Downgrade = false
		check.Source = ""
		check.ReleaseNotes = ""
	}
	return check
}

func boundedMetadataText(value string) string {
	return boundedSingleLine(value, MaxFirmwareMetadataRunes)
}

func boundedSingleLine(value string, max int) string {
	value = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, value)
	return truncateRunes(strings.TrimSpace(value), max)
}

// boundedText strips control characters and enforces a rune limit. Invalid text
// is truncated rather than rejected so one odd release note never hides a check.
func boundedText(value string, max int) string {
	value = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r' {
			return -1
		}
		return r
	}, value)
	return truncateRunes(strings.TrimSpace(value), max)
}

func truncateRunes(value string, max int) string {
	if max <= 0 || utf8.RuneCountInString(value) <= max {
		return value
	}
	runes := []rune(value)
	return string(runes[:max])
}

func hasControl(value string) bool {
	for _, r := range value {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func validTimestamp(value string) bool {
	_, err := time.Parse(time.RFC3339, value)
	return err == nil
}

func firmwareChecksEqual(a *FirmwareCheck, b *FirmwareCheck) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Status != b.Status || a.CheckedAt != b.CheckedAt || a.Downgrade != b.Downgrade ||
		a.Source != b.Source || a.ReleaseNotes != b.ReleaseNotes || a.Error != b.Error {
		return false
	}
	if (a.UpdateAvailable == nil) != (b.UpdateAvailable == nil) {
		return false
	}
	if a.UpdateAvailable != nil && *a.UpdateAvailable != *b.UpdateAvailable {
		return false
	}
	return true
}
