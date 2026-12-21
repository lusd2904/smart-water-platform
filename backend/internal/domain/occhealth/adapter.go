package occhealth

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Adapter exposes the domain lifecycle hooks used by the HSE service.
type Adapter struct{}

func NewAdapter() Adapter                                { return Adapter{} }
func (Adapter) EnsureSchema(db *gorm.DB) error           { return EnsureSchema(db) }
func (Adapter) PolishDemoData(db *gorm.DB) error         { return PolishDemoData(db) }
func (Adapter) Register(g *gin.RouterGroup, db *gorm.DB) { Register(g, db) }
