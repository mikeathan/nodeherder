package main

import (
	"testing"
	"time"
)

func TestAgreementCountsEachSideOnce(t *testing.T) {
	start := time.Now()
	at := func(seconds int) time.Time { return start.Add(time.Duration(seconds) * time.Second) }
	event := func(id int64, from, to int, person bool) motionEvent {
		end := at(to)
		result := personResult{Status: "done"}
		if person {
			result.setDetections([]objectDetection{{Label: "person", Confidence: 0.9}})
		}
		return motionEvent{ID: id, Source: "motion", Time: at(from), EndTime: &end, Person: result}
	}
	agreement := newSignalAgreement()
	agreement.update(nil, nil, start)
	events := []motionEvent{event(3, 200, 210, true), event(2, 100, 110, false), event(1, 10, 20, true)}
	episodes := []signalEpisode{
		{signalPerson, at(12), at(18)},
		{signalPerson, at(101), at(105)}, // the lab saw nobody
		{signalPerson, at(300), at(305)}, // no event at all
		{signalMotion, at(300), at(305)}, // the same movement under two topics
		{signalMotion, at(300), at(305)},
	}
	for range 2 { // a second look must not count again
		agreement.update(events, episodes, at(400))
	}
	person := agreement.counts[signalPerson]
	if person.Both != 1 || person.CameraOnly != 2 || person.LocalOnly != 1 || person.DelaySecs != 2 {
		t.Fatalf("person: got %+v", person)
	}
	if motion := agreement.counts[signalMotion]; motion.LocalOnly != 3 || motion.CameraOnly != 1 {
		t.Fatalf("motion: got %+v", motion)
	}
}

func TestAgreementWaitsForUnfinishedEvents(t *testing.T) {
	start := time.Now()
	agreement := newSignalAgreement()
	agreement.update(nil, nil, start)
	end := start.Add(20 * time.Second)
	open := motionEvent{ID: 1, Source: "motion", Time: start.Add(time.Second)}
	agreement.update([]motionEvent{open}, nil, start.Add(time.Minute))
	open.EndTime = &end
	agreement.update([]motionEvent{open}, nil, start.Add(2*time.Minute))
	if got := agreement.counts[signalMotion].LocalOnly; got != 1 {
		t.Fatalf("counted %d times, want once after it ended", got)
	}
}

func TestAgreementIncludesASignalThatStillLasts(t *testing.T) {
	now := time.Now()
	signals := connectedSignals(modeShadow, now)
	signals.Compare(nil, now)
	began := now.Add(time.Second)
	end := now.Add(10 * time.Second)
	later := now.Add(time.Minute)
	for at := began; !at.After(later); at = at.Add(time.Second) {
		report(signals, at, signalMotion)
	}
	signals.Compare([]motionEvent{{ID: 1, Source: "motion", Time: began, EndTime: &end}}, later)
	if got := signals.Status(later).Agreement[signalMotion]; got.Both != 1 || got.LocalOnly != 0 {
		t.Fatalf("got %+v", got)
	}
}
