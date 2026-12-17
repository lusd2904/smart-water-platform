import { ShiftBrief } from '../shared/P5Plant'
import { useChainFocus } from '../../../components/waterchain/useChainFocus'
import React, { Suspense, lazy, useEffect, useMemo, useState } from 'react'
import { api } from '../../../api'
import { DataTable, Drawer, fmt } from '../../../components/ui'
import { HudStage, HudCols, HudPanel, HudKv, HudChart, HudBar, HudSeg, HudTag, HudAiCard, HudAlertList, Icon, CaliberPopover, CompactEmpty } from '../../../components/hud'
import { usePlants, NoPlant, LEG } from '../shared/common'
import { wapi } from '../shared/wapi'
import { w2api } from '../control/api'
import { HudPlantPicker, WwTop, WwCap, WwToast } from '../shared/hud'
import ScadaPid from '../pro/ScadaPid'
import '../shared/wwtp.css'
import './twin.css'

// three 只在进入三维模式时按需加载，不进入首屏依赖
const Twin3D = lazy(() => import('../twin3d/Twin3D'))

// 清透玻璃态侧栏局部样式（避免覆盖白昼 3D 主体与底部工具条）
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
.tw-cols-shell .hud-ai-box{padding:9px 11px;gap:5px}
.tw-cols-shell .hud-ai-box .h{font-size:12.5px}
.tw-cols-shell .hud-ai-box .c{font-size:12.5px;line-height:1.42}
.tw-cols-shell .hud-ai-box .basis{font-size:11px;line-height:1.35;color:#94b2d0}
.tw-cols-shell .hud-ai-box ul{margin:0;padding-left:15px;font-size:11.5px;line-height:1.4;color:#cbd5e1}
.tw-cols-shell .hud-alerts{gap:6px}
.tw-cols-shell .hud-alert-row{padding:6px 10px 6px 12px}
.tw-load-strip{margin-bottom:8px;padding:6px 9px;border-radius:7px;border:1px solid rgba(125,211,252,.2);background:rgba(6,19,38,.48);font-variant-numeric:tabular-nums}
.tw-load-top{display:flex;align-items:center;justify-content:space-between;gap:8px;font-size:11.5px;color:#cbd5e1}
.tw-load-top b{font-family:var(--font-num);font-size:14px}
.tw-load-bar{position:relative;height:6px;margin:5px 0 4px;border-radius:99px;background:rgba(148,195,240,.16);overflow:visible}
.tw-load-zone{position:absolute;left:80%;width:15%;top:0;bottom:0;background:rgba(52,211,153,.24)}
.tw-load-fill{position:relative;height:100%;border-radius:99px;transition:width .35s}
.tw-load-meta{display:flex;justify-content:space-between;gap:8px;font-size:10.5px;color:#94b2d0}
.tw-red-tbl{width:100%;border-collapse:collapse;margin-top:7px;padding-top:6px;border-top:1px solid rgba(148,195,240,.16);font-size:11.5px;font-variant-numeric:tabular-nums}
.tw-red-tbl th{color:#8fb0cf;font-weight:500;text-align:right;padding:3px 2px 4px;border-bottom:1px solid rgba(148,195,240,.12)}
.tw-red-tbl th:first-child,.tw-red-tbl td:first-child{text-align:left}
.tw-red-tbl td{padding:3.5px 2px;text-align:right;color:#dbeafe;border-bottom:1px dashed rgba(148,195,240,.08);white-space:nowrap}
.tw-red-tbl tr:last-child td{border-bottom:0}
.tw-red-tbl td:first-child{color:#f1f5f9;font-weight:500}
`

const DEV_ST = [['running', '运行', '#34d399'], ['stopped', '备用/停机', '#7f9bb8'], ['maintain', '检修', '#fbbf24'], ['fault', '故障', '#f87171']]
const ST_TAG = { running: ['green', '运行'], stopped: ['gray', '停机'], standby: ['gray', '备用'], maintain: ['amber', '检修'], fault: ['red', '故障'], offline: ['gray', '离线'] }
const POLLUTANTS = [
  { inCode: 'cod_in', outCode: 'cod_out', name: 'COD', dg: 1, loadDg: 1, color: '#38bdf8' },
  { inCode: 'nh3_in', outCode: 'nh3_out', name: '氨氮', dg: 2, loadDg: 1, color: '#2dd4bf' },
  { inCode: 'tn_in', outCode: 'tn_out', name: '总氮', dg: 2, loadDg: 1, color: '#34d399' },
  { inCode: 'tp_in', outCode: 'tp_out', name: '总磷', dg: 3, loadDg: 2, color: '#a78bfa' },
]
const LV_TAG = { 1: ['red', '紧急'], 2: ['orange', '重要'], 3: ['amber', '一般'] }
const num = v => v == null || v === '' || !Number.isFinite(Number(v)) ? null : Number(v)
const removalPct = (inV, outV) => {
  const i = num(inV), o = num(outV)
  return i != null && o != null && i > 0 && o >= 0 ? (i - o) / i * 100 : null
}
const loadKgH = (flow, inV, outV) => {
  const q = num(flow), i = num(inV), o = num(outV)
  return q != null && q >= 0 && i != null && o != null ? q * (i - o) / 1000 : null
}
const ago = t => {
  const m = Math.round((Date.now() - new Date(t)) / 60000)
  return m < 60 ? `${m}分钟前` : m < 1440 ? `${Math.floor(m / 60)}小时前` : `${Math.floor(m / 1440)}天前`
}
const axisX = arr => ({ type: 'category', data: arr.map(p => p[0].slice(6)), axisLabel: { color: '#7f9bb8', interval: 5 } })
const line = (name, data, color, extra = {}) => ({ name, type: 'line', smooth: true, symbol: 'none', data, lineStyle: { color, width: 2 }, itemStyle: { color }, ...extra })

// 孪生总览 /wwtp/twin（B 范式）：全屏三维 / 二维舞台 + 顶部厂站与工艺胶囊 + 左右可折叠浮层 + 顶部控制条
export default function Twin() {
  const focus = useChainFocus()
  const { plants, pid, plant, setPid } = usePlants()
  const appliedFocus = React.useRef('')
  const [ov, setOv] = useState(null)
  const [units, setUnits] = useState([])
  const [ustats, setUstats] = useState([])
  const [series, setSeries] = useState(null)
  const [unit, setUnit] = useState(null)
  const [mode, setMode] = useState('3d')   // 3d 三维孪生 | 2d 二维流程
  const [hide, setHide] = useState(false)  // 收起两侧浮层
  const [popHost, setPopHost] = useState(null)  // 三维监控弹窗挂载层（位于两侧面板之上）
  const [inTab, setInTab] = useState('flow')
  const [outTab, setOutTab] = useState('now')
  const [sg, setSg] = useState(null)       // AI 控制建议（只读对照展示）
  const [toast, setToast] = useState(null)
  const [anchors, setAnchors] = useState([])
  const [focusUnitId, setFocusUnitId] = useState(null)
  const [devs, setDevs] = useState(null)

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
    setOv(null); setUnits([]); setUstats([]); setSeries(null); setUnit(null); setFocusUnitId(null)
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
    setSg(null)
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
  const limits = useMemo(() => Object.fromEntries((ov?.metricDefs || []).map(d => [d.code, num(d.limit)])), [ov])
  const today = ov?.today?.rows?.[0] || {}
  // 设备状态按厂内工艺单元设备统计（与孪生单元口径一致，不含所辖泵站/农污站设备）
  const devMap = {}
  ustats.forEach(u => Object.entries(u.status || {}).forEach(([k, n]) => { const cnt = num(n); if (cnt != null) devMap[k] = (devMap[k] || 0) + cnt }))
  const devTotal = ustats.reduce((a, u) => a + (num(u.total) ?? 0), 0)

  const capWan = num(plant?.capacity)
  const capH = capWan != null && capWan > 0 ? capWan * 10000 / 24 : null
  const inflowNow = num(L.inflow)
  const loadRate = capH != null && inflowNow != null && inflowNow >= 0 ? inflowNow / capH * 100 : null
  const loadBand = loadRate == null ? null
    : loadRate > 100 ? { t: '超负荷', c: 'var(--hud-danger)' }
    : loadRate >= 95 ? { t: '接近满载', c: 'var(--hud-warn)' }
    : loadRate >= 80 ? { t: '高效区', c: 'var(--hud-ok)' }
    : { t: '低负荷', c: 'var(--hud-primary)' }

  const todayInflow = num(today.inflow)
  const todayCapRatio = capWan != null && capWan > 0 && todayInflow != null && todayInflow >= 0 ? todayInflow / (capWan * 10000) * 100 : null
  const todayPac = num(today.pac)
  const todayCarbon = num(today.carbon)
  const todayChemPerM3 = todayInflow != null && todayInflow > 0 && todayPac != null && todayCarbon != null
    ? (todayPac + todayCarbon) / todayInflow * 1000 : null

  const inOpt = useMemo(() => series?.inflow?.length && series?.cod_in?.length && {
    grid: { left: 44, right: 40, top: 30, bottom: 22 },
    legend: { ...LEG, data: ['进水流量', 'COD'], top: 0, left: 'center' },
    xAxis: axisX(series.inflow),
    yAxis: [{ type: 'value', name: 'm³/h', splitNumber: 3 }, { type: 'value', name: 'mg/L', splitNumber: 3, splitLine: { show: false } }],
    series: [
      line('进水流量', series.inflow.map(p => p[1]), '#38bdf8', { areaStyle: { color: { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: 'rgba(56,189,248,.4)' }, { offset: 1, color: 'rgba(56,189,248,0)' }] } } }),
      line('COD', series.cod_in.map(p => p[1]), '#fbbf24', { yAxisIndex: 1 }),
    ],
  }, [series])
  const nOpt = useMemo(() => series?.nh3_in?.length && series?.tn_in?.length && series?.tp_in?.length && {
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
    series: POLLUTANTS.map((p, i) => ({
      ...line(p.name, (series[p.outCode] || []).map(pt => limits[p.outCode] ? +(pt[1] / limits[p.outCode] * 100).toFixed(1) : null), ['#38bdf8', '#2dd4bf', '#34d399', '#a78bfa'][i]),
      ...(i === 0 ? { markLine: { silent: true, symbol: 'none', label: { color: '#fbbf24', formatter: '预警线80%', position: 'insideEndTop' }, lineStyle: { color: '#fbbf24', type: 'dashed' }, data: [{ yAxis: 80 }] } } : {}),
    })),
  }, [series, limits])
  const devOpt = useMemo(() => ustats.length > 0 && devTotal > 0 && {
    tooltip: { trigger: 'item' }, legend: { show: false },
    series: [{
      type: 'pie', radius: ['70%', '88%'], center: ['50%', '50%'], label: { show: false },
      itemStyle: { borderColor: '#071426', borderWidth: 2 },
      data: DEV_ST.map(([k, n, c]) => ({ name: n, value: devMap[k] || 0, itemStyle: { color: c } })),
    }],
  }, [ustats, devTotal])

  if (plants && !plants.length) return <NoPlant />

  // ---------- AI 工艺优化建议（纯只读对照） ----------
  const loop = sg?.loops?.find(l => l.loop === 'aeration') || sg?.loops?.[0]
  const loopAcc = num(loop?.accuracy)
  const loopSaving = num(loop?.savingPct)

  // ---------- 出水达标与进出水负荷削减 ----------
  const outRows = POLLUTANTS.map(p => {
    const inV = num(L[p.inCode])
    const outV = num(L[p.outCode])
    const lim = limits[p.outCode]
    const ratio = outV != null && lim != null && lim > 0 ? outV / lim * 100 : null
    const margin = outV != null && lim != null && lim > 0 ? (lim - outV) / lim * 100 : null
    return {
      ...p,
      inV,
      outV,
      lim,
      ratio,
      margin,
      removal: removalPct(inV, outV),
      loadKgH: loadKgH(inflowNow, inV, outV),
    }
  })
  const measuredOutN = outRows.filter(x => x.ratio != null).length
  const overN = outRows.filter(x => x.ratio != null && x.ratio > 100).length
  const nearN = outRows.filter(x => x.ratio != null && x.ratio >= 80 && x.ratio <= 100).length
  const outTag = !ov ? null
    : !measuredOutN ? <HudTag c="gray">暂缺实测</HudTag>
    : overN ? <HudTag c="red">{overN} 项超标</HudTag>
    : nearN ? <HudTag c="amber">{nearN} 项临限</HudTag>
    : <HudTag c="green">全部达标</HudTag>

  const alarms = ov ? ov.alarms.map(a => ({
    id: a.id, lv: a.level, time: ago(a.createdAt), unitId: a.unitId,
    tag: <HudTag c={LV_TAG[a.level]?.[0] || 'cyan'}>{LV_TAG[a.level]?.[1] || '提示'}</HudTag>,
    title: `${a.source === 'ai' ? 'AI · ' : ''}${a.category} · ${a.title}`,
  })) : null

  const focusAlarmUnit = alarm => {
    const anchor = anchors.find(x => String(x.alarmId) === String(alarm.id))
    const targetUnitId = anchor?.unitId ?? alarm.unitId
    if (targetUnitId == null) {
      setToast({ ok: false, msg: '该预警暂未匹配到具体工艺构筑物' })
      return
    }
    if (mode === '2d') {
      const target = units.find(item => String(item.id) === String(targetUnitId) || String(item.unitId) === String(targetUnitId))
      if (target) {
        setUnit(target)
        setFocusUnitId(target.id)
      } else {
        setToast({ ok: false, msg: '当前厂站工艺列表中未找到对应构筑物' })
      }
      return
    }
    if (String(focusUnitId) === String(targetUnitId)) {
      setFocusUnitId(null)
      requestAnimationFrame(() => setFocusUnitId(targetUnitId))
    } else {
      setFocusUnitId(targetUnitId)
    }
  }

  const leftCol = <>
    <HudPanel title="水力负荷与进水监测" icon="drop" flex="none" ext={<span>小时值 · {plant?.shortName || '--'}</span>}>
      <div className="tw-load-strip">
        <div className="tw-load-top">
          <span>水力负荷 / 设计规模利用率</span>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
            <b style={{ color: loadBand?.c || '#f8fafc' }}>{loadRate != null ? fmt(loadRate, 1) + '%' : '--'}</b>
            {loadBand && <HudTag c={loadRate > 100 ? 'red' : loadRate >= 95 ? 'amber' : loadRate >= 80 ? 'green' : 'cyan'}>{loadBand.t}</HudTag>}
          </span>
        </div>
        <div className="tw-load-bar">
          <div className="tw-load-zone" title="高效经济运行区间 80%–95%" />
          <div className="tw-load-fill" style={{ width: `${loadRate != null ? Math.min(100, Math.max(0, loadRate)) : 0}%`, background: loadBand?.c || 'var(--hud-primary)' }} />
        </div>
        <div className="tw-load-meta num">
          <span>实时进水 {inflowNow != null ? fmt(inflowNow, 0) : '--'} m³/h</span>
          <span>设计规模 {capH != null ? fmt(capH, 0) : '--'} m³/h（{capWan != null ? fmt(capWan, 1) : '--'} 万m³/d）</span>
        </div>
      </div>
      <HudKv cols={3} items={[
        { k: '进水 COD', v: num(L.cod_in), unit: 'mg/L', n: 1 },
        { k: '进水氨氮', v: num(L.nh3_in), unit: 'mg/L', n: 2 },
        { k: '进水总氮', v: num(L.tn_in), unit: 'mg/L', n: 2 },
        { k: '进水总磷', v: num(L.tp_in), unit: 'mg/L', n: 2 },
        { k: '生物池 DO', v: num(L.do_avg), unit: 'mg/L', n: 2, color: num(L.do_avg) != null && num(L.do_avg) < 1.2 ? 'var(--hud-warn)' : 'var(--hud-ok)' },
        { k: 'MLSS', v: num(L.mlss), unit: 'mg/L', n: 0 },
      ]} />
    </HudPanel>
    <HudPanel title={inTab === 'flow' ? '进水流量 / COD · 24h' : '进水氮磷 · 24h'} icon="wave" flex={1}
      ext={<HudSeg items={[{ k: 'flow', t: '水量/COD' }, { k: 'n', t: '氮磷' }]} value={inTab} onChange={setInTab} />} bodyStyle={{ padding: '6px 10px' }}>
      {!series ? <div className="hud-skel" style={{ flex: 1 }} /> : !series.inflow?.length ? <CompactEmpty title="近 24h 暂无监测数据" hint="物联测点接入后自动展示曲线" /> : <HudChart key={inTab} option={inTab === 'flow' ? inOpt : nOpt} />}
    </HudPanel>
    <HudPanel title="厂内工艺设备状态" icon="cpu" flex="none" ext={<span>运行/在册台账</span>} bodyStyle={{ height: 112 }}>
      {!ustats.length || !devTotal ? <div className="hud-empty">{ov ? '暂无设备统计' : '加载中…'}</div> : <div className="tw-dev">
        <div className="ring"><HudChart option={devOpt} height={96} />
          <div className="c"><b>{devTotal > 0 ? fmt((devMap.running || 0) / devTotal * 100, 1) : '--'}%</b><span>运行率</span></div></div>
        <div className="ls">{DEV_ST.map(([k, n, c]) => <div key={k}><span><i style={{ background: c }} />{n}</span><b style={{ color: c }}>{fmt(devMap[k] || 0, 0)}</b></div>)}
          <div className="sum" style={{ gridColumn: '1/3' }}>共 <b className="num" style={{ fontSize: 14, color: '#f8fafc' }}>{fmt(devTotal, 0)}</b> 台</div></div>
      </div>}
    </HudPanel>
    <HudPanel title="今日运行电耗与药耗" icon="zap" flex="none"
      ext={<span className="num">日规模累计 {todayCapRatio != null ? fmt(todayCapRatio, 1) + '%' : '--'}</span>}>
      <HudKv cols={3} items={[
        { k: '今日处理水量', v: todayInflow != null ? todayInflow / 10000 : null, unit: '万m³', n: 2 },
        { k: '今日用电量', v: num(today.power), unit: 'kWh', n: 0 },
        { k: '吨水电耗', v: num(today.kwh_t), unit: 'kWh/m³', n: 3, color: 'var(--hud-primary)' },
        { k: '除磷剂 PAC', v: todayPac, unit: 'kg', n: 0 },
        { k: '碳源投加', v: todayCarbon, unit: 'kg', n: 0 },
        { k: '吨水药耗', v: todayChemPerM3, unit: 'g/m³', n: 1 },
      ]} />
    </HudPanel>
  </>

  const rightCol = <>
    <HudPanel title="出水达标与负荷削减" icon="checkSq" flex="none"
      ext={<>{outTag}<HudSeg items={[{ k: 'now', t: '削减/限值' }, { k: '24h', t: '24h' }]} value={outTab} onChange={setOutTab} /></>}>
      {outTab === 'now' ? <>
        <div className="hud-bars">{outRows.map(x => <HudBar key={x.outCode} name={x.name} v={x.outV} limit={x.lim} unit="mg/L" n={x.dg} />)}</div>
        <table className="tw-red-tbl" aria-label="进出水污染负荷削减率对比">
          <thead><tr><th>指标</th><th>进水 → 出水 (mg/L)</th><th>去除率</th><th>削减负荷</th></tr></thead>
          <tbody>
            {outRows.map(x => <tr key={x.outCode}>
              <td><i style={{ display: 'inline-block', width: 6, height: 6, borderRadius: '50%', background: x.color, marginRight: 5, verticalAlign: 1 }} />{x.name}</td>
              <td className="num">{x.inV != null ? fmt(x.inV, x.dg === 3 ? 2 : 1) : '--'} → <span style={{ color: x.ratio != null && x.ratio > 100 ? 'var(--hud-danger)' : x.ratio != null && x.ratio >= 80 ? 'var(--hud-warn)' : '#f8fafc' }}>{x.outV != null ? fmt(x.outV, x.dg) : '--'}</span></td>
              <td className="num" style={{ color: x.removal == null ? '#7f9bb8' : x.removal < 0 ? 'var(--hud-danger)' : 'var(--hud-ok)', fontWeight: 600 }}>{x.removal != null ? fmt(x.removal, 1) + '%' : '--'}</td>
              <td className="num">{x.loadKgH != null ? fmt(x.loadKgH, x.loadDg) + ' kg/h' : '--'}</td>
            </tr>)}
          </tbody>
        </table>
      </> : !outOpt ? <div style={{ height: 220, display: 'flex' }}><CompactEmpty title="暂无 24h 数据" hint="在线水质仪接入后自动生成" /></div>
        : <div style={{ height: 220, display: 'flex', flexDirection: 'column' }}><HudChart key="out24" option={outOpt} /></div>}
    </HudPanel>
    <HudPanel title="AI 工艺优化建议" ai flex="none" ext={<HudTag c="ai">只读对照</HudTag>}>
      {!sg ? <div className="hud-skel" style={{ height: 126 }} /> : !loop ? <div className="hud-empty">{sg.error || '暂无控制建议'}</div> :
        <HudAiCard key={`${pid}-${loop.loop}`} title={loop.name} conf={loop.confidence}
          conclusion={`${loop.action} · ${loop.savingText}`}
          basis={`${loop.model || '控制模型'} · 准确率 ${loopAcc != null ? fmt(loopAcc * 100, 0) + '%' : '--'}`}
          tips={(loop.reasons || []).slice(0, 1)}>
          <HudKv cols={3} items={[
            { k: '当前设定', v: num(loop.current), unit: loop.unit, n: 2 },
            { k: 'AI 建议', v: num(loop.suggest), unit: loop.unit, n: 2, color: 'var(--hud-ai)' },
            { k: '预计节电', v: loopSaving, unit: '%', n: 1, color: loopSaving == null ? undefined : loopSaving >= 0 ? 'var(--hud-ok)' : 'var(--hud-orange)' },
          ]} />
        </HudAiCard>}
    </HudPanel>
    <HudPanel title="当前厂内预警" icon="alert" flex={1} ext={<span>未关闭 <b className="num" style={{ color: 'var(--hud-warn)' }}>{ov?.alarms?.length ?? '--'}</b> 条</span>}>
      <HudAlertList items={alarms} onItem={focusAlarmUnit} />
    </HudPanel>
  </>

  // 2D SCADA 模式保留轻量图例条；3D 模式图例由 Twin3D 内置单按钮控制
  const ctlBtns = [
    { k: 'l-water', t: '水线', dot: '#38bdf8' }, { k: 'l-sludge', t: '污泥回流', dot: '#fbbf24' }, { k: 'l-return', t: '内回流', dot: '#2dd4bf' },
    { k: 'tip', t: '点击构筑物查看测点' },
    { k: 'sep-view', sep: true },
    { k: 'panorama', t: hide ? '展开数据栏' : '全屏全景', icon: hide ? 'panelToggle' : 'maximize', on: hide, onClick: () => setHide(v => !v), title: hide ? '展开两侧数据栏' : '一键收起两侧面板，全屏观看工艺流程' },
  ]

  const bg = <div className={'tw-bg' + (hide ? ' full' : '')}>
    {mode === '2d' ? <div className="tw-2d"><ScadaPid key={pid} pid={pid} plant={plant} units={units} stats={ustats} latest={L} onDevices={setUnit} focusUnitId={focusUnitId} /></div>
      : !units.length ? <div className="tw-loading">孪生模型加载中…</div>
        : <Suspense fallback={<div className="tw-loading">三维引擎加载中…</div>}><Twin3D plant={plant} units={units} stats={ustats} latest={L} popupHost={popHost} anchors={anchors} focusUnitId={focusUnitId} onUnit={id => { if (id == null) setFocusUnitId(null) }} /></Suspense>}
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
            <CaliberPopover label="运行口径" title="交接班摘要与核算口径" align="left" width={390}>
              <div className="tw-caliber-meta">
                <span>污泥路线：<b>{plant.sludgeRoute || '--'}</b></span>
                <span>设计规模：<b>{capWan != null ? `${capWan} 万m³/d（${fmt(capH, 0)} m³/h）` : '--'}</b></span>
              </div>
              <div className="tw-shift-pop"><ShiftBrief pid={pid} /></div>
              <div className="tw-caliber-note">业务边界：上游管网泵站 → {plant.shortName || '本污水厂'} → 尾水排口（孪生只读态势展示，不下发控制指令）。</div>
              <div className="tw-caliber-note">核算口径：水力负荷率 = 实时进水 ÷ 设计小时能力；削减率 = (进水 − 出水) ÷ 进水；缺测项以 -- 示警。</div>
            </CaliberPopover>
          </>}
        </>} right={<>
          <HudSeg items={[{ k: '3d', t: '三维孪生' }, { k: '2d', t: '2D SCADA' }]} value={mode} onChange={m => { setMode(m); setUnit(null); setFocusUnitId(null) }} />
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
    </HudStage>

    {unit && mode === '2d' && <Drawer title={`${unit.name} · 设备清单`} width={640} onClose={() => setUnit(null)}>
      <HudKv cols={3} items={[
        { k: '工艺段', v: unit.stage },
        { k: '设备总数', v: ust ? num(ust.total) : null, n: 0 },
        { k: '平均健康度', v: ust ? num(ust.avgHealth) : null, n: 1 },
        { k: '运行', v: ust?.status ? (num(ust.status.running) ?? 0) : null, n: 0, color: 'var(--hud-ok)' },
        { k: '故障', v: ust?.status ? (num(ust.status.fault) ?? 0) : null, n: 0, color: 'var(--hud-danger)' },
        { k: '检修', v: ust?.status ? (num(ust.status.maintain) ?? 0) : null, n: 0, color: 'var(--hud-warn)' },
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
    </Drawer>}
  </>
}
