// Package observations turns raw radio observations into a bounded, change-driven snapshot.
//
// Layout:
//
//	ble.go       identity resolution from a Bluetooth advertisement (medium logic, transport-free)
//	trend.go     direction of change and the smoothed signal median (pure functions)
//	service.go   aggregation, the bounded queue, and the snapshot contract
//
// Design constraints that shaped it:
//
//   - Observations arrive far faster than a UI can use them, so the queue is bounded and
//     rejects at enqueue rather than growing. Drops are counted per source, so a saturated
//     queue is visible instead of silent (NH-06).
//   - A rejected batch is the *newest*, not the oldest: the channel is full of data that
//     already arrived, and discarding it to admit newer packets would make the viewer stutter
//     backwards in time.
//   - State is memory-only. A restart loses the live view and nothing else; nothing here
//     persists an observation, and identity triage lives in settings.
package observations

import (
	"context"
	"sort"
	"strconv"
	"sync"
	"time"

	model "node-herder/models/observations"
	"node-herder/models/settings"
	"node-herder/utils"
)

// Aggregation limits. The publish gap bounds broadcast rate independently of inbound rate;
// the identity cap bounds one snapshot; the source cap bounds descriptors.
const (
	// defaultPendingCapacity bounds coalescing slots per flush window. It matches the snapshot
	// identity bound so a busy household's stable devices and nearby rotating traffic fit one
	// cadence without dropping new keys.
	defaultPendingCapacity = 256
	defaultPublishGap      = 250 * time.Millisecond
	// maxUnidentifiedIdentities bounds the anonymous rotating-advertiser map. Counts are
	// presentation context only; hitting the cap ignores new rotating keys rather than growing.
	maxUnidentifiedIdentities = 256
	// maxUnidentifiedGroups bounds the coarse vendor/type groups carried in one snapshot.
	maxUnidentifiedGroups = 16
	// defaultTelemetryGap bounds snapshots caused only by per-packet telemetry (RSSI,
	// signal windows, packet and diagnostic counters). Those change on every BLE batch,
	// so publishing them at defaultPublishGap broadcasts a full snapshot four times a
	// second to every client forever. Structural changes still use defaultPublishGap.
	defaultTelemetryGap  = time.Second
	defaultStaleIdentity = 10 * time.Minute
	maxSources           = 32
	// defaultClassifyInterval bounds how often stored evidence is re-read. A device's class can
	// only change when a day of evidence is written, so re-reading more than once a minute would
	// be wasted work; a minute is fast enough that a completed day reaches the viewer promptly.
	defaultClassifyInterval = time.Minute
)

// Proximity trend limits.
const (
	// rssiWindowSize bounds recent readings per identity. At typical advertisement rates this
	// covers roughly a minute: long enough to see an approach, short enough to react to a turn.
	rssiWindowSize = 20
	// rssiTrendHorizon is how old the newest reading may be before trend becomes unknown,
	// so a stalled device never reports a direction that stopped being true.
	rssiTrendHorizon = 45 * time.Second
	// rssiTrendDeadbandDB is the smoothed change required to call a trend. Ordinary RSSI jitter
	// is several dB, so without a deadband steady motion would read as movement.
	rssiTrendDeadbandDB = 3.0
	// rssiTrendMinReadings is the shortest window that can describe a direction.
	rssiTrendMinReadings = 3
)

// IdentityStore reads persisted operator decisions. SaveObserver is deliberately absent: the
// service only ever reads decisions, so a transport cannot mutate user intent.
type IdentityStore interface {
	ObservationIdentities() map[string]settings.ObservationIdentity
}

// HistoryReader supplies the stored evidence classification reads.
//
// It is separate from IdentityStore because the two have different lifetimes and different
// owners: decisions live in settings and are authoritative, while summaries live in their own
// database and are advisory evidence. A nil reader means classification is unavailable, not that
// it is broken, so the service degrades to the pre-filter rather than refusing to start.
type HistoryReader interface {
	Summaries(key string, limit int) ([]model.DailySummary, error)
}

// TransitionStore persists settled class changes. It is separate from HistoryReader so tests
// and deployments can supply read-only history without pretending transitions are writable.
type TransitionStore interface {
	SaveTransition(transition model.Transition) error
}

// Deps are the service's collaborators. Every field is injected so tests use a fake clock and
// a stub store, and the service owns no global state.
type Deps struct {
	Store IdentityStore
	Clock utils.Clock
	// Publish receives each changed snapshot. Nil discards snapshots, which lets a hub
	// without a browser still aggregate for other consumers.
	Publish func(model.Snapshot)
	// Queue overrides the pending coalescing map capacity; 0 uses defaultPendingCapacity.
	Queue int
	// Calibration returns the active validated range calibration. Nil uses shared defaults.
	Calibration func() model.RangeCalibrationConfig
	// PublishGap overrides the structural broadcast interval; 0 uses defaultPublishGap.
	PublishGap time.Duration
	// TelemetryGap overrides the interval for snapshots that changed only by telemetry;
	// 0 uses defaultTelemetryGap. Values below PublishGap are clamped to PublishGap.
	TelemetryGap time.Duration
	// StaleAfter drops identities not seen for this long; 0 uses defaultStaleIdentity.
	StaleAfter time.Duration
	// Dropped observes discarded batches, so a saturated queue is visible rather than silent.
	Dropped func()
	// History reads stored daily evidence for classification; nil disables classification.
	History HistoryReader
	// Transitions persists class changes; nil keeps classification advisory-only without a log.
	Transitions TransitionStore
	// Recorder receives every observation so evidence accumulates for later classification.
	// Nil disables accumulation.
	Recorder ObservationRecorder
	// ClassifyInterval bounds how often stored evidence is re-read; 0 uses
	// defaultClassifyInterval.
	ClassifyInterval time.Duration
	// Active reports whether any integration wants this data. Nil means always active, which is the
	// behaviour for a hub with no observation integration to ask.
	//
	// Gating here rather than at the device is deliberate: the device keeps its session and its
	// entity state, and only the advertisement stream stops. That keeps disabling an integration a
	// data decision instead of a device-lifecycle one.
	Active func() bool
}

// ObservationRecorder accepts observations for evidence accumulation.
type ObservationRecorder interface {
	Observe(observation model.Observation)
}

// pendingKey identifies one coalescing slot per source, identity and UTC day. Identity keys are
// opaque and source ids are transport-assigned, so a struct key avoids separator collisions; the
// day keeps an entry from spanning midnight, where evidence is stored per UTC day.
type pendingKey struct {
	day      string
	source   string
	identity string
}

// pendingObservation is one bounded coalescing entry. It keeps the newest metadata, exact
// packet count and at most one RSSI window of valid samples; no raw advertisement data is held.
type pendingObservation struct {
	key        pendingKey
	medium     model.Medium
	identity   model.Identity
	firstAt    time.Time
	lastAt     time.Time
	count      uint64
	samples    []rssiReading
	hasRSSI    bool
	latestRSSI int
	latestAt   time.Time
}

// unidentifiedIdentity is one rotating advertiser in the anonymous current-window summary.
type unidentifiedIdentity struct {
	vendor     uint16
	vendorName string
	deviceType string
	lastSeen   time.Time
}

// Service aggregates observations from every observing source into one snapshot stream.
type Service struct {
	store         IdentityStore
	clock         utils.Clock
	publish       func(model.Snapshot)
	pending       map[pendingKey]*pendingObservation
	pendingCap    int
	calibration   func() model.RangeCalibrationConfig
	dropped       func()
	publishGap    time.Duration
	telemetryGap  time.Duration
	staleAfter    time.Duration
	history       HistoryReader
	transitions   TransitionStore
	recorder      ObservationRecorder
	classifyEvery time.Duration
	active        func() bool

	wg sync.WaitGroup

	mutex          sync.Mutex
	sources        map[string]*sourceState
	aggregates     map[string]*aggregate
	unidentified   map[string]unidentifiedIdentity
	arrivals       int
	lastState      string
	lastStructural string
	lastPublish    time.Time
	// observing caches the gate's answer so the snapshot can carry it without asking again.
	//
	// The authoritative answer lives behind the integration runtime's lock, and Snapshot is called
	// from inside that lock when the runtime resolves a local provider's census. Calling the gate
	// from there would take the same lock twice and deadlock. Refreshed on the flush tick, which
	// runs with no lock held, so it is at most one publish gap behind.
	observing bool
	// classified caches each identity's class so the store is read on a slow interval rather than
	// once per snapshot. Classification depends on stored evidence, which changes at most once a
	// day, so re-reading it every 250 ms would be pure waste.
	classified   map[string]model.ClassificationView
	lastClassify time.Time
}

// sourceState is one registered observing device's identity and declared facets.
type sourceState struct {
	name        string
	media       []model.Medium
	facets      []string
	diagnostics model.SourceDiagnostics
}

// aggregate is the rolling state for one identity within this process.
type aggregate struct {
	identity  model.Identity
	firstSeen time.Time
	lastSeen  time.Time
	packets   uint64
	rssi      *int
	sources   map[string]*int
	// readings is a bounded, oldest-first window per source. A single shared window would interleave
	// two antennas' readings, so a device heard strongly by one proxy and weakly by another would
	// average to a distance true of neither — and "strongest reading wins" could not be applied.
	readings map[string][]rssiReading
	// lastSignalAt is the newest valid RSSI sample timestamp; presence lastSeen can keep moving
	// for invalid/unmeasurable packets, so range freshness must use this separately.
	lastSignalAt *time.Time
	// primary is the source whose readings describe this identity: the one heard most strongly and
	// still reporting recently. With one source it is always that source.
	primary string
}

// rssiReading is one signal strength sample in the trend window.
type rssiReading struct {
	RSSI int
	At   time.Time
}

// NewService builds a service. Call Start to begin consuming observations.
func NewService(deps Deps) *Service {
	queue := deps.Queue
	if queue <= 0 {
		queue = defaultPendingCapacity
	}
	publishGap := deps.PublishGap
	if publishGap <= 0 {
		publishGap = defaultPublishGap
	}
	telemetryGap := deps.TelemetryGap
	if telemetryGap <= 0 {
		telemetryGap = defaultTelemetryGap
	}
	if telemetryGap < publishGap {
		telemetryGap = publishGap
	}
	staleAfter := deps.StaleAfter
	if staleAfter <= 0 {
		staleAfter = defaultStaleIdentity
	}
	classifyEvery := deps.ClassifyInterval
	if classifyEvery <= 0 {
		classifyEvery = defaultClassifyInterval
	}
	return &Service{
		store:         deps.Store,
		clock:         deps.Clock,
		publish:       deps.Publish,
		pending:       map[pendingKey]*pendingObservation{},
		pendingCap:    queue,
		calibration:   deps.Calibration,
		dropped:       deps.Dropped,
		publishGap:    publishGap,
		telemetryGap:  telemetryGap,
		staleAfter:    staleAfter,
		history:       deps.History,
		transitions:   deps.Transitions,
		recorder:      deps.Recorder,
		classifyEvery: classifyEvery,
		active:        deps.Active,
		// Seeded from the gate so the first snapshot is honest before a flush has run. A nil gate
		// means "always observing", matching isActive.
		observing: deps.Active == nil || deps.Active(),

		sources:      map[string]*sourceState{},
		aggregates:   map[string]*aggregate{},
		unidentified: map[string]unidentifiedIdentity{},
		classified:   map[string]model.ClassificationView{},
	}
}

// activeCalibration returns the validated range calibration to publish with the snapshot.
func (s *Service) activeCalibration() model.RangeCalibrationConfig {
	if s.calibration == nil {
		return model.DefaultRangeCalibrationConfig()
	}
	calibration := s.calibration().Clone()
	if err := calibration.Validate(); err != nil {
		return model.DefaultRangeCalibrationConfig()
	}
	return calibration
}

// RegisterSource declares an observing device and the facets it can populate. Re-registering
// the same id replaces its descriptor, so a reconnect does not duplicate it.
func (s *Service) RegisterSource(id, name string, media []model.Medium, facets []string) {
	if id == "" {
		return
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if len(s.sources) >= maxSources {
		if _, exists := s.sources[id]; !exists {
			return
		}
	}
	// Preserve counters across a reconnect so a restart of the session does not make the
	// viewer look like it has never received anything.
	existing := s.sources[id]
	state := &sourceState{
		name:   name,
		media:  append([]model.Medium(nil), media...),
		facets: append([]string(nil), facets...),
	}
	if existing != nil {
		state.diagnostics = existing.diagnostics
	}
	s.sources[id] = state
}

// RecordSourceActivity accumulates delivery counters for one source so the viewer can
// distinguish "connected but silent" from "not configured". The transport reports raw counts
// because only it can measure them. An unknown source is ignored: registration happens before
// subscription, so this ordering means a stray report cannot create a phantom descriptor.
//
// It honours the same gate as ObserveAdvertisements. Without that, a sensor streaming before the
// integration was added — or while it is disabled — advanced these counters while every batch was
// discarded, so the page could report "571 heard" beside "0 devices heard". The counters exist to
// answer "is the radio working for us", and "us" is exactly what the gate decides.
func (s *Service) RecordSourceActivity(id string, advertisements, decoded uint64, at time.Time) {
	if id == "" {
		return
	}
	if !s.isActive() {
		return
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	state, ok := s.sources[id]
	if !ok {
		return
	}
	state.diagnostics.Advertisements += advertisements
	state.diagnostics.Decoded += decoded
	if advertisements > 0 {
		seenAt := at
		state.diagnostics.LastAdvertisement = &seenAt
	}
}

// RecordSourceDiagnostic stores a transport-reported source state code without exposing raw
// errors or credentials. Empty values clear the diagnostic.
func (s *Service) RecordSourceDiagnostic(id, diagnostic string) {
	if id == "" {
		return
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if state, ok := s.sources[id]; ok {
		state.diagnostics.Diagnostic = diagnostic
	}
}

// UnregisterSource forgets a source descriptor. Its observed identities age out normally, so
// a source restart does not erase what the operator was looking at.
func (s *Service) UnregisterSource(id string) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	delete(s.sources, id)

	// Drop this source's reading windows from every identity.
	//
	// The descriptors map was freed but the per-identity `readings[source]` and `sources[source]`
	// entries were not, so a source that came and went repeatedly — a proxy restarting every few
	// minutes — accumulated a window and a reading for every identity it had ever heard. At ten
	// minutes of stale identities and a handful of proxies that is bounded in practice, but it is a
	// leak with no upper bound in principle, and clearing it costs one pass.
	for _, current := range s.aggregates {
		delete(current.readings, id)
		delete(current.sources, id)
		// Re-decide who describes this identity now that one anchor is gone; otherwise a device that
		// only a departed source ever heard keeps reporting that source's last distance.
		current.primary = s.strongestSource(current.sources, current.readings, "", s.clock.Now())
		if current.primary == "" {
			// No readings left, so the last distance is no longer meaningful. The aggregate itself
			// stays until it ages out, because another source may hear it within the window.
			current.rssi = nil
		}
	}
}

// ObserveAdvertisements folds a batch into the bounded coalescing buffer without blocking. Each
// (source, identity) slot keeps the newest metadata, exact packet count and at most one bounded
// RSSI window; the worker drains slots on the publish cadence. When the pending map is full a new
// key is dropped and counted instead of stalling the source or growing memory (NH-06).
func (s *Service) ObserveAdvertisements(_ context.Context, batch []model.Observation) error {
	// Read once per batch rather than per observation: a batch is one device's delivery, so the
	// answer cannot change meaningfully within it, and the check stays cheap on the hot path.
	if !s.isActive() {
		return nil
	}
	drops := 0
	s.mutex.Lock()
	now := s.clock.Now()
	for _, observation := range batch {
		if observation.Identity.Key == "" {
			continue
		}
		at := observation.ObservedAt
		if at.IsZero() {
			at = now
		}
		key := pendingKey{
			day:      at.UTC().Format(dayLayout),
			source:   observation.Source,
			identity: observation.Identity.Key,
		}
		entry, exists := s.pending[key]
		if !exists && len(s.pending) >= s.pendingCap {
			if state, ok := s.sources[observation.Source]; ok {
				state.diagnostics.Dropped++
			}
			drops++
			continue
		}
		if state, ok := s.sources[observation.Source]; ok {
			state.diagnostics.Accepted++
			if exists {
				state.diagnostics.Coalesced++
			}
		}
		if !exists {
			entry = &pendingObservation{
				key:      key,
				medium:   observation.Medium,
				identity: cloneIdentity(observation.Identity),
				firstAt:  at,
				lastAt:   at,
			}
			s.pending[key] = entry
		} else {
			enrichIdentity(&entry.identity, observation.Identity)
			if at.Before(entry.firstAt) {
				entry.firstAt = at
			}
			if at.After(entry.lastAt) {
				entry.lastAt = at
			}
		}
		entry.count++
		if !ValidRSSI(float64(observation.RSSI)) {
			continue
		}
		rssi := observation.RSSI
		entry.samples = appendReading(entry.samples, rssi, at)
		if !entry.hasRSSI || !at.Before(entry.latestAt) {
			entry.latestRSSI = rssi
			entry.latestAt = at
			entry.hasRSSI = true
		}
	}
	s.mutex.Unlock()
	if drops > 0 && s.dropped != nil {
		s.dropped()
	}
	return nil
}

// cloneIdentity returns an owned identity copy so pending entries cannot alias caller slices.
func cloneIdentity(identity model.Identity) model.Identity {
	copy := identity
	if identity.ServiceUUIDs != nil {
		copy.ServiceUUIDs = append([]string(nil), identity.ServiceUUIDs...)
	}
	return copy
}

// drainPending moves the current coalescing buffer out under the service lock and folds each
// entry into aggregate state. Sorting keys keeps shutdown/test output deterministic.
func (s *Service) drainPending() {
	s.mutex.Lock()
	if len(s.pending) == 0 {
		s.mutex.Unlock()
		return
	}
	entries := make([]*pendingObservation, 0, len(s.pending))
	for _, entry := range s.pending {
		entries = append(entries, entry)
	}
	s.pending = map[pendingKey]*pendingObservation{}
	s.mutex.Unlock()
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].key.day != entries[j].key.day {
			return entries[i].key.day < entries[j].key.day
		}
		if entries[i].key.source != entries[j].key.source {
			return entries[i].key.source < entries[j].key.source
		}
		return entries[i].key.identity < entries[j].key.identity
	})
	for _, entry := range entries {
		s.recordPending(entry)
	}
}

// recordPending converts one coalesced entry into the aggregate/evidence path.
func (s *Service) recordPending(entry *pendingObservation) {
	if entry == nil || entry.identity.Key == "" {
		return
	}
	observation := model.Observation{
		Source:          entry.key.source,
		Medium:          entry.medium,
		Identity:        entry.identity,
		ObservedAt:      entry.lastAt,
		Count:           entry.count,
		FirstObservedAt: entry.firstAt,
	}
	if entry.hasRSSI {
		observation.RSSI = entry.latestRSSI
	}
	if len(entry.samples) > 0 {
		observation.Samples = make([]model.SignalSample, len(entry.samples))
		for index, sample := range entry.samples {
			observation.Samples[index] = model.SignalSample{RSSI: sample.RSSI, At: sample.At}
		}
	}
	s.record(observation)
}

// Snapshot returns the current live view.
//
// Exposed so an integration can publish what the hub is already aggregating instead of
// re-deriving it. The snapshot is a copy, so a caller cannot mutate aggregation state.
func (s *Service) Snapshot() model.Snapshot {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	return s.snapshotLocked(s.clock.Now())
}

// isActive reports whether observation is wanted. A nil gate means always, so an installation with
// no integration configured behaves exactly as it did before this gate existed.
//
// The gate consults the integration runtime, which reads a BoltDB transaction. That sounds expensive
// for a path called once per advertisement batch, but a read transaction on an indexed key is
// microseconds while a batch arrives a few times a second — three orders of magnitude of headroom.
// A cache here would trade that for lag on an operator's toggle, so it is deliberately not cached:
// disabling observation must take effect on the next batch, not on the next publish tick.
func (s *Service) isActive() bool {
	return s.active == nil || s.active()
}

// Start launches the aggregation worker. It returns immediately; call Wait to observe shutdown.
//
// It is safe to call once. A second call would start a second consumer on the same queue, which
// would split observations between two aggregates rather than rejecting the call — hence "once"
// rather than "idempotently".
func (s *Service) Start(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.wg.Add(1)
	go s.run(ctx)
}

// Wait blocks until the aggregation worker has stopped, which happens when the context passed to
// Start is cancelled.
//
// This exists so shutdown can order itself. The service reads the summary store, and the recorder
// closes it: without a way to wait, the store could be closed while a classification pass was
// still reading, which turns a clean shutdown into a stream of errors from a closing database.
func (s *Service) Wait() { s.wg.Wait() }

// WaitContext blocks until the worker has stopped or ctx expires, and reports whether it stopped.
//
// Shutdown must be bounded. The worker exits when its own context is cancelled, but that context
// is not guaranteed to be cancelled on every exit path — a failed Listen never cancels it — so an
// unbounded Wait there would hang the process instead of shutting it down. Returning a bool lets
// the caller log a timeout rather than pretend the ordering held.
func (s *Service) WaitContext(ctx context.Context) bool {
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-ctx.Done():
		return false
	}
}

// run consumes observations and flushes on the publish interval. A ticker drives flushes so a
// burst that stops mid-window still publishes, and an idle hub publishes nothing because the
// snapshot is compared before broadcast.
func (s *Service) run(ctx context.Context) {
	defer s.wg.Done()
	ticker := time.NewTicker(s.publishGap)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			// Preserve observations already accepted into the coalescing buffer before shutdown;
			// the pending map is bounded so this drain cannot spin.
			s.drainPending()
			return
		case <-ticker.C:
			s.drainPending()
			s.flush()
		}
	}
}

// record folds one observation into the aggregate state (or the anonymous rotating summary).
func (s *Service) record(observation model.Observation) {
	if observation.Identity.Key == "" {
		return
	}
	// Accumulate evidence only for re-identifiable stable devices and only on the worker, before
	// taking the service mutex: the recorder has its own queue and must not be called under it.
	if observation.Identity.Stable && s.recorder != nil {
		s.recorder.Observe(observation)
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	s.applyObservationLocked(observation)
}

// applyObservationLocked folds one stable or rotating observation into service state. Caller
// holds the service mutex.
func (s *Service) applyObservationLocked(observation model.Observation) {
	if observation.Identity.Key == "" {
		return
	}
	seenAt := observation.ObservedAt
	if seenAt.IsZero() {
		seenAt = s.clock.Now()
	}
	if !observation.Identity.Stable {
		s.recordUnidentifiedLocked(observation.Identity, seenAt)
		return
	}
	firstAt := seenAt
	if !observation.FirstObservedAt.IsZero() && observation.FirstObservedAt.Before(firstAt) {
		firstAt = observation.FirstObservedAt
	}
	current, ok := s.aggregates[observation.Identity.Key]
	if !ok {
		current = &aggregate{
			identity:  cloneIdentity(observation.Identity),
			firstSeen: firstAt,
			sources:   map[string]*int{},
			readings:  map[string][]rssiReading{},
		}
		s.aggregates[observation.Identity.Key] = current
		s.arrivals++
	} else {
		enrichIdentity(&current.identity, observation.Identity)
		if firstAt.Before(current.firstSeen) {
			current.firstSeen = firstAt
		}
	}
	count := observation.Count
	if count == 0 {
		count = 1
	}
	current.packets += count
	if seenAt.After(current.lastSeen) {
		current.lastSeen = seenAt
	}
	// Prefer an operator-supplied label, otherwise the best advertised one. Complete advertised
	// names upgrade earlier short names; labels set by the operator decision are applied at
	// snapshot rendering and are not overwritten here.
	if observation.Identity.Label != "" {
		if current.identity.Label == "" ||
			(observation.Identity.LabelComplete && !current.identity.LabelComplete) {
			current.identity.Label = observation.Identity.Label
			current.identity.LabelComplete = observation.Identity.LabelComplete
		}
	}

	samples := observation.Samples
	if len(samples) == 0 && ValidRSSI(float64(observation.RSSI)) {
		samples = []model.SignalSample{{RSSI: observation.RSSI, At: seenAt}}
	}
	// Missing/out-of-range RSSI (0, -127, outside the shared bounds) means the source could not
	// measure the signal, not "zero dBm". The packet still counts for presence, but no source
	// reading or signal window is updated.
	if len(samples) == 0 {
		current.primary = s.strongestSource(current.sources, current.readings, current.primary, s.clock.Now())
		return
	}
	for _, sample := range samples {
		if !ValidRSSI(float64(sample.RSSI)) {
			continue
		}
		at := sample.At
		if at.IsZero() {
			at = seenAt
		}
		// A distinct allocation per source reading. Aliasing an observation/caller value would
		// make later decoding reuse silently rewrite this reading.
		rssi := sample.RSSI
		timestamp := at
		if current.lastSignalAt == nil || timestamp.After(*current.lastSignalAt) {
			current.lastSignalAt = &timestamp
		}
		current.sources[observation.Source] = &rssi

		// Feed this source's own window, then re-decide which source describes the device.
		//
		// "Strongest wins" rather than averaging: with two proxies at different distances the nearer one
		// hears the device better and gives the truer distance. Averaging would produce a number matching
		// neither antenna, and a device moving towards one proxy would appear to move half as much.
		current.readings[observation.Source] = appendReading(current.readings[observation.Source], rssi, at)
		current.primary = s.strongestSource(current.sources, current.readings, current.primary, s.clock.Now())
		if current.primary == observation.Source {
			// RSSI tracks the most recent reading, not a lifetime maximum: a device that moves away must
			// appear further, and a high-water mark would freeze its distance at its closest point.
			latest := rssi
			current.rssi = &latest
		}
	}
}

// recordUnidentifiedLocked updates the bounded anonymous rotating-advertiser window. Caller
// holds the service mutex. No decision, evidence, classification, range or persisted state is
// keyed by these identities; only the count/groups and expiry are retained for the session.
func (s *Service) recordUnidentifiedLocked(identity model.Identity, seenAt time.Time) {
	if s.unidentified == nil {
		s.unidentified = map[string]unidentifiedIdentity{}
	}
	existing, ok := s.unidentified[identity.Key]
	if !ok && len(s.unidentified) >= maxUnidentifiedIdentities {
		return
	}
	if !ok {
		existing = unidentifiedIdentity{vendor: identity.Vendor, vendorName: identity.VendorName, deviceType: identity.DeviceType}
	}
	if existing.vendorName == "" {
		existing.vendorName = identity.VendorName
	}
	if existing.deviceType == "" {
		existing.deviceType = identity.DeviceType
	}
	if existing.vendor == 0 {
		existing.vendor = identity.Vendor
	}
	if seenAt.After(existing.lastSeen) {
		existing.lastSeen = seenAt
	}
	s.unidentified[identity.Key] = existing
}

// enrichIdentity fills missing metadata on an existing aggregate from a later packet.
// Merged or split advertisement/scan-response frames can deliver name/vendor/type hints after the
// first sighting; missing fields are filled without overwriting richer values already known.
func enrichIdentity(current *model.Identity, incoming model.Identity) {
	if current.Vendor == 0 && incoming.Vendor != 0 {
		current.Vendor = incoming.Vendor
	}
	if current.VendorName == "" && incoming.VendorName != "" {
		current.VendorName = incoming.VendorName
	}
	if current.DeviceType == "" && incoming.DeviceType != "" {
		current.DeviceType = incoming.DeviceType
	}
	// A later complete-name packet upgrades an earlier shortened split-frame name. The operator's
	// saved label lives in settings and overrides this advertised label at render time.
	if incoming.Label != "" &&
		(current.Label == "" || (incoming.LabelComplete && !current.LabelComplete)) {
		current.Label = incoming.Label
		current.LabelComplete = incoming.LabelComplete
	}
	if len(incoming.ServiceUUIDs) > 0 {
		current.ServiceUUIDs = mergeServiceUUIDs(current.ServiceUUIDs, incoming.ServiceUUIDs)
	}
	if current.Appearance == 0 && incoming.Appearance != 0 {
		current.Appearance = incoming.Appearance
	}
	if current.AppleType == 0 && incoming.AppleType != 0 {
		current.AppleType = incoming.AppleType
	}
}

// maxServiceUUIDs bounds the advisory service list carried in a snapshot. Real advertisers
// expose a handful; capping prevents a hostile or noisy packet from bloating every broadcast.
const maxServiceUUIDs = 16

// mergeServiceUUIDs unions two sorted UUID lists, dropping blanks/duplicates and applying
// the snapshot bound. Returns a new slice so the previous aggregate state is not mutated.
func mergeServiceUUIDs(current, incoming []string) []string {
	seen := make(map[string]struct{}, len(current)+len(incoming))
	merged := make([]string, 0, min(maxServiceUUIDs, len(current)+len(incoming)))
	for _, list := range [][]string{current, incoming} {
		for _, uuid := range list {
			if uuid == "" {
				continue
			}
			if _, exists := seen[uuid]; exists {
				continue
			}
			seen[uuid] = struct{}{}
			merged = append(merged, uuid)
		}
	}
	sort.Strings(merged)
	if len(merged) > maxServiceUUIDs {
		return merged[:maxServiceUUIDs]
	}
	return merged
}

// strongestSource returns the source whose reading currently describes the device.
//
// Strength alone is not enough: a source that stopped reporting keeps its last reading, so a proxy
// that heard the device once at close range would pin the distance there indefinitely while a
// further antenna kept reporting. A silent source is therefore not a candidate — that is what
// `sourceIsCurrent` is for, and it is why the horizon is shared with the trend.
func (s *Service) strongestSource(
	sources map[string]*int,
	readings map[string][]rssiReading,
	incumbent string,
	now time.Time,
) string {
	best, bestRSSI := "", 0
	for id, reading := range sources {
		if reading == nil || !sourceIsCurrent(readings[id], now) {
			continue
		}
		// Strictly greater. The incumbent is preferred below, so an equal-strength source cannot
		// displace it — which is what keeps the display stable between two proxies that hear a device
		// equally well. An id tiebreak here was tried and is unreachable: the incumbent compares
		// first and wins on `>=`.
		if best == "" || *reading > bestRSSI {
			best, bestRSSI = id, *reading
		}
	}
	if best == "" {
		// Nothing current: keep whatever was chosen, so the last known distance persists rather than
		// the row emptying itself the moment every source goes quiet.
		return incumbent
	}
	if incumbentReading, ok := sources[incumbent]; ok && incumbentReading != nil &&
		sourceIsCurrent(readings[incumbent], now) && *incumbentReading >= bestRSSI {
		return incumbent
	}
	return best
}

// sourceIsCurrent reports whether a source produced a reading within the trend horizon.
func sourceIsCurrent(readings []rssiReading, now time.Time) bool {
	if len(readings) == 0 {
		return false
	}
	return now.Sub(readings[len(readings)-1].At) <= rssiTrendHorizon
}

// flush builds a snapshot, drops stale identities, and publishes only when the rendered state
// changed. Comparing a serialised form keeps the check honest without a deep-equal walk.
func (s *Service) flush() {
	// Read the gate before taking the mutex: it reaches into the integration runtime, which takes
	// its own lock, and the runtime calls back into Snapshot while holding that lock. Asking here
	// keeps the order one-way.
	observing := s.isActive()

	s.mutex.Lock()
	now := s.clock.Now()
	closed := s.observing && !observing
	s.observing = observing
	if closed {
		// Accepted but not yet drained observations belong to the closed stream; drop them with
		// the rest of the live state instead of folding them into a cleared snapshot.
		if len(s.pending) > 0 {
			s.pending = map[pendingKey]*pendingObservation{}
		}
		// Nobody wants this data any more. Keeping the observation itself would let the last census
		// be republished — or re-read by a stale consumer — as if a radio that is no longer being
		// read were still describing the room. Clearing is the difference between "not observing"
		// and "still observing, and here is what it saw".
		//
		// Sources are deliberately kept. A descriptor names a device and the facets it can populate,
		// which is a fact about the device rather than about what was observed, and only the live
		// session can announce it — once, guarded by its own `announced` flag. Clearing it here
		// stranded the viewer: disabling and re-enabling a proxy left `sources` empty until the
		// ESPHome session happened to reconnect, so the filter facets disappeared, the counters
		// never resumed, and a silent source became indistinguishable from an absent one. Their
		// counters freeze on their own, because RecordSourceActivity honours the same gate.
		s.aggregates = map[string]*aggregate{}
		s.unidentified = map[string]unidentifiedIdentity{}
		s.classified = map[string]model.ClassificationView{}
		s.arrivals = 0
	}
	for key, current := range s.aggregates {
		if now.Sub(current.lastSeen) > s.staleAfter {
			delete(s.aggregates, key)
		}
	}
	for key, count := range s.unidentified {
		if now.Sub(count.lastSeen) > s.staleAfter {
			delete(s.unidentified, key)
		}
	}
	// Collect the identities whose evidence is stale in the cache, then release the lock before
	// touching the database. Reading the store under this lock would let a slow disk stall the
	// radio, which is the one thing this service must never do.
	due := s.lastClassify.IsZero() || now.Sub(s.lastClassify) >= s.classifyEvery
	var pending []classificationTarget
	if due {
		pending = make([]classificationTarget, 0, len(s.aggregates))
		for key := range s.aggregates {
			pending = append(pending, classificationTarget{key: key, summaryKey: key, stable: true})
		}
	}
	s.mutex.Unlock()

	if due {
		// Refresh first, then build the snapshot once. Refreshing after building would publish a
		// stale class and then immediately publish again, doubling the broadcast for no gain.
		s.refreshClassifications(pending)
		// Re-read the clock: the classification pass reads the database, so the `now` captured
		// before it can be hundreds of milliseconds stale by this point. A snapshot timestamped in
		// the past makes the viewer's "last seen 5 s ago" read wrong, and the publish-gap check
		// below would be computed against a moment that has already passed.
		now = s.clock.Now()
	}

	s.mutex.Lock()
	snapshot := s.snapshotLocked(now)
	rendered := renderSignature(snapshot)
	structural := structuralSignature(snapshot)
	changed := rendered != s.lastState
	publish := false
	if changed {
		// Telemetry-only churn uses the slower cadence; a structural change must reach
		// the viewer promptly. lastStructural is only updated on publish, so a structural
		// change that missed its gap stays structural on the next tick.
		gap := s.publishGap
		if structural == s.lastStructural {
			gap = s.telemetryGap
		}
		publish = now.Sub(s.lastPublish) >= gap
	}
	if publish {
		s.lastState = rendered
		s.lastStructural = structural
		s.lastPublish = now
	}
	s.mutex.Unlock()

	if publish && s.publish != nil {
		s.publish(snapshot)
	}
}

// rebuild re-renders a snapshot after the classification cache changed.
func (s *Service) rebuild(now time.Time) (model.Snapshot, string) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	snapshot := s.snapshotLocked(now)
	return snapshot, renderSignature(snapshot)
}

// snapshotLocked builds the renderable snapshot. The caller holds the mutex.
func (s *Service) snapshotLocked(now time.Time) model.Snapshot {
	snapshot := model.Snapshot{
		At:           now,
		Arrivals:     s.arrivals,
		Observing:    s.observing,
		Sources:      make([]model.SourceDescriptor, 0, len(s.sources)),
		Unidentified: s.unidentifiedSummaryLocked(),
		Calibration:  s.activeCalibration(),
	}
	sourceIDs := make([]string, 0, len(s.sources))
	for id := range s.sources {
		sourceIDs = append(sourceIDs, id)
	}
	sort.Strings(sourceIDs)
	for _, id := range sourceIDs {
		source := s.sources[id]
		snapshot.Sources = append(snapshot.Sources, model.SourceDescriptor{
			ID:          id,
			Name:        source.name,
			Media:       append([]model.Medium(nil), source.media...),
			Facets:      append([]string(nil), source.facets...),
			Diagnostics: source.diagnostics,
		})
	}

	decisions := map[string]settings.ObservationIdentity{}
	if s.store != nil {
		decisions = s.store.ObservationIdentities()
	}

	visible := make([]*aggregate, 0, len(s.aggregates))
	for _, current := range s.aggregates {
		if !current.identity.Stable {
			continue
		}
		if decisionFor(current.identity, decisions).Decision == settings.DecisionIgnored {
			continue
		}
		visible = append(visible, current)
	}
	// Most recently seen first, with the key as a stable tiebreak so identical timestamps
	// cannot make the signature flap.
	sort.Slice(visible, func(i, j int) bool {
		if visible[i].lastSeen.Equal(visible[j].lastSeen) {
			return visible[i].identity.Key < visible[j].identity.Key
		}
		return visible[i].lastSeen.After(visible[j].lastSeen)
	})
	if len(visible) > model.MaxSnapshotIdentities {
		visible = visible[:model.MaxSnapshotIdentities]
		snapshot.Truncated = true
	}

	// One scan for the reference reading, not one per identity.
	strongestRSSI := s.strongestRSSILocked()
	snapshot.Classification = s.classificationProgressLocked(now)

	snapshot.Identities = make([]model.IdentityView, 0, len(visible))
	for _, current := range visible {
		decisionRecord := decisionFor(current.identity, decisions)
		decision := decisionRecord.Decision
		if decision == "" {
			decision = settings.DecisionUnknown
		}
		summaryKey := summaryKeyFor(current.identity)
		view := model.IdentityView{
			Key:           current.identity.Key,
			Kind:          current.identity.Kind,
			Vendor:        current.identity.Vendor,
			VendorName:    current.identity.VendorName,
			DeviceType:    current.identity.DeviceType,
			ServiceUUIDs:  append([]string(nil), current.identity.ServiceUUIDs...),
			Appearance:    current.identity.Appearance,
			AppleType:     current.identity.AppleType,
			SummaryKey:    summaryKey,
			Stable:        current.identity.Stable,
			Decision:      string(decision),
			FirstSeen:     current.firstSeen,
			LastSeen:      current.lastSeen,
			Packets:       current.packets,
			RSSI:          current.rssi,
			LastSignalAt:  current.lastSignalAt,
			PrimarySource: current.primary,
			Sources:       sourceReadings(current.sources),
		}
		// The trend describes the primary source's window, so the arrow and the distance agree: both
		// answer "how is this device moving relative to the antenna that hears it best".
		trend := computeTrend(current.readings[current.primary], now)
		view.Trend, view.TrendDeltaDB, view.Signal = trend.Trend, trend.DeltaDB, trend.Signal
		view.RSSISmoothed = trend.Smoothed
		if label := decisionRecord.Label; label != "" {
			view.Label = label
		} else {
			view.Label = current.identity.Label
		}
		// A stored classification is attached when available; otherwise the first-packet
		// pre-filter decides. Both paths carry ShowByDefault, so the viewer never has to guess
		// whether a missing class means "hidden" or "not yet known".
		if cached, ok := s.classified[summaryKey]; ok {
			attached := cached
			view.Classification = &attached
		} else {
			preliminary := s.provisionalLocked(current, strongestRSSI)
			view.Classification = &preliminary
		}
		snapshot.Identities = append(snapshot.Identities, view)
	}
	return snapshot
}

// decisionFor resolves the operator decision for a stable identity by its own key only. Legacy
// family-scoped decisions are never applied to unrelated devices.
func decisionFor(identity model.Identity, decisions map[string]settings.ObservationIdentity) settings.ObservationIdentity {
	return decisions[identity.Key]
}

// unidentifiedSummaryLocked renders the bounded anonymous rotating-advertiser summary. Caller
// holds the service mutex.
func (s *Service) unidentifiedSummaryLocked() model.UnidentifiedSummary {
	summary := model.UnidentifiedSummary{
		Count:  len(s.unidentified),
		Groups: make([]model.UnidentifiedGroup, 0),
	}
	if len(s.unidentified) == 0 {
		return summary
	}
	type groupKey struct {
		vendor     uint16
		vendorName string
		deviceType string
	}
	counts := make(map[groupKey]int)
	for _, identity := range s.unidentified {
		counts[groupKey{vendor: identity.vendor, vendorName: identity.vendorName, deviceType: identity.deviceType}]++
	}
	groups := make([]model.UnidentifiedGroup, 0, len(counts))
	for key, count := range counts {
		groups = append(groups, model.UnidentifiedGroup{
			Vendor: key.vendor, VendorName: key.vendorName, DeviceType: key.deviceType, Count: count,
		})
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].Count != groups[j].Count {
			return groups[i].Count > groups[j].Count
		}
		if groups[i].VendorName != groups[j].VendorName {
			return groups[i].VendorName < groups[j].VendorName
		}
		if groups[i].DeviceType != groups[j].DeviceType {
			return groups[i].DeviceType < groups[j].DeviceType
		}
		return groups[i].Vendor < groups[j].Vendor
	})
	if len(groups) > maxUnidentifiedGroups {
		groups = groups[:maxUnidentifiedGroups]
	}
	summary.Groups = groups
	return summary
}

// provisionalLocked renders the first-packet pre-filter for one identity. Caller holds the mutex.
//
// This is what makes the first day usable: the pre-filter needs no history, so it decides
// visibility immediately instead of leaving the operator with the full census until tomorrow.
//
// strongestRSSI is computed once per snapshot and passed in. It used to be derived here by
// scanning every aggregate, which made one snapshot O(n^2) in identities — and the snapshot is
// built on every publish tick, with a cap of 256 identities, so that was 256 full scans every
// 250 ms for a value that is identical for all of them.
func (s *Service) provisionalLocked(current *aggregate, strongestRSSI int) model.ClassificationView {
	rssi := 0
	if current.rssi != nil {
		rssi = *current.rssi
	}
	guess := provisionalClass(current.identity, rssi, strongestRSSI, s.clock.Now())
	return model.ClassificationView{
		Class:         guess.Class,
		Provisional:   guess.Provisional,
		ShowByDefault: guess.ShowByDefault,
		Reason:        guess.Reason,
		Advisory:      true,
	}
}

// strongestRSSILocked returns the strongest single reading in the current snapshot. Caller holds
// the mutex.
//
// This is the reference for "far away" in the pre-filter. Using an identity's own history would
// be circular, and a fixed dBm threshold would be wrong for every installation whose antenna gain
// differs — so the room compares against itself.
func (s *Service) strongestRSSILocked() int {
	strongest := 0
	for _, current := range s.aggregates {
		if current.rssi == nil {
			continue
		}
		if strongest == 0 || *current.rssi > strongest {
			strongest = *current.rssi
		}
	}
	return strongest
}

// classificationTarget is one live stable identity that needs its stored evidence re-read.
type classificationTarget struct {
	key        string
	summaryKey string
	stable     bool
}

// refreshClassifications re-reads stored evidence and updates the cache.
//
// It is called on the slow interval, outside the service mutex, because it touches the database.
// Reading the store while holding the aggregation lock would let a slow disk stall the radio,
// which is the one thing this service must never do.
func (s *Service) refreshClassifications(targets []classificationTarget) {
	if s.history == nil {
		return
	}
	stableTargets := make([]classificationTarget, 0, len(targets))
	for _, target := range targets {
		if target.stable {
			stableTargets = append(stableTargets, target)
		}
	}
	targets = stableTargets
	if len(targets) == 0 {
		s.mutex.Lock()
		s.classified = map[string]model.ClassificationView{}
		s.lastClassify = s.clock.Now()
		s.mutex.Unlock()
		return
	}

	s.mutex.Lock()
	previous := make(map[string]model.ClassificationView, len(s.classified))
	for key, view := range s.classified {
		previous[key] = view
	}
	referenceRSSI := s.strongestRSSILocked()
	s.mutex.Unlock()

	now := s.clock.Now()
	refreshed := make(map[string]model.ClassificationView, len(targets))
	var changes []model.Transition
	seen := make(map[string]struct{}, len(targets))
	for _, target := range targets {
		if _, duplicate := seen[target.summaryKey]; duplicate {
			continue
		}
		seen[target.summaryKey] = struct{}{}
		summaries, err := s.history.Summaries(target.summaryKey, retentionDays)
		if err != nil {
			// A read failure must not clear an existing class: showing nothing is a worse answer
			// than showing the last good evidence. Carrying the cached entry forward is what makes
			// that true — the cache is replaced wholesale below, so a bare `continue` would have
			// dropped the class the comment promises to keep. It is logged because the store
			// returns errors rather than logging them, and swallowing one would leave a broken
			// database looking exactly like an installation with no history yet.
			utils.LogErrorf("observation summaries: read %s: %v", target.summaryKey, err)
			if cached, ok := previous[target.summaryKey]; ok {
				refreshed[target.summaryKey] = cached
			}
			continue
		}
		if len(summaries) == 0 {
			// Nothing stored yet. Leaving the key absent lets the pre-filter answer, which is the
			// correct first-day behaviour rather than an empty class.
			continue
		}
		previousClassified := Classified{}
		if cached, ok := previous[target.summaryKey]; ok {
			previousClassified = Classified{
				Class:          cached.Class,
				Provisional:    cached.Provisional,
				HoursObserved:  cached.HoursObserved,
				DaysConsidered: cached.DaysConsidered,
				Evidence:       EvidenceView{Reason: cached.Reason},
			}
		}
		result := classifyWithPreviousAndReference(summaries, now, referenceRSSI, previousClassified)
		if cached, ok := previous[target.summaryKey]; ok && cached.Class != result.Class &&
			shouldRecordTransition(cached.Class, result.Class) && target.stable {
			changes = append(changes, model.Transition{
				Key:    target.summaryKey,
				Day:    now.UTC().Format(dayLayout),
				At:     now.UTC().Format(time.RFC3339),
				From:   cached.Class,
				To:     result.Class,
				Reason: result.Evidence.Reason,
			})
		}
		refreshed[target.summaryKey] = model.ClassificationView{
			Class:          result.Class,
			Provisional:    result.Provisional,
			ShowByDefault:  showByDefaultFor(result.Class, target.stable),
			Candidate:      result.Candidate,
			ChangePending:  result.ChangePending,
			Confidence:     result.Confidence,
			HoursObserved:  result.HoursObserved,
			DaysConsidered: result.DaysConsidered,
			Reason:         result.Evidence.Reason,
			Advisory:       true,
		}
	}

	s.mutex.Lock()
	// Rebuild rather than merge. Merging kept an entry for every identity ever seen, because
	// nothing removed one when its aggregate aged out — over a day of rotating addresses that map
	// grows without bound. Keeping only identities still present is correct as well as bounded: an
	// identity that has aged out has no cached class to show, and when it reappears it is a fresh
	// sighting that will be classified from stored evidence on the next pass.
	s.classified = refreshed
	s.lastClassify = s.clock.Now()
	s.mutex.Unlock()

	if s.transitions != nil {
		for _, transition := range changes {
			if err := s.transitions.SaveTransition(transition); err != nil {
				utils.LogErrorf("observation transitions: save %s: %v", transition.Key, err)
			}
		}
	}
}

// shouldRecordTransition reports whether a class change is meaningful enough to persist.
// Learning is a waiting state, not a verdict, so moves from or to learning are not logged;
// provisional-to-settled and settled-to-settled changes are.
func shouldRecordTransition(from, to string) bool {
	if from == "" || to == "" || from == to {
		return false
	}
	if from == ClassLearning || to == ClassLearning {
		return false
	}
	return isAssertedClass(from) || from == ProvisionalMobile || from == ProvisionalNeighbour
}

// showByDefaultFor decides the default visibility of a settled class.
//
// Only installed equipment is hidden, and only when its address is stable.
//
// Hiding neighbours was a mistake. Rotating addresses are never hidden — they are the
// `mobile-unidentifiable` class — while a stable address is the only kind that can be identified
// and shown as a named row. Hiding stable-but-weak devices removed precisely the ones the operator
// could see while leaving the anonymous count. The class still labels it as probably outside; that
// is information, not a reason to hide it.
//
// Installed equipment stays hidden because a fridge genuinely is noise, and a rotating address
// cannot be installed equipment whatever the evidence says, so stability is still required.
func showByDefaultFor(class string, stable bool) bool {
	switch class {
	case ClassInfrastructure:
		return !stable
	default:
		return true
	}
}

// sourceReadings renders per-source RSSI in a stable order.
func sourceReadings(source map[string]*int) []model.SourceReading {
	ids := make([]string, 0, len(source))
	for id := range source {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	readings := make([]model.SourceReading, 0, len(ids))
	for _, id := range ids {
		readings = append(readings, model.SourceReading{ID: id, RSSI: source[id]})
	}
	return readings
}

// renderSignature is the full change-detection key for a snapshot. Timestamps are excluded
// because a snapshot with unchanged content must not broadcast merely because time passed.
// Diagnostics counters are included: a source receiving advertisements that decode to
// nothing changes no identity, yet that is precisely the state the operator needs to see.
func renderSignature(snapshot model.Snapshot) string {
	return snapshotSignature(snapshot, true)
}

// structuralSignature is the change key without per-packet telemetry. It decides whether a
// change is structural (publish at publishGap) or telemetry-only (publish at telemetryGap).
// The payload always keeps exact values: only the cadence depends on this key.
func structuralSignature(snapshot model.Snapshot) string {
	return snapshotSignature(snapshot, false)
}

// snapshotSignature is the single encoder for both keys. With telemetry disabled it omits
// the fields that change on every BLE batch: diagnostic counters, packet counts, RSSI,
// smoothed RSSI, trend, trend delta and signal windows. The gate, classification
// progress, source IDs, identity membership (keys), decisions, labels and classes remain,
// so a meaningful change still broadcasts promptly. Source names/media/facets and
// identity kind/vendor/stable were absent from the original key and remain absent;
// they reach the viewer with the next snapshot. Both source IDs and identity keys are
// NUL-terminated here, which relies on neither containing a NUL byte.
func snapshotSignature(snapshot model.Snapshot, telemetry bool) string {
	signature := make([]byte, 0, 64+len(snapshot.Identities)*32)
	// The gate itself must participate. Closing it publishes one clearing snapshot, and without this
	// the clearing snapshot would render identically to the last populated one — so the broadcast
	// that tells every consumer to stop showing a census would be suppressed as a duplicate.
	if snapshot.Observing {
		signature = append(signature, 1)
	} else {
		signature = append(signature, 0)
	}
	// Progress must participate: it changes while no identity field does, and it is the one thing
	// telling the operator whether the classifier is waiting or broken.
	signature = appendUint64(signature, uint64(snapshot.Classification.DaysStored))
	signature = appendUint64(signature, uint64(snapshot.Classification.HoursObserved))
	if snapshot.Classification.Ready {
		signature = append(signature, 1)
	} else {
		signature = append(signature, 0)
	}
	for _, source := range snapshot.Sources {
		signature = append(signature, source.ID...)
		signature = append(signature, 0)
		// A diagnostic-only change (for example subscription_rejected) must publish promptly even
		// when no counters moved and even when only the structural signature is compared.
		signature = append(signature, source.Diagnostics.Diagnostic...)
		signature = append(signature, 0)
		if telemetry {
			signature = appendUint64(signature, source.Diagnostics.Advertisements)
			signature = appendUint64(signature, source.Diagnostics.Decoded)
			signature = appendUint64(signature, source.Diagnostics.Accepted)
			signature = appendUint64(signature, source.Diagnostics.Coalesced)
			signature = appendUint64(signature, source.Diagnostics.Dropped)
		}
	}
	// Calibration affects displayed range bands, so a saved/reset setting must publish even
	// when no observation arrived. Unidentified summaries change on rotating traffic alone.
	signature = appendCalibrationSignature(signature, snapshot.Calibration)
	// #nosec G115 -- Unidentified.Count is a bounded non-negative map length.
	signature = appendUint64(signature, uint64(snapshot.Unidentified.Count))
	for _, group := range snapshot.Unidentified.Groups {
		signature = appendUint64(signature, uint64(group.Vendor))
		signature = append(signature, group.VendorName...)
		signature = append(signature, 0)
		signature = append(signature, group.DeviceType...)
		signature = append(signature, 0)
		// #nosec G115 -- group.Count is a bounded non-negative count.
		signature = appendUint64(signature, uint64(group.Count))
	}
	if !telemetry {
		// Without counter bytes, separate the source IDs from the identity keys so two
		// different snapshots cannot encode to the same byte string.
		signature = append(signature, 0)
	}
	for _, identity := range snapshot.Identities {
		signature = append(signature, identity.Key...)
		signature = append(signature, 0)
		signature = append(signature, identity.Decision...)
		signature = append(signature, identity.Label...)
		signature = append(signature, identity.VendorName...)
		signature = append(signature, 0)
		signature = append(signature, identity.DeviceType...)
		signature = append(signature, 0)
		for _, uuid := range identity.ServiceUUIDs {
			signature = append(signature, uuid...)
			signature = append(signature, 0)
		}
		signature = append(signature, 0)
		signature = appendUint64(signature, uint64(identity.Appearance))
		signature = append(signature, identity.AppleType)
		signature = append(signature, identity.PrimarySource...)
		signature = append(signature, 0)
		if telemetry {
			signature = appendUint64(signature, identity.Packets)
			if identity.RSSI != nil {
				// Encode the full value so a reading moving outside one byte still registers.
				signature = appendUint64(signature, uint64(int64(*identity.RSSI)+128))
			}
			// The smoothed value drives the displayed distance, so it must participate or the
			// figure would freeze while the underlying window moved.
			if identity.RSSISmoothed != nil {
				signature = appendUint64(signature, uint64(int64(*identity.RSSISmoothed)+128))
			}
			// Trend and its sparkline change without any identity field changing, so they must
			// participate or the arrow and history would freeze on a live device.
			signature = append(signature, identity.Trend...)
			signature = appendUint64(signature, uint64(int64(identity.TrendDeltaDB*8)+4096))
			for _, sample := range identity.Signal {
				signature = appendUint64(signature, uint64(int64(sample)+128))
			}
		}
		// Classification must participate or a class that changes without any other field changing
		// would never be broadcast — the viewer would keep showing the old class indefinitely.
		// This is the same omission as D-4 (diagnostics), found the same way: by asking what can
		// change while the signature stays equal.
		signature = appendClassification(signature, identity.Classification)
		signature = append(signature, 0)
	}
	return string(signature)
}

// classificationProgressLocked reports how far classification has got. Caller holds the mutex.
//
// The distinction that matters is "no evidence yet" versus "not working". Both render every row
// as learning, so without this the operator has no way to tell them apart — which is exactly how
// a feature can be complete and still look broken.
func (s *Service) classificationProgressLocked(now time.Time) model.ClassificationProgress {
	progress := model.ClassificationProgress{Identities: len(s.aggregates)}

	stored := make(map[string]struct{}, len(s.classified))
	for _, current := range s.aggregates {
		key := summaryKeyFor(current.identity)
		if _, ok := s.classified[key]; ok {
			stored[key] = struct{}{}
		}
	}
	progress.DaysStored = len(stored)

	// The best single identity's evidence decides readiness, because classification is per
	// identity: one device with a day of history is classifiable even if forty others are not.
	for _, view := range s.classified {
		if view.HoursObserved > progress.HoursObserved {
			progress.HoursObserved = view.HoursObserved
		}
		if isAssertedClass(view.Class) {
			progress.Ready = true
		}
	}

	if !progress.Ready && progress.Identities > 0 {
		// Summaries may exist while no device has accumulated enough hours for a verdict.
		// Say which state this is rather than making a slow classifier look dead.
		if progress.DaysStored == 0 {
			progress.Note = "Classification begins after the first full day. Until then every device " +
				"is shown as learning and installed equipment is not hidden."
		} else {
			progress.Note = "Evidence is being recorded, but no device has reached a class yet. " +
				"Hours observed accumulate across days."
		}
	}
	return progress
}

// appendCalibrationSignature encodes the active range calibration deterministically using
// NUL-delimited decimal strings, avoiding lossy float-to-integer conversion.
func appendCalibrationSignature(signature []byte, calibration model.RangeCalibrationConfig) []byte {
	appendDecimal := func(value float64) {
		signature = append(signature, strconv.FormatFloat(value, 'g', -1, 64)...)
		signature = append(signature, 0)
	}
	appendDecimal(calibration.TxPowerAt1m)
	appendDecimal(calibration.PathLossExponent)
	ids := calibration.SourceIDs()
	signature = append(signature, strconv.Itoa(len(ids))...)
	signature = append(signature, 0)
	for _, id := range ids {
		signature = append(signature, id...)
		signature = append(signature, 0)
		appendDecimal(calibration.ReceiverOffsets[id])
	}
	return signature
}

// appendClassification adds a classification to a render signature.
//
// Every field that can differ between two snapshots is included, including the reason: when a
// day's evidence lands the class may stay the same while its justification and hours change, and
// that is exactly the moment the operator is watching for.
func appendClassification(signature []byte, classification *model.ClassificationView) []byte {
	if classification == nil {
		return append(signature, 0)
	}
	signature = append(signature, 1)
	signature = append(signature, classification.Class...)
	signature = append(signature, 0)
	if classification.Provisional {
		signature = append(signature, 1)
	} else {
		signature = append(signature, 0)
	}
	if classification.ShowByDefault {
		signature = append(signature, 1)
	} else {
		signature = append(signature, 0)
	}
	signature = append(signature, classification.Candidate...)
	signature = append(signature, 0)
	if classification.ChangePending {
		signature = append(signature, 1)
	} else {
		signature = append(signature, 0)
	}
	signature = appendUint64(signature, uint64(classification.Confidence*1000))
	signature = appendUint64(signature, uint64(classification.HoursObserved))
	signature = appendUint64(signature, uint64(classification.DaysConsidered))
	signature = append(signature, classification.Reason...)
	return signature
}

// appendUint64 encodes a counter in a fixed width so the signature cannot collide with an
// adjacent field's bytes.
func appendUint64(buffer []byte, value uint64) []byte {
	for shift := 0; shift < 64; shift += 8 {
		buffer = append(buffer, byte(value>>shift))
	}
	return buffer
}
