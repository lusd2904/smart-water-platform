package micro

import "testing"

func TestAllServicesHaveUniqueIDsPortsAndPrefixes(t *testing.T) {
	services := AllServices()
	if len(services) != 13 {
		t.Fatalf("service count = %d, want 13", len(services))
	}
	ids := make(map[ServiceID]bool)
	ports := make(map[int]bool)
	prefixes := make(map[string]ServiceID)
	for _, spec := range services {
		if spec.Name == "" || spec.Domain == "" || spec.Description == "" || spec.DefaultPort < 1 || spec.TechStack == "" || spec.HealthPath == "" || spec.ReadyPath == "" || len(spec.MenuGroups) == 0 {
			t.Fatalf("service metadata incomplete: %+v", spec)
		}
		if ids[spec.ID] {
			t.Fatalf("duplicate service id %q", spec.ID)
		}
		ids[spec.ID] = true
		if ports[spec.DefaultPort] {
			t.Fatalf("duplicate port %d", spec.DefaultPort)
		}
		ports[spec.DefaultPort] = true
		for _, prefix := range spec.Prefixes {
			if owner, ok := prefixes[prefix]; ok {
				t.Fatalf("prefix %q owned by both %q and %q", prefix, owner, spec.ID)
			}
			prefixes[prefix] = spec.ID
		}
	}
}

func TestRouteOwnershipUsesPathBoundaryAndLongestPrefix(t *testing.T) {
	if got := RouteOwnership("/api/supply/overview").ID; got != ServiceSupply {
		t.Fatalf("supply route owner = %q", got)
	}
	if got := RouteOwnership("/api/supplyx/overview").ID; got == ServiceSupply {
		t.Fatal("supplyx must not match supply")
	}
	if got := RouteOwnership("/api/open/public").ID; got != ServiceAIPublic {
		t.Fatalf("open route owner = %q", got)
	}
	if got := RouteOwnership("/internal/v1/devices").ID; got != ServiceIOTPlatform {
		t.Fatalf("iot route owner = %q", got)
	}
	cases := []struct {
		path string
		want ServiceID
	}{
		{"/api/biz/system/microservices", ServiceAuthWork},
		{"/api/biz/t60-supply-model/runs", ServiceSupply},
		{"/api/biz/t60-cis-fin/einvoices", ServiceCIS},
		{"/api/biz/t60-wwtp-mpc/mpc", ServiceWWTP},
		{"/api/biz/t60-drain-mpc/gas", ServiceDrainage},
		{"/api/biz/t60-hydro-model/three-line-runs", ServiceHydro},
		{"/api/biz/t60-rural-county/service-areas", ServiceRural},
		{"/api/biz/t60-hazchem/chemicals", ServiceHSEEnv},
		{"/api/biz/t60-treasury/accounts", ServiceFinanceProj},
		{"/api/biz/t60-data-asset/assets", ServiceDataPlatform},
		{"/api/biz/t60-ai-ops/models", ServiceAIPublic},
		{"/api/biz/t61-supply-deep/sources", ServiceSupply},
		{"/api/biz/t61-drain-carbon/lid", ServiceDrainage},
		{"/api/biz/t61-hydro-gov/patrols", ServiceHydro},
		{"/api/biz/t61-eam-pro/cbm", ServiceEAMSCM},
		{"/api/biz/t61-site-hse/danger", ServiceHSEEnv},
		{"/api/biz/t61-citizen/bills", ServiceAIPublic},
		{"/api/biz/iot/dispatch-commands", ServiceIOTPlatform},
		{"/api/biz/finance-budget/budgets", ServiceFinanceProj},
		{"/api/biz/safety-tickets/two-tickets", ServiceHSEEnv},
		{"/api/biz/drainage-maint/desilting", ServiceDrainage},
		{"/api/biz/hydro-eco/eco-flows", ServiceHydro},
		{"/api/biz/supply-plant/plant-logs", ServiceSupply},
		{"/api/biz/rural-station/rural-stations", ServiceRural},
		{"/api/biz/gov-report/gov-packages", ServiceDataPlatform},
		{"/api/biz/hse-lec/risk-points", ServiceHSEEnv},
		{"/api/biz/esg-carbon/carbon-assets", ServiceDataPlatform},
		{"/api/biz/t62-group-audit/overview", ServiceAuthWork},
		{"/api/biz/t62-energy-mgt/overview", ServiceSupply},
		{"/api/biz/t62-hr-talent/overview", ServiceAuthWork},
		{"/api/biz/t62-lims-qc/overview", ServiceWWTP},
		{"/api/biz/t62-pipe-asset/overview", ServiceDrainage},
		{"/api/internal/v1/health", ServiceAuthWork},
	}
	for _, tc := range cases {
		if got := RouteOwnership(tc.path).ID; got != tc.want {
			t.Fatalf("route %s owner = %q, want %q", tc.path, got, tc.want)
		}
	}
	if got := RouteOwnership("/internal/v1/devices").ID; got != ServiceIOTPlatform {
		t.Fatalf("内部物联网接口归属 = %q", got)
	}
	if pathBoundaryMatch("/api/internal/v10/devices", "/api/internal/v1") {
		t.Fatal("内部 API 前缀必须按路径边界匹配")
	}
}

func TestLoadTargetsFromEnv(t *testing.T) {
	env := map[string]string{"SW_GATEWAY_DEFAULT_TARGET": "http://backend:8080/", "SW_GW_SVC_SUPPLY": "http://svc-supply:18102/", "SW_GW_SVC_IOT_PLATFORM": "http://iot:8081"}
	got := LoadTargetsFromEnv(env)
	if got[ServiceWWTP] != "http://backend:8080" {
		t.Fatalf("default target = %q", got[ServiceWWTP])
	}
	if got[ServiceSupply] != "http://svc-supply:18102" {
		t.Fatalf("supply target = %q", got[ServiceSupply])
	}
	if got[ServiceIOTPlatform] != "http://iot:8081" {
		t.Fatalf("iot target = %q", got[ServiceIOTPlatform])
	}
}
