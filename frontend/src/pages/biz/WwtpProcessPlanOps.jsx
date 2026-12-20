// T48-04 / T49-03：污水处理月度生产计划、核心生化工艺机理诊断、参数变更审批与 HJ 355-2019 校准及漂移运维
import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Tabs, Table,
  Modal, Drawer, Steps, Field, Input, Area, Select, PlantSelect, Search, FilterBar, BizChart, Loading,
  AttachPanel, askText, fmtN, fmtT, thisMonth, today, toast,
} from './kit'
import { exportCsv, NUM_STYLE } from './ReportMonthly'

const PLAN_STATUS = {
  draft: { n: '编制草稿', c: 'gray' },
  approved: { n: '已批准', c: 'blue' },
  executing: { n: '执行中', c: 'orange' },
  closed: { n: '已结案锁账', c: 'green' },
}
const COMPLIANCE_MAP = {
  on_track: { n: '受控达标', c: 'green' },
  over_budget: { n: '单耗超预算', c: 'orange' },
  under_load: { n: '负荷偏低', c: 'blue' },
  exceeded: { n: '超限预警', c: 'red' },
}
const BIO_STATUS = {
  optimal: { n: '工况受控最优', c: 'green' },
  sludge_bulking: { n: '污泥膨胀预警', c: 'red' },
  low_cn: { n: '低碳源预警', c: 'orange' },
  over_aeration: { n: '过曝气预警', c: 'red' },
  over_dosing: { n: '药剂过投预警', c: 'purple' },
}
const PROCESS_UNITS = [
  { v: 'a2o_bio', n: '生物池A2O' },
  { v: 'mbr_mem', n: 'MBR膜池' },
  { v: 'blower', n: '鼓风机房' },
  { v: 'denitr_filter', n: '反硝化滤池' },
  { v: 'chem_dosing', n: '加药间' },
  { v: 'disinfect', n: '紫外消毒' },
]
const CHANGE_STATUS = {
  draft: { n: '草稿', c: 'gray' },
  submitted: { n: '待审批', c: 'orange' },
  approved: { n: '已批准待执行', c: 'blue' },
  applied: { n: '已生效运行', c: 'green' },
  rolled_back: { n: '已回退复原', c: 'purple' },
  rejected: { n: '已驳回', c: 'red' },
}
const FACTOR_OPTIONS = [
  { v: 'COD', n: 'COD' },
  { v: 'NH3N', n: 'NH3-N' },
  { v: 'TN', n: 'TN' },
  { v: 'TP', n: 'TP' },
  { v: 'pH', n: 'pH' },
  { v: 'FLOW', n: '流量' },
]
const CAL_TYPES = [
  { v: 'standard_check', n: '标样核查（7天）' },
  { v: 'zero_span_drift', n: '零点/量程漂移（7天）' },
  { v: 'actual_sample_compare', n: '实际水样比对（30天）' },
]
const CAL_STATUS = {
  recorded: { n: '已记录', c: 'blue' },
  rectifying: { n: '整改派单中', c: 'orange' },
  verified: { n: '已核验归档', c: 'green' },
}

const fmtVal = (v, dec = 2) => (v == null || v === '' || Number.isNaN(Number(v)) ? '--' : fmtN(v, dec))
const fmtPos = (v, dec = 2) => (v == null || Number(v) <= 0 ? '--' : fmtN(v, dec))
const roundN = (v, d = 2) => (Number.isFinite(v) ? Math.round(v * 10 ** d) / 10 ** d : null)

const CARD_ACCENT = {
  green: { bd: '#a7f3d0', bg: '#ecfdf5', fg: '#047857' },
  orange: { bd: '#fde68a', bg: '#fffbeb', fg: '#b45309' },
  red: { bd: '#fecaca', bg: '#fef2f2', fg: '#b91c1c' },
  purple: { bd: '#ddd6fe', bg: '#f5f3ff', fg: '#6d28d9' },
  blue: { bd: '#bfdbfe', bg: '#eff6ff', fg: '#1d4ed8' },
}

function previewBioCalc(f) {
  const q = Number(f.inflowM3d)
  const bod = Number(f.inBod5MgL)
  const tn = Number(f.inTnMgL)
  const outTn = Number(f.outTnMgL)
  const tp = Number(f.inTpMgL)
  const outTp = Number(f.outTpMgL)
  const mlss = Number(f.mlssMgL)
  const r = Number(f.mlvssRatio)
  const sv30 = Number(f.sv30Pct)
  const vol = Number(f.aerobicVolM3)
  const air = Number(f.airFlowNm3d)
  const actC = Number(f.actualCarbonKgD)
  const actP = Number(f.actualPacKgD)
  const temp = Number(f.waterTempC)
  if (!(q > 0 && mlss > 0 && vol > 0 && tn > 0 && r > 0 && r <= 1)) return null
  const svi = roundN((sv30 * 10000) / mlss, 2)
  const fm = roundN((q * bod) / (vol * mlss * r), 3)
  const cn = roundN(bod / tn, 2)
  const aw = roundN(air / q, 2)
  const dTn = Math.max(0, tn - outTn)
  const tf = temp > 0 && temp < 12 ? 1.08 : 1.0
  const defCod = Math.max(0, 4.5 * dTn - 0.85 * bod)
  const thC = roundN((q * defCod) / 1000 / 0.78 * tf, 1)
  const savePct = actC > 0 ? roundN(((actC - thC) / actC) * 100, 1) : null
  const chemP = Math.max(0.1, (tp - outTp) * 0.25)
  const alMol = actP * ((2 * 0.1 * 1000) / 101.96)
  const pMol = (q * chemP) / 30.97
  const alp = pMol > 0 ? roundN(alMol / pMol, 2) : null
  let status = 'optimal'
  if (svi > 150) status = 'sludge_bulking'
  else if (aw > 7.0) status = 'over_aeration'
  else if (alp > 3.0 || (actC > 0 && savePct != null && savePct > 25)) status = 'over_dosing'
  else if (cn < 4.0) status = 'low_cn'
  return { svi, fm, cn, aw, thC, savePct, alp, status }
}

export default function WwtpProcessPlanOps() {
  const { can } = useBiz() || { can: () => true }
  const plants = usePlants()
  const [qs, setQs] = useQS()
  const [run, busy] = useAct()

  const tabRaw = qs('tab')
  const tab = (tabRaw === 'bio-diag' || tabRaw === 'changes' || tabRaw === 'hj355') ? tabRaw : 'plans'
  const focusId = qs('id') ? Number(qs('id')) : null

  const [plantId, setPlantId] = useState(qs('plantId'))
  const [period, setPeriod] = useState(qs('period') || thisMonth())
  const [keyword, setKeyword] = useState('')
  const [statusFilter, setStatusFilter] = useState('')
  const [riskFilter, setRiskFilter] = useState('')
  const [factorFilter, setFactorFilter] = useState('')

  const [planDlg, setPlanDlg] = useState(null)
  const [actualDlg, setActualDlg] = useState(null)
  const [bioDlg, setBioDlg] = useState(null)
  const [bioPrefillLoading, setBioPrefillLoading] = useState(false)
  const [changeDlg, setChangeDlg] = useState(null)
  const [calDlg, setCalDlg] = useState(null)
  const [rectDlg, setRectDlg] = useState(null)
  const [verifyDlg, setVerifyDlg] = useState(null)
  const [qcDlg, setQcDlg] = useState(null)

  const [bioDrawerId, setBioDrawerId] = useState(null)
  const [changeDrawerId, setChangeDrawerId] = useState(null)
  const [calDrawerId, setCalDrawerId] = useState(null)

  const canPlanEdit = can('report.daily.edit')
  const canPlanApprove = can('report.daily.approve')
  const canLabEdit = can('report.lab.edit') || can('report.daily.edit')

  const ovSt = useLoad(() => biz.get('/t48-wwtp/overview', { plantId, period }), [plantId, period])
  const plansSt = useLoad(() => biz.get('/t48-wwtp/prod-plans', { plantId, period: '', status: tab === 'plans' ? statusFilter : '', keyword: tab === 'plans' ? keyword : '' }), [plantId, statusFilter, keyword, tab])
  const biosSt = useLoad(() => biz.get('/t48-wwtp/bio-diagnostics', { plantId, diagStatus: tab === 'bio-diag' ? statusFilter : '', keyword: tab === 'bio-diag' ? keyword : '' }), [plantId, statusFilter, keyword, tab])
  const changesSt = useLoad(() => biz.get('/t48-wwtp/process-changes', { plantId, status: tab === 'changes' ? statusFilter : '', riskLevel: riskFilter, keyword: tab === 'changes' ? keyword : '' }), [plantId, statusFilter, riskFilter, keyword, tab])
  const calsSt = useLoad(() => biz.get('/t48-wwtp/hj355-calibrations', { plantId, factorCode: factorFilter, status: tab === 'hj355' ? statusFilter : '', keyword: tab === 'hj355' ? keyword : '' }), [plantId, factorFilter, statusFilter, keyword, tab])
  const qcListSt = useLoad(() => biz.get('/t48-wwtp/hj355-qc', { plantId, factorCode: factorFilter }), [plantId, factorFilter, tab])

  const bioDetSt = useLoad(() => (bioDrawerId ? biz.get(`/t48-wwtp/bio-diagnostics/${bioDrawerId}/detail`) : Promise.resolve(null)), [bioDrawerId])
  const chgDetSt = useLoad(() => (changeDrawerId ? biz.get(`/t48-wwtp/process-changes/${changeDrawerId}/detail`) : Promise.resolve(null)), [changeDrawerId])
  const calDetSt = useLoad(() => (calDrawerId ? biz.get(`/t48-wwtp/hj355-calibrations/${calDrawerId}/detail`) : Promise.resolve(null)), [calDrawerId])

  const ov = ovSt.data
  const planRows = plansSt.data?.list ?? []
  const bioRows = biosSt.data?.list ?? []
  const changeRows = changesSt.data?.list ?? []
  const calRows = calsSt.data?.list ?? []
  const qcRows = qcListSt.data?.list ?? []

  const reloadAll = () => {
    ovSt.reload()
    plansSt.reload()
    biosSt.reload()
    changesSt.reload()
    calsSt.reload()
    qcListSt.reload()
    if (bioDrawerId) bioDetSt.reload()
    if (changeDrawerId) chgDetSt.reload()
    if (calDrawerId) calDetSt.reload()
  }

  const bioPreview = useMemo(() => (bioDlg ? previewBioCalc(bioDlg) : null), [bioDlg])

  const powerOption = useMemo(() => {
    const s = ov?.powerCompareSeries ?? []
    if (!s.length) return null
    return {
      tooltip: { trigger: 'axis' },
      legend: { top: 0, left: 'center', textStyle: { fontSize: 11 }, data: ['计划电耗 (kWh/m³)', '实际电耗 (kWh/m³)', '计划碳源 (g/m³)', '实际碳源 (g/m³)'] },
      grid: { left: 54, right: 58, top: 58, bottom: 28 },
      xAxis: { type: 'category', data: s.map(x => x.plantName || `厂站${x.plantId}`) },
      yAxis: [
        { type: 'value', name: '电耗 kWh/m³' },
        { type: 'value', name: '碳源 g/m³' },
      ],
      series: [
        { name: '计划电耗 (kWh/m³)', type: 'bar', data: s.map(x => x.planPower ?? null), itemStyle: { color: '#93c5fd' } },
        { name: '实际电耗 (kWh/m³)', type: 'bar', data: s.map(x => (x.actualPower > 0 ? x.actualPower : null)), itemStyle: { color: '#1677ff' } },
        { name: '计划碳源 (g/m³)', type: 'bar', yAxisIndex: 1, data: s.map(x => x.planCarbon ?? null), itemStyle: { color: '#a7f3d0' } },
        { name: '实际碳源 (g/m³)', type: 'bar', yAxisIndex: 1, data: s.map(x => (x.actualCarbon > 0 ? x.actualCarbon : null)), itemStyle: { color: '#10b981' } },
      ],
    }
  }, [ov])

  const hjOption = useMemo(() => {
    const s = ov?.hj355FactorSeries ?? []
    if (!s.length) return null
    return {
      tooltip: { trigger: 'axis' },
      legend: { top: 0, left: 'center', data: ['合格率 (%)', '最大相对误差 (%)'] },
      grid: { left: 50, right: 50, top: 54, bottom: 28 },
      xAxis: { type: 'category', data: s.map(x => x.factorCode) },
      yAxis: [
        { type: 'value', name: '合格率 %', max: 100 },
        { type: 'value', name: '误差 %' },
      ],
      series: [
        { name: '合格率 (%)', type: 'bar', data: s.map(x => x.passRatePct ?? null), itemStyle: { color: '#10b981' } },
        { name: '最大相对误差 (%)', type: 'line', yAxisIndex: 1, smooth: true, data: s.map(x => x.maxRelErr ?? null), itemStyle: { color: '#f59e0b' } },
      ],
    }
  }, [ov])

  const bioSviOption = useMemo(() => {
    const s = ov?.bioTrendSeries ?? []
    if (!s.length) return null
    return {
      tooltip: { trigger: 'axis' },
      legend: { top: 0, left: 'center', data: ['SVI 均值 (mL/g)', '气水比 (Nm³/m³)'] },
      grid: { left: 52, right: 52, top: 54, bottom: 28 },
      xAxis: { type: 'category', data: s.map(x => x.plantName || `厂站${x.plantId}`) },
      yAxis: [
        { type: 'value', name: 'SVI mL/g' },
        { type: 'value', name: '气水比' },
      ],
      series: [
        {
          name: 'SVI 均值 (mL/g)',
          type: 'bar',
          data: s.map(x => ({
            value: x.sviMlG ?? null,
            itemStyle: { color: x.sviMlG > 150 ? '#ef4444' : x.sviMlG < 60 ? '#f59e0b' : '#1677ff' },
          })),
        },
        { name: '气水比 (Nm³/m³)', type: 'line', yAxisIndex: 1, smooth: true, data: s.map(x => x.airWaterRatio ?? null), itemStyle: { color: '#0ea5e9' } },
      ],
    }
  }, [ov])

  const bioChemOption = useMemo(() => {
    const s = ov?.bioTrendSeries ?? []
    if (!s.length) return null
    return {
      tooltip: { trigger: 'axis' },
      legend: { top: 0, left: 'center', data: ['进水 C/N 比', '化学除磷 Al/P 摩尔比'] },
      grid: { left: 52, right: 52, top: 54, bottom: 28 },
      xAxis: { type: 'category', data: s.map(x => x.plantName || `厂站${x.plantId}`) },
      yAxis: [
        { type: 'value', name: 'C/N' },
        { type: 'value', name: 'Al/P' },
      ],
      series: [
        {
          name: '进水 C/N 比',
          type: 'bar',
          data: s.map(x => ({
            value: x.cnRatio ?? null,
            itemStyle: { color: x.cnRatio < 4.0 ? '#f59e0b' : '#10b981' },
          })),
        },
        {
          name: '化学除磷 Al/P 摩尔比',
          type: 'bar',
          yAxisIndex: 1,
          data: s.map(x => ({
            value: x.alPMolarRatio ?? null,
            itemStyle: { color: x.alPMolarRatio > 3.0 ? '#ef4444' : '#8b5cf6' },
          })),
        },
      ],
    }
  }, [ov])

  const exportCurrent = () => {
    if (tab === 'plans') {
      exportCsv(
        `污水月度生产计划与单耗对标_${today()}.csv`,
        ['计划编码', '厂站', '月份', '设计规模(万m³/d)', '计划水量(万m³)', '实际水量(万m³)', '负荷率(%)', '计划电耗', '实际电耗', '计划碳源', '实际碳源', '计划PAC', '实际PAC', '含水率目标(%)', '实际含水率(%)', '合规评估', '状态'],
        planRows.map(r => [r.planCode, r.plantName, r.period, r.designCapWanM3d, r.planVolumeWanM3, r.actualVolumeWanM3, r.loadRatePct, r.planPowerKwhM3, r.actualPowerKwhM3, r.planCarbonGM3, r.actualCarbonGM3, r.planPacGM3, r.actualPacGM3, r.targetSludgeMoisturePct, r.actualSludgeMoisturePct, r.complianceName, r.statusName])
      )
    } else if (tab === 'bio-diag') {
      exportCsv(
        `污水厂生化工艺诊断台账_${today()}.csv`,
        ['诊断编号', '厂站', '日期', '进水量(m³/d)', 'BOD5', 'TN', 'TP', 'MLSS', 'SV30(%)', 'SVI(mL/g)', 'F:M', 'C/N', '气水比', '理论碳源(kg/d)', '实投碳源(kg/d)', '节药空间(%)', 'Al/P摩尔比', '诊断结论', '工程师', '调控建议'],
        bioRows.map(r => [r.diagCode, r.plantName, r.diagDate, r.inflowM3d, r.inBod5MgL, r.inTnMgL, r.inTpMgL, r.mlssMgL, r.sv30Pct, r.sviMlG, r.fmRatio, r.cnRatio, r.airWaterRatio, r.theoryCarbonKgD, r.actualCarbonKgD, r.carbonSavePct, r.alPMolarRatio, r.diagStatusName, r.engineerName, r.diagAdvice])
      )
    } else if (tab === 'changes') {
      exportCsv(
        `核心工艺参数变更台账_${today()}.csv`,
        ['变更单号', '厂站', '工艺单元', '参数名', '变更前', '变更后', '单位', '风险等级', '回退预案', '申请人', '审批人', '执行人', '状态', '审批/回退意见'],
        changeRows.map(r => [r.changeCode, r.plantName, r.processUnitName, r.paramName, r.beforeVal, r.afterVal, r.paramUnit, r.riskLevelName, r.rollbackPlan, r.applicantName, r.approverName, r.executorName, r.statusName, r.reviewNote])
      )
    } else {
      exportCsv(
        `HJ355在线仪表校准与比对_${today()}.csv`,
        ['校准编号', '厂站', '监测点位', '因子', '仪器型号', '校准类型', '标准/手工值', '在线实测值', '相对误差(%)', '绝对误差', '是否合格', '校准日期', '下次到期', '整改工单号', '状态'],
        calRows.map(r => [r.calCode, r.plantName, r.monitorPoint, r.factorCode, r.instrumentModel, r.calTypeName, r.stdOrLabVal, r.analyzerVal, r.relErrorPct, r.absError, r.qualified ? '合格' : '不合格', r.calDate, r.nextDueDate, r.workOrderCode, r.statusName])
      )
    }
  }

  const doPlanApprove = async row => {
    const ok = await run(() => biz.post(`/t48-wwtp/prod-plans/${row.id}/approve`, {}), `已批准生产计划 ${row.planCode}`)
    if (ok) reloadAll()
  }

  const doChangeAction = async (row, action) => {
    if (action === 'approve') {
      const note = await askText(`审批通过 ${row.changeCode}`, { placeholder: '审批意见（选填）', okText: '批准通过' })
      if (note == null) return
      const ok = await run(() => biz.post(`/t48-wwtp/process-changes/${row.id}/approve`, { reviewNote: note }), '工艺参数变更已批准')
      if (ok) reloadAll()
    } else if (action === 'reject') {
      const note = await askText(`驳回 ${row.changeCode}`, { required: true, danger: true, placeholder: '请填写驳回原因', okText: '确认驳回' })
      if (note == null) return
      const ok = await run(() => biz.post(`/t48-wwtp/process-changes/${row.id}/reject`, { reviewNote: note }), '工艺参数变更已驳回')
      if (ok) reloadAll()
    } else if (action === 'apply') {
      const ok = await run(() => biz.post(`/t48-wwtp/process-changes/${row.id}/apply`, {}), `变更 ${row.changeCode} 已生效`)
      if (ok) reloadAll()
    } else if (action === 'rollback') {
      const reason = await askText(`回退变更 ${row.changeCode}`, { required: true, danger: true, placeholder: '请填写触发回退的原因及监测值', okText: '确认回退' })
      if (reason == null) return
      const ok = await run(() => biz.post(`/t48-wwtp/process-changes/${row.id}/rollback`, { rollbackReason: reason }), `变更 ${row.changeCode} 已回退复原`)
      if (ok) reloadAll()
    }
  }

  const doQuickVerify = async row => {
    if (!row.qualified) {
      setVerifyDlg({ id: row.id, calCode: row.calCode, factorCode: row.factorCode, stdVal: String(row.stdOrLabVal), anaVal: '' })
      return
    }
    const ok = await run(() => biz.post(`/t48-wwtp/hj355-calibrations/${row.id}/verify`, {}), `校准记录 ${row.calCode} 已核验归档`)
    if (ok) reloadAll()
  }

  const planCols = [
    { k: 'planCode', t: '计划编码', w: 150, r: r => <b style={{ ...NUM_STYLE, whiteSpace: 'nowrap' }}>{r.planCode}</b> },
    { k: 'plantName', t: '厂站', w: 104, r: r => <span style={{ whiteSpace: 'nowrap' }}>{r.plantName}</span> },
    { k: 'period', t: '月份', w: 88, r: r => <span style={{ ...NUM_STYLE, whiteSpace: 'nowrap' }}>{r.period}</span> },
    { k: 'planVolumeWanM3', t: '计划/实际(万m³)', w: 138, num: true, r: r => <span style={NUM_STYLE}>{fmtVal(r.planVolumeWanM3)} / <b>{fmtPos(r.actualVolumeWanM3)}</b></span> },
    { k: 'loadRatePct', t: '负荷率', w: 84, num: true, r: r => <span style={NUM_STYLE}>{r.loadRatePct > 0 ? `${fmtN(r.loadRatePct, 1)}%` : '--'}</span> },
    { k: 'power', t: '电耗 计/实', w: 118, num: true, r: r => <span style={NUM_STYLE}>{fmtVal(r.planPowerKwhM3, 3)} / {fmtPos(r.actualPowerKwhM3, 3)}</span> },
    { k: 'carbon', t: '碳源 计/实', w: 112, num: true, r: r => <span style={NUM_STYLE}>{fmtVal(r.planCarbonGM3, 1)} / {fmtPos(r.actualCarbonGM3, 1)}</span> },
    { k: 'pac', t: 'PAC 计/实', w: 112, num: true, r: r => <span style={NUM_STYLE}>{fmtVal(r.planPacGM3, 1)} / {fmtPos(r.actualPacGM3, 1)}</span> },
    { k: 'moisture', t: '含水率 目/实', w: 112, num: true, r: r => <span style={NUM_STYLE}>{fmtVal(r.targetSludgeMoisturePct, 1)}% / {r.actualSludgeMoisturePct > 0 ? `${fmtN(r.actualSludgeMoisturePct, 1)}%` : '--'}</span> },
    { k: 'compliance', t: '合规对标', w: 98, r: r => { const m = COMPLIANCE_MAP[r.complianceStatus]; return <Tag c={m?.c ?? 'gray'} dot>{m?.n ?? r.complianceName ?? '--'}</Tag> } },
    { k: 'status', t: '状态', w: 98, r: r => { const m = PLAN_STATUS[r.status]; return <Tag c={m?.c ?? 'gray'}>{m?.n ?? r.statusName ?? '--'}</Tag> } },
    {
      k: 'op', t: '操作', w: 155, fixed: 'right',
      r: r => <div className="biz-row-ops" style={{ display: 'flex', gap: 6 }}>
        {r.status === 'draft' && canPlanApprove && <Btn sm kind="ok" disabled={busy} onClick={() => doPlanApprove(r)}>批准</Btn>}
        {r.status !== 'closed' && canPlanEdit && <Btn sm kind="link" onClick={() => setActualDlg({
          id: r.id, planCode: r.planCode,
          actualVolumeWanM3: r.actualVolumeWanM3 > 0 ? String(r.actualVolumeWanM3) : '',
          actualPowerKwhM3: r.actualPowerKwhM3 > 0 ? String(r.actualPowerKwhM3) : '',
          actualCarbonGM3: r.actualCarbonGM3 > 0 ? String(r.actualCarbonGM3) : '',
          actualPacGM3: r.actualPacGM3 > 0 ? String(r.actualPacGM3) : '',
          actualSludgeMoisturePct: r.actualSludgeMoisturePct > 0 ? String(r.actualSludgeMoisturePct) : '',
          close: false, note: r.note ?? '',
        })}>回填实绩</Btn>}
        {r.status === 'closed' && <span className="biz-muted">已锁账</span>}
      </div>,
    },
  ]

  const bioCols = [
    { k: 'diagCode', t: '诊断编号', w: 156, r: r => <b style={{ ...NUM_STYLE, whiteSpace: 'nowrap', color: '#1677ff' }}>{r.diagCode}</b> },
    { k: 'plantName', t: '厂站', w: 96, r: r => <span style={{ whiteSpace: 'nowrap' }}>{r.plantName}</span> },
    { k: 'diagDate', t: '诊断日期', w: 102, r: r => <span style={{ ...NUM_STYLE, whiteSpace: 'nowrap' }}>{r.diagDate}</span> },
    { k: 'inflowM3d', t: '进水量(m³/d)', w: 112, num: true, r: r => <span style={NUM_STYLE}>{fmtVal(r.inflowM3d, 0)}</span> },
    { k: 'sviMlG', t: 'SVI(mL/g)', w: 92, num: true, r: r => <b style={{ ...NUM_STYLE, color: r.sviMlG > 150 ? '#dc2626' : r.sviMlG < 60 ? '#d97706' : '#047857' }}>{fmtVal(r.sviMlG, 1)}</b> },
    { k: 'fmRatio', t: 'F:M 食微比', w: 92, num: true, r: r => <span style={NUM_STYLE}>{fmtVal(r.fmRatio, 3)}</span> },
    { k: 'cnRatio', t: 'C/N 比', w: 78, num: true, r: r => <span style={{ ...NUM_STYLE, color: r.cnRatio < 4.0 ? '#d97706' : undefined }}>{fmtVal(r.cnRatio, 2)}</span> },
    { k: 'airWaterRatio', t: '气水比', w: 78, num: true, r: r => <b style={{ ...NUM_STYLE, color: r.airWaterRatio > 7.0 ? '#dc2626' : undefined }}>{fmtVal(r.airWaterRatio, 2)}</b> },
    { k: 'carbon', t: '碳源 理论/实投', w: 126, num: true, r: r => <span style={NUM_STYLE}>{fmtVal(r.theoryCarbonKgD, 0)} / <b>{fmtVal(r.actualCarbonKgD, 0)}</b></span> },
    { k: 'alPMolarRatio', t: '除磷 Al/P', w: 82, num: true, r: r => <b style={{ ...NUM_STYLE, color: r.alPMolarRatio > 3.0 ? '#dc2626' : '#6d28d9' }}>{fmtVal(r.alPMolarRatio, 2)}</b> },
    { k: 'diagStatus', t: '诊断结论', w: 112, r: r => { const m = BIO_STATUS[r.diagStatus]; return <Tag c={m?.c ?? 'gray'} dot>{m?.n ?? r.diagStatusName ?? '--'}</Tag> } },
    { k: 'engineerName', t: '工艺师', w: 78 },
    {
      k: 'op', t: '操作', w: 96, fixed: 'right',
      r: r => <Btn sm kind="link" icon="eye" onClick={e => { e.stopPropagation(); setBioDrawerId(r.id) }}>诊断报告</Btn>,
    },
  ]

  const changeCols = [
    { k: 'changeCode', t: '变更单号', w: 142, r: r => <b style={{ ...NUM_STYLE, whiteSpace: 'nowrap', color: '#1677ff' }}>{r.changeCode}</b> },
    { k: 'plantName', t: '厂站', w: 96, r: r => <span style={{ whiteSpace: 'nowrap' }}>{r.plantName}</span> },
    { k: 'processUnitName', t: '工艺单元', w: 102 },
    { k: 'param', t: '参数及调整', w: 190, r: r => <div><b>{r.paramName}</b><div className="biz-muted" style={{ fontSize: 12, ...NUM_STYLE }}>{r.beforeVal} → {r.afterVal} {r.paramUnit}</div></div> },
    { k: 'riskLevel', t: '风险等级', w: 106, r: r => r.riskLevel === 'high' ? <Tag c="red" icon="alert">高风险变更</Tag> : <Tag c="blue">一般变更</Tag> },
    { k: 'rollbackPlan', t: '回退应急预案', w: 190, r: r => <span title={r.rollbackPlan} style={{ fontSize: 12 }}>{r.rollbackPlan ? (r.rollbackPlan.length > 30 ? `${r.rollbackPlan.slice(0, 30)}…` : r.rollbackPlan) : '--'}</span> },
    { k: 'applicantName', t: '申请/审批/执行', w: 136, r: r => <div style={{ fontSize: 12 }}>{r.applicantName ?? '--'} / {r.approverName ?? '--'}<div className="biz-muted">{r.executorName ?? '--'}</div></div> },
    { k: 'status', t: '状态', w: 106, r: r => { const m = CHANGE_STATUS[r.status]; return <Tag c={m?.c ?? 'gray'}>{m?.n ?? r.statusName ?? '--'}</Tag> } },
    {
      k: 'op', t: '操作', w: 196, fixed: 'right',
      r: r => <div style={{ display: 'flex', gap: 5, flexWrap: 'wrap' }} onClick={e => e.stopPropagation()}>
        <Btn sm kind="link" icon="eye" onClick={() => setChangeDrawerId(r.id)}>详情</Btn>
        {r.status === 'submitted' && canPlanApprove && <>
          <Btn sm kind="ok" disabled={busy} onClick={() => doChangeAction(r, 'approve')}>批准</Btn>
          <Btn sm kind="danger" disabled={busy} onClick={() => doChangeAction(r, 'reject')}>驳回</Btn>
        </>}
        {r.status === 'approved' && canPlanEdit && <Btn sm kind="pri" icon="play" disabled={busy} onClick={() => doChangeAction(r, 'apply')}>生效</Btn>}
        {r.status === 'applied' && canPlanEdit && <Btn sm kind="danger" icon="corner" disabled={busy} onClick={() => doChangeAction(r, 'rollback')}>回退</Btn>}
      </div>,
    },
  ]

  const calCols = [
    { k: 'calCode', t: '校准编号', w: 168, r: r => <b style={{ ...NUM_STYLE, whiteSpace: 'nowrap', color: '#1677ff' }}>{r.calCode}</b> },
    { k: 'plantName', t: '厂站', w: 96, r: r => <span style={{ whiteSpace: 'nowrap' }}>{r.plantName}</span> },
    { k: 'monitorPoint', t: '监测点位/型号', w: 185, r: r => <div>{r.monitorPoint}<div className="biz-muted" style={{ fontSize: 12 }}>{r.instrumentModel ?? '--'}</div></div> },
    { k: 'factorCode', t: '因子', w: 72, r: r => <Tag c="blue">{r.factorCode}</Tag> },
    { k: 'calTypeName', t: '质控类型', w: 112 },
    { k: 'vals', t: '标准 / 实测', w: 124, num: true, r: r => <span style={NUM_STYLE}>{fmtVal(r.stdOrLabVal, 3)} / <b>{fmtVal(r.analyzerVal, 3)}</b></span> },
    { k: 'err', t: '误差判定', w: 112, num: true, r: r => <span style={{ ...NUM_STYLE, color: r.qualified ? '#047857' : '#dc2626' }}>{r.factorCode === 'pH' ? `${r.absError > 0 ? '+' : ''}${fmtVal(r.absError, 2)} pH` : `${r.relErrorPct > 0 ? '+' : ''}${fmtVal(r.relErrorPct, 2)}%`}</span> },
    { k: 'qualified', t: 'HJ 355 结论', w: 102, r: r => r.qualified ? <Tag c="green" icon="checkCircle">合格</Tag> : <Tag c="red" icon="xCircle">超差不合格</Tag> },
    { k: 'nextDueDate', t: '下次到期', w: 114, r: r => <span style={{ ...NUM_STYLE, whiteSpace: 'nowrap', color: r.dueSoon ? '#d97706' : undefined }}>{r.nextDueDate ?? '--'}{r.dueSoon ? ' 临期' : ''}</span> },
    { k: 'workOrderCode', t: '运维工单', w: 130, r: r => r.workOrderCode ? <Tag c="orange">{r.workOrderCode}</Tag> : <span className="biz-muted">--</span> },
    { k: 'status', t: '状态', w: 98, r: r => { const m = CAL_STATUS[r.status]; return <Tag c={m?.c ?? 'gray'}>{m?.n ?? r.statusName ?? '--'}</Tag> } },
    {
      k: 'op', t: '操作', w: 205, fixed: 'right',
      r: r => <div style={{ display: 'flex', gap: 5 }} onClick={e => e.stopPropagation()}>
        <Btn sm kind="link" icon="eye" onClick={() => setCalDrawerId(r.id)}>漂移详情</Btn>
        {!r.qualified && r.status !== 'verified' && canLabEdit && <Btn sm kind="danger" icon="wrench" disabled={busy} onClick={() => setRectDlg({ id: r.id, calCode: r.calCode, rectifyAction: r.rectifyAction ?? '', createWorkOrder: true, assignee: '自控仪表班' })}>派单</Btn>}
        {r.status !== 'verified' && canPlanApprove && (r.qualified || r.status === 'rectifying') && <Btn sm kind="ok" disabled={busy} onClick={() => doQuickVerify(r)}>{r.qualified ? '归档' : '复检'}</Btn>}
      </div>,
    },
  ]

  const qcCols = [
    { k: 'qcCode', t: '核查编码', w: 146, r: r => <b style={{ ...NUM_STYLE, whiteSpace: 'nowrap' }}>{r.qcCode}</b> },
    { k: 'plantName', t: '厂站', w: 92, r: r => <span style={{ whiteSpace: 'nowrap' }}>{r.plantName}</span> },
    { k: 'calCode', t: '关联校准单', w: 158, r: r => <span style={{ ...NUM_STYLE, whiteSpace: 'nowrap' }}>{r.calCode || '--'}</span> },
    { k: 'factorCode', t: '因子', w: 68, r: r => <Tag c="blue">{r.factorCode}</Tag> },
    { k: 'checkDate', t: '核查日期', w: 98, r: r => <span style={{ ...NUM_STYLE, whiteSpace: 'nowrap' }}>{r.checkDate}</span> },
    { k: 'zeroDriftPct', t: '24h零点漂移', w: 100, num: true, r: r => <b style={{ ...NUM_STYLE, color: Math.abs(r.zeroDriftPct) <= 5 ? '#047857' : '#dc2626' }}>{r.zeroDriftPct > 0 ? '+' : ''}{fmtVal(r.zeroDriftPct, 2)}%</b> },
    { k: 'spanDriftPct', t: '24h量程漂移', w: 100, num: true, r: r => <b style={{ ...NUM_STYLE, color: Math.abs(r.spanDriftPct) <= 10 ? '#047857' : '#dc2626' }}>{r.spanDriftPct > 0 ? '+' : ''}{fmtVal(r.spanDriftPct, 2)}%</b> },
    { k: 'driftPass', t: '漂移结论', w: 88, r: r => r.driftPass ? <Tag c="green" icon="checkCircle">合格</Tag> : <Tag c="red" icon="xCircle">超差</Tag> },
    { k: 'reagentBatchNo', t: '试剂批号', w: 140, r: r => <span style={NUM_STYLE}>{r.reagentBatchNo || '--'}</span> },
    { k: 'maintAction', t: '运维保养内容', w: 210 },
    { k: 'techName', t: '运维人', w: 74 },
  ]

  const openNewPlan = () => {
    const pid = plantId || (plants[0] ? String(plants[0].id) : '')
    const pObj = plants.find(x => String(x.id) === String(pid))
    setPlanDlg({
      plantId: pid, period: thisMonth(),
      designCapWanM3d: pObj?.capacity ? String(pObj.capacity) : '',
      planVolumeWanM3: '', planPowerKwhM3: '0.32', planCarbonGM3: '18.5', planPacGM3: '24.0',
      targetSludgeMoisturePct: '60', note: '',
    })
  }

  const openNewBio = () => {
    const pid = plantId || (plants[0] ? String(plants[0].id) : '')
    setBioDlg({
      plantId: pid, diagDate: today(),
      inflowM3d: '150000', inCodMgL: '300', inBod5MgL: '148', inTnMgL: '37', inTpMgL: '3.9',
      outTnMgL: '8.5', outTpMgL: '0.24', mlssMgL: '3400', mlvssRatio: '0.70', sv30Pct: '38',
      aerobicVolM3: '68000', airFlowNm3d: '840000', actualCarbonKgD: '1200', actualPacKgD: '4500',
      waterTempC: '13.5', engineerName: '',
    })
  }

  const openNewQc = (cal = null) => {
    setQcDlg({
      plantId: cal ? String(cal.plantId) : (plantId || (plants[0] ? String(plants[0].id) : '')),
      calibrationId: cal ? String(cal.id) : '',
      monitorPoint: cal?.monitorPoint ?? '总排口在线监测站 DW001',
      factorCode: cal?.factorCode ?? 'COD',
      checkDate: today(),
      zeroDriftPct: '1.2',
      spanDriftPct: '2.6',
      reagentBatchNo: '',
      maintAction: '',
      techName: '',
      remark: '',
    })
  }

  const submitNewPlan = async () => {
    if (!planDlg.plantId) return toast.err('请选择厂站')
    const ok = await run(() => biz.post('/t48-wwtp/prod-plans', {
      plantId: Number(planDlg.plantId),
      period: planDlg.period,
      designCapWanM3d: Number(planDlg.designCapWanM3d),
      planVolumeWanM3: Number(planDlg.planVolumeWanM3),
      planPowerKwhM3: Number(planDlg.planPowerKwhM3),
      planCarbonGM3: Number(planDlg.planCarbonGM3),
      planPacGM3: Number(planDlg.planPacGM3),
      targetSludgeMoisturePct: Number(planDlg.targetSludgeMoisturePct),
      note: planDlg.note,
    }), '月度生产计划已创建')
    if (ok) { setPlanDlg(null); reloadAll() }
  }

  const submitActual = async () => {
    const ok = await run(() => biz.post(`/t48-wwtp/prod-plans/${actualDlg.id}/report-actual`, {
      actualVolumeWanM3: Number(actualDlg.actualVolumeWanM3),
      actualPowerKwhM3: Number(actualDlg.actualPowerKwhM3),
      actualCarbonGM3: Number(actualDlg.actualCarbonGM3),
      actualPacGM3: Number(actualDlg.actualPacGM3),
      actualSludgeMoisturePct: Number(actualDlg.actualSludgeMoisturePct),
      close: !!actualDlg.close,
      note: actualDlg.note,
    }), actualDlg.close ? '实绩已回填并结案锁账' : '实绩指标已更新')
    if (ok) { setActualDlg(null); reloadAll() }
  }

  const handlePrefillBioIot = async () => {
    if (!bioDlg?.plantId || bioPrefillLoading) return
    setBioPrefillLoading(true)
    try {
      const res = await biz.get('/t48-wwtp/bio-diagnostics/prefill', { plantId: bioDlg.plantId })
      if (res) {
        setBioDlg(x => x ? ({
          ...x,
          inflowM3d: res.inflowM3d != null ? String(res.inflowM3d) : x.inflowM3d,
          inCodMgL: res.codInMgL != null ? String(res.codInMgL) : x.inCodMgL,
          inTnMgL: res.tnInMgL != null ? String(res.tnInMgL) : x.inTnMgL,
          inTpMgL: res.tpInMgL != null ? String(res.tpInMgL) : x.inTpMgL,
          mlssMgL: res.mlssMgL != null ? String(res.mlssMgL) : x.mlssMgL,
          sv30Pct: res.sv30Pct != null ? String(res.sv30Pct) : x.sv30Pct,
        }) : x)
        const srcText = Array.isArray(res.sources)
          ? res.sources.join('、')
          : (typeof res.sources === 'string' ? res.sources : 'IoT/LIMS')
        const extra = []
        if (res.nh3InMgL != null) extra.push(`氨氮 ${res.nh3InMgL} mg/L`)
        if (res.doMgL != null) extra.push(`DO ${res.doMgL} mg/L`)
        toast.ok(`已从 ${srcText || 'IoT/LIMS'} 自动带入运行参数${extra.length ? `（参考：${extra.join('，')}）` : ''}`)
      }
    } catch (e) {
      toast.err(e?.message || '自动带入 IoT/LIMS 数据失败')
    } finally {
      setBioPrefillLoading(false)
    }
  }

  const submitNewBio = async () => {
    if (!bioDlg.plantId) return toast.err('请选择厂站')
    const res = await run(() => biz.post('/t48-wwtp/bio-diagnostics', {
      plantId: Number(bioDlg.plantId),
      diagDate: bioDlg.diagDate,
      inflowM3d: Number(bioDlg.inflowM3d),
      inCodMgL: Number(bioDlg.inCodMgL),
      inBod5MgL: Number(bioDlg.inBod5MgL),
      inTnMgL: Number(bioDlg.inTnMgL),
      inTpMgL: Number(bioDlg.inTpMgL),
      outTnMgL: Number(bioDlg.outTnMgL),
      outTpMgL: Number(bioDlg.outTpMgL),
      mlssMgL: Number(bioDlg.mlssMgL),
      mlvssRatio: Number(bioDlg.mlvssRatio),
      sv30Pct: Number(bioDlg.sv30Pct),
      aerobicVolM3: Number(bioDlg.aerobicVolM3),
      airFlowNm3d: Number(bioDlg.airFlowNm3d),
      actualCarbonKgD: Number(bioDlg.actualCarbonKgD),
      actualPacKgD: Number(bioDlg.actualPacKgD),
      waterTempC: Number(bioDlg.waterTempC),
      engineerName: bioDlg.engineerName,
    }), '生化工艺诊断已精算并生成调控建议')
    if (res) {
      setBioDlg(null)
      reloadAll()
      if (res.id) setBioDrawerId(res.id)
    }
  }

  const submitNewChange = async () => {
    if (!changeDlg.plantId) return toast.err('请选择厂站')
    if (changeDlg.riskLevel === 'high' && !changeDlg.rollbackPlan.trim()) {
      return toast.err('高风险工艺参数变更必须填写回退应急预案')
    }
    const ok = await run(() => biz.post('/t48-wwtp/process-changes', {
      plantId: Number(changeDlg.plantId),
      processUnit: changeDlg.processUnit,
      paramName: changeDlg.paramName,
      paramUnit: changeDlg.paramUnit,
      beforeVal: changeDlg.beforeVal,
      afterVal: changeDlg.afterVal,
      changeReason: changeDlg.changeReason,
      riskLevel: changeDlg.riskLevel,
      riskAssessment: changeDlg.riskAssessment,
      rollbackPlan: changeDlg.rollbackPlan,
    }), '工艺参数变更申请已提交审批')
    if (ok) { setChangeDlg(null); reloadAll() }
  }

  const submitNewCal = async () => {
    if (!calDlg.plantId) return toast.err('请选择厂站')
    const ok = await run(() => biz.post('/t48-wwtp/hj355-calibrations', {
      plantId: Number(calDlg.plantId),
      monitorPoint: calDlg.monitorPoint,
      factorCode: calDlg.factorCode,
      instrumentModel: calDlg.instrumentModel,
      calType: calDlg.calType,
      stdOrLabVal: Number(calDlg.stdOrLabVal),
      analyzerVal: Number(calDlg.analyzerVal),
      calDate: calDlg.calDate,
    }), 'HJ 355 校准记录已登记并自动判定')
    if (ok) { setCalDlg(null); reloadAll() }
  }

  const submitNewQc = async () => {
    if (!qcDlg.plantId || !qcDlg.maintAction.trim()) {
      return toast.err('请选择厂站并填写运维保养内容')
    }
    const ok = await run(() => biz.post('/t48-wwtp/hj355-qc', {
      plantId: Number(qcDlg.plantId),
      calibrationId: qcDlg.calibrationId ? Number(qcDlg.calibrationId) : 0,
      monitorPoint: qcDlg.monitorPoint,
      factorCode: qcDlg.factorCode,
      checkDate: qcDlg.checkDate,
      zeroDriftPct: Number(qcDlg.zeroDriftPct),
      spanDriftPct: Number(qcDlg.spanDriftPct),
      reagentBatchNo: qcDlg.reagentBatchNo,
      maintAction: qcDlg.maintAction,
      techName: qcDlg.techName,
      remark: qcDlg.remark,
    }), '24h 漂移核查与运维记录已登记')
    if (ok) { setQcDlg(null); reloadAll() }
  }

  const submitRectify = async () => {
    if (!rectDlg.rectifyAction.trim()) return toast.err('请填写不合格整改措施')
    const ok = await run(() => biz.post(`/t48-wwtp/hj355-calibrations/${rectDlg.id}/rectify`, {
      rectifyAction: rectDlg.rectifyAction,
      createWorkOrder: rectDlg.createWorkOrder,
      assignee: rectDlg.assignee,
    }), '整改措施已登记并派发运维工单')
    if (ok) { setRectDlg(null); reloadAll() }
  }

  const submitVerify = async () => {
    const ok = await run(() => biz.post(`/t48-wwtp/hj355-calibrations/${verifyDlg.id}/verify`, {
      recheckStdOrLabVal: Number(verifyDlg.stdVal),
      recheckAnalyzerVal: Number(verifyDlg.anaVal),
    }), '复检合格，已核验归档')
    if (ok) { setVerifyDlg(null); reloadAll() }
  }

  const bioDet = bioDetSt.data
  const chgDet = chgDetSt.data
  const calDet = calDetSt.data

  return <>
    {focusId != null && <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 12 }}>
      <span>当前已按单据 ID <b>#{focusId}</b> 定位高亮对应记录</span>
      <Btn sm icon="x" onClick={() => setQs({ id: '' })}>清除定位</Btn>
    </div>}

    <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(auto-fit, minmax(195px, 1fr))' }}>
      <Stat k="当期计划完成率" v={ov?.planCompletionPct != null ? fmtN(ov.planCompletionPct, 1) : '--'} unit={ov?.planCompletionPct != null ? '%' : ''}
        icon="target" tone="blue" sub={`统计月份 ${ov?.period ?? period}`} />
      <Stat k="吨水电耗 / 碳源均值" v={ov?.avgPowerKwhM3 != null ? fmtN(ov.avgPowerKwhM3, 3) : '--'} unit={ov?.avgPowerKwhM3 != null ? 'kWh/m³' : ''}
        icon="zap" tone="aqua" sub={`碳源 ${ov?.avgCarbonGM3 != null ? `${fmtN(ov.avgCarbonGM3, 1)} g/m³` : '--'}`} />
      <Stat k="生化诊断异常预警" v={ov?.abnormalBioCount ?? '--'} unit="次"
        icon="activity" tone={ov?.abnormalBioCount > 0 ? 'red' : 'green'}
        sub={`SVI均 ${ov?.avgSvi != null ? fmtN(ov.avgSvi, 1) : '--'} · 气水比 ${ov?.avgAirWaterRatio != null ? fmtN(ov.avgAirWaterRatio, 2) : '--'}`}
        onClick={() => { setQs({ tab: 'bio-diag', id: '' }); setStatusFilter(''); setKeyword('') }} />
      <Stat k="待审 / 已生效变更" v={`${ov?.pendingChangeCount ?? '--'} / ${ov?.appliedChangeCount ?? '--'}`} unit="项"
        icon="sliders" tone={ov?.highRiskChangeCount > 0 ? 'orange' : 'purple'} sub={`高风险未闭环 ${ov?.highRiskChangeCount ?? '--'} 项`} />
      <Stat k="HJ 355 校准 / 漂移" v={ov?.hj355PassRatePct != null ? fmtN(ov.hj355PassRatePct, 1) : '--'} unit={ov?.hj355PassRatePct != null ? '%' : ''}
        icon="shield" tone={ov?.hj355DueSoonCount > 0 ? 'orange' : 'green'}
        sub={`漂移合格率 ${ov?.hj355QcPassRatePct != null ? `${fmtN(ov.hj355QcPassRatePct, 1)}%` : '--'} · 临期 ${ov?.hj355DueSoonCount ?? '--'}`} />
    </div>

    {tab === 'bio-diag' ? (
      <div className="biz-grid2" style={{ marginBottom: 14 }}>
        <Card title="各厂 SVI 污泥体积指数与气水比对标" icon="activity" sub="SVI>150 警惕污泥膨胀，气水比>7.0 预警过曝气">
          <BizChart option={bioSviOption} height={240} />
        </Card>
        <Card title="各厂进水 C/N 比与化学除磷 Al/P 对标" icon="flask" sub="C/N<4.0 需补碳源，Al/P>3.0 预警 PAC 过投">
          <BizChart option={bioChemOption} height={240} />
        </Card>
      </div>
    ) : (
      <div className="biz-grid2" style={{ marginBottom: 14 }}>
        <Card title="计划 vs 实际电耗 / 碳源单耗对标" icon="chart" sub={ov?.period ?? period}>
          <BizChart option={powerOption} height={240} />
        </Card>
        <Card title="HJ 355 在线仪表校准合格率与因子最大相对误差" icon="gauge" sub="按标样核查 / 漂移 / 实际水样比对自动统计">
          <BizChart option={hjOption} height={240} />
        </Card>
      </div>
    )}

    <Tabs value={tab} onChange={t => { setQs({ tab: t, id: '' }); setStatusFilter(''); setKeyword('') }} items={[
      { k: 'plans', n: '月度生产计划与单耗对标', icon: 'calendar', c: planRows.length },
      { k: 'bio-diag', n: '生化工艺诊断 (SVI/F:M/精准加药曝气)', icon: 'activity', c: ov?.abnormalBioCount },
      { k: 'changes', n: '核心工艺参数变更审批', icon: 'sliders', c: ov?.pendingChangeCount },
      { k: 'hj355', n: 'HJ 355 在线校准与漂移运维', icon: 'flask', c: ov?.hj355DueSoonCount },
    ]} />

    <Card flush>
      <div style={{ padding: '12px 16px 0' }}>
        <FilterBar right={<>
          <Btn sm icon="refresh" onClick={reloadAll}>刷新</Btn>
          <Btn sm icon="file" onClick={exportCurrent}>导出 CSV</Btn>
          {tab === 'plans' && canPlanEdit && <Btn sm kind="pri" icon="plus" onClick={openNewPlan}>新建月度计划</Btn>}
          {tab === 'bio-diag' && canPlanEdit && <Btn sm kind="pri" icon="plus" onClick={openNewBio}>新建生化诊断</Btn>}
          {tab === 'changes' && canPlanEdit && <Btn sm kind="pri" icon="plus" onClick={() => setChangeDlg({ plantId: plantId || (plants[0] ? String(plants[0].id) : ''), processUnit: 'a2o_bio', paramName: '', paramUnit: 'mg/L', beforeVal: '', afterVal: '', changeReason: '', riskLevel: 'normal', riskAssessment: '', rollbackPlan: '' })}>发起工艺变更</Btn>}
          {tab === 'hj355' && canLabEdit && <>
            <Btn sm icon="clipboard" onClick={() => openNewQc(null)}>登记漂移运维</Btn>
            <Btn sm kind="pri" icon="plus" onClick={() => setCalDlg({ plantId: plantId || (plants[0] ? String(plants[0].id) : ''), monitorPoint: '总排口在线监测站 DW001', factorCode: 'COD', instrumentModel: '', calType: 'standard_check', stdOrLabVal: '', analyzerVal: '', calDate: today() })}>登记校准比对</Btn>
          </>}
        </>}>
          <PlantSelect bizType="wwtp" plants={plants} value={plantId} onChange={setPlantId} />
          {tab === 'plans' && <Input type="month" value={period} onChange={v => v && setPeriod(v)} style={{ width: 145 }} />}
          {tab === 'changes' && <Select value={riskFilter} onChange={setRiskFilter} all="全部风险等级" options={[{ v: 'normal', n: '一般变更' }, { v: 'high', n: '高风险变更' }]} style={{ width: 130 }} />}
          {tab === 'hj355' && <Select value={factorFilter} onChange={setFactorFilter} all="全部因子" options={FACTOR_OPTIONS} style={{ width: 120 }} />}
          <Select value={statusFilter} onChange={setStatusFilter} all="全部状态"
            options={tab === 'plans' ? Object.entries(PLAN_STATUS).map(([v, x]) => ({ v, n: x.n }))
              : tab === 'bio-diag' ? Object.entries(BIO_STATUS).map(([v, x]) => ({ v, n: x.n }))
              : tab === 'changes' ? Object.entries(CHANGE_STATUS).map(([v, x]) => ({ v, n: x.n }))
              : Object.entries(CAL_STATUS).map(([v, x]) => ({ v, n: x.n }))}
            style={{ width: 140 }} />
          <Search value={keyword} onChange={setKeyword} placeholder="编号 / 厂站 / 参数 / 工程师" />
        </FilterBar>
      </div>

      {tab === 'plans' && (plansSt.loading && !planRows.length ? <Loading st={plansSt} /> : <Table columns={planCols} rows={planRows} selected={focusId} empty="暂无月度生产计划" loading={plansSt.loading} />)}
      {tab === 'bio-diag' && (biosSt.loading && !bioRows.length ? <Loading st={biosSt} /> : <Table columns={bioCols} rows={bioRows} selected={focusId} onRow={r => setBioDrawerId(r.id)} empty="暂无生化工艺诊断台账" loading={biosSt.loading} />)}
      {tab === 'changes' && (changesSt.loading && !changeRows.length ? <Loading st={changesSt} /> : <Table columns={changeCols} rows={changeRows} selected={focusId} onRow={r => setChangeDrawerId(r.id)} empty="暂无工艺参数变更记录" loading={changesSt.loading} />)}
      {tab === 'hj355' && (calsSt.loading && !calRows.length ? <Loading st={calsSt} /> : <Table columns={calCols} rows={calRows} selected={focusId} onRow={r => setCalDrawerId(r.id)} empty="暂无 HJ 355 校准比对记录" loading={calsSt.loading} />)}
    </Card>

    {tab === 'hj355' && (
      <Card title="HJ 355-2019 仪器运维日志与 24h 零点 / 量程漂移明细台账" icon="clipboard" sub="零点漂移限值 ≤ ±5.0%，量程漂移限值 ≤ ±10.0%" flush style={{ marginTop: 14 }}>
        <Table columns={qcCols} rows={qcRows} empty="暂无 24h 漂移核查与运维记录" loading={qcListSt.loading} />
      </Card>
    )}

    {/* 抽屉 1：生化工艺诊断报告 */}
    {bioDrawerId != null && (
      <Drawer title={bioDet?.diagnostic ? `生化工艺机理诊断 · ${bioDet.diagnostic.diagCode}` : '生化工艺机理诊断详情'}
        sub={bioDet?.diagnostic ? `${bioDet.diagnostic.plantName} · 诊断日期 ${bioDet.diagnostic.diagDate} · 工艺工程师 ${bioDet.diagnostic.engineerName}` : ''}
        width={780} onClose={() => setBioDrawerId(null)}>
        {bioDetSt.loading || !bioDet?.diagnostic ? <Loading st={bioDetSt} /> : (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', padding: '10px 14px', background: '#f8fafc', borderRadius: 8, border: '1px solid #e2e8f0' }}>
              <div style={{ fontSize: 13, color: '#334155' }}>
                进水量 <b style={NUM_STYLE}>{fmtVal(bioDet.diagnostic.inflowM3d, 0)}</b> m³/d · 水温 <b style={NUM_STYLE}>{fmtVal(bioDet.diagnostic.waterTempC, 1)}</b> ℃ ·
                MLSS <b style={NUM_STYLE}>{fmtVal(bioDet.diagnostic.mlssMgL, 0)}</b> mg/L · SV30 <b style={NUM_STYLE}>{fmtVal(bioDet.diagnostic.sv30Pct, 1)}</b>% ·
                好氧池容 <b style={NUM_STYLE}>{fmtVal(bioDet.diagnostic.aerobicVolM3, 0)}</b> m³
              </div>
              <Tag c={BIO_STATUS[bioDet.diagnostic.diagStatus]?.c ?? 'gray'} dot>
                {BIO_STATUS[bioDet.diagnostic.diagStatus]?.n ?? bioDet.diagnostic.diagStatusName}
              </Tag>
            </div>

            <div className="biz-grid2" style={{ gap: 12 }}>
              {(bioDet.metrics ?? []).map(m => {
                const st = CARD_ACCENT[m.status] ?? CARD_ACCENT.blue
                return (
                  <div key={m.key} style={{ border: `1px solid ${st.bd}`, background: st.bg, borderRadius: 10, padding: '12px 14px' }}>
                    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 6 }}>
                      <span style={{ fontSize: 13, fontWeight: 600, color: '#1e293b' }}>{m.name}</span>
                      <span style={{ fontSize: 11, color: '#64748b' }}>控制目标：{m.target}</span>
                    </div>
                    <div style={{ fontSize: 22, fontWeight: 700, color: st.fg, ...NUM_STYLE }}>
                      {m.key === 'carbon'
                        ? <><span>{fmtVal(m.value, 1)}</span> <span style={{ fontSize: 13, fontWeight: 500, color: '#475569' }}>/ 实投 {fmtVal(m.actual, 1)} {m.unit}</span></>
                        : <><span>{m.key === 'fm' ? fmtVal(m.value, 3) : fmtVal(m.value, 2)}</span> <span style={{ fontSize: 12, fontWeight: 500, color: '#64748b' }}>{m.unit}</span></>}
                    </div>
                    <div style={{ marginTop: 6, fontSize: 11.5, color: '#475569', ...NUM_STYLE }}>{m.formula}</div>
                  </div>
                )
              })}
            </div>

            <Card title="工艺总工调控建议" icon="info" style={{ borderColor: '#bfdbfe', background: '#f8fbff' }}>
              <div style={{ fontSize: 13.5, lineHeight: 1.75, color: '#0f172a' }}>{bioDet.diagnostic.diagAdvice}</div>
            </Card>

            {(bioDet.recentChanges ?? []).length > 0 && (
              <Card title="同厂站近期工艺参数变更" icon="sliders" flush>
                <Table columns={[
                  { k: 'changeCode', t: '变更单号', w: 138, r: r => <b style={{ ...NUM_STYLE, whiteSpace: 'nowrap' }}>{r.changeCode}</b> },
                  { k: 'paramName', t: '参数调整', r: r => <span>{r.paramName} ({r.beforeVal}→{r.afterVal} {r.paramUnit})</span> },
                  { k: 'status', t: '状态', w: 100, r: r => <Tag c={CHANGE_STATUS[r.status]?.c ?? 'gray'}>{CHANGE_STATUS[r.status]?.n ?? r.statusName}</Tag> },
                ]} rows={bioDet.recentChanges} />
              </Card>
            )}
          </div>
        )}
      </Drawer>
    )}

    {/* 抽屉 2：工艺变更全景审批详情 */}
    {changeDrawerId != null && (
      <Drawer title={chgDet?.change ? `核心工艺参数变更 · ${chgDet.change.changeCode}` : '工艺参数变更详情'}
        sub={chgDet?.change ? `${chgDet.change.plantName} · ${chgDet.change.processUnitName} · ${chgDet.change.riskLevelName}` : ''}
        width={760} onClose={() => setChangeDrawerId(null)}
        footer={chgDet?.change ? <>
          <Btn onClick={() => setChangeDrawerId(null)}>关闭</Btn>
          {chgDet.change.status === 'submitted' && canPlanApprove && <>
            <Btn kind="danger" disabled={busy} onClick={() => doChangeAction(chgDet.change, 'reject')}>驳回</Btn>
            <Btn kind="ok" disabled={busy} onClick={() => doChangeAction(chgDet.change, 'approve')}>批准通过</Btn>
          </>}
          {chgDet.change.status === 'approved' && canPlanEdit && <Btn kind="pri" icon="play" disabled={busy} onClick={() => doChangeAction(chgDet.change, 'apply')}>执行生效</Btn>}
          {chgDet.change.status === 'applied' && canPlanEdit && <Btn kind="danger" icon="corner" disabled={busy} onClick={() => doChangeAction(chgDet.change, 'rollback')}>触发回退</Btn>}
        </> : null}>
        {chgDetSt.loading || !chgDet?.change ? <Loading st={chgDetSt} /> : (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
            <Steps cur={chgDet.stepIndex} finished={chgDet.finished}
              items={(chgDet.timeline ?? []).map(t => ({ n: t.step, sub: [t.actor, t.time].filter(Boolean).join(' · ') }))} />

            <div className="biz-grid2" style={{ gap: 12 }}>
              <Card title="变更参数前后对比" icon="sliders">
                <div style={{ fontSize: 14, fontWeight: 600, marginBottom: 10 }}>{chgDet.change.paramName}</div>
                <div style={{ display: 'flex', alignItems: 'center', gap: 12 }}>
                  <div style={{ flex: 1, padding: 10, borderRadius: 8, background: '#f1f5f9', textAlign: 'center' }}>
                    <div className="biz-muted" style={{ fontSize: 12 }}>变更前</div>
                    <div style={{ fontSize: 20, fontWeight: 700, ...NUM_STYLE }}>{chgDet.change.beforeVal} <small style={{ fontSize: 12 }}>{chgDet.change.paramUnit}</small></div>
                  </div>
                  <Tag c={chgDet.change.riskLevel === 'high' ? 'red' : 'blue'}>调整至 →</Tag>
                  <div style={{ flex: 1, padding: 10, borderRadius: 8, background: '#eff6ff', border: '1px solid #bfdbfe', textAlign: 'center' }}>
                    <div style={{ fontSize: 12, color: '#1d4ed8' }}>变更后</div>
                    <div style={{ fontSize: 20, fontWeight: 700, color: '#1d4ed8', ...NUM_STYLE }}>{chgDet.change.afterVal} <small style={{ fontSize: 12 }}>{chgDet.change.paramUnit}</small></div>
                  </div>
                </div>
                <div style={{ marginTop: 10, fontSize: 12.5, color: '#475569' }}><b>变更原因：</b>{chgDet.change.changeReason}</div>
              </Card>

              <Card title="风险评估与回退应急预案" icon="alert" style={{ borderColor: chgDet.change.riskLevel === 'high' ? '#fecaca' : undefined }}>
                <div style={{ marginBottom: 8 }}>
                  {chgDet.change.riskLevel === 'high' ? <Tag c="red" icon="alert">高风险变更（强制回退预案）</Tag> : <Tag c="blue">一般变更</Tag>}
                  <span style={{ marginLeft: 8 }}><Tag c={CHANGE_STATUS[chgDet.change.status]?.c ?? 'gray'}>{CHANGE_STATUS[chgDet.change.status]?.n}</Tag></span>
                </div>
                <div style={{ fontSize: 12.5, lineHeight: 1.65, color: '#334155', marginBottom: 8 }}><b>风险影响：</b>{chgDet.change.riskAssessment || '无额外补充说明'}</div>
                <div style={{ fontSize: 12.5, lineHeight: 1.65, padding: 10, borderRadius: 8, background: '#fef2f2', color: '#991b1b', border: '1px solid #fecaca' }}>
                  <b>回退应急预案：</b>{chgDet.change.rollbackPlan || '--'}
                </div>
              </Card>
            </div>

            <Card title="审批与回退留痕记录" icon="clipboard">
              <div style={{ fontSize: 13, lineHeight: 1.75, color: '#334155' }}>
                <div><b>申请人：</b>{chgDet.change.applicantName || '--'} · <b>审批人：</b>{chgDet.change.approverName || '--'} · <b>执行班组：</b>{chgDet.change.executorName || '--'}</div>
                <div><b>生效时间：</b>{chgDet.change.appliedAt ? fmtT(chgDet.change.appliedAt) : '--'} · <b>回退时间：</b>{chgDet.change.rolledBackAt ? fmtT(chgDet.change.rolledBackAt) : '--'}</div>
                <div style={{ marginTop: 6 }}><b>评审/回退意见：</b>{chgDet.change.reviewNote || '暂未审批'}</div>
              </div>
            </Card>

            {chgDet.latestBioDiag && (
              <Card title={`关联厂站最新生化诊断基线 · ${chgDet.latestBioDiag.diagCode}`} icon="activity">
                <div style={{ display: 'flex', flexWrap: 'wrap', gap: 14, alignItems: 'center', fontSize: 13 }}>
                  <Tag c={BIO_STATUS[chgDet.latestBioDiag.diagStatus]?.c ?? 'gray'} dot>{BIO_STATUS[chgDet.latestBioDiag.diagStatus]?.n}</Tag>
                  <span>SVI: <b style={NUM_STYLE}>{fmtVal(chgDet.latestBioDiag.sviMlG, 1)}</b> mL/g</span>
                  <span>F:M: <b style={NUM_STYLE}>{fmtVal(chgDet.latestBioDiag.fmRatio, 3)}</b></span>
                  <span>C/N: <b style={NUM_STYLE}>{fmtVal(chgDet.latestBioDiag.cnRatio, 2)}</b></span>
                  <span>气水比: <b style={NUM_STYLE}>{fmtVal(chgDet.latestBioDiag.airWaterRatio, 2)}</b></span>
                  <span>Al/P: <b style={NUM_STYLE}>{fmtVal(chgDet.latestBioDiag.alPMolarRatio, 2)}</b></span>
                </div>
                <div className="biz-muted" style={{ fontSize: 12, marginTop: 8 }}>{chgDet.latestBioDiag.diagAdvice}</div>
              </Card>
            )}

            <AttachPanel bizType="wwtp_change" bizId={chgDet.change.id} plantId={chgDet.change.plantId} canEdit={canPlanEdit} title="佐证附件与影像留档" />
          </div>
        )}
      </Drawer>
    )}

    {/* 抽屉 3：HJ 355 校准误差推导与 24h 漂移运维子表 */}
    {calDrawerId != null && (
      <Drawer title={calDet?.calibration ? `HJ 355 校准与漂移运维 · ${calDet.calibration.calCode}` : 'HJ 355 校准详情'}
        sub={calDet?.calibration ? `${calDet.calibration.plantName} · ${calDet.calibration.monitorPoint} · ${calDet.calibration.factorCode}` : ''}
        width={780} onClose={() => setCalDrawerId(null)}
        footer={calDet?.calibration ? <>
          <Btn onClick={() => setCalDrawerId(null)}>关闭</Btn>
          {canLabEdit && <Btn kind="pri" icon="plus" onClick={() => openNewQc(calDet.calibration)}>登记运维 / 漂移核查</Btn>}
        </> : null}>
        {calDetSt.loading || !calDet?.calibration ? <Loading st={calDetSt} /> : (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', padding: '12px 14px', borderRadius: 8, background: calDet.calibration.qualified ? '#ecfdf5' : '#fef2f2', border: `1px solid ${calDet.calibration.qualified ? '#a7f3d0' : '#fecaca'}` }}>
              <div>
                <div style={{ fontWeight: 600, fontSize: 14, color: '#0f172a' }}>{calDet.calibration.instrumentModel || '在线分析仪'} · {calDet.calibration.calTypeName}</div>
                <div style={{ fontSize: 12.5, color: '#475569', marginTop: 4, ...NUM_STYLE }}>{calDet.errorDerivation}</div>
                <div className="biz-muted" style={{ fontSize: 12, marginTop: 2 }}>{calDet.calibration.toleranceNote}</div>
              </div>
              <Tag c={calDet.calibration.qualified ? 'green' : 'red'} icon={calDet.calibration.qualified ? 'checkCircle' : 'xCircle'}>
                {calDet.calibration.qualified ? 'HJ 355 合格' : '超差不合格'}
              </Tag>
            </div>

            <div className="biz-grid2" style={{ gap: 12 }}>
              <Card title="核查与到期信息" icon="clock">
                <div style={{ fontSize: 13, lineHeight: 1.8 }}>
                  <div><b>校准日期：</b><span style={NUM_STYLE}>{calDet.calibration.calDate}</span></div>
                  <div><b>法定周期：</b><span style={NUM_STYLE}>{calDet.calibration.cycleDays}</span> 天</div>
                  <div><b>下次到期：</b><span style={{ ...NUM_STYLE, color: calDet.calibration.dueSoon ? '#d97706' : undefined }}>{calDet.calibration.nextDueDate}</span></div>
                  <div><b>执行人：</b>{calDet.calibration.operatorName || '--'}</div>
                </div>
              </Card>
              <Card title="不合格整改与工单联动" icon="wrench">
                <div style={{ fontSize: 13, lineHeight: 1.8 }}>
                  <div><b>关联运维工单：</b>{calDet.calibration.workOrderCode ? <Tag c="orange">{calDet.calibration.workOrderCode}</Tag> : <span className="biz-muted">未触发派单</span>}</div>
                  <div><b>当前状态：</b><Tag c={CAL_STATUS[calDet.calibration.status]?.c ?? 'gray'}>{CAL_STATUS[calDet.calibration.status]?.n}</Tag></div>
                  <div style={{ marginTop: 4 }}><b>整改措施：</b>{calDet.calibration.rectifyAction || '无整改记录'}</div>
                </div>
              </Card>
            </div>

            <Card title={`关联 24h 零点/量程漂移与运维日志 (${(calDet.qcDetails ?? []).length} 条)`} icon="clipboard" sub="限值：零点漂移 ≤ ±5%，量程漂移 ≤ ±10%" flush>
              <Table columns={[
                { k: 'qcCode', t: '核查编码', w: 132, r: r => <b style={{ ...NUM_STYLE, whiteSpace: 'nowrap' }}>{r.qcCode}</b> },
                { k: 'checkDate', t: '日期', w: 94, r: r => <span style={{ ...NUM_STYLE, whiteSpace: 'nowrap' }}>{r.checkDate}</span> },
                { k: 'zeroDriftPct', t: '零点漂移', w: 86, num: true, r: r => <b style={{ ...NUM_STYLE, color: Math.abs(r.zeroDriftPct) <= 5 ? '#047857' : '#dc2626' }}>{r.zeroDriftPct > 0 ? '+' : ''}{fmtVal(r.zeroDriftPct, 2)}%</b> },
                { k: 'spanDriftPct', t: '量程漂移', w: 86, num: true, r: r => <b style={{ ...NUM_STYLE, color: Math.abs(r.spanDriftPct) <= 10 ? '#047857' : '#dc2626' }}>{r.spanDriftPct > 0 ? '+' : ''}{fmtVal(r.spanDriftPct, 2)}%</b> },
                { k: 'driftPass', t: '结论', w: 72, r: r => r.driftPass ? <Tag c="green">合格</Tag> : <Tag c="red">超差</Tag> },
                { k: 'reagentBatchNo', t: '试剂批号', w: 120, r: r => <span style={{ ...NUM_STYLE, fontSize: 12 }}>{r.reagentBatchNo || '--'}</span> },
                { k: 'maintAction', t: '运维动作与备注', r: r => <div>{r.maintAction}{r.remark && <div className="biz-muted" style={{ fontSize: 11.5 }}>{r.remark}</div>}</div> },
              ]} rows={calDet.qcDetails ?? []} empty="暂无关联运维漂移日志，可点击右下角按钮立即登记" />
            </Card>
          </div>
        )}
      </Drawer>
    )}

    {/* 弹窗：新建月度生产计划 */}
    {planDlg && <Modal title="新建污水处理月度生产计划" onClose={() => setPlanDlg(null)} width={600} footer={<>
      <Btn onClick={() => setPlanDlg(null)}>取消</Btn>
      <Btn kind="pri" loading={busy} onClick={submitNewPlan}>提交保存</Btn>
    </>}>
      <div className="biz-grid2">
        <Field label="所属厂站" req><PlantSelect bizType="wwtp" plants={plants} all={false} value={planDlg.plantId} onChange={v => setPlanDlg(x => ({ ...x, plantId: v }))} /></Field>
        <Field label="计划月份" req><Input type="month" value={planDlg.period} onChange={v => setPlanDlg(x => ({ ...x, period: v }))} /></Field>
        <Field label="设计规模 (万m³/d)" req><Input type="number" step="0.1" value={planDlg.designCapWanM3d} onChange={v => setPlanDlg(x => ({ ...x, designCapWanM3d: v }))} /></Field>
        <Field label="计划月处理量 (万m³)" req><Input type="number" step="0.1" value={planDlg.planVolumeWanM3} onChange={v => setPlanDlg(x => ({ ...x, planVolumeWanM3: v }))} /></Field>
        <Field label="计划吨水电耗 (kWh/m³)" req><Input type="number" step="0.001" value={planDlg.planPowerKwhM3} onChange={v => setPlanDlg(x => ({ ...x, planPowerKwhM3: v }))} /></Field>
        <Field label="计划碳源单耗 (g/m³)" req><Input type="number" step="0.1" value={planDlg.planCarbonGM3} onChange={v => setPlanDlg(x => ({ ...x, planCarbonGM3: v }))} /></Field>
        <Field label="计划 PAC 单耗 (g/m³)" req><Input type="number" step="0.1" value={planDlg.planPacGM3} onChange={v => setPlanDlg(x => ({ ...x, planPacGM3: v }))} /></Field>
        <Field label="目标出泥含水率 (%)"><Input type="number" step="0.1" value={planDlg.targetSludgeMoisturePct} onChange={v => setPlanDlg(x => ({ ...x, targetSludgeMoisturePct: v }))} /></Field>
        <Field label="备注说明" full><Area value={planDlg.note} onChange={v => setPlanDlg(x => ({ ...x, note: v }))} placeholder="如低温季硝化保障、药耗压降目标说明" /></Field>
      </div>
    </Modal>}

    {/* 弹窗：新建生化工艺诊断（含实时机理试算预览） */}
    {bioDlg && <Modal title="新建生化工艺诊断与精准加药 / 精确曝气核算" onClose={() => setBioDlg(null)} width={700} footer={<>
      <Btn onClick={() => setBioDlg(null)}>取消</Btn>
      <Btn kind="pri" loading={busy} onClick={submitNewBio}>服务端精算并生成报告</Btn>
    </>}>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, marginBottom: 12, padding: '8px 12px', borderRadius: 8, background: '#f0f9ff', border: '1px solid #bae6fd' }}>
        <span style={{ fontSize: 12.5, color: '#0c4a6e' }}>选定厂站后，可一键从在线 IoT 仪表与 LIMS 化验室自动带入当日水质水量参数</span>
        <Btn sm kind="soft" icon="activity" loading={bioPrefillLoading} onClick={handlePrefillBioIot}>从 IoT/LIMS 自动带入</Btn>
      </div>
      <div className="biz-grid2">
        <Field label="所属厂站" req><PlantSelect bizType="wwtp" plants={plants} all={false} value={bioDlg.plantId} onChange={v => setBioDlg(x => ({ ...x, plantId: v }))} /></Field>
        <Field label="诊断日期" req><Input type="date" value={bioDlg.diagDate} onChange={v => setBioDlg(x => ({ ...x, diagDate: v }))} /></Field>
        <Field label="当日进水量 (m³/d)" req><Input type="number" step="100" value={bioDlg.inflowM3d} onChange={v => setBioDlg(x => ({ ...x, inflowM3d: v }))} /></Field>
        <Field label="水温 (℃)"><Input type="number" step="0.1" value={bioDlg.waterTempC} onChange={v => setBioDlg(x => ({ ...x, waterTempC: v }))} /></Field>
        <Field label="进水 COD (mg/L)"><Input type="number" step="1" value={bioDlg.inCodMgL} onChange={v => setBioDlg(x => ({ ...x, inCodMgL: v }))} /></Field>
        <Field label="进水 BOD5 (mg/L)" req><Input type="number" step="1" value={bioDlg.inBod5MgL} onChange={v => setBioDlg(x => ({ ...x, inBod5MgL: v }))} /></Field>
        <Field label="进水 TN (mg/L)" req><Input type="number" step="0.1" value={bioDlg.inTnMgL} onChange={v => setBioDlg(x => ({ ...x, inTnMgL: v }))} /></Field>
        <Field label="出水 TN (mg/L)"><Input type="number" step="0.1" value={bioDlg.outTnMgL} onChange={v => setBioDlg(x => ({ ...x, outTnMgL: v }))} /></Field>
        <Field label="进水 TP (mg/L)"><Input type="number" step="0.1" value={bioDlg.inTpMgL} onChange={v => setBioDlg(x => ({ ...x, inTpMgL: v }))} /></Field>
        <Field label="出水 TP (mg/L)"><Input type="number" step="0.01" value={bioDlg.outTpMgL} onChange={v => setBioDlg(x => ({ ...x, outTpMgL: v }))} /></Field>
        <Field label="MLSS (mg/L)" req><Input type="number" step="10" value={bioDlg.mlssMgL} onChange={v => setBioDlg(x => ({ ...x, mlssMgL: v }))} /></Field>
        <Field label="MLVSS/MLSS 比值 (0~1)" req><Input type="number" step="0.01" value={bioDlg.mlvssRatio} onChange={v => setBioDlg(x => ({ ...x, mlvssRatio: v }))} /></Field>
        <Field label="SV30 沉降比 (%)" req><Input type="number" step="1" value={bioDlg.sv30Pct} onChange={v => setBioDlg(x => ({ ...x, sv30Pct: v }))} /></Field>
        <Field label="好氧区有效池容 (m³)" req><Input type="number" step="100" value={bioDlg.aerobicVolM3} onChange={v => setBioDlg(x => ({ ...x, aerobicVolM3: v }))} /></Field>
        <Field label="日曝气总风量 (Nm³/d)" req><Input type="number" step="1000" value={bioDlg.airFlowNm3d} onChange={v => setBioDlg(x => ({ ...x, airFlowNm3d: v }))} /></Field>
        <Field label="实投乙酸钠碳源 (kg/d)"><Input type="number" step="10" value={bioDlg.actualCarbonKgD} onChange={v => setBioDlg(x => ({ ...x, actualCarbonKgD: v }))} /></Field>
        <Field label="实投 10% PAC (kg/d)"><Input type="number" step="10" value={bioDlg.actualPacKgD} onChange={v => setBioDlg(x => ({ ...x, actualPacKgD: v }))} /></Field>
        <Field label="诊断工程师"><Input value={bioDlg.engineerName} onChange={v => setBioDlg(x => ({ ...x, engineerName: v }))} placeholder="默认当前登录人" /></Field>
      </div>
      {bioPreview && (
        <div style={{ marginTop: 12, padding: '10px 14px', borderRadius: 8, background: '#f8fafc', border: '1px solid #cbd5e1', fontSize: 12.5 }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 6 }}>
            <b>实时机理算式预览（最终结论以服务端核算为准）</b>
            <Tag c={BIO_STATUS[bioPreview.status]?.c ?? 'blue'} dot>{BIO_STATUS[bioPreview.status]?.n}</Tag>
          </div>
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: 14, ...NUM_STYLE }}>
            <span>SVI: <b>{bioPreview.svi}</b> mL/g</span>
            <span>F:M: <b>{bioPreview.fm}</b></span>
            <span>C/N: <b>{bioPreview.cn}</b></span>
            <span>气水比: <b>{bioPreview.aw}</b></span>
            <span>理论碳源: <b>{bioPreview.thC}</b> kg/d{bioPreview.savePct != null ? ` (节药空间 ${bioPreview.savePct}%)` : ''}</span>
            <span>除磷 Al/P: <b>{bioPreview.alp}</b></span>
          </div>
        </div>
      )}
    </Modal>}

    {/* 弹窗：回填实绩 */}
    {actualDlg && <Modal title={`回填实绩指标 · ${actualDlg.planCode}`} onClose={() => setActualDlg(null)} width={560} footer={<>
      <Btn onClick={() => setActualDlg(null)}>取消</Btn>
      <Btn kind="pri" loading={busy} onClick={submitActual}>{actualDlg.close ? '回填并结案锁账' : '保存实绩'}</Btn>
    </>}>
      <div className="biz-grid2">
        <Field label="实际处理量 (万m³)" req><Input type="number" step="0.1" value={actualDlg.actualVolumeWanM3} onChange={v => setActualDlg(x => ({ ...x, actualVolumeWanM3: v }))} /></Field>
        <Field label="实际吨水电耗 (kWh/m³)"><Input type="number" step="0.001" value={actualDlg.actualPowerKwhM3} onChange={v => setActualDlg(x => ({ ...x, actualPowerKwhM3: v }))} /></Field>
        <Field label="实际碳源单耗 (g/m³)"><Input type="number" step="0.1" value={actualDlg.actualCarbonGM3} onChange={v => setActualDlg(x => ({ ...x, actualCarbonGM3: v }))} /></Field>
        <Field label="实际 PAC 单耗 (g/m³)"><Input type="number" step="0.1" value={actualDlg.actualPacGM3} onChange={v => setActualDlg(x => ({ ...x, actualPacGM3: v }))} /></Field>
        <Field label="实际出泥含水率 (%)"><Input type="number" step="0.1" value={actualDlg.actualSludgeMoisturePct} onChange={v => setActualDlg(x => ({ ...x, actualSludgeMoisturePct: v }))} /></Field>
        <Field label="结案选项"><label className="biz-check" style={{ marginTop: 8 }}><input type="checkbox" checked={actualDlg.close} onChange={e => setActualDlg(x => ({ ...x, close: e.target.checked }))} /> 同步结案锁账（锁账后禁改）</label></Field>
        <Field label="运行复盘说明" full><Area value={actualDlg.note} onChange={v => setActualDlg(x => ({ ...x, note: v }))} /></Field>
      </div>
    </Modal>}

    {/* 弹窗：发起工艺变更 */}
    {changeDlg && <Modal title="发起核心工艺参数变更受控审批" onClose={() => setChangeDlg(null)} width={620} footer={<>
      <Btn onClick={() => setChangeDlg(null)}>取消</Btn>
      <Btn kind="pri" loading={busy} onClick={submitNewChange}>提交审批</Btn>
    </>}>
      <div className="biz-grid2">
        <Field label="所属厂站" req><PlantSelect bizType="wwtp" plants={plants} all={false} value={changeDlg.plantId} onChange={v => setChangeDlg(x => ({ ...x, plantId: v }))} /></Field>
        <Field label="工艺单元" req><Select value={changeDlg.processUnit} onChange={v => setChangeDlg(x => ({ ...x, processUnit: v }))} options={PROCESS_UNITS} /></Field>
        <Field label="参数名称" req><Input value={changeDlg.paramName} onChange={v => setChangeDlg(x => ({ ...x, paramName: v }))} placeholder="如 好氧区溶解氧DO" /></Field>
        <Field label="参数单位"><Input value={changeDlg.paramUnit} onChange={v => setChangeDlg(x => ({ ...x, paramUnit: v }))} placeholder="如 mg/L、%、LMH" /></Field>
        <Field label="变更前设定值" req><Input value={changeDlg.beforeVal} onChange={v => setChangeDlg(x => ({ ...x, beforeVal: v }))} /></Field>
        <Field label="变更后设定值" req><Input value={changeDlg.afterVal} onChange={v => setChangeDlg(x => ({ ...x, afterVal: v }))} /></Field>
        <Field label="风险等级" req><Select value={changeDlg.riskLevel} onChange={v => setChangeDlg(x => ({ ...x, riskLevel: v }))} options={[{ v: 'normal', n: '一般变更' }, { v: 'high', n: '高风险变更（回退预案必填）' }]} /></Field>
        <Field label="风险影响评估"><Input value={changeDlg.riskAssessment} onChange={v => setChangeDlg(x => ({ ...x, riskAssessment: v }))} placeholder="对电耗/出水TN/TMP的影响" /></Field>
        <Field label="变更原因" req full><Area value={changeDlg.changeReason} onChange={v => setChangeDlg(x => ({ ...x, changeReason: v }))} placeholder="如低温季进水氨氮升高至42mg/L，需提升DO保障硝化" /></Field>
        <Field label="回退应急预案" req={changeDlg.riskLevel === 'high'} full hint={changeDlg.riskLevel === 'high' ? '高风险变更必须写明触发回退的阈值条件及复原动作' : '建议填写回退触发条件'}>
          <Area value={changeDlg.rollbackPlan} onChange={v => setChangeDlg(x => ({ ...x, rollbackPlan: v }))} placeholder="如缺氧区ORP高于-50mV时立即回退原设定值" />
        </Field>
      </div>
    </Modal>}

    {/* 弹窗：登记 HJ 355 校准 */}
    {calDlg && <Modal title="登记 HJ 355-2019 在线仪表校准 / 实际水样比对" onClose={() => setCalDlg(null)} width={600} footer={<>
      <Btn onClick={() => setCalDlg(null)}>取消</Btn>
      <Btn kind="pri" loading={busy} onClick={submitNewCal}>登记并自动判定</Btn>
    </>}>
      <div className="biz-grid2">
        <Field label="所属厂站" req><PlantSelect bizType="wwtp" plants={plants} all={false} value={calDlg.plantId} onChange={v => setCalDlg(x => ({ ...x, plantId: v }))} /></Field>
        <Field label="监测点位" req><Input value={calDlg.monitorPoint} onChange={v => setCalDlg(x => ({ ...x, monitorPoint: v }))} /></Field>
        <Field label="监测因子" req><Select value={calDlg.factorCode} onChange={v => setCalDlg(x => ({ ...x, factorCode: v }))} options={FACTOR_OPTIONS} /></Field>
        <Field label="质控类型" req><Select value={calDlg.calType} onChange={v => setCalDlg(x => ({ ...x, calType: v }))} options={CAL_TYPES} /></Field>
        <Field label="仪器型号"><Input value={calDlg.instrumentModel} onChange={v => setCalDlg(x => ({ ...x, instrumentModel: v }))} placeholder="如 HACH CODmax II" /></Field>
        <Field label="校准日期" req><Input type="date" value={calDlg.calDate} onChange={v => setCalDlg(x => ({ ...x, calDate: v }))} /></Field>
        <Field label="标准液/手工监测值" req><Input type="number" step="0.001" value={calDlg.stdOrLabVal} onChange={v => setCalDlg(x => ({ ...x, stdOrLabVal: v }))} /></Field>
        <Field label="在线仪表实测值" req><Input type="number" step="0.001" value={calDlg.analyzerVal} onChange={v => setCalDlg(x => ({ ...x, analyzerVal: v }))} /></Field>
      </div>
    </Modal>}

    {/* 弹窗：登记 24h 漂移与运维核查 */}
    {qcDlg && <Modal title="登记 HJ 355 仪器运维日志与 24h 零点 / 量程漂移" onClose={() => setQcDlg(null)} width={600} footer={<>
      <Btn onClick={() => setQcDlg(null)}>取消</Btn>
      <Btn kind="pri" loading={busy} onClick={submitNewQc}>提交判定</Btn>
    </>}>
      <div className="biz-grid2">
        <Field label="所属厂站" req><PlantSelect bizType="wwtp" plants={plants} all={false} value={qcDlg.plantId} onChange={v => setQcDlg(x => ({ ...x, plantId: v }))} /></Field>
        <Field label="关联校准记录"><Select value={qcDlg.calibrationId} onChange={v => setQcDlg(x => ({ ...x, calibrationId: v }))} all="不关联单条校准" options={calRows.map(c => ({ v: String(c.id), n: `${c.calCode} (${c.factorCode})` }))} /></Field>
        <Field label="监测点位" req><Input value={qcDlg.monitorPoint} onChange={v => setQcDlg(x => ({ ...x, monitorPoint: v }))} /></Field>
        <Field label="监测因子" req><Select value={qcDlg.factorCode} onChange={v => setQcDlg(x => ({ ...x, factorCode: v }))} options={FACTOR_OPTIONS} /></Field>
        <Field label="核查日期" req><Input type="date" value={qcDlg.checkDate} onChange={v => setQcDlg(x => ({ ...x, checkDate: v }))} /></Field>
        <Field label="更换试剂批号"><Input value={qcDlg.reagentBatchNo} onChange={v => setQcDlg(x => ({ ...x, reagentBatchNo: v }))} placeholder="如 K2Cr2O7-202612A" /></Field>
        <Field label="24h 零点漂移 (%，限值±5%)" req><Input type="number" step="0.1" value={qcDlg.zeroDriftPct} onChange={v => setQcDlg(x => ({ ...x, zeroDriftPct: v }))} /></Field>
        <Field label="24h 量程漂移 (%，限值±10%)" req><Input type="number" step="0.1" value={qcDlg.spanDriftPct} onChange={v => setQcDlg(x => ({ ...x, spanDriftPct: v }))} /></Field>
        <Field label="运维保养内容" req full><Input value={qcDlg.maintAction} onChange={v => setQcDlg(x => ({ ...x, maintAction: v }))} placeholder="如清洗采样管路/更换蠕动泵管/电极活化/标液核查" /></Field>
        <Field label="运维人员"><Input value={qcDlg.techName} onChange={v => setQcDlg(x => ({ ...x, techName: v }))} placeholder="默认当前登录人" /></Field>
        <Field label="核查备注"><Input value={qcDlg.remark} onChange={v => setQcDlg(x => ({ ...x, remark: v }))} /></Field>
      </div>
    </Modal>}

    {/* 弹窗：整改派单 */}
    {rectDlg && <Modal title={`超差不合格整改与派单 · ${rectDlg.calCode}`} onClose={() => setRectDlg(null)} width={520} footer={<>
      <Btn onClick={() => setRectDlg(null)}>取消</Btn>
      <Btn kind="danger" loading={busy} onClick={submitRectify}>登记整改并派单</Btn>
    </>}>
      <Field label="整改措施" req full><Area value={rectDlg.rectifyAction} onChange={v => setRectDlg(x => ({ ...x, rectifyAction: v }))} placeholder="如清洗光学消解池、更换蠕动泵管并重做标液曲线" /></Field>
      <div className="biz-grid2" style={{ marginTop: 10 }}>
        <Field label="责任班组"><Input value={rectDlg.assignee} onChange={v => setRectDlg(x => ({ ...x, assignee: v }))} /></Field>
        <Field label="自动派工单"><label className="biz-check" style={{ marginTop: 8 }}><input type="checkbox" checked={rectDlg.createWorkOrder} onChange={e => setRectDlg(x => ({ ...x, createWorkOrder: e.target.checked }))} /> 同步创建运维整改工单</label></Field>
      </div>
    </Modal>}

    {/* 弹窗：复检归档 */}
    {verifyDlg && <Modal title={`复检核验归档 · ${verifyDlg.calCode} (${verifyDlg.factorCode})`} onClose={() => setVerifyDlg(null)} width={480} footer={<>
      <Btn onClick={() => setVerifyDlg(null)}>取消</Btn>
      <Btn kind="ok" loading={busy} onClick={submitVerify}>提交复检并归档</Btn>
    </>}>
      <div className="biz-alert" style={{ marginBottom: 12 }}>原校准结论为不合格，须录入复检合格后的标准值与在线实测值，由服务端按 HJ 355-2019 自动复核。</div>
      <div className="biz-grid2">
        <Field label="复检标准/手工值" req><Input type="number" step="0.001" value={verifyDlg.stdVal} onChange={v => setVerifyDlg(x => ({ ...x, stdVal: v }))} /></Field>
        <Field label="复检在线实测值" req><Input type="number" step="0.001" value={verifyDlg.anaVal} onChange={v => setVerifyDlg(x => ({ ...x, anaVal: v }))} /></Field>
      </div>
    </Modal>}
  </>
}
