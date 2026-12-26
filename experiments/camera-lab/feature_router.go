package main

// signalKind is something a camera can report by itself.
type signalKind string

const (
	signalMotion    signalKind = "motion"
	signalPerson    signalKind = "person"
	signalPet       signalKind = "pet"
	signalVehicle   signalKind = "vehicle"
	signalLineCross signalKind = "lineCross"
	signalIntrusion signalKind = "intrusion"
	signalTamper    signalKind = "tamper"
)

// signalKinds is the display order.
var signalKinds = []signalKind{signalMotion, signalPerson, signalPet, signalVehicle, signalLineCross, signalIntrusion, signalTamper}

// localClasses are the detector classes that find the same thing locally.
var localClasses = map[signalKind][]string{
	signalPerson:  {"person"},
	signalPet:     {"cat", "dog"},
	signalVehicle: {"car", "truck", "bus", "motorcycle", "bicycle"},
}

// isObject reports whether the kind names what was seen, which the local
// detector may be able to check.
func (k signalKind) isObject() bool { return localClasses[k] != nil }

// canBeLocal reports whether the lab has a local method at all.
func (k signalKind) canBeLocal() bool { return k == signalMotion || k.isObject() }

type featureSource string

const (
	sourceCamera      featureSource = "camera"
	sourceLocal       featureSource = "local"
	sourceUnavailable featureSource = "unavailable"
)

// featureRoute says who does a job now and why.
type featureRoute struct {
	Source featureSource `json:"source"`
	Reason string        `json:"reason"`
}

// routeInput is what is known about one kind on the connected camera.
type routeInput struct {
	Mode        string
	Delivering  bool   // notifications are proven to arrive
	NotReady    string // why not, when Delivering is false
	Received    bool   // this camera has sent the kind before
	Trusted     bool
	ForcedLocal bool
	Tracking    bool     // the camera may turn by itself
	Classes     []string // what the local detector looks for
}

// routeFeature chooses between camera and local work for one kind. It never
// looks at the camera model: only what the camera has sent counts.
func routeFeature(kind signalKind, in routeInput) featureRoute {
	fallback := featureRoute{Source: sourceUnavailable}
	if kind == signalMotion || lookedForLocally(kind, in.Classes) {
		fallback.Source = sourceLocal
	}
	because := func(reason string) featureRoute {
		fallback.Reason = reason
		return fallback
	}
	switch {
	case in.Mode == modePixel:
		return because("camera signals are off")
	case in.Mode == modeShadow:
		return because("comparing only")
	case in.ForcedLocal && kind.canBeLocal():
		return because("set to local")
	case !in.Delivering:
		return because(in.NotReady)
	case kind == signalMotion && in.Tracking:
		return because("the camera may turn by itself")
	case kind == signalMotion:
		return featureRoute{sourceCamera, "camera motion arrives"}
	case !in.Received:
		return because("not received from this camera yet")
	case fallback.Source == sourceUnavailable:
		return featureRoute{sourceCamera, "only the camera can report it"}
	case !in.Trusted:
		return because("checked locally until you trust the camera")
	}
	return featureRoute{sourceCamera, "trusted"}
}

func lookedForLocally(kind signalKind, classes []string) bool {
	for _, wanted := range localClasses[kind] {
		for _, class := range classes {
			if class == wanted {
				return true
			}
		}
	}
	return false
}
