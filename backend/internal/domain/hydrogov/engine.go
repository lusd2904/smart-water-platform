package hydrogov

import (
	"errors"
	"gorm.io/gorm"
	"math"
	"strings"
	"swplatform/internal/httputil"
)

func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&FourDisorder{}, &CanalBalance{}, &SoilProject{}, &EcoHealth{}, &DispatchOrder{}, &VillageSubsidy{})
}
func CalculateCanal(v *CanalBalance) {
	if v.MainFlow <= 0 {
		v.ErrorPct = 0
	} else {
		v.ErrorPct = httputil.Round2((v.BranchFlow - v.MainFlow) / v.MainFlow * 100)
	}
	for _, pair := range [][2]float64{{v.BranchFlow, v.LateralFlow}, {v.LateralFlow, v.FarmFlow}} {
		if pair[0] > 0 && pair[1] > 0 {
			e := httputil.Round2((pair[1] - pair[0]) / pair[0] * 100)
			if math.Abs(e) > math.Abs(v.ErrorPct) {
				v.ErrorPct = e
			}
		}
	}
	if v.BaselineWater > 0 {
		v.SavedWater = math.Max(0, httputil.Round2(v.BaselineWater-v.FarmFlow))
	}
	rate := v.RewardRate
	if rate <= 0 {
		rate = 0.35
	}
	v.RewardYuan = httputil.Round2(v.SavedWater * rate)
	if v.ErrorPct > 10 || v.ErrorPct < -10 {
		v.Status = "待校核"
	} else {
		v.Status = "可结算"
	}
}
func CalculateEco(v *EcoHealth) {
	v.Score = httputil.Round2((v.Water + v.Quality + v.Biology + v.Bankline) / 4)
	v.Action = "常态监测"
	if v.Score < 60 {
		v.Action = "生态补水或限取"
	}
}
func Validate(kind string, value any) error {
	switch v := value.(type) {
	case *FourDisorder:
		if (strings.Contains(kind, "close") || v.Status == "已销号") && (!v.Checked || strings.TrimSpace(v.RecheckNote) == "" || strings.TrimSpace(v.BeforeImage) == "" || strings.TrimSpace(v.AfterImage) == "") {
			return errors.New("现场核查及复查合格说明齐备后方可销号")
		}
	case *CanalBalance:
		if v.MainFlow <= 0 || v.BranchFlow < 0 || v.SavedWater < 0 {
			return errors.New("量测水干渠量须大于零，支渠量和节水量不得为负")
		}
		if v.LateralFlow < 0 || v.FarmFlow < 0 || v.BaselineWater < 0 || v.RewardRate < 0 {
			return errors.New("斗渠农渠量、基准水量和奖补单价不得为负")
		}
		settled := v.Status == "已核发"
		CalculateCanal(v)
		if (strings.Contains(kind, "settle") || settled) && (v.ErrorPct > 10 || v.ErrorPct < -10) {
			return errors.New("量测水拓扑平衡误差超过±10%，禁止结算")
		}
	case *SoilProject:
		if v.PermitArea < 0 || v.DisturbedArea < 0 {
			return errors.New("扰动面积不得为负")
		}
		if v.DisturbedArea > v.PermitArea {
			v.Status = "超红线告警"
		}
		if (strings.Contains(kind, "accept") || v.Status == "已验收") && (!v.SpoilChecked || strings.TrimSpace(v.Acceptance) == "") {
			return errors.New("弃渣场现场核查和验收记录未完成")
		}
	case *EcoHealth:
		for _, n := range []float64{v.Water, v.Quality, v.Biology, v.Bankline} {
			if n < 0 || n > 100 {
				return errors.New("生态各项评分须在0至100之间")
			}
		}
		CalculateEco(v)
	case *DispatchOrder:
		if v.Frozen && strings.Contains(kind, "edit") {
			return errors.New("已冻结预案不可修改")
		}
		if (strings.Contains(kind, "issue") || v.Issued) && (strings.TrimSpace(v.Issuer) == "" || strings.TrimSpace(v.Reviewer) == "" || strings.TrimSpace(v.Issuer) == strings.TrimSpace(v.Reviewer)) {
			return errors.New("调度令签发人与复核人须填写且不得同名")
		}
		if strings.Contains(kind, "freeze") && (!v.Issued || strings.TrimSpace(v.Version) == "" || strings.TrimSpace(v.ModelResult) == "") {
			return errors.New("版本冻结前须完成异人双审签并登记版本成果")
		}
		if strings.Contains(kind, "review") && v.ForecastFlow > 0 {
			v.ErrorPct = httputil.Round2((v.ActualFlow - v.ForecastFlow) / v.ForecastFlow * 100)
		}
	case *VillageSubsidy:
		if v.ExpectedSamples > 0 {
			if v.OnlineSamples < 0 || v.OnlineSamples > v.ExpectedSamples {
				return errors.New("有效遥测数量超出应测数量")
			}
			v.OnlineRate = httputil.Round2(float64(v.OnlineSamples) / float64(v.ExpectedSamples) * 100)
		}
		if v.ExpectedSamples < 0 || v.OnlineSamples < 0 {
			return errors.New("应测与在线次数不得为负")
		}
		if v.OnlineRate < 0 || v.OnlineRate > 100 || v.AmountYuan < 0 {
			return errors.New("在线率须在0至100之间，补贴不得为负")
		}
		if (strings.Contains(kind, "pay") || v.Status == "已发放") && v.OnlineRate < 95 {
			return errors.New("村级遥测在线率不足95%，禁止自动全额发放补贴")
		}
		if (strings.Contains(kind, "pay") || v.Status == "已发放") && (!v.AssetVerified || strings.TrimSpace(v.AssetOwner) == "") {
			return errors.New("资产权属尚未核验，禁止结算")
		}
	}
	return nil
}
