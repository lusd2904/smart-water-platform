import { ShiftBrief } from '../shared/P5Plant'
import ChainBreadcrumb from '../../../components/hud/ChainBreadcrumb'
import { useChainFocus } from '../../../components/waterchain/useChainFocus'
import React, { Suspense, lazy, useEffect, useMemo, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { api } from '../../../api'
import { useApp } from '../../../ctx'
import { DataTable, Drawer, fmt } from '../../../components/ui'
import { HudStage, HudCols, HudPanel, HudKv, HudChart, HudBar, HudSeg, HudTag, HudAiCard, HudAlertList, HudDeepLink, Icon, deepLink, CaliberPopover, CompactEmpty } from '../../../components/hud'
import { usePlants, NoPlant, LEG } from '../shared/common'
import { wapi } from '../shared/wapi'
import { w2api, hasPerm } from '../control/api'
import { HudPlantPicker, WwTop, WwCap, WwToast } from '../shared/hud'
import ScadaPid, { PlantNetworkLinks } from '../pro/ScadaPid'
import { useStormSim } from '../../../components/twin3d/stormSim'
import '../shared/wwtp.css'
import './twin.css'

// three 只在进入三维模式时按需加载，不进入首屏依赖
const Twin3D = lazy(() => import('../twin3d/Twin3D'))

// T28-58：清透玻璃态侧栏 + 暴雨冲击负荷推演提示卡局部样式（避免覆盖白昼 3D 主体与底部 StormSimBar）
const TWIN_GLASS_CSS = `
.tw-cols-shell{--hud-glass:rgba(8,22,44,.54);--hud-border:rgba(125,211,252,.28)}
.tw-cols-shell .hud-col{gap:8px}
.tw-cols-shell .hud-panel{
  background:linear-gradient(155deg,rgba(8,22,44,.56),rgba(6,18,36,.42));
  border:1px solid rgba(125,211,252,.28);
  box-shadow:inset 0 1px 0 rgba(255,255,255,.14),0 10px 26px rgba(2,8,20,.22);
  text-shadow:0 1px 2px rgba(2,8,20,.5)
}
.tw-cols-shell .hud-panel.ai-glow{
  background:linear-gradient(155deg,rgba(16,36,68,.60),rgba(32,24,72,.48));
  border-color:rgba(167,139,250,.48);
  box-shadow:inset 0 1px 0 rgba(221,214,254,.2),0 10px 26px rgba(2,8,20,.26)
}
.tw-cols-shell .hud-panel-h{
  height:36px;padding:0 13px;border-bottom:1px solid rgba(148,195,240,.14);
  background:linear-gradient(90deg,rgba(56,189,248,.09),transparent)
}
.tw-cols-shell .hud-panel-title{font-size:14px}
.tw-cols-shell .hud-panel-b{padding:8px 12px}
.tw-cols-shell .hud-kv-grid.cols-3{gap:8px 12px}
.tw-cols-shell .hud-kv-item .v{font-size:18px}
.tw-cols-shell .hud-alert-row{background:rgba(10,26,52,.46);border-color:rgba(148,195,240,.14)}
.tw-cols-shell .hud-ai-box{background:linear-gradient(135deg,rgba(14,40,74,.52),rgba(44,28,88,.40));border-color:rgba(167,139,250,.38)}
.tw-cols-shell .hud-col-toggle{background:rgba(8,22,44,.64);border-color:rgba(125,211,252,.32)}
.tw-storm-grid{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:8px}
.tw-storm-cell{padding:6px 8px;border-radius:8px;background:rgba(6,18,38,.44);border:1px solid rgba(125,211,252,.16);min-width:0}
.tw-storm-cell span{display:block;font-size:11px;color:#94b2d0;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.tw-storm-cell b{display:block;margin-top:2px;font-family:var(--font-num);font-variant-numeric:tabular-nums;font-size:16px;font-weight:600;color:#f8fafc;white-space:nowrap}
.tw-storm-cell small{display:block;margin-top:1px;font-size:10.5px;color:#7f9bb8;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.tw-storm-foot{margin-top:6px;display:flex;flex-direction:column;align-items:stretch;gap:4px}
.tw-storm-tip{font-size:11.5px;line-height:1.4;color:#cbd5e1;min-width:0;overflow-wrap:anywhere}
.tw-storm-presets{display:block;font-size:10px;line-height:1.4;color:#7f9bb8}
.tw-storm-compact{display:flex;align-items:center;gap:7px;width:100%;height:34px;padding:0 11px;border-radius:10px;
  background:linear-gradient(155deg,rgba(8,22,44,.58),rgba(6,18,36,.46));border:1px solid rgba(125,211,252,.28);
  box-shadow:inset 0 1px 0 rgba(255,255,255,.12),0 6px 18px rgba(2,8,20,.2);color:#e2e8f0;font:12px/1 var(--font-sans,sans-serif);
  cursor:pointer;text-align:left;flex:none;transition:border-color .15s,background .15s}
.tw-storm-compact:hover{border-color:rgba(56,189,248,.58);background:rgba(10,30,60,.68)}
.tw-storm-compact-title{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-weight:500;color:#dbeafe}
.tw-storm-compact-stat{font-family:var(--font-num);font-variant-numeric:tabular-nums;font-size:11.5px;color:#94b2d0;white-space:nowrap}
.tw-storm-compact-arrow{font-size:11px;color:#7dd3fc;white-space:nowrap}
.tw-storm-collapse{border:1px solid rgba(125,211,252,.28);border-radius:6px;background:rgba(10,28,54,.6);color:#9ec8e4;font-size:11px;padding:1px 7px;cursor:pointer}
.tw-storm-collapse:hover{color:#fff;border-color:rgba(56,189,248,.55)}
.tw-cols-shell .hud-ai-box{padding:9px 11px;gap:5px}
.tw-cols-shell .hud-ai-box .h{font-size:12.5px}
.tw-cols-shell .hud-ai-box .c{font-size:12.5px;line-height:1.42}
.tw-cols-shell .hud-ai-box .basis{font-size:11px;line-height:1.35;color:#94b2d0}
.tw-cols-shell .hud-ai-box ul{margin:0;padding-left:15px;font-size:11.5px;line-height:1.4;color:#cbd5e1}
.tw-cols-shell .hud-ai-box .acts{justify-content:space-between;margin-top:2px;padding-top:6px;border-top:1px solid rgba(167,139,250,.18);gap:8px}
.tw-ai-perm{font-size:11.5px;white-space:nowrap}
.tw-cols-shell .hud-alerts{gap:6px}
.tw-cols-shell .hud-alert-row{padding:6px 10px 6px 12px}
`

const DEV_ST = [['running', '运行', '#34d399'], ['stopped', '备用/停机', '#7f9bb8'], ['maintain', '检修', '#fbbf24'], ['fault', '故障', '#f87171']]
const ST_TAG = { running: ['green', '运行'], stopped: ['gray', '停机'], standby: ['gray', '备用'], maintain: ['amber', '检修'], fault: ['red', '故障'], offline: ['gray', '离线'] }
const OUT = [['cod_out', 'COD', 1], ['nh3_out', '氨氮', 2], ['tn_out', '总氮', 2], ['tp_out', '总磷', 3]]
const LV_TAG = { 1: ['red', '紧急'], 2: ['orange', '重要'], 3: ['amber', '一般'] }
const ago = t => {
  const m = Math.round((Date.now() - new Date(t)) / 60000)
  return m < 60 ? `${m}分钟前` : m < 1440 ? `${Math.floor(m / 60)}小时前` : `${Math.floor(m / 1440)}天前`
}
const axisX = arr => ({ type: 'category', data: arr.map(p => p[0].slice(6)), axisLabel: { color: '#7f9bb8', interval: 5 } })
const line = (name, data, color, extra = {}) => ({ name, type: 'line', smooth: true, symbol: 'none', data, lineStyle: { color, width: 2 }, itemStyle: { color }, ...extra })

// 孪生总览 /wwtp/twin（B 范式）：全屏三维 / 二维舞台 + 顶部厂站与工艺胶囊 + 左右可折叠浮层 + 顶部控制条
export default function Twin() {
  const go = useNavigate(), { pathname, search } = useLocation()
  const fromParam = useMemo(() => new URLSearchParams(search).get('from') || '', [search])
  const focus = useChainFocus()
  const { me } = useApp()
  const { plants, pid, plant, setPid } = usePlants()
  const appliedFocus = React.useRef('')
  const [ov, setOv] = useState(null)
  const [units, setUnits] = useState([])
  const [ustats, setUstats] = useState([])
  const [series, setSeries] = useState(null)
  const [unit, setUnit] = useState(null)
  const [devs, setDevs] = useState(null)
  const [mode, setMode] = useState('3d')   // 3d 三维孪生 | 2d 二维流程
  const [hide, setHide] = useState(false)  // 收起两侧浮层
  const [stormCardOpen, setStormCardOpen] = useState(false)
  const [popHost, setPopHost] = useState(null)  // 三维监控弹窗挂载层（位于两侧面板之上）
  const [inTab, setInTab] = useState('flow')
  const [outTab, setOutTab] = useState('now')
  const [sg, setSg] = useState(null)       // AI 控制建议（只读，复用智能管控接口）
  const [cfm, setCfm] = useState(null)     // 一键采纳确认气泡 {res, rej}
  const [busy, setBusy] = useState(false)
  const [toast, setToast] = useState(null)
  const [anchors, setAnchors] = useState([])
  const canIssue = hasPerm(me, 'control.issue')
  const { state: stormState, hydraulics: stormHydraulics } = useStormSim()

  useEffect(() => {
    if (!plants?.length || !focus.plantId) return
    const key = focus.plantId + ':' + focus.entityId
    if (appliedFocus.current === key) return
    const target = plants.find(p => String(p.id) === focus.plantId)
    if (!target) return
    appliedFocus.current = key
    if (String(pid) !== focus.plantId) setPid(target.id)
  }, [plants, focus.plantId, focus.entityId, pid, setPid])

  useEffect(() => {
    if (!focus.entityId || !units.length) return
    const target = units.find(item => String(item.id) === focus.entityId || String(item.unitId) === focus.entityId)
    if (target) setUnit(target)
  }, [focus.entityId, units])

  useEffect(() => {
    if (!pid) return
    setOv(null); setUnits([]); setUstats([]); setSeries(null); setUnit(null)
    let alive = true
    const load = () => Promise.all([api.plantOverview(pid), api.plantUnits(pid), wapi.unitStats(pid),
      api.plantSeries(pid, ['inflow', 'cod_in', 'nh3_in', 'tn_in', 'tp_in', 'cod_out', 'nh3_out', 'tn_out', 'tp_out'], 24)])
      .then(([o, u, s, se]) => { if (!alive) return; setOv(o); setUnits(u); setUstats(s); setSeries(se) }).catch(() => {})
    load()
    const t = setInterval(load, 60000) // 每分钟刷新实时值
    return () => { alive = false; clearInterval(t) }
  }, [pid])

  useEffect(() => {
    if (!pid) return
    let active = true
    setSg(null); setCfm(null)
    w2api.suggest(pid).then(d => active && setSg(d)).catch(() => active && setSg({ loops: [] }))
    return () => { active = false }
  }, [pid])

  useEffect(() => {
    if (!pid) { setAnchors([]); return }
    let alive = true
    wapi.alarmAnchors(pid).then(d => { if (alive) setAnchors(d?.anchors || []) }).catch(() => { if (alive) setAnchors([]) })
    return () => { alive = false }
  }, [pid])

  useEffect(() => {
    if (!unit || mode === '3d') return
    let active = true
    setDevs(null)
    api.plantDevices(pid, unit.id).then(d => { if (active) setDevs(d) }).catch(() => { if (active) setDevs([]) })
    return () => { active = false }
  }, [pid, unit, mode])

  useEffect(() => { if (toast) { const t = setTimeout(() => setToast(null), 5000); return () => clearTimeout(t) } }, [toast])

  const L = ov?.latest || {}
  const limits = useMemo(() => Object.fromEntries((ov?.metricDefs || []).map(d => [d.code, d.limit])), [ov])
  const today = ov?.today?.rows?.[0] || {}
  // 设备状态按厂内工艺单元设备统计（与孪生单元口径一致，不含所辖泵站/农污站设备）
  const devMap = {}
  ustats.forEach(u => Object.entries(u.status).forEach(([k, n]) => { devMap[k] = (devMap[k] || 0) + n }))
  const devTotal = ustats.reduce((a, u) => a + u.total, 0)
  const loadRate = plant && L.inflow ? L.inflow * 24 / (plant.capacity * 10000) * 100 : null

  const inOpt = useMemo(() => series && {
    grid: { left: 44, right: 40, top: 30, bottom: 22 },
    legend: { ...LEG, data: ['进水流量', 'COD'], top: 0, left: 'center' },
    xAxis: axisX(series.inflow),
    yAxis: [{ type: 'value', name: 'm³/h', splitNumber: 3 }, { type: 'value', name: 'mg/L', splitNumber: 3, splitLine: { show: false } }],
    series: [
      line('进水流量', series.inflow.map(p => p[1]), '#38bdf8', { areaStyle: { color: { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: 'rgba(56,189,248,.4)' }, { offset: 1, color: 'rgba(56,189,248,0)' }] } } }),
      line('COD', series.cod_in.map(p => p[1]), '#fbbf24', { yAxisIndex: 1 }),
    ],
  }, [series])
  const nOpt = useMemo(() => series && {
    grid: { left: 36, right: 12, top: 30, bottom: 22 },
    legend: { ...LEG, data: ['氨氮', '总氮', '总磷×10'], top: 0, left: 'center' },
    xAxis: axisX(series.nh3_in),
    yAxis: { type: 'value', name: 'mg/L', splitNumber: 3 },
    series: [
      line('氨氮', series.nh3_in.map(p => p[1]), '#2dd4bf'),
      line('总氮', series.tn_in.map(p => p[1]), '#34d399'),
      line('总磷×10', series.tp_in.map(p => +(p[1] * 10).toFixed(2)), '#a78bfa'),
    ],
  }, [series])
  // 出水四项 24h 限值占比
  const outOpt = useMemo(() => series?.cod_out?.length > 0 && Object.keys(limits).length > 0 && {
    grid: { left: 40, right: 10, top: 30, bottom: 22 },
    legend: { ...LEG, top: 0, left: 'center' },
    tooltip: { trigger: 'axis', valueFormatter: v => v + '%' },
    xAxis: axisX(series.cod_out),
    yAxis: { type: 'value', min: 0, max: 100, interval: 50, name: '占限值%' },
    series: OUT.map(([c, n], i) => ({
      ...line(n, series[c].map(p => +(p[1] / limits[c] * 100).toFixed(1)), ['#38bdf8', '#2dd4bf', '#34d399', '#a78bfa'][i]),
      ...(i === 0 ? { markLine: { silent: true, symbol: 'none', label: { color: '#fbbf24', formatter: '预警线80%', position: 'insideEndTop' }, lineStyle: { color: '#fbbf24', type: 'dashed' }, data: [{ yAxis: 80 }] } } : {}),
    })),
  }, [series, limits])
  const devOpt = useMemo(() => ustats.length > 0 && {
    tooltip: { trigger: 'item' }, legend: { show: false },
    series: [{
      type: 'pie', radius: ['70%', '88%'], center: ['50%', '50%'], label: { show: false },
      itemStyle: { borderColor: '#071426', borderWidth: 2 },
      data: DEV_ST.map(([k, n, c]) => ({ name: n, value: devMap[k] || 0, itemStyle: { color: c } })),
    }],
  }, [ustats])

  if (plants && !plants.length) return <NoPlant />

  // ---------- AI 工艺优化建议（白名单第 4 类：采纳 AI 建议，带确认气泡） ----------
  const loop = sg?.loops?.find(l => l.loop === 'aeration') || sg?.loops?.[0]
  const askAdopt = () => new Promise((res, rej) => setCfm({ res, rej }))
  const cancelAdopt = () => { cfm?.rej(new Error('cancel')); setCfm(null) }
  const doAdopt = () => {
    const c = cfm, l = loop
    setBusy(true)
    w2api.adopt(pid, { loop: l.loop, before: l.current, after: l.suggest, suggest: l.suggest, savingPct: l.savingPct, confidence: l.confidence, reason: '驾驶舱孪生总览一键采纳' })
      .then(r => { c.res(); setToast({ ok: true, msg: `${r.loopName}：${r.param} 由 ${r.before} 调整为 ${r.after} ${r.unit} 已记录（${r.mode}，演示环境未下发 PLC）` }) })
      .catch(e => { c.rej(e); setToast({ ok: false, msg: '提交失败：' + e.message }) })
      .finally(() => { setBusy(false); setCfm(null) })
  }
  // ---------- 出水达标 ----------
  const outRows = OUT.map(([c, n, dg]) => { const v = L[c], lim = limits[c]; return { c, n, dg, v, lim, r: v != null && lim ? v / lim * 100 : null } })
  const overN = outRows.filter(x => x.r > 100).length, nearN = outRows.filter(x => x.r >= 80 && x.r <= 100).length
  const outTag = !ov ? null : overN ? <HudTag c="red">{overN} 项超标</HudTag> : nearN ? <HudTag c="amber">{nearN} 项接近限值</HudTag> : <HudTag c="green">全部达标</HudTag>

  const alarms = ov ? ov.alarms.map(a => ({
    id: a.id, lv: a.level, time: ago(a.createdAt),
    tag: <HudTag c={LV_TAG[a.level]?.[0] || 'cyan'}>{LV_TAG[a.level]?.[1] || '提示'}</HudTag>,
    title: `${a.source === 'ai' ? 'AI · ' : ''}${a.category} · ${a.title}`,
  })) : null

  // ---------- 本地暴雨冲击负荷推演（非实测，与中央 3D 厂区雨幕与流速同步联动） ----------
  const rainMmH = Number(stormState?.rainMmH) || 0
  const durationH = Number(stormState?.durationH) || 0
  const boostPct = stormHydraulics?.dispatch?.plantLoadBoostPct ?? 0
  const wetwellRiseM = stormHydraulics?.pump?.wetwellRiseM ?? 0
  const storageFillPct = stormHydraulics?.pump?.storageFillPct ?? 10
  const flowSpeedMult = stormHydraulics?.pipe?.flowSpeedMult ?? 1
  const overflowRisk = Boolean(stormHydraulics?.pump?.overflowRisk)
  const surchargeRisk = stormHydraulics?.pipe?.surchargeRisk || 'normal'
  const transferActive = Boolean(stormHydraulics?.dispatch?.transferActive)
  const projectedInflow = L.inflow != null ? L.inflow * (1 + boostPct / 100) : null
  const stormRisk = overflowRisk || surchargeRisk === 'critical'
    ? { tag: 'red', label: '溢流高风险', short: '高风险', color: 'var(--hud-danger)', tip: `调蓄 ${Math.round(storageFillPct)}%${transferActive ? ' · 建议跨厂调水' : ''} · 注意超越溢流` }
    : surchargeRisk === 'high' || storageFillPct >= 65
      ? { tag: 'orange', label: '湿井高位预警', short: '中风险', color: 'var(--hud-orange)', tip: `调蓄 ${Math.round(storageFillPct)}% · 湿井明显抬升，注意削峰预降` }
      : rainMmH > 0
        ? { tag: 'cyan', label: `降雨 ${Math.round(rainMmH)} mm/h`, short: '低风险', color: 'var(--hud-primary)', tip: `历时 ${durationH.toFixed(1)}h · 管网流速 ×${flowSpeedMult.toFixed(2)}（联动 3D 雨幕）` }
        : { tag: 'green', label: '晴天基准', short: '无风险', color: 'var(--hud-ok)', tip: '旱天稳态工况，可切换暴雨情景联动 3D 雨幕与流速' }

  const stormExpanded = rainMmH > 0 || stormCardOpen

  const leftCol = <>
    <HudPanel title="进水实时监测" icon="drop" flex="none" ext={<span>小时值 · {plant?.shortName || '--'}</span>}>
      <HudKv cols={3} items={[
        { k: '进水流量', v: L.inflow, unit: 'm³/h', n: 0, color: 'var(--hud-primary)' },
        { k: '运行负荷率', v: loadRate, unit: '%', n: 1, color: loadRate > 100 ? 'var(--hud-orange)' : undefined },
        { k: '进水 COD', v: L.cod_in, unit: 'mg/L', n: 1 },
        { k: '氨氮', v: L.nh3_in, unit: 'mg/L', n: 2 },
        { k: '总氮', v: L.tn_in, unit: 'mg/L', n: 2 },
        { k: '总磷', v: L.tp_in, unit: 'mg/L', n: 2 },
      ]} />
    </HudPanel>
    {!stormExpanded ? (
      <button type="button" className="tw-storm-compact" onClick={() => setStormCardOpen(true)} aria-expanded={false}
        title="晴天稳态工况，点击展开本地暴雨冲击负荷推演详情">
        <Icon n="cloudRain" s={15} c="var(--hud-ok)" />
        <span className="tw-storm-compact-title">本地暴雨冲击负荷推演（非实测）</span>
        <HudTag c={stormRisk.tag}>{stormRisk.label}</HudTag>
        <span className="tw-storm-compact-stat">+{fmt(boostPct, 0)}% · {stormRisk.short}</span>
        <span className="tw-storm-compact-arrow">展开 ▾</span>
      </button>
    ) : (
      <HudPanel title="本地暴雨冲击负荷推演（非实测）" icon="cloudRain" flex="none"
        ext={<><HudTag c={stormRisk.tag}>{stormRisk.label}</HudTag>{rainMmH === 0 && <button type="button" className="tw-storm-collapse" onClick={() => setStormCardOpen(false)}>收起 ▴</button>}</>}>
        <div className="tw-storm-grid">
          <div className="tw-storm-cell">
            <span>预期进水增幅</span>
            <b style={{ color: boostPct > 0 ? 'var(--hud-primary)' : '#f8fafc' }}>+{fmt(boostPct, 0)}%</b>
            <small>{projectedInflow != null ? `推演 ${fmt(projectedInflow, 0)} m³/h` : `流速 ×${flowSpeedMult.toFixed(2)}`}</small>
          </div>
          <div className="tw-storm-cell">
            <span>调节湿井水位</span>
            <b style={{ color: wetwellRiseM >= 2 ? 'var(--hud-orange)' : wetwellRiseM > 0 ? 'var(--hud-aqua)' : '#f8fafc' }}>+{wetwellRiseM.toFixed(2)} m</b>
            <small>调蓄占用 {Math.round(storageFillPct)}%</small>
          </div>
          <div className="tw-storm-cell">
            <span>超越溢流风险</span>
            <b style={{ color: stormRisk.color }}>{stormRisk.short}</b>
            <small>流速 ×{flowSpeedMult.toFixed(2)}</small>
          </div>
        </div>
        <div className="tw-storm-foot">
          <span className="tw-storm-tip">{stormRisk.tip}</span>
          <span className="tw-storm-presets">情景档位请使用下方暴雨推演条切换</span>
        </div>
      </HudPanel>
    )}
    <HudPanel title={inTab === 'flow' ? '进水流量 / COD · 24h' : '进水氮磷 · 24h'} icon="wave" flex={1}
      ext={<HudSeg items={[{ k: 'flow', t: '水量/COD' }, { k: 'n', t: '氮磷' }]} value={inTab} onChange={setInTab} />} bodyStyle={{ padding: '6px 10px' }}>
      {!series ? <div className="hud-skel" style={{ flex: 1 }} /> : !series.inflow?.length ? <CompactEmpty title="近 24h 暂无监测数据" hint="物联测点接入后自动展示曲线" /> : <HudChart key={inTab} option={inTab === 'flow' ? inOpt : nOpt} />}
    </HudPanel>
    <HudPanel title="厂内工艺设备状态" icon="cpu" flex="none" ext={<HudDeepLink inline to="/biz/equip/ledger" params={{ plantId: pid }}>设备台账</HudDeepLink>} bodyStyle={{ height: 120 }}>
      {!ustats.length ? <div className="hud-empty">{ov ? '暂无设备统计' : '加载中…'}</div> : <div className="tw-dev">
        <div className="ring"><HudChart option={devOpt} height={104} />
          <div className="c"><b>{devTotal ? fmt((devMap.running || 0) / devTotal * 100, 1) : '--'}%</b><span>运行率</span></div></div>
        <div className="ls">{DEV_ST.map(([k, n, c]) => <div key={k}><span><i style={{ background: c }} />{n}</span><b style={{ color: c }}>{fmt(devMap[k] || 0, 0)}</b></div>)}
          <div className="sum" style={{ gridColumn: '1/3' }}>共 <b className="num" style={{ fontSize: 14, color: '#f8fafc' }}>{fmt(devTotal, 0)}</b> 台</div></div>
      </div>}
    </HudPanel>
    <HudPanel title="今日电耗药耗" icon="zap" flex="none" ext={<span>今日 0 点至今</span>}>
      <HudKv cols={3} items={[
        { k: '处理水量', v: today.inflow != null ? today.inflow / 10000 : null, unit: '万m³', n: 2 },
        { k: '用电量', v: today.power, unit: 'kWh', n: 0 },
        { k: '吨水电耗', v: today.kwh_t, unit: 'kWh/m³', n: 3, color: 'var(--hud-primary)' },
        { k: '除磷剂 PAC', v: today.pac, unit: 'kg', n: 0 },
        { k: '碳源', v: today.carbon, unit: 'kg', n: 0 },
        { k: '吨水药耗', v: today.inflow ? ((today.pac || 0) + (today.carbon || 0)) / today.inflow * 1000 : null, unit: 'g/m³', n: 1 },
      ]} />
    </HudPanel>
  </>

  const rightCol = <>
    <HudPanel title="出水水质达标监控" icon="checkSq" flex="none" bodyStyle={{ height: 152 }}
      ext={<>{outTag}<HudSeg items={[{ k: 'now', t: '实时' }, { k: '24h', t: '24h' }]} value={outTab} onChange={setOutTab} /></>}>
      {outTab === 'now' ? <>
        <div className="hud-bars">{outRows.map(x => <HudBar key={x.c} name={x.n} v={x.v} limit={x.lim} unit="mg/L" n={x.dg} />)}</div>
        <div className="tw-out-sum">占限值：{outRows.map(x => `${x.n} ${x.r == null ? '--' : fmt(x.r, 0) + '%'}`).join(' · ')}</div>
      </> : !outOpt ? <CompactEmpty title="暂无 24h 数据" hint="在线水质仪接入后自动生成" /> : <HudChart key="out24" option={outOpt} />}
    </HudPanel>
    <HudPanel title="AI 智能工艺优化建议" ai flex="none" ext={<HudTag c="ai">节能研判</HudTag>}>
      {!sg ? <div className="hud-skel" style={{ height: 132 }} /> : !loop ? <div className="hud-empty">{sg.error || '暂无控制建议'}</div> :
        <HudAiCard key={`${pid}-${loop.loop}`} title={loop.name} conf={loop.confidence}
          conclusion={`${loop.action} · ${loop.savingText}`}
          basis={`${loop.model || '控制模型'} · 准确率 ${fmt(loop.accuracy * 100, 0)}%`}
          tips={(loop.reasons || []).slice(0, 1)}
          onAdopt={canIssue ? askAdopt : undefined} adoptText="一键采纳工艺调控指令"
          extra={canIssue ? null : <><span className="t-muted tw-ai-perm">需「控制下发」权限</span><HudDeepLink inline to="/wwtp/control">去智能管控</HudDeepLink></>}>
          <HudKv cols={3} items={[
            { k: '当前设定', v: loop.current, unit: loop.unit, n: 2 },
            { k: 'AI 建议', v: loop.suggest, unit: loop.unit, n: 2, color: 'var(--hud-ai)' },
            { k: '预计节省', v: loop.savingPct, unit: '%', n: 1, color: loop.savingPct >= 0 ? 'var(--hud-ok)' : 'var(--hud-orange)' },
          ]} />
        </HudAiCard>}
      {cfm && loop && <div className="ww-confirm" style={{ inset: 8, width: 'auto' }}>
        <div className="t">确认采纳 · {loop.name}</div>
        <div className="m">{loop.param}：<b className="num">{loop.current}</b> <Icon n="arrowRight" s={12} /> <b className="num t-ai">{loop.suggest}</b> {loop.unit}<br />
          控制指令须人工确认；演示环境仅写入控制日志，不向 PLC/DCS 下发。需修改设定值请到「智能管控」。</div>
        <div className="acts"><button className="hud-btn ghost sm" disabled={busy} onClick={cancelAdopt}>取消</button>
          <button className="hud-btn ai sm" disabled={busy} onClick={doAdopt}><Icon n="check" s={13} />{busy ? '提交中…' : '确认采纳'}</button></div>
      </div>}
    </HudPanel>
    <HudPanel title="当前厂内预警" icon="alert" flex={1} ext={<span>未关闭 <b className="num" style={{ color: 'var(--hud-warn)' }}>{ov?.alarms?.length ?? '--'}</b> 条</span>}>
      <HudAlertList items={alarms} onItem={a => go(deepLink('/biz/work/alarms', { id: a.id, plantId: pid }, pathname))}
        deep={{ to: '/biz/work/alarms', params: { plantId: pid }, text: '去业务系统「预警中心」处置' }} />
    </HudPanel>
  </>

  // 2D SCADA 模式保留轻量图例条；3D 模式图例由 Twin3D 内置单按钮控制，顶部/底部不再重复堆叠
  const ctlBtns = [
    { k: 'l-water', t: '水线', dot: '#38bdf8' }, { k: 'l-sludge', t: '污泥回流', dot: '#fbbf24' }, { k: 'l-return', t: '内回流', dot: '#2dd4bf' },
    { k: 'tip', t: '点击构筑物查看工艺测点' },
    { k: 'sep-view', sep: true },
    { k: 'panorama', t: hide ? '展开数据栏' : '全屏全景', icon: hide ? 'panelToggle' : 'maximize', on: hide, onClick: () => setHide(v => !v), title: hide ? '展开两侧数据栏' : '一键收起两侧面板，全屏观看工艺流程' },
  ]

  const networkLinks = <PlantNetworkLinks pid={pid} plant={plant} />

  const bg = <div className={'tw-bg' + (hide ? ' full' : '')}>
    {mode === '2d' ? <div className="tw-2d"><ScadaPid key={pid} pid={pid} plant={plant} units={units} stats={ustats} latest={L} onDevices={setUnit} /></div>
      : !units.length ? <div className="tw-loading">孪生模型加载中…</div>
        : <Suspense fallback={<div className="tw-loading">三维引擎加载中…</div>}><Twin3D plant={plant} units={units} stats={ustats} latest={L} popupHost={popHost} anchors={anchors} bottomSlot={networkLinks} /></Suspense>}
  </div>

  const ust = ustats.find(s => s.unitId === unit?.id)
  return <>
    <style>{TWIN_GLASS_CSS}</style>
    <HudStage bg={bg} vignette={mode !== '3d'}>
      <div className="tw-top">
        <WwTop left={<>
          <HudPlantPicker plants={plants} pid={pid} setPid={setPid} />
          {plant && <>
            <WwCap k="工艺" v={plant.process} />
            <WwCap k="设计规模" v={plant.capacity} unit="万m³/d" />
            <WwCap k="排放标准" v={plant.standard} />
            <CaliberPopover label="交接班与口径" title="交接班摘要与数据口径" align="left" width={390}>
              <div className="tw-caliber-meta">
                <span>污泥路线：<b>{plant.sludgeRoute || '--'}</b></span>
                <span>设计规模：<b>{plant.capacity ?? '--'} 万m³/d</b></span>
              </div>
              <div className="tw-shift-pop"><ShiftBrief pid={pid} /></div>
              <div className="tw-caliber-note">演示口径，非考核：页面实时态势与暴雨推演用于辅助研判，控制指令需人工确认或前往业务系统处置。</div>
              <ChainBreadcrumb upstreamTo="/hydro/reservoir" downstreamTo="/biz/order/workorders" upstreamLabel="水库水源" downstreamLabel="关联工单" />
            </CaliberPopover>
          </>}
        </>} right={<>
          {fromParam && <ChainBreadcrumb upstreamTo="/hydro/reservoir" downstreamTo="/biz/order/workorders" upstreamLabel="水库水源" downstreamLabel="关联工单" />}
          <HudSeg items={[{ k: '3d', t: '三维孪生' }, { k: '2d', t: '2D SCADA' }]} value={mode} onChange={m => { setMode(m); setUnit(null) }} />
          <button type="button" className={'hud-pill' + (hide ? ' hi active' : '')} onClick={() => setHide(v => !v)}
            title={hide ? '恢复两侧数据面板' : '一键收起两侧面板，只看高清 3D 污水厂园区'}>
            <Icon n={hide ? 'panelToggle' : 'maximize'} s={15} />{hide ? '展开数据栏' : '全屏全景'}
          </button>
        </>} />
      </div>
      <div style={{ position: 'absolute', left: 0, right: 0, top: 52 }}><WwToast t={toast} /></div>
      {!hide && <div className="tw-cols-shell"><HudCols top={52} bottom={56} width={344} left={leftCol} right={rightCol} /></div>}
      <div ref={setPopHost} className={'tw-pop' + (hide ? ' full' : '')} data-min-top="54" />
      {mode === '2d' && <div className="tw-ctl">{ctlBtns.map(b => b.sep ? <i key={b.k} className="sep" />
        : b.onClick ? <button key={b.k} className={'tw-ctl-btn' + (b.on ? ' on' : '')} onClick={b.onClick} title={b.title}>{b.icon && <Icon n={b.icon} s={14} />}{b.t}</button>
          : <span key={b.k} className="tw-ctl-chip">{b.dot && <i style={{ background: b.dot }} />}{b.t}</span>)}</div>}
      {mode === '2d' && networkLinks}
    </HudStage>

    {unit && mode === '2d' && <Drawer title={`${unit.name} · 设备清单`} width={640} onClose={() => setUnit(null)}>
      <HudKv cols={3} items={[
        { k: '工艺段', v: unit.stage },
        { k: '设备总数', v: ust?.total ?? 0, n: 0 },
        { k: '平均健康度', v: ust?.avgHealth, n: 1 },
        { k: '运行', v: ust?.status?.running ?? 0, n: 0, color: 'var(--hud-ok)' },
        { k: '故障', v: ust?.status?.fault ?? 0, n: 0, color: 'var(--hud-danger)' },
        { k: '检修', v: ust?.status?.maintain ?? 0, n: 0, color: 'var(--hud-warn)' },
      ]} />
      <div style={{ height: 14 }} />
      <DataTable rows={devs} columns={[
        { k: 'code', t: '编号', w: 130, r: d => <span className="num">{d.code}</span> },
        { k: 'name', t: '设备名称' },
        { k: 'category', t: '类别', w: 70 },
        { k: 'status', t: '状态', w: 80, r: d => <HudTag c={ST_TAG[d.status]?.[0] || 'gray'}>{ST_TAG[d.status]?.[1] || d.status || '--'}</HudTag> },
        { k: 'health', t: '健康度', w: 70, r: d => <span className="num" style={{ color: d.health >= 85 ? 'var(--hud-ok)' : d.health >= 78 ? 'var(--hud-warn)' : 'var(--hud-orange)' }}>{fmt(d.health, 1)}</span> },
        { k: 'critical', t: '关键', w: 50, r: d => d.critical ? <HudTag c="orange">是</HudTag> : '' },
      ]} />
      <HudDeepLink to="/biz/equip/ledger" params={{ plantId: pid, unitId: unit.id }}>去业务系统「设备台账」办理</HudDeepLink>
    </Drawer>}
  </>
}
