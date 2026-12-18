import React, { useEffect, useMemo, useState } from 'react'
import { useLocation } from 'react-router-dom'
import { api } from '../../../api'
import { DataTable, fmt } from '../../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudChart, HudSeg, HudTag, HudAlertList } from '../../../components/hud'
import { LEG } from '../shared/common'
import { wapi } from '../shared/wapi'
import { HudRange, WwTop, WwCap, Loading, Empty } from '../shared/hud'
import T25Quality from './T25Block'
import QualityPro from './pro/QualityPro'
import '../shared/wwtp.css'

const QUALITY_CSS = `
.ww-q-chain-panel .hud-panel-h{height:34px;padding:0 12px}
.ww-q-chain-panel .hud-panel-b{padding:7px 10px}
.ww-q-strip{display:grid;grid-template-columns:minmax(0,1.18fr) minmax(0,1fr);gap:10px;align-items:stretch}
.ww-q-flow{display:grid;grid-template-columns:minmax(0,1fr) 12px minmax(0,1fr) 12px minmax(0,1fr) 12px minmax(0,1fr) 12px minmax(0,1.08fr);gap:4px;align-items:center}
.ww-q-step{height:100%;min-width:0;padding:6px 8px;border-radius:7px;border:1px solid rgba(148,195,240,.18);background:rgba(8,22,44,.58);display:flex;flex-direction:column;justify-content:space-between;gap:3px;font-variant-numeric:tabular-nums}
.ww-q-step.ok{border-color:rgba(52,211,153,.42);background:rgba(6,40,36,.34)}
.ww-q-step.warn{border-color:rgba(251,191,36,.48);background:rgba(48,34,10,.36)}
.ww-q-step.danger{border-color:rgba(248,113,113,.54);background:rgba(54,14,22,.4)}
.ww-q-step-h{display:flex;align-items:center;justify-content:space-between;gap:4px;font-size:12px;font-weight:600;color:#f1f5f9;white-space:nowrap}
.ww-q-step-sub{font-size:10.5px;color:#8fb0cf;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.ww-q-step-vals{font-size:11px;line-height:1.4;color:#dbeafe}
.ww-q-arrow{text-align:center;color:#38bdf8;font-size:12px;font-weight:700;user-select:none}
.ww-q-margins{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:8px}
.ww-q-mcard{min-width:0;padding:6px 9px;border-radius:7px;border:1px solid rgba(148,195,240,.18);background:rgba(8,22,44,.58);display:flex;flex-direction:column;justify-content:space-between;gap:3px;font-variant-numeric:tabular-nums}
.ww-q-mcard.ok{border-color:rgba(52,211,153,.35)}
.ww-q-mcard.warn{border-color:rgba(251,191,36,.5);background:rgba(45,32,10,.32)}
.ww-q-mcard.danger{border-color:rgba(248,113,113,.55);background:rgba(52,14,20,.38)}
.ww-q-mcard-h{display:flex;align-items:center;justify-content:space-between;gap:4px;font-size:12px;font-weight:600;color:#f8fafc}
.ww-q-mcard-v{display:flex;align-items:baseline;justify-content:space-between;gap:4px;font-size:11px;color:#9ec5ea}
.ww-q-mcard-v b{font-family:var(--font-num);font-size:15px;color:#f8fafc}
.ww-q-mbar{position:relative;height:6px;border-radius:99px;background:rgba(148,195,240,.16);margin:2px 0;overflow:visible}
.ww-q-mfill{height:100%;border-radius:99px;transition:width .35s}
.ww-q-mmark{position:absolute;top:-2px;bottom:-2px;width:1.5px;background:#fbbf24}
.ww-q-mcard-ft{display:flex;align-items:center;justify-content:space-between;gap:4px;font-size:10.5px;white-space:nowrap}
`

const ITEMS = [['cod_out', 'COD', 1], ['nh3_out', '氨氮', 2], ['tn_out', '总氮', 2], ['tp_out', '总磷', 2]]
const RANGES = [{ k: '7d', t: '近7天', days: 7, preset: 'last_7d' }, { k: '30d', t: '近30天', days: 30, preset: 'last_30d' }]
const LV = { 1: ['red', '紧急'], 2: ['orange', '重要'], 3: ['amber', '一般'] }
const rateCls = r => r == null ? '' : r >= 99.9 ? 'ok' : r >= 95 ? 'warn' : 'bad'
const ago = t => {
  if (!t) return ''
  const m = Math.round((Date.now() - new Date(t)) / 60000)
  return m < 60 ? `${m}分钟前` : m < 1440 ? `${Math.floor(m / 60)}小时前` : `${Math.floor(m / 1440)}天前`
}
const IN_CODES = { cod_out: 'cod_in', nh3_out: 'nh3_in', tn_out: 'tn_in', tp_out: 'tp_in' }
const STD_LABEL = '苏州特别排放限值 / GB 18918 一级A'
const num = v => v == null || v === '' || !Number.isFinite(Number(v)) ? null : Number(v)
// 限值余量 % = (日均限值 − 实测均值) / 日均限值；任一缺失返回 null（显示 --，不补零），负值表示已超限值
const marginOf = (avg, lim) => { const a = num(avg), l = num(lim); return a != null && l != null && l > 0 ? (l - a) / l * 100 : null }
// 去除率 % = (进水 − 出水) / 进水；进水缺失或 ≤0 时无意义，返回 null
const removalOf = (inV, outV) => { const i = num(inV), o = num(outV); return i != null && o != null && i > 0 && o >= 0 ? (i - o) / i * 100 : null }
const pct = (v, n = 1) => v == null ? '--' : (+v).toFixed(n) + '%'
const marginColor = (m, warnPct = 20) => m == null ? undefined : m < 0 ? 'var(--hud-danger)' : m <= warnPct ? 'var(--hud-warn)' : 'var(--hud-ok)'
const marginState = (m, warnPct = 20) => m == null
  ? { key: 'none', tag: 'gray', label: '缺测' }
  : m < 0 ? { key: 'danger', tag: 'red', label: '超限' }
  : m <= warnPct ? { key: 'warn', tag: 'amber', label: '临限预警' }
  : { key: 'ok', tag: 'green', label: '安全裕度' }

const heatVM = { dimension: 2, min: 0, max: 110, calculable: false, orient: 'horizontal', left: 'center', bottom: 2, itemWidth: 10, itemHeight: 200, textStyle: { color: '#9ec5ea', fontSize: 11 },
  inRange: { color: ['#0c2a52', '#1e6fb8', '#2dd4bf', '#fbbf24', '#fb923c', '#f87171'] }, text: ['占限值110%', '0%'] }

// 水质合规 /wwtp/quality（E 范式）：顶部范围条 + 5 张 KPI + 页内三视图切换（合规总览 / 厂级合规研判 / 质控与许可），锁在 1080 舞台内
const VIEWS = [{ k: 'overview', t: '合规总览' }, { k: 'pro', t: '厂级合规研判' }, { k: 'qc', t: '质控与许可' }]

export default function Quality() {
  const { search } = useLocation()
  const [view, setView] = useState(() => {
    const tab = new URLSearchParams(search).get('tab')
    return VIEWS.some(v => v.k === tab) ? tab : 'overview'
  })
  const [rk, setRk] = useState('30d')
  const [hk, setHk] = useState('all')
  const [cp, setCp] = useState(null)
  const [byPlant, setByPlant] = useState(null)
  const [byIn, setByIn] = useState(null)   // 各厂进水四项期间均值（去除率口径）
  const [alarms, setAlarms] = useState(null)
  const [qPid, setQPid] = useState(null)   // 页内选中厂站 ID
  const [stageData, setStageData] = useState(null) // 选中厂工艺沿程与最新监测态势
  const r = RANGES.find(x => x.k === rk)

  useEffect(() => {
    let active = true
    setCp(null); setByPlant(null); setByIn(null)
    wapi.compliance({ days: r.days }).then(d => active && setCp(d)).catch(() => active && setCp({ plants: [], summary: [], periods: [], days: [], heat: {}, hourDist: {} }))
    api.metricQuery({ metrics: ITEMS.map(i => i[0]), groupBy: 'plant', timeRange: { preset: r.preset } }).then(d => active && setByPlant(d)).catch(() => active && setByPlant({ rows: [] }))
    api.metricQuery({ metrics: Object.values(IN_CODES), groupBy: 'plant', timeRange: { preset: r.preset } }).then(d => active && setByIn(d)).catch(() => active && setByIn({ rows: [] }))
    return () => { active = false }
  }, [rk])

  useEffect(() => {
    let active = true
    wapi.alarms({ category: '水质', status: 'active' }).then(d => active && setAlarms(d.list)).catch(() => active && setAlarms([]))
    return () => { active = false }
  }, [])

  const qPlant = cp?.plants?.some(p => p.plantId === qPid) ? qPid : cp?.plants?.[0]?.plantId
  const qPlantObj = cp?.plants?.find(p => p.plantId === qPlant)
  const qPlantName = qPlantObj?.name

  useEffect(() => {
    if (!qPlant || view !== 'overview') { setStageData(null); return }
    let active = true
    setStageData(null)
    Promise.all([
      api.plantOverview(qPlant).catch(() => null),
      api.plantUnits(qPlant).catch(() => []),
      wapi.unitStats(qPlant).catch(() => []),
      wapi.productionDetail(qPlant).catch(() => null),
    ]).then(([ov, units, ustats, prod]) => {
      if (active) setStageData({ pid: qPlant, ov, units: Array.isArray(units) ? units : [], ustats: Array.isArray(ustats) ? ustats : [], prod })
    })
    return () => { active = false }
  }, [qPlant, view])

  const single = cp?.plants?.length === 1
  const warnRatio = num(cp?.warn) ?? 0.8
  const warnMarginPct = (1 - warnRatio) * 100
  const limit = useMemo(() => {
    const out = {}
    ITEMS.forEach(([k]) => {
      const pLim = num(qPlantObj?.items?.[k]?.dailyLimit ?? qPlantObj?.items?.[k]?.limit)
      const sLim = num(cp?.summary?.find(s => s.code === k)?.dailyLimit ?? cp?.summary?.find(s => s.code === k)?.limit)
      out[k] = pLim ?? sLim
    })
    return out
  }, [cp, qPlantObj])

  const heatOpt = useMemo(() => {
    if (!cp || !byPlant) return null
    const base = { animation: false, tooltip: { trigger: 'item', confine: true }, visualMap: heatVM, grid: { left: 10, right: 16, top: 10, bottom: 56, containLabel: true } }
    if (hk === 'all' && !single) {
      const plants = byPlant.rows.map(x => x.dim)
      const data = []
      byPlant.rows.forEach((row, y) => ITEMS.forEach(([k], x) => {
        const sLim = num(cp.summary?.find(s => s.code === k)?.limit)
        if (num(row[k]) != null && sLim != null && sLim > 0) data.push([x, y, +(row[k] / sLim * 100).toFixed(1), row[k]])
      }))
      return { ...base,
        tooltip: { trigger: 'item', confine: true, formatter: p => {
          const code = ITEMS[p.value[0]][0]
          const sLim = num(cp.summary?.find(s => s.code === code)?.limit)
          return `${plants[p.value[1]]} · 出水${ITEMS[p.value[0]][1]}<br/>期间均值 ${p.value[3]} mg/L（限值 ${sLim ?? '--'}）<br/>占限值 <b>${p.value[2]}%</b>`
        } },
        xAxis: { type: 'category', data: ITEMS.map(i => '出水' + i[1]), splitArea: { show: true }, axisLabel: { color: '#9ec5ea', interval: 0 } },
        yAxis: { type: 'category', data: plants, axisLabel: { color: '#cbd5e1' } },
        series: [{ type: 'heatmap', data, label: { show: true, color: '#fff', formatter: p => p.value[2] + '%' }, itemStyle: { borderColor: '#071426', borderWidth: 2, borderRadius: 3 } }] }
    }
    const days = cp.days
    let rows, cell
    if (hk === 'all') {
      const pid = cp.plants[0]?.plantId
      rows = ITEMS.map(i => '出水' + i[1]); cell = (y, d) => cp.heat[pid]?.[ITEMS[y][0]]?.[d]
    } else {
      rows = cp.plants.map(p => p.name); cell = (y, d) => cp.heat[cp.plants[y].plantId]?.[hk]?.[d]
    }
    const data = []
    rows.forEach((_, y) => days.forEach((d, x) => { const v = cell(y, d); if (num(v) != null) data.push([x, y, +(v * 100).toFixed(1)]) }))
    return { ...base,
      tooltip: { trigger: 'item', confine: true, formatter: p => `${rows[p.value[1]]} · ${days[p.value[0]]}<br/>日最大值占限值 <b>${p.value[2]}%</b>` },
      xAxis: { type: 'category', data: days, splitArea: { show: true }, axisLabel: { color: '#7f9bb8', hideOverlap: true, formatter: v => String(v).length === 10 ? String(v).slice(5) : v } },
      yAxis: { type: 'category', data: rows, axisLabel: { color: '#cbd5e1' } },
      series: [{ type: 'heatmap', data, itemStyle: { borderColor: '#071426', borderWidth: 1 } }] }
  }, [cp, byPlant, hk, single])

  const hourOpt = useMemo(() => cp && {
    animation: false,
    grid: { left: 10, right: 14, top: 42, bottom: 10, containLabel: true },
    legend: { ...LEG, top: 0, left: 'center', type: 'scroll', itemGap: 10 },
    tooltip: { trigger: 'axis', confine: true },
    xAxis: { type: 'category', data: Array.from({ length: 24 }, (_, i) => i + '时'), axisLabel: { color: '#7f9bb8', interval: 2, hideOverlap: true, margin: 8 } },
    yAxis: { type: 'value', name: '小时数', minInterval: 1, nameTextStyle: { color: '#7f9bb8', fontSize: 11 }, axisLabel: { color: '#7f9bb8', margin: 8 } },
    series: ITEMS.map(([k, n], i) => ({ name: n, type: 'bar', stack: 'h', data: cp.hourDist[k] || [], barMaxWidth: 16, itemStyle: { color: ['#38bdf8', '#2dd4bf', '#fbbf24', '#fb923c'][i] } })),
  }, [cp])

  const sumOf = k => cp?.summary?.find(s => s.code === k)
  const totalOver = cp ? (cp.summary || []).reduce((a, s) => a + (num(s.over) ?? 0), 0) : null
  const totalNear = cp ? (cp.summary || []).reduce((a, s) => a + (num(s.near) ?? 0), 0) : null
  const measuredDays = (cp?.summary || []).reduce((a, s) => a + (num(s.measuredDays) ?? 0), 0)
  const passDays = (cp?.summary || []).reduce((a, s) => a + (num(s.passDays) ?? 0), 0)

  const inRows = Object.fromEntries((byIn?.rows || []).map(x => [x.dim, x]))
  const qRows = (cp?.plants || []).flatMap(p => ITEMS.map(([k, n]) => {
    const it = p.items?.[k], inV = num(inRows[p.name]?.[IN_CODES[k]]), outV = num(it?.avg), lim = num(it?.dailyLimit ?? it?.limit)
    return { plantId: p.plantId, plant: p.name, code: k, name: n, inV, outV, limit: lim, instantLimit: num(it?.instantLimit), max: num(it?.max), rate: num(it?.rate), removal: removalOf(inV, outV), margin: marginOf(outV, lim) }
  }))
  const plantTightMargin = useMemo(() => {
    const map = new Map()
    ;(cp?.plants || []).forEach(p => {
      const ms = ITEMS.map(([k, n]) => {
        const it = p.items?.[k]
        const m = marginOf(it?.avg, it?.dailyLimit ?? it?.limit)
        return m == null ? null : { code: k, name: n, margin: m }
      }).filter(Boolean)
      if (!ms.length) { map.set(p.plantId, null); return }
      map.set(p.plantId, ms.reduce((min, cur) => cur.margin < min.margin ? cur : min))
    })
    return map
  }, [cp])

  const marginSum = Object.fromEntries(ITEMS.map(([k]) => { const s = sumOf(k); return [k, marginOf(s?.avg, s?.dailyLimit ?? s?.limit)] }))
  const tightSum = useMemo(() => {
    const valid = ITEMS.map(([k, n]) => ({ code: k, name: n, m: marginSum[k] })).filter(x => x.m != null)
    return valid.length ? valid.reduce((a, b) => b.m < a.m ? b : a) : null
  }, [marginSum])

  const hourEmpty = cp && !ITEMS.some(([k]) => (cp.hourDist[k] || []).some(v => v > 0))
  const alarmItems = alarms?.map(a => ({
    id: a.id, lv: a.level, raw: a, time: ago(a.createdAt),
    tag: <HudTag c={LV[a.level]?.[0] || 'cyan'}>{LV[a.level]?.[1] || '提示'}</HudTag>,
    title: `${a.source === 'ai' ? 'AI 预测 · ' : ''}${a.plantName} · ${a.title}`,
  }))
  const rateKpi = (a, b) => [a, b].map(([k, n]) => { const s = sumOf(k); const rv = num(s?.rate); return { k: `${n}达标率`, v: s && num(s.measuredDays) > 0 ? rv : null, n: 2, unit: '%', color: s && num(s.measuredDays) > 0 && rv != null && rv < 99.9 ? 'var(--hud-warn)' : undefined } })

  const selectPlant = (plantId, plantName) => {
    const id = plantId ?? cp?.plants?.find(p => p.name === plantName)?.plantId
    if (id != null) setQPid(id)
  }

  // 选中厂站 5 段工艺链路与总排口四项余量预警（严格采用实测数据，缺测标 --）
  const activeStage = stageData?.pid === qPlant ? stageData : null
  const ovL = activeStage?.ov?.latest || {}
  const plantStd = activeStage?.ov?.plant?.standard || STD_LABEL
  const unitsList = activeStage?.units || []
  const unitStatsMap = useMemo(() => new Map((activeStage?.ustats || []).map(u => [u.unitId, u])), [activeStage])
  const matrixByStage = useMemo(() => {
    const m = new Map()
    ;(activeStage?.prod?.matrix || []).forEach(g => m.set(g.stage, g.items || []))
    return m
  }, [activeStage])

  const summarizeUnits = filterFn => {
    const matched = unitsList.filter(filterFn)
    if (!matched.length) return { count: 0, names: '', run: null, total: null }
    let run = 0, total = 0, hasStat = false
    matched.forEach(u => {
      const st = unitStatsMap.get(u.id)
      if (st && num(st.total) != null) {
        hasStat = true
        run += num(st.status?.running) ?? 0
        total += num(st.total)
      }
    })
    return { count: matched.length, names: matched.map(u => u.name).join(' / '), run: hasStat ? run : null, total: hasStat ? total : null }
  }

  const bioUnits = summarizeUnits(u => u.stage === '生物处理' && !u.name.includes('二沉') && !u.name.includes('膜'))
  const sedUnits = summarizeUnits(u => u.name.includes('二沉') || u.name.includes('膜池'))
  const deepUnits = summarizeUnits(u => u.stage === '深度处理' || u.stage === '消毒')

  const qPlantInRow = qPlantName ? inRows[qPlantName] : null
  const outfallCards = ITEMS.map(([code, name, dg]) => {
    const it = qPlantObj?.items?.[code]
    const lim = num(it?.dailyLimit ?? it?.limit ?? limit[code])
    const instLim = num(it?.instantLimit ?? sumOf(code)?.instantLimit)
    const avgV = num(it?.avg)
    const nowV = num(ovL[code])
    const inAvg = num(qPlantInRow?.[IN_CODES[code]])
    const inNow = num(ovL[IN_CODES[code]])
    const margin = marginOf(avgV, lim)
    const headroom = avgV != null && lim != null && lim > 0 ? lim - avgV : null
    const ratio = avgV != null && lim != null && lim > 0 ? avgV / lim * 100 : null
    const state = marginState(margin, warnMarginPct)
    const removal = removalOf(inAvg, avgV) ?? removalOf(inNow, nowV)
    return { code, name, dg, lim, instLim, avgV, nowV, margin, headroom, ratio, state, removal }
  })

  const outfallWorst = useMemo(() => {
    const valid = outfallCards.filter(x => x.margin != null)
    if (!valid.length) return null
    return valid.reduce((a, b) => b.margin < a.margin ? b : a)
  }, [outfallCards])
  const outfallOverallState = !outfallWorst ? { key: '', tag: 'gray', label: '待接入' }
    : outfallWorst.margin < 0 ? { key: 'danger', tag: 'red', label: '存在超限' }
    : outfallWorst.margin <= warnMarginPct ? { key: 'warn', tag: 'amber', label: '临限预警' }
    : { key: 'ok', tag: 'green', label: '全面达标' }

  const bioLiveItems = (matrixByStage.get('生物处理') || []).filter(x => x.value != null && x.source === 'iot_live')
  const sedLiveItems = (matrixByStage.get('二沉') || matrixByStage.get('膜分离') || []).filter(x => x.value != null && x.source === 'iot_live')
  const deepLiveItems = [...(matrixByStage.get('深度处理') || []), ...(matrixByStage.get('消毒') || [])].filter(x => x.value != null && x.source === 'iot_live')

  return <div className="ww-e ww-quality-page" style={{ position: 'relative', overflow: 'hidden', gap: 10, gridTemplateColumns: 'repeat(3,minmax(0,1fr))',
    gridTemplateRows: view === 'overview' ? '40px minmax(96px,auto) auto minmax(0,1fr) minmax(0,1fr)' : '40px minmax(96px,auto) minmax(0,1fr)' }}>
    <style>{QUALITY_CSS}</style>
    <WwTop style={{ gridColumn: '1/-1' }} left={<>
      <WwCap k="统计范围" v={cp?.plants?.length ?? '--'} unit="座污水厂" />
      <HudSeg value={view} onChange={setView} items={VIEWS} />
      <span className="t-muted" style={{ fontSize: 12, whiteSpace: 'nowrap' }}>
        {plantStd}（国标日均值 + 2025年第24号公告修改单瞬时值〔2026-03-01起施行〕 + 企标内控；日均 COD≤{limit.cod_out ?? '--'} · 氨氮≤{limit.nh3_out ?? '--'} · TN≤{limit.tn_out ?? '--'} · TP≤{limit.tp_out ?? '--'} mg/L，临限 {(warnRatio * 100).toFixed(0)}%）
      </span>
      {cp?.plants?.length > 1 && <select aria-label="选择污水厂" value={qPlant || ''} onChange={e => setQPid(+e.target.value)} style={{ marginLeft: 8, height: 30, padding: '0 8px', borderRadius: 6, background: '#0d1e38', color: '#dbeafe', border: '1px solid rgba(148,195,240,.3)' }}>
        {cp.plants.map(p => <option key={p.plantId} value={p.plantId}>{p.name}</option>)}
      </select>}
    </>} right={<HudRange value={rk} onChange={setRk} ranges={RANGES} />} />

    <HudKpis style={{ gridColumn: '1/-1' }}>
      <HudKpi k="出水综合达标率（四项日均）" icon="checkSq" v={measuredDays > 0 ? passDays / measuredDays * 100 : null} n={2} unit="%" color="var(--hud-ok)"
        sub={cp?.rateBasis ? `国标日均达标 ${passDays} / 实测 ${measuredDays} 项日 · 修改单瞬时值与企标内控另行判定` : 'GB 18918-2002 日均值判定；同步展示修改单瞬时值与企标内控'} />
      <HudKpi k="COD / 氨氮" icon="drop" kind="dual" sv={rateKpi(ITEMS[0], ITEMS[1])} />
      <HudKpi k="总氮 / 总磷" icon="flask" kind="dual" sv={rateKpi(ITEMS[2], ITEMS[3])} />
      <HudKpi k="超限 / 临限预警" icon="alert" kind="dual" sv={[
        { k: '超限小时', v: totalOver, n: 0, unit: 'h', color: totalOver ? 'var(--hud-danger)' : 'var(--hud-ok)' },
        { k: '临限预警', v: totalNear, n: 0, unit: 'h', color: 'var(--hud-warn)' },
      ]} />
      <HudKpi k="排口最紧余量 / 预警" icon="shield"
        v={tightSum ? tightSum.m : null} n={1} unit="%"
        color={marginColor(tightSum?.m, warnMarginPct)}
        glow={tightSum && tightSum.m < 0 ? 'danger' : tightSum && tightSum.m <= warnMarginPct ? 'warn' : undefined}
        sub={tightSum ? `${tightSum.name}余量最小 · 未关闭预警 ${alarms?.length ?? '--'} 条` : `预警时段 ${cp?.periodsTotal ?? '--'} 段`} />
    </HudKpis>

    {view === 'pro' ? (qPlant ? <QualityPro key={qPlant + '/' + rk} pid={qPlant} days={r.days} plantName={qPlantName} /> : <Loading />)
      : view === 'qc' ? (qPlant ? <T25Quality pid={qPlant} /> : <Loading />)
      : <>
    <HudPanel className="ww-q-chain-panel" title={`全流程水质达标判别与排口余量预警 · ${qPlantName || '--'}`} icon="route" style={{ gridColumn: '1/-1' }}
      ext={<span style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
        <span>标准：{plantStd}</span>
        <HudTag c="green">安全裕度 &gt;{warnMarginPct.toFixed(0)}%</HudTag>
        <HudTag c="amber">临限预警 0~{warnMarginPct.toFixed(0)}%</HudTag>
        <HudTag c="red">超限 &lt;0%</HudTag>
      </span>}>
      <div className="ww-q-strip">
        <div className="ww-q-flow" aria-label="工艺段达标判别链路">
          <div className="ww-q-step">
            <div className="ww-q-step-h"><span>1. 进水</span><HudTag c={num(ovL.inflow) != null ? 'cyan' : 'gray'}>{num(ovL.inflow) != null ? '在测' : '缺测'}</HudTag></div>
            <div className="ww-q-step-vals num">
              COD {fmt(num(ovL.cod_in), 0)} · NH₃ {fmt(num(ovL.nh3_in), 1)}<br />
              TN {fmt(num(ovL.tn_in), 1)} · TP {fmt(num(ovL.tp_in), 2)} <small className="t-muted">mg/L</small>
            </div>
            <div className="ww-q-step-sub">进水实测负荷输入端</div>
          </div>
          <div className="ww-q-arrow">→</div>
          <div className={`ww-q-step ${num(ovL.do_avg) != null && num(ovL.do_avg) < 1.2 ? 'warn' : bioUnits.count ? 'ok' : ''}`}>
            <div className="ww-q-step-h"><span>2. 生物段</span><HudTag c={bioUnits.run != null ? 'green' : 'gray'}>{bioUnits.run != null ? `${bioUnits.run}/${bioUnits.total}运行` : '台账待核'}</HudTag></div>
            <div className="ww-q-step-vals num">
              DO {fmt(num(ovL.do_avg), 2)} <small className="t-muted">mg/L</small><br />
              MLSS {fmt(num(ovL.mlss), 0)} <small className="t-muted">mg/L</small>
            </div>
            <div className="ww-q-step-sub" title={bioUnits.names}>{bioLiveItems.length ? `在线实测 ${bioLiveItems.length} 项` : bioUnits.names || '生物反应池'}</div>
          </div>
          <div className="ww-q-arrow">→</div>
          <div className={`ww-q-step ${sedUnits.count ? 'ok' : ''}`}>
            <div className="ww-q-step-h"><span>3. 二沉</span><HudTag c={sedUnits.run != null ? 'cyan' : 'gray'}>{sedUnits.run != null ? `${sedUnits.run}/${sedUnits.total}运行` : sedUnits.count ? '在册' : '无独立段'}</HudTag></div>
            <div className="ww-q-step-vals num">
              {sedLiveItems.length ? sedLiveItems.slice(0, 2).map(x => `${x.name} ${fmt(x.value, 2)}`).join(' · ') : '泥水分离工况监测'}
            </div>
            <div className="ww-q-step-sub" title={sedUnits.names}>{sedLiveItems.length ? '在线实测接入' : sedUnits.count ? '暂无独立在线水质仪' : '膜分离工艺集成'}</div>
          </div>
          <div className="ww-q-arrow">→</div>
          <div className={`ww-q-step ${deepUnits.count ? 'ok' : ''}`}>
            <div className="ww-q-step-h"><span>4. 深度处理</span><HudTag c={deepUnits.run != null ? 'green' : 'gray'}>{deepUnits.run != null ? `${deepUnits.run}/${deepUnits.total}运行` : '在册'}</HudTag></div>
            <div className="ww-q-step-vals num">
              COD削减 {pct(outfallCards[0].removal)}<br />
              TP削减 {pct(outfallCards[3].removal)}
            </div>
            <div className="ww-q-step-sub" title={deepUnits.names}>{deepLiveItems.length ? `在线实测 ${deepLiveItems.length} 项` : deepUnits.names || '深度过滤与消毒'}</div>
          </div>
          <div className="ww-q-arrow">→</div>
          <div className={`ww-q-step ${outfallOverallState.key}`}>
            <div className="ww-q-step-h"><span>5. 总排口</span><HudTag c={outfallOverallState.tag}>{outfallOverallState.label}</HudTag></div>
            <div className="ww-q-step-vals num">
              达标率 <b style={{ color: outfallOverallState.key === 'danger' ? 'var(--hud-danger)' : 'var(--hud-ok)' }}>{qPlantObj && num(qPlantObj.measuredDays) > 0 ? fmt(qPlantObj.rate, 2) + '%' : '--'}</b><br />
              最紧 {outfallWorst ? `${outfallWorst.name} ${outfallWorst.margin < 0 ? '超' + pct(-outfallWorst.margin) : '余' + pct(outfallWorst.margin)}` : '--'}
            </div>
            <div className="ww-q-step-sub">{r.t}日均红线判别终点</div>
          </div>
        </div>

        <div className="ww-q-margins" aria-label="总排口四项限值余量预警">
          {outfallCards.map(c => {
            const barPct = c.ratio == null ? 0 : Math.min(100, Math.max(0, c.ratio))
            const barCol = c.state.key === 'danger' ? '#f87171' : c.state.key === 'warn' ? '#fbbf24' : c.state.key === 'ok' ? '#34d399' : '#64748b'
            return <div key={c.code} className={`ww-q-mcard ${c.state.key}`}>
              <div className="ww-q-mcard-h">
                <span>出水 {c.name}</span>
                <HudTag c={c.state.tag}>{c.state.label}</HudTag>
              </div>
              <div className="ww-q-mcard-v">
                <span>均值 <b>{c.avgV != null ? fmt(c.avgV, c.dg) : '--'}</b></span>
                <span>限 ≤{c.lim ?? '--'}{c.instLim != null && c.instLim > 0 ? ` / 瞬${c.instLim}` : ''}</span>
              </div>
              <div className="ww-q-mbar" title={`最新小时值 ${c.nowV != null ? fmt(c.nowV, c.dg) + ' mg/L' : '--'} · 期间均值占日均限值 ${c.ratio != null ? fmt(c.ratio, 1) + '%' : '--'}；黄线为 ${(warnRatio * 100).toFixed(0)}% 临限预警线`}>
                <div className="ww-q-mfill" style={{ width: `${barPct}%`, background: barCol }} />
                <i className="ww-q-mmark" style={{ left: `${warnRatio * 100}%` }} />
              </div>
              <div className="ww-q-mcard-ft num">
                <span style={{ color: marginColor(c.margin, warnMarginPct) || '#7f9bb8', fontWeight: 600 }}>
                  {c.margin == null ? '裕度 --' : c.margin < 0 ? `超限 ${pct(-c.margin)}` : `裕度 ${pct(c.margin)}`}
                </span>
                <span className="t-muted">
                  {c.headroom == null ? '余 --' : c.headroom < 0 ? `超+${fmt(-c.headroom, c.dg)}` : `余${fmt(c.headroom, c.dg)}`} mg/L
                </span>
              </div>
            </div>
          })}
        </div>
      </div>
    </HudPanel>

    <HudPanel title="限值占比热力图" icon="grid" style={{ gridColumn: '1/3' }}
      ext={<HudSeg items={[{ k: 'all', t: single ? '四项×日' : '厂×四项' }, ...ITEMS.map(([k, n]) => ({ k, t: n + (single ? '×日' : ' 厂×日') }))]} value={hk} onChange={setHk} />}>
      {heatOpt ? <HudChart key={hk + rk} option={heatOpt} /> : <Loading />}
    </HudPanel>
    <HudPanel title={single ? `${cp.plants[0].name} · 出水四项合规明细` : '各厂出水四项达标与余量'} icon="list" bodyStyle={{ display: 'flex', flexDirection: 'column', padding: '6px 10px' }}
      ext={!single && qPlantName ? <span style={{ color: 'var(--hud-primary)' }}>已选：{qPlantName}</span> : null}>
      {!cp ? <Loading /> : !(single ? cp.summary : cp.plants).length ? <Empty /> : <div className="ww-scroll">{single ? <DataTable rows={cp.summary} rowKey="code" columns={[
        { k: 'name', t: '指标', r: x => <span style={{ color: '#f1f5f9' }}>{x.name}</span> },
        { k: 'rate', t: '达标率', r: x => <b className={'ww-rate ' + rateCls(num(x.measuredDays) > 0 ? x.rate : null)}>{num(x.measuredDays) > 0 ? fmt(x.rate, 2) + '%' : '--'}</b> },
        { k: 'near', t: '预警/超限h', r: x => <span className="num"><span style={{ color: 'var(--hud-warn)' }}>{x.near}</span> / <span style={{ color: x.over ? 'var(--hud-danger)' : 'var(--hud-ok)' }}>{x.over}</span></span> },
        { k: 'avg', t: '均值/限值', r: x => <span className="num">{fmt(x.avg, 2)} / <span className="t-muted">{x.dailyLimit ?? x.limit}</span></span> },
        { k: 'max', t: '峰值', r: x => { const lim = num(x.dailyLimit ?? x.limit), mx = num(x.max); return <span className="num">{fmt(mx, 2)} <small className="t-muted">({mx != null && lim > 0 ? fmt(mx / lim * 100, 0) + '%' : '--'})</small></span> } },
        { k: 'margin', t: '限值余量', r: x => { const m = marginOf(x.avg, x.dailyLimit ?? x.limit); return <b className="num" style={{ color: marginColor(m, warnMarginPct) }}>{m == null ? '--' : m < 0 ? '超 ' + pct(-m) : '余 ' + pct(m)}</b> } },
        { k: 'removal', t: '去除率', r: x => <span className="num">{pct(qRows.find(y => y.code === x.code)?.removal)}</span> },
      ]} /> : <DataTable rows={cp.plants} rowKey="plantId" selected={qPlant} onRow={p => setQPid(p.plantId)} columns={[
        { k: 'name', t: '厂站', r: p => <span style={{ color: p.plantId === qPlant ? 'var(--hud-primary)' : '#f1f5f9', fontWeight: p.plantId === qPlant ? 600 : 400 }}>{p.name}</span> },
        ...ITEMS.map(([k, n]) => ({ k, t: n, r: p => { const it = p.items?.[k]; const m = marginOf(it?.avg, it?.dailyLimit ?? it?.limit); return it ? <span title={`${n} 均值 ${fmt(it.avg, 2)} / 限值 ${it.dailyLimit ?? it.limit} · 余量 ${pct(m)} · 预警 ${it.near} h`}>
          <span className={'ww-rate ' + rateCls(num(it.measuredDays) > 0 ? it.rate : null)}>{num(it.measuredDays) > 0 ? fmt(it.rate, 1) + '%' : '--'}</span>{it.near > 0 && <small style={{ color: 'var(--hud-warn)' }}> 警{it.near}h</small>}</span> : '--' } })),
        { k: 'tight', t: '最紧余量', r: p => { const t = plantTightMargin.get(p.plantId); return t ? <b className="num" style={{ color: marginColor(t.margin, warnMarginPct) }} title={`最紧因子：${t.name}`}>{t.name} {t.margin < 0 ? '超' + pct(-t.margin) : pct(t.margin)}</b> : '--' } },
        { k: 'rate', t: '综合', r: p => <b className={'ww-rate ' + rateCls(num(p.measuredDays) > 0 ? p.rate : null)}>{num(p.measuredDays) > 0 ? fmt(p.rate, 2) + '%' : '--'}</b> },
      ]} />}</div>}
      {cp?.plants?.length > 0 && <div className="t-muted" style={{ fontSize: 11, marginTop: 4, flex: 'none', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>
        {!single ? '点击厂站联动上方工艺链与余量预警 · 警nh 为占限值≥80%小时数' : '余量=(日均限值−实测均值)/日均限值 · 负值为超限'}
      </div>}
    </HudPanel>

    <HudPanel title="超限/预警时段 · 按小时分布" icon="chart">
      {!cp ? <div className="hud-skel" style={{ flex: 1 }} /> : hourEmpty ? <Empty text="期间无超限/预警时段" /> : <HudChart key={'h' + rk} option={hourOpt} />}
    </HudPanel>
    <HudPanel title="超限/预警时段明细" icon="clock" bodyStyle={{ display: 'flex', flexDirection: 'column', padding: '6px 10px' }}
      ext={<span>共 {cp?.periodsTotal ?? 0} 段{cp?.periodsTotal > (cp?.periods?.length || 0) ? `，显示最新 ${cp.periods.length} 段` : '，最新在前'}</span>}>
      {!cp ? <Loading /> : !cp.periods?.length ? <Empty text="期间无超限/预警时段" /> : <div className="ww-scroll"><DataTable rows={cp.periods.map((p, i) => ({ ...p, id: i }))} onRow={p => selectPlant(p.plantId, p.plantName)} columns={[
        { k: 'plantName', t: '厂站', w: 64, r: p => <span style={{ color: p.plantName === qPlantName ? 'var(--hud-primary)' : undefined, fontWeight: p.plantName === qPlantName ? 600 : 400 }}>{p.plantName}</span> },
        { k: 'name', t: '指标', w: 72 },
        { k: 'start', t: '开始时间', r: p => <span className="num">{p.start.slice(5)}</span> },
        { k: 'hours', t: '时长', w: 44, r: p => <span className="num">{p.hours}h</span> },
        { k: 'peak', t: '峰值/占比', r: p => <span className="num">{p.peak} <small style={{ color: p.level === 'over' ? 'var(--hud-danger)' : 'var(--hud-warn)' }}>({fmt(p.ratio * 100, 0)}%)</small></span> },
        { k: 'level', t: '级别', w: 54, r: p => p.level === 'over' ? <HudTag c="red">超限</HudTag> : <HudTag c="amber">预警</HudTag> },
      ]} /></div>}
    </HudPanel>
    <HudPanel title="超标风险预警" icon="bell" style={{ position: 'relative' }} ext={<span>水质类 · 未关闭 <b className="num" style={{ color: 'var(--hud-warn)' }}>{alarms?.length ?? '--'}</b> 条</span>}
      bodyStyle={{ display: 'flex', flexDirection: 'column' }}>
      <div className="ww-scroll">
        <HudAlertList items={alarmItems} empty="暂无水质预警"
          onItem={a => selectPlant(a.raw?.plantId, a.raw?.plantName)}
          act={a => <>
            {(a.raw.plantId === qPlant || (!a.raw.plantId && a.raw.plantName === qPlantName)) && <HudTag c="cyan">已选中</HudTag>}
            <HudTag c={a.raw.status === 'open' ? 'amber' : 'green'}>{a.raw.status === 'open' ? '未确认' : '已确认'}</HudTag>
          </>} />
      </div>
    </HudPanel>
    </>}
  </div>
}
