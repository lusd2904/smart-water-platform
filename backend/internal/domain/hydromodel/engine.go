package hydromodel

import (
	"errors"
	"swplatform/internal/httputil"
)

type ThreeLineInput struct{ RadarCoverage, RainGaugeOnline, HydroQC, Threshold, RainMM, RunoffCoefficient float64 }
type ThreeLineResult struct {
	Coverage, RainMM, RunoffMM float64
	Status                     string
	CanPublish                 bool
}

func FuseThreeLines(in ThreeLineInput) ThreeLineResult {
	coverage := (in.RadarCoverage + in.RainGaugeOnline + in.HydroQC) / 3
	if coverage < 0 {
		coverage = 0
	}
	if coverage > 1 {
		coverage = 1
	}
	status := "ready"
	if coverage < in.Threshold {
		status = "degraded"
	}
	return ThreeLineResult{Coverage: httputil.Round4(coverage), RainMM: httputil.Round2(in.RainMM * coverage), RunoffMM: httputil.Round2(in.RainMM * coverage * in.RunoffCoefficient), Status: status, CanPublish: status == "ready"}
}

type XAJInput struct{ AreaKM2, InitialRainMM, EvapMM, StorageMM, RunoffCoefficient float64 }
type XAJResult struct{ PeakM3S, VolumeM3 float64 }

func SimulateXAJ(in XAJInput) XAJResult {
	effective := in.InitialRainMM - in.EvapMM - in.StorageMM
	if effective < 0 {
		effective = 0
	}
	volume := effective * in.AreaKM2 * 1000 * in.RunoffCoefficient
	peak := volume / (6 * 3600) * 2.5
	return XAJResult{PeakM3S: httputil.Round2(peak), VolumeM3: httputil.Round2(volume)}
}
func ValidateTaxMeter(valid bool, reading *float64) error {
	if !valid || reading == nil {
		return errors.New("缺少有效表计读数，禁止核税")
	}
	return nil
}
func ValidateEvacuationBasis(reviewed bool) error {
	if !reviewed {
		return errors.New("须经专家复核审签后方可作为撤离依据")
	}
	return nil
}
