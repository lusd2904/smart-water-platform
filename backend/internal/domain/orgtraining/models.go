package orgtraining

import (
	"swplatform/internal/model"
	"time"
)

// TrainCourse 水务全员安全实训课程备案
type TrainCourse struct {
	model.Base
	PlantID     uint    `gorm:"index" json:"plantId"`
	CourseCode  string  `gorm:"size:64;uniqueIndex" json:"courseCode"`
	CourseName  string  `gorm:"size:128" json:"courseName"`
	Category    string  `gorm:"size:24;index" json:"category"` // 有限空间/危化品/电气高压/工艺运维
	CreditHours float64 `json:"creditHours"`
	PassScore   float64 `json:"passScore"`                   // 60-100
	Status      string  `gorm:"size:24;index" json:"status"` // 生效中/已停用
}

func (TrainCourse) TableName() string { return "t78_ot_courses" }

// PostCert 岗位持证与年审复训锁岗台账
type PostCert struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	CertNo         string     `gorm:"size:64;uniqueIndex" json:"certNo"`
	StaffName      string     `gorm:"size:64" json:"staffName"`
	StaffCode      string     `gorm:"size:64;index" json:"staffCode"`
	CourseID       uint       `gorm:"index" json:"courseId"`
	ValidUntil     *time.Time `json:"validUntil"`
	LastLockID     uint       `json:"lastLockId"`
	LastLockAt     *time.Time `json:"lastLockAt"`
	Locker         string     `gorm:"size:64" json:"locker"`
	LockerUserID   uint       `gorm:"index" json:"lockerUserId"`
	Unlocker       string     `gorm:"size:64" json:"unlocker"`
	UnlockerUserID uint       `gorm:"index" json:"unlockerUserId"`
	Status         string     `gorm:"size:24;index" json:"status"` // 在岗有效/超期锁岗/已注销
}

func (PostCert) TableName() string { return "t78_ot_certs" }

// TrainExam 复训考核成绩记录
type TrainExam struct {
	model.Base
	PlantID        uint       `gorm:"index" json:"plantId"`
	CertID         uint       `gorm:"index" json:"certId"`
	CourseID       uint       `gorm:"index" json:"courseId"`
	ExamNo         string     `gorm:"size:64;uniqueIndex" json:"examNo"`
	Score          float64    `json:"score"`
	Passed         bool       `json:"passed"`
	TestedAt       *time.Time `json:"testedAt"`
	Examiner       string     `gorm:"size:64" json:"examiner"`
	ExaminerUserID uint       `gorm:"index" json:"examinerUserId"`
	Status         string     `gorm:"size:24;index" json:"status"` // 合格/不合格
}

func (TrainExam) TableName() string { return "t78_ot_exams" }

// TeacherFee 师资课时费核算防重拨付单
type TeacherFee struct {
	model.Base
	PlantID         uint       `gorm:"uniqueIndex:ux_t78_ot_fee_ptm,priority:1" json:"plantId"`
	TeacherCode     string     `gorm:"size:64;uniqueIndex:ux_t78_ot_fee_ptm,priority:2" json:"teacherCode"`
	PeriodMonth     string     `gorm:"size:7;uniqueIndex:ux_t78_ot_fee_ptm,priority:3" json:"periodMonth"`
	FeeNo           string     `gorm:"size:64;uniqueIndex" json:"feeNo"`
	TeacherName     string     `gorm:"size:64" json:"teacherName"`
	Hours           float64    `json:"hours"`
	HourlyRateYuan  float64    `json:"hourlyRateYuan"`
	TotalYuan       float64    `json:"totalYuan"`
	Applicant       string     `gorm:"size:64" json:"applicant"`
	ApplicantUserID uint       `gorm:"index" json:"applicantUserId"`
	Approver        string     `gorm:"size:64" json:"approver"`
	ApproverUserID  uint       `gorm:"index" json:"approverUserId"`
	Status          string     `gorm:"size:24;index" json:"status"` // 待审批/已拨付
	ApprovedAt      *time.Time `json:"approvedAt"`
}

func (TeacherFee) TableName() string { return "t78_ot_fees" }
