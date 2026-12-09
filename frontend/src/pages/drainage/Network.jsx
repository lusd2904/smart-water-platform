// 管网一张图：视窗 bbox + 缩放分级加载（canvas 渲染），污水/雨水/风险着色，泵站排口，管段上下游追溯
import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import L from 'leaflet'
import { Panel, Chart, Pager, Tag, fmt } from '../../components/ui'
import { useApi } from '../../api'
import { api, dapi } from './api'
import { useMap, MapBox, divIcon, fitTo, NET_COLOR, KIND_NET, PUMP_KIND, PUMP_STATUS, OUT_KIND, riskColor, riskTag, pieOpt, barOpt, grad, Kpi, Seg, Field, dateLabel, AiCard, useToast, GRADE_COLOR } from './common'
import './drainage.css'

// 缩放级别 → 最小管径：缩小时只加载大管径
const minDiaOf = z => z < 11.5 ? 1200 : z < 12.5 ? 800 : z < 13.5 ? 400 : 0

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
            fitTo(map, [...d.pumps, ...d.outfalls].map(p => [p.lat, p.lng]), 0.02)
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
      .setContent(`<b style="color:#3ff2ff">${s.code}</b> ${KIND_NET[s.kind] || s.kind}管 DN${s.diameter}<br/>${s.road} · ${s.material} · ${s.builtYear}年<br/>风险 <b style="color:${riskColor(s.risk)}">${fmt(s.risk, 0)}</b> · CCTV ${s.cctvGrade}级 ${s.defect || ''}<br/>上游井 <b>${t.upstreamManholes}</b> 座 · 排水户 <b>${t.upstreamHouseholds}</b> 户`)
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
    { name: '管段数', data: cctv.map(x => ({ value: x.n, itemStyle: { color: ['#2ee6a6', '#2fb4ff', '#ffc53d', '#ff8a3d', '#ff4d4f'][+x.k] } })), barMaxWidth: 26, label: { show: true, position: 'top', color: '#cfe8ff', fontSize: 11 } }]
    , { grid: { left: 46, right: 10, top: 22, bottom: 24 } }), [st])
  const hd = health.data
  const ageO = useMemo(() => hd && barOpt(hd.age.map(x => x.k), [{ name: '管长(km)', data: hd.age.map((x, i) => ({ value: x.v, itemStyle: { color: ['#2ee6a6', '#2fb4ff', '#ffc53d', '#ff8a3d'][i] } })), barMaxWidth: 26, label: { show: true, position: 'top', color: '#cfe8ff', fontSize: 11 } }],
    { grid: { left: 46, right: 10, top: 22, bottom: 24 } }), [hd])
  const matO = useMemo(() => hd && pieOpt(hd.material.map(x => ({ name: x.k, value: +x.v.toFixed(1) })), { center: ['32%', '52%'] }), [hd])
  const t = sel?.trace, sg = t?.segment

  return <div className="dr-grid" style={{ gridTemplateColumns: '400px 1fr 440px' }}>
    {toast}
    <div className="dr-col">
      <Panel title="管网统计" style={{ flex: 'none' }}>
        <div className="dr-kpis" style={{ gridTemplateColumns: '1fr 1fr' }}>
          <Kpi k="管网总长" v={fmt(totalLen, 1)} unit="km" sub={`管段 ${fmt((st?.segments || []).reduce((a, b) => a + b.n, 0), 0)} 段`} />
          <Kpi k="检查井" v={fmt(st?.manholes, 0)} unit="座" />
          <Kpi k="污水管长" v={fmt(len('WS'), 1)} unit="km" c={NET_COLOR.WS} />
          <Kpi k="雨水管长" v={fmt(len('YS'), 1)} unit="km" c={NET_COLOR.YS} />
          <Kpi k="高风险管段(≥70)" v={fmt(st?.highRiskSegments, 0)} unit="段" c="#ff8a3d" />
          <Kpi k="CCTV 3-4级缺陷" v={fmt(cctv34, 0)} unit="段" c="#ff4d4f" />
        </div>
      </Panel>
      <Panel title="管网构成" ext={<div className="dr-tabs">{[['len', '类型'], ['cctv', 'CCTV缺陷'], ['age', '管龄'], ['mat', '材质']].map(([k, n]) => <button key={k} className={chartTab === k ? 'on' : ''} onClick={() => setChartTab(k)}>{n}</button>)}</div>} style={{ height: 200, flex: 'none' }}>
        <Chart option={{ len: pieO, cctv: cctvO, age: ageO, mat: matO }[chartTab]} />
      </Panel>
      <Panel title="片区健康评估" ext={hd && <span>{['A', 'B', 'C', 'D'].map(g => <span key={g} style={{ color: GRADE_COLOR[g], marginLeft: 6 }}>{g} {hd.grades[g] || 0}</span>)}</span>} style={{ flex: 1 }}>
        {health.loading && !hd && <div className="loading">评估中…</div>}
        {health.error && <div className="empty">{health.error}</div>}
        {hd && <>
          <AiCard ai={hd.ai} compact level="yellow" />
          <div style={{ marginTop: 6 }}>{hd.zones.map(z => <div key={z.zoneId} className={'dr-zl' + (zoneSel?.zoneId === z.zoneId ? ' on' : '')} onClick={() => { setMode('health'); pickZone(z) }}>
            <span className="dr-grade" style={{ background: GRADE_COLOR[z.grade] }}>{z.grade}</span>
            <div className="n"><b>{z.zone} · {z.plant}</b><span>缺陷 {z.density}/km · 风险 {fmt(z.avgRisk, 0)} · 管龄 {fmt(z.age, 0)}年</span></div>
            <span className="muted" style={{ textAlign: 'right' }}>待修 {fmt(z.repairKm, 1)}km</span>
            <span className="sc" style={{ color: GRADE_COLOR[z.grade] }}>{fmt(z.score, 0)}</span></div>)}</div>
        </>}
      </Panel>
    </div>

    <Panel title="管网一张图" ext={<span>视窗分级加载 · z{fmt(info.z, 1)} · 管径≥DN{info.minD} · 已渲染 <b className="num" style={{ color: '#3ff2ff' }}>{fmt(info.n, 0)}</b> 段{info.trunc && '（已截断，放大查看更多）'}{info.loading && ' · 加载中…'}</span>} bodyStyle={{ padding: 0 }}>
      <MapBox mref={mref}>
        <div className="dr-ovl tl">
          <div className="row"><span className="muted">着色</span><Seg value={mode} onChange={setMode} options={[['kind', '按类型'], ['risk', '按风险'], ['health', '片区健康']]} /></div>
          <div className="row">
            {[['WS', '污水管'], ['YS', '雨水管'], ['pump', '泵站'], ['out', '排口']].map(([k, n]) =>
              <label key={k}><input type="checkbox" checked={show[k]} onChange={e => setShow(s => ({ ...s, [k]: e.target.checked }))} />{n}</label>)}
          </div>
        </div>
        <div className="dr-ovl bl">
          {mode === 'health'
            ? <div className="row">{['A', 'B', 'C', 'D'].map(g => <span key={g} className="dr-lg"><i className="dot" style={{ background: GRADE_COLOR[g] }} />{g}级</span>)}<span className="muted">圈大小=管长</span></div>
            : mode === 'kind'
            ? <div className="row"><span className="dr-lg"><i style={{ background: NET_COLOR.WS }} />污水</span><span className="dr-lg"><i style={{ background: NET_COLOR.YS }} />雨水</span></div>
            : <div className="row">{[[0, '低<40'], [40, '中 40-70'], [70, '高 70-85'], [85, '极高≥85']].map(([v, n]) => <span key={v} className="dr-lg"><i style={{ background: riskColor(v) }} />{n}</span>)}</div>}
          <div className="row"><span className="dr-lg"><i className="dot" style={{ background: '#2ee6a6' }} />泵站</span><span className="dr-lg"><i className="dot" style={{ background: '#ff4d4f' }} />故障泵站</span>
            <span className="dr-lg"><i className="dot" style={{ background: '#3ff2ff', borderRadius: 1 }} />排口</span><span className="dr-lg"><i className="dot" style={{ background: '#ff4d4f', borderRadius: 1 }} />疑似混接</span>
            <span className="dr-lg"><i style={{ background: '#3ff2ff' }} />下游追溯</span></div>
          <div className="dr-tip">点击管段查看属性并追溯下游路径；缩小视图仅显示大管径主干</div>
        </div>
      </MapBox>
    </Panel>

    <div className="dr-col">
      <Panel title={rightTab === 'top' ? '高风险管段 Top' : '修复计划生成'} ext={<div className="dr-tabs">{[['top', '风险排行'], ['plan', '修复计划']].map(([k, n]) => <button key={k} className={rightTab === k ? 'on' : ''} onClick={() => setRightTab(k)}>{n}</button>)}</div>} style={{ flex: 1.25 }}>
        {rightTab === 'top' ? <>
          <div className="dr-list">
            {(risk.data?.list || []).map((s, i) => { const no = (riskPage - 1) * 7 + i + 1; return <div key={s.id} className={'dr-li' + (sel?.id === s.id ? ' on' : '')} onClick={() => focusSeg(s)}>
              <span className={'no' + (no <= 3 ? ' top' : '')}>{no}</span>
              <div className="m"><b>{s.code} · {s.road}</b><span>{KIND_NET[s.kind]}管 DN{s.diameter} · CCTV {s.cctvGrade}级 {s.defect} · 淤积 {fmt(s.siltRatio, 0)}%</span></div>
              {riskTag(s.risk)}</div> })}
            {risk.loading && !risk.data && <div className="loading">加载中…</div>}
            {risk.error && <div className="empty">{risk.error}</div>}
          </div>
          {risk.data && <Pager page={riskPage} size={7} total={risk.data.total} onChange={setRiskPage} />}
        </> : <>
          {rep.data && <div className="dr-sum">
            <span>候选<b>{fmt(rep.data.total, 0)}</b>段</span><span><b>{fmt(rep.data.lengthKm, 1)}</b>km</span><span>估算<b>{fmt(rep.data.costWan / 10000, 2)}</b>亿元</span>
            {['P1', 'P2', 'P3'].map(p => <span key={p}><i className={'dr-pr ' + p}>{p}</i><b>{fmt(rep.data.priority?.[p] || 0, 0)}</b></span>)}
          </div>}
          <div className="toolbar" style={{ marginBottom: 2 }}>
            <span className="muted" style={{ fontSize: 12 }}>筛选：风险≥85 或 CCTV 4级</span>
            {zoneSel ? <span className="tag blue" style={{ cursor: 'pointer' }} onClick={() => { setZoneSel(null); setRepPage(1) }}>片区 {zoneSel.zone} ✕</span> : <span className="muted" style={{ fontSize: 12 }}>· 点击左侧片区可按片区筛选</span>}
          </div>
          {rep.loading && !rep.data && <div className="loading">加载中…</div>}
          {rep.error && <div className="empty">{rep.error}</div>}
          {rep.data && !repList.length && <div className="empty">该范围暂无待修复管段</div>}
          {repList.map(s => <div key={s.id} className="dr-chk">
            <input type="checkbox" checked={!!checked[s.id]} onChange={e => setChecked(c => ({ ...c, [s.id]: e.target.checked }))} />
            <i className={'dr-pr ' + s.priority}>{s.priority}</i>
            <div className="m" style={{ cursor: 'pointer' }} onClick={() => focusSeg(s)}><b>{s.code} · {s.road} · DN{s.diameter} {fmt(s.length, 0)}m</b><span>CCTV {s.cctvGrade}级 {s.defect || ''} · 风险 {fmt(s.risk, 0)} · {s.method}</span></div>
            <span className="cost">{fmt(s.cost, 1)}万</span></div>)}
          {rep.data && <Pager page={repPage} size={6} total={rep.data.total} onChange={p => setRepPage(p)} />}
          <div className="dr-btnrow">
            <button className="btn ghost sm" onClick={() => setChecked(c => { const n = { ...c }; repList.forEach(s => n[s.id] = true); return n })}>全选本页</button>
            <button className="btn ghost sm" onClick={() => setChecked({})}>清空</button>
            <button className="btn sm" style={{ marginLeft: 'auto' }} disabled={!nChecked || busy} onClick={genPlan}>{busy ? '生成中…' : `生成修复工单草稿（${nChecked}）`}</button>
          </div>
          <div className="dr-tip" style={{ marginTop: 4 }}>按片区/厂站合并为工单草稿，需人工确认后流转；方式与造价为估算规则</div>
        </>}
      </Panel>
      <Panel title="管段属性与上下游追溯" style={{ flex: 1 }}>
        {!sel && <div className="empty">在地图上点击管段，或从上方列表选择</div>}
        {sel && !t && !sel.err && <div className="loading">追溯计算中…</div>}
        {sel?.err && <div className="empty">{sel.err}</div>}
        {sg && <>
          <div className="dr-fields">
            <Field label="编号">{sg.code}</Field><Field label="类型">{KIND_NET[sg.kind]}管{sg.pressureMain ? '（压力）' : ''}</Field>
            <Field label="管径">DN{sg.diameter}</Field><Field label="长度">{fmt(sg.length, 1)} m</Field>
            <Field label="材质">{sg.material}</Field><Field label="坡度">{sg.slope}‰</Field>
            <Field label="道路">{sg.road}</Field><Field label="建设年代">{sg.builtYear}</Field>
            <Field label="CCTV等级">{sg.cctvGrade} 级 {sg.defect}</Field><Field label="淤积占比">{fmt(sg.siltRatio, 1)}%</Field>
            <Field label="风险评分">{riskTag(sg.risk)}</Field><Field label="最近检测">{dateLabel(sg.inspectedAt)}</Field>
          </div>
          <div className="dr-trace">
            <div className="dr-kpis" style={{ gridTemplateColumns: 'repeat(3,1fr)' }}>
              <Kpi k="下游管段" v={t.downstream.length} unit="段" c="#3ff2ff" sub={`${fmt(t.downstream.reduce((a, b) => a + b.length, 0) / 1000, 2)} km`} />
              <Kpi k="上游检查井" v={fmt(t.upstreamManholes, 0)} unit="座" />
              <Kpi k="上游排水户" v={fmt(t.upstreamHouseholds, 0)} unit="户" c="#ffc53d" />
            </div>
            <div className="dr-tip" style={{ marginTop: 6 }}>下游去向：{t.outfall?.id ? <b style={{ color: '#3ff2ff' }}>排口 {t.outfall.code}（{OUT_KIND[t.outfall.kind]}，入 {t.outfall.river}）</b> : <b style={{ color: '#3ff2ff' }}>{sg.kind === 'WS' ? '沿污水主干汇入污水厂' : '追溯至末端节点'}</b>}
              {t.downstream.some(x => x.risk >= 70) && <span style={{ color: '#ff8a3d' }}>；下游路径含 {t.downstream.filter(x => x.risk >= 70).length} 段高风险管段</span>}</div>
          </div>
        </>}
      </Panel>
    </div>
  </div>
}
