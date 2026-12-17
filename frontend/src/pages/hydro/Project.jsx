// 水利工程运行管理：全屏工程一张图（按安全类别着色，点击工程看档案气泡）+ 顶部 5 KPI
// 左栏：工程风险排名（按类型筛选）/ 各单位巡检与资金执行；右栏：大坝鉴定与监测超极值标签分页
// 工程台账、巡检记录深链业务系统（/biz/equip/ledger、/biz/equip/inspect），驾驶舱只读
import React, { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react'
import P5BPanel from '../drainage/P5BPanel'
import { Chart, fmt } from '../../components/ui'
import { CaliberPopover, CompactEmpty, HudPanel, HudKpis, HudKpi, HudAlertList, HudTag, HudDeepLink, HudStage, Icon } from '../../components/hud'
import { addPointLayer, bindInteraction, setData, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { useApi } from '../../api'
import { hydApi } from './api'
import { hydF1Api } from './api_f1'
import { F1SafetyChart, F1Exceed, F1DamPie, F1DamList } from './f1'
import {
  SupFloat, SupPop, SupKpi, SupSeg, SupRole, usePerm, SUP_C, SUP_LEGEND,
  supCatAxis, supValAxis, supLine, supBar,
} from '../supply/common'
import { useSupMap3D, useSupFit3D } from '../supply/stage3d'
import Map3D from '../../components/map3d/Map3D'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import { HYD_SAFE, hydLoading } from './common'
import { Y11Kpis, Y11Left, Y11Right } from './Y11Dashboard'
import { useStormSim } from '../../components/twin3d/stormSim'
import StormSimBar from '../../components/twin3d/StormSimBar'

const HUD_COL_W = 404
const STORM_BANDS = [[8, '小雨'], [18, '中雨'], [35, '大雨'], [50, '暴雨'], [70, '大暴雨'], [Infinity, '特大暴雨']]
function stormGrade(rainMmH) {
  const rain = Number(rainMmH) || 0
  if (rain <= 0) return { level: 0, name: '晴天基准' }
  const index = STORM_BANDS.findIndex(([max]) => rain < max)
  const i = index < 0 ? STORM_BANDS.length - 1 : index
  return { level: i + 1, name: STORM_BANDS[i][1] }
}
function StormGateCard({ storm }) {
  const rain = Number(storm.state?.rainMmH) || 0
  const grade = stormGrade(rain)
  const inflow = Number(storm.hydraulics?.hydro?.reservoirInflowMult) || 1
  const gate = Number(storm.hydraulics?.hydro?.gateOpenSuggest) || 0
  return <div role="status" aria-label="本地暴雨工况推演" style={{ display: 'flex', flexWrap: 'wrap', gap: '4px 12px', alignItems: 'center', color: '#fde68a', fontSize: 12, lineHeight: 1.45, fontVariantNumeric: 'tabular-nums' }}>
    <b style={{ color: '#fbbf24' }}>本地暴雨推演</b>
    <span>{rain > 0 ? `${grade.level}/6 档 · ${grade.name}` : '晴天基准'} · {Math.round(rain)} mm/h · 历时 {(Number(storm.state?.durationH) || 0).toFixed(1)}/6.0 h</span>
    <span>来水洪峰 {inflow.toFixed(2)}×</span>
    <span>水闸泄流建议开度 {Math.round(gate * 100)}%</span>
    <span>不替代实测水情，不远控现场闸门</span>
  </div>
}

const csvVal = (v, digits) => {
  if (v == null || v === '') return '--'
  if (digits != null) {
    const num = Number(v)
    return Number.isFinite(num) ? num.toFixed(digits) : '--'
  }
  return String(v)
}
const csvTime = v => {
  if (v == null || v === '') return '--'
  const dt = new Date(v)
  return Number.isNaN(dt.getTime()) ? String(v) : dt.toLocaleString('zh-CN', { hour12: false })
}
function downloadProjectCsv(filename, headers, rows) {
  const esc = v => {
    const s = v == null || v === '' ? '--' : String(v)
    return /[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
  }
  const lines = [headers.map(esc).join(','), ...rows.map(r => r.map(esc).join(','))]
  const blob = new Blob(['\uFEFF' + lines.join('\r\n')], { type: 'text/csv;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
const isBuildingOrHazard = p => Boolean(
  p && (
    (p.defects || 0) > 0
    || p.due
    || (p.safetyClass || 1) >= 2
    || /在建|建设|施工/.test(String(p.status || p.state || p.stage || ''))
    || (p.builtYear != null && Number(p.builtYear) >= new Date().getFullYear())
  )
)
const projectStatusLabel = p => {
  if (!p) return '--'
  if (/在建|建设|施工/.test(String(p.status || p.state || p.stage || '')) || (p.builtYear != null && Number(p.builtYear) >= new Date().getFullYear())) return '在建'
  const tags = []
  if ((p.safetyClass || 1) >= 2) tags.push(`${HYD_SAFE[p.safetyClass]?.[0] || ''}工程`)
  if ((p.defects || 0) > 0) tags.push(`带隐患(${p.defects})`)
  if (p.due) tags.push('鉴定到期')
  return tags.length ? tags.join(' · ') : '正常在运'
}

const KINDS = [['', '全部'], ['水库', '水库'], ['水闸', '水闸'], ['泵站', '泵站'], ['堤防', '堤防']]
const safeTag = s => <HudTag c={HYD_SAFE[s]?.[2] || 'gray'}>{HYD_SAFE[s]?.[0] || '--'}</HudTag>
const SAFE_LV = { 3: 1, 2: 2, 1: 4 }
const rateC = v => v >= 90 ? SUP_C.ok : v >= 70 ? SUP_C.warn : SUP_C.danger
const rateGlow = v => v == null || v >= 90 ? undefined : v >= 70 ? 'warn' : 'danger'
const safeR = c => c >= 3 ? 6.5 : 5.5
const DamSafety3D = lazy(() => import('./safety3d/DamSafety3D'))

export default function Project() {
  const ov = useApi(() => hydApi.project(), [])
  const y11 = useApi(() => hydApi.y11(), [])
  const sf = useApi(() => hydF1Api.safety(), [])
  const gatesQ = useApi(() => hydF1Api.gates(), [])
  const hzQ = useApi(() => hydApi.hazards({ status: 'open', size: 100 }), [])
  const perm = usePerm(hydApi.perm)
  const [pid, setPid] = useState(null)
  const [scenePointId, setScenePointId] = useState(undefined)
  const [skind, setSkind] = useState('')
  const [view, setView] = useState('map')
  const [mode, setMode] = useState('project')
  const [rightTab, setRightTab] = useState('appraisal')
  const [leftOpen, setLeftOpen] = useState(true)
  const [rightOpen, setRightOpen] = useState(true)
  const storm = useStormSim()
  const stormActive = Number(storm.state?.rainMmH) > 0 || Boolean(storm.state?.playing)
  const d = ov.data
  const k = d?.kpi || {}
  const [kind, setKind] = useState('')
  const [statusFilter, setStatusFilter] = useState('all')
  const [prjQuery, setPrjQuery] = useState('')
  const [sel, setSel] = useState(null)
  const [pop, setPop] = useState(false)
  const basePs = useMemo(() => (d?.projects || []).filter(p => !kind || p.kind === kind), [d, kind])
  const hazardCount = useMemo(() => basePs.filter(isBuildingOrHazard).length, [basePs])
  const ps = useMemo(() => {
    const q = prjQuery.trim().toLowerCase()
    return basePs.filter(p => {
      if (statusFilter === 'hazard' && !isBuildingOrHazard(p)) return false
      if (statusFilter === 'normal' && isBuildingOrHazard(p)) return false
      if (!q) return true
      return [p.name, p.code, p.unit, p.kind, p.grade]
        .some(x => x && String(x).toLowerCase().includes(q))
    })
  }, [basePs, statusFilter, prjQuery])
  const cur = ps.find(p => p.id === sel) || ps[0]
  const dues = ps.filter(p => p.due)
  const capped = (d?.projects?.length || 0) < (k.projects || 0)
  const curIr = cur ? (cur.inspectPlan ? cur.inspectDone / cur.inspectPlan * 100 : 100) : 0
  const spts = useMemo(() => (sf.data?.points || []).filter(p => !skind || p.kind === skind), [sf.data, skind])
  const curP = spts.find(p => p.id === pid) || spts.find(p => p.exceeded) || spts[0]
  const pser = useApi(() => curP ? hydF1Api.safetySeries(curP.id) : Promise.resolve(null), [curP?.id])
  const pickPoint = id => { setPid(id); setScenePointId(id) }
  const pick = id => { setSel(id); setPop(true) }
  const psRef = useRef([]); psRef.current = ps
  const pickRef = useRef(pick); pickRef.current = pick
  const bothOpen = leftOpen && rightOpen
  const toggleBothPanels = () => {
    const next = !(leftOpen && rightOpen)
    setLeftOpen(next)
    setRightOpen(next)
  }

  const m = useSupMap3D({ zoom: 10 })
  const { map, ml, ready } = m

  useEffect(() => {
    if (!ready || !map || !ml) return
    const city = applyCity3DStyle(map)
    return () => city.remove()
  }, [ready, map, ml])

  useEffect(() => {
    if (!ready || !map || !ml) return
    const items = ps.filter(p => p.lat && p.lng).map(p => ({
      id: p.id, name: p.name, lng: p.lng, lat: p.lat,
      kind: p.kind === '水库' ? 'dam' : p.kind === '水闸' ? 'gate' : p.kind === '泵站' ? 'pump' : 'gate',
      state: p.due || p.safetyClass === 3 ? 'danger' : '',
    }))
    const layer = addThreeLandmarkLayer(map, ml, 'hyd-project-landmarks-3d', { items })
    return () => layer.remove()
  }, [ready, map, ml, ps])

  useEffect(() => {
    if (!ready || !map || !ml) return
    addPointLayer(map, 'prj-sel', { data: EMPTY_FC, color: '#ffffff', radius: ['get', 'r'], opacity: 0, strokeColor: '#ffffff', strokeWidth: 2.5 })
    addPointLayer(map, 'prj-pt', { data: EMPTY_FC, color: ['get', 'color'], radius: ['get', 'r'], strokeColor: '#021028', strokeWidth: 1.2, opacity: 1 })
    const off = bindInteraction(map, ml, ['prj-pt'], {
      tip: f => {
        const p = f.properties || {}
        return `<b>${escapeHtml(p.name)}</b>（${escapeHtml(p.kind)} · ${escapeHtml(p.grade)}）· ${escapeHtml(p.safeText)}<br/>${escapeHtml(p.unit)} · 建成 ${escapeHtml(p.builtYear)} 年（${escapeHtml(p.age)} 年）<br/>`
          + `安全鉴定 ${escapeHtml(p.appraisalYear)} 年${p.due === true || p.due === 'true' ? '（已到期）' : ''} · 缺陷 ${escapeHtml(p.defects)} 处<br/>巡检 ${escapeHtml(p.inspectDone)}/${escapeHtml(p.inspectPlan)} · 资金执行 ${escapeHtml(fmt(+p.useRate, 1))}% · 风险分 ${escapeHtml(fmt(+p.score, 1))}`
      },
      onClick: f => {
        const id = f.properties?.id
        if (id == null) return
        const p = psRef.current.find(x => String(x.id) === String(id))
        if (p) pickRef.current(p.id)
      },
    })
    return () => off()
  }, [ready, map, ml])

  useEffect(() => {
    if (!ready || !map) return
    const ok = ps.filter(p => p.lat && p.lng)
    setData(map, 'prj-pt', fc([...ok].sort((a, b) => (a.safetyClass || 1) - (b.safetyClass || 1)).map(p => pointFeature(p.lng, p.lat, {
      id: p.id, name: p.name, kind: p.kind, grade: p.grade, unit: p.unit, safeText: HYD_SAFE[p.safetyClass]?.[0] || '--',
      builtYear: p.builtYear, age: p.age, appraisalYear: p.appraisalYear, due: !!p.due, defects: p.defects,
      inspectDone: p.inspectDone, inspectPlan: p.inspectPlan, useRate: p.useRate, score: p.score,
      color: HYD_SAFE[p.safetyClass]?.[1] || SUP_C.primary, r: safeR(p.safetyClass),
    }))))
  }, [ready, map, ps])

  useEffect(() => {
    if (!ready || !map) return
    const c = cur && cur.lat && cur.lng ? cur : null
    setData(map, 'prj-sel', fc(c ? [pointFeature(c.lng, c.lat, { r: safeR(c.safetyClass) + 4.5 })] : []))
  }, [ready, map, ps, cur?.id])

  useSupFit3D(m, ps.map(p => [p.lng, p.lat]), d && ps.length && 'ok' + kind, { pad: [200, 450, 100, 450] })

  const units = d?.byUnit || []
  const unitO = useMemo(() => d && {
    animation: false,
    grid: { left: 10, right: 10, top: 30, bottom: 6, containLabel: true },
    legend: SUP_LEGEND,
    tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: supCatAxis(units.map(x => x.name), { interval: 0, rotate: units.length > 4 ? 24 : 0, width: 72, overflow: 'truncate' }),
    yAxis: [
      supValAxis('次', { scale: false, min: 0, splitNumber: 3, nameGap: 8 }),
      supValAxis('%', { position: 'right', splitLine: { show: false }, scale: false, min: 0, max: 100, splitNumber: 3, nameGap: 8 }),
    ],
    series: [
      supBar('计划巡检', units.map(x => x.plan || 0), 'rgba(56,189,248,.40)', { barMaxWidth: 12 }),
      supBar('完成巡检', units.map(x => x.done || 0), SUP_C.primary, { barMaxWidth: 12 }),
      supLine('巡检完成率', units.map(x => x.inspectRate || 0), SUP_C.ok, { yAxisIndex: 1, showSymbol: true, symbolSize: 5 }),
      supLine('资金执行率', units.map(x => x.useRate || 0), SUP_C.warn, { yAxisIndex: 1, showSymbol: true, symbolSize: 5, lineStyle: { color: SUP_C.warn, width: 1.5, type: 'dashed' } }),
    ],
  }, [d, units])
  const riskItems = d && ps.map(p => ({
    id: p.id, lv: SAFE_LV[p.safetyClass] || (p.due ? 3 : 4), tag: safeTag(p.safetyClass),
    title: `${p.name} · ${p.kind} · ${p.unit}${p.due ? ' · 鉴定到期' : ''}${p.defects ? ` · 缺陷 ${p.defects}` : ''}`, time: `风险 ${fmt(p.score, 1)}`,
  }))
  const appr = sf.data?.appraisal
  const exceeded = sf.data ? (sf.data.exceeded || []) : null
  const exceedCount = exceeded?.length || 0
  const ic = k.inspectRate != null ? rateC(k.inspectRate) : undefined
  const uc = k.useRate != null ? rateC(k.useRate) : undefined

  const exportProjectsCsv = () => {
    const rows = ps.map(p => {
      const ir = p.inspectPlan ? (p.inspectDone / p.inspectPlan) * 100 : null
      return [
        csvVal(p.code),
        csvVal(p.name),
        csvVal(p.kind),
        csvVal(p.grade),
        csvVal(p.unit),
        projectStatusLabel(p),
        csvVal(p.builtYear),
        csvVal(p.age),
        HYD_SAFE[p.safetyClass]?.[0] || '--',
        csvVal(p.appraisalYear),
        p.due ? '已到期' : '正常',
        csvVal(p.defects),
        csvVal(p.inspectDone),
        csvVal(p.inspectPlan),
        csvVal(ir, 1),
        csvVal(p.budget, 1),
        csvVal(p.used, 1),
        csvVal(p.useRate, 1),
        csvVal(p.score, 1),
      ]
    })
    const day = new Date().toISOString().slice(0, 10)
    downloadProjectCsv(
      `水利工程运行台账_${statusFilter === 'hazard' ? '在建与带隐患_' : ''}${day}.csv`,
      ['工程编码', '工程名称', '工程类型', '工程等别', '所属单位', '工程状态', '建成年份', '运行年限(年)', '安全类别', '最近鉴定年份', '鉴定到期', '未消缺陷(处)', '完成巡检(次)', '计划巡检(次)', '巡检完成率(%)', '年度预算(万元)', '已执行经费(万元)', '资金执行率(%)', '风险评分'],
      rows,
    )
  }

  const exportSafetyAndHazardsCsv = () => {
    const pointRows = spts.map(pt => [
      '安全监测点位',
      csvVal(pt.code),
      csvVal(pt.name),
      csvVal(pt.objectName),
      csvVal(pt.kind),
      pt.quality === 'missing' ? '--' : csvVal(pt.value, 3),
      csvVal(pt.unit),
      csvVal(pt.histMax, 3),
      csvVal(pt.histMin, 3),
      pt.exceeded ? `超历史极值(峰值 ${csvVal(pt.peak, 3)})` : '正常',
      `${csvVal(pt.source)} / ${csvVal(pt.quality)}`,
      csvTime(pt.collectedAt),
    ])
    const gateRows = (gatesQ.data?.gates || []).map(g => [
      '闸泵安全监测',
      csvVal(g.code),
      csvVal(g.name),
      csvVal(g.river),
      csvVal(g.kind),
      csvVal(g.actualPct, 1),
      '%',
      csvVal(g.cmdPct, 1),
      csvVal(g.flow, 1),
      `${csvVal(g.state)} · 开机 ${csvVal(g.on)}/${csvVal(g.units)}`,
      `${csvVal(g.source)} / ${csvVal(g.quality)}`,
      `上游水位 ${csvVal(g.upLevel, 2)} m · 采集 ${csvTime(g.collectedAt)}`,
    ])
    const hzRows = (hzQ.data?.list || []).map(h => [
      '险情隐患台账',
      csvVal(h.code),
      csvVal(h.leveeName),
      csvVal(h.location),
      csvVal(h.kind),
      csvVal(h.grade),
      '--',
      '--',
      '--',
      csvVal(h.status === 'reported' ? '已上报' : h.status === 'handling' ? '处置中' : h.status === 'closed' ? '已销号' : h.status),
      '业务台账',
      `${csvVal(h.remark)} (${csvTime(h.createdAt)})`,
    ])
    const defectRows = basePs.filter(isBuildingOrHazard).map(p => [
      '工程缺陷/超期台账',
      csvVal(p.code),
      csvVal(p.name),
      csvVal(p.unit),
      csvVal(p.kind),
      csvVal(p.defects),
      '处',
      csvVal(p.appraisalYear),
      csvVal(p.score, 1),
      projectStatusLabel(p),
      HYD_SAFE[p.safetyClass]?.[0] || '--',
      `巡检 ${csvVal(p.inspectDone)}/${csvVal(p.inspectPlan)}`,
    ])
    const day = new Date().toISOString().slice(0, 10)
    downloadProjectCsv(
      `闸泵安全监测与隐患台账_${day}.csv`,
      ['台账类别', '编码', '点位/闸泵/工程名称', '所属工程/河道/位置', '类型', '测值/实际开度/缺陷数', '单位', '历史极大/指令开度/鉴定年', '历史极小/泄量/风险分', '安全状态', '数据来源/类别', '备注/采集时间'],
      [...pointRows, ...gateRows, ...hzRows, ...defectRows],
    )
  }

  const kpis = <HudKpis>
    <SupKpi k="水利工程" icon="building" v={k.projects} unit="处" sub={`未消缺陷 ${k.defects ?? '--'} 处`} />
    <HudKpi kind="dual" k="安全类别" icon="shield" n={0} glow={k.class3 ? 'danger' : undefined} sv={[
      { k: '三类工程', v: k.class3, unit: '处', color: k.class3 ? SUP_C.danger : SUP_C.ok },
      { k: '二类工程', v: k.class2, unit: '处', color: k.class2 ? SUP_C.warn : undefined },
    ]} />
    <SupKpi k="大坝鉴定超期" icon="calendar" v={appr ? appr.overdue : k.due} unit={appr ? '座' : '处'}
      c={(appr ? appr.overdue : k.due) ? SUP_C.warn : SUP_C.ok}
      sub={appr ? `《水库大坝安全鉴定办法》下限 ${appr.cycleYears} 年 · 期满 ${appr.due} 座` : '水库/水闸 6 年 · 泵站/堤防 10 年'}
      glow={(appr ? appr.overdue : k.due) ? 'warn' : undefined} />
    <HudKpi kind="gauge" k="巡检完成率" icon="checkSq" v={k.inspectRate} unit="%" n={1} pct={k.inspectRate} ringColor={ic} color={ic}
      sub={`${k.inspectDone ?? '--'}/${k.inspectPlan ?? '--'} 次`} glow={rateGlow(k.inspectRate)} />
    <HudKpi kind="gauge" k="维养资金执行" icon="money" v={k.useRate} unit="%" n={1} pct={k.useRate} ringColor={uc} color={uc}
      sub={`${k.used != null ? fmt(k.used, 1) : '--'}/${k.budget != null ? fmt(k.budget, 1) : '--'} 万元`} glow={rateGlow(k.useRate)} />
  </HudKpis>

  const leftW = leftOpen ? HUD_COL_W : 0
  const rightW = rightOpen ? HUD_COL_W : 0
  const stageGap = {
    left: `calc(${leftW}px + (100% - ${leftW + rightW}px) / 2)`,
    transform: 'translateX(-50%)',
    maxWidth: `calc(100% - ${leftW + rightW}px - 28px)`,
    top: 108,
    boxSizing: 'border-box',
  }
  const left = <>
    {stormActive && (
      <HudPanel title="暴雨工况推演摘要" icon="cloudRain" flex="none" style={{ background: 'rgba(11,26,49,.56)' }} ext={<HudTag c="yellow">本地推演</HudTag>}>
        <StormGateCard storm={storm} />
      </HudPanel>
    )}
    <HudPanel title="工程风险排名" icon="list" flex={1.2}
      bodyStyle={{ padding: '6px 8px', display: 'flex', flexDirection: 'column', minHeight: 0 }}
      ext={<SupSeg value={kind} onChange={v => { setKind(v); setSel(null); setPop(false) }} options={KINDS} />}>
      {ov.error ? <div className="hud-empty">{ov.error}</div>
        : <>
          <div style={{ display: 'flex', alignItems: 'center', gap: 5, marginBottom: 6, flexWrap: 'wrap', flex: 'none' }}>
            <button type="button" className={'hyd-hud-collapse-btn num' + (statusFilter === 'hazard' ? ' on' : '')}
              aria-pressed={statusFilter === 'hazard'}
              onClick={() => { setStatusFilter(s => s === 'hazard' ? 'all' : 'hazard'); setSel(null); setPop(false) }}
              style={{ height: 24, padding: '0 8px', fontSize: 11 }}>
              在建/带隐患工程 ({hazardCount})
            </button>
            <input type="search" className="hyd-in" value={prjQuery} onChange={e => setPrjQuery(e.target.value)}
              placeholder="检索工程/编码/单位" aria-label="检索水利工程"
              style={{ height: 24, fontSize: 11, minWidth: 88 }} />
            <button type="button" className="hyd-hud-collapse-btn" onClick={exportProjectsCsv} disabled={!ps.length}
              style={{ height: 24, padding: '0 8px', fontSize: 11 }} title="导出在运水利工程台账 CSV（UTF-8 BOM，缺测输出 --）">
              <Icon n="file" s={12} />导出工程
            </button>
          </div>
          <div style={{ flex: 1, minHeight: 0, overflowY: 'auto' }}>
            <HudAlertList items={riskItems} empty={statusFilter === 'hazard' ? '当前无在建或带隐患工程' : '暂无工程'} onItem={a => pick(a.id)} />
          </div>
        </>}
    </HudPanel>
    <HudPanel title={`各${d?.groupBy || '单位'}巡检与资金执行`} icon="chart" flex={units.length ? 1 : 'none'} bodyStyle={{ padding: units.length ? 4 : '8px 10px' }} ext={<SupRole perm={perm} />}>
      {unitO ? (units.length ? <Chart option={unitO} /> : <CompactEmpty title="暂无单位巡检与资金统计" />) : hydLoading(ov)}
    </HudPanel>
  </>

  const right = <div className="hyd-prj-col">
    <div className="hyd-prj-tabs" role="tablist" aria-label="右侧工程安全与鉴定分页">
      <button type="button" role="tab" aria-selected={rightTab === 'appraisal'} className={'hyd-prj-tab' + (rightTab === 'appraisal' ? ' on' : '')} onClick={() => setRightTab('appraisal')}>大坝安全鉴定</button>
      <button type="button" role="tab" aria-selected={rightTab === 'safety'} className={'hyd-prj-tab' + (rightTab === 'safety' ? ' on' : '')} onClick={() => setRightTab('safety')}>
        <span>监测与超极值</span>
        {exceedCount > 0 && <HudTag c="red">{exceedCount}</HudTag>}
      </button>
    </div>
    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6, flex: 'none', flexWrap: 'wrap', padding: '0 2px' }}>
      <button type="button" className="hyd-hud-collapse-btn" onClick={exportSafetyAndHazardsCsv}
        disabled={!spts.length && !(gatesQ.data?.gates?.length) && !(hzQ.data?.list?.length) && !basePs.some(isBuildingOrHazard)}
        style={{ height: 24, padding: '0 9px', fontSize: 11 }} title="导出闸泵安全监测点位与隐患台账 CSV（UTF-8 BOM，缺测输出 --）">
        <Icon n="file" s={12} />导出监测与隐患 CSV
      </button>
      <HudDeepLink inline to="/biz/safety" params={{ from: '/hydro/project' }}>安全台账</HudDeepLink>
    </div>
    {rightTab === 'appraisal' ? <>
      <F1DamPie appraisal={appr} loading={sf.loading} error={sf.error} />
      <F1DamList appraisal={appr} loading={sf.loading} error={sf.error} legacyDue={k.due} />
    </> : <>
      <F1Exceed items={exceeded} flex={0.9} onPick={id => { pickPoint(id); setSkind('') }} />
      <F1SafetyChart point={curP} q={pser} kind={skind} flex={1.1} onKind={v => { setSkind(v); setPid(null); setScenePointId(undefined) }} />
    </>}
  </div>

  if (mode === 'project' && view === '3d') return <div className="hyd-3d-stage">
    <Suspense fallback={<div className="loading">大坝安全监测沙盘加载中…</div>}><DamSafety3D project={cur} safetyPoints={spts} selectedPointId={scenePointId === undefined ? curP?.id : scenePointId} onPickPoint={pickPoint} /></Suspense>
    <div data-blockers="" style={{ position: 'absolute', zIndex: 40, left: 16, top: 168, display: 'flex', flexDirection: 'column', alignItems: 'flex-start', gap: 8, maxWidth: 360 }}>
      <button type="button" className="hyd-3d-pill" style={{ boxShadow: '0 4px 18px rgba(0,0,0,.65)' }} onClick={() => setView('map')}>🗺️ 返回 GIS 地图</button>
      {stormActive && (
        <div style={{ padding: '7px 10px', borderRadius: 8, border: '1px solid rgba(251,191,36,.4)', background: 'rgba(69,36,8,.72)', pointerEvents: 'none' }}>
          <StormGateCard storm={storm} />
        </div>
      )}
    </div>
  </div>
  return <HudStage bg={<Map3D m={m} />}>
    <div className="hyd-hud-layer">
      <div className="sup-a-top">{mode === 'project' ? kpis : <Y11Kpis state={y11} />}</div>
      <div className="hyd-y11-toolbar" role="group" aria-label="工程与河湖态势切换" style={stageGap}>
        {[['project', '工程运行'], ['y11', '河湖四乱与河长问题']].map(([value, title]) => <button type="button" key={value} className={'hud-btn sm' + (mode === value ? ' primary' : '')} aria-pressed={mode === value} onClick={() => { setMode(value); setView('map'); setPop(false) }}>{title}</button>)}
        {mode === 'project' && <>
          <span className="hyd-toolbar-sep" aria-hidden="true" />
          <P5BPanel domain="hydro" topic="project" title="河湖四乱 · 视觉闭环 · 会商文书" compact />
          <HudDeepLink inline to="/biz/safety" params={{ from: '/hydro/project' }}>安全台账</HudDeepLink>
          <span className="hyd-toolbar-caliber" title="演示口径，非考核">演示口径 · 非考核</span>
        </>}
        {mode === 'y11' && <span className="sup-mute">只读态势 · 派单、整改与销号在业务系统办理</span>}
      </div>
      <div className="hud-cols" style={{ top: 106, bottom: 12 }}>
        {leftOpen && <div className="hud-col l" style={{ width: HUD_COL_W }}>{mode === 'project' ? left : <Y11Left state={y11} />}</div>}
        {rightOpen && <div className="hud-col r" style={{ width: HUD_COL_W }}>{mode === 'project' ? right : <Y11Right state={y11} />}</div>}
        <span className="hud-col-toggle l" style={{ left: leftOpen ? HUD_COL_W : 0 }} onClick={() => setLeftOpen(v => !v)} title={leftOpen ? '收起左侧面板' : '展开左侧面板'}>
          <Icon n={leftOpen ? 'chevLeft' : 'chevRight'} s={14} /></span>
        <span className="hud-col-toggle r" style={{ right: rightOpen ? HUD_COL_W : 0 }} onClick={() => setRightOpen(v => !v)} title={rightOpen ? '收起右侧面板' : '展开右侧面板'}>
          <Icon n={rightOpen ? 'chevRight' : 'chevLeft'} s={14} /></span>
      </div>
      {mode === 'project' && <SupFloat pos="tl" style={{ top: 156, left: leftOpen ? HUD_COL_W + 20 : 24, maxWidth: 300 }}>
        <div className="row" style={{ gap: 8 }}>
          <button type="button" className="hud-btn sm" onClick={() => setView(v => v === 'map' ? '3d' : 'map')}>{view === 'map' ? '🔬 大坝安全 3D 监测' : '🗺️ 工程分布'}</button>
          <button type="button" className={'hyd-hud-collapse-btn' + (!bothOpen ? ' on' : '')} onClick={toggleBothPanels}>{bothOpen ? '收起两侧 · 全屏三维' : '展开两侧面板'}</button>
        </div>
        <div className="row">
          {[1, 2, 3].map(s => <span key={s} className="sup-lg"><i style={{ background: HYD_SAFE[s][1] }} />{HYD_SAFE[s][0]}工程</span>)}
          <CaliberPopover label="口径" title="工程风险分与大坝安全鉴定口径" align="left">
            <div>风险分 = 安全类别 + 鉴定到期 + 缺陷 + 巡检与资金执行综合评分。</div>
            <div>大坝类别与超期年数按《水库大坝安全鉴定办法》统计（水库/水闸 6 年、泵站/堤防 10 年）。</div>
          </CaliberPopover>
        </div>
        <div className="row sup-mute">{kind || '全部'}{capped && d ? `（风险前 ${d.projects.length} 项内）` : ''} <b className="num" style={{ color: SUP_C.aqua }}>{ps.length}</b> 处 · 鉴定到期 <b className="num" style={{ color: SUP_C.warn }}>{dues.length}</b> 处</div>
      </SupFloat>}
      {mode === 'project' && (
        <div className="hyd-storm-dock">
          <StormSimBar scope="hydro" compact defaultCollapsed />
        </div>
      )}
      {pop && cur && <SupPop icon="building" title={cur.name} sub={`${cur.code || ''} · ${cur.kind} · ${cur.grade || ''} · ${cur.unit || ''}`} color={HYD_SAFE[cur.safetyClass]?.[1] || SUP_C.primary}
        style={{ right: rightOpen ? HUD_COL_W + 20 : 24, top: 156 }}
        onClose={() => setPop(false)} rows={[
          ['安全类别 · 风险分', <span className="num">{HYD_SAFE[cur.safetyClass]?.[0] || '--'} · {fmt(cur.score, 1)}</span>, HYD_SAFE[cur.safetyClass]?.[1]],
          ['建成年份', <span className="num">{cur.builtYear} 年（{cur.age} 年）</span>],
          ['最近鉴定', <span className="num">{cur.appraisalYear} 年{cur.due ? ' · 已到期' : ''}</span>, cur.due ? SUP_C.warn : undefined],
          ['未消缺陷', <span className="num">{cur.defects ?? 0} 处</span>, cur.defects ? SUP_C.orange : undefined],
          ['巡检完成', <span className="num">{cur.inspectDone}/{cur.inspectPlan} 次 · {fmt(curIr, 0)}%</span>, rateC(curIr)],
          ['维养经费执行', <span className="num">{fmt(cur.used, 1)} / {fmt(cur.budget, 1)} 万元 · {fmt(cur.useRate, 1)}%</span>, rateC(cur.useRate)],
        ]}
        foot={<div style={{ display: 'flex', flexWrap: 'wrap', gap: '4px 12px' }}>
          <HudDeepLink to="/biz/equip/inspect" params={{ id: cur.id }}>去业务系统查看巡检与缺陷</HudDeepLink>
          <HudDeepLink to="/biz/safety" params={{ id: cur.id, from: '/hydro/project' }}>安全台账</HudDeepLink>
        </div>} />}
    </div>
  </HudStage>
}
