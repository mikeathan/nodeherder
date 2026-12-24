package main

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	// maxMoveTime is sent with every move, because the camera's own default can
	// be minutes. The page repeats the move while the button is held.
	maxMoveTime = 2 * time.Second
	// moveRenewal stops the camera when the page stops repeating the move.
	moveRenewal   = 1200 * time.Millisecond
	gotoTime      = 8 * time.Second // time to reach a preset
	ptzTimeout    = 5 * time.Second
	ptzStopTries  = 3
	ptzWatchFast  = 2 * time.Second
	ptzWatchSlow  = 30 * time.Second
	ptzRetryDelay = 30 * time.Second
	maxPresetName = 32
)

var (
	errPTZDisabled    = errors.New("camera control is off")
	errPTZUnsupported = errors.New("this camera cannot be moved over ONVIF")
	errViewNotSet     = errors.New("confirm the normal view first: masks, zones or posture were set up for it")
	errPresetLimit    = errors.New("the camera has no free preset")
)

type ptzPreset struct {
	Token string `json:"token"`
	Name  string `json:"name"`

	position *viewPosition // as reported by the camera, if it does
}

// ptzService is the connected camera's PTZ service.
type ptzService struct {
	address    string
	profile    string
	maxPresets int
	maxSpeed   viewPosition // limits of the advertised speed range
}

// ptzManager moves the camera on request and watches where it looks. Only one
// command is sent at a time.
type ptzManager struct {
	config  func() Config
	view    *cameraView
	busy    func() bool // an event is open, so the position matters more
	watched func() bool

	mu       sync.Mutex // serializes requests to the camera
	service  *ptzService
	retryAt  time.Time
	stop     *time.Timer // pending automatic stop
	moveID   uint64
	statusMu sync.Mutex
	status   ptzStatus
}

type ptzStatus struct {
	Enabled    bool          `json:"enabled"`
	Guarded    bool          `json:"guarded"` // the view matters, also without camera control
	Supported  bool          `json:"supported"`
	View       string        `json:"view"`
	NormalSet  bool          `json:"normalSet"`
	NeedNormal bool          `json:"needNormal"` // moving is refused until it is set
	Position   *viewPosition `json:"position,omitempty"`
	Presets    []ptzPreset   `json:"presets"`
	MaxPresets int           `json:"maxPresets"`
	LastSent   string        `json:"lastSent,omitempty"`
	Error      string        `json:"error,omitempty"`
}

func newPTZManager(config func() Config, view *cameraView, watched, busy func() bool) *ptzManager {
	return &ptzManager{config: config, view: view, watched: watched, busy: busy, status: ptzStatus{Presets: []ptzPreset{}}}
}

// viewDependent reports whether anything was set up for one view.
func viewDependent(cfg Config) bool {
	return len(cfg.IgnoreRegions) > 0 || len(cfg.Zones) > 0 || cfg.PostureBaseline != nil
}

// Status returns the last known state without asking the camera.
func (p *ptzManager) Status(now time.Time) ptzStatus {
	cfg := p.config()
	p.statusMu.Lock()
	status := p.status
	status.Presets = append([]ptzPreset{}, p.status.Presets...)
	p.statusMu.Unlock()
	status.Enabled, status.Guarded = cfg.PTZEnabled, p.view.Guarded()
	status.View = p.view.State(now)
	status.NormalSet = p.view.HasNormal()
	status.NeedNormal = viewDependent(cfg) && !status.NormalSet
	status.Position = p.view.Position()
	return status
}

func (p *ptzManager) report(change func(*ptzStatus)) {
	p.statusMu.Lock()
	defer p.statusMu.Unlock()
	change(&p.status)
}

// Watch reads the position while the camera may turn, until ctx ends.
func (p *ptzManager) Watch(ctx context.Context) {
	var readAt time.Time
	for sleepContext(ctx, 500*time.Millisecond) {
		if !p.watched() {
			continue
		}
		now := time.Now()
		every := ptzWatchSlow
		switch state := p.view.State(now); {
		case p.busy(), p.view.tracking(), state == viewMoving, state == viewUnknown && p.view.HasNormal():
			every = ptzWatchFast
		}
		if now.Sub(readAt) < every {
			continue
		}
		readAt = now
		p.mu.Lock()
		err := p.readLocked(ctx)
		p.mu.Unlock()
		if err != nil && ctx.Err() == nil {
			p.report(func(status *ptzStatus) { status.Error = redactSecrets(safeError(err)) })
		}
	}
	_ = p.EndMove()
}

func (p *ptzManager) client() *onvifClient {
	cfg := p.config()
	return newONVIFClient(cfg.User, cfg.Password)
}

// connectLocked finds the PTZ service once and keeps it.
func (p *ptzManager) connectLocked(ctx context.Context) (*ptzService, error) {
	if p.service != nil {
		return p.service, nil
	}
	if time.Now().Before(p.retryAt) {
		return nil, errors.New("the camera's move service did not answer; trying again shortly")
	}
	service, err := p.findService(ctx)
	if err != nil {
		p.retryAt = time.Now().Add(ptzRetryDelay)
		return nil, err
	}
	p.service = service
	p.report(func(status *ptzStatus) { status.Supported, status.MaxPresets = true, service.maxPresets })
	return service, nil
}

func (p *ptzManager) findService(ctx context.Context) (*ptzService, error) {
	client := p.client()
	device, err := findONVIFDevice(ctx, client, p.config())
	if err != nil {
		return nil, err
	}
	if device.ptz == "" {
		return nil, errPTZUnsupported
	}
	body, err := client.request(ctx, device.endpoint, "GetProfiles", "", `<trt:GetProfiles xmlns:trt="http://www.onvif.org/ver10/media/wsdl"/>`)
	if err != nil {
		return nil, err
	}
	var profiles struct {
		List []struct {
			Token string    `xml:"token,attr"`
			PTZ   *struct{} `xml:"PTZConfiguration"`
		} `xml:"Body>GetProfilesResponse>Profiles"`
	}
	if err := xml.Unmarshal(body, &profiles); err != nil {
		return nil, fmt.Errorf("parse GetProfiles: %w", err)
	}
	service := &ptzService{address: device.ptz, maxSpeed: viewPosition{1, 1}}
	for _, profile := range profiles.List {
		if profile.PTZ != nil {
			service.profile = profile.Token
			break
		}
	}
	if service.profile == "" {
		return nil, errPTZUnsupported
	}
	body, err = client.request(ctx, service.address, "GetNodes", "", `<tptz:GetNodes xmlns:tptz="http://www.onvif.org/ver20/ptz/wsdl"/>`)
	if err != nil {
		return nil, err
	}
	var nodes struct {
		List []struct {
			MaxPresets int `xml:"MaximumNumberOfPresets"`
			Speed      []struct {
				X float64 `xml:"XRange>Max"`
				Y float64 `xml:"YRange>Max"`
			} `xml:"SupportedPTZSpaces>ContinuousPanTiltVelocitySpace"`
		} `xml:"Body>GetNodesResponse>PTZNode"`
	}
	if err := xml.Unmarshal(body, &nodes); err != nil {
		return nil, fmt.Errorf("parse GetNodes: %w", err)
	}
	if len(nodes.List) == 0 || len(nodes.List[0].Speed) == 0 {
		return nil, errPTZUnsupported
	}
	service.maxPresets = nodes.List[0].MaxPresets
	if speed := nodes.List[0].Speed[0]; speed.X > 0 && speed.Y > 0 {
		service.maxSpeed = viewPosition{speed.X, speed.Y}
	}
	return service, nil
}

// sendLocked sends one PTZ command. body is the content of the element.
func (p *ptzManager) sendLocked(ctx context.Context, service *ptzService, command, body string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, ptzTimeout)
	defer cancel()
	client := p.client()
	return client.request(ctx, service.address, command, "",
		`<tptz:`+command+` xmlns:tptz="http://www.onvif.org/ver20/ptz/wsdl"><tptz:ProfileToken>`+xmlEscape(service.profile)+`</tptz:ProfileToken>`+body+`</tptz:`+command+`>`)
}

func (p *ptzManager) readLocked(ctx context.Context) error {
	service, err := p.connectLocked(ctx)
	if err != nil {
		return err
	}
	position, err := p.positionLocked(ctx, service)
	if err != nil {
		return err
	}
	p.view.Read(position, time.Now())
	p.report(func(status *ptzStatus) { status.Error = "" })
	return nil
}

func (p *ptzManager) positionLocked(ctx context.Context, service *ptzService) (viewPosition, error) {
	body, err := p.sendLocked(ctx, service, "GetStatus", "")
	if err != nil {
		return viewPosition{}, err
	}
	var status struct {
		PanTilt *struct {
			X float64 `xml:"x,attr"`
			Y float64 `xml:"y,attr"`
		} `xml:"Body>GetStatusResponse>PTZStatus>Position>PanTilt"`
	}
	if err := xml.Unmarshal(body, &status); err != nil {
		return viewPosition{}, fmt.Errorf("parse GetStatus: %w", err)
	}
	if status.PanTilt == nil {
		return viewPosition{}, errors.New("the camera does not report its position")
	}
	return viewPosition{status.PanTilt.X, status.PanTilt.Y}, nil
}

// movableLocked checks that moving is allowed now.
func (p *ptzManager) movableLocked(ctx context.Context) (*ptzService, error) {
	cfg := p.config()
	if !cfg.PTZEnabled {
		return nil, errPTZDisabled
	}
	if viewDependent(cfg) && !p.view.HasNormal() {
		return nil, errViewNotSet
	}
	return p.connectLocked(ctx)
}

// Move turns the camera until Stop, or until the caller stops repeating it.
// Speeds are -1..1 of what the camera offers.
func (p *ptzManager) Move(ctx context.Context, pan, tilt float64) error {
	if math.IsNaN(pan) || math.IsNaN(tilt) || math.Abs(pan) > 1 || math.Abs(tilt) > 1 || pan == 0 && tilt == 0 {
		return errors.New("speed must be between -1 and 1")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	service, err := p.movableLocked(ctx)
	if err != nil {
		return err
	}
	p.view.MoveSent(time.Now(), maxMoveTime, nil)
	// Armed before sending: a command whose answer is lost may still have moved
	// the camera.
	p.armStopLocked()
	_, err = p.sendLocked(ctx, service, "ContinuousMove", fmt.Sprintf(
		`<tptz:Velocity><tt:PanTilt xmlns:tt="http://www.onvif.org/ver10/schema" x="%.3f" y="%.3f"/></tptz:Velocity><tptz:Timeout>%s</tptz:Timeout>`,
		pan*service.maxSpeed.Pan, tilt*service.maxSpeed.Tilt, xmlDuration(maxMoveTime)))
	return p.sentLocked("move", err)
}

func (p *ptzManager) armStopLocked() {
	if p.stop != nil {
		p.stop.Stop()
	}
	p.moveID++
	id := p.moveID
	p.stop = time.AfterFunc(moveRenewal, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.stop != nil && p.moveID == id {
			_ = p.stopLocked()
		}
	})
}

// Stop always sends a stop: a go-to may be running, or an earlier stop failed.
func (p *ptzManager) Stop(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.config().PTZEnabled {
		return errPTZDisabled
	}
	if _, err := p.connectLocked(ctx); err != nil {
		return err
	}
	return p.stopLocked()
}

// EndMove stops a move that is still being repeated, for example at shutdown.
func (p *ptzManager) EndMove() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stop == nil {
		return nil
	}
	return p.stopLocked()
}

// stopLocked needs a connected service.
func (p *ptzManager) stopLocked() error {
	if p.stop != nil {
		p.stop.Stop()
		p.stop = nil
	}
	var err error
	for range ptzStopTries {
		// Not tied to a request: the camera must stop even if the page is gone.
		if _, err = p.sendLocked(context.Background(), p.service, "Stop", `<tptz:PanTilt>true</tptz:PanTilt><tptz:Zoom>false</tptz:Zoom>`); err == nil {
			break
		}
	}
	p.view.Stopping(time.Now())
	return p.sentLocked("stop", err)
}

func (p *ptzManager) sentLocked(command string, err error) error {
	if err != nil {
		message := redactSecrets(safeError(err))
		log.Printf("ptz: %s failed: %s", command, message)
		p.report(func(status *ptzStatus) { status.Error = message })
		return errors.New(message)
	}
	p.report(func(status *ptzStatus) { status.LastSent, status.Error = command, "" })
	return nil
}

// ConfirmView makes the current position the normal view.
func (p *ptzManager) ConfirmView(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	service, err := p.connectLocked(ctx)
	if err != nil {
		return err
	}
	position, err := p.positionLocked(ctx, service)
	if err != nil {
		return err
	}
	if err := p.view.Confirm(position, time.Now()); err != nil {
		return err
	}
	log.Printf("ptz: normal view confirmed")
	return nil
}

// LoadPresets reads the saved views from the camera.
func (p *ptzManager) LoadPresets(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.config().PTZEnabled {
		return errPTZDisabled
	}
	service, err := p.connectLocked(ctx)
	if err != nil {
		return err
	}
	return p.loadPresetsLocked(ctx, service)
}

func (p *ptzManager) loadPresetsLocked(ctx context.Context, service *ptzService) error {
	body, err := p.sendLocked(ctx, service, "GetPresets", "")
	if err != nil {
		return err
	}
	var response struct {
		List []struct {
			Token string `xml:"token,attr"`
			Name  string `xml:"Name"`
			At    *struct {
				X float64 `xml:"x,attr"`
				Y float64 `xml:"y,attr"`
			} `xml:"PTZPosition>PanTilt"`
		} `xml:"Body>GetPresetsResponse>Preset"`
	}
	if err := xml.Unmarshal(body, &response); err != nil {
		return fmt.Errorf("parse GetPresets: %w", err)
	}
	presets := []ptzPreset{}
	for _, preset := range response.List {
		known := ptzPreset{Token: preset.Token, Name: shorten(strings.TrimSpace(preset.Name), maxPresetName)}
		if preset.At != nil {
			known.position = &viewPosition{preset.At.X, preset.At.Y}
		}
		presets = append(presets, known)
	}
	p.report(func(status *ptzStatus) { status.Presets = presets })
	return nil
}

// SavePreset stores the current view under a name.
func (p *ptzManager) SavePreset(ctx context.Context, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > maxPresetName || strings.ContainsAny(name, "<>&\"'") {
		return fmt.Errorf("give the view a plain name of at most %d characters", maxPresetName)
	}
	return p.changePresets(ctx, "SetPreset", `<tptz:PresetName>`+xmlEscape(name)+`</tptz:PresetName>`, func(service *ptzService, presets []ptzPreset) error {
		if service.maxPresets > 0 && len(presets) >= service.maxPresets {
			return errPresetLimit
		}
		return nil
	})
}

// DeletePreset removes a saved view from the camera.
func (p *ptzManager) DeletePreset(ctx context.Context, token string) error {
	return p.changePresets(ctx, "RemovePreset", presetToken(token), func(_ *ptzService, presets []ptzPreset) error {
		_, err := findPreset(presets, token)
		return err
	})
}

func (p *ptzManager) changePresets(ctx context.Context, command, body string, check func(*ptzService, []ptzPreset) error) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.config().PTZEnabled {
		return errPTZDisabled
	}
	service, err := p.connectLocked(ctx)
	if err != nil {
		return err
	}
	// The Tapo app may have changed them since.
	if err := p.loadPresetsLocked(ctx, service); err != nil {
		return err
	}
	if err := check(service, p.presets()); err != nil {
		return err
	}
	if _, err := p.sendLocked(ctx, service, command, body); err != nil {
		return p.sentLocked(command, err)
	}
	return p.loadPresetsLocked(ctx, service)
}

// GotoPreset turns the camera to a saved view.
func (p *ptzManager) GotoPreset(ctx context.Context, token string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	service, err := p.movableLocked(ctx)
	if err != nil {
		return err
	}
	preset, err := findPreset(p.presets(), token)
	if err != nil {
		return err
	}
	if p.stop != nil {
		// Its automatic stop would end the go-to halfway.
		if err := p.stopLocked(); err != nil {
			return err
		}
	}
	p.view.MoveSent(time.Now(), gotoTime, preset.position)
	_, err = p.sendLocked(ctx, service, "GotoPreset", presetToken(token))
	return p.sentLocked("go to view", err)
}

func (p *ptzManager) presets() []ptzPreset {
	p.statusMu.Lock()
	defer p.statusMu.Unlock()
	return p.status.Presets
}

func presetToken(token string) string {
	return `<tptz:PresetToken>` + xmlEscape(token) + `</tptz:PresetToken>`
}

func findPreset(presets []ptzPreset, token string) (ptzPreset, error) {
	for _, preset := range presets {
		if preset.Token == token {
			return preset, nil
		}
	}
	return ptzPreset{}, errors.New("the camera has no such view")
}

func (a *App) handlePTZ(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		if !requireMutation(w, r) {
			return
		}
		var request struct {
			Action string  `json:"action"`
			Pan    float64 `json:"pan"`
			Tilt   float64 `json:"tilt"`
			Preset string  `json:"preset"`
			Name   string  `json:"name"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&request); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid camera command"})
			return
		}
		var err error
		switch request.Action {
		case "move":
			err = a.ptz.Move(r.Context(), request.Pan, request.Tilt)
		case "stop":
			err = a.ptz.Stop(r.Context())
		case "goto":
			err = a.ptz.GotoPreset(r.Context(), request.Preset)
		case "save":
			err = a.ptz.SavePreset(r.Context(), request.Name)
		case "delete":
			err = a.ptz.DeletePreset(r.Context(), request.Preset)
		case "confirmView":
			err = a.ptz.ConfirmView(r.Context())
		case "refresh":
			err = a.ptz.LoadPresets(r.Context())
		default:
			err = errors.New("unknown camera command")
		}
		if err != nil {
			writeJSON(w, http.StatusConflict, map[string]string{"error": redactSecrets(safeError(err))})
			return
		}
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, a.ptz.Status(time.Now()))
}
