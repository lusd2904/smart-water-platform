#!/usr/bin/env bash
set -uo pipefail

base_url='http://127.0.0.1:8088'
pass_count=0; warn_count=0; fail_count=0
show_help() {
  cat <<'EOF'
用法：scripts/doctor.sh [--url <基础地址>] [-h|--help]
检查项目配置、Docker Compose 服务状态及核心 HTTP 接口。
默认探测地址：http://127.0.0.1:8088
EOF
}
while [ "$#" -gt 0 ]; do
  case "$1" in
    --url) [ "$#" -ge 2 ] && [ -n "$2" ] || { echo '错误：--url 需要一个非空地址。' >&2; exit 2; }; base_url=$2; shift 2 ;;
    -h|--help) show_help; exit 0 ;;
    *) echo "错误：未知参数：$1" >&2; show_help >&2; exit 2 ;;
  esac
done
base_url=$(printf '%s' "$base_url" | sed 's:/*$::')
[ -n "$base_url" ] || { echo '错误：基础地址不能为空。' >&2; exit 2; }
root=$(cd "$(dirname "$0")/.." && pwd)
report() {
  printf '%s  %s：%s\n' "$1" "$2" "$3"
  case "$1" in PASS) pass_count=$((pass_count+1));; WARN) warn_count=$((warn_count+1));; FAIL) fail_count=$((fail_count+1));; esac
}
env_nonempty() {
  local wanted=$1 line name value quote rest
  [ -f "$root/.env" ] || return 1
  while IFS= read -r line || [ -n "$line" ]; do
    [[ "$line" =~ ^[[:space:]]*(export[[:space:]]+)?([A-Za-z_][A-Za-z0-9_]*)[[:space:]]*=(.*)$ ]] || continue
    name=${BASH_REMATCH[2]}
    [ "$name" = "$wanted" ] || continue
    value=${BASH_REMATCH[3]}
    value=${value#"${value%%[![:space:]]*}"}
    value=${value%"${value##*[![:space:]]}"}
    if [ "${value:0:1}" = '"' ] || [ "${value:0:1}" = "'" ]; then
      quote=${value:0:1}
      rest=${value:1}
      value=${rest%%"$quote"*}
    else
      [[ "$value" == \#* ]] && value=''
      value=${value%% \#*}
    fi
    value=${value%"${value##*[![:space:]]}"}
    [ -n "$value" ] && return 0
  done < "$root/.env"
  return 1
}
json_code_zero() { printf '%s' "$1" | python3 -c 'import json,sys; sys.exit(0 if json.load(sys.stdin).get("code")==0 else 1)' >/dev/null 2>&1; }
json_token() { printf '%s' "$1" | python3 -c 'import json,sys; d=json.load(sys.stdin).get("data") or {}; t=d.get("token", "") if isinstance(d,dict) else ""; sys.stdout.write(t if isinstance(t,str) else "")' 2>/dev/null; }
request() {
  local url=$1 token=$2 response
  response=$(if [ -n "$token" ]; then curl -sS --connect-timeout 3 --max-time 10 -H "Authorization: Bearer $token" -w $'\n%{http_code}' "$url" 2>/dev/null; else curl -sS --connect-timeout 3 --max-time 10 -w $'\n%{http_code}' "$url" 2>/dev/null; fi)
  [ "$?" -eq 0 ] || { http_status=000; http_body=''; return 1; }
  http_status=$(printf '%s\n' "$response" | tail -n1)
  http_body=$(printf '%s\n' "$response" | sed '$d')
}
login_request() {
  local payload response
  payload=$(SW_DOCTOR_USER="$doctor_user" SW_DOCTOR_PASS="$doctor_pass" python3 -c 'import json,os; print(json.dumps({"username":os.environ["SW_DOCTOR_USER"],"password":os.environ["SW_DOCTOR_PASS"]}))' 2>/dev/null) || return 1
  response=$(printf '%s' "$payload" | curl -sS --connect-timeout 3 --max-time 10 -H 'Content-Type: application/json' -X POST --data-binary @- -w $'\n%{http_code}' "$base_url/api/auth/login" 2>/dev/null)
  [ "$?" -eq 0 ] || { http_status=000; http_body=''; return 1; }
  http_status=$(printf '%s\n' "$response" | tail -n1)
  http_body=$(printf '%s\n' "$response" | sed '$d')
}

printf '项目自检：%s\n探测地址：%s\n\n' "$root" "$base_url"
[ -f "$root/.env" ] && report PASS '.env 文件' '已找到' || report FAIL '.env 文件' '未找到项目根目录下的 .env'
for key in MYSQL_ROOT_PASSWORD SW_DB_PASSWORD SW_JWT_SECRET WEB_PORT; do env_nonempty "$key" && report PASS "配置 $key" '已配置非空值' || report FAIL "配置 $key" '未配置或值为空'; done
if command -v docker >/dev/null 2>&1; then
  services=$(cd "$root" && docker compose ps --services --filter status=running 2>/dev/null)
  if [ "$?" -eq 0 ]; then for service in mysql backend web; do printf '%s\n' "$services" | grep -Fxq "$service" && report PASS "Docker 服务 $service" '运行中' || report FAIL "Docker 服务 $service" '未运行'; done; else report WARN 'Docker Compose 状态' '无法读取服务状态'; fi
else report WARN 'Docker Compose 状态' '未安装 Docker，已跳过容器状态检查'; fi
printf '\nHTTP 端到端探活：\n'
if ! command -v curl >/dev/null 2>&1; then report FAIL 'HTTP 探活' '未找到 curl'; else
  request "$base_url/" '' && [ "$http_status" = 200 ] && report PASS '首页 /' 'HTTP 200' || report FAIL '首页 /' "HTTP $http_status"
  if request "$base_url/api/healthz" '' && [ "$http_status" = 200 ] && json_code_zero "$http_body"; then report PASS '健康接口 /api/healthz' 'HTTP 200，code=0'; else report FAIL '健康接口 /api/healthz' "HTTP $http_status，响应异常或 code 非 0"; fi
  doctor_user=${SW_DOCTOR_USER:-admin}; doctor_pass=${SW_DOCTOR_PASS:-Sw@2026}; token=''
  if login_request && [ "$http_status" = 200 ] && json_code_zero "$http_body"; then token=$(json_token "$http_body"); [ -n "$token" ] && report PASS '登录接口 /api/auth/login' 'HTTP 200，code=0，已取得令牌' || report FAIL '登录接口 /api/auth/login' '响应中未包含令牌'; else report FAIL '登录接口 /api/auth/login' "HTTP $http_status，登录失败或响应异常"; fi
  endpoints='/api/dashboard/group
/api/cockpit/overview/ext
/api/supply/overview
/api/drainage/twin/situation
/api/drainage/pumps/overview-ext
/api/ai/vision/overview
/api/biz/work/home
/api/biz/t41-lims/samples
/api/biz/t41-hse/summary
/api/biz/t41-sludge-chem/sludge-manifests
/api/biz/t41-drainage/cctv
/api/biz/t41-hydro/overview
/api/biz/t41-supply/dma-balances
/api/biz/t41-group/projects
/api/biz/t42-cis/accounts
/api/biz/t42-eam/overhauls
/api/biz/t42-field/overview
/api/biz/t42-pipe-gis/profiles
/api/biz/t43-iot/overview
/api/biz/t43-data/quality/runs
/api/biz/t43-ai/overview
/api/biz/t44-hub/summary
/api/biz/t44-assess/deductions
/api/biz/t45-env/overview
/api/biz/t45-carbon/overview
/api/biz/t45-mobile/summary
/api/biz/t45-safety-doc/overview
/api/biz/t48-cis/overview
/api/biz/t48-supply-rural/overview
/api/biz/t48-wwtp/overview
/api/biz/t48-drain-hydro/overview
/api/biz/t48-budget-safety/overview
/api/biz/t48-supply-rural/filter-disinfect
/api/biz/t48-cis/meter-verifies
/api/biz/t48-wwtp/bio-diagnostics
/api/biz/t48-drain-hydro/irrigations
/api/biz/t48-budget-safety/budget-txns
/api/biz/t50-supply-eng/overview
/api/biz/t50-wwtp-deep/overview
/api/biz/t50-eam-scm/overview
/api/biz/t50-ppp-contract/overview
/api/biz/t50-joint-dam/overview
/api/biz/t50-gov-hse-esg/overview
/api/plants?bizType=water_supply
/api/biz/files?bizType=gb5749&bizId=1
/api/biz/t45-mobile/field-targets
/api/open/quality
/api/open/t44/service-stats
/api/cockpit/panorama/business
/api/cockpit/panorama/safety
/api/cockpit/panorama/project
/api/cockpit/panorama/governance
/api/cockpit/sector/supply-deep
/api/cockpit/sector/wwtp-deep
/api/cockpit/sector/drainage-deep
/api/cockpit/sector/hydro-deep
/api/open/t58/sec-clean
/api/biz/iot/dispatch-commands
/api/biz/system/microservices
/api/biz/t60-supply-model/overview
/api/biz/t60-supply-model/dq/overview
/api/biz/t60-cis-fin/overview
/api/biz/t60-drain-mpc/gas
/api/biz/t60-wwtp-mpc/mpc
/api/biz/t60-hydro-model/three-line-runs
/api/biz/t60-hydro-model/water-trades
/api/biz/t60-rural-county/service-areas
/api/biz/t60-treasury/accounts
/api/biz/t60-hazchem/lots
/api/biz/t60-compliance/summary
/api/biz/t60-data-asset/assets
/api/biz/t60-openapi/consumers
/api/biz/t60-ai-ops/models
/api/biz/t61-supply-deep/raw
/api/biz/t61-supply-deep/dma
/api/biz/t61-eam-pro/cbm
/api/biz/t61-eam-pro/bids
/api/biz/t61-site-hse/projects
/api/biz/t61-site-hse/assessments
/api/biz/t61-drain-carbon/lid
/api/biz/t61-drain-carbon/mrv
/api/biz/t61-hydro-gov/four-disorders
/api/biz/t61-hydro-gov/canal-balances
/api/biz/t61-hydro-gov/village-subsidies
/api/biz/t61-citizen/outages
/api/biz/t61-citizen/bills
/api/open/t61/outage-map
/api/biz/t62-group-audit/decisions
/api/biz/t62-group-audit/bids
/api/biz/finance-budget/budgets
/api/biz/supply-plant/plant-logs
/api/biz/t62-pipe-asset/contracts
/api/biz/t62-pipe-asset/acceptances
/api/biz/t62-energy-mgt/pump-plans
/api/biz/t62-energy-mgt/vpp-responses
/api/biz/t62-hr-talent/certificates
/api/biz/t62-hr-talent/shifts
/api/internal/v1/health-mesh
/api/biz/t62-lims-qc/instruments
/api/biz/t62-lims-qc/curves
/api/biz/t62-lims-qc/batches
/api/biz/t63-emergency/incidents
/api/biz/t63-emergency/warehouses
/api/biz/t63-emergency/transfers
/api/biz/t63-key-customer/quotas
/api/biz/t63-key-customer/surcharges
/api/biz/t63-key-customer/saving-certs
/api/biz/t63-fleet/vehicles
/api/biz/t63-fleet/dispatches
/api/biz/t63-fleet/fuel-logs
/api/biz/t63-water-loss/pmz-zones
/api/biz/t63-water-loss/prv-schedules
/api/biz/t63-water-loss/mnf-alerts
/api/biz/t63-scada-ctrl/rules
/api/biz/t63-scada-ctrl/tickets
/api/biz/t63-scada-ctrl/audits
/api/biz/t64-pipeline-ops/excavations
/api/biz/t64-pipeline-ops/pressure-tests
/api/biz/t64-pipeline-ops/gis-intakes
/api/biz/t63-source-protect/zones
/api/biz/t63-source-protect/patrols
/api/biz/t63-source-protect/pollutions
/api/biz/t64-pump-health/profiles
/api/biz/t64-pump-health/vib-samples
/api/biz/t64-pump-health/overhaul-orders
/api/biz/t64-smart-meter/devices
/api/biz/t64-smart-meter/alerts
/api/biz/t64-smart-meter/replace-orders
/api/biz/t64-water-safety/sec-checks
/api/biz/t64-water-safety/hazwaste
/api/biz/t64-water-safety/sentiments
/api/biz/t65-dredge/projects
/api/biz/t65-dredge/dewater-batches
/api/biz/t65-dredge/haul-manifests
/api/biz/t65-reclaim-net/contracts
/api/biz/t65-reclaim-net/quality-logs
/api/biz/t65-reclaim-net/return-events
/api/biz/t65-hydro-gate/gates
/api/biz/t65-hydro-gate/orders
/api/biz/t65-hydro-gate/flow-calcs
/api/biz/t65-esg-carbon/factors
/api/biz/t65-esg-carbon/inventories
/api/biz/t65-esg-carbon/report-locks
/api/biz/t66-algae-eco/stations
/api/biz/t66-algae-eco/bloom-alerts
/api/biz/t66-algae-eco/salvage-tasks
/api/biz/t66-desalination/trains
/api/biz/t66-desalination/ro-logs
/api/biz/t66-desalination/cip-orders
/api/biz/t66-sponge-flood/projects
/api/biz/t66-sponge-flood/runoff-checks
/api/biz/t66-sponge-flood/rectify-plans
/api/biz/t66-cap-finance/instruments
/api/biz/t66-cap-finance/drawdowns
/api/biz/t66-cap-finance/dscr-tests
/api/biz/t67-direct-drink/stations
/api/biz/t67-direct-drink/quality-tests
/api/biz/t67-direct-drink/filter-changes
/api/biz/t67-odor-env/units
/api/biz/t67-odor-env/monitor-logs
/api/biz/t67-odor-env/carbon-replaces
/api/biz/t67-groundwater/wells
/api/biz/t67-groundwater/level-logs
/api/biz/t67-groundwater/extract-quotas
/api/biz/t67-rural-manage/grid-stewards
/api/biz/t67-rural-manage/fee-collects
/api/biz/t67-rural-manage/fund-grants
/api/biz/t68-biosolids/kilns
/api/biz/t68-biosolids/flue-logs
/api/biz/t68-biosolids/ash-batches
/api/biz/t68-smart-valve/assets
/api/biz/t68-smart-valve/hammer-events
/api/biz/t68-smart-valve/work-orders
/api/biz/t68-water-tariff/cost-audits
/api/biz/t68-water-tariff/tariff-plans
/api/biz/t68-water-tariff/subsidy-claims
/api/biz/t68-flood-reservoir/reservoirs
/api/biz/t68-flood-reservoir/pre-releases
/api/biz/t68-flood-reservoir/dispatch-orders
/api/biz/t69-chem-stock/bays
/api/biz/t69-chem-stock/lots
/api/biz/t69-chem-stock/txns
/api/biz/t69-pipe-rehab/projects
/api/biz/t69-pipe-rehab/gas-checks
/api/biz/t69-pipe-rehab/entry-permits
/api/biz/t69-data-privacy/catalogs
/api/biz/t69-data-privacy/share-reqs
/api/biz/t69-data-privacy/tokens
/api/biz/t69-water-public/quality-reports
/api/biz/t69-water-public/outage-notices
/api/biz/t69-water-public/feedbacks
/api/biz/t70-sec-water/tanks
/api/biz/t70-sec-water/wash-orders
/api/biz/t70-sec-water/public-signs
/api/biz/t70-rural-wq/works
/api/biz/t70-rural-wq/samples
/api/biz/t70-rural-wq/restores
/api/biz/t70-env-drill/plans
/api/biz/t70-env-drill/drills
/api/biz/t70-env-drill/defects
/api/biz/t70-proj-settle/projects
/api/biz/t70-proj-settle/changes
/api/biz/t70-proj-settle/settlements
/api/biz/t71-ai-govern/models
/api/biz/t71-ai-govern/evals
/api/biz/t71-ai-govern/rollouts
/api/biz/t71-rd-innov/projects
/api/biz/t71-rd-innov/expenses
/api/biz/t71-rd-innov/patents
/api/biz/t71-data-ops/pipelines
/api/biz/t71-data-ops/runs
/api/biz/t71-data-ops/incidents
/api/biz/t71-ind-sewage/enterprises
/api/biz/t71-ind-sewage/monitors
/api/biz/t71-ind-sewage/bills
/api/biz/t72-meter-verify/meters
/api/biz/t72-meter-verify/orders
/api/biz/t72-meter-verify/adjusts
/api/biz/t72-spare-parts/catalogs
/api/biz/t72-spare-parts/issues
/api/biz/t72-spare-parts/replenish
/api/biz/t72-rural-sewage/sites
/api/biz/t72-rural-sewage/inspects
/api/biz/t72-rural-sewage/deductions
/api/biz/t72-contract-law/drafts
/api/biz/t72-contract-law/reviews
/api/biz/t72-contract-law/seals
/api/biz/t73-river-sand/permits
/api/biz/t73-river-sand/manifests
/api/biz/t73-river-sand/shoreline-projects
/api/biz/t73-rain-storage/tanks
/api/biz/t73-rain-storage/captures
/api/biz/t73-rain-storage/drains
/api/biz/t73-occ-health/posts
/api/biz/t73-occ-health/monitors
/api/biz/t73-occ-health/ppe
/api/biz/t73-fixed-asset/cards
/api/biz/t73-fixed-asset/transfers
/api/biz/t73-fixed-asset/scraps
/api/biz/t74-hotline-ops/tickets
/api/biz/t74-hotline-ops/dispatches
/api/biz/t74-hotline-ops/callbacks
/api/biz/t74-rural-pipe/segments
/api/biz/t74-rural-pipe/checks
/api/biz/t74-rural-pipe/repairs
/api/biz/t74-bim-twin/models
/api/biz/t74-bim-twin/checks
/api/biz/t74-bim-twin/releases
/api/biz/t74-water-install/applications
/api/biz/t74-water-install/surveys
/api/biz/t74-water-install/acceptances
/api/biz/t75-lab-waste/reagents
/api/biz/t75-lab-waste/reagent-txns
/api/biz/t75-lab-waste/drums
/api/biz/t75-supplier-perf/vendors
/api/biz/t75-supplier-perf/evals
/api/biz/t75-supplier-perf/blacklists
/api/biz/t75-shift-dispatch/handovers
/api/biz/t75-shift-dispatch/bulletins
/api/biz/t75-shift-dispatch/directives
/api/biz/t75-iot-firmware/packages
/api/biz/t75-iot-firmware/rollouts
/api/biz/t75-iot-firmware/rollbacks
/api/biz/t76-knowledge-base/docs
/api/biz/t76-knowledge-base/chunks
/api/biz/t76-knowledge-base/corrections
/api/biz/t76-rural-meter/villages
/api/biz/t76-rural-meter/nrw-logs
/api/biz/t76-rural-meter/reliefs
/api/biz/t76-water-insure/policies
/api/biz/t76-water-insure/claims
/api/biz/t76-water-insure/renewals
/api/biz/t76-contractor-hse/contractors
/api/biz/t76-contractor-hse/trainings
/api/biz/t76-contractor-hse/violations
/api/biz/t78-water-theft/cases
/api/biz/t78-water-theft/assessments
/api/biz/t78-water-theft/recoveries
/api/biz/t78-org-training/courses
/api/biz/t78-org-training/certs
/api/biz/t78-org-training/fees
/api/biz/t78-lab-accr/scopes
/api/biz/t78-lab-accr/blind-tests
/api/biz/t78-lab-accr/deviations
/api/biz/t78-equip-calib/meters
/api/biz/t78-equip-calib/solutions
/api/biz/t78-equip-calib/compares
/api/biz/t77-booster-ops/rooms
/api/biz/t77-booster-ops/energy-logs
/api/biz/t77-booster-ops/backflow-tests
/api/biz/t77-misconnect/points
/api/biz/t77-misconnect/rectifies
/api/biz/t77-misconnect/protections
/api/biz/t77-levee-ops/sections
/api/biz/t77-levee-ops/patrols
/api/biz/t77-levee-ops/materials
/api/biz/t77-carbon-chem/batches
/api/biz/t77-carbon-chem/dosages
/api/biz/t77-carbon-chem/audits
/api/biz/t79-sludge-gas/digesters
/api/biz/t79-sludge-gas/gas-checks
/api/biz/t79-sludge-gas/chp-runs
/api/biz/t79-hydro-power/units
/api/biz/t79-hydro-power/eco-checks
/api/biz/t79-hydro-power/generations
/api/biz/t79-water-audit/plans
/api/biz/t79-water-audit/balances
/api/biz/t79-water-audit/leaks
/api/biz/t79-dam-telemetry/sensors
/api/biz/t79-dam-telemetry/readings
/api/biz/t79-dam-telemetry/alarms
/api/biz/t80-citizen-open/sessions
/api/biz/t80-citizen-open/bookings
/api/biz/t80-citizen-open/signoffs
/api/biz/t80-rural-tank/tanks
/api/biz/t80-rural-tank/chlor-logs
/api/biz/t80-rural-tank/cleanings
/api/biz/t80-open-api/apps
/api/biz/t80-open-api/quotas
/api/biz/t80-open-api/breaches
/api/biz/t80-proj-bid/tenders
/api/biz/t80-proj-bid/bonds
/api/biz/t80-proj-bid/protests
/api/biz/t81-hse-fire/zones
/api/biz/t81-hse-fire/checks
/api/biz/t81-hse-fire/hotworks
/api/biz/t81-auth-seal/seals
/api/biz/t81-auth-seal/grants
/api/biz/t81-auth-seal/freezes
/api/biz/t81-cis-credit/accounts
/api/biz/t81-cis-credit/notices
/api/biz/t81-cis-credit/shutoffs
/api/biz/t81-eam-lease/gears
/api/biz/t81-eam-lease/loans
/api/biz/t81-eam-lease/returns
/api/biz/t82-rural-fee/clusters
/api/biz/t82-rural-fee/bills
/api/biz/t82-rural-fee/exempts
/api/biz/t82-ai-agent/profiles
/api/biz/t82-ai-agent/tool-grants
/api/biz/t82-ai-agent/incidents
/api/biz/t82-drain-silt/manholes
/api/biz/t82-drain-silt/inspects
/api/biz/t82-drain-silt/manifests
/api/biz/t82-budget-cap/lines
/api/biz/t82-budget-cap/spends
/api/biz/t82-budget-cap/locks
/api/biz/t83-hydro-drought/sources
/api/biz/t83-hydro-drought/allocs
/api/biz/t83-hydro-drought/tankers
/api/biz/t83-wwtp-energy/units
/api/biz/t83-wwtp-energy/logs
/api/biz/t83-wwtp-energy/locks
/api/biz/t83-supply-chem/lines
/api/biz/t83-supply-chem/logs
/api/biz/t83-supply-chem/month-locks
/api/biz/t83-data-arch/batches
/api/biz/t83-data-arch/holds
/api/biz/t83-data-arch/certs
/api/biz/t84-cis-invoice/bills
/api/biz/t84-cis-invoice/invoices
/api/biz/t84-cis-invoice/tax-closes
/api/biz/t84-env-discharge/quotas
/api/biz/t84-env-discharge/samples
/api/biz/t84-env-discharge/rectifies
/api/biz/t84-eam-warranty/contracts
/api/biz/t84-eam-warranty/defects
/api/biz/t84-eam-warranty/deductions
/api/biz/t84-priv-grant/roles
/api/biz/t84-priv-grant/grants
/api/biz/t84-priv-grant/alerts
/api/biz/t85-rain-outfall/outfalls
/api/biz/t85-rain-outfall/patrols
/api/biz/t85-rain-outfall/blocks
/api/biz/t85-rural-source/sources
/api/biz/t85-rural-source/patrols
/api/biz/t85-rural-source/switches
/api/biz/t85-ppp-avail/projects
/api/biz/t85-ppp-avail/evals
/api/biz/t85-ppp-avail/payments
/api/biz/t85-ai-voice/scripts
/api/biz/t85-ai-voice/tasks
/api/biz/t85-ai-voice/complaints
/api/biz/t86-pipe-disinf/sections
/api/biz/t86-pipe-disinf/tests
/api/biz/t86-pipe-disinf/samples
/api/biz/t86-mbr-maint/trains
/api/biz/t86-mbr-maint/logs
/api/biz/t86-mbr-maint/cips
/api/biz/t86-canal-quota/quotas
/api/biz/t86-canal-quota/releases
/api/biz/t86-canal-quota/rebates
/api/biz/t86-data-export/datasets
/api/biz/t86-data-export/orders
/api/biz/t86-data-export/incidents'
  while IFS= read -r endpoint; do
    [ -n "$token" ] || { report WARN "$endpoint" '未取得令牌，已跳过探测'; continue; }
    if request "$base_url$endpoint" "$token"; then
      if [ "$http_status" = 200 ] && json_code_zero "$http_body"; then report PASS "$endpoint" 'HTTP 200，code=0'; elif [ "$http_status" = 404 ] || [ "$http_status" = 501 ]; then report WARN "$endpoint" "HTTP $http_status，接口可能未部署或未配置"; elif [ "$http_status" = 200 ]; then report WARN "$endpoint" 'HTTP 200，但响应 code 非 0 或 JSON 无效'; else report FAIL "$endpoint" "HTTP $http_status"; fi
    else report FAIL "$endpoint" '连接失败或请求超时'; fi
  done <<< "$endpoints"
fi
printf '\n汇总：PASS %d，WARN %d，FAIL %d\n' "$pass_count" "$warn_count" "$fail_count"
[ "$fail_count" -eq 0 ]
