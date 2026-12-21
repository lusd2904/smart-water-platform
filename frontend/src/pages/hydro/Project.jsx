// 水利工程运行管理：全屏工程一张图（按安全类别着色，点击工程看档案气泡）+ 顶部 5 KPI
// 左栏：工程风险排名（按类型筛选）/ 各单位巡检与资金执行；右栏：大坝鉴定与监测超极值标签分页（只读驾驶舱）
import React, { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react'
import P5BPanel from '../drainage/P5BPanel'
import { Chart, fmt } from '../../components/ui'
import { CaliberPopover, CompactEmpty, HudPanel, HudKpis, HudKpi, HudAlertList, HudTag, HudStage, Icon } from '../../components/hud'
import { addPointLayer, bindInteraction, setData, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { http, useApi } from '../../api'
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

const HUD_COL_W = 404
const isBuildingOrHazard = p => Boolean(
  p && (
    (p.defects || 0) > 0
    || p.due
    || (p.safetyClass || 1) >= 2
    || /在建|建设|施工/.test(String(p.status || p.state || p.stage || ''))
    || (p.builtYear != null && Number(p.builtYear) >= new Date().getFullYear())
  )
)

const KINDS = [['', '全部'], ['水库', '水库'], ['水闸', '水闸'], ['泵站', '泵站'], ['堤防', '堤防']]
const safeTag = s => <HudTag c={HYD_SAFE[s]?.[2] || 'gray'}>{HYD_SAFE[s]?.[0] || '--'}</HudTag>
const SAFE_LV = { 3: 1, 2: 2, 1: 4 }
const rateC = v => v >= 90 ? SUP_C.ok : v >= 70 ? SUP_C.warn : SUP_C.danger
const rateGlow = v => v == null || v >= 90 ? undefined : v >= 70 ? 'warn' : 'danger'
const safeR = c => c >= 3 ? 6.5 : 5.5
const DamSafety3D = lazy(() => import('./safety3d/DamSafety3D'))

const T58_METRIC_LABELS = {
  avg_ct_value: 'CT均值', avg_ct_required: 'CT要求值', passed_ct_pass: 'CT达标数',
  avg_pass_rate_pct: '合格率均值(%)', avg_report_type: '报告类别数',
  avg_svi_ml_g: 'SVI均值(mL/g)', avg_current_tmp_kpa: '跨膜压差均值(kPa)', avg_decay_rate_pct: '膜衰减率均值(%)',
  avg_recovery_rate_pct: 'CIP恢复率均值(%)', avg_total_fee_yuan: '加价金额均值(元)', avg_supplied_wan_m3: '再生水供水量均值(万m³)', avg_dry_solids_out_t: '干基出泥(t)',
  avg_water_test_passed: '水质复核通过数', passed_water_test_passed: '水质复核通过数', avg_overflow_vol_m3: '溢流量均值(m³)', avg_actual_length_m: '清疏长度均值(m)', avg_sludge_m3: '清淤量均值(m³)',
  avg_return_period_yr: '设计重现期(年)', avg_storage_fill_pct: '调蓄池充满率(%)', avg_est_overflow_wan_m3: '预计溢流量(万m³)',
  avg_latest_value: '最新监测值', avg_measured_val: '实测值', avg_actual_flow_m3s: '实测生态流量(m³/s)', avg_min_eco_flow_m3s: '生态流量下限(m³/s)', avg_guarantee_rate_pct: '生态流量达标率(%)',
  passed_qualified: '强检合格数', statusCounts: '检定状态', clean_statusCounts: '洗消状态', report_typeCounts: '报告类别',
  diag_statusCounts: '诊断状态', health_statusCounts: '膜健康状态', clean_modeCounts: 'CIP方式', contract_statusCounts: '合同状态', bill_statusCounts: '账单状态', customer_statusCounts: '用户状态', batch_statusCounts: '处置状态',
  rec_statusCounts: '整治状态', record_typeCounts: '事件类型', response_statusCounts: '控排状态', sim_statusCounts: '推演状态', sensor_typeCounts: '测点类型', safety_statusCounts: '安全状态', reading_gradeCounts: '读数等级', severity_gradeCounts: '险情等级', incident_statusCounts: '处置状态', cmd_statusCounts: '调度状态', eco_statusCounts: '生态状态', plan_stageCounts: '配水阶段',
}
const T58_STATUS_LABELS = {
  planned: '计划中', irrigating: '灌溉中', settled: '已结算', mild: '轻旱', moderate: '中旱', severe: '重旱', normal: '正常', warning: '预警', alert: '告警', critical: '严重', safe: '安全', unsafe: '不安全',
  open: '待处理', pending: '待处理', processing: '处理中', rectifying: '整治中', rectified: '已整治', completed: '已完成', closed: '已闭环', qualified: '合格', unqualified: '不合格', pass: '通过', passed: '通过', fail: '未通过', failed: '未通过',
  running: '运行中', operating: '运行中', stopped: '已停止', active: '有效', signed: '已签约', effective: '生效', expired: '已到期', unpaid: '未缴费', paid: '已缴费', controlled: '已控排', control: '控排中', uncontrolled: '未控排',
  filtration: '过滤', backwash: '反冲洗', chemical: '化学清洗', physical: '物理清洗', finished: '已完成', issued: '已下达', executed: '已执行', cancelled: '已取消',
}
const t58MetricText = (metric, value) => {
  const label = T58_METRIC_LABELS[metric]
  if (!label) return null
  if (metric.endsWith('Counts') && value && typeof value === 'object') {
    const entries = Object.entries(value).map(([name, count]) => [T58_STATUS_LABELS[name] || (/^[a-z0-9_ -]+$/i.test(name) ? '其他' : name), count])
    return label + '：' + entries.map(([name, count]) => name + ' ' + count).join(' / ')
  }
  return label + '：' + (value == null ? '--' : value)
}

function T58Posture({ path, title, items }) {
  const q = useApi(() => http.get(path), [])
  return <section aria-label={title} style={{ display: 'grid', gridColumn: '1/-1', gap: 5, padding: '8px 10px', minWidth: 0, maxHeight: 152, overflowY: 'auto', overflowWrap: 'anywhere', border: '1px solid rgba(56,189,248,.2)', borderRadius: 8, background: 'rgba(5,16,34,.82)', color: '#dbeafe', fontSize: 11 }}>
    <b>{title}</b>
    {q.loading ? <span>读取中…</span> : q.error ? <span>态势暂不可用</span> : items.map(([key, label]) => {
      const row = q.data?.metrics?.[key]
      const details = row ? Object.entries(row).map(([metric, value]) => t58MetricText(metric, value)).filter(Boolean).join(' · ') : ''
      return <div key={key} style={{ display: 'grid', gridTemplateColumns: 'minmax(0,1fr) auto', gap: '2px 8px' }}><span>{label}</span><span>{row?.count == null ? '--' : row.count + ' 条'}</span>{row && <small style={{ gridColumn: '1/-1', color: '#94a3b8' }}>{details || '--'}</small>}</div>
    })}
  </section>
}
export default function Project() {
  const ov = useApi(() => hydApi.project(), [])
  const y11 = useApi(() => hydApi.y11(), [])
  const sf = useApi(() => hydF1Api.safety(), [])
  const perm = usePerm(hydApi.perm)
  const [pid, setPid] = useState(null)
  const [scenePointId, setScenePointId] = useState(undefined)
  const [skind, setSkind] = useState('')
  const [view, setView] = useState('map')
  const [mode, setMode] = useState('project')
  const [rightTab, setRightTab] = useState('appraisal')
  const [leftOpen, setLeftOpen] = useState(true)
  const [rightOpen, setRightOpen] = useState(true)
  const d = ov.data
  const k = d?.kpi || {}
  const [kind, setKind] = useState('')
  const [statusFilter, setStatusFilter] = useState('all')
  const [sel, setSel] = useState(null)
  const [pop, setPop] = useState(false)
  const basePs = useMemo(() => (d?.projects || []).filter(p => !kind || p.kind === kind), [d, kind])
  const hazardCount = useMemo(() => basePs.filter(isBuildingOrHazard).length, [basePs])
  const ps = useMemo(() => basePs.filter(p => {
    if (statusFilter === 'hazard' && !isBuildingOrHazard(p)) return false
    if (statusFilter === 'normal' && isBuildingOrHazard(p)) return false
    return true
  }), [basePs, statusFilter])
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
    <T58Posture path="/cockpit/sector/hydro-deep" title="灌区配水与大坝安全" items={[["irrigationPlans","灌区配水计划"],["damIncidents","大坝险情处置"],["ecoFlows","生态流量"]]} />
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
      {pop && cur && <SupPop icon="building" title={cur.name} sub={`${cur.code || ''} · ${cur.kind} · ${cur.grade || ''} · ${cur.unit || ''}`} color={HYD_SAFE[cur.safetyClass]?.[1] || SUP_C.primary}
        style={{ right: rightOpen ? HUD_COL_W + 20 : 24, top: 156 }}
        onClose={() => setPop(false)} rows={[
          ['安全类别 · 风险分', <span className="num">{HYD_SAFE[cur.safetyClass]?.[0] || '--'} · {fmt(cur.score, 1)}</span>, HYD_SAFE[cur.safetyClass]?.[1]],
          ['建成年份', <span className="num">{cur.builtYear} 年（{cur.age} 年）</span>],
          ['最近鉴定', <span className="num">{cur.appraisalYear} 年{cur.due ? ' · 已到期' : ''}</span>, cur.due ? SUP_C.warn : undefined],
          ['未消缺陷', <span className="num">{cur.defects ?? 0} 处</span>, cur.defects ? SUP_C.orange : undefined],
          ['巡检完成', <span className="num">{cur.inspectDone}/{cur.inspectPlan} 次 · {fmt(curIr, 0)}%</span>, rateC(curIr)],
          ['维养经费执行', <span className="num">{fmt(cur.used, 1)} / {fmt(cur.budget, 1)} 万元 · {fmt(cur.useRate, 1)}%</span>, rateC(cur.useRate)],
        ]} />}
    </div>
  </HudStage>
}
