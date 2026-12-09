import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import L from 'leaflet'
import { useApi, TILE_URL } from '../../api'
import { useApp } from '../../ctx'
import { fmt } from '../../components/ui'
import { Icon, HudStage, HudCols, HudKpis, HudKpi, HudPanel, HudChart, HudKv, HudTag, HudRankBar, HudAiCard, HudDeepLink } from '../../components/hud'
import { ck } from './api'
import './cockpit.css'

// 城市数字孪生（A 范式：全屏 GIS + 两侧浮层）：厂-站-网-河一张图（详细设计 2.2）
// 数据：/cockpit/twin/summary（图层计数、片区内涝风险评分、厂站点位）、/cockpit/twin/layer（按视窗取要素，管网口径同 /network/geo）、
//      /cockpit/twin/plant/:id（汇水片区+上游主干管）、/cockpit/twin/replay（近72h 降雨/液位/超限帧）、/monitor/points/:id/series
// 渲染：Leaflet canvas，单次渲染要素 ≤ 8000（点要素优先，管网取剩余额度，按管径从大到小）
const BUDGET = 8000
const KPI_H = 96, GAP = 14, COL_W = 410, TL_BOTTOM = 58 // TL_BOTTOM：回放条底边让出全局 AI 提问条（bottom 18 + 高 44）
const minDiaOf = z => z <= 12 ? 800 : z <= 14 ? 400 : 0

const LAYERS = [
  { g: '厂站', k: 'plant', n: '污水厂', c: '#3ff2ff', cnt: s => s.plant },
  { g: '管网', k: 'WS', n: '污水管网', c: '#ffb547', line: 1, cnt: s => s.pipes?.WS && `${fmt(s.pipes.WS.km, 0)} km` },
  { g: '管网', k: 'YS', n: '雨水管网', c: '#2fb4ff', line: 1, cnt: s => s.pipes?.YS && `${fmt(s.pipes.YS.km, 0)} km` },
  { g: '设施', k: 'pump', n: '泵站', c: '#2ee6a6', cnt: s => s.pump },
  { g: '设施', k: 'storage', n: '调蓄池', c: '#b37feb', cnt: s => s.storage },
  { g: '设施', k: 'outfall', n: '排口', c: '#5ce1e6', cnt: s => s.outfall },
  { g: '设施', k: 'rural', n: '农污站', c: '#9be15d', cnt: s => s.rural },
  { g: '监测', k: 'river', n: '河道监测断面', c: '#5b8ff9', cnt: s => s.river },
  { g: '监测', k: 'monitor', n: '监测点', c: '#ffd666', cnt: s => s.monitor && `${s.online}/${s.monitor}` },
  { g: '监测', k: 'household', n: '排水户', c: '#ff9c6e', cnt: s => s.household },
  { g: '分析', k: 'zone', n: '内涝风险热力', c: '#ff4d4f', ai: 1 },
  { g: '分析', k: 'replay', n: '72h 超限回放', c: '#ff4d4f' },
]
const DEF_ON = { plant: 1, WS: 1, YS: 0, pump: 1, storage: 1, outfall: 0, rural: 0, river: 1, monitor: 0, household: 0, zone: 1, replay: 1 }
const POINT_LAYERS = ['pump', 'storage', 'outfall', 'rural', 'river', 'monitor', 'household']
const HH_MAX = 3000 // 排水户单次最多 3000，余量留给管网

const ST_C = { running: '#2ee6a6', standby: '#8aa', stopped: '#8aa', fault: '#ff4d4f', offline: '#ffc53d', maintain: '#ffc53d', normal: '#5ce1e6', silted: '#ffc53d', damaged: '#ff4d4f', online: null }
const HH_C = { 高: '#ff4d4f', 中: '#ffc53d', 低: '#2ee6a6' }
const PT_C = { level: '#ffd666', flow: '#36cfc9', quality: '#5b8ff9', rain: '#69b1ff', gas: '#ff85c0' }
const PT_N = { level: '液位', flow: '流量', quality: '水质', rain: '雨量', gas: '有毒气体' }
const PUMP_N = { sewage: '污水提升', rain: '雨水排涝', integrated: '一体化', storage: '调蓄池' }
const ST_N = { running: '运行', standby: '待机', stopped: '停机', fault: '故障', offline: '离线', maintain: '检修', normal: '正常', silted: '淤堵', damaged: '破损', online: '在线' }
const OUT_N = { rain: '雨水排口', cso: '合流溢流口', plant: '厂区排口' }
const cntText = (l, s) => { const v = l.cnt?.(s); return typeof v === 'number' ? fmt(v, 0) : (v ?? '') }
const heatC = h => h >= 75 ? '#ff4d4f' : h >= 45 ? '#ff8a3d' : h >= 20 ? '#ffc53d' : '#2ee6a6'
const heatCls = h => h >= 75 ? 'danger' : h >= 20 ? 'warn' : 'ok'
const gradeTag = g => <HudTag c={{ 高: 'red', 中: 'orange', 低: 'yellow', 正常: 'green' }[g] || 'gray'}>{g}</HudTag>

function pointStyle(layer, f) {
  switch (layer) {
    case 'pump': return { radius: 5, color: ST_C[f.status] || '#2ee6a6', fillColor: ST_C[f.status] || '#2ee6a6' }
    case 'storage': return { radius: 7, color: '#b37feb', fillColor: '#b37feb' }
    case 'outfall': return { radius: 3.5, color: ST_C[f.status] || '#5ce1e6', fillColor: ST_C[f.status] || '#5ce1e6' }
    case 'rural': return { radius: 3, color: ST_C[f.status] || '#9be15d', fillColor: f.status === 'running' ? '#9be15d' : ST_C[f.status] || '#9be15d' }
    case 'river': return { radius: 5, color: '#5b8ff9', fillColor: '#5b8ff9' }
    case 'monitor': return { radius: 3, color: PT_C[f.kind] || '#ffd666', fillColor: f.status === 'offline' ? '#555' : PT_C[f.kind] || '#ffd666' }
    case 'household': return { radius: 2.2, color: HH_C[f.status] || '#ff9c6e', fillColor: HH_C[f.status] || '#ff9c6e' }
    default: return { radius: 4, color: '#fff', fillColor: '#fff' }
  }
}

export default function CityTwin() {
  const { ver, setOrgId } = useApp()
  const go = useNavigate()
  const sumSt = useApi(() => ck.twinSummary(), [ver]), sum = sumSt.data
  const repSt = useApi(() => ck.twinReplay(72), [ver]), rep = repSt.data
  const [on, setOn] = useState(DEF_ON)
  const [view, setView] = useState(null) // { w,s,e,n,z }
  const [feats, setFeats] = useState({}) // layer -> list / lines
  const [loadingL, setLoadingL] = useState(false)
  const [layerErr, setLayerErr] = useState(null)
  const [sel, setSel] = useState(null) // { type, data }
  const [plantHL, setPlantHL] = useState(null) // twinPlant 返回
  const [frame, setFrame] = useState(null)
  const [playing, setPlaying] = useState(false)

  const el = useRef(), mapR = useRef(), groups = useRef({}), rend = useRef({}), overMk = useRef([])

  // ---------- 地图初始化 ----------
  useEffect(() => {
    const m = L.map(el.current, { preferCanvas: true, zoomControl: false, attributionControl: false, center: [31.33, 120.65], zoom: 11, minZoom: 9, maxZoom: 18, zoomSnap: 0.5 })
    L.tileLayer(TILE_URL(), { maxZoom: 18 }).addTo(m)
    L.control.zoom({ position: 'topright' }).addTo(m)
    ;[['zonePane', 350], ['netPane', 380], ['ptPane', 420], ['hlPane', 440], ['rpPane', 460], ['plantPane', 620]].forEach(([p, z]) => { m.createPane(p).style.zIndex = z })
    ;['zonePane', 'netPane', 'ptPane', 'hlPane', 'rpPane'].forEach(p => { rend.current[p] = L.canvas({ pane: p, padding: 0.3 }) })
    ;['zone', 'pipe', 'pt', 'hl', 'rp', 'plant'].forEach(k => { groups.current[k] = L.layerGroup().addTo(m) })
    mapR.current = m
    let tm
    const upd = () => { clearTimeout(tm); tm = setTimeout(() => { const b = m.getBounds(); setView({ w: b.getWest(), s: b.getSouth(), e: b.getEast(), n: b.getNorth(), z: m.getZoom() }) }, 250) }
    m.on('moveend', upd)
    const ro = new ResizeObserver(() => m.invalidateSize()); ro.observe(el.current)
    return () => { clearTimeout(tm); ro.disconnect(); m.remove() }
  }, [])

  // 组织切换 → 视野适配到厂站与片区
  useEffect(() => {
    const m = mapR.current; if (!m || !sum) return
    const pts = [...(sum.plants || []).map(p => [p.lat, p.lng]), ...(sum.zones || []).map(z => [z.lat, z.lng])].filter(p => p[0] && p[1])
    if (pts.length) m.fitBounds(L.latLngBounds(pts).pad(0.12), { maxZoom: 13, animate: false })
    const b = m.getBounds(); setView({ w: b.getWest(), s: b.getSouth(), e: b.getEast(), n: b.getNorth(), z: m.getZoom() })
    setSel(null); setPlantHL(null)
  }, [sum])

  // ---------- 视窗要素取数（≤ 8000） ----------
  const onKey = JSON.stringify(on)
  useEffect(() => {
    if (!view || !sum) return
    let alive = true
    const bb = { w: view.w, s: view.s, e: view.e, n: view.n }
    const pls = POINT_LAYERS.filter(k => on[k])
    setLoadingL(true); setLayerErr(null)
    Promise.all(pls.map(k => ck.twinLayer({ layer: k, ...bb, limit: k === 'household' ? HH_MAX : BUDGET }).then(r => [k, r.list || []])))
      .then(async res => {
        let used = res.reduce((s, [, l]) => s + l.length, 0)
        const out = Object.fromEntries(res)
        if (on.WS || on.YS) {
          const kind = on.WS && on.YS ? '' : on.WS ? 'WS' : 'YS'
          const r = await ck.twinLayer({ layer: 'pipe', ...bb, minDiameter: minDiaOf(view.z), kind, limit: Math.max(500, BUDGET - used) })
          out.pipe = r.lines || []; out.pipeTrunc = r.truncated; used += out.pipe.length
        }
        out.total = used
        if (alive) { setFeats(out); setLoadingL(false) }
      })
      .catch(e => alive && (setLayerErr(e.message), setLoadingL(false)))
    return () => { alive = false }
  }, [view, onKey, sum])

  const select = useCallback((type, data) => setSel({ type, data }), [])

  // ---------- 绘制：片区风险热力 ----------
  useEffect(() => {
    const g = groups.current.zone; if (!g) return
    g.clearLayers()
    if (!sum || !on.zone) return
    sum.zones.forEach(z => {
      if (!z.lat || !z.lng) return
      const r = Math.sqrt((z.areaKm2 || 4) / Math.PI) * 1000, c = heatC(z.heat)
      L.circle([z.lat, z.lng], { renderer: rend.current.zonePane, pane: 'zonePane', radius: r * 1.15, stroke: false, fillColor: c, fillOpacity: 0.08 + z.heat / 100 * 0.22 }).addTo(g)
      L.circle([z.lat, z.lng], { renderer: rend.current.zonePane, pane: 'zonePane', radius: r * 0.6, stroke: false, fillColor: c, fillOpacity: 0.1 + z.heat / 100 * 0.25 }).addTo(g)
        .on('click', () => select('zone', z))
    })
  }, [sum, on.zone])

  // ---------- 绘制：管网 + 点要素 ----------
  useEffect(() => {
    const gp = groups.current.pipe, gt = groups.current.pt; if (!gp) return
    gp.clearLayers(); gt.clearLayers()
    ;(feats.pipe || []).forEach(([id, kind, d, risk, c]) => {
      L.polyline([[c[1], c[0]], [c[3], c[2]]], { renderer: rend.current.netPane, pane: 'netPane', color: kind === 'YS' ? '#2fb4ff' : '#ffb547',
        weight: d >= 1500 ? 3.2 : d >= 800 ? 2.2 : d >= 400 ? 1.4 : 1, opacity: 0.75 })
        .on('click', e => { L.DomEvent.stop(e); select('pipe', { id, kind, d, risk, lat: c[1], lng: c[0] }) }).addTo(gp)
    })
    POINT_LAYERS.forEach(k => (feats[k] || []).forEach(f => {
      L.circleMarker([f.lat, f.lng], { renderer: rend.current.ptPane, pane: 'ptPane', weight: 1, fillOpacity: 0.85, opacity: 0.9, ...pointStyle(k, f) })
        .on('click', e => { L.DomEvent.stop(e); select(k, f) }).addTo(gt)
    }))
  }, [feats])

  // ---------- 绘制：污水厂 ----------
  useEffect(() => {
    const g = groups.current.plant; if (!g) return
    g.clearLayers()
    if (!sum || !on.plant) return
    const maxCap = Math.max(...sum.plants.map(p => p.capacity), 1)
    sum.plants.forEach(p => {
      const r = 7 + p.capacity / maxCap * 7, act = plantHL?.plant?.id === p.id
      const icon = L.divIcon({ className: '', iconSize: [r * 2, r * 2], iconAnchor: [r, r],
        html: `<div class="ck-pulse" style="width:${r * 2}px;height:${r * 2}px;color:${act ? '#fff' : '#3ff2ff'};background:radial-gradient(circle,#3ff2ff 0 35%,#3ff2ff55 36% 100%);box-shadow:0 0 14px #3ff2ff"></div>` })
      L.marker([p.lat, p.lng], { icon, pane: 'plantPane' }).addTo(g)
        .bindTooltip(p.shortName, { permanent: true, direction: 'right', offset: [r + 2, 0], className: 'ck-lbl', pane: 'plantPane' })
        .on('click', () => pickPlant(p))
    })
  }, [sum, on.plant, plantHL])

  // ---------- 选厂高亮：汇水片区 + 上游主干管 ----------
  const pickPlant = p => {
    select('plant', p)
    ck.twinPlant(p.id).then(d => setPlantHL({ ...d, geo: p })).catch(e => setPlantHL({ error: e.message, geo: p }))
  }
  useEffect(() => {
    const g = groups.current.hl, m = mapR.current; if (!g) return
    g.clearLayers()
    if (!plantHL || plantHL.error) return
    const R = rend.current.hlPane, pts = [[plantHL.geo.lat, plantHL.geo.lng]]
    plantHL.zones.forEach(z => {
      const r = Math.sqrt((z.areaKm2 || 4) / Math.PI) * 1000
      L.circle([z.lat, z.lng], { renderer: R, pane: 'hlPane', radius: r * 1.15, color: '#3ff2ff', weight: 2, dashArray: '6 6', fillColor: '#3ff2ff', fillOpacity: 0.06 }).addTo(g)
      L.marker([z.lat, z.lng], { pane: 'plantPane', icon: L.divIcon({ className: 'ck-zlbl', html: z.name, iconSize: [90, 18], iconAnchor: [45, 9] }) }).addTo(g)
      pts.push([z.lat + r / 111000, z.lng], [z.lat - r / 111000, z.lng])
    })
    plantHL.lines.forEach(([, d, c]) => L.polyline([[c[1], c[0]], [c[3], c[2]]], { renderer: R, pane: 'hlPane', color: '#3ff2ff', weight: d >= 1200 ? 3.5 : 2.4, opacity: 0.95, interactive: false }).addTo(g))
    m.flyToBounds(L.latLngBounds(pts).pad(0.08), { duration: 0.6 })
  }, [plantHL])

  // ---------- 72h 回放 ----------
  const nF = rep?.frames?.length || 0
  // 默认定位到最近一个有数据的整点（当前小时数据可能尚未入库）
  const lastF = useMemo(() => { const f = rep?.frames || []; for (let i = f.length - 1; i >= 0; i--) if (f[i].level > 0 || f[i].over.length || f[i].warn.length) return i; return f.length - 1 }, [rep])
  useEffect(() => { if (nF) setFrame(lastF) }, [rep])
  useEffect(() => {
    if (!playing || !nF) return
    const t = setInterval(() => setFrame(f => (f == null || f >= nF - 1) ? 0 : f + 1), 700)
    return () => clearInterval(t)
  }, [playing, nF])
  useEffect(() => {
    const g = groups.current.rp; if (!g) return
    g.clearLayers(); overMk.current = []
    if (!rep || !on.replay || frame == null) return
    const fr = rep.frames[frame]; if (!fr) return
    const R = rend.current.rpPane
    fr.warn.forEach(i => { const p = rep.points[i]
      L.circleMarker([p.lat, p.lng], { renderer: R, pane: 'rpPane', radius: 5, color: '#ffc53d', weight: 1, fillColor: '#ffc53d', fillOpacity: 0.8 })
        .on('click', e => { L.DomEvent.stop(e); select('rp', p) }).addTo(g) })
    fr.over.forEach(i => { const p = rep.points[i]
      const halo = L.circleMarker([p.lat, p.lng], { renderer: R, pane: 'rpPane', radius: 12, color: '#ff4d4f', weight: 2, fill: false, opacity: 0.8, interactive: false }).addTo(g)
      const mk = L.circleMarker([p.lat, p.lng], { renderer: R, pane: 'rpPane', radius: 6, color: '#fff', weight: 1, fillColor: '#ff4d4f', fillOpacity: 0.95 })
        .on('click', e => { L.DomEvent.stop(e); select('rp', p) }).addTo(g)
      overMk.current.push([mk, halo]) })
  }, [rep, frame, on.replay])
  // 超限点闪烁
  useEffect(() => {
    if (!on.replay) return
    let b = false
    const t = setInterval(() => { b = !b; overMk.current.forEach(([mk, h]) => { mk.setStyle({ fillOpacity: b ? 0.25 : 0.95 }); h.setStyle({ opacity: b ? 0.1 : 0.8 }); h.setRadius(b ? 16 : 12) }) }, 480)
    return () => clearInterval(t)
  }, [on.replay])

  const fr = rep?.frames?.[frame]
  const tlOpt = useMemo(() => rep && {
    grid: { left: 34, right: 34, top: 22, bottom: 20 }, legend: { top: 0, left: 'center', textStyle: { color: '#9cc9f0', fontSize: 11 }, itemWidth: 10, itemHeight: 6 },
    tooltip: { trigger: 'axis' },
    xAxis: { type: 'category', data: rep.frames.map(f => f.t), axisLabel: { color: '#7fb0dd', fontSize: 10, interval: 11 } },
    yAxis: [{ type: 'value', axisLabel: { fontSize: 10 } },
      { type: 'value', splitLine: { show: false }, minInterval: 1, axisLabel: { fontSize: 10 } }],
    series: [
      { name: '平均降雨(mm)', type: 'bar', barWidth: '60%', itemStyle: { color: '#69b1ff' }, data: rep.frames.map(f => f.rain),
        markLine: frame == null ? undefined : { symbol: 'none', silent: true, animation: false, lineStyle: { color: '#3ff2ff', width: 2 }, label: { show: false }, data: [{ xAxis: frame }] } },
      { name: '超限监测点', type: 'line', yAxisIndex: 1, smooth: true, symbol: 'none', lineStyle: { color: '#ff4d4f', width: 2 }, itemStyle: { color: '#ff4d4f' }, areaStyle: { color: 'rgba(255,77,79,.12)' }, data: rep.frames.map(f => f.over.length) },
      { name: '预警(≥80%)', type: 'line', yAxisIndex: 1, smooth: true, symbol: 'none', lineStyle: { color: '#ffc53d', width: 1.5 }, itemStyle: { color: '#ffc53d' }, data: rep.frames.map(f => f.warn.length) },
    ],
  }, [rep, frame])
  const onTl = useCallback(p => { if (p?.dataIndex != null) { setPlaying(false); setFrame(p.dataIndex) } }, [])

  const s = sum?.counts || {}
  const zones = sum?.zones || []
  const hi = zones.filter(z => z.grade === '高')
  const zoneById = useMemo(() => Object.fromEntries(zones.map(z => [z.id, z])), [sum])
  const pipeKm = k => sum?.counts?.pipes?.[k]?.km
  const flyZone = z => { select('zone', z); mapR.current?.flyTo([z.lat, z.lng], 13.5, { duration: 0.6 }) }
  const errBox = t => <div className="hud-empty" style={{ color: 'var(--hud-danger)' }}>{t}</div>

  const left = <>
    <HudPanel title="图层" icon="layers" flex={1.5} ext={<span>点位按视窗加载 ≤ {BUDGET}</span>}>
      {sumSt.error ? errBox('加载失败：' + sumSt.error) : !sum ? <div className="hud-skel" style={{ height: 200 }} /> :
        <div className="ck-tree">
          {[...new Set(LAYERS.map(l => l.g))].map(g => <div key={g} className="ck-tree-g"><div className="gt">{g}</div>
            {LAYERS.filter(l => l.g === g).map(l => <label key={l.k} className={'ck-tree-i' + (on[l.k] ? ' on' : '')}>
              <input type="checkbox" checked={!!on[l.k]} onChange={() => setOn(o => ({ ...o, [l.k]: o[l.k] ? 0 : 1 }))} />
              <i className={l.line ? 'ln' : ''} style={{ background: l.c }} /><span>{l.n}{l.ai && <HudTag c="ai">AI</HudTag>}</span>
              <b>{cntText(l, s)}</b>
            </label>)}</div>)}
        </div>}
    </HudPanel>
    <HudPanel title="片区内涝风险 Top" icon="cloudRain" flex={1} ext={<span>点击定位</span>}>
      <HudRankBar items={sum ? zones.slice(0, 6).map(z => ({ id: z.id, name: z.name, v: z.score, c: heatCls(z.heat) })) : null}
        n={1} limit={6} empty="暂无片区" onItem={x => zoneById[x.id] && flyZone(zoneById[x.id])} />
    </HudPanel>
  </>

  const right = <Detail sel={sel} sum={sum} hi={hi} plantHL={plantHL} fr={fr}
    onEnter={p => { setOrgId(p.orgId); go('/wwtp/twin') }} onClear={() => { setSel(null); setPlantHL(null) }} />

  return <HudStage bg={<div className="ck-map-wrap ck-twin-map"><div ref={el} className="ck-map map-dark" /></div>}>
    <div className="ck-ov-kpis">
      <HudKpis>
        <HudKpi k="污水厂" icon="factory" v={s.plant} n={0} unit="座" sub="厂站图层" />
        <HudKpi kind="dual" k="排水管网" icon="pipe" sv={[{ k: '污水管', v: pipeKm('WS'), unit: 'km', n: 0 }, { k: '雨水管', v: pipeKm('YS'), unit: 'km', n: 0 }]} />
        <HudKpi kind="dual" k="泵站 / 调蓄池" icon="pump" sv={[{ k: '泵站', v: s.pump, unit: '座', n: 0 }, { k: '调蓄池', v: s.storage, unit: '座', n: 0 }]} />
        <HudKpi kind="gauge" k="监测点在线" icon="activity" v={s.online} n={0} unit="个"
          pct={s.monitor ? s.online / s.monitor * 100 : 0} sub={s.monitor ? `共 ${fmt(s.monitor, 0)} 个 · 在线率 ${fmt(s.online / s.monitor * 100, 1)}%` : ''} />
        <HudKpi k="高风险片区" icon="alert" v={sum ? hi.length : null} n={0} unit="个" glow={hi.length ? 'danger' : null}
          color={hi.length ? 'var(--hud-danger)' : undefined} sub={sum ? `共 ${zones.length} 个汇水片区` : ''} />
      </HudKpis>
    </div>

    <HudCols top={KPI_H + GAP} width={COL_W} left={left} right={right} />

    {/* 顶部渲染状态（两列之间居中） */}
    <div className="ck-float" style={{ top: KPI_H + GAP, left: '50%', transform: 'translateX(-50%)' }}>
      <div className="ck-tw-status">
        <span>缩放 <b>{view ? view.z.toFixed(1) : '--'}</b></span>
        <span>管径 ≥ <b>{view ? minDiaOf(view.z) : '--'}</b> mm</span>
        <span>渲染要素 <b>{fmt(feats.total, 0)}</b> / {BUDGET}</span>
        {loadingL && <span>加载中…</span>}
        {layerErr && <span className="er">图层加载失败：{layerErr}</span>}
        {feats.pipeTrunc && <span>管网已按管径截取，放大查看更多</span>}
      </div>
    </div>

    {/* 底部 72h 回放：位于两列之间、AI 提问条上方 */}
    <div className="ck-float" style={{ left: COL_W + 32, right: COL_W + 32, bottom: TL_BOTTOM, height: 176 }}>
      <HudPanel style={{ height: '100%' }} bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 6, overflow: 'hidden', padding: '10px 14px' }}>
        <div className="ck-tl-ctl">
          <button className="hud-btn sm" onClick={() => setPlaying(p => !p)} disabled={!nF}><Icon n={playing ? 'pause' : 'play'} s={13} />{playing ? '暂停' : '播放'}</button>
          <div className="ck-tl-t">回放时刻<b>{fr?.t || '--'}</b></div>
          <div className="ck-tl-t">超限 / 预警<b><em style={{ color: 'var(--hud-danger)' }}>{fr ? fr.over.length : '--'}</em> / <em style={{ color: 'var(--hud-warn)' }}>{fr ? fr.warn.length : '--'}</em></b></div>
          <div className="ck-tl-t">降雨 · 液位/限值<b>{fr ? `${fmt(fr.rain, 2)} mm · ${fmt(fr.level * 100, 0)}%` : '--'}</b></div>
          <input type="range" className="ck-range" min={0} max={Math.max(0, nF - 1)} value={frame ?? 0} onChange={e => { setPlaying(false); setFrame(+e.target.value) }} />
        </div>
        {repSt.error ? errBox('回放数据加载失败：' + repSt.error) : !rep ? <div className="hud-skel" style={{ flex: 1 }} /> :
          !nF ? <div className="hud-empty">近 72 小时无监测数据</div> : <HudChart option={tlOpt} onClick={onTl} />}
      </HudPanel>
    </div>
  </HudStage>
}

// ---------- 右侧详情（A 范式右栏） ----------
// 详情面板与字段行放在模块级：避免渲染期新建组件类型导致子树（含 PtSeries 请求）在回放播放时反复重挂载
const F = ({ k, children }) => <div className="ck-f"><span>{k}</span><b>{children}</b></div>
function DP({ title, icon, sub, children, ai, onClose }) {
  return <HudPanel title={title} icon={icon} ai={ai} flex={1}
    ext={<>{sub && <span>{sub}</span>}{onClose && <span className="ck-x" onClick={onClose} title="关闭"><Icon n="x" s={14} /></span>}</>}>{children}</HudPanel>
}
function Detail({ sel, sum, hi, plantHL, fr, onEnter, onClear }) {

  if (!sel) {
    if (!sum) return <DP onClose={sel ? onClear : null} title="城市排水态势" icon="map"><div className="hud-skel" style={{ height: 160 }} /></DP>
    const z = sum.zones, c = sum.counts
    const top = z.slice(0, 3)
    const conf = c.monitor ? Math.min(0.92, 0.55 + 0.4 * c.online / c.monitor) : 0.5
    const over = fr?.over?.length
    return <DP onClose={sel ? onClear : null} title="城市排水态势" icon="map">
      <HudKv cols={2} items={[
        { k: '汇水片区', v: z.length, unit: '个', n: 0 },
        { k: `超限点 ${fr ? fr.t.slice(6) : ''}`, v: over, unit: '个', n: 0, color: over ? 'var(--hud-danger)' : undefined },
      ]} />
      {z.length ? <HudAiCard title="内涝风险研判" conf={conf} style={{ marginTop: 12 }}
        conclusion={`${top.map(x => x.name).join('、')} 内涝风险相对最高，${hi.length} 个片区列为高风险，需在下次降雨前重点关注。`}
        basis={[sum.formula, `排名第一 ${top[0].name}：管段平均风险 ${fmt(top[0].avgRisk, 1)}，高风险管段 ${top[0].highRisk}/${top[0].segments} 段，近72h 液位峰值达限值 ${fmt(top[0].levelPeak * 100, 0)}%`,
          `监测点在线率 ${fmt(c.online / c.monitor * 100, 1)}%，置信度据此折算`].filter(Boolean).join('；')}
        tips={['高风险片区雨前开展管道疏通与检查井清掏', '对应泵站预降液位、调蓄池腾空', '在一体化调度生成预案草稿，人工确认后下发']} />
        : <div className="hud-empty">暂无片区数据</div>}
      <div className="ck-note" style={{ marginTop: 10 }}>点击地图上的厂站、设施、管段或片区查看详情；选中污水厂高亮其汇水片区与上游主干管。</div>
    </DP>
  }
  const { type, data: d } = sel

  if (type === 'plant') {
    const h = plantHL?.geo?.id === d.id ? plantHL : null, st = h?.stats, lt = h?.latest || {}
    return <DP onClose={sel ? onClear : null} title={d.name} icon="factory" sub="污水厂">
      <F k="设计规模">{d.capacity} 万m³/d</F><F k="所在区域">{d.district || '--'}</F><F k="工艺">{d.process || '--'}</F>
      {!h ? <div className="hud-skel" style={{ height: 120, marginTop: 10 }} /> : h.error ? <div className="hud-empty" style={{ color: 'var(--hud-danger)' }}>{h.error}</div> : <>
        <div style={{ margin: '10px 0' }}><HudKv cols={3} items={[
          { k: '汇水片区', v: h.zones.length, n: 0 }, { k: '管网', v: st.pipeKm, unit: 'km', n: 0 }, { k: '泵站/调蓄', v: st.pumps, n: 0 },
          { k: '排口', v: st.outfalls, n: 0 }, { k: '排水户', v: st.households, n: 0 }, { k: '农污站', v: st.rural, n: 0 },
        ]} /></div>
        <div className="ck-sub">实时进出水</div>
        <F k="进水流量">{fmt(lt.inflow, 0)} m³/h</F>
        <F k="出水 COD / 氨氮">{fmt(lt.cod_out, 1)} / {fmt(lt.nh3_out, 2)} mg/L</F>
        <F k="出水 TN / TP">{fmt(lt.tn_out, 1)} / {fmt(lt.tp_out, 2)} mg/L</F>
        <F k="未关闭预警">{st.openAlarms} 条</F>
        <div className="ck-note" style={{ margin: '6px 0' }}>地图已高亮其 {h.zones.length} 个汇水片区及 {fmt(h.lines.length, 0)} 段上游主干管（≥600mm 污水/合流）</div>
      </>}
      <div className="ck-acts"><button className="hud-btn sm" onClick={() => onEnter(d)}><Icon n="layers" s={13} />进入厂级孪生</button></div>
    </DP>
  }
  if (type === 'zone') {
    const conf = Math.min(0.9, 0.6 + Math.min(d.segments, 1500) / 1500 * 0.25)
    return <DP onClose={sel ? onClear : null} title={d.name} icon="cloudRain" sub={d.plantName}>
      <HudKv cols={3} items={[{ k: '风险评分', v: d.score, n: 1, color: heatC(d.heat) }, { k: '等级', v: gradeTag(d.grade) }, { k: '热力', v: d.heat, n: 0 }]} />
      <div style={{ marginTop: 8 }}>
        <F k="片区面积">{fmt(d.areaKm2, 2)} km²</F><F k="所属区域">{d.district || '--'}</F>
        <F k="管网长度">{fmt(d.pipeKm, 1)} km（{fmt(d.segments, 0)} 段）</F>
        <F k="管段平均风险">{fmt(d.avgRisk, 1)}</F><F k="高风险管段(≥70)">{fmt(d.highRisk, 0)} 段 · {fmt(d.highRisk / d.segments * 100, 1)}%</F>
        <F k="近72h 液位峰值/限值">{fmt(d.levelPeak * 100, 0)}%</F>
      </div>
      <HudAiCard title="片区内涝风险" conf={conf} style={{ marginTop: 12 }}
        conclusion={`${d.name}内涝风险${d.grade === '正常' ? '处于正常水平' : '等级为「' + d.grade + '」'}，评分 ${fmt(d.score, 1)}。`}
        basis={`管段平均风险 ${fmt(d.avgRisk, 1)}（权重 0.6）；高风险管段占比 ${fmt(d.highRisk / d.segments * 100, 1)}%（权重 0.25）；近72h 检查井液位峰值达限值 ${fmt(d.levelPeak * 100, 0)}%（权重 0.15）`}
        tips={d.grade === '高' || d.grade === '中' ? ['安排高风险管段 CCTV 检测与疏通', '雨前对片区检查井液位加密监测', '生成巡检工单草稿，待人工确认派发'] : ['保持常规巡检频次']} />
    </DP>
  }
  if (type === 'pipe') return <DP onClose={sel ? onClear : null} title={`管段 #${d.id}`} icon="pipe" sub={d.kind === 'YS' ? '雨水管' : d.kind === 'WS' ? '污水管' : '合流管'}>
    <F k="管径">DN{d.d}</F><F k="风险评分"><span style={{ color: heatC(d.risk) }}>{fmt(d.risk, 1)}</span></F>
    <div className="ck-acts"><HudDeepLink inline to="/drainage/network" params={{ id: d.id }}>管段明细与 CCTV 缺陷</HudDeepLink></div>
  </DP>
  if (type === 'monitor' || type === 'river' || type === 'rp') return <DP onClose={sel ? onClear : null} title={d.name} icon="activity" sub={PT_N[d.kind] || '监测点'}>
    {type !== 'rp' && <F k="最新值">{fmt(d.x, 2)}</F>}
    {type === 'rp' && <F k="限值">{d.limit} {d.unit}</F>}
    <div className="ck-sub">近 72 小时曲线</div>
    <div style={{ height: 220, display: 'flex', flexDirection: 'column' }}><PtSeries id={d.id} /></div>
  </DP>
  const T = { pump: '泵站', storage: '调蓄池', outfall: '排口', rural: '农污站', household: '排水户' }[type]
  return <DP onClose={sel ? onClear : null} title={d.name} icon={type === 'pump' || type === 'storage' ? 'pump' : 'pin'} sub={T}>
    {type === 'pump' || type === 'storage' ? <><F k="类型">{PUMP_N[d.kind] || d.kind}</F><F k="状态">{ST_N[d.status] || d.status}</F><F k="规模">{fmt(d.x, 0)} m³/h</F></> : null}
    {type === 'outfall' ? <><F k="类型">{OUT_N[d.kind] || d.kind}</F><F k="状态">{ST_N[d.status] || d.status}</F><F k="旱天出流">{d.x ? <span style={{ color: 'var(--hud-danger)' }}>有</span> : '无'}</F></> : null}
    {type === 'rural' ? <><F k="工艺">{d.kind}</F><F k="状态">{ST_N[d.status] || d.status}</F><F k="规模">{fmt(d.x, 0)} t/d</F></> : null}
    {type === 'household' ? <><F k="行业">{d.kind}</F><F k="风险等级">{d.status}</F><F k="日排水量">{fmt(d.x, 1)} m³/d</F></> : null}
    <F k="坐标">{d.lng?.toFixed(5)}, {d.lat?.toFixed(5)}</F>
  </DP>
}

function PtSeries({ id }) {
  const st = useApi(() => ck.pointSeries(id, 72), [id]), d = st.data
  if (st.error) return <div className="hud-empty" style={{ color: 'var(--hud-danger)' }}>{st.error}</div>
  if (!d) return <div className="hud-skel" style={{ flex: 1 }} />
  if (!d.series?.length) return <div className="hud-empty">近 72 小时无数据</div>
  const lim = d.point?.limit
  return <HudChart option={{
    grid: { left: 40, right: 12, top: 24, bottom: 22 }, tooltip: { trigger: 'axis' },
    xAxis: { type: 'time', axisLabel: { fontSize: 10, formatter: '{MM}-{dd}' } },
    yAxis: { type: 'value', name: d.point?.unit, scale: true, axisLabel: { fontSize: 10 } },
    series: [{ type: 'line', showSymbol: false, smooth: true, data: d.series.map(r => [r.ts, r.value]), lineStyle: { color: '#38bdf8' }, areaStyle: { color: 'rgba(56,189,248,.12)' },
      markLine: lim > 0 ? { silent: true, symbol: 'none', lineStyle: { color: '#f87171', type: 'dashed' }, label: { color: '#f87171', formatter: '限值 ' + lim, position: 'insideEndTop' }, data: [{ yAxis: lim }] } : undefined }],
  }} />
}
