package automations

import (
	"encoding/json"
	"fmt"
	"math"
	"node-herder/models/devices"
	"time"
)

// SunEventKind identifies one daily solar instant a SunTrigger can start
// from. Dawn and dusk are civil twilight (spec 104 Q2): labelled as such in
// the editor, never nautical or astronomical twilight.
type SunEventKind string

const (
	// SunEventSunrise is the upper limb reaching the horizon (zenith 90.833°).
	SunEventSunrise SunEventKind = "sunrise"
	// SunEventSunset is the upper limb leaving the horizon (zenith 90.833°).
	SunEventSunset SunEventKind = "sunset"
	// SunEventDawn is civil dawn: the sun reaches 6° below the horizon.
	SunEventDawn SunEventKind = "dawn"
	// SunEventDusk is civil dusk: the sun falls 6° below the horizon.
	SunEventDusk SunEventKind = "dusk"
)

// sunZenithDegrees returns the NOAA zenith angle for the event and whether
// it is a morning (sun ascending) instant. Unknown kinds report false.
func (k SunEventKind) sunZenithDegrees() (zenith float64, morning bool, ok bool) {
	switch k {
	case SunEventSunrise:
		return 90.833, true, true
	case SunEventSunset:
		return 90.833, false, true
	case SunEventDawn:
		return 96.0, true, true
	case SunEventDusk:
		return 96.0, false, true
	default:
		return 0, false, false
	}
}

// ParseSunEventKind validates a wire event value; unknown values are a
// configuration error, never a silent default.
func ParseSunEventKind(value string) (SunEventKind, bool) {
	kind := SunEventKind(value)
	_, _, ok := kind.sunZenithDegrees()
	return kind, ok
}

// maxSunOffsetMinutes bounds a trigger offset to ±12 hours: larger offsets
// would routinely land on a neighbouring day's event and confuse the editor.
const maxSunOffsetMinutes = 720

// ValidateSunTriggerFields is the publish-time gate shared by the sun
// handler and SunTrigger.Process: a known event and an in-range offset.
func ValidateSunTriggerFields(event string, offsetMinutes int) error {
	if _, ok := ParseSunEventKind(event); !ok {
		return fmt.Errorf("unknown sun event %q", event)
	}
	if offsetMinutes < -maxSunOffsetMinutes || offsetMinutes > maxSunOffsetMinutes {
		return fmt.Errorf("sun offsetMinutes must be between %d and %d", -maxSunOffsetMinutes, maxSunOffsetMinutes)
	}
	return nil
}

// solarEvent computes the instant the sun reaches the event's zenith angle
// on the local date containing `date` in `zone`, using the NOAA fractional
// year algorithm (accuracy ≈±2 minutes, spec 104 SC-01). The calculation
// is pure: no network, no clock reads of its own. ok=false means the sun
// never reaches that angle that day (polar day/night, or a twilight-less
// summer night) — callers skip the day, never fabricate a time.
func solarEvent(latitude, longitude float64, date time.Time, zone *time.Location, kind SunEventKind) (time.Time, bool) {
	zenith, morning, known := kind.sunZenithDegrees()
	if !known || zone == nil {
		return time.Time{}, false
	}
	local := date.In(zone)
	utcMidnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
	julianDay := float64(utcMidnight.Unix())/86400.0 + 2440587.5
	julianCentury := (julianDay - 2451545.0) / 36525.0

	geomMeanLong := 280.46646 + julianCentury*(36000.76983+0.0003032*julianCentury)
	geomMeanAnom := 357.52911 + julianCentury*(35999.05029-0.0001537*julianCentury)
	eccentricity := 0.016708634 - julianCentury*(0.000042037+0.0000001267*julianCentury)

	anomRad := degToRad(geomMeanAnom)
	sunEqCenter := math.Sin(anomRad)*(1.914602-julianCentury*(0.004817+0.000014*julianCentury)) +
		math.Sin(2*anomRad)*(0.019993-0.000101*julianCentury) + math.Sin(3*anomRad)*0.000289
	trueLong := geomMeanLong + sunEqCenter
	omega := 125.04 - 1934.136*julianCentury
	apparentLong := trueLong - 0.00569 - 0.00478*math.Sin(degToRad(omega))

	meanObliq := 23 + (26+(21.448-julianCentury*(46.815+julianCentury*(0.00059-julianCentury*0.001813)))/60)/60
	obliqCorr := meanObliq + 0.00256*math.Cos(degToRad(omega))

	declination := math.Asin(math.Sin(degToRad(obliqCorr)) * math.Sin(degToRad(apparentLong)))
	varianceY := math.Pow(math.Tan(degToRad(obliqCorr)/2), 2)
	eqOfTime := 4 * radToDeg(varianceY*math.Sin(2*degToRad(geomMeanLong))-
		2*eccentricity*math.Sin(anomRad)+
		4*eccentricity*varianceY*math.Sin(anomRad)*math.Cos(2*degToRad(geomMeanLong))-
		0.5*varianceY*varianceY*math.Sin(4*degToRad(geomMeanLong))-
		1.25*eccentricity*eccentricity*math.Sin(2*anomRad))

	latRad := degToRad(latitude)
	cosHourAngle := (math.Cos(degToRad(zenith)) - math.Sin(latRad)*math.Sin(declination)) /
		(math.Cos(latRad) * math.Cos(declination))
	if cosHourAngle > 1 || cosHourAngle < -1 {
		return time.Time{}, false
	}
	hourAngle := radToDeg(math.Acos(cosHourAngle))

	var minutesUTC float64
	if morning {
		minutesUTC = 720 - 4*(longitude+hourAngle) - eqOfTime
	} else {
		minutesUTC = 720 - 4*(longitude-hourAngle) - eqOfTime
	}
	instant := utcMidnight.Add(time.Duration(minutesUTC * float64(time.Minute)))
	return instant.In(zone), true
}

func degToRad(degrees float64) float64 { return degrees * math.Pi / 180 }

func radToDeg(radians float64) float64 { return radians * 180 / math.Pi }

// maxSunScanDays bounds the forward day scan for the next occurrence. One
// year of days covers every polar-day recovery; the scan is pure arithmetic
// and stops at the first hit, so the cap is a safety bound, not a cost.
const maxSunScanDays = 400

// nextSolarFire returns the first instant strictly after `from` at which
// the event (plus offset) occurs, scanning local dates forward. Days where
// the event does not occur are skipped. ok=false means no occurrence exists
// within the scan bound (effectively permanent polar day/night).
func nextSolarFire(latitude, longitude float64, kind SunEventKind, offset time.Duration, from time.Time, zone *time.Location) (time.Time, bool) {
	local := from.In(zone)
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, zone)
	for scanned := 0; scanned < maxSunScanDays; scanned++ {
		if eventAt, ok := solarEvent(latitude, longitude, day, zone, kind); ok {
			candidate := eventAt.Add(offset)
			if candidate.After(from) {
				return candidate, true
			}
		}
		day = day.AddDate(0, 0, 1)
	}
	return time.Time{}, false
}

// SunTrigger is a timer-primary trigger (spec 104, ADR-001): it starts from
// a computed solar instant, never from a device payload. Name carries the
// event value (the editor sets both), so manual runs match by event name
// exactly like device triggers match by property name.
type SunTrigger struct {
	BaseTrigger
	Event         string `json:"event"`
	OffsetMinutes int    `json:"offsetMinutes"`
}

// NewSunTrigger builds an empty sun trigger for the editor's default event.
func NewSunTrigger(event string, offsetMinutes int) *SunTrigger {
	return &SunTrigger{
		BaseTrigger: BaseTrigger{
			Actions:    []MqttAction{},
			Type:       SunTriggerType,
			Conditions: []Condition{},
			Name:       event,
		},
		Event:         event,
		OffsetMinutes: offsetMinutes,
	}
}

// UnmarshalJSON decodes the base trigger (name/type/conditions/actions)
// through BaseTrigger's registry-aware decoder, then reads the sun fields
// BaseTrigger knows nothing about. Without this override the promoted
// BaseTrigger method would silently drop event/offsetMinutes.
func (t *SunTrigger) UnmarshalJSON(data []byte) error {
	if err := t.BaseTrigger.UnmarshalJSON(data); err != nil {
		return err
	}
	var extra struct {
		Event         string `json:"event"`
		OffsetMinutes int    `json:"offsetMinutes"`
	}
	if err := json.Unmarshal(data, &extra); err != nil {
		return fmt.Errorf("unmarshal sun trigger fields: %w", err)
	}
	t.Event = extra.Event
	t.OffsetMinutes = extra.OffsetMinutes
	return nil
}

// AffectedBy always returns false: device payloads never select a sun
// trigger (spec 068 guard, ADR-001). Selection happens only through the
// sun handler's timer or a manual run.
func (t *SunTrigger) AffectedBy(ctx AutomationContext, changes map[string]interface{}) bool {
	return false
}

// Process evaluates conditions then actions for one timer/manual fire. The
// timer is the primary input, so (unlike device triggers) a sun trigger
// with no conditions may run; condition semantics otherwise match device
// triggers exactly through the shared gate.
func (t *SunTrigger) Process(ctx AutomationContext) error {
	if err := ValidateSunTriggerFields(t.Event, t.OffsetMinutes); err != nil {
		return err
	}
	if !conditionsPermitExecution(t.Conditions, t.Actions, t.GetName(), ctx, conditionPolicy{
		allowWithoutConditions: true,
		requireValueChange:     false,
	}) {
		return nil
	}
	return t.executeActions(ctx)
}

// SunScheduledEvent is the run input the sun handler fires. It carries the
// host device (looked up fresh at fire time) for condition exposes; it is
// never manual, so device-trigger no-condition blocking cannot misfire.
type SunScheduledEvent struct {
	device *devices.Device
}

// NewSunScheduledEvent wraps the host device for one scheduled fire.
func NewSunScheduledEvent(device *devices.Device) *SunScheduledEvent {
	return &SunScheduledEvent{device: device}
}

// Type reports the scheduled origin for logging/routing distinguishability.
func (e *SunScheduledEvent) Type() string { return "sun" }
