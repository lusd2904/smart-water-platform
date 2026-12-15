package handler

import (
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// t29i7IotPointLatest is the persisted latest value for a bound monitor point.
type t29i7IotPointLatest struct {
	PointID    uint       `gorm:"column:point_id;type:BIGINT;primaryKey;autoIncrement:false" json:"pointId"`
	PlantID    uint       `gorm:"column:plant_id;type:BIGINT;not null;index:idx_iot_point_latest_plant_code,priority:1" json:"plantId"`
	PointCode  string     `gorm:"column:point_code;type:VARCHAR(128);not null;index:idx_iot_point_latest_plant_code,priority:2" json:"pointCode"`
	IotCode    string     `gorm:"column:iot_code;type:VARCHAR(40);not null" json:"iotCode"`
	PropCode   string     `gorm:"column:prop_code;type:VARCHAR(32);not null" json:"propCode"`
	Value      *float64   `gorm:"column:value;type:DOUBLE" json:"value"`
	Q          int8       `gorm:"column:q;type:TINYINT;not null" json:"q"`
	DevTS      *time.Time `gorm:"column:dev_ts;type:DATETIME" json:"devTs"`
	RecvTS     time.Time  `gorm:"column:recv_ts;type:DATETIME;not null" json:"recvTs"`
	Source     string     `gorm:"column:source;type:VARCHAR(16);not null" json:"source"`
	SampleSec  int        `gorm:"column:sample_sec" json:"sampleSec"`
	QualityRun int        `gorm:"column:quality_run" json:"-"`
	Fresh      bool       `gorm:"-" json:"fresh"`
	IsDemo     bool       `gorm:"-" json:"isDemo"`
	AsOf       *time.Time `gorm:"-" json:"asOf"`
}

func (t29i7IotPointLatest) TableName() string { return "iot_point_latest" }

// t29i7AlarmLimitHook lets the I6 implementation supply desired.alarmLimit.
// A configured zero is meaningful and disables the point's limit alarm.
var t29i7AlarmLimitHook func(db *gorm.DB, iotCode, propCode string) (float64, bool)

var t29i7OfflineAlarmLevels = map[string]int{
	"device":  2,
	"adapter": 2,
	"point":   2,
	"limit":   2,
}

func t29i7ResolveAlarmLimit(db *gorm.DB, iotCode, propCode string, fallback float64) float64 {
	if t29i7AlarmLimitHook != nil {
		if configured, ok := t29i7AlarmLimitHook(db, iotCode, propCode); ok {
			return configured
		}
	}
	return fallback
}

func init() {
	AddRoutes(func(h *H, _ *gin.RouterGroup) {
		if h == nil || h.DB == nil {
			return
		}
		if err := t29i7MigrateLatest(h.DB); err != nil {
			// The read helpers treat an unavailable latest table as missing data.
			return
		}
	})
}

func t29i7MigrateLatest(db *gorm.DB) error {
	return db.AutoMigrate(&t29i7IotPointLatest{})
}

func t29i7UpsertLatest(db *gorm.DB, rows []t29i7IotPointLatest) error {
	if db == nil || len(rows) == 0 {
		return nil
	}
	incoming := iotIncoming(db, "dev_ts")
	newer := "iot_point_latest.dev_ts IS NULL OR iot_point_latest.dev_ts < " + incoming
	set := clause.Set{
		{Column: clause.Column{Name: "plant_id"}, Value: gorm.Expr("CASE WHEN " + newer + " THEN " + iotIncoming(db, "plant_id") + " ELSE iot_point_latest.plant_id END")},
		{Column: clause.Column{Name: "point_code"}, Value: gorm.Expr("CASE WHEN " + newer + " THEN " + iotIncoming(db, "point_code") + " ELSE iot_point_latest.point_code END")},
		{Column: clause.Column{Name: "iot_code"}, Value: gorm.Expr("CASE WHEN " + newer + " THEN " + iotIncoming(db, "iot_code") + " ELSE iot_point_latest.iot_code END")},
		{Column: clause.Column{Name: "prop_code"}, Value: gorm.Expr("CASE WHEN " + newer + " THEN " + iotIncoming(db, "prop_code") + " ELSE iot_point_latest.prop_code END")},
		{Column: clause.Column{Name: "value"}, Value: gorm.Expr("CASE WHEN " + newer + " THEN " + iotIncoming(db, "value") + " ELSE iot_point_latest.value END")},
		{Column: clause.Column{Name: "q"}, Value: gorm.Expr("CASE WHEN " + newer + " THEN " + iotIncoming(db, "q") + " ELSE iot_point_latest.q END")},
		{Column: clause.Column{Name: "recv_ts"}, Value: gorm.Expr("CASE WHEN " + newer + " THEN " + iotIncoming(db, "recv_ts") + " ELSE iot_point_latest.recv_ts END")},
		{Column: clause.Column{Name: "source"}, Value: gorm.Expr("CASE WHEN " + newer + " THEN " + iotIncoming(db, "source") + " ELSE iot_point_latest.source END")},
		{Column: clause.Column{Name: "sample_sec"}, Value: gorm.Expr("CASE WHEN " + newer + " THEN " + iotIncoming(db, "sample_sec") + " ELSE iot_point_latest.sample_sec END")},
		{Column: clause.Column{Name: "quality_run"}, Value: gorm.Expr("CASE WHEN " + newer + " THEN " + iotIncoming(db, "quality_run") + " ELSE iot_point_latest.quality_run END")},
		// Keep dev_ts last: MySQL evaluates conflict assignments from left to right.
		{Column: clause.Column{Name: "dev_ts"}, Value: gorm.Expr("CASE WHEN " + newer + " THEN " + incoming + " ELSE iot_point_latest.dev_ts END")},
	}
	return db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "point_id"}}, DoUpdates: set}).CreateInBatches(&rows, 100).Error
}

// IotLatestByPlant returns scoped latest rows and marks whether each row is fresh.
// Missing tables and query failures are represented as an empty result.
func IotLatestByPlant(db *gorm.DB, plantIDs []uint) ([]t29i7IotPointLatest, error) {
	if db == nil || len(plantIDs) == 0 {
		return []t29i7IotPointLatest{}, nil
	}
	var rows []t29i7IotPointLatest
	if err := db.Raw("SELECT * FROM iot_point_latest WHERE plant_id IN ? ORDER BY plant_id, point_code", plantIDs).Scan(&rows).Error; err != nil {
		return []t29i7IotPointLatest{}, nil
	}
	return t29i7MarkFresh(db, rows, time.Now()), nil
}

// IotLatestByPointIDs reads requested points while also enforcing the caller's plant scope.
func IotLatestByPointIDs(db *gorm.DB, plantIDs, pointIDs []uint) ([]t29i7IotPointLatest, error) {
	if db == nil || len(plantIDs) == 0 || len(pointIDs) == 0 {
		return []t29i7IotPointLatest{}, nil
	}
	var rows []t29i7IotPointLatest
	if err := db.Raw("SELECT * FROM iot_point_latest WHERE plant_id IN ? AND point_id IN ? ORDER BY plant_id, point_code", plantIDs, pointIDs).Scan(&rows).Error; err != nil {
		return []t29i7IotPointLatest{}, nil
	}
	return t29i7MarkFresh(db, rows, time.Now()), nil
}

// IotLatestMeasuredByPlant applies the measured-value contract to a scoped read.
func IotLatestMeasuredByPlant(db *gorm.DB, plantIDs []uint) ([]t29i7IotPointLatest, error) {
	rows, err := IotLatestByPlant(db, plantIDs)
	if err != nil || len(rows) == 0 {
		return rows, err
	}
	out := rows[:0]
	for _, row := range rows {
		if row.Source == "mqtt" && row.Q == iotQOK && row.Fresh && row.Value != nil {
			out = append(out, row)
		}
	}
	return out, nil
}

func t29i7MarkFresh(db *gorm.DB, rows []t29i7IotPointLatest, now time.Time) []t29i7IotPointLatest {
	if len(rows) == 0 {
		return rows
	}
	ids := make([]uint, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.PointID)
	}
	type periodRow struct {
		PointID   uint
		SampleSec int
	}
	periods := map[uint]int{}
	var configs []periodRow
	if err := db.Table("iot_bind AS b").
		Select("b.target_id AS point_id, MAX(p.sample_sec) AS sample_sec").
		Joins("JOIN iot_property AS p ON p.product_key = b.product_key AND p.code = b.prop_code").
		Where("b.target = ? AND b.target_id IN ?", "monitor", ids).
		Group("b.target_id").Scan(&configs).Error; err == nil {
		for _, cfg := range configs {
			periods[cfg.PointID] = cfg.SampleSec
		}
	}
	for i := range rows {
		sec := periods[rows[i].PointID]
		if sec <= 0 {
			sec = rows[i].SampleSec
		}
		if sec <= 0 {
			sec = iotDefaultSampleSec
		}
		freshFor := 15 * time.Minute
		if period := time.Duration(sec*iotOfflinePeriods) * time.Second; period > freshFor {
			freshFor = period
		}
		rows[i].Fresh = !rows[i].RecvTS.IsZero() && !rows[i].RecvTS.After(now) && now.Sub(rows[i].RecvTS) <= freshFor
		rows[i].IsDemo = rows[i].Source != "mqtt"
		asOf := rows[i].RecvTS
		rows[i].AsOf = &asOf
	}
	return rows
}

// t29i7Sample is the last distinct sample, rather than the last MQTT delivery.
// The latest row restores this watermark and the flat run after an ingest restart.
type t29i7Sample struct {
	At, Recv                       time.Time
	Value                          float64
	Present, Fault, Maint, Missing bool
	Q                              int8
	Seq                            int64
}

func (g *iotIngest) t29i7QualityRun(code, prop string) int {
	if g.qst == nil {
		return 0
	}
	return g.qst.mem[iotQKey(code, prop)].run
}

// Check all raw destinations together before judging quality. This also covers
// raw-only bindings after restart, when there is no monitor latest watermark.
func (g *iotIngest) t29i7PersistedDuplicates(bindings []iotBindInfo, tel iotTelemetry, at time.Time) map[string]bool {
	duplicates := map[string]bool{}
	if g.db == nil {
		return duplicates
	}
	var monitorIDs []uint
	var deviceKeys [][]any
	for _, b := range bindings {
		if tel.Props[b.Prop] == nil {
			continue
		}
		switch b.Target {
		case "monitor":
			monitorIDs = append(monitorIDs, b.TargetID)
		case "device":
			if b.TargetCode != "" && len(b.TargetCode) <= 16 {
				deviceKeys = append(deviceKeys, []any{b.TargetID, b.TargetCode})
			}
		}
	}
	monitors := map[uint]bool{}
	devices := map[string]bool{}
	for start := 0; start < len(monitorIDs); start += 100 {
		var rows []IotMonReading
		if err := g.db.Select("point_id").Where("point_id IN ? AND ts = ?", monitorIDs[start:min(start+100, len(monitorIDs))], at).Find(&rows).Error; err != nil {
			return duplicates
		}
		for _, row := range rows {
			monitors[row.PointID] = true
		}
	}
	for start := 0; start < len(deviceKeys); start += 100 {
		var rows []IotDevReading
		if err := g.db.Select("device_id", "code").Where("(device_id, code) IN ? AND ts = ?", deviceKeys[start:min(start+100, len(deviceKeys))], at).Find(&rows).Error; err != nil {
			return duplicates
		}
		for _, row := range rows {
			devices[fmt.Sprintf("%d/%s", row.DeviceID, row.Code)] = true
		}
	}
	expected, found := map[string]int{}, map[string]int{}
	for _, b := range bindings {
		if tel.Props[b.Prop] == nil {
			continue
		}
		switch b.Target {
		case "monitor":
			expected[b.Prop]++
			if monitors[b.TargetID] {
				found[b.Prop]++
			}
		case "device":
			if b.TargetCode != "" && len(b.TargetCode) <= 16 {
				expected[b.Prop]++
				if devices[fmt.Sprintf("%d/%s", b.TargetID, b.TargetCode)] {
					found[b.Prop]++
				}
			}
		}
	}
	for prop, count := range expected {
		duplicates[prop] = count > 0 && found[prop] == count
	}
	return duplicates
}

func t29i7TelemetrySource(source string, demo bool) string {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case "simulated", "demo_feed", "seed":
		return strings.ToLower(strings.TrimSpace(source))
	case "", "mqtt":
		if !demo {
			return "mqtt"
		}
	}
	return "simulated"
}

func t29i7SampleSec(b iotBindInfo) int {
	if b.SampleSec > 0 {
		return b.SampleSec
	}
	if b.Rule.SampleSec > 0 {
		return b.Rule.SampleSec
	}
	return iotDefaultSampleSec
}

// A metric binding of the same device/property takes precedence over a physical
// monitor code. No metric is inferred from a device code or attribute spelling.
func t29i7PointCode(b iotBindInfo, bindings []iotBindInfo, plant uint) string {
	code := ""
	for _, binding := range bindings {
		if binding.Prop == b.Prop && binding.Target == "metric" && binding.TargetID == plant && binding.TargetCode != "" {
			if code == "" || binding.TargetCode < code {
				code = binding.TargetCode
			}
		}
	}
	if code != "" {
		return code
	}
	if b.TargetCode != "" {
		return b.TargetCode
	}
	return b.Prop
}

func (g *iotIngest) t29i7IsResend(code, prop string, at time.Time, seq int64, rule iotPropRule, present bool, value float64, fault, maint bool) bool {
	previous, ok := g.t29i7Samples[iotQKey(code, prop)]
	if !ok {
		return false
	}
	if at.Equal(previous.At) {
		return true
	}
	if seq != 0 && previous.Seq != 0 && seq == previous.Seq {
		return true
	}
	period := time.Duration(t29i7SampleSec(iotBindInfo{Rule: rule})) * time.Second
	// Identical deliveries inside one acquisition period do not count toward flat
	// quality. Equal values at subsequent acquisition periods remain real samples.
	return !previous.Missing && at.After(previous.At) && at.Sub(previous.At) < period && present == previous.Present && (!present || value == previous.Value) && fault == previous.Fault && maint == previous.Maint
}

func (g *iotIngest) t29i7JudgeSample(code, prop string, at, recv time.Time, source string, rule iotPropRule, present bool, value float64, fault, maint bool) (int8, bool) {
	key := iotQKey(code, prop)
	previous, ok := g.t29i7Samples[key]
	if source != "mqtt" || (ok && !at.After(previous.At)) {
		return iotJudgeQ(newIotQState(), key, rule, present, value, fault, maint), false
	}
	if g.qst == nil {
		g.qst = newIotQState()
	}
	if ok && (previous.Missing || recv.Sub(previous.Recv) > iotTimeoutDuration(rule.SampleSec)) {
		delete(g.qst.mem, key)
	}
	q := iotJudgeQ(g.qst, key, rule, present, value, fault, maint)
	if g.t29i7Samples == nil {
		g.t29i7Samples = map[string]t29i7Sample{}
	}
	g.t29i7Samples[key] = t29i7Sample{At: at, Recv: recv, Value: value, Present: present, Fault: fault, Maint: maint, Q: q, Missing: !present}
	return q, true
}

func t29i7MissingEvidence(code, prop string) string {
	evidence, _ := json.Marshal(struct {
		Kind     string `json:"kind"`
		IotCode  string `json:"iotCode"`
		PropCode string `json:"propCode"`
	}{"iot_missing", code, prop})
	return string(evidence)
}

func (g *iotIngest) t29i7PointReport(code, prop string, plant uint, q int8) {
	if q == iotQMissing {
		g.t29i7OpenAlarm(t29i7MissingEvidence(code, prop), plant, "数据质量", t29i7OfflineAlarmLevels["point"], "物联网属性缺报", fmt.Sprintf("设备 %s 属性 %s 未取得采样值", code, prop))
	} else {
		g.t29i7CloseAlarm(t29i7MissingEvidence(code, prop))
	}
}

func (g *iotIngest) t29i7CheckPointMissing(now time.Time) {
	if g.db == nil {
		return
	}
	type expiredBatch struct {
		points []uint
		keys   []string
	}
	expired := map[int]*expiredBatch{}
	for code, bindings := range g.binds {
		device := g.dev[code]
		if device == nil {
			continue
		}
		if source := g.t29i7DeviceSources[code]; source != "" && source != "mqtt" {
			continue
		}
		byProp := map[string][]iotBindInfo{}
		for _, binding := range bindings {
			byProp[binding.Prop] = append(byProp[binding.Prop], binding)
		}
		for prop, list := range byProp {
			key := iotQKey(code, prop)
			sample, ok := g.t29i7Samples[key]
			last := sample.Recv
			if !ok || last.IsZero() {
				last = device.t29i7CreatedAt
				if last.IsZero() {
					last = g.t29i7StartedAt
				}
			}
			period := t29i7SampleSec(list[0])
			if last.IsZero() || now.Sub(last) <= iotTimeoutDuration(period) {
				continue
			}
			g.t29i7PointReport(code, prop, device.PlantID, iotQMissing)
			if g.qst != nil {
				delete(g.qst.mem, key)
			}
			var points []uint
			for _, binding := range list {
				if binding.Target == "monitor" {
					points = append(points, binding.TargetID)
					delete(g.alarm, binding.TargetID)
				}
			}
			if sample.Missing {
				continue
			}
			if expired[period] == nil {
				expired[period] = &expiredBatch{}
			}
			expired[period].points = append(expired[period].points, points...)
			expired[period].keys = append(expired[period].keys, key)
			sample.Recv = last
			if g.t29i7Samples == nil {
				g.t29i7Samples = map[string]t29i7Sample{}
			}
			g.t29i7Samples[key] = sample
		}
	}
	for period, batch := range expired {
		if g.t29i7LatestReady && len(batch.points) > 0 {
			if err := g.db.Model(&t29i7IotPointLatest{}).Where("point_id IN ? AND source = ? AND recv_ts < ?", batch.points, "mqtt", now.Add(-iotTimeoutDuration(period))).Updates(map[string]any{"value": nil, "q": iotQMissing, "quality_run": 0}).Error; err != nil {
				log.Printf("[iot] 标记属性缺报: %v", err)
				continue
			}
		}
		for _, key := range batch.keys {
			sample := g.t29i7Samples[key]
			sample.Missing = true
			g.t29i7Samples[key] = sample
		}
	}
}

func (g *iotIngest) t29i7RestoreSamples() {
	if g.db == nil {
		return
	}
	if g.t29i7DeviceSources == nil {
		g.t29i7DeviceSources = map[string]string{}
	}
	if g.db.Migrator().HasTable(&IotShadow{}) {
		var shadows []IotShadow
		if err := g.db.Select("iot_code", "reported").Find(&shadows).Error; err == nil {
			for _, shadow := range shadows {
				if g.t29i7DeviceSources[shadow.IotCode] != "" {
					continue
				}
				var reported struct {
					Source string `json:"source"`
					IsDemo bool   `json:"isDemo"`
				}
				if json.Unmarshal([]byte(shadow.Reported), &reported) == nil && (reported.Source != "" || reported.IsDemo) {
					g.t29i7DeviceSources[shadow.IotCode] = t29i7TelemetrySource(reported.Source, reported.IsDemo)
				}
			}
		}
	}
	if !g.t29i7LatestReady {
		return
	}
	var rows []t29i7IotPointLatest
	if err := g.db.Find(&rows).Error; err != nil {
		return
	}
	if g.t29i7Samples == nil {
		g.t29i7Samples = map[string]t29i7Sample{}
	}
	if g.t29i7DeviceSources == nil {
		g.t29i7DeviceSources = map[string]string{}
	}
	if g.qst == nil {
		g.qst = newIotQState()
	}
	for _, row := range rows {
		if row.DevTS == nil {
			continue
		}
		if row.Source != "mqtt" {
			if g.t29i7DeviceSources[row.IotCode] == "" {
				g.t29i7DeviceSources[row.IotCode] = row.Source
			}
			continue
		}
		g.t29i7DeviceSources[row.IotCode] = "mqtt"
		key := iotQKey(row.IotCode, row.PropCode)
		if previous, ok := g.t29i7Samples[key]; ok && !row.DevTS.After(previous.At) {
			continue
		}
		sample := t29i7Sample{At: *row.DevTS, Recv: row.RecvTS, Q: row.Q, Present: row.Value != nil, Fault: row.Q == iotQFault, Maint: row.Q == iotQMaint, Missing: row.Q == iotQMissing}
		if row.Value != nil {
			sample.Value = *row.Value
			if !sample.Missing {
				g.qst.mem[key] = iotQMem{value: *row.Value, run: max(1, row.QualityRun)}
			}
		}
		g.t29i7Samples[key] = sample
	}
}
