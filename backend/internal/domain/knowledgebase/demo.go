package knowledgebase

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"swplatform/internal/model"
)

// EnsureSchema 迁移知识库领域包四张核心表结构。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	return db.AutoMigrate(&KbDocument{}, &KbChunk{}, &KbCorrection{}, &KbMonthAudit{})
}

func ptrTime(t time.Time) *time.Time { return &t }

// PolishDemoData 幂等写入全中文演示数据（所有 FirstOrCreate 均采用 tx.Unscoped()）。
func PolishDemoData(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库不能为空")
	}
	if !db.Migrator().HasTable(&model.Plant{}) {
		return nil
	}
	if err := EnsureSchema(db); err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var plants []model.Plant
		if err := tx.Order("id").Limit(2).Find(&plants).Error; err != nil {
			return err
		}
		if len(plants) == 0 {
			return nil
		}
		now := time.Now()
		periodMonth := now.Format("2006-01")
		approvedAt := now.Add(-48 * time.Hour)
		publishedAt := now.Add(-24 * time.Hour)
		reportedAt := now.Add(-2 * time.Hour)

		docTitles := []string{"城镇水厂混凝沉淀与滤池反冲洗工艺规程", "城市污水处理厂精确曝气与碳源投加操作指南"}
		docDomains := []string{"供水", "污水"}
		draftTitles := []string{"供水管网突发爆管应急调度与降压隔离手册", "厂区有限空间作业与危化品泄漏安环预案"}
		draftDomains := []string{"排水", "安环"}
		chunkTexts := []string{
			"当原水浊度超过25NTU或藻类暴发时，应将聚合氯化铝投加量分阶段上调至18至24mg/L，同步监测沉后水浊度控制在1.5NTU以内，滤池反冲洗周期缩短至24小时，严禁超滤速运行。",
			"生化池溶解氧应按进水氨氮负荷分段闭环控制，好氧段前端维持2.0至2.5mg/L、末端控制在1.2至1.8mg/L；当碳氮比低于3.5时触发乙酸钠精准补加并联动硝化液回流比校准。",
		}
		pendingTexts := []string{
			"出厂水余氯控制目标为0.45至0.65mg/L，管网末梢余氯不得低于0.05mg/L；若清水池液位低于警戒线应联动二次加氯与调峰泵组切换。",
			"污泥脱水机进泥含水率波动超过2%时，应先校核PAM絮凝剂配比浓度（0.1%至0.15%）与螺杆泵频率，再调整压滤带速确保泥饼含水率稳定低于60%。",
		}
		hallucinations := []string{
			"问答模型误将滤池反冲洗水洗强度回答为35L/(m2·s)，高于规程限定值，存在滤料流失风险。",
			"问答模型误将好氧段末端溶解氧下限回答为0.4mg/L，易导致硝化不完全及出水氨氮超标。",
		}
		fixedTexts := []string{
			"依据《城镇水厂混凝沉淀与滤池反冲洗工艺规程》第4.2条，气水联合反冲洗阶段水洗强度应严格控制在4至6L/(m2·s)，单水漂洗强度不超过12L/(m2·s)。",
			"依据《城市污水处理厂精确曝气与碳源投加操作指南》第3.5条，好氧段末端溶解氧应稳定控制在1.2至1.8mg/L，最低不得低于1.0mg/L。",
		}

		for i, p := range plants {
			idx := i % 2
			docCode := fmt.Sprintf("KB-DOC-%03d-A", p.ID)
			docSeed := KbDocument{
				PlantID:        p.ID,
				DocCode:        docCode,
				Title:          docTitles[idx],
				DomainTag:      docDomains[idx],
				VersionTag:     "V2.1",
				ContentHash:    fmt.Sprintf("sha256:t76doc%03da9f12c4e8", p.ID),
				Author:         "知识工程师林清",
				AuthorUserID:   uint(7601 + i),
				Reviewer:       "总工室审签员陈岳",
				ReviewerUserID: uint(7611 + i),
				Status:         docStatusActive,
				ApprovedAt:     ptrTime(approvedAt),
			}
			var activeDoc KbDocument
			if err := tx.Unscoped().Where("doc_code = ?", docCode).Attrs(docSeed).FirstOrCreate(&activeDoc).Error; err != nil {
				return err
			}

			draftCode := fmt.Sprintf("KB-DOC-%03d-B", p.ID)
			draftSeed := KbDocument{
				PlantID:      p.ID,
				DocCode:      draftCode,
				Title:        draftTitles[idx],
				DomainTag:    draftDomains[idx],
				VersionTag:   "V1.0",
				ContentHash:  fmt.Sprintf("sha256:t76doc%03db3d09a71", p.ID),
				Author:       "运行班长周明",
				AuthorUserID: uint(7621 + i),
				Status:       docStatusPending,
			}
			var draftDoc KbDocument
			if err := tx.Unscoped().Where("doc_code = ?", draftCode).Attrs(draftSeed).FirstOrCreate(&draftDoc).Error; err != nil {
				return err
			}

			pubChunkCode := fmt.Sprintf("KB-CHK-%03d-01", p.ID)
			pubChunkSeed := KbChunk{
				PlantID:        p.ID,
				DocID:          activeDoc.ID,
				ChunkCode:      pubChunkCode,
				SeqNo:          1,
				CharLen:        len([]rune(chunkTexts[idx])),
				OverlapPct:     12.5,
				Content:        chunkTexts[idx],
				Creator:        "语料专员林清",
				CreatorUserID:  uint(7601 + i),
				Reviewer:       "算法治理员苏禾",
				ReviewerUserID: uint(7631 + i),
				Status:         chunkStatusPub,
				PublishedAt:    ptrTime(publishedAt),
			}
			var pubChunk KbChunk
			if err := tx.Unscoped().Where("chunk_code = ?", pubChunkCode).Attrs(pubChunkSeed).FirstOrCreate(&pubChunk).Error; err != nil {
				return err
			}

			pendChunkCode := fmt.Sprintf("KB-CHK-%03d-02", p.ID)
			pendChunkSeed := KbChunk{
				PlantID:       p.ID,
				DocID:         activeDoc.ID,
				ChunkCode:     pendChunkCode,
				SeqNo:         2,
				CharLen:       len([]rune(pendingTexts[idx])),
				OverlapPct:    15.0,
				Content:       pendingTexts[idx],
				Creator:       "语料专员林清",
				CreatorUserID: uint(7601 + i),
				Status:        chunkStatusPending,
			}
			var pendChunk KbChunk
			if err := tx.Unscoped().Where("chunk_code = ?", pendChunkCode).Attrs(pendChunkSeed).FirstOrCreate(&pendChunk).Error; err != nil {
				return err
			}

			corrNo := fmt.Sprintf("KB-COR-%03d-01", p.ID)
			corrSeed := KbCorrection{
				PlantID:           p.ID,
				ChunkID:           pubChunk.ID,
				CorrectionNo:      corrNo,
				HallucinationDesc: hallucinations[idx],
				FixedText:         fixedTexts[idx],
				Reporter:          "值班调度员许安",
				ReporterUserID:    uint(7641 + i),
				Status:            corrStatusPending,
				ReportedAt:        ptrTime(reportedAt),
			}
			var corr KbCorrection
			if err := tx.Unscoped().Where("correction_no = ?", corrNo).Attrs(corrSeed).FirstOrCreate(&corr).Error; err != nil {
				return err
			}

			auditSeed := KbMonthAudit{
				PlantID:             p.ID,
				PeriodMonth:         periodMonth,
				DocCount:            2,
				PublishedChunkCount: 1,
				OpenCorrectionCount: 1,
				Creator:             "合规专员沈静",
				CreatorUserID:       uint(7651 + i),
				Status:              auditStatusDraft,
			}
			var audit KbMonthAudit
			if err := tx.Unscoped().Where("plant_id = ? AND period_month = ?", p.ID, periodMonth).Attrs(auditSeed).FirstOrCreate(&audit).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
