package main

import (
	"maps"
	"slices"
	"time"
)

const (
	// agreementSlack is how far apart both sides may notice the same thing.
	agreementSlack = 5 * time.Second
	// agreementSettle leaves time for the last detection of an event.
	agreementSettle = 15 * time.Second
)

// agreementCount says how often camera and lab saw the same thing.
type agreementCount struct {
	Both       int     `json:"both"`
	CameraOnly int     `json:"cameraOnly"`
	LocalOnly  int     `json:"localOnly"`
	DelaySecs  float64 `json:"delaySeconds"` // mean; positive when the camera was later than the event start
	delays     int     // events behind DelaySecs
}

// signalAgreement compares camera reports with local events, to show whether the
// camera can be trusted before anything depends on it.
type signalAgreement struct {
	counts      map[signalKind]agreementCount
	lastEventID int64
	since       time.Time // nothing before is compared
	// comparedTo is the start of the last episode counted per kind. Cameras send
	// motion under two topics at once, which must count as one.
	comparedTo map[signalKind]time.Time
}

func newSignalAgreement() *signalAgreement {
	return &signalAgreement{counts: map[signalKind]agreementCount{}, comparedTo: map[signalKind]time.Time{}}
}

func (a *signalAgreement) snapshot() map[signalKind]agreementCount { return maps.Clone(a.counts) }

// update counts finished events, then camera episodes that no event covers.
// Events may be in any order.
func (a *signalAgreement) update(events []motionEvent, episodes []signalEpisode, now time.Time) {
	if a.since.IsZero() {
		// Start fresh: earlier events had no camera reports to compare with.
		a.since = now
		for _, event := range events {
			a.lastEventID = max(a.lastEventID, event.ID)
		}
		return
	}
	events = slices.DeleteFunc(slices.Clone(events), func(event motionEvent) bool { return event.Source != "motion" })
	slices.SortFunc(events, func(x, y motionEvent) int { return int(x.ID - y.ID) })
	for _, event := range events {
		if event.ID <= a.lastEventID {
			continue
		}
		if event.EndTime == nil || now.Sub(*event.EndTime) < agreementSettle {
			break // later events wait too, so that none is skipped
		}
		a.lastEventID = event.ID
		a.countEvent(event, episodes)
	}
	settled := now.Add(-agreementSettle)
	for _, episode := range episodes {
		if !episode.start.After(a.since) || !episode.start.After(a.comparedTo[episode.kind]) || episode.end.After(settled) {
			continue
		}
		a.comparedTo[episode.kind] = episode.start
		if !slices.ContainsFunc(events, func(event motionEvent) bool { return overlaps(event, episode) }) {
			a.add(episode.kind, func(count *agreementCount) { count.CameraOnly++ })
		}
	}
}

func (a *signalAgreement) countEvent(event motionEvent, episodes []signalEpisode) {
	for _, kind := range signalKinds {
		local, known := seenLocally(event, kind)
		if !known {
			continue
		}
		at := slices.IndexFunc(episodes, func(episode signalEpisode) bool { return episode.kind == kind && overlaps(event, episode) })
		switch {
		case at >= 0 && local:
			delay := episodes[at].start.Sub(event.Time)
			a.add(kind, func(count *agreementCount) {
				count.Both++
				if delay < -agreementSlack {
					return // it began with an earlier event
				}
				count.DelaySecs = (count.DelaySecs*float64(count.delays) + delay.Seconds()) / float64(count.delays+1)
				count.delays++
			})
		case at >= 0:
			a.add(kind, func(count *agreementCount) { count.CameraOnly++ })
		case local:
			a.add(kind, func(count *agreementCount) { count.LocalOnly++ })
		}
	}
}

func (a *signalAgreement) add(kind signalKind, change func(*agreementCount)) {
	count := a.counts[kind]
	change(&count)
	a.counts[kind] = count
}

// seenLocally reports whether the lab saw the kind; known is false when it did
// not or could not look.
func seenLocally(event motionEvent, kind signalKind) (seen, known bool) {
	if kind == signalMotion {
		return true, true
	}
	if !kind.isObject() || event.Person.Status != "done" {
		return false, false
	}
	for _, class := range localClasses[kind] {
		if event.Person.labelConfidence(class) > 0 {
			return true, true
		}
	}
	// Vehicles are normally not looked for, so not finding one says nothing.
	return false, kind != signalVehicle
}

func overlaps(event motionEvent, episode signalEpisode) bool {
	if episode.end.Before(event.Time.Add(-agreementSlack)) {
		return false
	}
	return event.EndTime == nil || !episode.start.After(event.EndTime.Add(agreementSlack))
}
