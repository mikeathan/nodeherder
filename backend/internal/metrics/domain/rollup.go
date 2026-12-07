package domain

import (
	"encoding/binary"
	"fmt"
	"math"
	"time"
)

// Rollup resolutions persisted by the history rollup layer. They are bucket widths, not
// display zones: bucket starts are aligned to UTC epoch multiples and rendered in the hub
// zone by the frontend.
const (
	RollupResolutionMinute = "1m"
	RollupResolutionHour   = "1h"
)

// rollupValueMagic prefixes the rollup value encoding. The fourth byte is the format
// version, so a future aggregate shape can be rejected instead of misread.
var rollupValueMagic = []byte{'N', 'H', 'R', 1}

const rollupValueSize = 4 + 1 + 8*5

// RollupValue is one numeric aggregate bucket. Count is the number of contributing raw
// samples; Sum/Min/Max/Last cover those samples and Mean is derived from Sum and Count.
// A zero Count is invalid: an empty bucket is a gap and must not be stored.
type RollupValue struct {
	Count uint64
	Sum   float64
	Min   float64
	Max   float64
	Last  float64
}

// Mean returns the count-weighted average of the bucket, or 0 for an empty bucket.
func (v RollupValue) Mean() float64 {
	if v.Count == 0 {
		return 0
	}
	return v.Sum / float64(v.Count)
}

// AddSample folds one finite sample into the bucket and updates Last. Non-finite samples
// and sums that would overflow are ignored: a corrupt reading must not make the whole
// rollup window unencodable and block the watermark.
func (v *RollupValue) AddSample(value float64) {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return
	}
	if v.Count > 0 && math.IsInf(v.Sum+value, 0) {
		return
	}
	if v.Count == 0 {
		v.Min = value
		v.Max = value
	} else {
		v.Min = math.Min(v.Min, value)
		v.Max = math.Max(v.Max, value)
	}
	v.Sum += value
	v.Count++
	v.Last = value
}

// Merge folds a later bucket into v. Callers must pass buckets in timestamp order so Last
// remains the newest sample's value.
func (v *RollupValue) Merge(next RollupValue) {
	if next.Count == 0 {
		return
	}
	if v.Count == 0 {
		*v = next
		return
	}
	if math.IsInf(v.Sum+next.Sum, 0) {
		return
	}
	v.Count += next.Count
	v.Sum += next.Sum
	v.Min = math.Min(v.Min, next.Min)
	v.Max = math.Max(v.Max, next.Max)
	v.Last = next.Last
}

// EncodeRollupValue writes the versioned binary bucket value. It rejects empty or
// non-finite buckets so corrupt input can never be stored as a plausible reading.
func EncodeRollupValue(resolution string, value RollupValue) ([]byte, error) {
	if err := validateRollupResolution(resolution); err != nil {
		return nil, err
	}
	if value.Count == 0 {
		return nil, fmt.Errorf("rollup value is empty")
	}
	for name, number := range map[string]float64{
		"sum": value.Sum, "min": value.Min, "max": value.Max, "last": value.Last,
	} {
		if math.IsNaN(number) || math.IsInf(number, 0) {
			return nil, fmt.Errorf("rollup %s is not finite", name)
		}
	}
	out := make([]byte, 0, rollupValueSize)
	out = append(out, rollupValueMagic...)
	out = append(out, rollupResolutionCode(resolution))
	out = binary.BigEndian.AppendUint64(out, value.Count)
	for _, number := range []float64{value.Sum, value.Min, value.Max, value.Last} {
		out = binary.BigEndian.AppendUint64(out, math.Float64bits(number))
	}
	return out, nil
}

// DecodeRollupValue reads a bucket value and checks its resolution tag. Truncated,
// version-mismatched, resolution-mismatched and non-finite values return an error.
func DecodeRollupValue(resolution string, raw []byte) (RollupValue, error) {
	if err := validateRollupResolution(resolution); err != nil {
		return RollupValue{}, err
	}
	if len(raw) != rollupValueSize || string(raw[:len(rollupValueMagic)]) != string(rollupValueMagic) {
		return RollupValue{}, fmt.Errorf("rollup value has an unsupported format")
	}
	if raw[len(rollupValueMagic)] != rollupResolutionCode(resolution) {
		return RollupValue{}, fmt.Errorf("rollup value resolution does not match %q", resolution)
	}
	offset := len(rollupValueMagic) + 1
	value := RollupValue{Count: binary.BigEndian.Uint64(raw[offset:])}
	offset += 8
	numbers := make([]float64, 4)
	for index := range numbers {
		numbers[index] = math.Float64frombits(binary.BigEndian.Uint64(raw[offset:]))
		offset += 8
		if math.IsNaN(numbers[index]) || math.IsInf(numbers[index], 0) {
			return RollupValue{}, fmt.Errorf("rollup value is not finite")
		}
	}
	value.Sum, value.Min, value.Max, value.Last = numbers[0], numbers[1], numbers[2], numbers[3]
	if value.Count == 0 {
		return RollupValue{}, fmt.Errorf("rollup value is empty")
	}
	return value, nil
}

func validateRollupResolution(resolution string) error {
	switch resolution {
	case RollupResolutionMinute, RollupResolutionHour:
		return nil
	default:
		return fmt.Errorf("unsupported rollup resolution %q", resolution)
	}
}

func rollupResolutionCode(resolution string) byte {
	if resolution == RollupResolutionHour {
		return 2
	}
	return 1
}

// RollupPeriod returns the bucket width for a supported resolution. Unknown resolutions
// return zero; callers validate first.
func RollupPeriod(resolution string) time.Duration {
	switch resolution {
	case RollupResolutionMinute:
		return time.Minute
	case RollupResolutionHour:
		return time.Hour
	default:
		return 0
	}
}

// RollupBucketStart aligns t down to its UTC epoch bucket start for resolution.
func RollupBucketStart(t time.Time, resolution string) time.Time {
	period := int64(RollupPeriod(resolution) / time.Second)
	if period <= 0 {
		return t
	}
	seconds := t.Unix()
	offset := seconds % period
	if offset < 0 {
		offset += period
	}
	return time.Unix(seconds-offset, 0).UTC()
}
