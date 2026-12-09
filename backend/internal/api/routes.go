package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"node-herder/internal/auth"
	"node-herder/internal/controllers"
	"node-herder/internal/fs"
	metricsquery "node-herder/internal/metrics/query"
	metrics "node-herder/internal/metrics/services"
	"node-herder/internal/ratelimiter"
	"node-herder/internal/ws"
	"node-herder/models/assistant"
	"node-herder/models/automations"
	"node-herder/models/hub"
	"node-herder/models/logging"
	"node-herder/store"
	"node-herder/utils"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const ParametirsedSuffix = ":"

type contextKey int

const paramsKey contextKey = iota

// Param extracts a named route parameter from the request context.
func Param(r *http.Request, key string) string {
	if params, ok := r.Context().Value(paramsKey).(map[string]string); ok {
		return params[key]
	}
	return ""
}

type segment struct {
	value   string
	isParam bool
}

type route struct {
	method  string
	handler http.Handler
	public  bool
}

type paramRoute struct {
	route
	segments []segment
}

type Router struct {
	static               map[string]route // "METHOD /path" -> route
	knownPaths           map[string]bool  // tracks all registered paths for OPTIONS
	paramRoutes          []paramRoute
	protectedMiddlewares []func(http.Handler) http.Handler
	globalMiddlewares    []func(http.Handler) http.Handler
	// serveOnce builds the middleware chains after every route is registered, so
	// requests do not re-wrap handlers on each call.
	serveOnce sync.Once
	handler   http.Handler
	// built lets a route registered after the first request (tests do this) still
	// receive the protected chain without rebuilding every other route.
	built atomic.Bool
}

func NewRouter() *Router {
	return &Router{
		static:               make(map[string]route),
		knownPaths:           make(map[string]bool),
		paramRoutes:          []paramRoute{},
		protectedMiddlewares: []func(http.Handler) http.Handler{},
		globalMiddlewares:    []func(http.Handler) http.Handler{},
	}
}

func (r *Router) UseProtected(fn func(http.Handler) http.Handler) {
	r.protectedMiddlewares = append(r.protectedMiddlewares, fn)
}

func (r *Router) UseGlobal(fn func(http.Handler) http.Handler) {
	r.globalMiddlewares = append(r.globalMiddlewares, fn)
}

func (r *Router) PublicGET(path string, handler http.Handler) {
	r.addRoute(http.MethodGet, path, handler, true)
}

func (r *Router) PublicPOST(path string, handler http.Handler) {
	r.addRoute(http.MethodPost, path, handler, true)
}

func (r *Router) GET(path string, handler http.Handler) {
	r.addRoute(http.MethodGet, path, handler, false)
}

func (r *Router) POST(path string, handler http.Handler) {
	r.addRoute(http.MethodPost, path, handler, false)
}

// POSTStreaming registers a protected POST route without the 1 MiB body-limit
// wrapper. The handler MUST bound the body itself (backup restore uploads stream
// to disk under their own cap, spec 103); protected middleware still applies.
func (r *Router) POSTStreaming(path string, handler http.Handler) {
	r.addRouteWithBodyLimit(http.MethodPost, path, handler, false, 0)
}

func (r *Router) PUT(path string, handler http.Handler) {
	r.addRoute(http.MethodPut, path, handler, false)
}

func (r *Router) DELETE(path string, handler http.Handler) {
	r.addRoute(http.MethodDelete, path, handler, false)
}

func routeKey(method, path string) string {
	return fmt.Sprintf("%s %s", method, path)
}

func splitPath(path string) []string {
	return strings.Split(strings.Trim(path, "/"), "/")
}

func (r *Router) addRoute(method, path string, handler http.Handler, public bool) {
	r.addRouteWithBodyLimit(method, path, handler, public, MaxRequestBodyBytes)
}

// addRouteWithBodyLimit registers a route, applying LimitRequestBody when limit
// is positive. A zero limit leaves the body streaming to the handler, which must
// enforce its own bound before reading.
func (r *Router) addRouteWithBodyLimit(method, path string, handler http.Handler, public bool, limit int64) {
	// Bound bodies once per route; protected middleware remains outside this
	// wrapper so unauthorized clients are rejected before reading their payload.
	if limit > 0 {
		handler = LimitRequestBody(handler)
	}
	rt := route{method: method, handler: handler, public: public}
	if r.built.Load() && !public {
		rt.handler = wrapHandler(rt.handler, r.protectedMiddlewares)
	}
	r.knownPaths[path] = true

	if !strings.Contains(path, ParametirsedSuffix) {
		r.static[routeKey(method, path)] = rt
		return
	}

	parts := splitPath(path)
	segments := make([]segment, len(parts))
	for i, p := range parts {
		if strings.HasPrefix(p, ParametirsedSuffix) {
			segments[i] = segment{value: p[1:], isParam: true}
		} else {
			segments[i] = segment{value: p}
		}
	}

	r.paramRoutes = append(r.paramRoutes, paramRoute{route: rt, segments: segments})
}

func (r *Router) AddAuthentication(provider auth.AuthProvider) {
	provider.RegisterRoutes(r)
}

func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.serveOnce.Do(r.buildHandler)
	r.handler.ServeHTTP(w, req)
}

// buildHandler applies protected middleware to every non-public route and wraps the
// dispatcher with the global chain exactly once. Registration is therefore linear in
// route count, and the request path is a single handler call.
func (r *Router) buildHandler() {
	for key, rt := range r.static {
		if !rt.public {
			rt.handler = wrapHandler(rt.handler, r.protectedMiddlewares)
			r.static[key] = rt
		}
	}
	for index := range r.paramRoutes {
		if !r.paramRoutes[index].public {
			r.paramRoutes[index].handler = wrapHandler(r.paramRoutes[index].handler, r.protectedMiddlewares)
		}
	}
	r.handler = wrapHandler(http.HandlerFunc(r.dispatch), r.globalMiddlewares)
	r.built.Store(true)
}

// wrapHandler applies middleware in registration order, matching the per-request
// behaviour it replaces (the last registered middleware is outermost).
func wrapHandler(handler http.Handler, middlewares []func(http.Handler) http.Handler) http.Handler {
	for _, middleware := range middlewares {
		handler = middleware(handler)
	}
	return handler
}

func (r *Router) dispatch(w http.ResponseWriter, req *http.Request) {
	handler, params := r.match(req.Method, req.URL.Path)

	if len(params) > 0 {
		// add params to context
		ctx := context.WithValue(req.Context(), paramsKey, params)
		req = req.WithContext(ctx)
	}

	handler.ServeHTTP(w, req)
}

var noopHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})

func (r *Router) match(method, path string) (http.Handler, map[string]string) {
	// Fast path: static route lookup
	if rt, ok := r.static[routeKey(method, path)]; ok {
		return rt.handler, nil
	}

	// Static OPTIONS fallback: just return noop so CORS can work
	if method == http.MethodOptions && r.knownPaths[path] {
		return noopHandler, nil
	}

	// Slow path: parameterized routes
	handler, params := r.matchParam(method, path)

	// Parameterized OPTIONS fallback: skip auth
	if method == http.MethodOptions && handler != nil {
		return noopHandler, params
	}

	if handler == nil {
		return http.NotFoundHandler(), nil
	}

	return handler, params
}

func (r *Router) matchParam(method, path string) (http.Handler, map[string]string) {
	pathParts := splitPath(path)
	for _, pr := range r.paramRoutes {
		// Method must match (skip check for OPTIONS preflight)
		if method != http.MethodOptions && pr.method != method {
			continue
		}

		if len(pr.segments) != len(pathParts) {
			continue
		}

		params := make(map[string]string)
		matched := true
		for i, seg := range pr.segments {
			if seg.isParam {
				params[seg.value] = pathParts[i]
			} else if seg.value != pathParts[i] {
				matched = false
				break
			}
		}

		if matched {
			return pr.handler, params
		}
	}

	return nil, nil
}

// Web socket
type WsHandler struct {
	hub ws.EventHub
}

func NewWsHandler(hub ws.EventHub) *WsHandler {
	return &WsHandler{
		hub: hub,
	}
}

func (h *WsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	err := h.hub.HandleRequest(w, r)
	if err != nil {
		utils.LogLocalErrorf("WsHandler: HandleRequest error %s", err.Error())
		return
	}

	// HandleRequest blocks until readPump returns, so this line reports a disconnect,
	// not a connect. Keep it local: a remote frame here would re-enter the WS hub.
	utils.LogLocalDebugf("WsHandler: websocket connection closed")
}

// List file logs
type ListFileLogsHandler struct {
	fs fs.FileSystem
}

func NewListFileLogsHandler(fs fs.FileSystem) *ListFileLogsHandler {
	return &ListFileLogsHandler{fs: fs}
}

func (h *ListFileLogsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {

	files, err := h.fs.ListFilesWithExtension(utils.LogsPath, utils.LogExtension)
	if err != nil {
		utils.LogErrorf("ListFileLogsHandler: ListFileLogs error %s", err.Error())
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if err := json.NewEncoder(w).Encode(files); err != nil {
		utils.LogErrorf("ListFileLogsHandler: Failed to encode response %s", err.Error())
		writeJSONError(w, http.StatusInternalServerError, "Failed to encode response")
		return
	}
}

// LogFileInfo is the explicit metadata contract for the log archive list. Size is bytes;
// Modified is UTC RFC3339 when the filesystem can provide it.
type LogFileInfo struct {
	Name     string     `json:"name"`
	Size     int64      `json:"size"`
	Modified *time.Time `json:"modified,omitempty"`
}

// ListLogFilesHandler lists archived log files with size and modification time. It is additive
// to the legacy names-only route so older clients keep working.
type ListLogFilesHandler struct {
	fs fs.FileSystem
}

// NewListLogFilesHandler builds the metadata list handler around the log filesystem contract.
func NewListLogFilesHandler(fs fs.FileSystem) *ListLogFilesHandler {
	return &ListLogFilesHandler{fs: fs}
}

func (h *ListLogFilesHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	files, err := h.fs.ListFilesWithExtension(utils.LogsPath, utils.LogExtension)
	if err != nil {
		utils.LogErrorf("ListLogFilesHandler: ListFilesWithExtension error %s", err.Error())
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	infos := make([]LogFileInfo, 0, len(files))
	for _, file := range files {
		info := LogFileInfo{Name: file}
		// Metadata is best-effort: a file can disappear between listing and stat. The name is
		// still useful, and a zero size is truthful rather than invented.
		if stat, statErr := h.fs.Stat(file); statErr == nil {
			info.Size = stat.Size()
			modified := stat.ModTime().UTC()
			info.Modified = &modified
		}
		infos = append(infos, info)
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if err := json.NewEncoder(w).Encode(infos); err != nil {
		utils.LogErrorf("ListLogFilesHandler: Failed to encode response %s", err.Error())
		writeJSONError(w, http.StatusInternalServerError, "Failed to encode response")
	}
}

// Log file
type LogFileHandler struct {
	fs fs.FileSystem
}

func NewLogFileHandler(fs fs.FileSystem) *LogFileHandler {
	return &LogFileHandler{fs: fs}
}

func (h *LogFileHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {

	if !utils.IsJSONContentType(r.Header.Get("Content-Type")) {
		http.Error(w, "Content-Type header is not application/json", http.StatusUnsupportedMediaType)
		return
	}

	buf := new(bytes.Buffer)
	_, err := buf.ReadFrom(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	body := buf.String()
	request := logging.FileLogRequest{}
	if err = json.Unmarshal([]byte(body), &request); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if request.Action != logging.LoadAction && request.Action != logging.DeleteAction {
		http.Error(w, "Error unknown request action type", http.StatusBadRequest)
		return
	}

	// Only a single log file name is accepted, bare or with the "logs/" label the list returns;
	// the file system resolves it inside the logs directory (spec 075 AC-17).
	name, err := fs.LogBaseName(request.File, utils.LogExtension)
	if err != nil {
		http.Error(w, "Invalid file path", http.StatusBadRequest)
		return
	}

	if request.Action == logging.DeleteAction {
		if err := h.fs.Delete(name); err != nil {
			utils.LogErrorf("LogFileHandler: delete %s failed: %s", name, err.Error())
			http.Error(w, "Could not delete log file", http.StatusInternalServerError)
			return
		}
		utils.LogWarnf("LogFileHandler: deleted archive %s", name)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"deleted": request.File})
		return
	}

	bytes, err := h.fs.Load(name)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	if _, err = w.Write(bytes); err != nil {
		http.Error(w, "Error writing response", http.StatusInternalServerError)
	}
}

type DataCollectorHandler struct {
	hub *controllers.HubController
}

func NewDataCollectorHandler(hub *controllers.HubController) *DataCollectorHandler {
	return &DataCollectorHandler{
		hub: hub,
	}
}

func (h *DataCollectorHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !utils.IsJSONContentType(r.Header.Get("Content-Type")) {
		http.Error(w, "Content-Type header is not application/json", http.StatusUnsupportedMediaType)
		return
	}

	buf := new(bytes.Buffer)
	_, err := buf.ReadFrom(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	body := buf.String()
	//unquote, _ := strconv.Unquote(body)
	var payload map[string]interface{}
	if err = json.Unmarshal([]byte(body), &payload); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	id, payload, err := utils.ParsePayload(payload)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	err = h.hub.Enqueue(id, payload, "http")
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "text/plain")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("Success"))
}

type deviceFragment struct {
	revision uint64
	bytes    []byte
}

// HubStateHandler serves the encoded hub state from a cache that is reused until it expires or
// the store reports a change.
//
// Freshness uses a generation counter instead of a dirty flag: every change increments it, and
// a cached encoding is served only while the generation it was built from is still current. A
// change that lands while a refresh is loading therefore leaves the new entry already stale,
// where a flag cleared at the end of the refresh would have hidden it. Refreshes are serialised
// so concurrent requests after an invalidation load the state once.
type HubStateHandler struct {
	store           store.AppStore
	cacheExpiration time.Duration
	generation      atomic.Uint64

	mu               sync.RWMutex
	cachedHubState   []byte
	cachedGeneration uint64
	cacheLastUpdated time.Time
	fragments        map[string]deviceFragment
	configRevision   uint64
	configBytes      []byte

	refreshMu sync.Mutex
}

// NewHubStateHandler builds the handler and subscribes it to the store's change notifications.
func NewHubStateHandler(appStore store.AppStore, cacheExpiration time.Duration) *HubStateHandler {
	sh := &HubStateHandler{
		store:           appStore,
		cacheExpiration: cacheExpiration,
		fragments:       make(map[string]deviceFragment),
	}

	sh.store.RegisterIsDirtyCallback(sh.setDirty)
	return sh
}

func (h *HubStateHandler) setDirty() {
	h.generation.Add(1)
}

// fresh returns the cached encoding when it was built from the current generation and has
// not expired.
func (h *HubStateHandler) fresh() ([]byte, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if len(h.cachedHubState) == 0 || h.cachedGeneration != h.generation.Load() || time.Since(h.cacheLastUpdated) > h.cacheExpiration {
		return nil, false
	}
	return h.cachedHubState, true
}

func (h *HubStateHandler) current() ([]byte, error) {
	if data, ok := h.fresh(); ok {
		return data, nil
	}
	h.refreshMu.Lock()
	defer h.refreshMu.Unlock()
	if data, ok := h.fresh(); ok {
		return data, nil // another request refreshed while this one waited
	}
	// A TTL expiry forces a full rebuild even when fragments are still current.
	h.mu.Lock()
	if len(h.cachedHubState) == 0 || time.Since(h.cacheLastUpdated) > h.cacheExpiration {
		h.fragments = make(map[string]deviceFragment)
		h.configBytes = nil
		h.configRevision = 0
	}
	h.mu.Unlock()

	// Capture the generation and config revision before loading: changes after this point
	// make the entry stale. Reading the revision first prevents a settings save that lands
	// between LoadHubState's config snapshot and the revision read from caching that older
	// snapshot under the new revision.
	generation := h.generation.Load()
	revisions, fragmented := h.store.(store.HubStateRevisions)
	configRevision := uint64(0)
	if fragmented {
		configRevision = revisions.ConfigRevision()
	}
	state, err := h.store.LoadHubState()
	if err != nil {
		return nil, err
	}

	var data []byte
	if fragmented {
		data, err = h.buildFragments(state, revisions, configRevision)
	} else {
		data, err = json.Marshal(state)
	}
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	h.cachedHubState = data
	h.cachedGeneration = generation
	h.cacheLastUpdated = time.Now()
	h.mu.Unlock()
	return data, nil
}

// buildFragments marshals only devices whose revision changed. Config is cached separately
// because settings writes invalidate it without touching device fragments. configRevision
// is captured before the state load so an in-flight save cannot tag older config bytes
// with the new revision.
func (h *HubStateHandler) buildFragments(state *hub.HubState, revisions store.HubStateRevisions, configRevision uint64) ([]byte, error) {
	h.mu.RLock()
	configBytes, cachedConfigRevision := h.configBytes, h.configRevision
	fragments := make(map[string]deviceFragment, len(h.fragments))
	for id, fragment := range h.fragments {
		fragments[id] = fragment
	}
	h.mu.RUnlock()

	if configBytes == nil || cachedConfigRevision != configRevision {
		encoded, err := json.Marshal(state.Config)
		if err != nil {
			return nil, err
		}
		configBytes = encoded
	}

	next := make(map[string]deviceFragment, len(state.Devices))
	deviceBytes := make([][]byte, 0, len(state.Devices))
	for _, device := range state.Devices {
		if device == nil {
			deviceBytes = append(deviceBytes, []byte("null"))
			continue
		}
		revision := revisions.DeviceRevision(device.Id)
		if cached, ok := fragments[device.Id]; ok && cached.revision == revision && device.Id != "" {
			deviceBytes = append(deviceBytes, cached.bytes)
			next[device.Id] = cached
			continue
		}
		encoded, err := json.Marshal(device)
		if err != nil {
			return nil, err
		}
		deviceBytes = append(deviceBytes, encoded)
		if device.Id != "" {
			next[device.Id] = deviceFragment{revision: revision, bytes: encoded}
		}
	}

	var buffer bytes.Buffer
	buffer.WriteString(`{"config":`)
	buffer.Write(configBytes)
	buffer.WriteString(`,"devices":`)
	if state.Devices == nil {
		buffer.WriteString("null")
	} else {
		buffer.WriteByte('[')
		for i, encoded := range deviceBytes {
			if i > 0 {
				buffer.WriteByte(',')
			}
			buffer.Write(encoded)
		}
		buffer.WriteByte(']')
	}
	buffer.WriteByte('}')

	h.mu.Lock()
	h.fragments = next
	h.configBytes = configBytes
	h.configRevision = configRevision
	h.mu.Unlock()
	return buffer.Bytes(), nil
}

func (h *HubStateHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	data, err := h.current()
	if err != nil {
		utils.LogErrorf("HubStateHandler: Failed to load hub state %s", err.Error())
		writeJSONError(w, http.StatusInternalServerError, "Failed to load hub state")
		return
	}
	w.Write(data)
}

// Device Context Handler
type deviceContextStore interface{ LoadHubState() (*hub.HubState, error) }

type DeviceContextHandler struct {
	store     deviceContextStore
	limiter   *ratelimiter.DeviceRateLimiter
	rateLimit time.Duration
}

// NewDeviceContextHandler exposes the supplied device projection, with the given request interval.
func NewDeviceContextHandler(store deviceContextStore, rateLimit time.Duration) *DeviceContextHandler {
	return &DeviceContextHandler{
		store:     store,
		limiter:   ratelimiter.NewDeviceRateLimiter(),
		rateLimit: rateLimit,
	}
}

func (h *DeviceContextHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {

	// Limited per client, so one busy caller cannot lock every other caller out (spec 075 AC-26).
	if !h.limiter.AllowWrite(utils.ClientKey(r), h.rateLimit) {
		writeJSONError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}

	state, err := h.store.LoadHubState()
	if err != nil {
		utils.LogErrorf("DeviceContextHandler: Failed to load hub state %s", err.Error())
		writeJSONError(w, http.StatusInternalServerError, "Failed to load hub state")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	response := CreateDeviceContextResponse(state.Devices)
	if err := json.NewEncoder(w).Encode(response); err != nil {
		utils.LogErrorf("DeviceContextHandler: Failed to encode response %s", err.Error())
		writeJSONError(w, http.StatusInternalServerError, "Failed to encode response")
		return
	}
}

// manualTriggerTimeout bounds how long a manual trigger may wait for its device
// lane before the request fails with 503.
const manualTriggerTimeout = 5 * time.Second

// Automation Trigger
type AutomationTriggerHandler struct {
	hub       automations.AutomationTrigger
	limiter   *ratelimiter.DeviceRateLimiter
	rateLimit time.Duration
}

func NewAutomationTriggerHandler(hub automations.AutomationTrigger, rateLimit time.Duration) *AutomationTriggerHandler {
	sh := &AutomationTriggerHandler{
		hub:       hub,
		limiter:   ratelimiter.NewDeviceRateLimiter(),
		rateLimit: rateLimit,
	}
	return sh
}

func (h *AutomationTriggerHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !utils.IsJSONContentType(r.Header.Get("Content-Type")) {
		writeJSONError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
		return
	}

	// Read body
	var payload struct {
		AutomationId string `json:"automationId"`
		TriggerName  string `json:"triggerName"`
	}

	err := json.NewDecoder(r.Body).Decode(&payload)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	automationId := payload.AutomationId
	triggerName := payload.TriggerName
	if automationId == "" || triggerName == "" {
		writeJSONError(w, http.StatusBadRequest, "missing automationId or triggerName")
		return
	}

	if !h.limiter.AllowWrite(automationId, h.rateLimit) {
		writeJSONError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), manualTriggerTimeout)
	defer cancel()
	err = h.hub.TriggerManual(ctx, automationId, triggerName)
	if errors.Is(err, automations.ErrLaneBusy) {
		writeJSONError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	if err != nil {
		writeJSONError(w, http.StatusPreconditionFailed, err.Error())
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok"})
}

func writeJSONError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}

// Metrics query
type MetricsQueryHandler struct {
	limiter   *ratelimiter.WindowRateLimiter
	rateLimit time.Duration
	querier   *metrics.QueryService
}

func NewMetricsQueryHandler(limiter *ratelimiter.WindowRateLimiter, store store.AppStore) *MetricsQueryHandler {
	return &MetricsQueryHandler{
		limiter: limiter,
		querier: metrics.NewQueryService(store),
	}
}

func (h *MetricsQueryHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !utils.IsJSONContentType(r.Header.Get("Content-Type")) {
		writeJSONError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
		return
	}

	var req metricsquery.MetricsQueryRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	if len(req.Exposes) == 0 || len(req.DeviceIds) == 0 {
		writeJSONError(w, http.StatusBadRequest, "missing deviceIds or expose")
		return
	}

	if !h.limiter.Allow() {
		writeJSONError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}

	if req.History {
		h.serveHistory(w, r, req)
		return
	}
	response, err := h.querier.Query(r.Context(), req)
	if errors.Is(err, metrics.ErrInvalidQuery) {
		// The caller must narrow or fix the query; the message explains how (spec 075 AC-25).
		writeJSONError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), metrics.ErrInvalidQuery.Error()+": "))
		return
	}
	if err != nil {
		// Storage details stay in the local log, not in the response.
		utils.LogLocalWarnf("MetricsQueryHandler: query failed: %v", err)
		writeJSONError(w, http.StatusInternalServerError, "Metrics could not be read. Try again.")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(response)
}

// Assistant Message Proxy
type AssistantMessageHandler struct {
	store  store.AppStore
	client *http.Client
}

const maxAssistantResponseBytes = 4 << 20

func NewAssistantMessageHandler(store store.AppStore) *AssistantMessageHandler {
	return &AssistantMessageHandler{
		store:  store,
		client: &http.Client{Timeout: 60 * time.Second},
	}
}

func (h *AssistantMessageHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !utils.IsJSONContentType(r.Header.Get("Content-Type")) {
		writeJSONError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
		return
	}

	config, err := h.store.AppConfig().LoadAppConfig()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Failed to load config")
		return
	}

	url := config.Hub.Assistant.Url
	if url == "" {
		writeJSONError(w, http.StatusBadRequest, "Assistant URL not configured")
		return
	}

	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "Failed to read request body")
		return
	}

	var reqPayload struct {
		ConversationID string `json:"conversation_id"`
		Message        string `json:"message"`
	}
	if err := json.Unmarshal(bodyBytes, &reqPayload); err != nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	upstream, err := http.NewRequestWithContext(r.Context(), http.MethodPost, url, bytes.NewReader(bodyBytes))
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, "Invalid assistant endpoint")
		return
	}
	upstream.Header.Set("Content-Type", "application/json")
	if r.Context().Err() != nil {
		writeJSONError(w, http.StatusGatewayTimeout, "Assistant request canceled")
		return
	}
	// Store user message
	if reqPayload.ConversationID != "" && reqPayload.Message != "" {
		if err := h.store.AppendAssistantMessage(reqPayload.ConversationID, assistant.RoleUser, reqPayload.Message); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "Failed to save assistant message")
			return
		}
	}

	// Proxy to LLM
	resp, err := h.client.Do(upstream)
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, "Failed to connect to assistant")
		return
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxAssistantResponseBytes+1))
	if err != nil || len(respBytes) > maxAssistantResponseBytes {
		writeJSONError(w, http.StatusBadGateway, "Failed to read assistant response")
		return
	}

	// The browser parses this body as JSON, so only JSON is relayed; the upstream's own
	// Content-Type is not trusted (an HTML error page would otherwise be served as-is).
	if !json.Valid(respBytes) {
		utils.LogLocalWarnf("AssistantMessageHandler: upstream returned status %d with a non-JSON body", resp.StatusCode)
		writeJSONError(w, http.StatusBadGateway, "Assistant returned an invalid response")
		return
	}

	// Store assistant reply
	if reqPayload.ConversationID != "" && resp.StatusCode == http.StatusOK {
		var respPayload struct {
			Reply string `json:"reply"`
		}
		if err := json.Unmarshal(respBytes, &respPayload); err == nil && respPayload.Reply != "" {
			if err := h.store.AppendAssistantMessage(reqPayload.ConversationID, assistant.RoleAssistant, respPayload.Reply); err != nil {
				writeJSONError(w, http.StatusInternalServerError, "Failed to save assistant reply")
				return
			}
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	w.Write(respBytes)
}

// AssistantConversationsHandler handles GET /api/assistant/conversations
type AssistantConversationsHandler struct {
	store store.AppStore
}

func NewAssistantConversationsHandler(store store.AppStore) *AssistantConversationsHandler {
	return &AssistantConversationsHandler{store: store}
}

func (h *AssistantConversationsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	conversations, err := h.store.ListAssistantConversations()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Failed to list conversations")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"conversations": conversations})
}

// AssistantHistoryHandler handles GET /api/assistant/history/{id}
type AssistantHistoryHandler struct {
	store store.AppStore
}

func NewAssistantHistoryHandler(store store.AppStore) *AssistantHistoryHandler {
	return &AssistantHistoryHandler{store: store}
}

func (h *AssistantHistoryHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	conversationID := Param(r, "id")
	if conversationID == "" {
		writeJSONError(w, http.StatusBadRequest, "Missing conversation ID")
		return
	}

	history, err := h.store.LoadAssistantHistory(conversationID)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, "Conversation not found")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(history)
}

// AssistantDeleteHandler handles DELETE /api/assistant/history/{id}
type AssistantDeleteHandler struct {
	store store.AppStore
}

func NewAssistantDeleteHandler(store store.AppStore) *AssistantDeleteHandler {
	return &AssistantDeleteHandler{store: store}
}

func (h *AssistantDeleteHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	conversationID := Param(r, "id")
	if conversationID == "" {
		writeJSONError(w, http.StatusBadRequest, "Missing conversation ID")
		return
	}

	if err := h.store.DeleteAssistantConversation(conversationID); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Failed to delete conversation")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}
