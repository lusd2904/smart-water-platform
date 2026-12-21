package supplydeep

import (
	"encoding/json"
	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"swplatform/internal/httputil"
	mw "swplatform/internal/middleware"
	"swplatform/pkg/resp"
)

func RegisterRoutes(g *gin.RouterGroup, db *gorm.DB) {
	if err := EnsureSchema(db); err != nil {
		g.Use(func(c *gin.Context) { resp.Fail(c, 503, "供水领域表结构初始化失败") })
	}
	register[RawWater](g, db, "raw")
	register[Residual](g, db, "residual")
	register[Burst](g, db, "burst")
	register[DMA](g, db, "dma")
	register[Dosing](g, db, "dosing")
	register[Takeover](g, db, "takeover")
}
func identity(row any) (uint, uint) {
	v := reflect.ValueOf(row).Elem()
	return uint(v.FieldByName("ID").Uint()), uint(v.FieldByName("PlantID").Uint())
}
func register[T any](g *gin.RouterGroup, db *gorm.DB, name string) {
	g.GET("/"+name, func(c *gin.Context) {
		ids := mw.Get(c).PlantIDs
		q := httputil.ApplyPlantScope(db.Model(new(T)), "plant_id", ids)
		if raw := c.Query("plantId"); raw != "" {
			id, e := strconv.ParseUint(raw, 10, 32)
			if e != nil || id == 0 {
				resp.Fail(c, 400, "厂站编号无效")
				return
			}
			if !httputil.ContainsPlant(ids, uint(id)) {
				resp.Fail(c, 403, "无权访问该厂站数据")
				return
			}
			q = q.Where("plant_id = ?", id)
		}
		rows := []T{}
		if e := q.Order("id desc").Find(&rows).Error; e != nil {
			resp.Fail(c, 500, "读取业务记录失败")
			return
		}
		resp.OK(c, rows)
	})
	write := func(update bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			var row T
			err := db.Transaction(func(tx *gorm.DB) error {
				var original T
				if update {
					id, e := strconv.ParseUint(c.Param("id"), 10, 32)
					if e != nil || id == 0 {
						return fail(400, "记录编号无效")
					}
					if e = tx.First(&row, id).Error; e != nil {
						if errors.Is(e, gorm.ErrRecordNotFound) {
							return fail(404, "记录不存在")
						}
						return e
					}
					_, pid := identity(&row)
					if !httputil.ContainsPlant(mw.Get(c).PlantIDs, pid) {
						return fail(403, "无权操作该厂站数据")
					}
					original = row
				}
				dec := json.NewDecoder(io.LimitReader(c.Request.Body, 1<<20))
				dec.DisallowUnknownFields()
				if e := dec.Decode(&row); e != nil {
					return fail(400, "请求数据格式不正确")
				}
				var extra any
				if dec.Decode(&extra) != io.EOF {
					return fail(400, "请求仅允许一个 JSON 对象")
				}
				id, pid := identity(&row)
				if pid == 0 {
					return fail(400, "必须选择厂站")
				}
				if !httputil.ContainsPlant(mw.Get(c).PlantIDs, pid) {
					return fail(403, "无权操作该厂站数据")
				}
				if update {
					oid, opid := identity(&original)
					if id != oid || pid != opid {
						return fail(400, "禁止修改记录编号或所属厂站")
					}
				} else {
					if id != 0 {
						return fail(400, "新建记录不可指定编号")
					}
				}
				if b, ok := any(&row).(*Burst); ok {
					if !update && b.Notified {
						return fail(400, "通知须先保存关阀方案并独立复核")
					}
					if update {
						old := any(&original).(*Burst)
						changed := b.Topology != old.Topology || b.Customers != old.Customers || b.Roots != old.Roots || b.Closed != old.Closed || b.Broken != old.Broken
						if changed {
							b.Reviewed = false
						}
						if b.Notified && (!old.Reviewed || changed) {
							return fail(400, "关阀方案未独立复核或已变更，禁止下发通知")
						}
					}
				}
				if e := evaluate(&row); e != nil {
					return fail(400, e.Error())
				}
				if update {
					return tx.Save(&row).Error
				}
				return tx.Create(&row).Error
			})
			if err != nil {
				var e *httpError
				if errors.As(err, &e) {
					resp.Fail(c, e.status, e.message)
				} else {
					resp.Fail(c, http.StatusInternalServerError, "保存业务记录失败")
				}
				return
			}
			resp.OK(c, row)
		}
	}
	g.POST("/"+name, write(false))
	g.PUT("/"+name+"/:id", write(true))
}

type httpError struct {
	status  int
	message string
}

func (e *httpError) Error() string          { return e.message }
func fail(status int, message string) error { return &httpError{status, message} }
