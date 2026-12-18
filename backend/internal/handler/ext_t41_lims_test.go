package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"net/http/httptest"
	"strings"
	mw "swplatform/internal/middleware"
	"swplatform/internal/model"
	"testing"
)

func t41DB(t *testing.T) *gorm.DB {
	db, e := gorm.Open(sqlite.Open("file:t41_lims_test_"+strings.ReplaceAll(t.Name(), "/", "_")+"?mode=memory&cache=shared"), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = db.AutoMigrate(&model.Org{}, &model.Plant{}, &model.WorkOrder{}, &BizLabRecord{}, &T41LimsSample{}, &T41LimsWorksheet{}, &T41LimsCompare{}, &T41LimsHazwaste{}); e != nil {
		t.Fatal(e)
	}
	db.Create(&model.Plant{Base: model.Base{ID: 1}, Name: "测试厂"})
	return db
}
func t41Req(h gin.HandlerFunc, m, p, b, u string) int {
	r := gin.New()
	r.Any(p, func(c *gin.Context) {
		sc := &mw.Scope{UserID: 1, PlantIDs: []uint{1}}
		c.Set("sw.scope", sc)
		parts := strings.Split(p, "/")
		for i, part := range parts {
			if (part == "worksheets" || part == "compare") && i+1 < len(parts) {
				c.Params = gin.Params{{Key: "id", Value: parts[i+1]}}
			}
		}
		c.Set(bizCtxKey, &bizCtx{sc: sc, User: model.User{Name: u}})
		h(c)
	})
	w := httptest.NewRecorder()
	q := httptest.NewRequest(m, p, strings.NewReader(b))
	q.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, q)
	return w.Code
}
func TestT41LimsCalculation(t *testing.T) {
	db := t41DB(t)
	h := &H{DB: db}
	w := T41LimsWorksheet{PlantID: 1, TitrationVol: 10, BlankVol: 2, Factor: 2}
	t41Calc(&w)
	if w.CalcResult != 16 {
		t.Fatal(w.CalcResult)
	}
	_ = h
}
func TestT41LimsQAGate(t *testing.T) {
	db := t41DB(t)
	h := &H{DB: db}
	w := T41LimsWorksheet{PlantID: 1, ParallelA: 100, ParallelB: 120, Analyst: "同人"}
	t41Calc(&w)
	db.Create(&w)
	if c := t41Req(h.t41WorksheetSubmit, "POST", "/worksheets/1/submit", "{}", "同人"); c != 400 {
		t.Fatal(c)
	}
}
func TestT41LimsPolishIdempotent(t *testing.T) {
	db := t41DB(t)
	if e := PolishT41LimsDemoData(db); e != nil {
		t.Fatal(e)
	}
	var a, b int64
	db.Model(&T41LimsSample{}).Count(&a)
	PolishT41LimsDemoData(db)
	db.Model(&T41LimsSample{}).Count(&b)
	if a != b {
		t.Fatal(a, b)
	}
}
