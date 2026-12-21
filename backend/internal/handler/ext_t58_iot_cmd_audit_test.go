package handler

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"swplatform/internal/middleware"
	"swplatform/internal/model"
	"swplatform/internal/testutil"
)

func t58IotNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestT58IotDemoDataIsIdempotentAndGuardsEmptyDB(t *testing.T) {
	db := testutil.OpenMemorySQLite(t)
	t58IotNoError(t, PolishT58IotCmdDemoData(db))
	t58IotNoError(t, db.AutoMigrate(&DispatchCommandRecord{}, &model.Plant{}))
	t58IotNoError(t, PolishT58IotCmdDemoData(db))
	t58IotNoError(t, db.Create(&model.Plant{Name: "厂站", Status: "active"}).Error)
	t58IotNoError(t, PolishT58IotCmdDemoData(db))
	var n int64
	t58IotNoError(t, db.Model(&DispatchCommandRecord{}).Count(&n).Error)
	if n != 6 {
		t.Fatalf("rows = %d", n)
	}
	t58IotNoError(t, PolishT58IotCmdDemoData(db))
	t58IotNoError(t, db.Model(&DispatchCommandRecord{}).Count(&n).Error)
	if n != 6 {
		t.Fatalf("rows = %d", n)
	}
}

func TestT58IotCommandAuditPagingAndPlantScope(t *testing.T) {
	db := testutil.OpenMemorySQLite(t)
	t58IotNoError(t, db.AutoMigrate(&DispatchCommandRecord{}))
	now := time.Now()
	for i := uint(1); i <= 3; i++ {
		at := now.Add(-time.Duration(i) * time.Minute)
		ack := at.Add(time.Second)
		t58IotNoError(t, db.Create(&DispatchCommandRecord{CommandID: string(rune('A' + i)), PlantID: i, Source: "mqtt", Status: "acked", IssuedAt: &at, AckAt: &ack, UpdatedAt: now}).Error)
	}
	h := &H{DB: db}
	r := gin.New()
	r.GET("/commands", func(c *gin.Context) {
		c.Set("sw.scope", &middleware.Scope{PlantIDs: []uint{1, 2}})
		h.t58IotCommands(c)
	})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/commands?page=1&pageSize=1&status=acked&channel=mqtt", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "total") || !strings.Contains(w.Body.String(), "avgAckMs") {
		t.Fatalf("unexpected response %d: %s", w.Code, w.Body.String())
	}
}
