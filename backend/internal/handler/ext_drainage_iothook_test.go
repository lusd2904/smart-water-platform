package handler

import (
	"testing"
	"time"

	"swplatform/internal/model"
)

// 易涝点水深：绑定物联网监测点（IOTW{id}d）且 30 分钟内有读数时优先读物联网，否则回退 dr_waterlog_readings 种子。
func TestDrWaterlogIotFirst(t *testing.T) {
	h, p1, _ := dr2bTestDB(t)
	var wp DrWaterlogPoint
	if err := h.DB.Where("code = ?", "YL1").First(&wp).Error; err != nil {
		t.Fatal(err)
	}
	snapOf := func() DrWaterlogSnap {
		snaps, _ := h.drWaterlogSnapshot([]uint{p1})
		for _, s := range snaps {
			if s.ID == wp.ID {
				return s
			}
		}
		t.Fatalf("快照里没有易涝点 %d", wp.ID)
		return DrWaterlogSnap{}
	}

	// 1) 未绑定物联网监测点：读种子 12cm
	if s := snapOf(); s.Source != "seed" || s.DepthCm != 12 {
		t.Fatalf("无物联网数据时应回退种子 12cm，得到 source=%s depth=%v", s.Source, s.DepthCm)
	}

	// 2) 只有过期读数（2 小时前）：仍回退种子
	mp := model.MonitorPoint{PlantID: p1, Code: iotPtCode("W", wp.ID, "d"), Name: "易涝点积水", Kind: "iot", Target: "waterlog", TargetID: wp.ID, Unit: "cm", Limit: 30}
	if err := h.DB.Create(&mp).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	h.DB.Create(&model.MonitorReading{PointID: mp.ID, TS: now.Add(-2 * time.Hour), Value: 45})
	if s := snapOf(); s.Source != "seed" || s.DepthCm != 12 {
		t.Fatalf("物联网读数过期时应回退种子，得到 source=%s depth=%v", s.Source, s.DepthCm)
	}

	// 3) 有新鲜读数：读物联网最新值，持续时长从最近一次无积水读数起算，7 日峰值取 MAX
	h.DB.Create(&model.MonitorReading{PointID: mp.ID, TS: now.Add(-40 * time.Minute), Value: 0.2})
	h.DB.Create(&model.MonitorReading{PointID: mp.ID, TS: now.Add(-20 * time.Minute), Value: 18})
	h.DB.Create(&model.MonitorReading{PointID: mp.ID, TS: now.Add(-5 * time.Minute), Value: 20})
	s := snapOf()
	if s.Source != "iot" || s.DepthCm != 20 {
		t.Fatalf("应优先读物联网 20cm，得到 source=%s depth=%v", s.Source, s.DepthCm)
	}
	if s.Max7dCm != 45 {
		t.Fatalf("7 日峰值应为 45，得到 %v", s.Max7dCm)
	}
	if s.DurationMin < 34 || s.DurationMin > 36 {
		t.Fatalf("持续时长应约 35 分钟，得到 %d", s.DurationMin)
	}
	if s.Level != drDepthLevel(20) {
		t.Fatalf("积水等级应按物联网水深计算，得到 %s", s.Level)
	}
}
