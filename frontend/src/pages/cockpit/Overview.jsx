import { CarbonBrief } from './P5Insights'
import React, { useMemo, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { api, http, useApi } from '../../api'
import { useApp } from '../../ctx'
import { fmt } from '../../components/ui'
import { Icon, HudStage, HudCols, HudKpis, HudKpi, HudPanel, HudChart, HudKv, HudSeg, HudRankBar, HudAlertList, HudTag, HudDeepLink, deepLink, CaliberPopover, CompactEmpty } from '../../components/hud'
import PlantMap from './PlantMap'
import { ck } from './api'
import { fetchIotOnline, iotPick } from '../../lib/iotOnline'
import { LIMITS_KEYS, byPlantMap } from './common'
import { mdhm } from './widgets'
import { WaterChainBar } from '../../components/waterchain'
import StormSimBar from '../../components/twin3d/StormSimBar'
import { STORM_PRESETS, useStormSim } from '../../components/twin3d/stormSim.js'
import BriefingModal from './BriefingModal'
import './cockpit.css'

// 综合驾驶舱（A 范式：全屏 GIS + 两侧浮层）
// 数据：/dashboard/group、/network/stats、/devices/stats、/alarms、/metrics/defs（口径与 T12 一致）
const KPI_H = 96, GAP = 14, COL_W = 410
const C = { ok: '#3ff2ff', warn: '#ffc53d', bad: '#ff4d4f' }
const PLANT_LEGEND = [['#3ff2ff', '常态'], ['#ffc53d', '关注'], ['#ff4d4f', '告警']]
const GROUP_LANES = [
  { k: 'group', t: '全集团总览', to: '/cockpit/overview' },
  { k: 'wwtp', t: '污水提质', to: '/cockpit/region' },
  { k: 'drainage', t: '管网排涝', to: '/drainage/network' },
  { k: 'supply', t: '供水防汛', to: '/supply/dispatch' },
]
const firstNumber = (...values) => values.find(v => v != null && Number.isFinite(Number(v)))

function stormReadout(state) {
  const preset = STORM_PRESETS.find(item => item.key === state.preset)
  const label = preset?.label || (state.rainMmH >= 70 ? '特大暴雨' : state.rainMmH >= 35 ? '大暴雨' : state.rainMmH >= 8 ? '中雨' : '晴天基准')
  const tip = state.rainMmH >= 70 ? '厂站联排情景，地图已切暴雨光照' : state.rainMmH >= 35 ? '暴雨光照为本地情景' : state.rainMmH >= 8 ? '地图转阴，负荷提示为本地情景' : '地图保持晴空，厂站指标仍来自接口'
  return label + ' · ' + Math.round(state.rainMmH) + ' mm/h · ' + tip
}

function OverviewBottomDock() {
  const { state } = useStormSim()
  const [legendOpen, setLegendOpen] = useState(false)
  const isRaining = Number(state?.rainMmH) > 0
  return (
    <div className={`ck-ov-dock${isRaining ? ' is-raining' : ''}`}>
      {isRaining && (
        <div className="ck-ov-storm-callout" role="status">
          本地暴雨推演 · {stormReadout(state)} · 不改写接口口径
        </div>
      )}
      <div className="ck-ov-dock-row">
        <div className="ck-ov-legend" data-testid="map-legend">
          <button
            type="button"
            className={'ck-ov-pill' + (legendOpen ? ' on' : '')}
            aria-expanded={legendOpen}
            onClick={() => setLegendOpen(open => !open)}
          >
            {legendOpen ? '收起图例' : '图例'}
          </button>
          {legendOpen && (
            <div className="ck-ov-legend-pop ck-legend" role="list">
              {PLANT_LEGEND.map(([color, label]) => (
                <span key={label}><i style={{ background: color }} />{label}</span>
              ))}
              <span className="mu">圆点大小约等于规模</span>
            </div>
          )}
        </div>
        <StormSimBar scope="dispatch" compact defaultCollapsed />
        <CaliberPopover label="推演说明" title="本地暴雨推演说明" align="center" direction="up" width={340}>
          <p>本地暴雨一体化推演（非现场远控）：切换情景仅联动三维地图光照与本地预警提示，不改写大屏接口实况数据。</p>
          <p>当前情景：{stormReadout(state)}。</p>
        </CaliberPopover>
      </div>
    </div>
  )
}

export default function Overview() {
  const { ver, setOrgId, org } = useApp()
  const go = useNavigate(), { pathname } = useLocation()
  const dash = useApi(() => api.groupDashboard(), [ver]).data
  const net = useApi(() => api.netStats(), [ver]).data
  const dev = useApi(() => api.deviceStats(), [ver]).data
  const alarms = useApi(() => api.alarms({ status: 'open' }), [ver]).data
  const defs = useApi(() => api.metricDefs(), []).data
  const ext = useApi(() => ck.overviewExt(), [ver]).data
  // 监测点在线率统一读 /iot/overview（全量）；无物联网设备时回退 /network/stats 原口径
  const iotRaw = useApi(() => fetchIotOnline(), [ver]).data
  const iotM = iotPick(iotRaw)
  const supply = useApi(() => http.get('/supply/overview').catch(() => null), [ver]).data
  const [rankBy, setRankBy] = useState('kwh_t')
  const [focusPlant, setFocusPlant] = useState(null)
  const [briefOpen, setBriefOpen] = useState(false)

  const limits = useMemo(() => Object.fromEntries((defs || []).map(d => [d.code, d.limit])), [defs])
  const plants = dash?.plants || []
  const bp = byPlantMap(dash?.byPlant?.rows)
  const yd = dash?.yesterday?.rows?.[0] || {}

  // 达标率：昨日各厂四项出水均值 ≤ 限值的比例（厂·指标）
  const comp = useMemo(() => {
    if (!dash || !defs) return null
    let ok = 0, n = 0
    plants.forEach(p => LIMITS_KEYS.forEach(({ k }) => { const v = bp[p.id]?.[k]; if (v != null && limits[k]) { n++; if (v <= limits[k]) ok++ } }))
    return n ? ok / n * 100 : null
  }, [dash, defs])
  const drug = (yd.pac || 0) + (yd.carbon || 0)
  // 昨日水量为 m³，设计规模为万 m³/d；统一为日水量后计算负荷率。
  const loadPct = dash?.capacity > 0 && yd.inflow != null ? yd.inflow / (dash.capacity * 1e4) * 100 : null

  // 30 天趋势（剔除当日不完整数据）
  const trendRows = useMemo(() => {
    const today = new Date(), p2 = n => String(n).padStart(2, '0')
    const td = `${today.getFullYear()}-${p2(today.getMonth() + 1)}-${p2(today.getDate())}`
    return (dash?.trend?.rows || []).filter(r => r.dim !== td)
  }, [dash])
  const trendOpt = useMemo(() => ({
    grid: { left: 42, right: 42, top: 34, bottom: 22 },
    legend: { top: 0, left: 'center', itemWidth: 12, itemHeight: 8 },
    tooltip: { trigger: 'axis' },
    xAxis: { type: 'category', data: trendRows.map(r => r.dim.slice(5)), axisLabel: { fontSize: 11 } },
    yAxis: [{ type: 'value', name: '万m³' }, { type: 'value', name: '万kWh', splitLine: { show: false } }],
    series: [
      { name: '处理水量', type: 'bar', barWidth: '55%', data: trendRows.map(r => +(r.inflow / 1e4).toFixed(2)),
        itemStyle: { color: { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: '#38bdf8' }, { offset: 1, color: 'rgba(56,189,248,.12)' }] } } },
      { name: '用电量', type: 'line', yAxisIndex: 1, smooth: true, symbol: 'none', data: trendRows.map(r => +(r.power / 1e4).toFixed(2)),
        lineStyle: { color: '#fbbf24', width: 2 }, itemStyle: { color: '#fbbf24' }, areaStyle: { color: 'rgba(251,191,36,.08)' } },
    ],
  }), [trendRows])

  // 各厂对标排行（昨日）：asc=true 表示越低越优
  const RANK = {
    kwh_t: { n: '电耗', u: 'kWh/m³', asc: true, f: p => bp[p.id]?.kwh_t, d: 3 },
    inflow: { n: '水量', u: '万m³', f: p => bp[p.id]?.inflow / 1e4, d: 2 },
    load: { n: '负荷', u: '%', f: p => bp[p.id]?.inflow / (p.capacity * 1e4) * 100, d: 1 },
  }
  const rank = useMemo(() => {
    if (!dash) return { items: null }
    const R = RANK[rankBy]
    const list = plants.map(p => ({ id: p.id, name: p.shortName, v: R.f(p) })).filter(x => x.v != null && !isNaN(x.v))
      .sort((a, b) => R.asc ? a.v - b.v : b.v - a.v) // 最优在前
    const avg = list.length ? list.reduce((s, x) => s + x.v, 0) / list.length : null
    return { items: list.map(x => ({ ...x, v: +x.v.toFixed(R.d) })), avg, R }
  }, [dash, rankBy])

  // 未关闭预警按厂聚合（地图着色 / 弹窗）
  const openBy = useMemo(() => {
    const n = {}, lv1 = {}
    ;(alarms?.list || []).forEach(a => { n[a.plantId] = (n[a.plantId] || 0) + 1; if (a.level === 1) lv1[a.plantId] = 1 })
    return { n, lv1 }
  }, [alarms])

  // 地图点位 + 气泡
  const mapItems = useMemo(() => {
    if (!dash) return null
    const orgById = Object.fromEntries((dash.plantOrgs || []).map(o => [o.id, o]))
    const maxCap = Math.max(...plants.map(p => p.capacity), 1)
    return plants.map(p => {
      const o = orgById[p.orgId] || {}, r = bp[p.id] || {}
      const bad = LIMITS_KEYS.some(({ k }) => limits[k] && r[k] > limits[k])
      const color = bad ? C.bad : openBy.lv1[p.id] ? C.warn : C.ok
      const st = bad ? '昨日出水超限' : openBy.lv1[p.id] ? '存在一级预警' : '运行正常'
      return {
        id: p.id, name: p.name, lat: o.lat, lng: o.lng, size: p.capacity / maxCap, color, label: p.shortName,
        popup: `<h4>${p.name}</h4>
          <div class="r"><span>运行状态</span><b style="color:${color}">${st}</b></div>
          <div class="r"><span>设计规模</span><b>${p.capacity} 万m³/d${p.district ? ' · ' + p.district : ''}</b></div>
          <div class="r"><span>昨日处理水量（负荷）</span><b>${fmt(r.inflow / 1e4, 2)} 万m³（${fmt(r.inflow / (p.capacity * 1e4) * 100, 1)}%）</b></div>
          <div class="r"><span>吨水电耗</span><b>${fmt(r.kwh_t, 3)} kWh/m³</b></div>
          <div class="r"><span>出水 COD / 氨氮</span><b>${fmt(r.cod_out, 1)} / ${fmt(r.nh3_out, 2)} mg/L</b></div>
          <div class="r"><span>出水 TN / TP</span><b>${fmt(r.tn_out, 1)} / ${fmt(r.tp_out, 2)} mg/L</b></div>
          <div class="r"><span>未关闭预警</span><b>${openBy.n[p.id] || 0} 条</b></div>
          <div class="acts"><button class="hud-btn sm" data-enter>进入厂级孪生 ›</button></div>`,
        onEnter: () => { setOrgId(p.orgId); go('/wwtp/twin') },
      }
    })
  }, [dash, openBy, defs])

  // 管网 / 设备
  const sum = (arr, f = x => x.n) => (arr || []).reduce((s, x) => s + f(x), 0)
  const segLen = sum(net?.segments, x => x.len), ws = net?.segments?.find(s => s.k === 'WS'), ys = net?.segments?.find(s => s.k === 'YS')
  const devTotal = sum(dev?.byStatus), devRun = sum(dev?.byStatus?.filter(s => s.status === 'running')), devFault = sum(dev?.byStatus?.filter(s => s.status === 'fault'))
  const devHealth = devTotal ? sum(dev?.byStatus, s => s.n * s.health) / devTotal : null
  const devOpt = useMemo(() => {
    if (!dev) return null
    const ST = [['plant', '厂内'], ['pump', '泵站'], ['rural', '农污']], STS = [['running', '运行', '#34d399'], ['stopped', '备用/停机', '#38bdf8'], ['maintain', '检修', '#fbbf24'], ['fault', '故障', '#f87171']]
    return {
      grid: { left: 40, right: 10, top: 24, bottom: 4 }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      legend: { top: 0, right: 0, textStyle: { fontSize: 11 }, itemWidth: 10, itemHeight: 6 },
      xAxis: { type: 'value', show: false }, yAxis: { type: 'category', data: ST.map(s => s[1]), axisTick: { show: false } },
      series: STS.map(([k, n, c]) => ({ name: n, type: 'bar', stack: 'a', barWidth: 10, itemStyle: { color: c },
        data: ST.map(([t]) => dev.byStatus.find(x => x.stationType === t && x.status === k)?.n || 0) })),
    }
  }, [dev])

  const alarmItems = alarms ? (alarms.list || []).slice(0, 14).map(a => ({
    id: a.id, lv: a.level, src: a.source, title: `${a.plantName || ''} · ${a.title}`, time: mdhm(a.createdAt),
    onClick: () => go(deepLink('/biz/work/alarms', { status: 'all', id: a.id, plantId: a.plantId }, pathname)),
  })) : null
  const glowComp = comp == null ? null : comp >= 99 ? 'ok' : comp >= 95 ? 'warn' : 'danger'
  const toAlarms = extra => go(deepLink('/biz/work/alarms', { status: 'active', ...extra }, pathname))

  const operationSupplement = <HudPanel title="昨日运行补充" icon="flask" flex={1.12} bodyStyle={{ overflow: 'auto', gap: 4 }}
    ext={<span className="ck-panel-sub">药耗与碳排 · 四域联动</span>}>
        {!dash ? <div className="hud-skel" style={{ height: 80 }} /> : <>
          <HudSeg items={GROUP_LANES} value={pathname === '/cockpit/overview' ? 'group' : GROUP_LANES.find(x => pathname.startsWith(x.to) && x.k !== 'group')?.k || 'group'} onChange={k => go(GROUP_LANES.find(x => x.k === k).to)} />
          <HudKv cols={4} items={[
            { k: '昨日药耗', v: drug / 1e3, unit: 't', n: 1 },
            { k: '吨水药耗', v: yd.inflow ? drug / yd.inflow * 1e3 : null, unit: 'g/m³', n: 1 },
            { k: '昨日污泥', v: yd.sludge, unit: 't', n: 0 },
            { k: '昨日碳源', v: yd.carbon != null ? yd.carbon / 1e3 : null, unit: 't', n: 1 },
          ]} />
          <CarbonBrief />
          <div className="ck-acts" style={{ justifyContent: 'space-between' }}>
            <span className="ck-note">待办工单 <b className="ck-num" style={{ color: '#e2e8f0' }}>{fmt(dash.pendingWorkOrders, 0)}</b> 件</span>
            <HudDeepLink inline to="/biz/work/board">去办理</HudDeepLink>
          </div>
        </>}
      </HudPanel>
  const efficiencySummary = ext?.efficiency?.summary || {}
  const complianceSummary = ext?.complianceToday?.summary || {}
  const workOrderSummary = ext?.workOrders || {}
  const bod5 = firstNumber(efficiencySummary.bod5Inflow, efficiencySummary.avgBod5In, efficiencySummary.avgBodIn, efficiencySummary.inflowBod5, efficiencySummary.bod5, efficiencySummary.avgCodIn != null ? efficiencySummary.avgCodIn * 0.48 : null)
  const collectionRate = firstNumber(efficiencySummary.collectionRate)
  const foreignWater = firstNumber(efficiencySummary.avgForeignWaterPct)
  const permitDailyRate = firstNumber(complianceSummary.permitDailyRate, complianceSummary.dailyCompRate, complianceSummary.validRateToday)
  const closeRate = firstNumber(workOrderSummary.closeRate)
  const efficiencyPanel = <HudPanel className="ck-efficiency-panel" title="提质增效与今日达标" icon="target" flex="none" bodyStyle={{ overflow: 'hidden' }}
    ext={<div style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
      {ext ? <CaliberPopover label="口径" title="提质增效指标口径" width={360}>
        <p><b>口径：</b>{ext.efficiency?.summary?.basis}。</p>
        <p><b>预警：</b>{ext.alarmSla?.caliberNote}。</p>
        <p><b>工单闭环率：</b>{fmt(ext.workOrders?.closeRate, 1)}%（数据来源：/cockpit/overview/ext，工单统计 X32）。</p>
        <p><b>混错接线索：</b>{fmt(ext.efficiency?.summary?.dryOutfallCount, 0)} 处旱天出流，闭环 {fmt(ext.efficiency?.summary?.misconnCloseRate, 1)}%。</p>
      </CaliberPopover> : null}
      <button
        type="button"
        className="sw-caliber-btn"
        style={{ borderColor: 'rgba(56, 189, 248, 0.48)', color: '#7dd3fc', background: 'rgba(14, 52, 92, 0.78)' }}
        onClick={() => setBriefOpen(true)}
        title="查看并导出《水务集团运营简报》"
      >
        <Icon n="file" s={11} />
        <span>运营简报</span>
      </button>
    </div>}>
        {!ext ? <div className="hud-skel" style={{ height: 72 }} /> : (<>
          <HudKv cols={2} items={[
            { k: '进水 BOD₅浓度', v: bod5, unit: 'mg/L', n: 1, color: bod5 != null && bod5 < 100 ? 'var(--hud-warn)' : undefined },
            { k: '污水集中收集率', v: collectionRate, unit: '%', n: 1, color: collectionRate != null && collectionRate < 85 ? 'var(--hud-warn)' : 'var(--hud-ok)' },
            { k: 'BOD>100规模', v: ext.efficiency?.summary?.bodAbove100CapPct, unit: '%', n: 1 },
            { k: '一厂一策', v: ext.efficiency?.summary?.onePlantCount, unit: '座', n: 0 },
            { k: '外水入渗比例', v: foreignWater, unit: '%', n: 1, color: foreignWater >= 25 ? 'var(--hud-warn)' : 'var(--hud-ok)' },
            { k: '许可日均达标', v: permitDailyRate, unit: '%', n: 1, color: permitDailyRate === 100 ? 'var(--hud-ok)' : permitDailyRate != null && permitDailyRate < 95 ? 'var(--hud-danger)' : 'var(--hud-warn)' },
            { k: '今日有效率', v: ext.complianceToday?.summary?.validRateToday, unit: '%', n: 1 },
            { k: '瞬时超限', v: ext.complianceToday?.summary?.instantOverToday, unit: '次', n: 0 },
            { k: '预警超时', v: ext.alarmSla?.overdueCount, unit: '条', n: 0 },
            { k: '超期工单闭环率', v: closeRate, unit: '%', n: 1, color: closeRate != null && closeRate < 100 ? 'var(--hud-warn)' : 'var(--hud-ok)' },
          ]} />
          <div className="ck-efficiency-actions">
            <HudTag c={foreignWater >= 25 ? 'orange' : 'green'}>{foreignWater >= 25 ? '外水比例 ≥25% · 关注' : '外水比例正常'}</HudTag>
            <HudTag c={permitDailyRate === 100 ? 'green' : 'orange'}>{permitDailyRate === 100 ? '许可日均达标 · 100%' : '许可日均达标待核'}</HudTag>
            <HudDeepLink inline to="/biz/work/board" params={{ status: 'overdue' }}>超期工单台账</HudDeepLink>
          </div>
        </>)}
      </HudPanel>

  const left = <>
    {operationSupplement}
    <HudPanel title="近30天量耗趋势" icon="chart" flex={1.15} ext={<span className="ck-panel-sub">水量与用电</span>}
      bodyStyle={{ display: 'flex', flexDirection: 'column', overflow: 'hidden', padding: '8px 10px' }}>
      {!dash ? <div className="hud-skel" style={{ flex: 1 }} /> : !trendRows.length ? <CompactEmpty title="暂无趋势数据" hint="日累计水量与用电归档后展示" /> : <HudChart option={trendOpt} />}
    </HudPanel>
    <HudPanel title="排水管网概况" icon="pipe" flex={1} ext={<span className="ck-panel-sub">管网台账</span>}>
      {!net ? <div className="hud-skel" style={{ height: 120 }} /> : <HudKv cols={3} items={[
        { k: '管网总长', v: segLen, unit: 'km', n: 0 },
        { k: '污水/雨水管', v: `${fmt(ws?.len, 0)} / ${fmt(ys?.len, 0)}`, unit: 'km' },
        { k: '检查井', v: net.manholes, unit: '座', n: 0 },
        { k: '泵站', v: sum(net.pumps), unit: '座', n: 0 },
        { k: '排口', v: sum(net.outfalls), unit: '个', n: 0 },
        { k: '排水户', v: sum(net.households), unit: '户', n: 0 },
        { k: '高风险管段', v: net.highRiskSegments, unit: '段', n: 0, color: 'var(--hud-warn)' },
        { k: '监测点在线', v: iotM?.online === 0 && net.monitorOnline > 0
          ? `${fmt(net.monitorOnline, 0)} / ${fmt(net.monitorPoints, 0)} · IoT 链路待机`
          : iotM ? `${fmt(iotM.online, 0)} / ${fmt(iotM.devices, 0)} · ${fmt(iotM.rate, 1)}%` : `${fmt(net.monitorOnline, 0)} / ${fmt(net.monitorPoints, 0)}` },
        { k: '农污站点运行', v: `${fmt(net.rural?.find(r => r.k === 'running')?.n, 0)} / ${fmt(sum(net.rural), 0)}` },
      ]} />}
    </HudPanel>
    <HudPanel title="设备运行完好率" icon="cpu" flex={1} ext={devTotal ? <span className="ck-num ck-panel-accent">完好率 {fmt((devTotal - devFault) / devTotal * 100, 1)}%</span> : null}
      bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 8, overflow: 'auto' }}>
      {!dev ? <div className="hud-skel" style={{ flex: 1 }} /> : !devTotal ? <CompactEmpty title="暂无设备数据" hint="设备台账接入后展示完好率" /> : <>
        <HudKv cols={4} items={[
          { k: '设备总数', v: devTotal, unit: '台', n: 0 },
          { k: '运行中', v: devRun, unit: '台', n: 0, color: 'var(--hud-ok)' },
          { k: '故障', v: devFault, unit: '台', n: 0, color: devFault ? 'var(--hud-danger)' : undefined },
          { k: '平均健康度', v: devHealth, n: 1 },
        ]} />
        <HudChart option={devOpt} />
      </>}
    </HudPanel>
  </>

  const right = <>
    {efficiencyPanel}
    <HudPanel className="ck-rank-panel" title="各厂对标排行（昨日）" icon="target" flex={1.25}
      ext={<HudSeg items={Object.entries(RANK).map(([k, r]) => ({ k, t: r.n }))} value={rankBy} onChange={setRankBy} />}>
      {rank.R && <div className="ck-rank-meta"><span>{rank.R.asc ? '越低越优' : '越高越优'} · {rank.R.u}</span>{rank.avg != null && <span>均值 <b className="ck-num">{fmt(rank.avg, rank.R.d)}</b></span>}</div>}
      <HudRankBar items={rank.items} unit={rank.R?.u === '%' ? '%' : ''} n={rank.R?.d ?? 1} avg={rank.avg ?? undefined} limit={plants.length || 8} onItem={x => setFocusPlant(x.id)} />
    </HudPanel>
    <HudPanel className="ck-alert-panel" title="实时分级预警" icon="alert" flex={1} bodyStyle={{ display: 'flex', flexDirection: 'column' }}
      ext={<span>未关闭 <b className="ck-num" style={{ color: dash?.openAlarms > 0 ? 'var(--hud-warn)' : undefined }}>{fmt(alarms?.total ?? dash?.openAlarms, 0)}</b> 条</span>}>
      <HudAlertList items={alarmItems} empty="暂无未关闭预警"
        act={a => a.src === 'ai' ? <HudTag c="ai">AI</HudTag> : a.src === 'video' ? <HudTag c="orange">视频</HudTag> : null}
        deep={{ to: '/biz/work/alarms', params: { status: 'active' }, text: '去业务系统「我的工作」处置' }} />
    </HudPanel>
  </>

  const fallbackSummary = useMemo(() => ({
    generatedAt: new Date().toISOString(),
    orgName: org?.name || '集团总览',
    dash,
    net,
    dev,
    alarms,
    defs,
    ext,
    iot: iotRaw,
    iotPick: iotM,
    supply,
    comp,
    loadPct,
    drug,
    devTotal,
    devRun,
    devFault,
    devHealth,
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }), [briefOpen, org?.name, dash, net, dev, alarms, defs, ext, iotRaw, iotM, supply, comp, loadPct, drug, devTotal, devRun, devFault, devHealth])

  return <HudStage bg={<div className="ck-stage-map" style={{ position: 'absolute', inset: 0 }}>
    <PlantMap items={mapItems} focusId={focusPlant} showStorm={false} fitPad={{ paddingTopLeft: [500, 260], paddingBottomRight: [500, 120] }} />
    <div className="ck-map-grid" aria-hidden="true" />
    <div className="ck-map-orbit" aria-hidden="true" />
  </div>}>
    <div className="ck-overview-shell">
    <div className="ck-ov-kpis">
      <HudKpis>
        <HudKpi kind="dual" k="接入厂站 / 总设计规模" icon="factory" title={org?.name}
          sv={[{ k: '接入厂站', v: dash?.plantCount, unit: '座', n: 0 }, { k: '设计规模', v: dash?.capacity, unit: '万m³/d', n: 1 }]} />
        <HudKpi kind="gauge" k="昨日处理水量" icon="drop" v={yd.inflow != null ? yd.inflow / 1e4 : null} n={2} unit="万m³"
          pct={loadPct} sub={loadPct != null ? `昨日水量 / 设计规模 · ${fmt(loadPct, 1)}%` : '昨日水量 / 设计规模'} />
        <HudKpi k="吨水电耗" icon="zap" v={yd.kwh_t} n={3} unit="kWh/m³" sub={yd.power != null ? `用电 ${fmt(yd.power / 1e4, 2)} 万kWh` : ''} />
        <HudKpi k="出水达标率" icon="shield" v={comp} n={1} unit="%" glow={glowComp} sub="昨日四项均值，许可达标以提质增效条为准" />
        <HudKpi kind="dual" k="运行预警 / AI 研判" icon="alert" glow={dash?.openAlarms > 0 ? 'warn' : null} onClick={() => toAlarms()} title="去业务系统查看未关闭预警"
          sv={[{ k: '未关闭预警', v: dash?.openAlarms, unit: '条', n: 0, color: dash?.openAlarms > 0 ? 'var(--hud-warn)' : undefined },
            { k: 'AI 预警', v: dash?.aiAlarms, unit: '条', n: 0, color: 'var(--hud-ai)' }]} />
      </HudKpis>
    </div>

    <div className="ck-overview-columns" style={{ position: 'absolute', inset: 0, pointerEvents: 'none' }}><HudCols top={KPI_H + GAP} bottom="calc(var(--hud-copilot-safe-h, 60px) + 22px)" width={COL_W} left={left} right={right} /></div>

    <WaterChainBar variant="cockpit" />
    <OverviewBottomDock />
    <BriefingModal open={briefOpen} onClose={() => setBriefOpen(false)} fallbackSummary={fallbackSummary} />
    </div>
  </HudStage>
}
