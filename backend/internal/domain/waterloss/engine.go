package waterloss

import (
	"gorm.io/gorm"
	"math"
	"strings"
	"swplatform/internal/httputil"
	"time"
)

type requestError struct {
	status  int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(message string) error   { return requestError{400, message} }
func finite(v float64) bool          { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func conflict() error                { return requestError{409, "记录已办理，请刷新后查看"} }

func normalizeZone(z *PmzZone) error {
	z.ZoneCode, z.ZoneName, z.WorstPointDesc = strings.TrimSpace(z.ZoneCode), strings.TrimSpace(z.ZoneName), strings.TrimSpace(z.WorstPointDesc)
	if z.ZoneCode == "" || z.ZoneName == "" || z.WorstPointDesc == "" {
		return invalid("请填写分区编号、名称和最不利点描述")
	}
	if !finite(z.BasePressureMPa) || z.BasePressureMPa <= 0 || !finite(z.BaseLeakM3D) || z.BaseLeakM3D < 0 || !finite(z.FavadN1) || z.FavadN1 < 0.5 || z.FavadN1 > 1.5 {
		return invalid("基准压力须大于零，基准漏量须非负，漏失指数须为0.5至1.5")
	}
	if z.Status == "" {
		z.Status = "运行中"
	}
	if z.Status != "运行中" && z.Status != "停用" {
		return invalid("分区状态须为运行中或停用")
	}
	return nil
}

// calculateSaving 按分区基准和幂律核算，最不利点低于红线时拒绝办理。
func calculateSaving(z PmzZone, target, worst float64) (float64, error) {
	if !finite(z.BasePressureMPa) || z.BasePressureMPa <= 0 || !finite(z.BaseLeakM3D) || z.BaseLeakM3D < 0 || !finite(z.FavadN1) || z.FavadN1 < 0.5 || z.FavadN1 > 1.5 {
		return 0, invalid("分区核算基准无效")
	}
	if z.Status != "运行中" {
		return 0, invalid("停用分区禁止编制和发布调压方案")
	}
	if !finite(target) || target <= 0 || target > z.BasePressureMPa {
		return 0, invalid("目标压力须大于零且不得超过分区基准压力")
	}
	if !finite(worst) || worst < 0.16 {
		return 0, invalid("最不利点压力不得低于0.16兆帕，禁止发布")
	}
	v := httputil.Round2(math.Max(0, z.BaseLeakM3D*(1-math.Pow(target/z.BasePressureMPa, z.FavadN1))))
	if !finite(v) {
		return 0, invalid("节水核算结果超出有效范围")
	}
	return v, nil
}
func normalizeSchedule(s *PrvSchedule, z PmzZone) error {
	s.ScheduleNo, s.WindowLabel = strings.TrimSpace(s.ScheduleNo), strings.TrimSpace(s.WindowLabel)
	if s.ScheduleNo == "" || s.WindowLabel == "" {
		return invalid("请填写方案编号和调压时段")
	}
	saving, err := calculateSaving(z, s.TargetPressureMPa, s.WorstPointPressureMPa)
	if err != nil {
		return err
	}
	s.BasePressureMPa, s.BaseLeakM3D, s.FavadN1, s.ExpectedSavingM3D = z.BasePressureMPa, z.BaseLeakM3D, z.FavadN1, saving
	return nil
}
func normalizeAlert(a *MnfAlert) error {
	a.AlertNo, a.MonitorDate, a.Remark = strings.TrimSpace(a.AlertNo), strings.TrimSpace(a.MonitorDate), strings.TrimSpace(a.Remark)
	if a.AlertNo == "" {
		return invalid("请填写告警编号")
	}
	if _, err := time.Parse("2006-01-02", a.MonitorDate); err != nil {
		return invalid("监测日期须为有效的年月日")
	}
	if !finite(a.GrossMnfM3H) || !finite(a.LegalNightM3H) || !finite(a.ThresholdM3H) || a.GrossMnfM3H < 0 || a.LegalNightM3H < 0 || a.ThresholdM3H < 0 {
		return invalid("夜间最小流量、合法用水量和阈值须为非负数")
	}
	a.SuspectLeakM3H = httputil.Round2(math.Max(0, a.GrossMnfM3H-a.LegalNightM3H))
	if !finite(a.SuspectLeakM3H) {
		return invalid("疑似漏失流量超出有效范围")
	}
	a.Status = "待处置"
	return nil
}

type verifyInput struct {
	Verifier         string   `json:"verifier"`
	AfterLeakM3H     *float64 `json:"afterLeakM3H"`
	AfterPressureMPa *float64 `json:"afterPressureMPa"`
}

func verifyRepair(db *gorm.DB, row *LeakRepair, in verifyInput) error {
	in.Verifier = strings.TrimSpace(in.Verifier)
	if in.Verifier == "" || strings.EqualFold(in.Verifier, strings.TrimSpace(row.Repairer)) {
		return invalid("验收人须填写且必须与修复人员不同")
	}
	if in.AfterLeakM3H == nil || in.AfterPressureMPa == nil {
		return invalid("请填写修复后漏失流量和压力")
	}
	if !finite(row.BeforeLeakM3H) || !finite(*in.AfterLeakM3H) || *in.AfterLeakM3H < 0 || *in.AfterLeakM3H >= row.BeforeLeakM3H {
		return invalid("修复后漏失须非负且实质低于修复前漏失")
	}
	if !finite(*in.AfterPressureMPa) || *in.AfterPressureMPa < 0.16 {
		return invalid("修复后压力不得低于0.16兆帕")
	}
	now := time.Now()
	saved := httputil.Round2(row.BeforeLeakM3H - *in.AfterLeakM3H)
	if !finite(saved) {
		return invalid("节水流量超出有效范围")
	}
	result := db.Model(&LeakRepair{}).Where("id = ? AND plant_id = ? AND status = ?", row.ID, row.PlantID, "修复中").Updates(map[string]any{"verifier": in.Verifier, "after_leak_m3_h": *in.AfterLeakM3H, "after_pressure_m_pa": *in.AfterPressureMPa, "saved_leak_m3_h": saved, "status": "已验收", "verified_at": now})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return conflict()
	}
	row.Verifier, row.AfterLeakM3H, row.AfterPressureMPa, row.SavedLeakM3H, row.Status, row.VerifiedAt = in.Verifier, in.AfterLeakM3H, in.AfterPressureMPa, saved, "已验收", &now
	return nil
}
