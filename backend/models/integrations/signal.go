package integrations

// SignalKind identifies the scalar wire representation of a capability-owned signal.
type SignalKind string

const (
	// SignalKindNumber is a finite numeric scalar with an optional descriptor unit.
	SignalKindNumber SignalKind = "number"
	// SignalKindEnum is one of the descriptor's declared textual options.
	SignalKindEnum SignalKind = "enum"
)

// SignalOption is one allowed value of an enum signal. A nil Rank means the option cannot
// participate in ordered comparisons (for example an unknown severity); labels are safe text.
type SignalOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Rank  *int   `json:"rank,omitempty"`
}

// SignalDescriptor describes one stable scalar a capability exposes to automations. Descriptors
// are owned by the capability version and are safe to serialize to the authenticated editor.
type SignalDescriptor struct {
	ID      string         `json:"id"`
	Label   string         `json:"label"`
	Kind    SignalKind     `json:"kind"`
	Unit    string         `json:"unit,omitempty"`
	Ordered bool           `json:"ordered,omitempty"`
	Options []SignalOption `json:"options,omitempty"`
}

// SignalValue is a typed scalar extracted from a validated projected resource. Number is set
// only for number values and Text only for enum values; an unavailable signal is represented by
// the caller's presence boolean, never by a zero value here.
type SignalValue struct {
	Kind   SignalKind `json:"kind"`
	Number *float64   `json:"number,omitempty"`
	Text   string     `json:"text,omitempty"`
}

// NumberSignal wraps a present numeric value as a typed signal value. Nil reports absence.
func NumberSignal(value *float64) (SignalValue, bool) {
	if value == nil {
		return SignalValue{}, false
	}
	copied := *value
	return SignalValue{Kind: SignalKindNumber, Number: &copied}, true
}

// EnumSignal wraps a non-empty enum value as a typed signal value. Empty reports absence.
func EnumSignal(value string) (SignalValue, bool) {
	if value == "" {
		return SignalValue{}, false
	}
	return SignalValue{Kind: SignalKindEnum, Text: value}, true
}

// CloneSignalDescriptors returns an independent copy of descriptors and their option slices so
// consumers cannot mutate capability-owned definitions.
func CloneSignalDescriptors(descriptors []SignalDescriptor) []SignalDescriptor {
	if len(descriptors) == 0 {
		return []SignalDescriptor{}
	}
	out := make([]SignalDescriptor, len(descriptors))
	for index, descriptor := range descriptors {
		out[index] = descriptor
		out[index].Options = append([]SignalOption(nil), descriptor.Options...)
	}
	return out
}

// EqualSignalValues reports whether two present typed values are the same scalar. Kind and value
// must both match; nil/invalid values are never equal.
func EqualSignalValues(left, right SignalValue) bool {
	if left.Kind != right.Kind {
		return false
	}
	switch left.Kind {
	case SignalKindNumber:
		return left.Number != nil && right.Number != nil && *left.Number == *right.Number
	case SignalKindEnum:
		return left.Text != "" && left.Text == right.Text
	default:
		return false
	}
}
