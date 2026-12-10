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

// 窨井液位/流量：已绑定物联网且 30 分钟内有读数的监测点用最新读数覆盖 Last；没有绑定或读数过期的沿用原值。
func TestDrIotOverlayLast(t *testing.T) {
	h, p1, _ := dr2bTestDB(t)
	var lv model.MonitorPoint
	if err := h.DB.Where("code = ?", "JWY1").First(&lv).Error; err != nil {
		t.Fatal(err)
	}
	stale := model.MonitorPoint{PlantID: p1, Code: "JWY9", Name: "过期液位", Kind: "level", Target: "manhole", TargetID: lv.TargetID, Unit: "m", Limit: 2.2, Online: true, Last: 1.1}
	if err := h.DB.Create(&stale).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	h.DB.Create(&model.MonitorReading{PointID: lv.ID, TS: now.Add(-2 * time.Minute), Value: 3.3})
	h.DB.Create(&model.MonitorReading{PointID: stale.ID, TS: now.Add(-2 * time.Hour), Value: 9.9})
	load := func() []model.MonitorPoint {
		var pts []model.MonitorPoint
		h.DB.Where("id IN ?", []uint{lv.ID, stale.ID}).Order("id").Find(&pts)
		if len(pts) != 2 {
			t.Fatalf("应取到 2 个监测点，得到 %d", len(pts))
		}
		return pts
	}

	// 1) 没有 iot_bind 表：不覆盖
	pts := load()
	if n := h.drIotOverlayLast(pts, now); n != 0 || pts[0].Last != lv.Last {
		t.Fatalf("无 iot_bind 表时不应覆盖，得到 n=%d last=%v", n, pts[0].Last)
	}

	// 2) 有表但没有绑定：不覆盖
	if err := h.DB.AutoMigrate(&IotBind{}); err != nil {
		t.Fatal(err)
	}
	pts = load()
	if n := h.drIotOverlayLast(pts, now); n != 0 || pts[0].Last != lv.Last {
		t.Fatalf("未绑定时不应覆盖，得到 n=%d last=%v", n, pts[0].Last)
	}

	// 3) 两点都绑定：新鲜读数覆盖，过期读数不覆盖
	for _, p := range []model.MonitorPoint{lv, stale} {
		b := IotBind{IotCode: "T" + p.Code, PropCode: "level", Target: "monitor", TargetID: p.ID, TargetCode: p.Code, Agg: "last"}
		if err := h.DB.Create(&b).Error; err != nil {
			t.Fatal(err)
		}
	}
	pts = load()
	n := h.drIotOverlayLast(pts, now)
	if n != 1 || pts[0].Last != 3.3 || pts[1].Last != 1.1 {
		t.Fatalf("应只覆盖有新鲜读数的点，得到 n=%d last=%v/%v", n, pts[0].Last, pts[1].Last)
	}
}
