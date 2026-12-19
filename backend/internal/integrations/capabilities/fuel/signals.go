package fuel

import model "node-herder/models/integrations"

// Signals describes the bounded fuel station count and cheapest-per-grade price signals exposed
// to automations. Prices are integer pence per litre from the validated resource.
func (Adapter) Signals() []model.SignalDescriptor {
	return []model.SignalDescriptor{
		{ID: "station_count", Label: "Stations in radius", Kind: model.SignalKindNumber},
		fuelSignal("cheapest.e10", "Cheapest E10"),
		fuelSignal("cheapest.e5", "Cheapest E5"),
		fuelSignal("cheapest.b7", "Cheapest B7"),
		fuelSignal("cheapest.b10", "Cheapest B10"),
		fuelSignal("cheapest.hvo", "Cheapest HVO"),
		fuelSignal("cheapest.other", "Cheapest other fuel"),
	}
}

func fuelSignal(id, label string) model.SignalDescriptor {
	return model.SignalDescriptor{ID: id, Label: label, Kind: model.SignalKindNumber, Unit: "p/L"}
}

// ReadSignal extracts one declared scalar from a validated projected fuel snapshot. Absent
// grades report unavailable rather than zero; station count is always present.
func (Adapter) ReadSignal(resource model.Resource, signal string) (model.SignalValue, bool, error) {
	fuel, err := decodeFuel(resource)
	if err != nil {
		return model.SignalValue{}, false, err
	}
	if signal == "station_count" {
		count := float64(len(fuel.Stations))
		value, ok := model.NumberSignal(&count)
		return value, ok, nil
	}
	grade, ok := signalGrade(signal)
	if !ok {
		return model.SignalValue{}, false, model.Fail("unknown_signal", "This integration signal is not supported.")
	}
	cheapest := 0
	for _, station := range fuel.Stations {
		for _, price := range station.Prices {
			if price.Grade != grade || price.PencePerLitre <= 0 {
				continue
			}
			if cheapest == 0 || price.PencePerLitre < cheapest {
				cheapest = price.PencePerLitre
			}
		}
	}
	if cheapest == 0 {
		return model.SignalValue{}, false, nil
	}
	value := float64(cheapest)
	typed, ok := model.NumberSignal(&value)
	return typed, ok, nil
}

func signalGrade(signal string) (model.FuelGrade, bool) {
	switch signal {
	case "cheapest.e10":
		return model.FuelGradeE10, true
	case "cheapest.e5":
		return model.FuelGradeE5, true
	case "cheapest.b7":
		return model.FuelGradeB7, true
	case "cheapest.b10":
		return model.FuelGradeB10, true
	case "cheapest.hvo":
		return model.FuelGradeHVO, true
	case "cheapest.other":
		return model.FuelGradeOther, true
	default:
		return "", false
	}
}
