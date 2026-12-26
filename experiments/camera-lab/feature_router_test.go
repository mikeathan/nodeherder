package main

import "testing"

func TestRouteFeature(t *testing.T) {
	ready := routeInput{Mode: modeONVIF, Delivering: true, Received: true, Trusted: true, Classes: defaultDetectorClasses()}
	with := func(change func(*routeInput)) routeInput {
		in := ready
		change(&in)
		return in
	}
	for name, test := range map[string]struct {
		kind signalKind
		in   routeInput
		want featureSource
	}{
		"trusted person":             {signalPerson, ready, sourceCamera},
		"untrusted person":           {signalPerson, with(func(in *routeInput) { in.Trusted = false }), sourceLocal},
		"camera without person":      {signalPerson, with(func(in *routeInput) { in.Received = false }), sourceLocal},
		"person forced local":        {signalPerson, with(func(in *routeInput) { in.ForcedLocal = true }), sourceLocal},
		"person while not proven":    {signalPerson, with(func(in *routeInput) { in.Delivering = false }), sourceLocal},
		"person, comparing":          {signalPerson, with(func(in *routeInput) { in.Mode = modeShadow }), sourceLocal},
		"motion needs no trust":      {signalMotion, with(func(in *routeInput) { in.Trusted = false }), sourceCamera},
		"motion while tracking":      {signalMotion, with(func(in *routeInput) { in.Tracking = true }), sourceLocal},
		"motion, signals off":        {signalMotion, with(func(in *routeInput) { in.Mode = modePixel }), sourceLocal},
		"vehicle only from camera":   {signalVehicle, with(func(in *routeInput) { in.Trusted = false }), sourceCamera},
		"vehicle never received":     {signalVehicle, with(func(in *routeInput) { in.Received = false }), sourceUnavailable},
		"line crossing":              {signalLineCross, with(func(in *routeInput) { in.Trusted = false }), sourceCamera},
		"line crossing, no events":   {signalLineCross, with(func(in *routeInput) { in.Delivering = false }), sourceUnavailable},
		"line crossing has no local": {signalLineCross, with(func(in *routeInput) { in.ForcedLocal = true }), sourceCamera},
	} {
		if got := routeFeature(test.kind, test.in); got.Source != test.want || got.Source != sourceCamera && got.Reason == "" && test.in.Delivering {
			t.Errorf("%s: got %+v, want %s", name, got, test.want)
		}
	}
}
