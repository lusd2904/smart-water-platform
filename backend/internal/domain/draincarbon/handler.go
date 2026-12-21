package draincarbon

import (
	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"strconv"
	"strings"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
	"sync"
	"time"
)

// 写锁与数据库行锁共同保护 SQLite 及多实例 MySQL 的审签、核销事务。
var writeMu sync.Mutex

func Register(g *gin.RouterGroup, db *gorm.DB) {
	g.GET("/lid", list[LIDRecord](db))
	g.POST("/lid", write[LIDRecord](db, false))
	g.PUT("/lid/:id", write[LIDRecord](db, true))
	g.GET("/trace", list[TraceCase](db))
	g.POST("/trace", write[TraceCase](db, false))
	g.PUT("/trace/:id", write[TraceCase](db, true))
	g.GET("/mrv", list[MRVRecord](db))
	g.POST("/mrv", write[MRVRecord](db, false))
	g.PUT("/mrv/:id", write[MRVRecord](db, true))
}

type requestError struct {
	code int
	msg  string
}

func (e requestError) Error() string { return e.msg }
func fail(c *gin.Context, e error) {
	var re requestError
	if errors.As(e, &re) {
		resp.Fail(c, re.code, re.msg)
	} else {
		resp.Fail(c, 400, e.Error())
	}
}
func allowed(c *gin.Context, id uint) bool { return httputil.ContainsPlant(mw.Get(c).PlantIDs, id) }
func list[T any](db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		q := db
		raw := strings.TrimSpace(c.Query("plantId"))
		if raw != "" {
			id, e := strconv.ParseUint(raw, 10, 32)
			if e != nil || !allowed(c, uint(id)) {
				resp.Fail(c, 403, "无权访问该厂站数据")
				return
			}
			q = q.Where("plant_id = ?", id)
		} else {
			q = httputil.ApplyPlantScope(q, "plant_id", mw.Get(c).PlantIDs)
		}
		rows := []T{}
		if e := q.Order("id DESC").Find(&rows).Error; e != nil {
			resp.Fail(c, 500, "查询失败")
			return
		}
		out := gin.H{"list": rows}
		if lid, ok := any(rows).([]LIDRecord); ok {
			groups := map[string][]LIDRecord{}
			for _, r := range lid {
				key := strconv.FormatUint(uint64(r.PlantID), 10) + "/" + r.Area + "/" + strconv.Itoa(r.Year)
				groups[key] = append(groups[key], r)
			}
			assessments := []gin.H{}
			for key, rs := range groups {
				target := 0.0
				for _, r := range rs {
					if r.TargetRate > target {
						target = r.TargetRate
					}
				}
				rate := AreaWeightedRate(rs)
				assessments = append(assessments, gin.H{"area": key, "rate": rate, "target": target, "passed": rate >= target})
			}
			out["assessments"] = assessments
		}
		resp.OK(c, out)
	}
}
func plantID(v any) uint {
	switch r := v.(type) {
	case *LIDRecord:
		return r.PlantID
	case *TraceCase:
		return r.PlantID
	case *MRVRecord:
		return r.PlantID
	}
	return 0
}
func write[T any](db *gorm.DB, update bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in T
		if e := c.ShouldBindJSON(&in); e != nil {
			resp.Fail(c, 400, "提交数据格式不正确")
			return
		}
		id := uint(0)
		if update {
			n, e := strconv.ParseUint(c.Param("id"), 10, 32)
			if e != nil || n == 0 {
				resp.Fail(c, 400, "记录编号不正确")
				return
			}
			id = uint(n)
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		e := db.Transaction(func(tx *gorm.DB) error {
			var old T
			if update {
				if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&old, id).Error; e != nil {
					if errors.Is(e, gorm.ErrRecordNotFound) {
						return requestError{404, "记录不存在"}
					}
					return errors.New("读取记录失败")
				}
				if !allowed(c, plantID(&old)) {
					return requestError{403, "无权访问该厂站数据"}
				}
			}
			if !allowed(c, plantID(&in)) {
				return requestError{403, "无权访问该厂站数据"}
			}
			if update && plantID(&old) != plantID(&in) {
				return requestError{403, "禁止修改记录所属厂站"}
			}
			now := time.Now()
			actor := mw.Get(c).UserID
			switch v := any(&in).(type) {
			case *LIDRecord:
				if update {
					o := any(&old).(*LIDRecord)
					v.Base = o.Base
				} else {
					v.ID = 0
				}
				if v.Status == "已维护" {
					if actor == 0 {
						return errors.New("维护登记需要登录身份")
					}
					v.Maintainer = actor
					v.MaintainedAt = &now
				}
				if e := validLID(v); e != nil {
					return e
				}
			case *TraceCase:
				if update {
					o := any(&old).(*TraceCase)
					v.Base = o.Base
					v.ReviewerA, v.ReviewerB = o.ReviewerA, o.ReviewerB
					// 双签由当前会话分别提交，客户端不能伪造签名身份。
					if v.Status == "已复核" {
						if v.SampledAt == nil || strings.TrimSpace(v.LabReport) == "" {
							return errors.New("请先完成实验室采样及报告登记")
						}
						if actor == 0 {
							return errors.New("复核需要登录身份")
						}
						if v.ReviewerA == 0 {
							v.ReviewerA = actor
							v.Status = "实验室复核中"
						} else if v.ReviewerA == actor {
							return errors.New("第二次复核必须由不同人员完成")
						} else {
							v.ReviewerB = actor
							v.Status = "已复核"
						}
					}
					if (o.ReviewerA != 0 || o.ReviewerB != 0) && (v.LabReport != o.LabReport || !sameTime(v.SampledAt, o.SampledAt) || v.Metal != o.Metal || v.Oil != o.Oil || v.Conductivity != o.Conductivity || v.SampleMetal != o.SampleMetal || v.SampleOil != o.SampleOil || v.SampleConductivity != o.SampleConductivity) {
						return errors.New("签名后禁止修改指纹与采样证据")
					}
				} else {
					v.ID = 0
					v.ReviewerA, v.ReviewerB = 0, 0
					if v.Status == "" {
						v.Status = "AI初筛"
					}
				}
				if e := validTrace(v); e != nil {
					return e
				}
			case *MRVRecord:
				if update {
					o := any(&old).(*MRVRecord)
					if o.Locked {
						return errors.New("MRV审签锁定后禁止修改")
					}
					v.Base = o.Base
					if o.Certificate != "" && (v.Certificate != o.Certificate || v.Credit != o.Credit || v.CertificateKind != o.CertificateKind) {
						return errors.New("已核销凭证禁止变更或移除")
					}
				} else {
					v.ID = 0
				}
				if v.Locked {
					if actor == 0 || strings.TrimSpace(v.Evidence) == "" {
						return errors.New("审签需登录身份及核算依据")
					}
					v.SignedBy = actor
					v.SignedAt = &now
				} else {
					v.SignedBy = 0
					v.SignedAt = nil
				}
				if e := validMRV(v); e != nil {
					return e
				}
			}
			if update {
				if e := tx.Save(&in).Error; e != nil {
					return errors.New("更新失败")
				}
			} else {
				if e := tx.Create(&in).Error; e != nil {
					return errors.New("保存失败")
				}
			}
			if v, ok := any(&in).(*MRVRecord); ok && v.Certificate != "" {
				var locks []CredentialLock
				if e := tx.Where("certificate = ?", v.Certificate).Find(&locks).Error; e != nil {
					return errors.New("核销校验失败")
				}
				if len(locks) > 0 {
					if locks[0].MRVID != v.ID {
						return errors.New("同一绿证或CCER凭证不得重复核销")
					}
				} else {
					if e := tx.Create(&CredentialLock{PlantID: v.PlantID, Certificate: v.Certificate, MRVID: v.ID, Kind: v.CertificateKind, Credit: v.Credit}).Error; e != nil {
						return errors.New("同一绿证或CCER凭证不得重复核销")
					}
				}
			}
			return nil
		})
		if e != nil {
			fail(c, e)
			return
		}
		resp.OK(c, in)
	}
}
func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}
