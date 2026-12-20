// T48-04：污水处理月度生产计划、核心工艺参数变更审批与 HJ 355-2019 在线仪表运维校准
import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Tabs, Table,
  Modal, Field, Input, Area, Select, PlantSelect, Search, FilterBar, BizChart, Loading,
  askText, fmtN, fmtT, thisMonth, today, toast,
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

export default function WwtpProcessPlanOps() {
  const { can } = useBiz() || { can: () => true }
  const plants = usePlants()
  const [qs, setQs] = useQS()
  const [run, busy] = useAct()

  const tabRaw = qs('tab')
  const tab = tabRaw === 'changes' || tabRaw === 'hj355' ? tabRaw : 'plans'
  const focusId = qs('id') ? Number(qs('id')) : null

  const [plantId, setPlantId] = useState(qs('plantId'))
  const [period, setPeriod] = useState(qs('period') || thisMonth())
  const [keyword, setKeyword] = useState('')
  const [statusFilter, setStatusFilter] = useState('')
  const [riskFilter, setRiskFilter] = useState('')
  const [factorFilter, setFactorFilter] = useState('')

  const [planDlg, setPlanDlg] = useState(null)
  const [actualDlg, setActualDlg] = useState(null)
  const [changeDlg, setChangeDlg] = useState(null)
  const [calDlg, setCalDlg] = useState(null)
  const [rectDlg, setRectDlg] = useState(null)
  const [verifyDlg, setVerifyDlg] = useState(null)

  const canPlanEdit = can('report.daily.edit')
  const canPlanApprove = can('report.daily.approve')
  const canLabEdit = can('report.lab.edit') || can('report.daily.edit')

  const ovSt = useLoad(() => biz.get('/t48-wwtp/overview', { plantId, period }), [plantId, period])
  const plansSt = useLoad(() => biz.get('/t48-wwtp/prod-plans', { plantId, period: '', status: tab === 'plans' ? statusFilter : '', keyword: tab === 'plans' ? keyword : '' }), [plantId, statusFilter, keyword, tab])
  const changesSt = useLoad(() => biz.get('/t48-wwtp/process-changes', { plantId, status: tab === 'changes' ? statusFilter : '', riskLevel: riskFilter, keyword: tab === 'changes' ? keyword : '' }), [plantId, statusFilter, riskFilter, keyword, tab])
  const calsSt = useLoad(() => biz.get('/t48-wwtp/hj355-calibrations', { plantId, factorCode: factorFilter, status: tab === 'hj355' ? statusFilter : '', keyword: tab === 'hj355' ? keyword : '' }), [plantId, factorFilter, statusFilter, keyword, tab])

  const ov = ovSt.data
  const planRows = plansSt.data?.list ?? []
  const changeRows = changesSt.data?.list ?? []
  const calRows = calsSt.data?.list ?? []

  const reloadAll = () => {
    ovSt.reload()
    plansSt.reload()
    changesSt.reload()
    calsSt.reload()
  }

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
      grid: { left: 50, right: 50, top: 50, bottom: 28 },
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

  const exportCurrent = () => {
    if (tab === 'plans') {
      exportCsv(
        `污水月度生产计划与单耗对标_${today()}.csv`,
        ['计划编码', '厂站', '月份', '设计规模(万m³/d)', '计划水量(万m³)', '实际水量(万m³)', '负荷率(%)', '计划电耗', '实际电耗', '计划碳源', '实际碳源', '计划PAC', '实际PAC', '含水率目标(%)', '实际含水率(%)', '合规评估', '状态'],
        planRows.map(r => [r.planCode, r.plantName, r.period, r.designCapWanM3d, r.planVolumeWanM3, r.actualVolumeWanM3, r.loadRatePct, r.planPowerKwhM3, r.actualPowerKwhM3, r.planCarbonGM3, r.actualCarbonGM3, r.planPacGM3, r.actualPacGM3, r.targetSludgeMoisturePct, r.actualSludgeMoisturePct, r.complianceName, r.statusName])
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

  const changeCols = [
    { k: 'changeCode', t: '变更单号', w: 140, r: r => <b style={NUM_STYLE}>{r.changeCode}</b> },
    { k: 'plantName', t: '厂站', w: 100 },
    { k: 'processUnitName', t: '工艺单元', w: 105 },
    { k: 'param', t: '参数及调整', w: 195, r: r => <div><b>{r.paramName}</b><div className="biz-muted" style={{ fontSize: 12, ...NUM_STYLE }}>{r.beforeVal} → {r.afterVal} {r.paramUnit}</div></div> },
    { k: 'riskLevel', t: '风险等级', w: 106, r: r => r.riskLevel === 'high' ? <Tag c="red" icon="alert">高风险变更</Tag> : <Tag c="blue">一般变更</Tag> },
    { k: 'rollbackPlan', t: '回退应急预案', w: 200, r: r => <span title={r.rollbackPlan} style={{ fontSize: 12 }}>{r.rollbackPlan ? (r.rollbackPlan.length > 34 ? `${r.rollbackPlan.slice(0, 34)}…` : r.rollbackPlan) : '--'}</span> },
    { k: 'applicantName', t: '申请/审批/执行', w: 140, r: r => <div style={{ fontSize: 12 }}>{r.applicantName ?? '--'} / {r.approverName ?? '--'}<div className="biz-muted">{r.executorName ?? '--'}</div></div> },
    { k: 'status', t: '状态', w: 108, r: r => { const m = CHANGE_STATUS[r.status]; return <Tag c={m?.c ?? 'gray'}>{m?.n ?? r.statusName ?? '--'}</Tag> } },
    {
      k: 'op', t: '操作', w: 176, fixed: 'right',
      r: r => <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
        {r.status === 'submitted' && canPlanApprove && <>
          <Btn sm kind="ok" disabled={busy} onClick={() => doChangeAction(r, 'approve')}>批准</Btn>
          <Btn sm kind="danger" disabled={busy} onClick={() => doChangeAction(r, 'reject')}>驳回</Btn>
        </>}
        {r.status === 'approved' && canPlanEdit && <Btn sm kind="pri" icon="play" disabled={busy} onClick={() => doChangeAction(r, 'apply')}>执行生效</Btn>}
        {r.status === 'applied' && canPlanEdit && <Btn sm kind="danger" icon="corner" disabled={busy} onClick={() => doChangeAction(r, 'rollback')}>回退</Btn>}
        {(r.status === 'rolled_back' || r.status === 'rejected') && <span className="biz-muted" style={{ fontSize: 12 }} title={r.reviewNote}>已留痕</span>}
      </div>,
    },
  ]

  const calCols = [
    { k: 'calCode', t: '校准编号', w: 168, r: r => <b style={NUM_STYLE}>{r.calCode}</b> },
    { k: 'plantName', t: '厂站', w: 100 },
    { k: 'monitorPoint', t: '监测点位/型号', w: 185, r: r => <div>{r.monitorPoint}<div className="biz-muted" style={{ fontSize: 12 }}>{r.instrumentModel ?? '--'}</div></div> },
    { k: 'factorCode', t: '因子', w: 72, r: r => <Tag c="blue">{r.factorCode}</Tag> },
    { k: 'calTypeName', t: '质控类型', w: 112 },
    { k: 'vals', t: '标准 / 实测', w: 126, num: true, r: r => <span style={NUM_STYLE}>{fmtVal(r.stdOrLabVal, 3)} / <b>{fmtVal(r.analyzerVal, 3)}</b></span> },
    { k: 'err', t: '误差判定', w: 115, num: true, r: r => <span style={{ ...NUM_STYLE, color: r.qualified ? '#047857' : '#dc2626' }}>{r.factorCode === 'pH' ? `${r.absError > 0 ? '+' : ''}${fmtVal(r.absError, 2)} pH` : `${r.relErrorPct > 0 ? '+' : ''}${fmtVal(r.relErrorPct, 2)}%`}</span> },
    { k: 'qualified', t: 'HJ 355 结论', w: 96, r: r => r.qualified ? <Tag c="green" icon="checkCircle">合格</Tag> : <Tag c="red" icon="xCircle">超差不合格</Tag> },
    { k: 'nextDueDate', t: '下次到期', w: 112, r: r => <span style={{ ...NUM_STYLE, color: r.dueSoon ? '#d97706' : undefined }}>{r.nextDueDate ?? '--'}{r.dueSoon ? ' 临期' : ''}</span> },
    { k: 'workOrderCode', t: '运维工单', w: 130, r: r => r.workOrderCode ? <Tag c="orange">{r.workOrderCode}</Tag> : <span className="biz-muted">--</span> },
    { k: 'status', t: '状态', w: 98, r: r => { const m = CAL_STATUS[r.status]; return <Tag c={m?.c ?? 'gray'}>{m?.n ?? r.statusName ?? '--'}</Tag> } },
    {
      k: 'op', t: '操作', w: 162, fixed: 'right',
      r: r => <div style={{ display: 'flex', gap: 6 }}>
        {!r.qualified && r.status !== 'verified' && canLabEdit && <Btn sm kind="danger" icon="wrench" disabled={busy} onClick={() => setRectDlg({ id: r.id, calCode: r.calCode, rectifyAction: r.rectifyAction ?? '', createWorkOrder: true, assignee: '自控仪表班' })}>整改派单</Btn>}
        {r.status !== 'verified' && canPlanApprove && (r.qualified || r.status === 'rectifying') && <Btn sm kind="ok" disabled={busy} onClick={() => doQuickVerify(r)}>{r.qualified ? '核验归档' : '复检归档'}</Btn>}
        {r.status === 'verified' && <span className="biz-muted">已闭环</span>}
      </div>,
    },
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

  return <>
    {focusId != null && <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 12 }}>
      <span>当前已按单据 ID <b>#{focusId}</b> 定位高亮对应记录</span>
      <Btn sm icon="x" onClick={() => setQs({ id: '' })}>清除定位</Btn>
    </div>}

    <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(4, minmax(0, 1fr))' }}>
      <Stat k="当期计划完成率" v={ov?.planCompletionPct != null ? fmtN(ov.planCompletionPct, 1) : '--'} unit={ov?.planCompletionPct != null ? '%' : ''}
        icon="target" tone="blue" sub={`统计月份 ${ov?.period ?? period}`} />
      <Stat k="吨水电耗 / 碳源均值" v={ov?.avgPowerKwhM3 != null ? fmtN(ov.avgPowerKwhM3, 3) : '--'} unit={ov?.avgPowerKwhM3 != null ? 'kWh/m³' : ''}
        icon="zap" tone="aqua" sub={`碳源 ${ov?.avgCarbonGM3 != null ? `${fmtN(ov.avgCarbonGM3, 1)} g/m³` : '--'}`} />
      <Stat k="待审 / 已生效变更" v={`${ov?.pendingChangeCount ?? '--'} / ${ov?.appliedChangeCount ?? '--'}`} unit="项"
        icon="sliders" tone={ov?.highRiskChangeCount > 0 ? 'orange' : 'purple'} sub={`高风险未闭环 ${ov?.highRiskChangeCount ?? '--'} 项`} />
      <Stat k="HJ 355 校准合格率" v={ov?.hj355PassRatePct != null ? fmtN(ov.hj355PassRatePct, 1) : '--'} unit={ov?.hj355PassRatePct != null ? '%' : ''}
        icon="shield" tone={ov?.hj355DueSoonCount > 0 ? 'orange' : 'green'} sub={`7日内临期预警 ${ov?.hj355DueSoonCount ?? '--'} 台次`} />
    </div>

    <div className="biz-grid2" style={{ marginBottom: 14 }}>
      <Card title="计划 vs 实际电耗 / 碳源单耗对标" icon="chart" sub={ov?.period ?? period}>
        <BizChart option={powerOption} height={240} />
      </Card>
      <Card title="HJ 355 在线仪表校准合格率与因子最大相对误差" icon="gauge" sub="按标样核查 / 漂移 / 实际水样比对自动统计">
        <BizChart option={hjOption} height={240} />
      </Card>
    </div>

    <Tabs value={tab} onChange={t => { setQs({ tab: t, id: '' }); setStatusFilter(''); setKeyword('') }} items={[
      { k: 'plans', n: '月度生产计划与单耗对标', icon: 'calendar', c: planRows.length },
      { k: 'changes', n: '核心工艺参数变更审批', icon: 'sliders', c: ov?.pendingChangeCount },
      { k: 'hj355', n: 'HJ 355 在线仪表校准比对', icon: 'flask', c: ov?.hj355DueSoonCount },
    ]} />

    <Card flush>
      <div style={{ padding: '12px 16px 0' }}>
        <FilterBar right={<>
          <Btn sm icon="refresh" onClick={reloadAll}>刷新</Btn>
          <Btn sm icon="file" onClick={exportCurrent}>导出 CSV</Btn>
          {tab === 'plans' && canPlanEdit && <Btn sm kind="pri" icon="plus" onClick={openNewPlan}>新建月度计划</Btn>}
          {tab === 'changes' && canPlanEdit && <Btn sm kind="pri" icon="plus" onClick={() => setChangeDlg({ plantId: plantId || (plants[0] ? String(plants[0].id) : ''), processUnit: 'a2o_bio', paramName: '', paramUnit: 'mg/L', beforeVal: '', afterVal: '', changeReason: '', riskLevel: 'normal', riskAssessment: '', rollbackPlan: '' })}>发起工艺变更</Btn>}
          {tab === 'hj355' && canLabEdit && <Btn sm kind="pri" icon="plus" onClick={() => setCalDlg({ plantId: plantId || (plants[0] ? String(plants[0].id) : ''), monitorPoint: '总排口在线监测站 DW001', factorCode: 'COD', instrumentModel: '', calType: 'standard_check', stdOrLabVal: '', analyzerVal: '', calDate: today() })}>登记校准比对</Btn>}
        </>}>
          <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
          {tab === 'plans' && <Input type="month" value={period} onChange={v => v && setPeriod(v)} style={{ width: 145 }} />}
          {tab === 'changes' && <Select value={riskFilter} onChange={setRiskFilter} all="全部风险等级" options={[{ v: 'normal', n: '一般变更' }, { v: 'high', n: '高风险变更' }]} style={{ width: 130 }} />}
          {tab === 'hj355' && <Select value={factorFilter} onChange={setFactorFilter} all="全部因子" options={FACTOR_OPTIONS} style={{ width: 120 }} />}
          <Select value={statusFilter} onChange={setStatusFilter} all="全部状态"
            options={tab === 'plans' ? Object.entries(PLAN_STATUS).map(([v, x]) => ({ v, n: x.n }))
              : tab === 'changes' ? Object.entries(CHANGE_STATUS).map(([v, x]) => ({ v, n: x.n }))
              : Object.entries(CAL_STATUS).map(([v, x]) => ({ v, n: x.n }))}
            style={{ width: 130 }} />
          <Search value={keyword} onChange={setKeyword} placeholder="编号 / 参数 / 点位" />
        </FilterBar>
      </div>

      {tab === 'plans' && (plansSt.loading && !planRows.length ? <Loading st={plansSt} /> : <Table columns={planCols} rows={planRows} selected={focusId} empty="暂无月度生产计划" loading={plansSt.loading} />)}
      {tab === 'changes' && (changesSt.loading && !changeRows.length ? <Loading st={changesSt} /> : <Table columns={changeCols} rows={changeRows} selected={focusId} empty="暂无工艺参数变更记录" loading={changesSt.loading} />)}
      {tab === 'hj355' && (calsSt.loading && !calRows.length ? <Loading st={calsSt} /> : <Table columns={calCols} rows={calRows} selected={focusId} empty="暂无 HJ 355 校准比对记录" loading={calsSt.loading} />)}
    </Card>

    {planDlg && <Modal title="新建污水处理月度生产计划" onClose={() => setPlanDlg(null)} width={600} footer={<>
      <Btn onClick={() => setPlanDlg(null)}>取消</Btn>
      <Btn kind="pri" loading={busy} onClick={submitNewPlan}>提交保存</Btn>
    </>}>
      <div className="biz-grid2">
        <Field label="所属厂站" req><PlantSelect plants={plants} all={false} value={planDlg.plantId} onChange={v => setPlanDlg(x => ({ ...x, plantId: v }))} /></Field>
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

    {changeDlg && <Modal title="发起核心工艺参数变更受控审批" onClose={() => setChangeDlg(null)} width={620} footer={<>
      <Btn onClick={() => setChangeDlg(null)}>取消</Btn>
      <Btn kind="pri" loading={busy} onClick={submitNewChange}>提交审批</Btn>
    </>}>
      <div className="biz-grid2">
        <Field label="所属厂站" req><PlantSelect plants={plants} all={false} value={changeDlg.plantId} onChange={v => setChangeDlg(x => ({ ...x, plantId: v }))} /></Field>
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

    {calDlg && <Modal title="登记 HJ 355-2019 在线仪表校准 / 实际水样比对" onClose={() => setCalDlg(null)} width={600} footer={<>
      <Btn onClick={() => setCalDlg(null)}>取消</Btn>
      <Btn kind="pri" loading={busy} onClick={submitNewCal}>登记并自动判定</Btn>
    </>}>
      <div className="biz-grid2">
        <Field label="所属厂站" req><PlantSelect plants={plants} all={false} value={calDlg.plantId} onChange={v => setCalDlg(x => ({ ...x, plantId: v }))} /></Field>
        <Field label="监测点位" req><Input value={calDlg.monitorPoint} onChange={v => setCalDlg(x => ({ ...x, monitorPoint: v }))} /></Field>
        <Field label="监测因子" req><Select value={calDlg.factorCode} onChange={v => setCalDlg(x => ({ ...x, factorCode: v }))} options={FACTOR_OPTIONS} /></Field>
        <Field label="质控类型" req><Select value={calDlg.calType} onChange={v => setCalDlg(x => ({ ...x, calType: v }))} options={CAL_TYPES} /></Field>
        <Field label="仪器型号"><Input value={calDlg.instrumentModel} onChange={v => setCalDlg(x => ({ ...x, instrumentModel: v }))} placeholder="如 HACH CODmax II" /></Field>
        <Field label="校准日期" req><Input type="date" value={calDlg.calDate} onChange={v => setCalDlg(x => ({ ...x, calDate: v }))} /></Field>
        <Field label="标准液/手工监测值" req><Input type="number" step="0.001" value={calDlg.stdOrLabVal} onChange={v => setCalDlg(x => ({ ...x, stdOrLabVal: v }))} /></Field>
        <Field label="在线仪表实测值" req><Input type="number" step="0.001" value={calDlg.analyzerVal} onChange={v => setCalDlg(x => ({ ...x, analyzerVal: v }))} /></Field>
      </div>
    </Modal>}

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
