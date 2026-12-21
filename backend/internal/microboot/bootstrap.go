package microboot

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"

	"swplatform/internal/ai"
	"swplatform/internal/auth"
	"swplatform/internal/cache"
	"swplatform/internal/config"
	"swplatform/internal/db"
	"swplatform/internal/domain/aiagentops"
	"swplatform/internal/domain/aigovern"
	"swplatform/internal/domain/aivoiceops"
	"swplatform/internal/domain/authseal"
	"swplatform/internal/domain/bimtwin"
	"swplatform/internal/domain/biosolids"
	"swplatform/internal/domain/boosterops"
	"swplatform/internal/domain/budgetcap"
	"swplatform/internal/domain/canalquota"
	"swplatform/internal/domain/carbonchem"
	"swplatform/internal/domain/chemstock"
	"swplatform/internal/domain/ciscredit"
	"swplatform/internal/domain/cisfin"
	"swplatform/internal/domain/cisinvoice"
	"swplatform/internal/domain/citizenopen"
	"swplatform/internal/domain/citizenplus"
	"swplatform/internal/domain/contractlaw"
	"swplatform/internal/domain/contractorhse"
	"swplatform/internal/domain/customerbi"
	"swplatform/internal/domain/damtelemetry"
	"swplatform/internal/domain/dataarch"
	"swplatform/internal/domain/dataexport"
	"swplatform/internal/domain/dataops"
	"swplatform/internal/domain/dataprivacy"
	"swplatform/internal/domain/directdrink"
	"swplatform/internal/domain/draincarbon"
	"swplatform/internal/domain/drainmpc"
	"swplatform/internal/domain/drainsilt"
	"swplatform/internal/domain/dredgesludge"
	"swplatform/internal/domain/eamlease"
	"swplatform/internal/domain/eampro"
	"swplatform/internal/domain/eamwarranty"
	"swplatform/internal/domain/emergencycmd"
	"swplatform/internal/domain/energymgt"
	"swplatform/internal/domain/envdischarge"
	"swplatform/internal/domain/envdrill"
	"swplatform/internal/domain/equipcalib"
	"swplatform/internal/domain/esgcarbon"
	"swplatform/internal/domain/fixedasset"
	"swplatform/internal/domain/floodreservoir"
	"swplatform/internal/domain/groundwater"
	"swplatform/internal/domain/groupfinance"
	"swplatform/internal/domain/groupgov"
	"swplatform/internal/domain/grpaudit"
	"swplatform/internal/domain/hotlineops"
	"swplatform/internal/domain/hrtalent"
	"swplatform/internal/domain/hsefire"
	"swplatform/internal/domain/hydrodrought"
	"swplatform/internal/domain/hydrogate"
	"swplatform/internal/domain/hydrogov"
	"swplatform/internal/domain/hydromodel"
	"swplatform/internal/domain/hydropower"
	"swplatform/internal/domain/indsewage"
	"swplatform/internal/domain/iotfirmware"
	"swplatform/internal/domain/knowledgebase"
	"swplatform/internal/domain/labaccr"
	"swplatform/internal/domain/labwaste"
	"swplatform/internal/domain/leveeops"
	"swplatform/internal/domain/limsqc"
	"swplatform/internal/domain/mbrmaint"
	"swplatform/internal/domain/meterverify"
	"swplatform/internal/domain/misconnect"
	"swplatform/internal/domain/occhealth"
	"swplatform/internal/domain/odorcontrol"
	"swplatform/internal/domain/openapigov"
	"swplatform/internal/domain/openplatform"
	"swplatform/internal/domain/orgtraining"
	"swplatform/internal/domain/pipeasset"
	"swplatform/internal/domain/pipedisinf"
	"swplatform/internal/domain/pipelineops"
	"swplatform/internal/domain/piperehab"
	"swplatform/internal/domain/pppavail"
	"swplatform/internal/domain/privgrant"
	"swplatform/internal/domain/projbid"
	"swplatform/internal/domain/projsettle"
	"swplatform/internal/domain/publicnotice"
	"swplatform/internal/domain/pumphealth"
	"swplatform/internal/domain/rainoutfall"
	"swplatform/internal/domain/rainstorage"
	"swplatform/internal/domain/rdinnov"
	"swplatform/internal/domain/reclaimnet"
	"swplatform/internal/domain/riversand"
	"swplatform/internal/domain/ruralfee"
	"swplatform/internal/domain/ruralmeter"
	"swplatform/internal/domain/ruralpipe"
	"swplatform/internal/domain/ruralrevital"
	"swplatform/internal/domain/ruralsewage"
	"swplatform/internal/domain/ruralsource"
	"swplatform/internal/domain/ruraltank"
	"swplatform/internal/domain/ruralwq"
	"swplatform/internal/domain/scadactrl"
	"swplatform/internal/domain/seawaterdesal"
	"swplatform/internal/domain/secwater"
	"swplatform/internal/domain/shiftdispatch"
	"swplatform/internal/domain/sitehse"
	"swplatform/internal/domain/sludgegas"
	"swplatform/internal/domain/smartfleet"
	"swplatform/internal/domain/smartmeter"
	"swplatform/internal/domain/smartvalve"
	"swplatform/internal/domain/spareparts"
	"swplatform/internal/domain/stormsponge"
	"swplatform/internal/domain/supplierperf"
	"swplatform/internal/domain/supplychem"
	"swplatform/internal/domain/supplydeep"
	"swplatform/internal/domain/supplymodel"
	"swplatform/internal/domain/wateraudit"
	"swplatform/internal/domain/waterinstall"
	"swplatform/internal/domain/waterinsure"
	"swplatform/internal/domain/waterlab"
	"swplatform/internal/domain/waterloss"
	"swplatform/internal/domain/watersafety"
	"swplatform/internal/domain/watershedbio"
	"swplatform/internal/domain/watertariff"
	"swplatform/internal/domain/watertheft"
	"swplatform/internal/domain/wwtpenergy"
	"swplatform/internal/handler"
	"swplatform/internal/micro"
	mw "swplatform/internal/middleware"
	"swplatform/internal/migrate"
	"swplatform/internal/seed"
	"swplatform/internal/ts"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func DomainIsolationMiddleware(self micro.ServiceID) gin.HandlerFunc {
	return func(c *gin.Context) {
		path := c.Request.URL.Path
		switch path {
		case "/healthz", "/readyz", "/meta", "/api/healthz", "/api/readyz", "/api/meta", "/api/health":
			c.Next()
			return
		}
		if strings.HasPrefix(path, "/api/") {
			owner := micro.RouteOwnership(path)
			if owner.ID != self {
				c.JSON(http.StatusNotFound, gin.H{"code": 404, "msg": "请求路径不属于当前微服务域", "data": gin.H{"service": string(self), "owner": string(owner.ID)}})
				c.Abort()
				return
			}
		}
		c.Next()
	}
}

func RunDomainService(ctx context.Context, self micro.ServiceID) error {
	spec, ok := micro.GetService(self)
	if !ok || spec.TechStack != "go" {
		return fmt.Errorf("无效的 Go 微服务域: %s", self)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	cfg := config.Load()
	if err := cfg.ValidateSecurity(); err != nil {
		return fmt.Errorf("安全配置错误: %w", err)
	}
	if err := handler.ValidateIotAuthConfig(); err != nil {
		return fmt.Errorf("物联网认证配置错误: %w", err)
	}
	cacheStore, err := cache.Open(cfg)
	if err != nil {
		return fmt.Errorf("缓存初始化失败: %w", err)
	}
	handler.RegisterShutdown(func() { _ = cacheStore.Close() })
	defer handler.ShutdownAll()
	mw.SetCache(cacheStore)
	g, err := db.Open(cfg)
	if err != nil {
		_ = cacheStore.Close()
		return fmt.Errorf("数据库连接失败: %w", err)
	}
	sqlDB, err := g.DB()
	if err != nil {
		_ = cacheStore.Close()
		return fmt.Errorf("数据库连接初始化失败: %w", err)
	}
	if err := ensureDomainSchema(self, g); err != nil {
		_ = sqlDB.Close()
		_ = cacheStore.Close()
		return fmt.Errorf("微服务领域结构初始化失败: %w", err)
	}
	if cfg.SeedDemo {
		if err := polishDomainData(self, g); err != nil {
			log.Printf("微服务领域数据校准失败 service=%s error=%v", self, err)
		}
	}
	handler.RegisterShutdown(func() { _ = sqlDB.Close() })
	seedDemo := cfg.SeedDemo
	h := &handler.H{DB: g, Signer: auth.NewSigner(cfg.JWTSecret), TS: ts.Open(g), AI: ai.New(cfg), Cache: cacheStore, DemoSeed: &seedDemo, Config: &cfg}
	if self == micro.ServiceAuthWork {
		if !strings.EqualFold(strings.TrimSpace(os.Getenv("SW_SKIP_SQL_MIGRATE")), "true") {
			result, migrateErr := migrate.Run(ctx, g)
			if migrateErr != nil {
				return fmt.Errorf("SQL 迁移失败: %w", migrateErr)
			}
			log.Printf("[migrate] SQL 迁移完成 version=%s applied=%v duration=%dms", result.LatestVersion, result.Applied, result.DurationMs)
		} else {
			log.Printf("[migrate] 已按 SW_SKIP_SQL_MIGRATE=true 跳过自动 SQL 迁移")
		}
		if h.DemoSeedEnabled() {
			if err := seed.Run(g); err != nil {
				return fmt.Errorf("演示数据初始化失败: %w", err)
			}
			if err := handler.PolishCockpitDemoData(g); err != nil {
				return fmt.Errorf("驾驶舱演示数据校准失败: %w", err)
			}
			if err := handler.PolishSupplyDemoData(g); err != nil {
				log.Printf("供水演示数据校准失败: %v", err)
			} else {
				handler.StartSupplyDemoHeartbeat(g)
			}
			if err := handler.PolishDemoRoleAccounts(g); err != nil {
				log.Printf("演示角色账号口令校准失败: %v", err)
			}
		}
	}
	r := gin.New()
	proxies := []string{"127.0.0.1", "::1", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"}
	if value := strings.TrimSpace(os.Getenv("SW_TRUSTED_PROXIES")); value != "" {
		proxies = strings.Split(value, ",")
	}
	if err := r.SetTrustedProxies(proxies); err != nil {
		return fmt.Errorf("可信代理配置错误: %w", err)
	}
	r.Use(mw.SanitizedLogger(), gin.Recovery(), mw.MaxBodySize(cfg.MaxBodyBytes(), 50<<20), mw.CORSWithOrigins(cfg.CORSOrigins), DomainIsolationMiddleware(self))
	r.GET("/api/readyz", func(c *gin.Context) {
		if err := sqlDB.PingContext(c.Request.Context()); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"code": 1, "data": gin.H{"status": "unavailable", "ready": false}})
			return
		}
		c.JSON(http.StatusOK, gin.H{"code": 0, "data": gin.H{"status": "ready", "ready": true, "service": string(self)}})
	})
	h.Register(r)
	bgCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	if self == micro.ServiceDataPlatform {
		handler.StartDataPlatformScheduler(bgCtx, g, cacheStore, cfg.DPELTIntervalMin)
	}
	addr := strings.TrimSpace(os.Getenv("SW_SVC_ADDR"))
	if addr == "" {
		addr = fmt.Sprintf(":%d", spec.DefaultPort)
	}
	log.Printf("%s listening on %s", spec.ID, addr)
	return micro.RunServiceHTTP(ctx, spec, addr, r)
}

func ensureDomainSchema(self micro.ServiceID, g *gorm.DB) error {
	var ensure []func(*gorm.DB) error
	switch self {
	case micro.ServiceAuthWork:
		ensure = []func(*gorm.DB) error{grpaudit.EnsureSchema, hrtalent.EnsureSchema, rdinnov.EnsureSchema, contractlaw.EnsureSchema, shiftdispatch.EnsureSchema, orgtraining.EnsureSchema, authseal.EnsureSchema, privgrant.EnsureSchema}
	case micro.ServiceSupply:
		ensure = []func(*gorm.DB) error{supplydeep.EnsureSchema, supplymodel.EnsureSchema, energymgt.EnsureSchema, waterloss.EnsureSchema, scadactrl.EnsureSchema, waterlab.EnsureSchema, seawaterdesal.EnsureSchema, directdrink.EnsureSchema, smartvalve.EnsureSchema, secwater.EnsureSchema, boosterops.EnsureSchema, wateraudit.EnsureSchema, supplychem.EnsureSchema, pipedisinf.EnsureSchema}
	case micro.ServiceCIS:
		ensure = []func(*gorm.DB) error{cisfin.EnsureSchema, customerbi.EnsureSchema, smartmeter.EnsureSchema, watertariff.EnsureSchema, meterverify.EnsureSchema, waterinstall.EnsureSchema, watertheft.EnsureSchema, ciscredit.EnsureSchema, cisinvoice.EnsureSchema}
	case micro.ServiceWWTP:
		ensure = []func(*gorm.DB) error{limsqc.EnsureSchema, reclaimnet.EnsureSchema, odorcontrol.EnsureSchema, biosolids.EnsureSchema, indsewage.EnsureSchema, labwaste.EnsureSchema, labaccr.EnsureSchema, carbonchem.EnsureSchema, sludgegas.EnsureSchema, wwtpenergy.EnsureSchema, mbrmaint.EnsureSchema}
	case micro.ServiceDrainage:
		ensure = []func(*gorm.DB) error{draincarbon.EnsureSchema, drainmpc.EnsureSchema, pipeasset.EnsureSchema, dredgesludge.EnsureSchema, stormsponge.EnsureSchema, piperehab.EnsureSchema, rainstorage.EnsureSchema, misconnect.EnsureSchema, drainsilt.EnsureSchema, rainoutfall.EnsureSchema}
	case micro.ServiceHydro:
		ensure = []func(*gorm.DB) error{hydrogov.EnsureSchema, hydromodel.EnsureSchema, hydrogate.EnsureSchema, watershedbio.EnsureSchema, groundwater.EnsureSchema, floodreservoir.EnsureSchema, riversand.EnsureSchema, leveeops.EnsureSchema, hydropower.EnsureSchema, hydrodrought.EnsureSchema, canalquota.EnsureSchema}
	case micro.ServiceRural:
		ensure = []func(*gorm.DB) error{ruralrevital.EnsureSchema, ruralwq.EnsureSchema, ruralsewage.EnsureSchema, ruralpipe.EnsureSchema, ruralmeter.EnsureSchema, ruraltank.EnsureSchema, ruralfee.EnsureSchema, ruralsource.EnsureSchema}
	case micro.ServiceEAMSCM:
		ensure = []func(*gorm.DB) error{eampro.EnsureSchema, smartfleet.EnsureSchema, pumphealth.EnsureSchema, chemstock.EnsureSchema, spareparts.EnsureSchema, supplierperf.EnsureSchema, equipcalib.EnsureSchema, eamlease.EnsureSchema, eamwarranty.EnsureSchema}
	case micro.ServiceHSEEnv:
		ensure = []func(*gorm.DB) error{sitehse.EnsureSchema, emergencycmd.EnsureSchema, watersafety.EnsureSchema, envdrill.EnsureSchema, occhealth.EnsureSchema, contractorhse.EnsureSchema, hsefire.EnsureSchema, envdischarge.EnsureSchema}
	case micro.ServiceFinanceProj:
		ensure = []func(*gorm.DB) error{groupgov.EnsureSchema, pipelineops.EnsureSchema, groupfinance.EnsureSchema, projsettle.EnsureSchema, fixedasset.EnsureSchema, waterinsure.EnsureSchema, projbid.EnsureSchema, budgetcap.EnsureSchema, pppavail.EnsureSchema}
	case micro.ServiceDataPlatform:
		ensure = []func(*gorm.DB) error{openplatform.EnsureSchema, esgcarbon.EnsureSchema, dataprivacy.EnsureSchema, dataops.EnsureSchema, bimtwin.EnsureSchema, iotfirmware.EnsureSchema, damtelemetry.EnsureSchema, openapigov.EnsureSchema, dataarch.EnsureSchema, dataexport.EnsureSchema}
	case micro.ServiceAIPublic:
		ensure = []func(*gorm.DB) error{citizenplus.EnsureSchema, publicnotice.EnsureSchema, aigovern.EnsureSchema, hotlineops.EnsureSchema, knowledgebase.EnsureSchema, citizenopen.EnsureSchema, aiagentops.EnsureSchema, aivoiceops.EnsureSchema}
	default:
		return nil
	}
	for _, ensureSchema := range ensure {
		if err := ensureSchema(g); err != nil {
			return err
		}
	}
	return nil
}

func polishDomainData(self micro.ServiceID, g *gorm.DB) error {
	var polish []func(*gorm.DB) error
	switch self {
	case micro.ServiceAuthWork:
		polish = []func(*gorm.DB) error{grpaudit.PolishDemoData, hrtalent.PolishDemoData, rdinnov.PolishDemoData, contractlaw.PolishDemoData, shiftdispatch.PolishDemoData, orgtraining.PolishDemoData, authseal.PolishDemoData, privgrant.PolishDemoData}
	case micro.ServiceSupply:
		polish = []func(*gorm.DB) error{supplydeep.PolishDemoData, supplymodel.PolishDemoData, energymgt.PolishDemoData, waterloss.PolishDemoData, scadactrl.PolishDemoData, waterlab.PolishDemoData, seawaterdesal.PolishDemoData, directdrink.PolishDemoData, smartvalve.PolishDemoData, secwater.PolishDemoData, boosterops.PolishDemoData, wateraudit.PolishDemoData, supplychem.PolishDemoData, pipedisinf.PolishDemoData}
	case micro.ServiceCIS:
		polish = []func(*gorm.DB) error{cisfin.PolishDemoData, customerbi.PolishDemoData, smartmeter.PolishDemoData, watertariff.PolishDemoData, meterverify.PolishDemoData, waterinstall.PolishDemoData, watertheft.PolishDemoData, ciscredit.PolishDemoData, cisinvoice.PolishDemoData}
	case micro.ServiceWWTP:
		polish = []func(*gorm.DB) error{limsqc.PolishDemoData, reclaimnet.PolishDemoData, odorcontrol.PolishDemoData, biosolids.PolishDemoData, indsewage.PolishDemoData, labwaste.PolishDemoData, labaccr.PolishDemoData, carbonchem.PolishDemoData, sludgegas.PolishDemoData, wwtpenergy.PolishDemoData, mbrmaint.PolishDemoData}
	case micro.ServiceDrainage:
		polish = []func(*gorm.DB) error{draincarbon.PolishDemoData, drainmpc.PolishDemoData, pipeasset.PolishDemoData, dredgesludge.PolishDemoData, stormsponge.PolishDemoData, piperehab.PolishDemoData, rainstorage.PolishDemoData, misconnect.PolishDemoData, drainsilt.PolishDemoData, rainoutfall.PolishDemoData}
	case micro.ServiceHydro:
		polish = []func(*gorm.DB) error{hydrogov.PolishDemoData, hydromodel.PolishDemoData, hydrogate.PolishDemoData, watershedbio.PolishDemoData, groundwater.PolishDemoData, floodreservoir.PolishDemoData, riversand.PolishDemoData, leveeops.PolishDemoData, hydropower.PolishDemoData, hydrodrought.PolishDemoData, canalquota.PolishDemoData}
	case micro.ServiceRural:
		polish = []func(*gorm.DB) error{ruralrevital.PolishDemoData, ruralwq.PolishDemoData, ruralsewage.PolishDemoData, ruralpipe.PolishDemoData, ruralmeter.PolishDemoData, ruraltank.PolishDemoData, ruralfee.PolishDemoData, ruralsource.PolishDemoData}
	case micro.ServiceEAMSCM:
		polish = []func(*gorm.DB) error{eampro.PolishDemoData, smartfleet.PolishDemoData, pumphealth.PolishDemoData, chemstock.PolishDemoData, spareparts.PolishDemoData, supplierperf.PolishDemoData, equipcalib.PolishDemoData, eamlease.PolishDemoData, eamwarranty.PolishDemoData}
	case micro.ServiceHSEEnv:
		polish = []func(*gorm.DB) error{sitehse.PolishDemoData, emergencycmd.PolishDemoData, watersafety.PolishDemoData, envdrill.PolishDemoData, occhealth.PolishDemoData, contractorhse.PolishDemoData, hsefire.PolishDemoData, envdischarge.PolishDemoData}
	case micro.ServiceFinanceProj:
		polish = []func(*gorm.DB) error{groupgov.PolishDemoData, pipelineops.PolishDemoData, groupfinance.PolishDemoData, projsettle.PolishDemoData, fixedasset.PolishDemoData, waterinsure.PolishDemoData, projbid.PolishDemoData, budgetcap.PolishDemoData, pppavail.PolishDemoData}
	case micro.ServiceDataPlatform:
		polish = []func(*gorm.DB) error{openplatform.PolishDemoData, esgcarbon.PolishDemoData, dataprivacy.PolishDemoData, dataops.PolishDemoData, bimtwin.PolishDemoData, iotfirmware.PolishDemoData, damtelemetry.PolishDemoData, openapigov.PolishDemoData, dataarch.PolishDemoData, dataexport.PolishDemoData}
	case micro.ServiceAIPublic:
		polish = []func(*gorm.DB) error{citizenplus.PolishDemoData, publicnotice.PolishDemoData, aigovern.PolishDemoData, hotlineops.PolishDemoData, knowledgebase.PolishDemoData, citizenopen.PolishDemoData, aiagentops.PolishDemoData, aivoiceops.PolishDemoData}
	default:
		return nil
	}
	for _, polishData := range polish {
		if err := polishData(g); err != nil {
			return err
		}
	}
	return nil
}
