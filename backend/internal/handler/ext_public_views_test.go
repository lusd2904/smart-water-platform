package handler

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestPublicScienceViewsBufferedAndFlushed(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:pubviews_%p?mode=memory&cache=shared", t)), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&PubScience{}); err != nil {
		t.Fatal(err)
	}
	science := PubScience{Title: "公开内容", Status: "published", Views: 3}
	db.Create(&science)
	h := &H{DB: db}
	r := gin.New()
	r.GET("/science/:id", h.pubOpenScienceDetail)
	const n = 16
	var wg sync.WaitGroup
	responses := make(chan int, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest("GET", fmt.Sprintf("/science/%d", science.ID), nil))
			if w.Code != 200 {
				t.Errorf("status %d: %s", w.Code, w.Body.String())
				return
			}
			var body struct {
				Data struct {
					Views int `json:"views"`
				} `json:"data"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Error(err)
				return
			}
			responses <- body.Data.Views
		}()
	}
	wg.Wait()
	close(responses)
	seen := map[int]bool{}
	for v := range responses {
		seen[v] = true
	}
	for v := 4; v < 4+n; v++ {
		if !seen[v] {
			t.Fatalf("response missing views=%d: %#v", v, seen)
		}
	}
	flushPubScienceViews(db)
	var got PubScience
	db.First(&got, science.ID)
	if got.Views != 3+n {
		t.Fatalf("persisted views=%d", got.Views)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", fmt.Sprintf("/science/%d", science.ID), nil))
	flushPubScienceViews(db)
	db.First(&got, science.ID)
	if got.Views != 4+n {
		t.Fatalf("second visit duplicated or missed: %d", got.Views)
	}
	ShutdownAll()
}
