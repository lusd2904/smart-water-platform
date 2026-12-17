import P5BPanel from './P5BPanel'
// 排口溯源（T23 A 范式 + T24 Map3D + T25 第 2b 批 O01-O06、X39）：
// 排查整治销号漏斗(O01) + 旱天排水(O02) + 排口视频与水量(O03) + GB3838含DO断面达标(O04) + 黑臭四指标(O05) + 断面逐级溯源(O06)
import React, { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { fmt } from '../../components/ui'
import { HudStage, HudCols, HudPanel, HudKpis, HudKpi, HudKv, HudSeg, HudTag, HudAlertList, HudAiCard, HudChart, HudDropdown, Icon } from '../../components/hud'
import { useApi } from '../../api'
import { api, dapi } from './api'
import { MiniPager, aiProps, OUT_KIND, OUT_STATUS, barOpt, grad, PointSeries, hhRiskTag, permitTag, CaliberNote, VideoPreviewModal, tsLabel } from './common'
import Map3D from '../../components/map3d/Map3D'
import { useMap3D } from '../../components/map3d/useMap3D'
import { addLineLayer, addPointLayer, startFlow, bindInteraction, linesToFC, setData, setVisible, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { addPlainLine, lineFeature, useNetLines } from './geo3d'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import OutfallTraceCard from './pro/OutfallTraceCard'
import { STORM_PRESETS, useStormSim } from '../../components/twin3d/stormSim'
import './drainage.css'
import './drainage-hud.css'

const OutfallRiver3D = lazy(() => import('./flood3d/OutfallRiver3D'))

const SIZE = 8
const CLS_C = { 1: '#2ee6a6', 2: '#2ee6a6', 3: '#3ff2ff', 4: '#ffc53d', 5: '#ff8a3d', 6: '#ff4d4f' }
const BO_C = { none: '#2ee6a6', mild: '#ff8a3d', severe: '#ff4d4f' }
const STAGE_TAG = { pending: ['gray', '待排查'], investigated: ['cyan', '已排查'], monitored: ['amber', '已监测'], rectified: ['blue', '已整治'], closed: ['green', '已销号'] }
const scoreC = v => v >= 60 ? '#ff4d4f' : v >= 40 ? '#ff8a3d' : '#ffc53d'
const outColor = o => o.dryFlow ? '#ff4d4f' : o.kind === 'plant' ? '#b37feb' : '#3ff2ff'

function resolveSectionStatus(x) {
  const missing = !x || x.source !== 'measured' || x.valid === false || x.isDemo === true
  const reach = !missing && x.reach === true
  const over = !missing && !reach
  const label = missing ? '缺测' : reach ? '达标' : '超标'
  return { missing, reach, over, label }
}

function isSectionMetricOver(x, key) {
  const { missing } = resolveSectionStatus(x)
  if (missing) return false
  const factors = Array.isArray(x.overFactors) ? x.overFactors : []
  const pat = { cod: /^cod/i, nh3: /^(氨氮|nh3)/i, do: /^do/i, tp: /^(总磷|tp)/i }[key]
  if (pat && factors.some(item => pat.test(String(item)))) return true
  const lim = x.targetLimits?.[key]
  const val = x[key]
  if (lim == null || val == null || !Number.isFinite(Number(lim)) || !Number.isFinite(Number(val))) return false
  return key === 'do' ? Number(val) < Number(lim) : Number(val) > Number(lim)
}

function fmtMetricNum(v, digits = 2) {
  if (v == null || v === '' || !Number.isFinite(Number(v))) return '--'
  return Number(v).toFixed(digits)
}

export default function Outfall() {
  const { geo, load: loadNet } = useNetLines()
  const onView = useCallback(v => loadNet(v), [loadNet])
  const m = useMap3D({ zoom: 11, onViewport: onView })
  const { map, ml, ready } = m

  const stats = useApi(() => dapi.outfallStats(), [])
  const ext = useApi(() => dapi.outfallOverviewExt(), [])
  const all = useApi(() => api.outfalls({ size: 500 }), [])
  const [f, setF] = useState({ kind: '' })
  const [page, setPage] = useState(1)
  const [sel, setSel] = useState(null)
  const list = useApi(() => api.outfalls({ kind: f.kind, page, size: SIZE }), [f.kind, page])
  useEffect(() => { if (!sel && list.data?.list?.length) setSel(list.data.list.find(x => x.dryFlow) || list.data.list[0]) }, [list.data, sel])
  const pts = useApi(() => sel ? dapi.pointsByTarget('outfall', sel.id) : Promise.resolve([]), [sel?.id])
  const detail = useApi(() => sel ? dapi.outfallDetail(sel.id) : Promise.resolve(null), [sel?.id])

  const [leftTopTab, setLeftTopTab] = useState('funnel') // funnel | river | black
  const [rightListTab, setRightListTab] = useState('all') // all | dry
  const [detailTab, setDetailTab] = useState('trace')
  const [showLayers, setShowLayers] = useState({ net: true, outs: true, secs: true, bo: true })
  const [sec, setSec] = useState(null)
  const secSer = useApi(() => sec ? dapi.riverSeries(sec.id) : Promise.resolve(null), [sec?.id])
  useEffect(() => {
    const sections = ext.data?.sections?.list || []
    if (!sec && sections.length) setSec(sections.find(x => x.source === 'measured' && x.reach === false) || sections[0])
  }, [ext.data, sec])
  const [tr, setTr] = useState(null) // 排口溯源
  const [secTr, setSecTr] = useState(null) // 断面逐级溯源 (O06)
  const [sus, setSus] = useState(null)
  const [videoModal, setVideoModal] = useState(null)
  const [stageMode, setStageMode] = useState('map')
  const [panelsFolded, setPanelsFolded] = useState(false)
  const { state: stormState, hydraulics: stormHydraulics, setPreset: setStormPreset, togglePlay: toggleStormPlay } = useStormSim()
  const landmarkRef = useRef(null)

  const allRef = useRef([]), riversRef = useRef([]), trRef = useRef(null), trIdRef = useRef(null), lowRef = useRef(false)
  allRef.current = all.data?.list || []
  riversRef.current = ext.data?.sections?.list || []
  trRef.current = tr
  trIdRef.current = tr?.id
  lowRef.current = m.lowEnd

  useEffect(() => {
    if (!ready || !map || !ml) return
    const line = addLineLayer(map, 'net', { data: EMPTY_FC, flow: true, opacity: 0.35 })
    addPlainLine(map, 'sec-link', { color: '#ffc53d', width: 3.5, opacity: 0.95, dash: [3, 2] })
    addPlainLine(map, 'tr-lines', {
      color: ['interpolate', ['linear'], ['get', 'a'], 0, '#3ff2ff', 1, '#ff7a37'],
      width: ['interpolate', ['linear'], ['get', 'dia'], 0, 2, 600, 3.5, 1500, 6], opacity: 0.95, dash: [2, 1.6],
    })
    addPointLayer(map, 'bo-pts', { data: EMPTY_FC, color: ['get', 'c'], radius: 6.5, strokeColor: '#ffffff', strokeWidth: 1.3, opacity: 0.95 })
    addPointLayer(map, 'secs', { data: EMPTY_FC, color: ['get', 'c'], radius: 6.5, strokeColor: '#ffffff', strokeWidth: 1.2, opacity: 0.95 })
    addPointLayer(map, 'outs', { data: EMPTY_FC, color: ['get', 'c'], radius: ['get', 'r'], strokeColor: ['get', 'sc'], strokeWidth: 1.2, opacity: 0.95 })
    addPointLayer(map, 'sus', { data: EMPTY_FC, color: ['get', 'c'], radius: ['get', 'r'], strokeColor: '#ffffff', strokeWidth: 1.5, opacity: 0.95 })
    addPointLayer(map, 'sel-ring', { data: EMPTY_FC, color: '#ffffff', radius: 16, strokeColor: '#ffffff', strokeWidth: 2, opacity: 0 })

    const stopFlow = startFlow(map, line.flowId, { enabled: () => !lowRef.current })
    const offs = [
      bindInteraction(map, ml, ['outs'], {
        tip: f => { const o = f.properties; return `${escapeHtml(o.code)} · ${escapeHtml(OUT_KIND[o.kind] || o.kind)}<br/>受纳水体：${escapeHtml(o.river)} · DN${escapeHtml(o.diameter)}${o.dryFlow === true || o.dryFlow === 'true' ? '<br/><b style="color:#ff4d4f">晴天出流 · 疑似混接</b>' : ''}` },
        onClick: f => { const o = allRef.current.find(x => x.id === f.properties.id); if (o) setSel(o) },
      }),
      bindInteraction(map, ml, ['secs'], {
        tip: f => {
          const p = f.properties
          const isMissing = p.missing === true || p.missing === 'true'
          const isReach = p.reach === true || p.reach === 'true'
          const badge = isMissing
            ? ' <b style="color:#94a3b8">缺测</b>'
            : isReach
              ? ' <b style="color:#2ee6a6">达标</b>'
              : ` <b style="color:#ff4d4f">超标${p.over ? '：' + escapeHtml(p.over) : ''}</b>`
          return `<b>${escapeHtml(p.name)}</b><br/>现状 ${escapeHtml(isMissing ? '缺测' : (p.className || '--'))}（目标 ${escapeHtml(p.targetName || '--')}）${badge}<br/>DO ${escapeHtml(p.do)} · COD ${escapeHtml(p.cod)} · NH3 ${escapeHtml(p.nh3)} · TP ${escapeHtml(p.tp)}`
        },
        onClick: f => { const x = riversRef.current.find(v => v.id === f.properties.id); if (x) setSec(x) },
      }),
      bindInteraction(map, ml, ['bo-pts'], {
        tip: f => { const p = f.properties; return `<b>${escapeHtml(p.water)}</b>（${escapeHtml(p.grade)}）<br/>透明度 ${escapeHtml(p.trans)}cm · DO ${escapeHtml(p.do)} · ORP ${escapeHtml(p.orp)}mV · NH3 ${escapeHtml(p.nh3)}` },
      }),
      bindInteraction(map, ml, ['sus'], {
        tip: f => { const p = f.properties; return `<b>${escapeHtml(p.rank)}. ${escapeHtml(p.name)}</b><br/>${escapeHtml(p.industry)} · ${escapeHtml(p.reasons)}` },
        onClick: f => { const x = trRef.current?.data?.suspects?.find(s => s.h.id === f.properties.hid); if (x) setSus(x) },
      }),
    ]
    return () => { stopFlow(); offs.forEach(o => o()) }
  }, [ready, map, ml])

  useEffect(() => {
    if (!ready || !map || !ml) return
    const city = applyCity3DStyle(map)
    landmarkRef.current = addThreeLandmarkLayer(map, ml, 'outfall-risk-landmarks', { items: [], lowEnd: m.lowEnd })
    return () => { landmarkRef.current?.remove(); landmarkRef.current = null; city.remove() }
  }, [ready, map, ml, m.lowEnd])

  useEffect(() => {
    const dry = (all.data?.list || []).filter(o => o.lng && o.lat && o.dryFlow)
    const odor = (ext.data?.blackOdor?.items || []).filter(o => o.lng && o.lat && o.grade !== 'none')
    landmarkRef.current?.update([...dry.map(o => ({ lng: o.lng, lat: o.lat, kind: 'beacon', state: 'alert', label: o.code })),
      ...odor.map(o => ({ lng: o.lng, lat: o.lat, kind: 'beacon', state: 'alert', label: o.waterName }))])
  }, [all.data, ext.data])

  useEffect(() => { if (ready && map && geo) setData(map, 'net', linesToFC(geo.lines)) }, [ready, map, geo])

  useEffect(() => {
    if (!ready || !map || !all.data) return
    setData(map, 'outs', fc(all.data.list.filter(o => o.lng && o.lat).map(o => pointFeature(o.lng, o.lat, {
      id: o.id, code: o.code, kind: o.kind, river: o.river, diameter: o.diameter, dryFlow: !!o.dryFlow,
      c: outColor(o), sc: o.dryFlow ? '#ffffff' : '#021028', r: o.dryFlow ? 7 : 5,
    }))))
    m.fitPoints(all.data.list.filter(o => o.lng && o.lat).map(o => [o.lng, o.lat]))
    // eslint-disable-next-line
  }, [ready, map, all.data])

  useEffect(() => {
    if (!ready || !map || !ext.data) return
    const secs = ext.data.sections?.list || []
    setData(map, 'secs', fc(secs.filter(x => x.lng && x.lat).map(x => {
      const { missing, reach } = resolveSectionStatus(x)
      return pointFeature(x.lng, x.lat, {
        id: x.id, name: x.name, className: missing ? '缺测' : (x.className || '--'), targetName: x.targetName || '--',
        reach, missing, over: missing ? '' : (x.overFactors || []).join('、'),
        cod: missing ? '--' : fmtMetricNum(x.cod, 1), nh3: missing ? '--' : fmtMetricNum(x.nh3, 2),
        tp: missing ? '--' : fmtMetricNum(x.tp, 2), do: missing ? '--' : fmtMetricNum(x.do, 2),
        c: missing ? '#94a3b8' : reach ? '#2ee6a6' : (CLS_C[x.cls] || '#ff4d4f'),
      })
    })))
    const bos = ext.data.blackOdor?.items || []
    setData(map, 'bo-pts', fc(bos.filter(b => b.lng && b.lat).map(b => pointFeature(b.lng, b.lat, {
      water: b.waterName, grade: { none: '不黑臭', mild: '轻度黑臭', severe: '重度黑臭' }[b.grade] || b.grade,
      trans: b.transparencyCm, do: b.do, orp: b.orp, nh3: b.nh3, c: BO_C[b.grade] || '#2ee6a6',
    }))))
  }, [ready, map, ext.data])

  useEffect(() => {
    if (!ready || !map) return
    setVisible(map, ['net-base', 'net-flow'], showLayers.net)
    setVisible(map, 'outs', showLayers.outs)
    setVisible(map, 'secs', showLayers.secs)
    setVisible(map, 'bo-pts', showLayers.bo)
  }, [ready, map, showLayers])

  const runTrace = o => {
    setSecTr(null); setTr({ loading: true, id: o.id }); setSus(null)
    dapi.outfallTrace(o.id).then(d => setTr(t => t?.id === o.id ? { data: d, id: o.id } : t)).catch(e => setTr(t => t?.id === o.id ? { err: e.message, id: o.id } : t))
  }
  const runSectionTrace = s => {
    setSec(s); setTr(null); setSus(null); setSecTr({ loading: true, id: s.id })
    dapi.riverSectionTrace(s.id).then(d => setSecTr(x => x?.id === s.id ? { data: d, id: s.id } : x)).catch(e => setSecTr(x => x?.id === s.id ? { err: e.message, id: s.id } : x))
  }

  // 溯源图层更新（支持排口溯源与断面逐级溯源）
  useEffect(() => {
    if (!ready || !map) return
    const sd = secTr?.data, td = tr?.data
    if (sd) {
      const maxD = Math.max(1, ...(sd.lines || []).map(x => x[3]))
      setData(map, 'tr-lines', fc((sd.lines || []).map(([, , dia, dep, c]) => lineFeature([[c[0], c[1]], [c[2], c[3]]], { dia, a: dep / maxD }))))
      setData(map, 'sec-link', sd.riverOutfallLink ? fc([lineFeature(sd.riverOutfallLink)]) : EMPTY_FC)
      setData(map, 'sus', fc((sd.suspects || []).filter(x => x.lng && x.lat).map((x, i) => pointFeature(x.lng, x.lat, {
        hid: x.id, rank: i + 1, name: x.name, industry: x.industry, reasons: `${x.industry} · 日排${x.dailyFlow}m³/d`,
        c: x.risk === '高' ? '#ff4d4f' : '#ff8a3d', r: i < 3 ? 8 : 5,
      }))))
      const ps = (sd.lines || []).flatMap(([, , , , c]) => [[c[0], c[1]], [c[2], c[3]]]).concat([[sd.section.lng, sd.section.lat]])
      if (ps.length) m.fitPoints(ps)
      return
    }
    setData(map, 'sec-link', EMPTY_FC)
    if (!td) { setData(map, 'tr-lines', EMPTY_FC); setData(map, 'sus', EMPTY_FC); return }
    const maxD = Math.max(1, ...td.lines.map(x => x[3]))
    setData(map, 'tr-lines', fc(td.lines.map(([, , dia, dep, c]) => lineFeature([[c[0], c[1]], [c[2], c[3]]], { dia, a: dep / maxD }))))
    setData(map, 'sus', fc(td.suspects.filter(x => x.h.lng && x.h.lat).map((x, i) => pointFeature(x.h.lng, x.h.lat, {
      hid: x.h.id, rank: i + 1, name: x.h.name, industry: x.h.industry, score: Math.round(x.score), reasons: x.reasons.join('；'),
      c: scoreC(x.score), r: i < 3 ? 8 : 5,
    }))))
    const ps = td.lines.flatMap(([, , , , c]) => [[c[0], c[1]], [c[2], c[3]]]).concat(td.suspects.filter(x => x.h.lng && x.h.lat).map(x => [x.h.lng, x.h.lat]), [[td.outfall.lng, td.outfall.lat]])
    m.fitPoints(ps)
    // eslint-disable-next-line
  }, [ready, map, tr?.data, secTr?.data])

  useEffect(() => { if (map && sus) m.flyTo([sus.h.lng, sus.h.lat], Math.max(map.getZoom(), 16)) /* eslint-disable-next-line */ }, [sus, map])
  const set = (k, v) => { setF(x => ({ ...x, [k]: v })); setPage(1) }

  useEffect(() => {
    if (!ready || !map) return
    if (!sel || sel.lng == null || sel.lat == null) { setData(map, 'sel-ring', EMPTY_FC); return }
    setData(map, 'sel-ring', fc([pointFeature(sel.lng, sel.lat, {})]))
    if (!trIdRef.current || trIdRef.current !== sel.id) m.flyTo([sel.lng, sel.lat], Math.max(map.getZoom(), 14))
    // eslint-disable-next-line
  }, [sel, ready, map])

  const s = stats.data, ed = ext.data
  const k = kk => s?.kind?.find(x => x.k === kk)?.n || 0
  const riverO = useMemo(() => s && barOpt(s.river.map(x => x.k), [
    { name: '排口数', data: s.river.map(x => x.n), stack: 'a', itemStyle: { color: grad('#2fb4ff', 'rgba(47,180,255,.15)') } },
    { name: '疑似混接', data: s.river.map(x => x.v), itemStyle: { color: '#ff4d4f' } }],
    { grid: { left: 36, right: 10, top: 26, bottom: 44 }, rotate: 30 }), [s])

  const secO = useMemo(() => {
    const d = secSer.data; if (!d) return null
    const limits = sec?.targetLimits || {}
    const limitLine = (name, value, direction) => value != null && value !== '' && Number.isFinite(Number(value)) ? {
      silent: true, symbol: 'none',
      lineStyle: { color: '#ffc53d', type: 'dashed' },
      label: { color: '#ffc53d', formatter: name + ' ' + direction + ' ' + value },
      data: [{ yAxis: Number(value) }],
    } : undefined
    return {
      animation: false,
      grid: { left: 40, right: 40, top: 28, bottom: 22 }, tooltip: { trigger: 'axis' },
      legend: { top: 0, left: 'center', itemWidth: 12, itemHeight: 8 },
      xAxis: { type: 'time', axisLabel: { fontSize: 10, formatter: '{MM}-{dd}' } },
      yAxis: [{ type: 'value', name: 'COD/DO' }, { type: 'value', name: '氨氮/总磷', splitLine: { show: false } }],
      series: [
        { name: 'COD', type: 'line', showSymbol: false, smooth: true, data: d.series.map(x => [x.ts, x.cod]), lineStyle: { color: '#3ff2ff' },
          markLine: limitLine('COD 上限', limits.cod, '≤') },
        { name: 'DO', type: 'line', showSymbol: false, smooth: true, data: d.series.map(x => [x.ts, x.do]), lineStyle: { color: '#34d399' },
          markLine: limitLine('DO 下限', limits.do, '≥') },
        { name: '氨氮', type: 'line', yAxisIndex: 1, showSymbol: false, smooth: true, data: d.series.map(x => [x.ts, x.nh3]), lineStyle: { color: '#fbbf24' },
          markLine: limitLine('氨氮上限', limits.nh3, '≤') },
        { name: '总磷', type: 'line', yAxisIndex: 1, showSymbol: false, smooth: true, data: d.series.map(x => [x.ts, x.tp]), lineStyle: { color: '#b37feb' },
          markLine: limitLine('总磷上限', limits.tp, '≤') },
      ],
    }
  }, [secSer.data, sec])

  const backToList = () => { setTr(null); setSecTr(null); setSus(null); all.data && m.fitPoints(all.data.list.filter(o => o.lng && o.lat).map(o => [o.lng, o.lat])) }

  const outItems = list.data ? list.data.list.map(r => ({
    id: r.id, r, lv: r.dryFlow ? 1 : r.status !== 'normal' ? 3 : 4,
    tag: r.dryFlow ? <HudTag c="red">晴天出流</HudTag> : r.status === 'normal' ? <HudTag c="green">正常</HudTag> : <HudTag c="yellow">{OUT_STATUS[r.status] || r.status}</HudTag>,
    title: `${r.code} · ${OUT_KIND[r.kind] || r.kind} · ${r.river} · DN${r.diameter}`,
  })) : null

  const allSections = useMemo(() => (Array.isArray(ed?.sections?.list) ? ed.sections.list : []), [ed])

  const left = <>
    <HudPanel title="整治漏斗 · 分布 · 黑臭（O01·O05）" icon="chart"
      ext={<HudSeg items={[{ k: 'funnel', t: '销号漏斗' }, { k: 'river', t: '河道' }, { k: 'black', t: '黑臭' }]} value={leftTopTab} onChange={setLeftTopTab} />}
      style={{ flex: 'none', height: 245 }}>
      {leftTopTab === 'funnel' && (!ed?.funnel ? <div className="hud-skel" style={{ height: 165 }} /> : <div className="drh-scroll" style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
        <div className="dr2-funnel">
          {(ed.funnel.stages || []).map((st, idx) => <div key={st.key} className="dr2-funnel-row">
            <span style={{ color: 'var(--hud-t2)' }}>{st.name}</span>
            <span className="dr2-funnel-bar"><i style={{ width: `${st.pct}%`, background: ['#38bdf8', '#2fb4ff', '#ffc53d', '#b37feb', '#2ee6a6'][idx] }} /></span>
            <span className="num" style={{ textAlign: 'right' }}>{st.n} <small>({fmt(st.pct, 0)}%)</small></span>
          </div>)}
        </div>
        <div className="drh-bar" style={{ marginTop: 4, marginBottom: 0 }}>
          {(ed.funnel.owners || []).map(ow => <HudTag key={ow.owner} c="cyan">{ow.owner} {ow.closed}/{ow.total}</HudTag>)}
        </div>
      </div>)}
      {leftTopTab === 'river' && (riverO ? <HudChart option={riverO} /> : <div className="hud-skel" style={{ height: 165 }} />)}
      {leftTopTab === 'black' && (!ed?.blackOdor ? <div className="hud-skel" style={{ height: 165 }} /> : <div className="drh-scroll" style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
        <div className="drh-bar" style={{ marginBottom: 0 }}>
          <HudTag c="green">不黑臭 {ed.blackOdor.counts?.none || 0}</HudTag>
          <HudTag c="orange">轻度黑臭 {ed.blackOdor.counts?.mild || 0}</HudTag>
          <HudTag c="red">重度黑臭 {ed.blackOdor.counts?.severe || 0}</HudTag>
        </div>
        <CaliberNote text={ed.blackOdor.standard} />
        <HudAlertList items={(ed.blackOdor.items || []).map(b => ({
          id: b.id, b, lv: b.grade === 'severe' ? 1 : b.grade === 'mild' ? 2 : 4,
          tag: <HudTag c={b.grade === 'severe' ? 'red' : b.grade === 'mild' ? 'orange' : 'green'}>{{ none: '达标', mild: '轻度', severe: '重度' }[b.grade]}</HudTag>,
          title: `${b.waterName} · 透明${b.transparencyCm}cm · DO ${b.do} · ORP ${b.orp}mV · NH3 ${b.nh3}`,
        }))} onItem={a => map && m.flyTo([a.b.lng, a.b.lat], 14)} />
      </div>)}
    </HudPanel>
    <HudPanel title="河道断面考核（O04 GB3838含DO）" icon="wave"
      ext={ed?.sections && <span className="num" style={{ fontSize: 11.5, color: 'var(--hud-t2)' }}>达标 {ed.sections.reach}/{ed.sections.measured ?? ed.sections.total} · 缺测 {ed.sections.unmeasured ?? 0}</span>} flex={1}>
      <div className="drh-scroll">
        {!ed?.sections ? (
          <div className="hud-alerts">{[0, 1, 2].map(i => <div key={i} className="hud-skel" style={{ height: 48 }} />)}</div>
        ) : !allSections.length ? (
          <div className="hud-empty">暂无河道断面</div>
        ) : (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
            {allSections.map(x => {
              const { missing, reach, over, label } = resolveSectionStatus(x)
              const selected = sec?.id === x.id
              const accent = missing ? 'rgba(148,163,184,0.45)' : reach ? 'rgba(46,230,166,0.55)' : 'rgba(255,77,79,0.75)'
              const metrics = [
                { k: 'cod', lbl: 'COD', v: missing ? '--' : fmt(x.cod, 1) },
                { k: 'nh3', lbl: '氨氮', v: missing ? '--' : fmt(x.nh3, 2) },
                { k: 'do', lbl: 'DO', v: missing ? '--' : fmt(x.do, 2) },
                { k: 'tp', lbl: '总磷', v: missing ? '--' : fmt(x.tp, 2) },
              ]
              return <div
                key={x.id}
                onClick={() => { setSec(x); map && m.flyTo([x.lng, x.lat], Math.max(map.getZoom(), 13)) }}
                style={{
                  padding: '6px 8px',
                  borderRadius: 8,
                  cursor: 'pointer',
                  background: selected ? 'rgba(56, 189, 248, 0.14)' : 'rgba(6, 16, 32, 0.62)',
                  border: selected ? '1px solid rgba(56, 189, 248, 0.55)' : '1px solid var(--hud-border)',
                  borderLeft: `3px solid ${accent}`,
                  display: 'flex',
                  flexDirection: 'column',
                  gap: 4,
                }}
              >
                <div style={{ display: 'flex', alignItems: 'center', gap: 6, minWidth: 0 }}>
                  <HudTag c={missing ? 'gray' : reach ? 'green' : 'red'}>{label} · {x.targetName || '目标待定'}</HudTag>
                  <span style={{ fontSize: 12, fontWeight: 600, color: 'var(--hud-t1)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', flex: 1, minWidth: 0 }} title={`${x.name}${x.river ? ` · ${x.river}` : ''}`}>
                    {x.name}{x.river ? <small style={{ fontWeight: 400, color: 'var(--hud-t3)', marginLeft: 4 }}>{x.river}</small> : null}
                  </span>
                  <div style={{ display: 'inline-flex', alignItems: 'center', gap: 4, flex: 'none' }} onClick={e => e.stopPropagation()}>
                    <button type="button" className="hud-btn ghost sm" style={{ height: 22, padding: '0 7px', fontSize: 11 }}
                      onClick={() => runSectionTrace(x)}>
                      溯源
                    </button>
                  </div>
                </div>
                <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 4, fontSize: 11, fontVariantNumeric: 'tabular-nums' }}>
                  {metrics.map(mt => {
                    const overMetric = isSectionMetricOver(x, mt.k)
                    return <div key={mt.k} style={{ display: 'flex', alignItems: 'baseline', justifyContent: 'space-between', padding: '2px 5px', borderRadius: 4, background: overMetric ? 'rgba(255,77,79,0.14)' : 'rgba(15,34,62,0.5)' }}>
                      <span style={{ color: 'var(--hud-t3)', fontSize: 10 }}>{mt.lbl}</span>
                      <b className="num" style={{ fontVariantNumeric: 'tabular-nums', color: missing ? 'var(--hud-t3)' : overMetric ? '#ff6b6d' : 'var(--hud-t1)' }}>{mt.v}</b>
                    </div>
                  })}
                </div>
                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6, fontSize: 10.5, color: 'var(--hud-t3)' }}>
                  <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                    现状 {missing ? '缺测' : (x.className || '--')}{over && x.overFactors?.length ? ` · 超：${x.overFactors.join(' / ')}` : ''}
                  </span>
                  <span className="num" style={{ flex: 'none', fontVariantNumeric: 'tabular-nums' }}>
                    {missing || !(x.ts || x.asOf) ? '--' : tsLabel(x.ts || x.asOf)}
                  </span>
                </div>
              </div>
            })}
          </div>
        )}
      </div>
    </HudPanel>
    <HudPanel title={sec ? `${sec.name} · 7日趋势（目标${sec.targetName}）` : '断面水质趋势'} icon="flask"
      style={{ flex: 'none', height: sec ? 210 : 96, minHeight: sec ? 210 : 96 }}>
      {!sec ? <div className="hud-empty">选择断面查看近 7 天水质</div> : secO ? <HudChart option={secO} /> : <div className="hud-skel" style={{ height: 150 }} />}
    </HudPanel>
  </>

  const det = detail.data?.outfall?.id === sel?.id ? detail.data : null

  const fingerprint = <OutfallTraceCard key={sel?.id} outfall={sel} detail={det} points={(pts.data || []).filter(p => p.targetId === sel?.id)} dryDay={ed?.dryFlow?.isDryDay} traceData={tr?.id === sel?.id ? tr?.data : null} />
  const right = (tr || secTr) ? <>
    <HudPanel title={secTr ? `断面逐级溯源（O06）· ${secTr.data?.section?.name || sec?.name || ''}` : `排口污染溯源 · ${tr.data?.outfall?.code || sel?.code || ''}`}
      icon="route" ext={<button className="hud-btn ghost sm" onClick={backToList}><Icon n="chevLeft" s={13} />返回清单</button>} flex={1}>
      {(tr?.loading || secTr?.loading) && <div className="hud-skel" style={{ height: 160 }} />}
      {secTr?.data && <div className="drh-scroll" style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
        <div className="dr2-chain">
          {(secTr.data.profile || []).map((p, idx) => <React.Fragment key={p.stage}>
            <div className="dr2-chain-node"><b>{p.label}</b><span className="t-muted num">COD {p.cod} · NH3 {p.nh3}</span></div>
            {idx < secTr.data.profile.length - 1 && <Icon n="arrowRight" s={12} c="var(--hud-t3)" />}
          </React.Fragment>)}
        </div>
        <HudKv cols={4} items={[
          { k: '嫌疑排口', v: secTr.data.outfalls?.length, unit: '个', n: 0 },
          { k: '上游管段', v: secTr.data.segments, unit: '段', n: 0 },
          { k: '管长', v: secTr.data.lengthKm, unit: 'km', n: 2 },
          { k: '关联户', v: secTr.data.householdsTotal, unit: '户', n: 0, color: 'var(--hud-warn)' },
        ]} />
        {secTr.data.fingerprintMatches?.length > 0 && <div style={{ fontSize: 11, color: 'var(--hud-t2)' }}>
          <b>X39 水质指纹匹配：</b>
          {secTr.data.fingerprintMatches.map(fp => <HudTag key={fp.code} c="cyan" style={{ marginLeft: 4 }}>{fp.industry}·{fp.name} {fmt(fp.similarity, 0)}%</HudTag>)}
        </div>}
        <HudAlertList items={(secTr.data.suspects || []).map((x, i) => ({
          id: x.id, x, lv: x.risk === '高' ? 1 : 2,
          tag: <HudTag c={x.risk === '高' ? 'red' : 'orange'}>No.{i + 1}</HudTag>,
          title: `${x.name} · ${x.industry} · 许可 ${x.permit} · 日排 ${fmt(x.dailyFlow, 0)} m³/d`,
        }))} onItem={a => map && m.flyTo([a.x.lng, a.x.lat], 16)} empty="上游暂无重点排水户" />
      </div>}
      {tr?.data && <div className="drh-scroll" style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
        {fingerprint}
        <HudAiCard {...aiProps(tr.data.ai)} style={{ flex: 'none' }} />
        <HudKv cols={4} items={[
          { k: '上游管段', v: tr.data.segments, unit: '段', n: 0 },
          { k: '管长', v: tr.data.lengthKm, unit: 'km', n: 2 },
          { k: '关联户', v: tr.data.households, unit: '户', n: 0, color: 'var(--hud-warn)' },
          { k: '周边混接', v: tr.data.nearHouseholds, unit: '户', n: 0 },
        ]} />
        <HudAlertList items={tr.data.suspects.map((x, i) => ({
          id: x.h.id, x, lv: x.score >= 60 ? 1 : 2,
          tag: <HudTag c={x.score >= 60 ? 'red' : 'orange'}>No.{i + 1}</HudTag>,
          title: `${x.h.name} · ${x.h.industry} · ${x.reasons.join('；')}`,
          time: `${Math.round(x.score)}分`,
        }))} onItem={a => setSus(a.x)} empty="上游未发现登记排水户" />
      </div>}
    </HudPanel>
  </> : <>
    <HudPanel title={rightListTab === 'dry' ? '旱天排水异常排口（O02）' : '排口排查整治清单（O01）'} icon="list"
      ext={<HudSeg items={[{ k: 'all', t: '全部排口' }, { k: 'dry', t: `旱天出流(${ed?.dryFlow?.count ?? 0})` }]} value={rightListTab} onChange={setRightListTab} />} flex={1}>
      {rightListTab === 'all' ? <>
        <div className="drh-bar" style={{ marginBottom: 6 }}>
          <HudDropdown value={f.kind} onChange={v => set('kind', v)} items={[{ k: '', t: '全部类型' }, ...Object.entries(OUT_KIND).map(([k, t]) => ({ k, t }))]} />
        </div>
        <div className="drh-scroll">
          <HudAlertList
            items={outItems}
            onItem={a => setSel(a.r)}
            empty="无符合条件的排口"
          />
        </div>
        {list.data && <MiniPager page={page} size={SIZE} total={list.data.total} onChange={setPage} />}
      </> : (!ed?.dryFlow ? <div className="hud-skel" style={{ height: 140 }} /> : <>
        <CaliberNote text={`近24h雨量 ${ed.dryFlow.rain24hMm}mm（${ed.dryFlow.isDryDay ? '旱天' : '非旱天'}）· 估日排 ${fmt(ed.dryFlow.estDailyM3, 0)}m³ · 实测告警 ${ed.dryFlow.realAlarmCount || 0} · 演示样本 ${ed.dryFlow.demoSampleCount || 0}`} style={{ marginBottom: 6 }} />
        <div className="drh-bar"><HudTag c="red">实测告警 {ed.dryFlow.realAlarmCount || 0}</HudTag><HudTag c="orange">演示样本 {ed.dryFlow.demoSampleCount || 0}</HudTag></div>
        <div className="drh-scroll">
          <HudAlertList items={(ed.dryFlow.items || []).map(x => ({
            id: x.id, x, lv: 1,
            tag: <HudTag c={(STAGE_TAG[x.stage] || ['red'])[0]}>{(STAGE_TAG[x.stage] || ['', x.stage])[1]}</HudTag>,
            title: `${x.code}（${x.river}）· 流量 ${x.dryFlowM3h} m³/h · 持续 ${x.dryDurationH}h · ${x.owner}`,
            time: `${fmt(x.estDailyM3, 0)}m³`,
          }))}
          onItem={a => setSel(a.x)} />
        </div>
      </>)}
    </HudPanel>
    <HudPanel title={sel ? `${sel.code} · 整治视频水量（O01–O03）` : '排口详情与监测'} icon="drop"
      ext={sel && <>
        {det?.meta?.cameraCode && <button className="hud-btn ghost sm" onClick={() => setVideoModal({
          title: `${sel.code} · 排口监控视频（O03）`, code: det.meta.cameraCode, online: det.meta.cameraOnline,
          metrics: `估算日水量 ${fmt(det.meta.estDailyM3, 0)} m³/d · 旱天流量 ${fmt(det.meta.dryFlowM3h, 1)} m³/h · 责任主体 ${det.meta.owner}`,
        })}><Icon n="video" s={12} />视频</button>}
        <button className="hud-btn sm" onClick={() => runTrace(sel)}><Icon n="route" s={13} />溯源</button>
      </>} flex={1.3}>
      <div className="dr-pro-tabs">{[{ k: 'trace', t: '晴天出流指纹' }, { k: 'monitor', t: '排口监测与整治' }].map(tab => <button key={tab.k} type="button" className={'hud-btn ghost sm' + (detailTab === tab.k ? ' dr-pro-tab-active' : '')} aria-pressed={detailTab === tab.k} onClick={() => setDetailTab(tab.k)}>{tab.t}</button>)}</div>
      {detailTab === 'trace' ? <div className="drh-scroll" style={{ minHeight: 180, flex: '1 1 180px', overflow: 'auto' }}>{fingerprint}</div> : !sel ? <div className="hud-empty">点击地图或清单中的排口查看详情</div> : <>
        {det && <div style={{ marginBottom: 6 }}>
          <div className="drh-bar" style={{ marginBottom: 4 }}>
            <HudTag c={(STAGE_TAG[det.meta?.stage] || ['gray'])[0]}>{det.stageLabel || '建档'}</HudTag>
            <span className="drh-hint">{det.meta?.owner || '--'} · 估算日水量 <b className="num t-cyan">{fmt(det.meta?.estDailyM3, 0)}</b> m³/d</span>
          </div>
          {sel.dryFlow && <div className="drh-hint" style={{ color: 'var(--hud-danger)' }}>晴天出流 <span className="num">{fmt(det.meta?.dryFlowM3h, 1)}</span> m³/h（持续 <span className="num">{fmt(det.meta?.dryDurationH, 1)}</span>h）</div>}
        </div>}
        <div style={{ flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column' }}><PointSeries points={pts.data} empty="该排口未安装水质在线监测" /></div>
      </>}
    </HudPanel>
  </>

  if (stageMode === '3d') return <>
    <style>{'.outfall-river-safe-stage > .f3d-shell { height: 100%; min-height: 0; max-height: none; border: 0; border-radius: inherit; }'}</style>
    <div className="outfall-river-safe-stage" style={{ position: 'fixed', top: 122, left: 16, right: 16, bottom: 68, zIndex: 32, borderRadius: 12, overflow: 'hidden', background: '#040b16', border: '1px solid rgba(56,189,248,.32)', boxShadow: '0 14px 42px rgba(0,0,0,.55)' }}>
      <Suspense fallback={<div className="hud-empty">排口河道 3D 断面加载中…</div>}>
        <OutfallRiver3D outfall={sel || all.data?.list?.[0]} section={sec || ext.data?.sections?.list?.[0]} blackOdor={ext.data?.blackOdor?.items?.[0]} detail={detail.data} onClose={() => setStageMode('map')} />
      </Suspense>
      <button className="hud-btn sm" style={{ position: 'absolute', right: 74, top: 22, zIndex: 40, boxShadow: '0 8px 24px rgba(0,0,0,.45)' }} onClick={() => setStageMode('map')}>返回排口溯源图</button>
    </div>
  </>

  const riverBackwaterM = stormHydraulics?.flood?.riverBackwaterM ?? 0
  const csoPlumePct = Math.round((stormHydraulics?.flood?.csoPlumeIntensity ?? 0.1) * 100)
  const pipeFillPct = Math.round((stormHydraulics?.pipe?.fillRatio ?? 0.32) * 100)
  const backwaterStatus = riverBackwaterM >= 1.1 ? '拍门受压/顶托风险' : riverBackwaterM >= 0.35 ? '外江水位抬升' : '自由出流'
  const midStyle = panelsFolded ? { left: 20, right: 20, maxWidth: 1180, margin: '0 auto' } : { left: 428, right: 428 }
  const blStyle = panelsFolded
    ? { left: 20, maxWidth: sus ? 'calc(100% - 356px)' : 'calc(100% - 40px)' }
    : { left: 428, maxWidth: sus ? 'calc(100% - 1168px)' : 'calc(100% - 856px)' }
  const popStyle = { right: panelsFolded ? 20 : 428, maxHeight: 'calc(100% - 370px)' }

  return <>
    <VideoPreviewModal video={videoModal} onClose={() => setVideoModal(null)} />
    <HudStage bg={<Map3D m={m} className="drh-safe-map" />}>
      <HudCols width={392} left={panelsFolded ? null : left} right={panelsFolded ? null : right} />
      <div className="drh-mid drh-layout-responsive" style={midStyle}>
        <div className="drh-float" style={{ padding: '6px 10px' }}><div className="row" style={{ justifyContent: 'space-between', gap: 8 }}>
          <HudSeg items={[{ k: 'map', t: '🗺️ 排口溯源图' }, { k: '3d', t: '🌊 排口河道 3D 断面' }]} value={stageMode} onChange={setStageMode} />
          <span className="drh-hint" style={{ color: 'var(--hud-warn)', flex: '1 1 220px', minWidth: 0 }}>排口演示样本与 IoT 实测告警分开统计；种子/估算数据不计入实测超标告警</span>
          <div style={{ display: 'inline-flex', alignItems: 'center', gap: 6, flex: 'none' }}>
            <P5BPanel domain="drainage" topic="outfall" title="生态补水 · 河道巡查" compact />
            <button type="button" className={panelsFolded ? 'hud-btn ai sm' : 'hud-btn ghost sm'} onClick={() => setPanelsFolded(v => !v)} title={panelsFolded ? '展开两侧悬浮面板' : '轻量化折叠侧栏以欣赏实景 3D'}>
              <Icon n="panelToggle" s={13} />{panelsFolded ? '展开侧栏' : '收起侧栏'}
            </button>
          </div>
        </div></div>
        <HudKpis>
          <HudKpi k="排口总数" icon="drop" v={s?.total} n={0} unit="个" sub={`雨水 ${k('rain')} · 溢流 ${k('cso')} · 厂区 ${k('plant')}`} />
          <HudKpi k="整治销号率(O01)" icon="checkSq" v={ed?.funnel?.closeRate} n={1} unit="%" color="var(--hud-ok)" sub={`已销号 ${ed?.funnel?.closed ?? '--'} / 已整治 ${ed?.funnel?.rectified ?? '--'}`} />
          <HudKpi k="旱天异常排水(O02)" icon="alert" v={ed?.dryFlow?.count} n={0} unit="个" color="var(--hud-danger)" glow={ed?.dryFlow?.count ? 'danger' : undefined} sub={`估日排 ${fmt(ed?.dryFlow?.estDailyM3, 0)} m³`} />
          <HudKpi k="排口视频在线(O03)" icon="video" v={ed?.video?.onlineRate} n={1} unit="%" color="var(--hud-primary)" sub={`在线 ${ed?.video?.onlineCount ?? '--'}/${ed?.video?.boundCount ?? '--'} 路`} />
          <HudKpi k="断面达标率(O04)" kind="gauge" v={ed?.sections?.reachRate} pct={ed?.sections?.reachRate} unit="%" ringColor="var(--hud-ok)" sub={`黑臭轻/重 ${(ed?.blackOdor?.counts?.mild || 0) + (ed?.blackOdor?.counts?.severe || 0)} 条`} />
        </HudKpis>
        <div className="drh-row" style={{ flexWrap: 'wrap' }}>
          <div className="drh-float"><div className="row">
            {[['net', '连贯管网'], ['outs', '排口'], ['secs', '考核断面'], ['bo', '黑臭四指标']].map(([key, lbl]) =>
              <label key={key} className="drh-chk"><input type="checkbox" checked={showLayers[key]} onChange={e => setShowLayers(x => ({ ...x, [key]: e.target.checked }))} />{lbl}</label>)}
          </div></div>
          <div className="drh-float" role="region" aria-label="本地暴雨工况推演同步卡" style={{ flex: '1 1 460px', maxWidth: 660, padding: '6px 10px', gap: 5 }}>
            <div className="row" style={{ justifyContent: 'space-between', gap: 6 }}>
              <span style={{ display: 'inline-flex', alignItems: 'center', gap: 5, fontWeight: 600, color: 'var(--hud-t1)', fontSize: 11.5 }}>
                <Icon n="cloudRain" s={13} c="var(--hud-primary)" />
                本地暴雨工况推演（不修改实测报警口径）
              </span>
              <div style={{ display: 'inline-flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                <HudSeg items={STORM_PRESETS.map(p => ({ k: p.key, t: p.label }))} value={stormState.preset} onChange={setStormPreset} />
                <button type="button" className={stormState.playing ? 'hud-btn ai sm' : 'hud-btn ghost sm'} style={{ height: 24, padding: '0 8px', fontSize: 11 }} onClick={toggleStormPlay}>
                  {stormState.playing ? '暂停' : '演进'}
                </button>
              </div>
            </div>
            <div className="row" style={{ justifyContent: 'space-between', fontSize: 11.5, color: 'var(--hud-t2)' }}>
              <span>降雨 <b className="num t-cyan">{Math.round(stormState.rainMmH)}</b> mm/h · 历时 <b className="num">{stormState.durationH.toFixed(1)}</b>h</span>
              <span>外江顶托 <b className="num" style={{ color: riverBackwaterM >= 1.1 ? 'var(--hud-danger)' : 'var(--hud-primary)' }}>+{riverBackwaterM.toFixed(2)} m</b>（{backwaterStatus}）</span>
              <span>CSO 溢流推演 <b className="num" style={{ color: csoPlumePct >= 65 ? 'var(--hud-orange)' : 'var(--hud-aqua)' }}>{csoPlumePct}%</b></span>
              <span>管网充盈 <b className="num">{pipeFillPct}%</b></span>
            </div>
          </div>
        </div>
      </div>
      <div className="drh-bl drh-float" style={blStyle} aria-label="地图图例"><div className="row">
        <span className="drh-lg"><i className="dot" style={{ background: '#3ff2ff', borderRadius: 1 }} />雨水/溢流口</span>
        <span className="drh-lg"><i className="dot" style={{ background: '#ff4d4f', borderRadius: 1 }} />旱天出流</span>
        <span className="drh-lg"><i className="dot" style={{ background: '#2ee6a6' }} />断面达标</span>
        <span className="drh-lg"><i className="dot" style={{ background: '#ff4d4f' }} />断面超标</span>
        <span className="drh-lg"><i className="dot" style={{ background: '#94a3b8' }} />断面缺测</span>
        <span className="drh-lg"><i className="dot" style={{ background: '#ff8a3d' }} />黑臭风险水体</span>
        {(tr?.data || secTr?.data) && <span className="drh-lg"><i style={{ background: 'linear-gradient(90deg,#3ff2ff,#ff7a37)' }} />溯源链</span>}
      </div></div>
      {sus && <div className="hud-map-popup drh-pop" style={popStyle}>
        <div className="drh-pop-h"><span>{sus.h.name}</span>
          <span className="drh-x" onClick={() => setSus(null)} title="关闭"><Icon n="x" s={14} /></span></div>
        <div className="drh-bar" style={{ marginBottom: 0 }}><span className="t-muted">{sus.h.industry} · {sus.h.level}</span>{hhRiskTag(sus.h.risk)}{permitTag(sus.h.permit)}
          <span className="drh-sp" /><b className="num" style={{ color: scoreC(sus.score), fontSize: 18 }}>{Math.round(sus.score)}</b></div>
        <div className="drh-bar" style={{ marginBottom: 0 }}>{sus.reasons.map(r => <HudTag key={r} c="orange">{r}</HudTag>)}</div>
      </div>}
    </HudStage>
  </>
}
