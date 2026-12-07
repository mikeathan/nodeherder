package domain

import (
	"bytes"
	"encoding/binary"
	"encoding/gob"
	"fmt"
	"math"
)

// metricValueMagic prefixes the compact metrics v2 value encoding. Legacy v1 values are
// raw gob streams and do not carry it, so readers can support both layouts.
var metricValueMagic = []byte{'N', 'H', '2'}

const (
	metricValueNumeric byte = 1
	metricValueBinary  byte = 2
	metricValueEnum    byte = 3
	metricValueGob     byte = 4
)

// EncodeMetricValue writes a compact, type-tagged value for metrics v2. Numeric values are
// normalized to float64, binary to one byte and strings to their UTF-8 bytes. Anything else
// falls back to gob so the write path never rejects a provider-specific value.
func EncodeMetricValue(value any) ([]byte, error) {
	switch v := value.(type) {
	case float64:
		return encodeNumeric(v), nil
	case float32:
		return encodeNumeric(float64(v)), nil
	case int:
		return encodeNumeric(float64(v)), nil
	case int8:
		return encodeNumeric(float64(v)), nil
	case int16:
		return encodeNumeric(float64(v)), nil
	case int32:
		return encodeNumeric(float64(v)), nil
	case int64:
		return encodeNumeric(float64(v)), nil
	case uint:
		return encodeNumeric(float64(v)), nil
	case uint8:
		return encodeNumeric(float64(v)), nil
	case uint16:
		return encodeNumeric(float64(v)), nil
	case uint32:
		return encodeNumeric(float64(v)), nil
	case uint64:
		return encodeNumeric(float64(v)), nil
	case bool:
		out := append([]byte(nil), metricValueMagic...)
		out = append(out, metricValueBinary)
		if v {
			return append(out, 1), nil
		}
		return append(out, 0), nil
	case string:
		out := append([]byte(nil), metricValueMagic...)
		out = append(out, metricValueEnum)
		return append(out, v...), nil
	default:
		var buffer bytes.Buffer
		if err := gob.NewEncoder(&buffer).Encode(v); err != nil {
			return nil, fmt.Errorf("encode metric value: %w", err)
		}
		out := append([]byte(nil), metricValueMagic...)
		out = append(out, metricValueGob)
		return append(out, buffer.Bytes()...), nil
	}
}

func encodeNumeric(value float64) []byte {
	out := make([]byte, len(metricValueMagic)+1+8)
	copy(out, metricValueMagic)
	out[len(metricValueMagic)] = metricValueNumeric
	binary.BigEndian.PutUint64(out[len(metricValueMagic)+1:], math.Float64bits(value))
	return out
}

// DecodeMetricValue reads a v2 tagged value or a legacy gob value. The expose type selects
// the legacy decoder; numeric results are returned as float64 so filters and aggregates share
// one representation. Unknown or corrupt values return an error instead of a zero value.
func DecodeMetricValue(exposeType string, raw []byte) (any, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("metric value is empty")
	}
	if bytes.HasPrefix(raw, metricValueMagic) {
		if len(raw) < len(metricValueMagic)+1 {
			return nil, fmt.Errorf("metric value is truncated")
		}
		payload := raw[len(metricValueMagic)+1:]
		switch raw[len(metricValueMagic)] {
		case metricValueNumeric:
			if len(payload) != 8 {
				return nil, fmt.Errorf("numeric metric value has %d bytes, want 8", len(payload))
			}
			return math.Float64frombits(binary.BigEndian.Uint64(payload)), nil
		case metricValueBinary:
			if len(payload) != 1 {
				return nil, fmt.Errorf("binary metric value has %d bytes, want 1", len(payload))
			}
			return payload[0] != 0, nil
		case metricValueEnum:
			return string(payload), nil
		case metricValueGob:
			return decodeGobByType(exposeType, payload)
		default:
			return nil, fmt.Errorf("unknown metric value tag %d", raw[len(metricValueMagic)])
		}
	}
	return decodeGobByType(exposeType, raw)
}

func decodeGobByType(exposeType string, raw []byte) (any, error) {
	switch exposeType {
	case "numeric":
		// v1 encoded the dynamic Go type; accept the numeric types the write path uses.
		for _, target := range []any{new(float64), new(float32), new(int64), new(int32), new(uint64), new(uint32)} {
			if err := gob.NewDecoder(bytes.NewReader(raw)).Decode(target); err == nil {
				return numericValue(target), nil
			}
		}
		return nil, fmt.Errorf("decode numeric metric value")
	case "binary":
		var value bool
		if err := gob.NewDecoder(bytes.NewReader(raw)).Decode(&value); err != nil {
			return nil, fmt.Errorf("decode binary metric value: %w", err)
		}
		return value, nil
	case "enum":
		var value string
		if err := gob.NewDecoder(bytes.NewReader(raw)).Decode(&value); err != nil {
			return nil, fmt.Errorf("decode enum metric value: %w", err)
		}
		return value, nil
	default:
		return nil, fmt.Errorf("unsupported metric type %q", exposeType)
	}
}

func numericValue(target any) float64 {
	switch v := target.(type) {
	case *float32:
		return float64(*v)
	case *float64:
		return *v
	case *int64:
		return float64(*v)
	case *int32:
		return float64(*v)
	case *uint64:
		return float64(*v)
	case *uint32:
		return float64(*v)
	default:
		return 0
	}
}
