package drainmpc

import (
	"errors"
	"math"
	"swplatform/internal/httputil"
)

func GasLevel(x GasInterlock) string {
	if !x.MeasurementValid {
		return "unknown_blocked"
	}
	if x.H2S >= 10 || x.CH4 >= 5 || x.CO >= 50 || x.O2 < 19.5 || x.O2 > 23.5 {
		return "emergency"
	}
	if x.H2S >= 5 || x.CH4 >= 1 || x.CO >= 25 || x.O2 < 20 {
		return "warning"
	}
	return "normal"
}
func ResetGas(x GasInterlock) error {
	if !x.Retested || !x.MeasurementValid || GasLevel(x) != "normal" || !x.VentConfirmed || !x.EvacuationCounted {
		return errors.New("复测、通风确认及人员撤离清点全部合格后方可复位")
	}
	return nil
}
func ScheduleCSO(x CSOSchedule) CSOSchedule {
	x.InputsValid = x.RainForecastMM >= 0 && x.StorageCapacityM3 > 0 && x.StorageAvailableM3 >= 0 && x.StorageAvailableM3 <= x.StorageCapacityM3 && x.RiverLevelM >= 0 && x.InfluentWeight >= 0
	riverRisk := 1 + math.Max(0, x.RiverLevelM-1.5)*0.1
	demand := x.RainForecastMM * 35 * math.Max(0.2, x.InfluentWeight) * riverRisk
	x.DiversionM3 = httputil.Round2(math.Min(x.StorageAvailableM3, demand))
	if demand > 0 {
		x.OverflowReductionPct = httputil.Round2(math.Min(100, x.DiversionM3/demand*100))
	}
	x.Status = "blocked"
	if x.SensorsComplete && x.InputsValid {
		x.Status = "proposed"
	}
	if x.SensorsComplete && x.InputsValid && x.Approved {
		x.Status = "ready"
	}
	return x
}
func SimulateMPC(x MPCRun) MPCRun {
	x.InputValid = x.COD > 0 && x.NH3N > 0 && x.TN > 0 && x.TP > 0 && x.DO > 0 && x.MLSS > 0 && x.BaselineAir > 0
	air := x.BaselineAir * math.Max(0.7, math.Min(1.15, 1+(x.NH3N-20)*0.004+(x.DO-2)*-0.025))
	x.TargetAir = httputil.Round2(air)
	x.ChemicalKg = httputil.Round2(math.Max(0, x.TP*3.5))
	x.ReturnRatio = httputil.Round3(math.Max(0.3, math.Min(0.8, 0.45+x.TN*0.003)))
	change := math.Abs(x.TargetAir-x.BaselineAir) / math.Max(x.BaselineAir, 1)
	x.WithinBounds = x.InputValid && change <= 0.15 && x.TargetAir >= 500 && x.TargetAir <= 1500 && x.ChemicalKg <= 100 && x.ReturnRatio >= 0.3 && x.ReturnRatio <= 0.8 && x.NH3N <= 30 && x.TN <= 45 && x.TP <= 5
	if !x.WithinBounds {
		x.TargetAir = x.BaselineAir
		x.Status = "rejected"
	} else {
		x.EnergySavingPct = httputil.Round2(math.Max(0, (x.BaselineAir-x.TargetAir)/math.Max(x.BaselineAir, 1)*100))
		x.Status = "simulated"
	}
	return x
}
func ShockPlan(x InfluentShock) InfluentShock {
	x.InputValid = x.FlowM3D > 0 && x.COD > 0 && x.ToxicityFactor >= 0 && x.BufferAvailableM3 >= 0
	x.DiversionHours = httputil.Round2(math.Min(24, x.BufferAvailableM3/math.Max(x.FlowM3D/24, 1)))
	x.AutoBypassAllowed = x.InputValid && x.SensorValid && x.ToxicityFactor <= 1 && x.COD <= 500
	x.Status = "manual_review"
	if !x.InputValid || !x.SensorValid || x.ToxicityFactor > 1 {
		x.Status = "emergency_dual_approval"
	}
	return x
}
func BalanceCHP(x CHPBalance) CHPBalance {
	valid := x.WetSludgeT >= 0 && x.MoisturePct >= 0 && x.MoisturePct <= 100 && x.HeatingValueMJkg >= 0 && x.BiogasM3 >= 0 && x.BiogasUsedM3 >= 0 && x.BiogasUsedM3 <= x.BiogasM3 && x.PowerKWh >= 0 && x.HeatMJ >= 0 && x.DryingHeatMJ >= 0
	x.MetersComplete = x.MetersComplete && valid
	x.DrySludgeT = httputil.Round2(x.WetSludgeT * (1 - x.MoisturePct/100))
	x.SludgeEnergyMJ = httputil.Round2(x.DrySludgeT * 1000 * x.HeatingValueMJkg)
	gasEnergy := x.BiogasUsedM3 * 21.5
	if gasEnergy > 0 {
		x.DeviationPct = httputil.Round2(math.Abs(gasEnergy-(x.PowerKWh*3.6+x.HeatMJ+x.DryingHeatMJ)) / gasEnergy * 100)
	} else {
		x.DeviationPct = 100
	}
	if !x.MetersComplete || math.Abs(x.DeviationPct) > 10 {
		x.Status = "deviation_blocked"
	} else if x.Confirmed {
		x.Status = "confirmed"
	} else {
		x.Status = "balanced"
	}
	return x
}
func ConfirmCHP(x CHPBalance) error {
	x = BalanceCHP(x)
	if !x.MetersComplete || math.Abs(x.DeviationPct) > 10 {
		return errors.New("计量缺失或能量守恒偏差超过±10%，禁止确认能源回收收益")
	}
	return nil
}
