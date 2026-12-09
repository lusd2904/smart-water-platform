// 管网一张图（T23 A 范式）：全屏地图 + HUD 浮层。视窗 bbox + 缩放分级加载，污水/雨水/风险着色，泵站排口，管段上下游追溯
// T24：地图由 Leaflet 迁到 MapLibre 三维底座（components/map3d）；管网改用 /api/netgeo/lines（按拓扑串链，干管不再断开）。
// netgeo 返回的是整链（链 id，非单段 id），追溯需要单段 id：点击时按点击位置查 /network/geo 小窗口，取最近一段再调 trace。
import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { fmt } from '../../components/ui'
import { HudStage, HudCols, HudPanel, HudKpis, HudKpi, HudKv, HudSeg, HudTag, HudAlertList, HudAiCard, HudChart, HudDeepLink, Icon } from '../../components/hud'
import { useApi } from '../../api'
import { api, dapi } from './api'
import { MiniPager, aiProps, NET_COLOR, KIND_NET, PUMP_KIND, PUMP_STATUS, OUT_KIND, riskColor, riskTag, pieOpt, barOpt, dateLabel, useToast, GRADE_COLOR } from './common'
import Map3D from '../../components/map3d/Map3D'
import { useMap3D } from '../../components/map3d/useMap3D'
import { addLineLayer, addPointLayer, startFlow, bindInteraction, linesToFC, setData, setVisible, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { useNetLines, useManholes, minDiaOf, MANHOLE_MIN_Z, MANHOLE_STATUS, manholesToFC, addPlainLine, lineFeature, kindFilter } from './geo3d'
import './drainage.css'
import './drainage-hud.css'

const PR_C = { P1: 'red', P2: 'orange', P3: 'yellow' }
const GRADE_LV = { A: 4, B: 4, C: 3, D: 1 }
const GRADE_TAG = { A: 'green', B: 'blue', C: 'yellow', D: 'red' }
const pumpColor = s => s === 'fault' ? '#ff4d4f' : s === 'standby' ? '#7a9ab8' : '#2ee6a6'

// 点到线段距离（度，经度按纬度余弦缩放）
function distToSeg(px, py, x1, y1, x2, y2, k) {
  const ax = (x1 - px) * k, ay = y1 - py, bx = (x2 - px) * k, by = y2 - py
  const dx = bx - ax, dy = by - ay, l2 = dx * dx + dy * dy
  const t = l2 ? Math.max(0, Math.min(1, -(ax * dx + ay * dy) / l2)) : 0
  return Math.hypot(ax + t * dx, ay + t * dy)
}

export default function Network() {
  const { geo, info, load: loadNet } = useNetLines()
  const { list: mhList, truncated: mhTrunc, load: loadMh } = useManholes()
  const onView = useCallback(v => { loadNet(v); loadMh(v) }, [loadNet, loadMh])
  const m = useMap3D({ zoom: 11, onViewport: onView })
  const { map, ml, ready } = m
  const stats = useApi(() => api.netStats(), [])
  const [mode, setMode] = useState('kind')
  const [show, setShow] = useState({ WS: true, YS: true, pump: true, out: true, mh: true })
  const [fac, setFac] = useState(null)
  const [sel, setSel] = useState(null) // { id, trace, lngLat }
  const [riskPage, setRiskPage] = useState(1)
  const risk = useApi(() => api.segments({ sort: 'risk', page: riskPage, size: 7 }), [riskPage])
  const health = useApi(() => dapi.netHealth(), [])
  const [chartTab, setChartTab] = useState('len')
  const [rightTab, setRightTab] = useState('top')
  const [zoneSel, setZoneSel] = useState(null)
  const [repPage, setRepPage] = useState(1)
  const [repVer, setRepVer] = useState(0)
  const rep = useApi(() => dapi.repairCandidates({ page: repPage, size: 6, zoneId: zoneSel?.zoneId || '' }), [repPage, zoneSel?.zoneId, repVer])
  const [checked, setChecked] = useState({})
  const [busy, setBusy] = useState(false)
  const [toast, say] = useToast()
  const act = useRef({}), lowRef = useRef(false), hdRef = useRef(null), showRef = useRef(show)
  const pickCtl = useRef(null), popRef = useRef(null), fitted = useRef(false)
  lowRef.current = m.lowEnd; hdRef.current = health.data; showRef.current = show

  // 图层只建一次（数据为空），之后只 setData / setPaintProperty；交互统一 bindInteraction
  useEffect(() => {
    if (!ready || !map || !ml) return
    const line = addLineLayer(map, 'net', { data: EMPTY_FC, flow: true })
    // 透明加宽的命中层：细线不易点中
    if (!map.getLayer('net-hit')) map.addLayer({ id: 'net-hit', type: 'line', source: 'net', layout: { 'line-cap': 'round', 'line-join': 'round' }, paint: { 'line-color': '#000000', 'line-width': 12, 'line-opacity': 0.01 } })
    addPointLayer(map, 'zones', { data: EMPTY_FC, color: ['get', 'color'], radius: ['get', 'r'], opacity: 0.28, strokeColor: ['get', 'color'], strokeWidth: ['get', 'w'] })
    addPlainLine(map, 'trace-glow', { color: '#3ff2ff', width: 9, opacity: 0.25 })
    addPlainLine(map, 'trace-line', { color: '#3ff2ff', width: 3.5, opacity: 1, dash: [2, 1.6] })
    addPlainLine(map, 'trace-seg', { color: '#ffffff', width: 7, opacity: 1 })
    addPointLayer(map, 'manholes', { data: EMPTY_FC, color: ['get', 'c'], radius: ['get', 'r'], strokeColor: '#021028', strokeWidth: 0.8, opacity: 0.9 })
    addPointLayer(map, 'pumps', { data: EMPTY_FC, color: ['get', 'c'], radius: ['interpolate', ['linear'], ['zoom'], 10, 3.2, 14, 7], strokeColor: '#021028', strokeWidth: 1, opacity: 1 })
    addPointLayer(map, 'outs', { data: EMPTY_FC, color: ['get', 'c'], radius: ['interpolate', ['linear'], ['zoom'], 10, 2.6, 14, 6], strokeColor: ['get', 'sc'], strokeWidth: 1.2, opacity: 0.95 })
    addPointLayer(map, 'trace-pts', { data: EMPTY_FC, color: ['get', 'c'], radius: ['get', 'r'], strokeColor: ['get', 'sc'], strokeWidth: 2, opacity: 1 })
    popRef.current = new ml.Popup({ closeButton: false, closeOnClick: false, offset: 10, className: 'm3d-tt', maxWidth: '320px' })
    const stopFlow = startFlow(map, line.flowId, { enabled: () => !lowRef.current })
    const offs = [
      bindInteraction(map, ml, ['net-hit'], { onClick: (f, ll) => act.current.pickAt?.(ll) }),
      bindInteraction(map, ml, ['zones'], {
        tip: f => {
          const z = hdRef.current?.zones?.find(x => x.zoneId === f.properties.zoneId); if (!z) return null
          const gc = GRADE_COLOR[z.grade] || '#8aa'
          return `<b>${escapeHtml(z.zone)}</b>（${escapeHtml(z.plant)}）<br/>健康指数 <b style="color:${gc}">${fmt(z.score, 0)} · ${escapeHtml(z.grade)}级</b><br/>缺陷密度 ${fmt(z.density, 1)} 处/km · 平均风险 ${fmt(z.avgRisk, 0)}<br/>待修复 ${fmt(z.repairKm, 1)} km`
        },
        onClick: f => { const z = hdRef.current?.zones?.find(x => x.zoneId === f.properties.zoneId); if (z) act.current.pickZone?.(z) },
      }),
      bindInteraction(map, ml, ['pumps'], { tip: f => { const p = f.properties; return `${escapeHtml(p.name)}<br/>${escapeHtml(PUMP_KIND[p.kind] || p.kind)} · ${escapeHtml(PUMP_STATUS[p.status] || p.status)} · 前池 ${escapeHtml(p.level)}m` } }),
      bindInteraction(map, ml, ['outs'], { tip: f => { const o = f.properties; return `${escapeHtml(o.code)} · ${escapeHtml(OUT_KIND[o.kind] || o.kind)}<br/>${escapeHtml(o.river)}${o.dryFlow === true || o.dryFlow === 'true' ? '<br/><b style="color:#ff4d4f">晴天出流·疑似混接</b>' : ''}` } }),
      bindInteraction(map, ml, ['manholes'], { tip: f => { const h = f.properties; return `${escapeHtml(h.code)} · ${escapeHtml(h.kind)}<br/>${escapeHtml(MANHOLE_STATUS[h.status] || h.status)}${h.depth != null && h.depth !== 'null' ? ` · 井深 ${escapeHtml(h.depth)}m` : ''}` } }),
      bindInteraction(map, ml, ['trace-pts'], { tip: f => f.properties.tip || null }),
    ]
    return () => { stopFlow(); offs.forEach(f => f()); popRef.current?.remove(); popRef.current = null; pickCtl.current?.abort() }
  }, [ready, map, ml])

  // 管线数据 + 泵站/排口（首次返回即取，后续不覆盖，同原页面）
  useEffect(() => {
    if (!ready || !map || !geo) return
    setData(map, 'net', linesToFC(geo.lines))
    setFac(f => f || { pumps: geo.pumps || [], outfalls: geo.outfalls || [] })
  }, [ready, map, geo])

  useEffect(() => {
    if (!ready || !map || !fac) return
    setData(map, 'pumps', fc(fac.pumps.filter(p => p.lng && p.lat).map(p => pointFeature(p.lng, p.lat, { c: pumpColor(p.status), name: p.name, kind: p.kind, status: p.status, level: p.level }))))
    setData(map, 'outs', fc(fac.outfalls.filter(o => o.lng && o.lat).map(o => pointFeature(o.lng, o.lat, { c: o.dryFlow ? '#ff4d4f' : o.kind === 'plant' ? '#b37feb' : '#3ff2ff', sc: o.dryFlow ? '#ffffff' : '#021028', code: o.code, kind: o.kind, river: o.river, dryFlow: !!o.dryFlow }))))
    if (!fitted.current) {
      fitted.current = true
      const pts = [...fac.pumps, ...fac.outfalls].filter(p => p.lng && p.lat).map(p => [p.lng, p.lat])
      if (pts.length) m.fitPoints(pts)
    }
    // eslint-disable-next-line
  }, [ready, map, fac])

  // 检查井（z≥15 才有数据）
  useEffect(() => {
    if (!ready || !map) return
    setData(map, 'manholes', manholesToFC(mhList))
  }, [ready, map, mhList])

  // 图层开关
  useEffect(() => {
    if (!ready || !map) return
    ;['net-base', 'net-flow', 'net-hit'].forEach(i => map.getLayer(i) && map.setFilter(i, kindFilter(show)))
    setVisible(map, 'pumps', show.pump)
    setVisible(map, 'outs', show.out)
    setVisible(map, 'manholes', show.mh)
  }, [ready, map, show])

  // 着色模式：类型 / 风险 / 片区健康（管线底色表达式）
  useEffect(() => {
    if (!ready || !map || !map.getLayer('net-base')) return
    const color = mode === 'kind' ? ['match', ['get', 'kind'], ...Object.entries(NET_COLOR).flat(), '#8aa']
      : mode === 'risk' ? ['step', ['get', 'risk'], riskColor(0), 40, riskColor(40), 70, riskColor(70), 85, riskColor(85)]
      : '#5b7a99'
    map.setPaintProperty('net-base', 'line-color', color)
    map.setPaintProperty('net-base', 'line-opacity', mode === 'health' ? 0.25 : mode === 'risk' ? ['case', ['<', ['get', 'risk'], 40], 0.45, 0.8] : 0.72)
    setVisible(map, 'net-flow', mode === 'kind')
  }, [ready, map, mode])

  // 片区健康着色：圆圈大小=管长，颜色=健康等级
  useEffect(() => {
    if (!ready || !map) return
    if (mode !== 'health' || !health.data) { setData(map, 'zones', EMPTY_FC); return }
    const zs = health.data.zones, maxL = Math.max(...zs.map(z => z.lengthKm), 1)
    setData(map, 'zones', fc(zs.map(z => pointFeature(z.lng, z.lat, { zoneId: z.zoneId, color: GRADE_COLOR[z.grade] || '#8aa', r: 10 + 22 * Math.sqrt(z.lengthKm / maxL), w: zoneSel?.zoneId === z.zoneId ? 3 : 1.5 }))))
  }, [ready, map, mode, health.data, zoneSel?.zoneId])

  const pickZone = z => {
    setZoneSel(s => s?.zoneId === z.zoneId ? null : z); setRepPage(1); setChecked({}); setRightTab('plan')
    if (map) m.flyTo([z.lng, z.lat], Math.max(map.getZoom(), 12.5))
  }
  const repList = rep.data?.list || []
  const nChecked = Object.values(checked).filter(Boolean).length
  // 写操作（一键派单）：生成修复工单草稿，需在业务系统人工确认后派发
  const genPlan = () => {
    const ids = Object.entries(checked).filter(([, v]) => v).map(([k]) => +k)
    if (!ids.length) return
    setBusy(true)
    dapi.repairPlan(ids).then(ws => { say(`已生成 ${ws.length} 张修复工单草稿（${ws.map(w => w.code).join('、')}），请在业务系统「我的工作」人工确认后派发`); setChecked({}); setRepVer(v => v + 1) })
      .catch(e => say('生成失败：' + e.message, true)).finally(() => setBusy(false))
  }

  // 选中管段 → 追溯
  const pick = useCallback((id, lngLat) => {
    setSel({ id, lngLat, trace: null })
    api.trace(id).then(t => setSel(s => s?.id === id ? { ...s, trace: t } : s)).catch(e => setSel(s => s?.id === id ? { ...s, err: e.message } : s))
  }, [])

  // 点击管线 → 查点击处小窗口内的单段（/network/geo），取最近一段再追溯
  const pickAt = useCallback(async ll => {
    if (!map) return
    const z = map.getZoom(), tol = 8 * 360 / (512 * Math.pow(2, z)), k = Math.cos(ll.lat * Math.PI / 180), box = tol * 1.5
    pickCtl.current?.abort(); const c = new AbortController(); pickCtl.current = c
    try {
      const d = await dapi.geo({ w: ll.lng - box / k, s: ll.lat - box, e: ll.lng + box / k, n: ll.lat + box, minDiameter: minDiaOf(z) }, c.signal)
      if (pickCtl.current !== c) return
      let best = null, bd = box
      for (const [id, kind, , , p] of d.lines || []) {
        if (!(kind === 'HL' || showRef.current[kind]) || !p || p.length < 4) continue
        const dd = distToSeg(ll.lng, ll.lat, p[0], p[1], p[2], p[3], k)
        if (dd < bd) { bd = dd; best = id }
      }
      if (best != null) pick(best, [ll.lng, ll.lat])
    } catch (e) { /* 已取消或失败：忽略 */ }
  }, [map, pick])
  act.current = { pickAt, pickZone }

  // 追溯高亮：独立线图层 + 起终点 + 属性弹窗
  useEffect(() => {
    if (!ready || !map) return
    const t = sel?.trace
    if (!t) {
      ;['trace-glow', 'trace-line', 'trace-seg'].forEach(i => setData(map, i, EMPTY_FC)); setData(map, 'trace-pts', EMPTY_FC); popRef.current?.remove(); return
    }
    const s = t.segment
    const path = [[s.lng1, s.lat1], [s.lng2, s.lat2], ...t.downstream.map(x => [x.lng2, x.lat2])]
    setData(map, 'trace-glow', fc([lineFeature(path)]))
    setData(map, 'trace-line', fc([lineFeature(path)]))
    setData(map, 'trace-seg', fc([lineFeature([[s.lng1, s.lat1], [s.lng2, s.lat2]])]))
    const end = path[path.length - 1]
    const endTip = t.outfall?.id ? `下游排口 ${escapeHtml(t.outfall.code)}（${escapeHtml(t.outfall.river)}）` : `下游追溯终点（${t.downstream.length} 段）`
    setData(map, 'trace-pts', fc([
      pointFeature(s.lng1, s.lat1, { c: '#ff8a3d', sc: '#ffffff', r: 6, tip: `起点 ${escapeHtml(s.code)}` }),
      pointFeature(end[0], end[1], { c: '#021028', sc: '#3ff2ff', r: 8, tip: endTip }),
    ]))
    const html = `<b style="color:#38bdf8">${escapeHtml(s.code)}</b> ${escapeHtml(KIND_NET[s.kind] || s.kind)}管 DN${escapeHtml(s.diameter)}<br/>${escapeHtml(s.road)} · ${escapeHtml(s.material)} · ${escapeHtml(s.builtYear)}年<br/>风险 <b style="color:${riskColor(s.risk)}">${fmt(s.risk, 0)}</b> · CCTV ${escapeHtml(s.cctvGrade)}级 ${escapeHtml(s.defect || '')}<br/>上游井 <b>${fmt(t.upstreamManholes, 0)}</b> 座 · 排水户 <b>${fmt(t.upstreamHouseholds, 0)}</b> 户`
    popRef.current?.setLngLat(sel.lngLat || [s.lng1, s.lat1]).setHTML(html).addTo(map)
  }, [ready, map, sel?.trace])

  const focusSeg = s => {
    if (!map) return
    const c = [(s.lng1 + s.lng2) / 2, (s.lat1 + s.lat2) / 2]
    m.flyTo(c, 15)
    pick(s.id, c)
  }

  const st = stats.data
  const len = k => st?.segments?.find(x => x.k === k)?.len || 0
  const totalLen = len('WS') + len('YS') + len('HL')
  const cctv = st?.cctv || []
  const cctv34 = cctv.filter(x => +x.k >= 3).reduce((a, b) => a + b.n, 0)
  const pieO = useMemo(() => st && pieOpt(st.segments.map(x => ({ name: (KIND_NET[x.k] || x.k) + '管', value: +x.len.toFixed(1), itemStyle: { color: NET_COLOR[x.k] } })),
    { center: ['32%', '52%'] }), [st])
  const cctvO = useMemo(() => st && barOpt(cctv.map(x => x.k + '级'), [
    { name: '管段数', data: cctv.map(x => ({ value: x.n, itemStyle: { color: ['#34d399', '#38bdf8', '#fbbf24', '#fb923c', '#f87171'][+x.k] } })), barMaxWidth: 26, label: { show: true, position: 'top', color: '#cbd5e1', fontSize: 11 } }]
    , { grid: { left: 46, right: 10, top: 22, bottom: 24 } }), [st])
  const hd = health.data
  const ageO = useMemo(() => hd && barOpt(hd.age.map(x => x.k), [{ name: '管长(km)', data: hd.age.map((x, i) => ({ value: x.v, itemStyle: { color: ['#34d399', '#38bdf8', '#fbbf24', '#fb923c'][i] } })), barMaxWidth: 26, label: { show: true, position: 'top', color: '#cbd5e1', fontSize: 11 } }],
    { grid: { left: 46, right: 10, top: 22, bottom: 24 } }), [hd])
  const matO = useMemo(() => hd && pieOpt(hd.material.map(x => ({ name: x.k, value: +x.v.toFixed(1) })), { center: ['32%', '52%'] }), [hd])
  const t = sel?.trace, sg = t?.segment
  const chartO = { len: pieO, cctv: cctvO, age: ageO, mat: matO }[chartTab]

  const left = <>
    <HudPanel title="管网构成" icon="chart" ext={<HudSeg items={[{ k: 'len', t: '类型' }, { k: 'cctv', t: 'CCTV' }, { k: 'age', t: '管龄' }, { k: 'mat', t: '材质' }]} value={chartTab} onChange={setChartTab} />} style={{ flex: 'none', height: 250 }}>
      {chartO ? <HudChart option={chartO} /> : <div className="hud-skel" style={{ flex: 1 }} />}
    </HudPanel>
    <HudPanel title="片区健康评估" icon="shield" ext={hd && <span className="num">{['A', 'B', 'C', 'D'].map(g => <span key={g} style={{ color: GRADE_COLOR[g], marginLeft: 6 }}>{g} {hd.grades[g] || 0}</span>)}</span>} flex={1}>
      {health.error && <div className="hud-empty">{health.error}</div>}
      {!health.error && <>
        {hd?.ai && <HudAiCard {...aiProps(hd.ai)} style={{ flex: 'none', marginBottom: 10 }} />}
        <HudAlertList items={hd ? hd.zones.map(z => ({
          id: z.zoneId, lv: GRADE_LV[z.grade] || 4, z,
          tag: <HudTag c={GRADE_TAG[z.grade] || 'gray'}>{z.grade}级 {fmt(z.score, 0)}</HudTag>,
          title: `${z.zone} · ${z.plant} · 缺陷 ${z.density}/km · 风险 ${fmt(z.avgRisk, 0)} · 管龄 ${fmt(z.age, 0)}年`,
          time: `待修 ${fmt(z.repairKm, 1)}km`,
        })) : null} onItem={a => { setMode('health'); pickZone(a.z) }} empty="暂无片区评估" />
      </>}
    </HudPanel>
  </>

  const riskItems = risk.data ? risk.data.list.map((s, i) => ({
    id: s.id, lv: s.risk >= 85 ? 1 : s.risk >= 70 ? 2 : 3, tag: riskTag(s.risk), s,
    title: `${(riskPage - 1) * 7 + i + 1}. ${s.code} · ${s.road} · ${KIND_NET[s.kind]}管 DN${s.diameter} · CCTV ${s.cctvGrade}级 ${s.defect || ''}`,
    time: `淤积 ${fmt(s.siltRatio, 0)}%`,
  })) : null

  const right = <>
    <HudPanel title={rightTab === 'top' ? '高风险管段 Top' : '修复计划生成'} icon={rightTab === 'top' ? 'alert' : 'wrench'}
      ext={<HudSeg items={[{ k: 'top', t: '风险排行' }, { k: 'plan', t: '修复计划' }]} value={rightTab} onChange={setRightTab} />} flex={1.25}>
      {rightTab === 'top' ? <>
        {risk.error ? <div className="hud-empty">{risk.error}</div>
          : <div className="drh-scroll"><HudAlertList items={riskItems} onItem={a => focusSeg(a.s)} empty="暂无风险管段" /></div>}
        {risk.data && <MiniPager page={riskPage} size={7} total={risk.data.total} onChange={setRiskPage} />}
      </> : <>
        {rep.data && <div style={{ flex: 'none', marginBottom: 10 }}>
          <HudKv cols={3} items={[
            { k: '候选管段', v: rep.data.total, unit: '段', n: 0 },
            { k: '管长', v: rep.data.lengthKm, unit: 'km', n: 1 },
            { k: '估算投资', v: rep.data.costWan / 10000, unit: '亿元', n: 2, color: 'var(--hud-warn)' },
          ]} />
          <div className="drh-bar" style={{ marginTop: 8, marginBottom: 0 }}>{['P1', 'P2', 'P3'].map(p => <HudTag key={p} c={PR_C[p]}>{p} · <span className="num">{fmt(rep.data.priority?.[p] || 0, 0)}</span></HudTag>)}</div>
        </div>}
        <div className="drh-bar">
          <span className="drh-hint">筛选：风险≥85 或 CCTV 4级</span>
          {zoneSel ? <span className="hud-chip" onClick={() => { setZoneSel(null); setRepPage(1) }}>片区 {zoneSel.zone} <Icon n="x" s={11} /></span> : <span className="drh-hint">· 点击左侧片区可按片区筛选</span>}
        </div>
        <div className="drh-scroll">
          {rep.loading && !rep.data && <div className="hud-skel" style={{ height: 120 }} />}
          {rep.error && <div className="hud-empty">{rep.error}</div>}
          {rep.data && !repList.length && <div className="hud-empty">该范围暂无待修复管段</div>}
          {repList.map(s => <div key={s.id} className="dr-chk">
            <input type="checkbox" checked={!!checked[s.id]} onChange={e => setChecked(c => ({ ...c, [s.id]: e.target.checked }))} />
            <HudTag c={PR_C[s.priority] || 'gray'}>{s.priority}</HudTag>
            <div className="m" style={{ cursor: 'pointer' }} onClick={() => focusSeg(s)}><b>{s.code} · {s.road} · DN{s.diameter} {fmt(s.length, 0)}m</b><span>CCTV {s.cctvGrade}级 {s.defect || ''} · 风险 {fmt(s.risk, 0)} · {s.method}</span></div>
            <span className="cost num">{fmt(s.cost, 1)}万</span></div>)}
        </div>
        {rep.data && <MiniPager page={repPage} size={6} total={rep.data.total} onChange={p => setRepPage(p)} />}
        <div className="drh-bar" style={{ marginTop: 8, marginBottom: 0 }}>
          <button className="hud-btn ghost sm" onClick={() => setChecked(c => { const n = { ...c }; repList.forEach(s => n[s.id] = true); return n })}>全选本页</button>
          <button className="hud-btn ghost sm" onClick={() => setChecked({})}>清空</button>
          <span className="drh-sp" />
          <button className="hud-btn sm" disabled={!nChecked || busy} onClick={genPlan}><Icon n="dispatch" s={13} />{busy ? '生成中…' : `一键派单 · 生成工单草稿（${nChecked}）`}</button>
        </div>
        <div className="drh-hint" style={{ marginTop: 6 }}>按片区/厂站合并为工单草稿，需人工确认后流转；方式与造价为估算规则</div>
        <HudDeepLink to="/biz/order/workorders">工单确认 · 去业务系统办理</HudDeepLink>
      </>}
    </HudPanel>
    <HudPanel title="管段属性与上下游追溯" icon="route" ext={sg && riskTag(sg.risk)} flex={1}>
      {!sel && <div className="hud-empty">在地图上点击管段，或从上方列表选择</div>}
      {sel && !t && !sel.err && <div className="hud-skel" style={{ height: 160 }} />}
      {sel?.err && <div className="hud-empty">{sel.err}</div>}
      {sg && <>
        <HudKv cols={3} items={[
          { k: '编号', v: sg.code }, { k: '类型', v: `${KIND_NET[sg.kind]}管${sg.pressureMain ? '（压力）' : ''}` }, { k: '管径', v: `DN${sg.diameter}` },
          { k: '长度', v: sg.length, unit: 'm', n: 1 }, { k: '材质', v: sg.material }, { k: '坡度', v: sg.slope, unit: '‰', n: 2 },
          { k: '道路', v: sg.road }, { k: '建设年代', v: String(sg.builtYear ?? '--') }, { k: 'CCTV', v: `${sg.cctvGrade}级 ${sg.defect || ''}` },
          { k: '淤积占比', v: sg.siltRatio, unit: '%', n: 1 }, { k: '风险评分', v: sg.risk, n: 0, color: riskColor(sg.risk) }, { k: '最近检测', v: dateLabel(sg.inspectedAt) },
        ]} />
        <div style={{ marginTop: 12, paddingTop: 12, borderTop: '1px solid var(--hud-border)' }}>
          <HudKv cols={3} items={[
            { k: '下游管段', v: t.downstream.length, unit: '段', n: 0, color: 'var(--hud-primary)' },
            { k: '上游检查井', v: t.upstreamManholes, unit: '座', n: 0 },
            { k: '上游排水户', v: t.upstreamHouseholds, unit: '户', n: 0, color: 'var(--hud-warn)' },
          ]} />
          <div className="drh-hint" style={{ marginTop: 8 }}>下游 {fmt(t.downstream.reduce((a, b) => a + b.length, 0) / 1000, 2)} km，去向：{t.outfall?.id ? <b className="t-cyan">排口 {t.outfall.code}（{OUT_KIND[t.outfall.kind]}，入 {t.outfall.river}）</b> : <b className="t-cyan">{sg.kind === 'WS' ? '沿污水主干汇入污水厂' : '追溯至末端节点'}</b>}
            {t.downstream.some(x => x.risk >= 70) && <span className="t-orange">；下游路径含 {t.downstream.filter(x => x.risk >= 70).length} 段高风险管段</span>}</div>
        </div>
      </>}
    </HudPanel>
  </>

  return <>
    {toast}
    <HudStage bg={<Map3D m={m} />}>
      <HudCols left={left} right={right} />
      <div className="drh-mid">
        <HudKpis>
          <HudKpi k="管网总长" icon="pipe" v={st ? totalLen : null} unit="km" sub={`管段 ${fmt((st?.segments || []).reduce((a, b) => a + b.n, 0), 0)} 段 · 检查井 ${fmt(st?.manholes, 0)} 座`} />
          <HudKpi k="污水管长" icon="pipe" v={st ? len('WS') : null} unit="km" color={NET_COLOR.WS} />
          <HudKpi k="雨水管长" icon="cloudRain" v={st ? len('YS') : null} unit="km" color={NET_COLOR.YS} />
          <HudKpi k="高风险管段(≥70)" icon="alert" v={st?.highRiskSegments} n={0} unit="段" color="var(--hud-orange)" glow="warn" />
          <HudKpi k="CCTV 3-4级缺陷" icon="camera" v={st ? cctv34 : null} n={0} unit="段" color="var(--hud-danger)" glow="danger" />
        </HudKpis>
        <div className="drh-row">
          <div className="drh-float">
            <div className="row"><span className="t-muted">着色</span><HudSeg items={[{ k: 'kind', t: '按类型' }, { k: 'risk', t: '按风险' }, { k: 'health', t: '片区健康' }]} value={mode} onChange={setMode} /></div>
            <div className="row">{[['WS', '污水管'], ['YS', '雨水管'], ['pump', '泵站'], ['out', '排口'], ['mh', '检查井']].map(([k, n]) =>
              <label key={k} className="drh-chk"><input type="checkbox" checked={show[k]} onChange={e => setShow(s => ({ ...s, [k]: e.target.checked }))} />{n}</label>)}</div>
          </div>
          <div className="drh-float"><div className="row">
            <Icon n="layers" s={13} c="var(--hud-primary)" /><span>视窗分级加载 · z<span className="num">{fmt(info.z, 1)}</span> · 管径≥DN<span className="num">{info.minD}</span></span></div>
            <div className="row"><span>已渲染 <b className="num t-cyan">{fmt(info.n, 0)}</b> 段{info.trunc && '（已截断，放大查看更多）'}</span>{info.loading && <span className="t-muted">加载中…</span>}</div>
            {info.z >= MANHOLE_MIN_Z && <div className="row"><span>检查井 <b className="num t-cyan">{fmt(mhList.length, 0)}</b> 座{mhTrunc && '（已截断，放大查看更多）'}</span></div>}
          </div>
        </div>
      </div>
      <div className="drh-bl drh-float">
        {mode === 'health'
          ? <div className="row">{['A', 'B', 'C', 'D'].map(g => <span key={g} className="drh-lg"><i className="dot" style={{ background: GRADE_COLOR[g] }} />{g}级</span>)}<span className="t-muted">圈大小=管长</span></div>
          : mode === 'kind'
          ? <div className="row"><span className="drh-lg"><i style={{ background: NET_COLOR.WS }} />污水</span><span className="drh-lg"><i style={{ background: NET_COLOR.YS }} />雨水</span></div>
          : <div className="row">{[[0, '低<40'], [40, '中 40-70'], [70, '高 70-85'], [85, '极高≥85']].map(([v, n]) => <span key={v} className="drh-lg"><i style={{ background: riskColor(v) }} />{n}</span>)}</div>}
        <div className="row"><span className="drh-lg"><i className="dot" style={{ background: '#2ee6a6' }} />泵站</span><span className="drh-lg"><i className="dot" style={{ background: '#ff4d4f' }} />故障泵站</span>
          <span className="drh-lg"><i className="dot" style={{ background: '#3ff2ff', borderRadius: 1 }} />排口</span><span className="drh-lg"><i className="dot" style={{ background: '#ff4d4f', borderRadius: 1 }} />疑似混接</span>
          <span className="drh-lg"><i className="dot" style={{ background: '#5ec8ff' }} />检查井(z≥15)</span>
          <span className="drh-lg"><i style={{ background: '#3ff2ff' }} />下游追溯</span></div>
        <div className="t-muted">点击管段查看属性并追溯下游；缩小视图仅显示大管径主干</div>
      </div>
    </HudStage>
  </>
}
