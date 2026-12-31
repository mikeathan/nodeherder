package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"node-herder/internal/auth"
	"node-herder/models/settings"
)

// DeviceGroupsLayouts is the handler's revisioned group-allocation boundary; persistence
// belongs to the settings cache.
type DeviceGroupsLayouts interface {
	LoadDeviceGroups() (settings.DeviceGroupsLayout, error)
	SaveDeviceGroups(settings.DeviceGroupsLayout, string) (settings.DeviceGroupsLayout, error)
}

type groupsEnvelope struct {
	Data  *settings.DeviceGroupsLayout `json:"data"`
	Error *settings.HomeError          `json:"error"`
}

func groupsJSON(w http.ResponseWriter, status int, layout *settings.DeviceGroupsLayout, failure *settings.HomeError) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, no-store")
	if layout != nil {
		w.Header().Set("ETag", layout.ETag)
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(groupsEnvelope{Data: layout, Error: failure})
}

func groupsError(w http.ResponseWriter, err error) {
	var failure *settings.HomeError
	if !errors.As(err, &failure) {
		failure = &settings.HomeError{Code: "storage_error", Message: "Device groups could not be loaded or saved. Try again shortly."}
	}
	status := http.StatusBadRequest
	switch failure.Code {
	case "unauthorized":
		status = http.StatusUnauthorized
	case "csrf_rejected":
		status = http.StatusForbidden
	case "precondition_required":
		status = http.StatusPreconditionRequired
	case "revision_conflict", "unsupported_version":
		status = http.StatusConflict
	case "storage_error", "service_unavailable":
		status = http.StatusServiceUnavailable
	}
	groupsJSON(w, status, nil, failure)
}

// NewDeviceGroupsHandler protects local Device-group configuration with the same session,
// CSRF marker, bounded-body and If-Match revision semantics as Home. GET is read-only; PUT
// admits newly assigned device IDs and persists Device groups atomically without touching Home sections.
func NewDeviceGroupsHandler(layouts DeviceGroupsLayouts, devices HomeDevices) http.Handler {
	allowed := allowedOriginsMap()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		if _, ok := auth.GetUserFromContext(r); !ok {
			groupsError(w, &settings.HomeError{Code: "unauthorized", Message: "Sign in to use Device groups."})
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodPut {
			w.Header().Set("Allow", "GET, PUT")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Method == http.MethodPut {
			if cookie, err := r.Cookie(auth.CookieNameSession); err == nil && cookie.Value != "" {
				origin := r.Header.Get("Origin")
				if origin == "" || origin == "null" || !allowed[origin] || r.Header.Get("X-NodeHerder-Request") != "1" {
					groupsError(w, &settings.HomeError{Code: "csrf_rejected", Message: "Reload Device groups from the configured NodeHerder address before editing."})
					return
				}
			}
		}
		current, err := layouts.LoadDeviceGroups()
		if err != nil {
			groupsError(w, err)
			return
		}
		if r.Method == http.MethodGet {
			groupsJSON(w, http.StatusOK, &current, nil)
			return
		}
		expected := r.Header.Get("If-Match")
		if expected == "" {
			groupsError(w, &settings.HomeError{Code: "precondition_required", Message: "Reload Device groups before saving them."})
			return
		}
		if expected != current.ETag {
			groupsError(w, &settings.HomeError{Code: "revision_conflict", Message: "Device groups changed in another session. Reload and try again."})
			return
		}
		var proposal settings.DeviceGroupsLayout
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err = decoder.Decode(&proposal); err != nil {
			groupsError(w, &settings.HomeError{Code: "invalid_input", Message: "Send one valid Groups layout."})
			return
		}
		var extra any
		if decoder.Decode(&extra) != io.EOF {
			groupsError(w, &settings.HomeError{Code: "invalid_input", Message: "Send one Groups layout object."})
			return
		}
		if err = proposal.Validate(); err == nil {
			err = admitGroupDevices(proposal, current, devices)
		}
		if err != nil {
			groupsError(w, err)
			return
		}
		saved, err := layouts.SaveDeviceGroups(proposal, expected)
		if err != nil {
			groupsError(w, err)
			return
		}
		groupsJSON(w, http.StatusOK, &saved, nil)
	})
}

// admitGroupDevices validates newly assigned devices while allowing already accepted stale
// assignments to remain until the operator removes them; removing a device never blocks a save.
func admitGroupDevices(proposal, current settings.DeviceGroupsLayout, devices HomeDevices) error {
	accepted := make(map[string]bool, len(current.Assignments))
	for deviceID := range current.Assignments {
		accepted[deviceID] = true
	}
	for deviceID := range proposal.Assignments {
		if accepted[deviceID] {
			continue
		}
		if devices == nil {
			return &settings.HomeError{Code: "invalid_input", Message: "That device is unavailable."}
		}
		device, err := devices.FindDeviceById(deviceID)
		if err != nil || device == nil {
			return &settings.HomeError{Code: "invalid_input", Message: "That device is unavailable."}
		}
	}
	return nil
}
