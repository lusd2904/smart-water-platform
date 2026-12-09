// 管网一张图（T23 A 范式）：全屏地图 + HUD 浮层。视窗 bbox + 缩放分级加载（canvas 渲染），污水/雨水/风险着色，泵站排口，管段上下游追溯
import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import L from 'leaflet'
import { fmt } from '../../components/ui'
import { HudStage, HudCols, HudPanel, HudKpis, HudKpi, HudKv, HudSeg, HudTag, HudAlertList, HudAiCard, HudChart, HudDeepLink, Icon } from '../../components/hud'
import { useApi } from '../../api'
import { api, dapi } from './api'
import { useMap, StageMap, fitStage, MiniPager, aiProps, divIcon, NET_COLOR, KIND_NET, PUMP_KIND, PUMP_STATUS, OUT_KIND, riskColor, riskTag, pieOpt, barOpt, dateLabel, useToast, GRADE_COLOR } from './common'
import './drainage.css'
import './drainage-hud.css'

// 缩放级别 → 最小管径：缩小时只加载大管径
const minDiaOf = z => z < 11.5 ? 1200 : z < 12.5 ? 800 : z < 13.5 ? 400 : 0
const PR_C = { P1: 'red', P2: 'orange', P3: 'yellow' }
const GRADE_LV = { A: 4, B: 4, C: 3, D: 1 }
const GRADE_TAG = { A: 'green', B: 'blue', C: 'yellow', D: 'red' }

export default function Network() {
  const [mref, map] = useMap({ zoom: 11 })
  const stats = useApi(() => api.netStats(), [])
  const [mode, setMode] = useState('kind')
  const [show, setShow] = useState({ WS: true, YS: true, pump: true, out: true })
  const [info, setInfo] = useState({ z: 11, minD: 1200, n: 0, trunc: false, loading: true })
  const [lines, setLines] = useState([])
  const [fac, setFac] = useState(null)
  const [sel, setSel] = useState(null) // { id, trace, latlng }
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
  const L_ = useRef({})
  const ctl = useRef(null), timer = useRef(null), fitted = useRef(false)

  // 图层初始化
  useEffect(() => {
    if (!map) return
    const r = L.canvas({ padding: 0.3, tolerance: 6 })
    L_.current = {
      r, lines: L.layerGroup().addTo(map), fac: L.layerGroup().addTo(map),
      trace: L.layerGroup().addTo(map), svg: L.svg({ padding: 0.3 }), zones: L.layerGroup().addTo(map),
    }
    const load = () => {
      clearTimeout(timer.current)
      timer.current = setTimeout(() => {
        const b = map.getBounds().pad(0.15), z = map.getZoom(), minD = minDiaOf(z)
        ctl.current?.abort(); ctl.current = new AbortController()
        setInfo(i => ({ ...i, loading: true, z, minD }))
        dapi.geo({ w: b.getWest(), s: b.getSouth(), e: b.getEast(), n: b.getNorth(), minDiameter: minD }, ctl.current.signal).then(d => {
          setLines(d.lines)
          setFac(f => f || { pumps: d.pumps, outfalls: d.outfalls })
          setInfo({ z, minD, n: d.lines.length, trunc: d.truncated, loading: false })
          if (!fitted.current) {
            fitted.current = true
            fitStage(map, [...d.pumps, ...d.outfalls].map(p => [p.lat, p.lng]), 0.02)
          }
        }).catch(() => {})
      }, 220)
    }
    map.on('moveend', load); load()
    return () => { map.off('moveend', load); ctl.current?.abort() }
  }, [map])

  // 管线渲染（canvas）：仅在数据/着色/图层开关变化时重绘
  useEffect(() => {
    const g = L_.current; if (!g.lines) return
    g.lines.clearLayers()
    for (const [id, kind, d, rk, c] of lines) {
      if (!show[kind] && !(kind === 'HL')) continue
      const color = mode !== 'kind' ? riskColor(rk) : NET_COLOR[kind] || '#8aa'
      const w = Math.max(1, Math.min(6, d / (info.z < 13 ? 260 : 340)))
      L.polyline([[c[1], c[0]], [c[3], c[2]]], { renderer: g.r, color, weight: w, opacity: mode === 'health' ? 0.3 : mode === 'risk' && rk < 40 ? 0.55 : 0.9, segId: id })
        .on('click', e => { L.DomEvent.stop(e); pick(id, e.latlng) }).addTo(g.lines)
    }
    // eslint-disable-next-line
  }, [lines, mode, show.WS, show.YS])  // eslint-disable-line

  // 泵站 / 排口：缩小时用 canvas 小圆点，放大（z≥13）后切换为发光图标
  const big = info.z >= 13
  useEffect(() => {
    const g = L_.current; if (!g.fac || !fac) return
    g.fac.clearLayers()
    const ptip = p => `${p.name}<br/>${PUMP_KIND[p.kind] || p.kind} · ${PUMP_STATUS[p.status] || p.status} · 前池 ${p.level}m`
    const otip = o => `${o.code} · ${OUT_KIND[o.kind] || o.kind}<br/>${o.river}${o.dryFlow ? '<br/><b style="color:#ff4d4f">晴天出流·疑似混接</b>' : ''}`
    const pc = p => p.status === 'fault' ? '#ff4d4f' : p.status === 'standby' ? '#7a9ab8' : '#2ee6a6'
    if (show.pump) fac.pumps.forEach(p => (big
      ? L.marker([p.lat, p.lng], { icon: divIcon('pump ' + (p.status === 'fault' ? 'fault' : p.status === 'standby' ? 'standby' : ''), 16) })
      : L.circleMarker([p.lat, p.lng], { renderer: g.r, radius: 3.2, color: '#021028', weight: 1, fillColor: pc(p), fillOpacity: 1 }))
      .bindTooltip(ptip(p), { className: 'dr-tt', direction: 'top' }).addTo(g.fac))
    if (show.out) fac.outfalls.forEach(o => (big || o.dryFlow
      ? L.marker([o.lat, o.lng], { icon: divIcon('out ' + (o.dryFlow ? 'dry' : o.kind === 'plant' ? 'plant' : ''), big ? 14 : 11) })
      : L.circleMarker([o.lat, o.lng], { renderer: g.r, radius: 2.6, color: '#3ff2ff', weight: 1, fillColor: o.kind === 'plant' ? '#b37feb' : '#3ff2ff', fillOpacity: 0.9 }))
      .bindTooltip(otip(o), { className: 'dr-tt', direction: 'top' }).addTo(g.fac))
  }, [fac, show.pump, show.out, big])

  // 片区健康着色：圆圈大小=管长，颜色=健康等级
  useEffect(() => {
    const g = L_.current; if (!g.zones) return
    g.zones.clearLayers()
    if (mode !== 'health' || !health.data) return
    const maxL = Math.max(...health.data.zones.map(z => z.lengthKm), 1)
    health.data.zones.forEach(z => L.circleMarker([z.lat, z.lng], { renderer: g.svg, radius: 10 + 22 * Math.sqrt(z.lengthKm / maxL), color: GRADE_COLOR[z.grade], weight: zoneSel?.zoneId === z.zoneId ? 3 : 1.5, fillColor: GRADE_COLOR[z.grade], fillOpacity: 0.28 })
      .bindTooltip(`<b>${z.zone}</b>（${z.plant}）<br/>健康指数 <b style="color:${GRADE_COLOR[z.grade]}">${fmt(z.score, 0)} · ${z.grade}级</b><br/>缺陷密度 ${z.density} 处/km · 平均风险 ${fmt(z.avgRisk, 0)}<br/>待修复 ${z.repairKm} km`, { className: 'dr-tt' })
      .on('click', () => pickZone(z)).addTo(g.zones))
    // eslint-disable-next-line
  }, [mode, health.data, zoneSel?.zoneId, map])

  const pickZone = z => {
    setZoneSel(s => s?.zoneId === z.zoneId ? null : z); setRepPage(1); setChecked({}); setRightTab('plan')
    if (map) map.setView([z.lat, z.lng], Math.max(map.getZoom(), 12.5))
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
  const pick = useCallback((id, latlng) => {
    setSel({ id, latlng, trace: null })
    api.trace(id).then(t => setSel(s => s?.id === id ? { ...s, trace: t } : s)).catch(e => setSel(s => s?.id === id ? { ...s, err: e.message } : s))
  }, [])

  useEffect(() => {
    const g = L_.current; if (!g.trace || !map) return
    g.trace.clearLayers()
    const t = sel?.trace; if (!t) return
    const s = t.segment
    const path = [[s.lat1, s.lng1], [s.lat2, s.lng2], ...t.downstream.map(x => [x.lat2, x.lng2])]
    L.polyline(path, { renderer: g.svg, color: '#3ff2ff', weight: 9, opacity: 0.25 }).addTo(g.trace)
    L.polyline(path, { renderer: g.svg, color: '#3ff2ff', weight: 3.5, dashArray: '10 8', className: 'dr-flow' }).addTo(g.trace)
    L.polyline([[s.lat1, s.lng1], [s.lat2, s.lng2]], { renderer: g.svg, color: '#fff', weight: 7 }).addTo(g.trace)
    L.circleMarker([s.lat1, s.lng1], { renderer: g.svg, radius: 6, color: '#fff', fillColor: '#ff8a3d', fillOpacity: 1, weight: 2 }).addTo(g.trace)
    const end = path[path.length - 1]
    L.circleMarker(end, { renderer: g.svg, radius: 8, color: '#3ff2ff', fillColor: '#021028', fillOpacity: 1, weight: 3 })
      .bindTooltip(t.outfall?.id ? `下游排口 ${t.outfall.code}（${t.outfall.river}）` : `下游追溯终点（${t.downstream.length} 段）`, { className: 'dr-tt', permanent: true, direction: 'right' }).addTo(g.trace)
    const pop = L.popup({ closeButton: false, autoPan: false, offset: [0, -4] }).setLatLng(sel.latlng || [s.lat1, s.lng1])
      .setContent(`<b style="color:#38bdf8">${s.code}</b> ${KIND_NET[s.kind] || s.kind}管 DN${s.diameter}<br/>${s.road} · ${s.material} · ${s.builtYear}年<br/>风险 <b style="color:${riskColor(s.risk)}">${fmt(s.risk, 0)}</b> · CCTV ${s.cctvGrade}级 ${s.defect || ''}<br/>上游井 <b>${t.upstreamManholes}</b> 座 · 排水户 <b>${t.upstreamHouseholds}</b> 户`)
    g.trace.addLayer(pop)
  }, [sel?.trace, map])

  const focusSeg = s => {
    if (!map) return
    map.setView([(s.lat1 + s.lat2) / 2, (s.lng1 + s.lng2) / 2], 15)
    pick(s.id, L.latLng((s.lat1 + s.lat2) / 2, (s.lng1 + s.lng2) / 2))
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
    <HudStage bg={<StageMap mref={mref} />}>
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
            <div className="row">{[['WS', '污水管'], ['YS', '雨水管'], ['pump', '泵站'], ['out', '排口']].map(([k, n]) =>
              <label key={k} className="drh-chk"><input type="checkbox" checked={show[k]} onChange={e => setShow(s => ({ ...s, [k]: e.target.checked }))} />{n}</label>)}</div>
          </div>
          <div className="drh-float"><div className="row">
            <Icon n="layers" s={13} c="var(--hud-primary)" /><span>视窗分级加载 · z<span className="num">{fmt(info.z, 1)}</span> · 管径≥DN<span className="num">{info.minD}</span></span></div>
            <div className="row"><span>已渲染 <b className="num t-cyan">{fmt(info.n, 0)}</b> 段{info.trunc && '（已截断，放大查看更多）'}</span>{info.loading && <span className="t-muted">加载中…</span>}</div>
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
          <span className="drh-lg"><i style={{ background: '#3ff2ff' }} />下游追溯</span></div>
        <div className="t-muted">点击管段查看属性并追溯下游；缩小视图仅显示大管径主干</div>
      </div>
    </HudStage>
  </>
}
