package domain

import (
	"math"
	"testing"
	"time"
)

func TestRollupValueCodecRoundTrip(t *testing.T) {
	original := RollupValue{Count: 3, Sum: 30, Min: 5, Max: 15, Last: 15}
	for _, resolution := range []string{RollupResolutionMinute, RollupResolutionHour} {
		raw, err := EncodeRollupValue(resolution, original)
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := DecodeRollupValue(resolution, raw)
		if err != nil {
			t.Fatal(err)
		}
		if decoded != original {
			t.Fatalf("%s decoded = %+v, want %+v", resolution, decoded, original)
		}
		if decoded.Mean() != 10 {
			t.Fatalf("mean = %v, want 10", decoded.Mean())
		}
	}
}

func TestRollupValueCodecRejectsCorruptInput(t *testing.T) {
	valid, err := EncodeRollupValue(RollupResolutionMinute, RollupValue{Count: 1, Sum: 1, Min: 1, Max: 1, Last: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeRollupValue(RollupResolutionHour, valid); err == nil {
		t.Fatal("resolution mismatch accepted")
	}
	if _, err := DecodeRollupValue(RollupResolutionMinute, valid[:len(valid)-1]); err == nil {
		t.Fatal("truncated value accepted")
	}
	if _, err := DecodeRollupValue(RollupResolutionMinute, []byte("not-a-rollup")); err == nil {
		t.Fatal("unknown format accepted")
	}
	if _, err := EncodeRollupValue(RollupResolutionMinute, RollupValue{}); err == nil {
		t.Fatal("empty bucket accepted")
	}
	if _, err := EncodeRollupValue(RollupResolutionMinute, RollupValue{Count: 1, Sum: math.NaN(), Min: 1, Max: 1, Last: 1}); err == nil {
		t.Fatal("non-finite bucket accepted")
	}
}

func TestRollupValueIgnoresNonFiniteSamples(t *testing.T) {
	var value RollupValue
	value.AddSample(math.NaN())
	value.AddSample(math.Inf(1))
	value.AddSample(10)
	if value.Count != 1 || value.Sum != 10 || value.Last != 10 {
		t.Fatalf("non-finite samples were counted: %+v", value)
	}
	overflow := RollupValue{}
	overflow.AddSample(math.MaxFloat64)
	overflow.AddSample(math.MaxFloat64)
	if overflow.Count != 1 || math.IsInf(overflow.Sum, 0) {
		t.Fatalf("overflowing sum was accepted: %+v", overflow)
	}
}

func TestRollupValueMergePreservesCountWeighting(t *testing.T) {
	var hour RollupValue
	hour.AddSample(10)
	hour.AddSample(20)
	second := RollupValue{}
	second.AddSample(5)
	hour.Merge(second)
	if hour.Count != 3 || hour.Sum != 35 || hour.Min != 5 || hour.Max != 20 || hour.Last != 5 {
		t.Fatalf("merged = %+v", hour)
	}
	if hour.Mean() != 35.0/3.0 {
		t.Fatalf("mean = %v", hour.Mean())
	}
	if empty := (RollupValue{}); empty.Mean() != 0 {
		t.Fatal("empty mean should be zero")
	}
}

func TestRollupBucketStartAlignsToUTCEpoch(t *testing.T) {
	at := time.Date(2024, time.January, 2, 12, 34, 56, 789, time.UTC)
	if got := RollupBucketStart(at, RollupResolutionMinute); !got.Equal(time.Date(2024, time.January, 2, 12, 34, 0, 0, time.UTC)) {
		t.Fatalf("minute start = %v", got)
	}
	if got := RollupBucketStart(at, RollupResolutionHour); !got.Equal(time.Date(2024, time.January, 2, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("hour start = %v", got)
	}
	if got := RollupBucketStart(time.Unix(-1, 0), RollupResolutionMinute); !got.Equal(time.Unix(-60, 0)) {
		t.Fatalf("negative timestamp start = %v", got)
	}
}

func TestRollupResultCollectsBucketsAndBounds(t *testing.T) {
	raw, err := EncodeRollupValue(RollupResolutionMinute, RollupValue{Count: 4, Sum: 40, Min: 5, Max: 15, Last: 12})
	if err != nil {
		t.Fatal(err)
	}
	result := &RollupResult{Type: "numeric", Resolution: RollupResolutionMinute, Limit: 1}
	at := time.Unix(100, 0)
	if err := result.Collect(at, raw); err != nil {
		t.Fatal(err)
	}
	if len(result.Data) != 1 || result.Data[0].Timestamp != at.UnixMilli() {
		t.Fatalf("unexpected point: %+v", result.Data)
	}
	point := result.Data[0]
	if point.Count != 4 || point.Min == nil || *point.Min != 5 || point.Max == nil || *point.Max != 15 {
		t.Fatalf("unexpected aggregate: %+v", point)
	}
	if point.Value != float32(10) {
		t.Fatalf("mean = %v", point.Value)
	}
	if err := result.Collect(at.Add(time.Minute), raw); err != nil {
		t.Fatal(err)
	}
	if !result.Partial || len(result.Data) != 1 {
		t.Fatalf("limit not enforced: %+v", result)
	}
	if err := result.Collect(at, []byte("bad")); err != nil {
		t.Fatalf("limit should short-circuit before decoding: %v", err)
	}
	unlimited := &RollupResult{Type: "numeric", Resolution: RollupResolutionMinute}
	if err := unlimited.Collect(at, []byte("bad")); err == nil {
		t.Fatal("corrupt bucket accepted")
	}
}
