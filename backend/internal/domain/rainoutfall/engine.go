package rainoutfall

import (
	"errors"
	"math"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"swplatform/internal/httputil"
)

type requestError struct {
	code    int
	message string
}

func (e requestError) Error() string { return e.message }
func invalid(s string) error         { return requestError{code: 400, message: s} }
func forbidden(s string) error       { return requestError{code: 403, message: s} }

const (
	clockSkew           = time.Minute
	MaxConcentrationMgL = 1e6
	MaxBlockCostYuan    = 1e11
)

var writeMu sync.Mutex

// EnsureSchema 初始化入河排污口/雨水排口晴天排污红牌、溯源封堵与复测销号数据表。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&RiverOutfall{}, &OutfallPatrol{}, &OutfallBlockOrder{}, &OutfallClearReq{})
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func isFuture(t *time.Time, now time.Time) bool {
	return t != nil && t.After(now.Add(clockSkew))
}

func sameActor(id, other uint, name, otherName string) bool {
	if id == 0 || other == 0 {
		return true
	}
	if id == other {
		return true
	}
	a, b := strings.TrimSpace(name), strings.TrimSpace(otherName)
	return a != "" && b != "" && strings.EqualFold(a, b)
}

func isDuplicateErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "duplicate") || strings.Contains(s, "unique constraint")
}

func requireText(label, v string, maxLen int) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", invalid(label + "不能为空")
	}
	if utf8.RuneCountInString(v) > maxLen {
		return "", invalid(label + "长度超出限制")
	}
	return v, nil
}

func validOutfallType(v string) bool {
	switch v {
	case OutfallTypeRain, OutfallTypeCSO, OutfallTypeEffluent:
		return true
	default:
		return false
	}
}

func validWeather(v string) bool {
	return v == WeatherDry || v == WeatherRain
}

func validBlockMethod(v string) bool {
	switch v {
	case BlockMethodWall, BlockMethodAirbag, BlockMethodRewire, BlockMethodWeir:
		return true
	default:
		return false
	}
}

func isLockedOutfallStatus(status string) bool {
	return status == StatusOutfallRed || status == StatusOutfallBlocking
}

func roundPositive(label string, v, maxVal float64) (float64, error) {
	if !isFinite(v) || v <= 0 {
		return 0, invalid(label + "必须大于 0")
	}
	if v > maxVal {
		return 0, invalid(label + "超出合理业务上限")
	}
	r := httputil.Round2(v)
	if !isFinite(r) || r <= 0 {
		return 0, invalid(label + "保留两位小数后必须大于 0")
	}
	if r > maxVal {
		return 0, invalid(label + "超出合理业务上限")
	}
	return r, nil
}

func roundNonNegative(label string, v, maxVal float64) (float64, error) {
	if !isFinite(v) || v < 0 {
		return 0, invalid(label + "不能小于 0")
	}
	if v > maxVal {
		return 0, invalid(label + "超出合理业务上限")
	}
	r := httputil.Round2(v)
	if !isFinite(r) || r < 0 {
		return 0, invalid(label + "不能小于 0")
	}
	if r > maxVal {
		return 0, invalid(label + "超出合理业务上限")
	}
	return r, nil
}

// CreateOutfall 登记入河排污口/雨水排口一档台账。
func CreateOutfall(db *gorm.DB, row *RiverOutfall) error {
	if db == nil || row == nil {
		return invalid("排口台账参数无效")
	}
	if row.PlantID == 0 {
		return invalid("厂站编号无效")
	}
	var err error
	if row.OutfallNo, err = requireText("排口编码", row.OutfallNo, 64); err != nil {
		return err
	}
	if row.RiverName, err = requireText("受纳水体名称", row.RiverName, 128); err != nil {
		return err
	}
	row.OutfallType = strings.TrimSpace(row.OutfallType)
	if !validOutfallType(row.OutfallType) {
		return invalid("排口类型必须为雨水排口、合流溢流口或尾水排放口")
	}
	if row.MaxCodMgL, err = roundPositive("COD限值", row.MaxCodMgL, MaxConcentrationMgL); err != nil {
		return err
	}
	if row.MaxNh3nMgL, err = roundPositive("氨氮限值", row.MaxNh3nMgL, MaxConcentrationMgL); err != nil {
		return err
	}
	if row.Creator, err = requireText("建档人", row.Creator, 64); err != nil {
		return err
	}
	if row.CreatorUserID == 0 {
		return invalid("无法识别当前建档人编号")
	}

	row.ID = 0
	row.Status = StatusOutfallNormal
	row.LastLockID = 0
	row.LastLockAt = nil
	row.LastLocker = ""
	row.LastLockerUserID = 0

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Create(row).Error
}

// CreatePatrol 录入排口晴天巡测与水质快检记录；触发晴天排污或水质超限时事务内落库并原子挂红牌推进单调基线。
func CreatePatrol(db *gorm.DB, row *OutfallPatrol, now time.Time) error {
	if db == nil || row == nil {
		return invalid("巡测记录参数无效")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if row.PlantID == 0 || row.OutfallID == 0 {
		return invalid("厂站或排口编号无效")
	}
	var err error
	if row.PatrolNo, err = requireText("巡测单号", row.PatrolNo, 64); err != nil {
		return err
	}
	row.Weather = strings.TrimSpace(row.Weather)
	if !validWeather(row.Weather) {
		return invalid("天气条件必须为晴天或雨天")
	}
	if row.CodMgL, err = roundNonNegative("实测COD浓度", row.CodMgL, MaxConcentrationMgL); err != nil {
		return err
	}
	if row.Nh3nMgL, err = roundNonNegative("实测氨氮浓度", row.Nh3nMgL, MaxConcentrationMgL); err != nil {
		return err
	}
	if row.Inspector, err = requireText("巡测人", row.Inspector, 64); err != nil {
		return err
	}
	if row.InspectorUserID == 0 {
		return invalid("无法识别当前巡测人编号")
	}
	if row.PatrolledAt == nil || row.PatrolledAt.IsZero() {
		t := now.UTC()
		row.PatrolledAt = &t
	} else {
		if isFuture(row.PatrolledAt, now) {
			return invalid("巡测时间不得晚于当前时间")
		}
		t := row.PatrolledAt.UTC()
		row.PatrolledAt = &t
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var outfall RiverOutfall
		if err := httputil.ApplyPlantScope(tx.Model(&RiverOutfall{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&outfall, "id = ? AND plant_id = ?", row.OutfallID, row.PlantID).Error; err != nil {
			return err
		}

		row.ID = 0
		row.Abnormal = (outfall.OutfallType == OutfallTypeRain && row.Weather == WeatherDry && row.IsFlowing) ||
			row.CodMgL > outfall.MaxCodMgL ||
			row.Nh3nMgL > outfall.MaxNh3nMgL

		if err := tx.Create(row).Error; err != nil {
			return err
		}

		if row.Abnormal {
			nextLockID := row.ID
			if outfall.LastLockID > nextLockID {
				nextLockID = outfall.LastLockID
			}
			nextLockAt := row.PatrolledAt.UTC()
			if outfall.LastLockAt != nil && outfall.LastLockAt.After(nextLockAt) {
				nextLockAt = outfall.LastLockAt.UTC()
			}

			up := httputil.ApplyPlantScope(tx.Model(&RiverOutfall{}), "plant_id", []uint{row.PlantID}).
				Where("id = ? AND plant_id = ? AND status = ? AND last_lock_id = ?",
					outfall.ID, row.PlantID, outfall.Status, outfall.LastLockID).
				Updates(map[string]any{
					"status":              StatusOutfallRed,
					"last_lock_id":        nextLockID,
					"last_lock_at":        nextLockAt,
					"last_locker":         row.Inspector,
					"last_locker_user_id": row.InspectorUserID,
				})
			if up.Error != nil {
				return up.Error
			}
			if up.RowsAffected != 1 {
				return invalid("排口红牌锁定状态更新冲突")
			}
		}
		return nil
	})
}

// CreateBlock 派发排口溯源封堵与应急截流处置工单；要求排口处于非正常受控态并推进晴天异常红牌为封堵整治中。
func CreateBlock(db *gorm.DB, row *OutfallBlockOrder) error {
	if db == nil || row == nil {
		return invalid("溯源封堵工单参数无效")
	}
	if row.PlantID == 0 || row.OutfallID == 0 {
		return invalid("厂站或排口编号无效")
	}
	var err error
	if row.BlockNo, err = requireText("封堵工单号", row.BlockNo, 64); err != nil {
		return err
	}
	if row.SourceUnit, err = requireText("溯源责任单位", row.SourceUnit, 128); err != nil {
		return err
	}
	row.BlockMethod = strings.TrimSpace(row.BlockMethod)
	if !validBlockMethod(row.BlockMethod) {
		return invalid("封堵方式必须为砌墙封堵、气囊封堵、错接改管或截流井改造")
	}
	if row.CostYuan, err = roundNonNegative("封堵处置费用", row.CostYuan, MaxBlockCostYuan); err != nil {
		return err
	}
	if row.Creator, err = requireText("工单派发人", row.Creator, 64); err != nil {
		return err
	}
	if row.CreatorUserID == 0 {
		return invalid("无法识别当前工单派发人编号")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var outfall RiverOutfall
		if err := httputil.ApplyPlantScope(tx.Model(&RiverOutfall{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&outfall, "id = ? AND plant_id = ?", row.OutfallID, row.PlantID).Error; err != nil {
			return err
		}
		if outfall.Status == StatusOutfallNormal || !isLockedOutfallStatus(outfall.Status) {
			return invalid("仅处于晴天异常红牌或封堵整治中的排口可派发溯源封堵工单")
		}

		if outfall.Status == StatusOutfallRed {
			up := httputil.ApplyPlantScope(tx.Model(&RiverOutfall{}), "plant_id", []uint{row.PlantID}).
				Where("id = ? AND plant_id = ? AND status = ? AND last_lock_id = ?",
					outfall.ID, row.PlantID, StatusOutfallRed, outfall.LastLockID).
				Updates(map[string]any{
					"status": StatusOutfallBlocking,
				})
			if up.Error != nil {
				return up.Error
			}
			if up.RowsAffected != 1 {
				return invalid("排口封堵整治状态更新冲突")
			}
		}

		row.ID = 0
		row.Status = StatusBlockInProgress
		row.Verifier = ""
		row.VerifierUserID = 0
		row.VerifiedAt = nil
		return tx.Create(row).Error
	})
}

// VerifyBlock 执行排口溯源封堵工单异人双签验收闭环，严格按 RiverOutfall -> OutfallBlockOrder 锁序执行。
func VerifyBlock(db *gorm.DB, id uint, plantIDs []uint, verifier string, verifierID uint, now time.Time) (*OutfallBlockOrder, error) {
	if db == nil || id == 0 {
		return nil, invalid("封堵验收参数无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	verifier, err := requireText("封堵验收人", verifier, 64)
	if err != nil {
		return nil, err
	}
	if verifierID == 0 {
		return nil, invalid("无法识别当前封堵验收人")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	verifiedAt := now.UTC()

	writeMu.Lock()
	defer writeMu.Unlock()

	var ref OutfallBlockOrder
	if err := httputil.ApplyPlantScope(db.Model(&OutfallBlockOrder{}), "plant_id", plantIDs).
		Select("id", "plant_id", "outfall_id").
		First(&ref, id).Error; err != nil {
		return nil, err
	}

	var result OutfallBlockOrder
	err = db.Transaction(func(tx *gorm.DB) error {
		var outfall RiverOutfall
		if err := httputil.ApplyPlantScope(tx.Model(&RiverOutfall{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&outfall, "id = ? AND plant_id = ?", ref.OutfallID, ref.PlantID).Error; err != nil {
			return err
		}

		var block OutfallBlockOrder
		if err := httputil.ApplyPlantScope(tx.Model(&OutfallBlockOrder{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&block, "id = ? AND plant_id = ? AND outfall_id = ?", ref.ID, outfall.PlantID, outfall.ID).Error; err != nil {
			return err
		}
		if block.Status != StatusBlockInProgress {
			return invalid("该封堵工单当前状态不支持验收闭环")
		}
		if sameActor(verifierID, block.CreatorUserID, verifier, block.Creator) {
			return invalid("封堵验收人与工单派发人必须为不同人员")
		}

		res := httputil.ApplyPlantScope(tx.Model(&OutfallBlockOrder{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", block.ID, block.PlantID, StatusBlockInProgress).
			Updates(map[string]any{
				"status":           StatusBlockVerified,
				"verifier":         verifier,
				"verifier_user_id": verifierID,
				"verified_at":      verifiedAt,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("封堵工单验收状态更新冲突")
		}

		block.Status = StatusBlockVerified
		block.Verifier = verifier
		block.VerifierUserID = verifierID
		block.VerifiedAt = &verifiedAt
		result = block
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// CreateClear 提交排口晴天复测达标销号审批单；拦截正常排口及同排口重复待审批单。
func CreateClear(db *gorm.DB, row *OutfallClearReq) error {
	if db == nil || row == nil {
		return invalid("销号审批单参数无效")
	}
	if row.PlantID == 0 || row.OutfallID == 0 {
		return invalid("厂站或排口编号无效")
	}
	var err error
	if row.ReqNo, err = requireText("销号申请单号", row.ReqNo, 64); err != nil {
		return err
	}
	if row.Creator, err = requireText("销号申请人", row.Creator, 64); err != nil {
		return err
	}
	if row.CreatorUserID == 0 {
		return invalid("无法识别当前销号申请人编号")
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	return db.Transaction(func(tx *gorm.DB) error {
		var outfall RiverOutfall
		if err := httputil.ApplyPlantScope(tx.Model(&RiverOutfall{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&outfall, "id = ? AND plant_id = ?", row.OutfallID, row.PlantID).Error; err != nil {
			return err
		}
		if !isLockedOutfallStatus(outfall.Status) {
			return invalid("仅处于晴天异常红牌或封堵整治中的排口可提交销号申请")
		}

		if row.RetestPatrolID > 0 {
			var patrol OutfallPatrol
			if err := httputil.ApplyPlantScope(tx.Model(&OutfallPatrol{}), "plant_id", []uint{row.PlantID}).
				Clauses(clause.Locking{Strength: "UPDATE"}).
				First(&patrol, "id = ? AND plant_id = ? AND outfall_id = ?", row.RetestPatrolID, row.PlantID, outfall.ID).Error; err != nil {
				return err
			}
		}

		var pending []OutfallClearReq
		if err := httputil.ApplyPlantScope(tx.Model(&OutfallClearReq{}), "plant_id", []uint{row.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("outfall_id = ? AND plant_id = ? AND status = ?", outfall.ID, row.PlantID, StatusClearPending).
			Find(&pending).Error; err != nil {
			return err
		}
		if len(pending) > 0 {
			return invalid("该排口已存在待审批的销号申请单，请勿重复提交")
		}

		row.ID = 0
		row.Status = StatusClearPending
		row.Approver = ""
		row.ApproverUserID = 0
		row.ApprovedAt = nil
		return tx.Create(row).Error
	})
}

// ApproveClear 核准排口晴天复测达标销号；严格按 RiverOutfall -> OutfallBlockOrder -> OutfallPatrol -> OutfallClearReq 锁序校验四重硬门禁。
func ApproveClear(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, now time.Time) (*OutfallClearReq, error) {
	if db == nil || id == 0 {
		return nil, invalid("销号核准参数无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	approver, err := requireText("销号审批人", approver, 64)
	if err != nil {
		return nil, err
	}
	if approverID == 0 {
		return nil, invalid("无法识别当前销号审批人")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	approvedAt := now.UTC()

	writeMu.Lock()
	defer writeMu.Unlock()

	var ref OutfallClearReq
	if err := httputil.ApplyPlantScope(db.Model(&OutfallClearReq{}), "plant_id", plantIDs).
		Select("id", "plant_id", "outfall_id").
		First(&ref, id).Error; err != nil {
		return nil, err
	}

	var result OutfallClearReq
	err = db.Transaction(func(tx *gorm.DB) error {
		// 1. 锁 RiverOutfall
		var outfall RiverOutfall
		if err := httputil.ApplyPlantScope(tx.Model(&RiverOutfall{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&outfall, "id = ? AND plant_id = ?", ref.OutfallID, ref.PlantID).Error; err != nil {
			return err
		}

		// 2. 锁 OutfallBlockOrder
		var blocks []OutfallBlockOrder
		if err := httputil.ApplyPlantScope(tx.Model(&OutfallBlockOrder{}), "plant_id", []uint{outfall.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("outfall_id = ? AND plant_id = ?", outfall.ID, outfall.PlantID).
			Order("id ASC").
			Find(&blocks).Error; err != nil {
			return err
		}

		// 3. 锁 OutfallPatrol（获取该排口最新一条巡测记录）
		var latest OutfallPatrol
		latestErr := httputil.ApplyPlantScope(tx.Model(&OutfallPatrol{}), "plant_id", []uint{outfall.PlantID}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("outfall_id = ? AND plant_id = ?", outfall.ID, outfall.PlantID).
			Order("patrolled_at DESC, id DESC").
			First(&latest).Error
		if latestErr != nil && !errors.Is(latestErr, gorm.ErrRecordNotFound) {
			return latestErr
		}

		// 4. 锁 OutfallClearReq
		var req OutfallClearReq
		if err := httputil.ApplyPlantScope(tx.Model(&OutfallClearReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&req, "id = ? AND plant_id = ? AND outfall_id = ?", ref.ID, outfall.PlantID, outfall.ID).Error; err != nil {
			return err
		}

		if req.Status != StatusClearPending {
			return invalid("该销号申请单状态已变更，无法重复核准")
		}
		if !isLockedOutfallStatus(outfall.Status) {
			return invalid("仅处于晴天异常红牌或封堵整治中的排口可办理核准销号")
		}
		if outfall.LastLockID == 0 || outfall.LastLockAt == nil || outfall.LastLockAt.IsZero() {
			return invalid("排口缺少有效红牌锁定基线，无法校验整改闭环")
		}

		// 硬门禁 1：无任何施工封堵中工单，且至少存在一条锁定后已验收闭环的封堵工单。
		hasVerifiedAfterLock := false
		for _, b := range blocks {
			if b.Status == StatusBlockInProgress {
				return invalid("该排口仍存在施工封堵中的工单，禁止核准销号")
			}
			if b.Status == StatusBlockVerified && b.VerifiedAt != nil &&
				!isFuture(b.VerifiedAt, now) && b.VerifiedAt.After(*outfall.LastLockAt) {
				hasVerifiedAfterLock = true
			}
		}
		if !hasVerifiedAfterLock {
			return invalid("该排口尚无红牌锁定后已验收闭环的封堵工单，禁止核准销号")
		}

		// 硬门禁 2：最新一条巡测记录必须为锁定后严格单调推进的晴天达标复测。
		if errors.Is(latestErr, gorm.ErrRecordNotFound) {
			return invalid("未查到红牌锁定后的晴天达标复测记录，禁止核准销号")
		}
		if latest.PatrolledAt == nil || latest.PatrolledAt.IsZero() || isFuture(latest.PatrolledAt, now) {
			return invalid("最新复测巡测时间异常，禁止核准销号")
		}
		if latest.Weather != WeatherDry || latest.Abnormal {
			return invalid("排口最新一条巡测记录非晴天达标复测，禁止核准销号")
		}
		if latest.ID <= outfall.LastLockID || !latest.PatrolledAt.After(*outfall.LastLockAt) {
			return invalid("排口缺少严格晚于红牌锁定基线的最新晴天达标复测记录，禁止核准销号")
		}

		// 若申请单指定了复测记录，校验其同样属于本排口锁定后的晴天达标复测；未指定则自动绑定最新达标复测。
		retestID := req.RetestPatrolID
		var boundPatrol *OutfallPatrol
		if retestID > 0 {
			if retestID == latest.ID {
				boundPatrol = &latest
			} else {
				var rp OutfallPatrol
				if err := httputil.ApplyPlantScope(tx.Model(&OutfallPatrol{}), "plant_id", []uint{outfall.PlantID}).
					Clauses(clause.Locking{Strength: "UPDATE"}).
					First(&rp, "id = ? AND plant_id = ? AND outfall_id = ?", retestID, outfall.PlantID, outfall.ID).Error; err != nil {
					return err
				}
				if rp.Weather != WeatherDry || rp.Abnormal || rp.PatrolledAt == nil ||
					rp.ID <= outfall.LastLockID || !rp.PatrolledAt.After(*outfall.LastLockAt) {
					return invalid("申请单关联的复测记录不满足红牌锁定后晴天达标要求")
				}
				boundPatrol = &rp
			}
		} else {
			retestID = latest.ID
		}

		// 硬门禁 3：严格三方异人双签（审批人 != 申请人、!= 红牌巡测人、!= 最新达标复测人）。
		if sameActor(approverID, req.CreatorUserID, approver, req.Creator) {
			return invalid("销号审批人与销号申请人必须为不同人员")
		}
		if sameActor(approverID, outfall.LastLockerUserID, approver, outfall.LastLocker) {
			return invalid("销号审批人不得与红牌巡测人为同一人")
		}
		if sameActor(approverID, latest.InspectorUserID, approver, latest.Inspector) {
			return invalid("销号审批人不得与最新晴天达标复测人为同一人")
		}
		if boundPatrol != nil && boundPatrol.ID != latest.ID &&
			sameActor(approverID, boundPatrol.InspectorUserID, approver, boundPatrol.Inspector) {
			return invalid("销号审批人不得与关联复测人为同一人")
		}

		// 硬门禁 4：原子置销号单已核准销号并恢复排口为正常受控，均严格校验 RowsAffected == 1。
		resClear := httputil.ApplyPlantScope(tx.Model(&OutfallClearReq{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", req.ID, req.PlantID, StatusClearPending).
			Updates(map[string]any{
				"status":           StatusClearApproved,
				"retest_patrol_id": retestID,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      approvedAt,
			})
		if resClear.Error != nil {
			return resClear.Error
		}
		if resClear.RowsAffected != 1 {
			return invalid("销号申请单核准状态更新冲突")
		}

		resOutfall := httputil.ApplyPlantScope(tx.Model(&RiverOutfall{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ? AND last_lock_id = ?",
				outfall.ID, outfall.PlantID, outfall.Status, outfall.LastLockID).
			Updates(map[string]any{
				"status": StatusOutfallNormal,
			})
		if resOutfall.Error != nil {
			return resOutfall.Error
		}
		if resOutfall.RowsAffected != 1 {
			return invalid("排口恢复正常受控状态更新冲突")
		}

		req.Status = StatusClearApproved
		req.RetestPatrolID = retestID
		req.Approver = approver
		req.ApproverUserID = approverID
		req.ApprovedAt = &approvedAt
		result = req
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// RejectClear 执行排口销号申请异人驳回，严格按 RiverOutfall -> OutfallClearReq 锁序执行。
func RejectClear(db *gorm.DB, id uint, plantIDs []uint, approver string, approverID uint, now time.Time) (*OutfallClearReq, error) {
	if db == nil || id == 0 {
		return nil, invalid("销号驳回参数无效")
	}
	if len(plantIDs) == 0 {
		return nil, forbidden("无权访问该厂站数据")
	}
	approver, err := requireText("销号驳回人", approver, 64)
	if err != nil {
		return nil, err
	}
	if approverID == 0 {
		return nil, invalid("无法识别当前销号驳回人")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	rejectedAt := now.UTC()

	writeMu.Lock()
	defer writeMu.Unlock()

	var ref OutfallClearReq
	if err := httputil.ApplyPlantScope(db.Model(&OutfallClearReq{}), "plant_id", plantIDs).
		Select("id", "plant_id", "outfall_id").
		First(&ref, id).Error; err != nil {
		return nil, err
	}

	var result OutfallClearReq
	err = db.Transaction(func(tx *gorm.DB) error {
		var outfall RiverOutfall
		if err := httputil.ApplyPlantScope(tx.Model(&RiverOutfall{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&outfall, "id = ? AND plant_id = ?", ref.OutfallID, ref.PlantID).Error; err != nil {
			return err
		}

		var req OutfallClearReq
		if err := httputil.ApplyPlantScope(tx.Model(&OutfallClearReq{}), "plant_id", plantIDs).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&req, "id = ? AND plant_id = ? AND outfall_id = ?", ref.ID, outfall.PlantID, outfall.ID).Error; err != nil {
			return err
		}
		if req.Status != StatusClearPending {
			return invalid("该销号申请单当前状态不支持驳回")
		}
		if sameActor(approverID, req.CreatorUserID, approver, req.Creator) {
			return invalid("销号驳回人与销号申请人必须为不同人员")
		}

		res := httputil.ApplyPlantScope(tx.Model(&OutfallClearReq{}), "plant_id", plantIDs).
			Where("id = ? AND plant_id = ? AND status = ?", req.ID, req.PlantID, StatusClearPending).
			Updates(map[string]any{
				"status":           StatusClearRejected,
				"approver":         approver,
				"approver_user_id": approverID,
				"approved_at":      rejectedAt,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return invalid("销号申请单驳回状态更新冲突")
		}

		req.Status = StatusClearRejected
		req.Approver = approver
		req.ApproverUserID = approverID
		req.ApprovedAt = &rejectedAt
		result = req
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}
