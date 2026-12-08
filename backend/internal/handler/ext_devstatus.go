package handler

// 演示数据设备状态校正：原始造数按健康度阈值生成故障/检修，厂内故障率约 10%、检修约 20%，
// 演示观感像“全厂瘫痪”。启动时按厂幂等校正为贴近真实运营的比例：
//   - 每厂只保留 1–2 个工艺单元带故障（小厂 1 个），每个单元最多 2 台，优先保留有在线振动读数的关键设备，
//     便于演示“点故障 → 看 PHM”；
//   - 检修保留约 3.5%（至少 2 台）；
//   - 其余故障/检修设备改为运行，健康度抬升到 84–94。
// 判定条件：厂内工艺设备故障率 > 3% 才执行，校正后不会再次触发；不改 seed，已有库（含云上 MySQL）重启后端即生效。

import (
	"fmt"
	"hash/fnv"
	"math"
	"math/rand"
	"sort"

	"swplatform/internal/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	devCalibFaultTrigger = 0.03  // 故障率超过该值才校正
	devCalibMaintRatio   = 0.035 // 检修保留比例
	devCalibFaultPerUnit = 2     // 每个带故障单元最多保留的故障台数
)

func init() {
	AddRoutes(func(h *H, a *gin.RouterGroup) {
		if n, err := h.devCalibrate(); err != nil {
			fmt.Println("device status calibrate:", err)
		} else if n > 0 {
			fmt.Printf("device status calibrate: %d devices\n", n)
		}
	})
}

func devCalibSeed(parts ...any) int64 {
	f := fnv.New64a()
	fmt.Fprint(f, parts...)
	return int64(f.Sum64() & math.MaxInt64)
}

// devHasReadings 与造数 genDeviceReadings 口径一致：关键且功率 ≥ 7.5kW 的非备用设备有 7 天在线读数
func devHasReadings(d *model.Device) bool { return d.Critical && d.PowerKW >= 7.5 }

// devCalibrate 返回本次改动的设备台数
func (h *H) devCalibrate() (int, error) {
	var pids []uint
	if err := h.DB.Model(&model.Device{}).Where("station_type = ?", "plant").Distinct().Pluck("plant_id", &pids).Error; err != nil {
		return 0, err
	}
	sort.Slice(pids, func(i, j int) bool { return pids[i] < pids[j] })
	total := 0
	for _, pid := range pids {
		n, err := h.devCalibratePlant(pid)
		if err != nil {
			return total, fmt.Errorf("plant %d: %w", pid, err)
		}
		total += n
	}
	return total, nil
}

func (h *H) devCalibratePlant(pid uint) (int, error) {
	var devs []model.Device
	if err := h.DB.Where("plant_id = ? AND station_type = ?", pid, "plant").Order("id").Find(&devs).Error; err != nil {
		return 0, err
	}
	if len(devs) == 0 {
		return 0, nil
	}
	var faults, maints []*model.Device
	for i := range devs {
		switch devs[i].Status {
		case "fault":
			faults = append(faults, &devs[i])
		case "maintain":
			maints = append(maints, &devs[i])
		}
	}
	if float64(len(faults))/float64(len(devs)) <= devCalibFaultTrigger {
		return 0, nil // 已校正或本就正常
	}
	r := rand.New(rand.NewSource(devCalibSeed("devcalib", pid)))

	// 1. 选带故障单元：有在线读数的故障设备多的单元优先，同分按种子随机
	byUnit := map[uint][]*model.Device{}
	for _, d := range faults {
		byUnit[d.UnitID] = append(byUnit[d.UnitID], d)
	}
	type cand struct {
		unit  uint
		score int
		tie   float64
	}
	var cands []cand
	for u, list := range byUnit {
		s := 0
		for _, d := range list {
			if devHasReadings(d) {
				s++
			}
		}
		cands = append(cands, cand{u, s, 0})
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].unit < cands[j].unit })
	for i := range cands {
		cands[i].tie = r.Float64()
	}
	sort.Slice(cands, func(i, j int) bool {
		if (cands[i].score > 0) != (cands[j].score > 0) {
			return cands[i].score > 0
		}
		return cands[i].tie < cands[j].tie
	})
	nUnits := 2
	if len(devs) < 200 {
		nUnits = 1
	}
	keep := map[uint]bool{}
	for i := 0; i < nUnits && i < len(cands); i++ {
		list := byUnit[cands[i].unit]
		sort.Slice(list, func(a, b int) bool {
			if devHasReadings(list[a]) != devHasReadings(list[b]) {
				return devHasReadings(list[a])
			}
			return list[a].Health < list[b].Health
		})
		for k := 0; k < devCalibFaultPerUnit && k < len(list); k++ {
			keep[list[k].ID] = true
		}
	}

	// 2. 检修：按种子随机保留约 3.5%
	nMaint := int(math.Max(2, math.Round(float64(len(devs))*devCalibMaintRatio)))
	r.Shuffle(len(maints), func(i, j int) { maints[i], maints[j] = maints[j], maints[i] })
	for k := 0; k < nMaint && k < len(maints); k++ {
		keep[maints[k].ID] = true
	}

	// 3. 其余故障/检修 → 运行，健康度 84–94
	var changed []*model.Device
	for _, d := range append(append([]*model.Device{}, faults...), maints...) {
		if !keep[d.ID] {
			changed = append(changed, d)
		}
	}
	sort.Slice(changed, func(i, j int) bool { return changed[i].ID < changed[j].ID })
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		for _, d := range changed {
			hl := math.Round((84+r.Float64()*10)*10) / 10
			if err := tx.Model(&model.Device{}).Where("id = ?", d.ID).Updates(map[string]any{"status": "running", "health": hl}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return len(changed), nil
}
