package domain

import (
	"node-herder/utils"
	"testing"
)

func TestEncodeDecodeMetricValue(t *testing.T) {
	tests := []struct {
		name       string
		exposeType string
		value      any
		want       any
	}{
		{name: "float64", exposeType: "numeric", value: 21.5, want: 21.5},
		{name: "float32", exposeType: "numeric", value: float32(21.5), want: 21.5},
		{name: "int", exposeType: "numeric", value: 3, want: 3.0},
		{name: "bool true", exposeType: "binary", value: true, want: true},
		{name: "bool false", exposeType: "binary", value: false, want: false},
		{name: "enum", exposeType: "enum", value: "heating", want: "heating"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			raw, err := EncodeMetricValue(testCase.value)
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := DecodeMetricValue(testCase.exposeType, raw)
			if err != nil {
				t.Fatal(err)
			}
			if decoded != testCase.want {
				t.Fatalf("decoded = %#v (%T), want %#v (%T)", decoded, decoded, testCase.want, testCase.want)
			}
		})
	}
}

func TestDecodeMetricValueAcceptsLegacyGob(t *testing.T) {
	tests := []struct {
		name       string
		exposeType string
		value      any
		want       any
	}{
		{name: "legacy numeric", exposeType: "numeric", value: float32(12.5), want: 12.5},
		{name: "legacy binary", exposeType: "binary", value: true, want: true},
		{name: "legacy enum", exposeType: "enum", value: "idle", want: "idle"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			raw, err := utils.AnyToByteArray(testCase.value)
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := DecodeMetricValue(testCase.exposeType, raw)
			if err != nil {
				t.Fatal(err)
			}
			if decoded != testCase.want {
				t.Fatalf("decoded = %#v, want %#v", decoded, testCase.want)
			}
		})
	}
}

func TestDecodeMetricValueRejectsCorruptInput(t *testing.T) {
	if _, err := DecodeMetricValue("numeric", nil); err == nil {
		t.Fatal("empty value was accepted")
	}
	if _, err := DecodeMetricValue("numeric", []byte{'N', 'H', '2'}); err == nil {
		t.Fatal("truncated tagged value was accepted")
	}
	if _, err := DecodeMetricValue("numeric", []byte{'N', 'H', '2', metricValueNumeric, 1, 2}); err == nil {
		t.Fatal("short numeric value was accepted")
	}
	if _, err := DecodeMetricValue("numeric", []byte{'N', 'H', '2', 99}); err == nil {
		t.Fatal("unknown tag was accepted")
	}
}
