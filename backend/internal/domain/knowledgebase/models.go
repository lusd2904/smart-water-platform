package knowledgebase

import (
	"swplatform/internal/model"
	"time"
)

// KbDocument 水务 AI 知识文档审签主表。
type KbDocument struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	DocCode        string     `gorm:"size:64;uniqueIndex" json:"docCode"`
	Title          string     `gorm:"size:200" json:"title"`
	DomainTag      string     `gorm:"size:24;index" json:"domainTag"`
	VersionTag     string     `gorm:"size:32" json:"versionTag"`
	ContentHash    string     `gorm:"size:64" json:"contentHash"`
	Author         string     `gorm:"size:64" json:"author"`
	AuthorUserID   uint       `gorm:"index" json:"authorUserId"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID uint       `gorm:"index" json:"reviewerUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	ApprovedAt     *time.Time `json:"approvedAt"`
}

func (KbDocument) TableName() string { return "t76_kb_docs" }

// KbChunk RAG 知识切片与门禁审核表。
type KbChunk struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	DocID          uint       `gorm:"index" json:"docId"`
	ChunkCode      string     `gorm:"size:64;uniqueIndex" json:"chunkCode"`
	SeqNo          int        `json:"seqNo"`
	CharLen        int        `json:"charLen"`
	OverlapPct     float64    `json:"overlapPct"`
	Content        string     `gorm:"type:text" json:"content"`
	Creator        string     `gorm:"size:64" json:"creator"`
	CreatorUserID  uint       `gorm:"index" json:"creatorUserId"`
	Reviewer       string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID uint       `gorm:"index" json:"reviewerUserId"`
	Status         string     `gorm:"size:24;index" json:"status"`
	PublishedAt    *time.Time `json:"publishedAt"`
	LockedAt       *time.Time `json:"lockedAt"`
}

func (KbChunk) TableName() string { return "t76_kb_chunks" }

// KbCorrection AI 幻觉纠偏与错误切片原子锁定记录表。
type KbCorrection struct {
	model.Base
	PlantID           uint       `gorm:"index" json:"plantId"`
	ChunkID           uint       `gorm:"index" json:"chunkId"`
	CorrectionNo      string     `gorm:"size:64;uniqueIndex" json:"correctionNo"`
	HallucinationDesc string     `gorm:"type:text" json:"hallucinationDesc"`
	FixedText         string     `gorm:"type:text" json:"fixedText"`
	Reporter          string     `gorm:"size:64" json:"reporter"`
	ReporterUserID    uint       `gorm:"index" json:"reporterUserId"`
	Reviewer          string     `gorm:"size:64" json:"reviewer"`
	ReviewerUserID    uint       `gorm:"index" json:"reviewerUserId"`
	Status            string     `gorm:"size:24;index" json:"status"`
	ReportedAt        *time.Time `json:"reportedAt"`
	ResolvedAt        *time.Time `json:"resolvedAt"`
}

func (KbCorrection) TableName() string { return "t76_kb_corrections" }

// KbMonthAudit 知识库月度合规抽检定稿表。
type KbMonthAudit struct {
	model.Base
	PlantID             uint       `gorm:"uniqueIndex:ux_t76_kb_audit_pm,priority:1" json:"plantId"`
	PeriodMonth         string     `gorm:"size:7;uniqueIndex:ux_t76_kb_audit_pm,priority:2" json:"periodMonth"`
	DocCount            int        `json:"docCount"`
	PublishedChunkCount int        `json:"publishedChunkCount"`
	OpenCorrectionCount int        `json:"openCorrectionCount"`
	Creator             string     `gorm:"size:64" json:"creator"`
	CreatorUserID       uint       `gorm:"index" json:"creatorUserId"`
	Approver            string     `gorm:"size:64" json:"approver"`
	ApproverUserID      uint       `gorm:"index" json:"approverUserId"`
	Status              string     `gorm:"size:24;index" json:"status"`
	LockedAt            *time.Time `json:"lockedAt"`
}

func (KbMonthAudit) TableName() string { return "t76_kb_audits" }
