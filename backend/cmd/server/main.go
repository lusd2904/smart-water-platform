// 智慧水务 AI 综合管控平台 - 后端服务
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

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
	"swplatform/internal/middleware"
	"swplatform/internal/migrate"
	"swplatform/internal/seed"
	"swplatform/internal/ts"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func main() {
	cfg := config.Load()
	if err := cfg.ValidateSecurity(); err != nil {
		log.Fatalf("安全配置错误: %v", err)
	}
	if err := handler.ValidateIotAuthConfig(); err != nil {
		log.Fatalf("物联网认证配置错误: %v", err)
	}
	cacheStore, err := cache.Open(cfg)
	if err != nil {
		log.Fatalf("缓存初始化失败: %v", err)
	}
	handler.RegisterShutdown(func() { _ = cacheStore.Close() })
	middleware.SetCache(cacheStore)
	g, err := db.Open(cfg)
	if err != nil {
		log.Fatalf("数据库连接失败: %v", err)
	}
	if cfg.SeedDemo {
		if err := seed.Run(g); err != nil {
			log.Fatalf("演示数据初始化失败: %v", err)
		}
		if err := handler.PolishCockpitDemoData(g); err != nil {
			log.Fatalf("驾驶舱演示数据校准失败: %v", err)
		}
		if err := handler.PolishSupplyDemoData(g); err != nil {
			log.Printf("供水演示数据校准失败: %v", err)
		} else {
			handler.StartSupplyDemoHeartbeat(g)
		}
	}
	r := gin.New()
	// 只信任本机与私有网段（Docker 内网的 nginx）转发的客户端 IP，防止伪造 X-Forwarded-For 绕过 /api/open 限流；可用 SW_TRUSTED_PROXIES 覆盖（逗号分隔）
	proxies := []string{"127.0.0.1", "::1", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"}
	if v := strings.TrimSpace(os.Getenv("SW_TRUSTED_PROXIES")); v != "" {
		proxies = strings.Split(v, ",")
	}
	if err := r.SetTrustedProxies(proxies); err != nil {
		log.Fatalf("可信代理配置错误: %v", err)
	}
	r.Use(gin.Recovery(), middleware.SanitizedLogger(), middleware.CORSWithOrigins(cfg.CORSOrigins), middleware.MaxBodySize(cfg.MaxBodyBytes(), 50<<20))
	seedDemo := cfg.SeedDemo
	h := &handler.H{DB: g, Signer: auth.NewSigner(cfg.JWTSecret), TS: ts.Open(g), AI: ai.New(cfg), Cache: cacheStore, DemoSeed: &seedDemo, Config: &cfg}
	sqlDB, err := g.DB()
	if err != nil {
		log.Fatalf("数据库连接初始化失败: %v", err)
	}
	var demoPolishReady atomic.Bool
	var schemaVersion atomic.Value
	schemaVersion.Store("")
	syncDemoPolish := strings.EqualFold(strings.TrimSpace(os.Getenv("SW_SYNC_DEMO_POLISH")), "true")
	if !cfg.SeedDemo {
		demoPolishReady.Store(true)
	}
	r.GET("/api/healthz", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		if err := sqlDB.PingContext(ctx); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"code": 1, "data": gin.H{"status": "unavailable"}})
			return
		}
		if cacheStore.Mode() == "redis" {
			if err := cacheStore.Ping(ctx); err != nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"code": 1, "data": gin.H{"status": "unavailable", "cache": "redis", "redis": "unavailable"}})
				return
			}
		}
		c.JSON(http.StatusOK, gin.H{"code": 0, "data": gin.H{"status": "ok", "cache": cacheStore.Mode()}})
	})
	r.GET("/api/readyz", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		if err := sqlDB.PingContext(ctx); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"code": 1, "data": gin.H{"status": "unavailable", "ready": false}})
			return
		}
		if cacheStore.Mode() == "redis" {
			if err := cacheStore.Ping(ctx); err != nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"code": 1, "data": gin.H{"status": "unavailable", "ready": false, "cache": "redis", "redis": "unavailable"}})
				return
			}
		}
		ready := demoPolishReady.Load()
		status := "warming"
		if ready {
			status = "ready"
		}
		schemaVer, _ := schemaVersion.Load().(string)
		c.JSON(http.StatusOK, gin.H{"code": 0, "data": gin.H{"status": status, "ready": ready, "cache": cacheStore.Mode(), "schemaVersion": schemaVer}})
	})
	h.Register(r)
	if !strings.EqualFold(strings.TrimSpace(os.Getenv("SW_SKIP_SQL_MIGRATE")), "true") {
		migRes, err := migrate.Run(context.Background(), g)
		if err != nil {
			log.Fatalf("[migrate] SQL 迁移失败: %v", err)
		}
		schemaVersion.Store(migRes.LatestVersion)
		log.Printf("[migrate] SQL 迁移完成 version=%s applied=%v duration=%dms", migRes.LatestVersion, migRes.Applied, migRes.DurationMs)
	} else {
		schemaVersion.Store(migrate.LatestVersion(context.Background(), g))
		log.Printf("[migrate] 已按 SW_SKIP_SQL_MIGRATE=true 跳过自动 SQL 迁移")
	}
	for _, s := range []struct {
		name string
		fn   func(*gorm.DB) error
	}{
		{"aiagentops", aiagentops.EnsureSchema},
		{"aigovern", aigovern.EnsureSchema},
		{"aivoiceops", aivoiceops.EnsureSchema},
		{"authseal", authseal.EnsureSchema},
		{"bimtwin", bimtwin.EnsureSchema},
		{"biosolids", biosolids.EnsureSchema},
		{"boosterops", boosterops.EnsureSchema},
		{"budgetcap", budgetcap.EnsureSchema},
		{"canalquota", canalquota.EnsureSchema},
		{"carbonchem", carbonchem.EnsureSchema},
		{"chemstock", chemstock.EnsureSchema},
		{"ciscredit", ciscredit.EnsureSchema},
		{"cisfin", cisfin.EnsureSchema},
		{"cisinvoice", cisinvoice.EnsureSchema},
		{"citizenopen", citizenopen.EnsureSchema},
		{"citizenplus", citizenplus.EnsureSchema},
		{"contractlaw", contractlaw.EnsureSchema},
		{"contractorhse", contractorhse.EnsureSchema},
		{"customerbi", customerbi.EnsureSchema},
		{"damtelemetry", damtelemetry.EnsureSchema},
		{"dataarch", dataarch.EnsureSchema},
		{"dataexport", dataexport.EnsureSchema},
		{"dataops", dataops.EnsureSchema},
		{"dataprivacy", dataprivacy.EnsureSchema},
		{"directdrink", directdrink.EnsureSchema},
		{"draincarbon", draincarbon.EnsureSchema},
		{"drainmpc", drainmpc.EnsureSchema},
		{"drainsilt", drainsilt.EnsureSchema},
		{"dredgesludge", dredgesludge.EnsureSchema},
		{"eamlease", eamlease.EnsureSchema},
		{"eampro", eampro.EnsureSchema},
		{"eamwarranty", eamwarranty.EnsureSchema},
		{"emergencycmd", emergencycmd.EnsureSchema},
		{"energymgt", energymgt.EnsureSchema},
		{"envdischarge", envdischarge.EnsureSchema},
		{"envdrill", envdrill.EnsureSchema},
		{"equipcalib", equipcalib.EnsureSchema},
		{"esgcarbon", esgcarbon.EnsureSchema},
		{"fixedasset", fixedasset.EnsureSchema},
		{"floodreservoir", floodreservoir.EnsureSchema},
		{"groupfinance", groupfinance.EnsureSchema},
		{"groupgov", groupgov.EnsureSchema},
		{"groundwater", groundwater.EnsureSchema},
		{"grpaudit", grpaudit.EnsureSchema},
		{"hotlineops", hotlineops.EnsureSchema},
		{"hrtalent", hrtalent.EnsureSchema},
		{"hsefire", hsefire.EnsureSchema},
		{"hydrodrought", hydrodrought.EnsureSchema},
		{"hydrogate", hydrogate.EnsureSchema},
		{"hydrogov", hydrogov.EnsureSchema},
		{"hydromodel", hydromodel.EnsureSchema},
		{"hydropower", hydropower.EnsureSchema},
		{"indsewage", indsewage.EnsureSchema},
		{"iotfirmware", iotfirmware.EnsureSchema},
		{"knowledgebase", knowledgebase.EnsureSchema},
		{"labaccr", labaccr.EnsureSchema},
		{"labwaste", labwaste.EnsureSchema},
		{"leveeops", leveeops.EnsureSchema},
		{"limsqc", limsqc.EnsureSchema},
		{"mbrmaint", mbrmaint.EnsureSchema},
		{"meterverify", meterverify.EnsureSchema},
		{"misconnect", misconnect.EnsureSchema},
		{"occhealth", occhealth.EnsureSchema},
		{"odorcontrol", odorcontrol.EnsureSchema},
		{"openapigov", openapigov.EnsureSchema},
		{"openplatform", openplatform.EnsureSchema},
		{"orgtraining", orgtraining.EnsureSchema},
		{"pipeasset", pipeasset.EnsureSchema},
		{"pipedisinf", pipedisinf.EnsureSchema},
		{"pipelineops", pipelineops.EnsureSchema},
		{"piperehab", piperehab.EnsureSchema},
		{"pppavail", pppavail.EnsureSchema},
		{"privgrant", privgrant.EnsureSchema},
		{"projbid", projbid.EnsureSchema},
		{"projsettle", projsettle.EnsureSchema},
		{"publicnotice", publicnotice.EnsureSchema},
		{"pumphealth", pumphealth.EnsureSchema},
		{"rainoutfall", rainoutfall.EnsureSchema},
		{"rainstorage", rainstorage.EnsureSchema},
		{"rdinnov", rdinnov.EnsureSchema},
		{"reclaimnet", reclaimnet.EnsureSchema},
		{"riversand", riversand.EnsureSchema},
		{"ruralfee", ruralfee.EnsureSchema},
		{"ruralmeter", ruralmeter.EnsureSchema},
		{"ruralpipe", ruralpipe.EnsureSchema},
		{"ruralrevital", ruralrevital.EnsureSchema},
		{"ruralsewage", ruralsewage.EnsureSchema},
		{"ruralsource", ruralsource.EnsureSchema},
		{"ruraltank", ruraltank.EnsureSchema},
		{"ruralwq", ruralwq.EnsureSchema},
		{"scadactrl", scadactrl.EnsureSchema},
		{"seawaterdesal", seawaterdesal.EnsureSchema},
		{"secwater", secwater.EnsureSchema},
		{"shiftdispatch", shiftdispatch.EnsureSchema},
		{"sitehse", sitehse.EnsureSchema},
		{"sludgegas", sludgegas.EnsureSchema},
		{"smartfleet", smartfleet.EnsureSchema},
		{"smartmeter", smartmeter.EnsureSchema},
		{"smartvalve", smartvalve.EnsureSchema},
		{"spareparts", spareparts.EnsureSchema},
		{"stormsponge", stormsponge.EnsureSchema},
		{"supplychem", supplychem.EnsureSchema},
		{"supplydeep", supplydeep.EnsureSchema},
		{"supplierperf", supplierperf.EnsureSchema},
		{"supplymodel", supplymodel.EnsureSchema},
		{"wateraudit", wateraudit.EnsureSchema},
		{"waterinstall", waterinstall.EnsureSchema},
		{"waterinsure", waterinsure.EnsureSchema},
		{"waterlab", waterlab.EnsureSchema},
		{"waterloss", waterloss.EnsureSchema},
		{"watersafety", watersafety.EnsureSchema},
		{"watershedbio", watershedbio.EnsureSchema},
		{"watertariff", watertariff.EnsureSchema},
		{"watertheft", watertheft.EnsureSchema},
		{"wwtpenergy", wwtpenergy.EnsureSchema},
	} {
		if err := s.fn(g); err != nil {
			log.Fatalf("[migrate] 领域表结构[%s]初始化失败: %v", s.name, err)
		}
	}
	bgCtx, bgCancel := context.WithCancel(context.Background())
	var polishDone chan struct{}
	handler.RegisterShutdown(func() {
		bgCancel()
		if polishDone != nil {
			select {
			case <-polishDone:
			case <-time.After(5 * time.Second):
			}
		}
	})
	if cfg.SeedDemo {
		// 同步校准演示角色账号，确保 HTTP 监听就绪瞬间即可正常登录
		if err := handler.PolishDemoRoleAccounts(g); err != nil {
			log.Printf("演示角色账号口令校准失败: %v", err)
		}
		if syncDemoPolish {
			runPostRegisterDemoPolish(context.Background(), g, &demoPolishReady)
		} else {
			polishDone = make(chan struct{})
			go func() {
				defer close(polishDone)
				runPostRegisterDemoPolish(bgCtx, g, &demoPolishReady)
			}()
		}
	}
	handler.StartDataPlatformScheduler(bgCtx, g, cacheStore, cfg.DPELTIntervalMin)
	// 生产部署时可由后端托管前端静态文件
	if dir := os.Getenv("SW_WEB_DIR"); dir != "" {
		r.Static("/assets", dir+"/assets")
		r.NoRoute(func(c *gin.Context) { c.File(dir + "/index.html") })
	}
	srv := &http.Server{Addr: cfg.Addr, Handler: r, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 120 * time.Second, IdleTimeout: 60 * time.Second}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(stop)
	go func() {
		log.Printf("sw-platform listening on %s (db=%s)", cfg.Addr, cfg.DBDriver)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Printf("HTTP server stopped: %v", err)
			stop <- syscall.SIGTERM
		}
	}()
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("HTTP shutdown error: %v", err)
		_ = srv.Close()
	}
	handler.ShutdownAll()
	if sqlDB != nil {
		_ = sqlDB.Close()
	}
}

// runPostRegisterDemoPolish 串行执行路由注册后的演示数据校准与保活协程启动；
// 默认在后台 goroutine 中运行，可通过 SW_SYNC_DEMO_POLISH=true 回退为同步执行。
func runPostRegisterDemoPolish(ctx context.Context, g *gorm.DB, ready *atomic.Bool) {
	started := time.Now()
	if ctx.Err() != nil {
		return
	}
	if err := handler.PolishDrainageDemoData(g); err != nil {
		log.Printf("排水演示数据校准失败: %v", err)
	} else {
		handler.StartDrainageDemoHeartbeat(g)
	}
	if ctx.Err() != nil {
		return
	}
	if err := handler.PolishHydroDemoData(g); err != nil {
		log.Printf("水利演示数据校准失败: %v", err)
	} else {
		handler.StartHydroDemoHeartbeat(g)
	}
	if ctx.Err() != nil {
		return
	}
	if err := handler.PolishIotOverviewDemoData(g); err != nil {
		log.Printf("物联网演示统计保活失败: %v", err)
	} else {
		handler.StartIotDemoKeepalive(g)
	}
	if ctx.Err() != nil {
		return
	}
	if err := handler.PolishPublicBoardsDemoData(g); err != nil {
		log.Printf("公众服务演示看板校准失败: %v", err)
	}
	if ctx.Err() != nil {
		return
	}
	if err := handler.PolishAIDemoData(g); err != nil {
		log.Printf("AI演示专题页与研判档案校准失败: %v", err)
	}
	if ctx.Err() != nil {
		return
	}
	if err := handler.PolishBizWorkDemoData(g); err != nil {
		log.Printf("业务工作台演示台账校准失败: %v", err)
	}
	for _, p := range []struct {
		name string
		fn   func(*gorm.DB) error
	}{
		{"LIMS实验室", handler.PolishT41LimsDemoData},
		{"HSE与交接班", handler.PolishT41HseOpsDemoData},
		{"污泥与药剂核销", handler.PolishT41SludgeChemDemoData},
		{"排水质检与执法", handler.PolishT41DrainageOpsDemoData},
		{"水利四预与矩阵", handler.PolishT41HydroOpsDemoData},
		{"供水水平衡与表务", handler.PolishT41SupplyOpsDemoData},
		{"集团工程业财与物联在线率", handler.PolishT41GroupCoreDemoData},
		{"T42供水CIS营业与热线", handler.PolishT42CisDemoData},
		{"T42EAM大中小修与特检锁票", handler.PolishT42EamDemoData},
		{"T42外勤清疏与防汛复盘", handler.PolishT42FieldDemoData},
		{"T42供水管网GIS画像校准", handler.PolishT42PipeGisDemoData},
		{"T43物联多协议网关与风暴抑制", handler.PolishT43IotDemoData},
		{"T43数据血缘质量调度与月报锁", handler.PolishT43DataGovDemoData},
		{"T43AI知识RAG切片与审签闭环", handler.PolishT43AiCollabDemoData},
		{"T44外委扣款与农水农污考核", handler.PolishT44AssessRuralDemoData},
		{"T47全平台数据滚动保活与月报汇总", handler.PolishT47DataSync},
		{"T45排污许可与执行报告", handler.PolishT45EnvPermitDemoData},
		{"T45双碳核算与绿电核销", handler.PolishT45CarbonDemoData},
		{"T45移动外勤打卡与快报", handler.PolishT45MobileDemoData},
		{"T45安全培训消防SOS与数字化移交", handler.PolishT45SafetyDocDemoData},
		{"T48存量业务硬伤纠偏与去DEMO清洗", handler.PolishT48BizCleanData},
		{"T48营销营业阶梯账单与JJG162表务", handler.PolishT48CisMeterDemoData},
		{"T48供水制水GB5749与农村供排运营", handler.PolishT48SupplyRuralDemoData},
		{"T48污水计划工艺变更HJ355与再生水", handler.PolishT48WwtpReclaimedDemoData},
		{"T48排水养护黑臭河道与水利生态基流", handler.PolishT48DrainHydroDemoData},
		{"T48全面预算全成本与电气两票演练", handler.PolishT48BudgetSafetyDemoData},
		{"T50供水极速报装二供洗消与爆管仿真", handler.PolishT50SupplyEngDemoData},
		{"T50工业纳管加价膜系统CIP与污泥干基", handler.PolishT50WwtpDeepDemoData},
		{"T50EAM资产折旧RCM油液与招采VMI", handler.PolishT50EamScmDemoData},
		{"T50PPP特许经营保底调价与合同防超付", handler.PolishT50PppContractDemoData},
		{"T50厂网泵闸河暴雨联调与大坝监测联控", handler.PolishT50JointDamDemoData},
		{"T50三部委勾稽上报碳资产ESG与LEC预防", handler.PolishT50GovHseEsgDemoData},
		{"T51主数据biz_type、4座非污水厂站与全库去DEMO清洗", handler.PolishT51MasterDataAndClean},
		{"T51统一附件影像留证示范佐证初始化", handler.PolishT51AttachmentDemoData},
		{"T58物联网命令审计与设备影子演示", handler.PolishT58IotCmdDemoData},
		{"T60供水在线水力模型与分质直饮水", supplymodel.PolishDemoData},
		{"T60营销数电票清分调价与防窃水稽查", cisfin.PolishDemoData},
		{"T60排水井下联锁与污水MPC冲击CHP", drainmpc.PolishDemoData},
		{"T60水利三道防线新安江水权与县域农水", hydromodel.PolishDemoData},
		{"T60集团司库智慧工地危化品与信创等保", groupgov.PolishDemoData},
		{"T60数据资产入表OpenAPI与AI模型图谱", openplatform.PolishDemoData},
		{"T61供水原水余氯爆管DMA与二供移交", supplydeep.PolishDemoData},
		{"T61EAM状态检修VMI寄售电子招采与LCC", eampro.PolishDemoData},
		{"T61危大工程位移扬尘与安全标准化一级", sitehse.PolishDemoData},
		{"T61海绵LID污染指纹溯源与零碳MRV", draincarbon.PolishDemoData},
		{"T61流域四乱执法灌区奖补水保水生态与村级补贴", hydrogov.PolishDemoData},
		{"T61市民停水地图订阅电子账单听证与节水积分", citizenplus.PolishDemoData},
		{"T62集团三重一大内审整改阳光招采与法务合规", grpaudit.PolishDemoData},
		{"T62框架协议防超采涉水批件与管材召回处置", pipeasset.PolishDemoData},
		{"T62能源管理错峰抽水最大需量与VPP", energymgt.PolishDemoData},
		{"T62特种持证门禁防疲劳排班与计件津贴", hrtalent.PolishDemoData},
		{"T62实验室CMA仪器锁标准曲线与质控三联", limsqc.PolishDemoData},
		{"T63应急指挥与跨厂物资原子调拨", emergencycmd.PolishDemoData},
		{"T63重点用水户累进加价与节水企业授牌", customerbi.PolishDemoData},
		{"T63抢修泵车调度硬锁车与油耗里程审计", smartfleet.PolishDemoData},
		{"T63PMZ压力管理FAVAD节水与MNF漏点闭环", waterloss.PolishDemoData},
		{"T63SCADA四遥操作票防误联锁与强解审批", scadactrl.PolishDemoData},
		{"T64管网开挖占道打压闭水与GIS移交", pipelineops.PolishDemoData},
		{"T63水源地保护与突发污染双人复检解封", waterlab.PolishDemoData},
		{"T64泵组风机ISO10816振动与效率PdM检修", pumphealth.PolishDemoData},
		{"T64远传水表生命周期告警与原子换表", smartmeter.PolishDemoData},
		{"T64厂站反恐安防危废偏差与舆情审签", watersafety.PolishDemoData},
		{"T65河湖库底泥清淤脱水干基与消纳核销", dredgesludge.PolishDemoData},
		{"T65工业园区再生水专网退水门禁与冷却置换", reclaimnet.PolishDemoData},
		{"T65灌区排涝泵闸孔流核算与机电联锁", hydrogate.PolishDemoData},
		{"T65集团ISO14064碳盘查绿证核销与年报锁", esgcarbon.PolishDemoData},
		{"T66流域蓝藻水华预警打捞核销与生态补水双签", watershedbio.PolishDemoData},
		{"T66海水淡化SWRO膜组能效CIP验收与浓盐水排放", seawaterdesal.PolishDemoData},
		{"T66海绵城市年径流归档与积水点暴雨复核销号", stormsponge.PolishDemoData},
		{"T66集团专项债REITs专款拨付与DSCR压力测试", groupfinance.PolishDemoData},
		{"T67管道直饮水站CJ94日检锁机双人复检与换芯批件", directdrink.PolishDemoData},
		{"T67污水厂除臭除味GB18918门禁填料验收与投诉闭环", odorcontrol.PolishDemoData},
		{"T67地下水井群红警锁井配额防超采与回灌解封", groundwater.PolishDemoData},
		{"T67县域农村供水网格管护水费收缴与维修基金防重", ruralrevital.PolishDemoData},
		{"T68市政污泥热干化焚烧GB18485烟气门禁与灰渣核销", biosolids.PolishDemoData},
		{"T68供水管网智慧调流调压阀消火栓水锤与工单闭环", smartvalve.PolishDemoData},
		{"T68供排水价格成本监审调价听证门禁与财政补贴", watertariff.PolishDemoData},
		{"T68水库防汛腾库预泄大流量双签与下游叫应红线", floodreservoir.PolishDemoData},
		{"T69药剂危化品双人双锁MSDS禁配与月度盘点核销", chemstock.PolishDemoData},
		{"T69管网非开挖修复有限空间气体门禁与复检销号", piperehab.PolishDemoData},
		{"T69数据分级脱敏共享令牌原子配额与水印审计", dataprivacy.PolishDemoData},
		{"T69供水水质月报审签公开停水公示与复水回访", publicnotice.PolishDemoData},
		{"T70二供水箱半年强制洗消涉水资质门禁与复检公示", secwater.PolishDemoData},
		{"T70农村水厂末梢消毒超标停供应急送水与双签复供", ruralwq.PolishDemoData},
		{"T70突发水环境预案备案跨厂演练评估与隐患销号", envdrill.PolishDemoData},
		{"T70基建变更超概10%三重一大红线与竣工决算防超付", projsettle.PolishDemoData},
		{"T71水务AI模型备案离线回测门禁与熔断回滚", aigovern.PolishDemoData},
		{"T71水务科研立项研发费防超预算归集与专利结题", rdinnov.PolishDemoData},
		{"T71数仓表级SLA质量熔断异常整改与双人解封", dataops.PolishDemoData},
		{"T71工业企业纳管超标加价关阀令与复排双签", indsewage.PolishDemoData},
		{"T72大口径贸易水表强制检定与误差退补水费", meterverify.PolishDemoData},
		{"T72水厂关键机电备件安全库存与以旧换新核销", spareparts.PolishDemoData},
		{"T72农村农污设施巡检出水核验与托管绩效扣款", ruralsewage.PolishDemoData},
		{"T72集团涉水合同法务红线审查用印双签与违约追责", contractlaw.PolishDemoData},
		{"T73河湖采砂许可禁采与涉河岸线洪评管控", riversand.PolishDemoData},
		{"T73雨水调蓄池初雨截流与汛前腾空管控", rainstorage.PolishDemoData},
		{"T73水务职业健康危害监测与PPE管控", occhealth.PolishDemoData},
		{"T73集团固定资产卡片调拨与报废核销", fixedasset.PolishDemoData},
		{"T74热线工单SLA与回访返工管控", hotlineops.PolishDemoData},
		{"T74农村管网防冻爆管与调水保供", ruralpipe.PolishDemoData},
		{"T74BIM孪生竣工模型质检与升版归档", bimtwin.PolishDemoData},
		{"T74获得用水报装勘察验收与三零减免", waterinstall.PolishDemoData},
		{"T75化验室危化试剂与HW49危废转移管控", labwaste.PolishDemoData},
		{"T75供应商履约评分黑名单与索赔核销", supplierperf.PolishDemoData},
		{"T75集团联合调度交接快报与督办销号", shiftdispatch.PolishDemoData},
		{"T75物联终端固件OTA灰度熔断与回滚", iotfirmware.PolishDemoData},
		{"T76AI知识文档审签切片门禁与幻觉纠偏", knowledgebase.PolishDemoData},
		{"T76村级产销差低保减免与优惠电价补贴", ruralmeter.PolishDemoData},
		{"T76水务资产保单脱保锁防超保额与续保", waterinsure.PolishDemoData},
		{"T76承包商资质锁三级教育12分熔断与复工双签", contractorhse.PolishDemoData},
		{"T78反窃水稽查立案违约金追缴与移送执法", watertheft.PolishDemoData},
		{"T78水务全员安全实训持证锁岗与师资课时费", orgtraining.PolishDemoData},
		{"T78实验室CMA盲样考核锁证与方法偏离双签", labaccr.PolishDemoData},
		{"T78在线仪表比对偏差锁数与标液核销解锁", equipcalib.PolishDemoData},
		{"T77二供加压泵房能耗对标与倒流防止器锁停", boosterops.PolishDemoData},
		{"T77排水雨污混错接溯源销号与涉排施工保护", misconnect.PolishDemoData},
		{"T77河湖堤防巡查报险与抢险物料原子调运", leveeops.PolishDemoData},
		{"T77污水厂碳源除磷药剂化验锁批与单耗考核", carbonchem.PolishDemoData},
		{"T79厌氧消化沼气脱硫联锁与CHP热电核销", sludgegas.PolishDemoData},
		{"T79生态电站下泄红线锁机与上网电费核销", hydropower.PolishDemoData},
		{"T79城市供水水平衡测试漏损整改与节水评定", wateraudit.PolishDemoData},
		{"T79水库大坝安全监测红警复测与季度归档", damtelemetry.PolishDemoData},
		{"T80水厂公众开放日容量原子预约与安全双签", citizenopen.PolishDemoData},
		{"T80农村高位水池液位防干烧投氯与洗消复供", ruraltank.PolishDemoData},
		{"T80政务OpenAPI配额原子扣减密钥轮换与熔断解封", openapigov.PolishDemoData},
		{"T80涉水工程投标保证金红线质疑冻结与防重退付", projbid.PolishDemoData},
		{"T81厂站消防设施缺陷锁动火与复检双签解禁", hsefire.PolishDemoData},
		{"T81集团电子签章双人保管原子用印与审计冻结", authseal.PolishDemoData},
		{"T81供水欠费催缴保供禁停锁与缴费复水双签", ciscredit.PolishDemoData},
		{"T81集团特检抢修装备共享借用效期锁借与归还双签", eamlease.PolishDemoData},
		{"T82农村联户水费账单特困减免与财政转移支付", ruralfee.PolishDemoData},
		{"T82水务AI智能体工具白名单高危双签与提示词注入熔断", aiagentops.PolishDemoData},
		{"T82排水检查井清淤泥沙联单与防坠网双签验收", drainsilt.PolishDemoData},
		{"T82集团预算科目刚性锁付追加双签与封账审计", budgetcap.PolishDemoData},
		{"T83流域抗旱死水位锁分档配额核销与应急送水双签", hydrodrought.PolishDemoData},
		{"T83污水厂吨水电耗红牌审计错峰曝气双签与定稿锁", wwtpenergy.PolishDemoData},
		{"T83水厂混凝消毒投加红线锁高浊双签与药耗定稿", supplychem.PolishDemoData},
		{"T83政务数据归档留存期禁删锁司法保全与销毁双签", dataarch.PolishDemoData},
		{"T84水费数电专票防超开红冲双签与税控结账", cisinvoice.PolishDemoData},
		{"T84厂站排污许可总量原子核销超标锁排与复测解锁", envdischarge.PolishDemoData},
		{"T84水厂核心设备质保期锁赔扣款与期满双签解付", eamwarranty.PolishDemoData},
		{"T84水务特权账号限时席位发放越权熔断与解封双签", privgrant.PolishDemoData},
		{"T85入河排污口晴天异常红牌溯源封堵与复测销号", rainoutfall.PolishDemoData},
		{"T85农村水源地围网巡查停取切备与复检复取双签", ruralsource.PolishDemoData},
		{"T85水务PPP可用性付费季度考核红牌停付与财政双签", pppavail.PolishDemoData},
		{"T85AI语音外呼话术双签防扰民配额与投诉熔断", aivoiceops.PolishDemoData},
		{"T86供水管网试压消毒连续双检与并网双签", pipedisinf.PolishDemoData},
		{"T86污水厂MBR膜组TMP锁列CIP通量核验与复运双签", mbrmaint.PolishDemoData},
		{"T86数字灌区用水定额原子核销超流锁闸与节水回购", canalquota.PolishDemoData},
		{"T86政务涉敏数据导出水印门禁原子下载与外泄熔断", dataexport.PolishDemoData},
	} {
		if ctx.Err() != nil {
			return
		}
		if err := p.fn(g); err != nil {
			log.Printf("业务模块[%s]演示校准失败: %v", p.name, err)
		}
	}
	if ctx.Err() != nil {
		return
	}
	handler.StartT47DataKeepalive(g)
	ready.Store(true)
	log.Printf("[startup] 演示校准完成 elapsed=%s", time.Since(started).Round(time.Millisecond))
}
