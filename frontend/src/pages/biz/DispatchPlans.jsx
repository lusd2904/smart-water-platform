import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, useBiz, usePlants, Card, Tag, Btn, Loading, Table,
  Field, Input, Area, Select, PlantSelect, Modal, Steps, Check, toast, today, fmtT,
} from './kit'
import { exportCsv, NUM_STYLE } from './ReportMonthly'
import './dispatch-plans-t29.css'

const EDIT_PERMISSION = 'order.plan.edit'
const APPROVE_PERMISSION = 'order.plan.approve'
const STATUS_LABEL = {
  draft: '草稿', pending_review: '待审批', countersigning: '待会签', approved: '已审批',
  active: '已生效', rejected: '已驳回', archived: '已归档',
}
const STATUS_COLOR = {
  draft: 'orange', pending_review: 'blue', countersigning: 'purple', approved: 'aqua',
  active: 'green', rejected: 'red', archived: 'gray',
}
const ACTION_LABEL = {
  create: '新建', update: '编辑', revise: '升版', submit: '提交', countersign: '会签',
  approve: '审批', reject: '驳回', activate: '启用', archive: '归档', supersede: '被替代',
}
const DECISION_LABEL = { agree: '同意', approve: '通过', reject: '驳回', create: '创建', update: '更新', submit: '提交', archive: '归档', activate: '启用', supersede: '被替代' }
const VALUE_LABEL = {
  targetLevelM: '目标液位（m）', preDrawMin: '提前时长（分钟）', releaseRateM3H: '放空流量（m³/h）',
  valleyWindow: '谷段窗口', peakReducePct: '峰段减载（%）', valleyBoostPct: '谷段增载（%）',
  pumpSchedule: '泵组时段表', enableLevelM: '启用水位（m）', keepRatePct: '预留库容率（%）',
  drainCurve: '放空曲线', postRainDrainHours: '雨后放空时长（小时）', gateCode: '闸门编号',
  gateName: '闸门名称', gateOpenPct: '闸门开度（%）', bypassFlowM3H: '超越流量（m³/h）',
  bypassRatioPct: '超越比例（%）', maxBypassMin: '最长超越时长（分钟）', emergencyAction: '应急行动',
  n0Baseline: '基准截流倍数', n0Target: '目标截流倍数', weirLevelM: '堰控制水位（m）',
  gateCurve: '闸门开度曲线', note: '说明', maxPlantLoadPct: '厂负荷上限（%）',
  minRiverMarginM: '河道安全余量（m）', checkRiverBacking: '核查河道顶托',
  forbidKeyOverflow: '禁止重点区域溢流', forbidDryWeatherBypass: '旱天禁止超越',
  requireEmergencyDisinfect: '要求应急消毒', requireApprovalReport: '要求环保报备',
}
const SOURCE_LABEL = { measured: '实测', estimated: '估算', seed: '种子', missing: '缺测' }
const number = value => {
  if (value == null || value === '') return '缺测'
  const parsed = Number(value)
  return Number.isFinite(parsed) ? new Intl.NumberFormat('zh-CN', { maximumFractionDigits: 3 }).format(parsed) : '缺测'
}
const text = value => value == null || value === '' ? '—' : String(value)
const csvVal = value => value == null || value === '' ? '--' : String(value)
const csvTime = value => value ? (fmtT(value, true) || '--') : '--'
const time = value => {
  if (!value) return '—'
  const parsed = new Date(value)
  return Number.isNaN(parsed.valueOf()) ? text(value) : parsed.toLocaleString()
}
const statusName = value => STATUS_LABEL[value] || text(value)
const statusTag = value => <Tag c={STATUS_COLOR[value] || 'gray'} dot>{statusName(value)}</Tag>
const sourceName = plan => {
  if (plan?.origin === 'operator') return '人工编制' + (plan?.isDemo ? ' · 演示' : '')
  const source = plan?.source
  const label = SOURCE_LABEL[source] || text(source)
  return label + (plan?.isDemo ? ' · 演示' : '')
}
const asLocalInput = value => {
  if (!value) return ''
  const parsed = new Date(value)
  if (Number.isNaN(parsed.valueOf())) return ''
  return new Date(parsed.getTime() - parsed.getTimezoneOffset() * 60000).toISOString().slice(0, 16)
}
const asRFC3339 = value => value ? new Date(value).toISOString() : null

const formatValue = value => {
  if (value == null) return '缺测'
  if (typeof value === 'number') return number(value)
  if (typeof value === 'boolean') return value ? '是' : '否'
  if (typeof value === 'string') return text(value)
  return JSON.stringify(value, (_k, item) => item == null ? '缺测' : item, 2)
}

const formatWindow = plan => {
  if (!plan?.effectiveFrom && !plan?.effectiveTo) return '未设置生效窗口'
  return `${time(plan?.effectiveFrom)} 至 ${plan?.effectiveTo ? time(plan.effectiveTo) : '长期有效'}`
}

function buildCountersignState(plan, approvals) {
  const required = plan?.countersignList || []
  const deptRecords = {}
  for (const record of approvals || []) {
    if (record.action === 'submit' || record.action === 'create' || record.action === 'revise') {
      for (const key of Object.keys(deptRecords)) delete deptRecords[key]
    }
    if (record.action === 'countersign' && record.department) {
      deptRecords[record.department] = record
    }
  }
  const items = required.map(dept => {
    const rec = deptRecords[dept]
    if (!rec) return { dept, state: 'pending', label: '待会签', color: 'purple', rec: null }
    if (rec.decision === 'agree') return { dept, state: 'agree', label: '已同意', color: 'green', rec }
    return { dept, state: 'reject', label: '已驳回', color: 'red', rec }
  })
  const agreedCount = items.filter(item => item.state === 'agree').length
  const rejectedCount = items.filter(item => item.state === 'reject').length
  return { items, agreedCount, rejectedCount, total: items.length }
}

function buildWorkflowStep(plan) {
  const hasCountersign = (plan?.countersignList?.length ?? 0) > 0
  const items = hasCountersign
    ? [{ n: '编制草稿' }, { n: '部门会签' }, { n: '审批核准' }, { n: '启用生效' }]
    : [{ n: '编制草稿' }, { n: '审批核准' }, { n: '启用生效' }]
  const status = plan?.approvalStatus
  if (status === 'active') return { items, cur: items.length, finished: true }
  if (status === 'approved') return { items, cur: items.length - 1, finished: false }
  if (status === 'pending_review') return { items, cur: hasCountersign ? 2 : 1, finished: false }
  if (status === 'countersigning') return { items, cur: 1, finished: false }
  return { items, cur: 0, finished: false }
}

function buildVersionDiff(currentPlan, basePlan) {
  if (!currentPlan || !basePlan) return []
  const rows = []
  const pushPair = (group, key, label, curRaw, baseRaw) => {
    const curVal = formatValue(curRaw)
    const baseVal = formatValue(baseRaw)
    const changed = curVal !== baseVal
    rows.push({ id: `${group}:${key}`, group, label, curVal, baseVal, changed })
  }

  const curTriggers = currentPlan.triggers || []
  const baseTriggers = basePlan.triggers || []
  const triggerLen = Math.max(curTriggers.length, baseTriggers.length)
  for (let idx = 0; idx < triggerLen; idx += 1) {
    const ct = curTriggers[idx]
    const bt = baseTriggers[idx]
    const label = ct?.label || ct?.metric || bt?.label || bt?.metric || `条件 ${idx + 1}`
    const fmtTrigger = item => item ? `${item.op || ''} ${item.threshold == null ? text(item.textValue) : number(item.threshold)} ${item.unit || ''}`.trim() : '—（未配置）'
    pushPair('触发条件', `trigger-${idx}`, label, ct ? fmtTrigger(ct) : null, bt ? fmtTrigger(bt) : null)
  }

  const targetKeys = Array.from(new Set([
    ...Object.keys(currentPlan.targetValues || {}),
    ...Object.keys(basePlan.targetValues || {}),
  ]))
  for (const key of targetKeys) {
    pushPair('目标值', key, VALUE_LABEL[key] || key, currentPlan.targetValues?.[key], basePlan.targetValues?.[key])
  }

  const constraintKeys = Array.from(new Set([
    ...Object.keys(currentPlan.constraints || {}),
    ...Object.keys(basePlan.constraints || {}),
  ]))
  for (const key of constraintKeys) {
    pushPair('约束条件', key, VALUE_LABEL[key] || key, currentPlan.constraints?.[key], basePlan.constraints?.[key])
  }

  pushPair('生效配置', 'effectiveFrom', '生效开始', currentPlan.effectiveFrom ? time(currentPlan.effectiveFrom) : null, basePlan.effectiveFrom ? time(basePlan.effectiveFrom) : null)
  pushPair('生效配置', 'effectiveTo', '生效结束', currentPlan.effectiveTo ? time(currentPlan.effectiveTo) : null, basePlan.effectiveTo ? time(basePlan.effectiveTo) : null)
  pushPair('生效配置', 'seasonalRule', '季节规则', currentPlan.seasonalRule || null, basePlan.seasonalRule || null)
  pushPair('生效配置', 'countersignList', '会签部门', (currentPlan.countersignList || []).join('、') || null, (basePlan.countersignList || []).join('、') || null)
  return rows
}

function PlanEditor({ plan, plants, types, busy, onClose, onSave }) {
  const [form, setForm] = useState(() => ({
    plantId: plan?.plantId == null ? String(plants[0]?.id ?? '') : String(plan.plantId),
    name: plan?.name || '',
    planType: plan?.planType || types[0]?.type || '',
    targetType: plan?.targetType || types[0]?.targetTypes?.[0] || '',
    targetId: plan?.targetId == null ? '' : String(plan.targetId),
    targetCode: plan?.targetCode || '',
    targetName: plan?.targetName || '',
    triggers: JSON.stringify(plan?.triggers || [], null, 2),
    targetValues: JSON.stringify(plan?.targetValues || {}, null, 2),
    constraints: JSON.stringify(plan?.constraints || {}, null, 2),
    effectiveFrom: asLocalInput(plan?.effectiveFrom),
    effectiveTo: asLocalInput(plan?.effectiveTo),
    seasonalRule: plan?.seasonalRule || '',
    countersignDepts: (plan?.countersignList || []).join(', '),
    remark: plan?.remark || '',
  }))
  const [error, setError] = useState('')
  useEffect(() => {
    if (!form.plantId && plants[0]?.id != null) setForm(current => ({ ...current, plantId: String(plants[0].id) }))
  }, [form.plantId, plants])
  const selectedType = types.find(item => item.type === form.planType)
  const update = (key, value) => setForm(current => ({ ...current, [key]: value }))
  const parseJSON = (key, label, expected) => {
    let parsed
    try { parsed = JSON.parse(form[key]) } catch { throw new Error(label + '须为有效 JSON') }
    if (expected === 'array' && !Array.isArray(parsed)) throw new Error(label + '须为数组')
    if (expected === 'object' && (!parsed || Array.isArray(parsed) || typeof parsed !== 'object')) throw new Error(label + '须为对象')
    return parsed
  }
  const save = () => {
    setError('')
    try {
      if (!form.plantId) throw new Error('请选择厂站')
      if (!form.name.trim()) throw new Error('请填写方案名称')
      if (!form.planType) throw new Error('方案类型尚未从后端加载')
      const targetId = form.targetId.trim() === '' ? null : Number(form.targetId)
      if (targetId !== null && (!Number.isInteger(targetId) || targetId < 0)) throw new Error('目标对象 ID 须为非负整数')
      if (form.effectiveFrom && form.effectiveTo && new Date(form.effectiveTo) <= new Date(form.effectiveFrom)) {
        throw new Error('生效结束时间必须晚于开始时间')
      }
      onSave({
        plantId: Number(form.plantId), name: form.name.trim(), planType: form.planType,
        targetType: form.targetType, targetId: targetId ?? 0, targetCode: form.targetCode.trim(),
        targetName: form.targetName.trim(), triggers: parseJSON('triggers', '触发条件', 'array'),
        targetValues: parseJSON('targetValues', '目标值', 'object'),
        constraints: parseJSON('constraints', '约束', 'object'),
        effectiveFrom: asRFC3339(form.effectiveFrom), effectiveTo: asRFC3339(form.effectiveTo),
        seasonalRule: form.seasonalRule.trim(),
        countersignDepts: form.countersignDepts.split(',').map(value => value.trim()).filter(Boolean),
        remark: form.remark.trim(),
      })
    } catch (cause) {
      setError(cause.message)
    }
  }
  return <Modal title={plan ? '编辑调度方案' : '新建调度方案'} onClose={onClose} width={820} dirty footer={<>
    <Btn disabled={busy} onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={save}>保存草稿</Btn>
  </>}>
    {error && <div role="alert" className="biz-alert biz-err">{error}</div>}
    <div className="dispatch-plans-t29__form">
      <Field label="所属厂站" req><PlantSelect all={false} value={form.plantId} plants={plants} onChange={value => update('plantId', value)} /></Field>
      <Field label="方案名称" req><Input value={form.name} maxLength={128} onChange={value => update('name', value)} /></Field>
      <Field label="方案类型" req><Select value={form.planType} options={types.map(item => ({ v: item.type, n: item.label }))} onChange={value => {
        const next = types.find(item => item.type === value)
        update('planType', value)
        if (next?.targetTypes?.length && !next.targetTypes.includes(form.targetType)) update('targetType', next.targetTypes[0])
      }} /></Field>
      <Field label="目标对象类型"><Select value={form.targetType} all="请选择" options={(selectedType?.targetTypes || []).map(value => ({ v: value, n: value }))} onChange={value => update('targetType', value)} /></Field>
      <Field label="目标对象 ID"><Input type="number" min="0" step="1" value={form.targetId} onChange={value => update('targetId', value)} placeholder="留空表示未指定" /></Field>
      <Field label="目标对象编号"><Input value={form.targetCode} onChange={value => update('targetCode', value)} /></Field>
      <Field label="目标对象名称"><Input value={form.targetName} onChange={value => update('targetName', value)} /></Field>
      <Field label="会签部门" hint="多个部门用逗号分隔"><Input value={form.countersignDepts} onChange={value => update('countersignDepts', value)} /></Field>
      <Field label="生效开始"><Input type="datetime-local" value={form.effectiveFrom} onChange={value => update('effectiveFrom', value)} /></Field>
      <Field label="生效结束"><Input type="datetime-local" value={form.effectiveTo} onChange={value => update('effectiveTo', value)} /></Field>
      <Field label="季节规则"><Input value={form.seasonalRule} onChange={value => update('seasonalRule', value)} /></Field>
      <Field label="触发条件 JSON" req hint="后端要求至少一项触发条件；阈值须按业务方案填写。"><Area rows={5} value={form.triggers} onChange={value => update('triggers', value)} spellCheck="false" /></Field>
      <Field label="目标值 JSON" req hint={selectedType?.requiredNotes || '按方案类型填写后端支持的目标字段。'}><Area rows={6} value={form.targetValues} onChange={value => update('targetValues', value)} spellCheck="false" /></Field>
      <Field label="约束 JSON" req><Area rows={5} value={form.constraints} onChange={value => update('constraints', value)} spellCheck="false" /></Field>
      <Field label="编制说明" full><Area rows={3} maxLength={2000} value={form.remark} onChange={value => update('remark', value)} /></Field>
    </div>
  </Modal>
}

function ActionEditor({ action, plan, countersignSummary, busy, onClose, onSubmit }) {
  const pendingDept = countersignSummary?.items?.find(item => item.state !== 'agree')?.dept
  const [decision, setDecision] = useState(action === 'countersign' ? 'agree' : 'approve')
  const [department, setDepartment] = useState(pendingDept || plan?.countersignList?.[0] || '')
  const [comment, setComment] = useState('')
  const [effectiveFrom, setEffectiveFrom] = useState(asLocalInput(plan?.effectiveFrom))
  const [effectiveTo, setEffectiveTo] = useState(asLocalInput(plan?.effectiveTo))
  const [seasonalRule, setSeasonalRule] = useState(plan?.seasonalRule || '')
  const title = { submit: '提交调度方案', countersign: '会签调度方案', approve: '审批调度方案', activate: '启用调度方案', archive: '归档调度方案' }[action]
  const confirm = () => {
    if (action === 'countersign' && !department) return
    if (action === 'activate' && effectiveFrom && effectiveTo && new Date(effectiveTo) <= new Date(effectiveFrom)) return
    const payload = action === 'countersign'
      ? { department, decision, comment }
      : action === 'approve'
        ? { decision, comment }
        : action === 'activate'
          ? { effectiveFrom: asRFC3339(effectiveFrom), effectiveTo: asRFC3339(effectiveTo), seasonalRule, comment }
          : { comment }
    onSubmit(payload)
  }
  return <Modal title={title} onClose={onClose} width={560} footer={<>
    <Btn disabled={busy} onClick={onClose}>取消</Btn>
    <Btn kind={decision === 'reject' ? 'danger' : 'pri'} loading={busy} disabled={action === 'countersign' && !department} onClick={confirm}>确认{title}</Btn>
  </>}>
    {action === 'countersign' && <>
      {countersignSummary?.total > 0 && <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6, marginBottom: 12 }}>
        {countersignSummary.items.map(item => <Tag key={item.dept} c={item.color} dot>{item.dept} · {item.label}</Tag>)}
      </div>}
      <Field label="会签部门" req>
        {plan?.countersignList?.length
          ? <Select value={department} options={plan.countersignList.map(value => ({ v: value, n: value }))} onChange={setDepartment} />
          : <Input value={department} onChange={setDepartment} />}
      </Field>
      <Field label="会签结论" req><Select value={decision} options={[{ v: 'agree', n: '同意' }, { v: 'reject', n: '驳回' }]} onChange={setDecision} /></Field>
    </>}
    {action === 'approve' && <Field label="审批结论" req><Select value={decision} options={[{ v: 'approve', n: '通过' }, { v: 'reject', n: '驳回' }]} onChange={setDecision} /></Field>}
    {action === 'activate' && <>
      <Field label="生效开始"><Input type="datetime-local" value={effectiveFrom} onChange={setEffectiveFrom} /></Field>
      <Field label="生效结束"><Input type="datetime-local" value={effectiveTo} onChange={setEffectiveTo} /></Field>
      <Field label="季节规则"><Input value={seasonalRule} onChange={setSeasonalRule} /></Field>
      {effectiveFrom && effectiveTo && new Date(effectiveTo) <= new Date(effectiveFrom) && <div className="biz-alert biz-err">生效结束时间必须晚于开始时间。</div>}
    </>}
    <Field label={action === 'archive' ? '归档说明' : '办理意见'}><Area rows={3} value={comment} onChange={setComment} placeholder="选填；驳回时建议说明原因" /></Field>
  </Modal>
}

function ValueList({ title, values }) {
  const entries = values && typeof values === 'object' ? Object.entries(values) : []
  return <div className="dispatch-plans-t29__value-block">
    <h4>{title}</h4>
    {!entries.length ? <div className="biz-muted">—</div> : <dl>{entries.map(([key, value]) => {
      const display = formatValue(value)
      return <div key={key}><dt>{VALUE_LABEL[key] || key}</dt><dd>{display}</dd></div>
    })}</dl>}
  </div>
}

export default function DispatchPlans() {
  const plants = usePlants()
  const { can, me } = useBiz()
  const currentUserID = me?.user?.id
  const canEdit = can(EDIT_PERMISSION)
  const canApprove = can(APPROVE_PERMISSION)
  const [run, busy] = useAct()
  const [plantId, setPlantId] = useState('')
  const [planType, setPlanType] = useState('')
  const [approvalStatus, setApprovalStatus] = useState('')
  const [keyword, setKeyword] = useState('')
  const [selectedId, setSelectedId] = useState('')
  const [editing, setEditing] = useState(null)
  const [action, setAction] = useState('')
  const [actionError, setActionError] = useState('')
  const [compareId, setCompareId] = useState('')
  const [onlyDiff, setOnlyDiff] = useState(false)
  const list = useLoad(() => biz.get('/order/dispatch/plans', { plantId, planType, approvalStatus, keyword }), [plantId, planType, approvalStatus, keyword])
  const detail = useLoad(() => selectedId ? biz.get('/order/dispatch/plans/' + selectedId) : Promise.resolve(null), [selectedId])
  const rows = list.data?.list || []
  const types = list.data?.types || []
  const selected = detail.data?.plan || null
  const versions = detail.data?.versions || []
  const approvals = detail.data?.approvals || []

  useEffect(() => {
    if (!selectedId && rows.length) setSelectedId(String(rows[0].id))
  }, [selectedId, rows])

  useEffect(() => {
    if (!selected || !versions.length) {
      setCompareId('')
      return
    }
    const candidates = versions.filter(item => String(item.id) !== String(selected.id))
    if (!candidates.length) {
      setCompareId('')
      return
    }
    if (candidates.some(item => String(item.id) === compareId)) return
    const activeOther = candidates.find(item => item.isActiveVersion || item.approvalStatus === 'active')
    setCompareId(String((activeOther || candidates[0]).id))
  }, [selected?.id, versions])

  const refresh = async response => {
    const changedPlan = response?.plan || (response?.id != null ? response : null)
    if (changedPlan?.id != null) setSelectedId(String(changedPlan.id))
    list.reload()
    detail.reload()
  }
  const savePlan = async payload => {
    const response = await run(() => editing?.id
      ? biz.put('/order/dispatch/plans/' + editing.id, payload)
      : biz.post('/order/dispatch/plans', payload), editing?.id ? '调度方案已保存' : '调度方案已创建')
    if (response) {
      setEditing(null)
      await refresh(response)
    }
  }
  const revise = async () => {
    if (!selected) return
    const response = await run(() => biz.post('/order/dispatch/plans/' + selected.id + '/revise'), '已创建新版本草稿')
    if (response) await refresh(response)
  }
  const submitAction = async payload => {
    if (!selected || !action) return
    setActionError('')
    const response = await run(() => biz.post('/order/dispatch/plans/' + selected.id + '/' + action, payload).catch(error => {
      setActionError(error.message || '调度方案操作失败')
      throw error
    }), '调度方案操作已完成')
    if (response) {
      setAction('')
      await refresh(response)
    }
  }
  const actionTitle = code => can(code) ? undefined : '无操作权限：缺少 ' + code
  const approvalSummary = plan => plan.approvedBy
    ? text(plan.approvedBy) + ' · ' + time(plan.approvedAt)
    : plan.rejectReason ? '驳回：' + text(plan.rejectReason) : '查看详情记录'
  const typeLabel = plan => types.find(item => item.type === plan.planType)?.label || text(plan.planTypeLabel || plan.planType)
  const operationsDisabled = !selected || busy
  const isSubmitter = selected?.submittedById != null && selected.submittedById !== 0 && selected.submittedById === currentUserID
  const isLastEditor = selected?.lastEditedById != null && selected.lastEditedById !== 0 && selected.lastEditedById === currentUserID
  const approvalBlocked = operationsDisabled || !canApprove || isSubmitter
  const approvalBlockReason = isSubmitter ? '无操作权限：不能审批本人提交的方案' : actionTitle(APPROVE_PERMISSION)
  const approveActionBlocked = approvalBlocked || isLastEditor
  const approveActionReason = isSubmitter
    ? '无操作权限：不能审批本人提交的方案'
    : isLastEditor
      ? '无操作权限：不能审批本人最近编辑的方案'
      : actionTitle(APPROVE_PERMISSION)

  const countersignSummary = useMemo(() => buildCountersignState(selected, approvals), [selected, approvals])
  const workflowStep = useMemo(() => buildWorkflowStep(selected), [selected])
  const compareCandidates = useMemo(() => versions.filter(item => String(item.id) !== String(selected?.id || '')), [versions, selected?.id])
  const comparePlan = useMemo(() => compareCandidates.find(item => String(item.id) === compareId) || null, [compareCandidates, compareId])
  const diffRows = useMemo(() => buildVersionDiff(selected, comparePlan), [selected, comparePlan])
  const changedDiffCount = useMemo(() => diffRows.filter(item => item.changed).length, [diffRows])
  const visibleDiffRows = useMemo(() => onlyDiff ? diffRows.filter(item => item.changed) : diffRows, [diffRows, onlyDiff])

  const plantNameOf = plan => {
    if (plan?.plantName) return plan.plantName
    const found = plants.find(p => String(p.id) === String(plan?.plantId))
    return found?.shortName || found?.name || '--'
  }
  const exportPlansCsv = () => {
    if (!rows.length) return
    exportCsv(
      `水务厂网联调方案台账_${approvalStatus ? statusName(approvalStatus) : '全部状态'}_${today()}.csv`,
      ['方案编号', '方案名称', '方案类型', '所属厂站', '目标对象', '版本', '现行生效', '会签审批状态', '会签部门', '生效开始', '生效结束', '季节规则', '编制人', '提交人ID', '最近编辑人', '审批人', '审批时间', '驳回原因', '数据来源'],
      rows.map(plan => [
        csvVal(plan.code),
        csvVal(plan.name),
        typeLabel(plan) === '—' ? '--' : typeLabel(plan),
        plantNameOf(plan),
        [plan.targetType, plan.targetCode, plan.targetName].filter(Boolean).join(' · ') || '--',
        plan.version == null ? '--' : 'V' + plan.version,
        plan.isActiveVersion ? '是' : '否',
        statusName(plan.approvalStatus) === '—' ? '--' : statusName(plan.approvalStatus),
        (plan.countersignList || []).join('、') || '--',
        csvTime(plan.effectiveFrom),
        csvTime(plan.effectiveTo),
        csvVal(plan.seasonalRule),
        csvVal(plan.createdBy),
        plan.submittedById == null || plan.submittedById === 0 ? '--' : plan.submittedById,
        csvVal(plan.lastEditedBy),
        csvVal(plan.approvedBy),
        csvTime(plan.approvedAt),
        csvVal(plan.rejectReason),
        sourceName(plan) === '—' ? '--' : sourceName(plan),
      ]),
    )
    toast.ok(`已导出 ${rows.length} 条调度方案台账`)
  }
  const exportApprovalsCsv = () => {
    if (!selected || !approvals.length) return
    exportCsv(
      `调度方案会签审批记录_${selected.code || selected.id}_${today()}.csv`,
      ['方案编号', '方案名称', '版本', '办理时间', '动作', '会签部门', '结论', '办理人', '原状态', '新状态', '办理意见'],
      approvals.map(record => [
        csvVal(selected.code),
        csvVal(selected.name),
        selected.version == null ? '--' : 'V' + selected.version,
        csvTime(record.createdAt),
        ACTION_LABEL[record.action] || csvVal(record.action),
        csvVal(record.department),
        DECISION_LABEL[record.decision] || csvVal(record.decision),
        csvVal(record.actorName),
        statusName(record.fromStatus) === '—' ? '--' : statusName(record.fromStatus),
        statusName(record.toStatus) === '—' ? '--' : statusName(record.toStatus),
        csvVal(record.comment),
      ]),
    )
    toast.ok(`已导出 ${approvals.length} 条审批记录`)
  }

  return <div className="dispatch-plans-t29">
    <div className="dispatch-plans-t29__header">
      <div><h2>调度方案管理</h2><p>方案状态、会签进度、审批职责分离与版本对照以服务端返回为准。</p></div>
      <div className="dispatch-plans-t29__toolbar">
        <PlantSelect value={plantId} onChange={setPlantId} plants={plants} />
        <Select value={planType} all="全部方案类型" options={types.map(item => ({ v: item.type, n: item.label }))} onChange={setPlanType} />
        <Select value={approvalStatus} all="全部状态" options={Object.entries(STATUS_LABEL).map(([v, n]) => ({ v, n }))} onChange={setApprovalStatus} />
        <Input value={keyword} onChange={setKeyword} placeholder="方案名称 / 编号" aria-label="方案关键字" />
        <Btn sm icon="file" disabled={!rows.length || busy} onClick={exportPlansCsv}>导出 CSV</Btn>
        <Btn sm loading={list.loading} disabled={busy} onClick={list.reload}>刷新</Btn>
        <Btn kind="pri" disabled={!canEdit || busy} title={actionTitle(EDIT_PERMISSION)} onClick={() => setEditing({})}>新建方案</Btn>
      </div>
    </div>
    {(!canEdit || !canApprove) && <div className="dispatch-plans-t29__permission biz-alert biz-warn">
      {!canEdit && <span>缺少 {EDIT_PERMISSION}：编制、编辑、升版、提交和归档按钮已置灰。</span>}
      {!canApprove && <span>缺少 {APPROVE_PERMISSION}：会签、审批和启用按钮已置灰。</span>}
    </div>}
    {list.error && <div role="alert" className="biz-alert biz-err">读取方案失败：{list.error}</div>}
    {actionError && <div role="alert" className="dispatch-plans-t29__action-error biz-alert biz-err">{actionError}</div>}
    <div className="dispatch-plans-t29__body">
      <section className="dispatch-plans-t29__list">
        <Card title="方案列表" sub={<span style={NUM_STYLE}>共 {text(list.data?.total)} 项</span>} flush bodyStyle={{ minHeight: 0 }} ext={<div style={{ display: 'flex', flexWrap: 'wrap', gap: 4 }}>
          <button type="button" className={'biz-chip-f' + (!approvalStatus ? ' biz-on' : '')} style={{ height: 26, padding: '0 9px', fontSize: 12 }} onClick={() => setApprovalStatus('')}>全部</button>
          {Object.entries(STATUS_LABEL).map(([v, n]) => (
            <button key={v} type="button" className={'biz-chip-f' + (approvalStatus === v ? ' biz-on' : '')} style={{ height: 26, padding: '0 9px', fontSize: 12 }} onClick={() => setApprovalStatus(cur => cur === v ? '' : v)}>{n}</button>
          ))}
        </div>}>
          {!list.data ? <Loading st={list} /> : <Table rows={rows} loading={list.loading} maxH="calc(100vh - 430px)"
            empty="当前筛选条件下没有调度方案" selected={selectedId ? Number(selectedId) : undefined} onRow={plan => setSelectedId(String(plan.id))}
            columns={[
              { k: 'code', t: '方案编号', w: 150, r: plan => <span style={NUM_STYLE}>{text(plan.code)}</span> },
              { k: 'name', t: '方案名称', w: 190, r: plan => <><b>{text(plan.name)}</b><div className="dispatch-plans-t29__subtext">{typeLabel(plan)}{plan.isActiveVersion ? ' · 当前生效版本' : ''}</div></> },
              { k: 'approvalStatus', t: '会签审批状态', w: 112, r: plan => statusTag(plan.approvalStatus) },
              { k: 'version', t: '版本', w: 72, num: true, r: plan => <span style={NUM_STYLE}>{plan.version == null ? '缺测' : 'V' + number(plan.version)}</span> },
              { k: 'createdBy', t: '编制人', w: 110, r: plan => text(plan.createdBy) },
              { k: 'submittedById', t: '提交人', w: 110, num: true, r: plan => <span style={NUM_STYLE}>{plan.submittedById === 0 ? '提交人未知' : text(plan.submittedById)}</span> },
              { k: 'approval', t: '审批记录', w: 180, r: plan => <span className="dispatch-plans-t29__approval-brief" style={NUM_STYLE}>{approvalSummary(plan)}</span> },
              { k: 'op', t: '操作', w: 84, r: plan => <Btn sm kind="link" onClick={event => { event.stopPropagation(); setSelectedId(String(plan.id)) }}>查看</Btn> },
            ]} />}
        </Card>
      </section>
      <section className="dispatch-plans-t29__detail">
        <Card title={selected ? text(selected.name) : '方案详情'} sub={selected ? <span style={NUM_STYLE}>{text(selected.code)}</span> : '选择一项方案查看版本与审批记录'} flush bodyStyle={{ minHeight: 0 }}>
          {selectedId && detail.loading && !detail.data ? <Loading st={detail} /> : detail.error ? <div role="alert" className="biz-alert biz-err">读取方案详情失败：{detail.error}</div> : !selected ? <div className="dispatch-plans-t29__empty">请选择方案查看详情。</div> : <div className="dispatch-plans-t29__detail-scroll">
            <div style={{ padding: '10px 12px', border: '1px solid #e2eaf2', borderRadius: 10, background: '#f8fbfe' }}>
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, flexWrap: 'wrap', marginBottom: 10 }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                  {statusTag(selected.approvalStatus)}
                  <Tag c={selected.isActiveVersion ? 'green' : 'blue'}><span style={NUM_STYLE}>V{selected.version == null ? '缺测' : number(selected.version)}{selected.isActiveVersion ? ' · 现行生效' : ''}</span></Tag>
                  <Tag c="gray">{typeLabel(selected)}</Tag>
                </div>
                <span style={{ fontSize: 12, color: '#64748b', ...NUM_STYLE }}>生效窗口：{formatWindow(selected)}</span>
              </div>
              <Steps items={workflowStep.items} cur={workflowStep.cur} finished={workflowStep.finished} />
              {countersignSummary.total > 0 && <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap', paddingTop: 6, borderTop: '1px dashed #dbe5f0' }}>
                <span style={{ fontSize: 12, color: '#475569', fontWeight: 600, ...NUM_STYLE }}>
                  部门会签进度（{countersignSummary.agreedCount}/{countersignSummary.total} 同意）：
                </span>
                {countersignSummary.items.map(item => <Tag key={item.dept} c={item.color} dot title={item.rec ? `${item.rec.actorName} · ${time(item.rec.createdAt)}` : '待该部门会签'}>
                  {item.dept} · {item.label}
                </Tag>)}
              </div>}
            </div>
            <div className="dispatch-plans-t29__facts">
              <div><span>状态</span>{statusTag(selected.approvalStatus)}</div>
              <div><span>版本</span><b style={NUM_STYLE}>{selected.version == null ? '缺测' : 'V' + number(selected.version)}</b></div>
              <div><span>编制人</span><b>{text(selected.createdBy)}</b></div>
              <div><span>提交人</span><b style={NUM_STYLE}>{selected.submittedById === 0 ? '提交人未知' : text(selected.submittedById)}</b></div>
              <div><span>最近编辑人</span><b>{text(selected.lastEditedBy)}</b></div>
              <div><span>审批人</span><b>{text(selected.approvedBy)}</b></div>
              <div><span>数据来源</span><b>{sourceName(selected)}</b></div>
              <div><span>数据时间（asOf）</span><b style={NUM_STYLE}>{time(selected.asOf)}</b></div>
            </div>
            {selected.rejectReason && <div className="biz-alert biz-err">驳回原因：{text(selected.rejectReason)}</div>}
            <div className="dispatch-plans-t29__actions">
              <Btn sm disabled={operationsDisabled || !canEdit} title={actionTitle(EDIT_PERMISSION)} onClick={() => setEditing(selected)}>编辑</Btn>
              <Btn sm disabled={operationsDisabled || !canEdit} title={actionTitle(EDIT_PERMISSION)} onClick={revise}>升版</Btn>
              <Btn sm kind="pri" disabled={operationsDisabled || !canEdit} title={actionTitle(EDIT_PERMISSION)} onClick={() => setAction('submit')}>提交</Btn>
              <Btn sm disabled={approvalBlocked} title={approvalBlockReason} onClick={() => setAction('countersign')}>会签</Btn>
              <Btn sm kind="ok" disabled={approveActionBlocked} title={approveActionReason} onClick={() => setAction('approve')}>审批</Btn>
              <Btn sm kind="ok" disabled={approvalBlocked} title={approvalBlockReason} onClick={() => setAction('activate')}>启用</Btn>
              <Btn sm kind="danger" disabled={operationsDisabled || !canEdit} title={actionTitle(EDIT_PERMISSION)} onClick={() => setAction('archive')}>归档</Btn>
            </div>
            {isSubmitter && <div className="biz-alert biz-warn">职责分离：不能审批本人提交的方案（提交人 ID {selected.submittedById}）。</div>}
            {!isSubmitter && isLastEditor && <div className="biz-alert biz-warn">职责分离：不能审批本人最近编辑的方案（最近编辑人 {text(selected.lastEditedBy)}）。</div>}

            <div className="dispatch-plans-t29__section" style={{ border: '1px solid #dbe5f0', borderRadius: 10, padding: 10, background: '#fff' }}>
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, flexWrap: 'wrap', marginBottom: 8 }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                  <h4 style={{ margin: 0 }}>版本对照卡片</h4>
                  {comparePlan && <Tag c={changedDiffCount > 0 ? 'orange' : 'green'}>
                    {changedDiffCount > 0 ? `${changedDiffCount} 项参数变化` : '参数完全一致'}
                  </Tag>}
                </div>
                {compareCandidates.length > 0 && <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                  <Check checked={onlyDiff} onChange={setOnlyDiff}>仅看差异项</Check>
                  <Select value={compareId} onChange={setCompareId} options={compareCandidates.map(item => ({
                    v: String(item.id),
                    n: `对照 V${item.version == null ? '缺测' : number(item.version)}（${statusName(item.approvalStatus)}${item.isActiveVersion ? ' · 现行' : ''}）`,
                  }))} />
                </div>}
              </div>
              {!comparePlan ? <div className="biz-muted" style={{ fontSize: 12 }}>当前方案仅有 1 个版本（V{selected.version == null ? '缺测' : number(selected.version)}）；点击“升版”创建新版本后，可在此进行跨版本对照。</div> : <>
                <div style={{ display: 'grid', gridTemplateColumns: 'repeat(2, minmax(0, 1fr))', gap: 8, marginBottom: 8 }}>
                  <div style={{ padding: '8px 10px', borderRadius: 8, border: '1px solid #bfdbfe', background: '#eff6ff', fontSize: 12 }}>
                    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6, marginBottom: 4 }}>
                      <b>当前查看：V{selected.version == null ? '缺测' : number(selected.version)}</b>
                      {statusTag(selected.approvalStatus)}
                    </div>
                    <div className="biz-muted">编制：{text(selected.createdBy)} · 审批：{text(selected.approvedBy)}</div>
                    <div className="biz-muted">窗口：{formatWindow(selected)}</div>
                  </div>
                  <div style={{ padding: '8px 10px', borderRadius: 8, border: '1px solid #e2e8f0', background: '#f8fafc', fontSize: 12 }}>
                    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6, marginBottom: 4 }}>
                      <b>对照基准：V{comparePlan.version == null ? '缺测' : number(comparePlan.version)}</b>
                      <div style={{ display: 'flex', alignItems: 'center', gap: 4 }}>
                        {statusTag(comparePlan.approvalStatus)}
                        <Btn sm kind="link" onClick={() => setSelectedId(String(comparePlan.id))}>切换</Btn>
                      </div>
                    </div>
                    <div className="biz-muted">编制：{text(comparePlan.createdBy)} · 审批：{text(comparePlan.approvedBy)}</div>
                    <div className="biz-muted">窗口：{formatWindow(comparePlan)}</div>
                  </div>
                </div>
                <Table rowKey="id" rows={visibleDiffRows} maxH="210px" empty={onlyDiff ? '当前版本与对照版本参数无差异' : '暂无可对照参数'} columns={[
                  { k: 'group', t: '维度', w: 80 },
                  { k: 'label', t: '指标 / 约束项', w: 128 },
                  { k: 'baseVal', t: `V${comparePlan.version == null ? '缺测' : number(comparePlan.version)} 值`, num: true, r: item => <span style={NUM_STYLE}>{item.baseVal}</span> },
                  { k: 'curVal', t: `V${selected.version == null ? '缺测' : number(selected.version)} 值`, num: true, r: item => <span style={{ ...NUM_STYLE, ...(item.changed ? { color: '#b45309', fontWeight: 600 } : undefined) }}>{item.curVal}</span> },
                  { k: 'changed', t: '变化', w: 72, r: item => item.changed ? <Tag c="orange">已变更</Tag> : <Tag c="gray">一致</Tag> },
                ]} />
              </>}
            </div>

            <ValueList title="触发条件" values={selected.triggers?.map(item => ({
              指标: item.label || item.metric, 比较: item.op,
              阈值: item.threshold == null ? item.textValue : number(item.threshold), 单位: item.unit,
            })) || []} />
            <ValueList title="目标值" values={selected.targetValues} />
            <ValueList title="约束条件" values={selected.constraints} />
            <div className="dispatch-plans-t29__section">
              <h4>版本记录</h4>
              <Table rows={versions} maxH="170px" empty="暂无版本记录" columns={[
                { k: 'version', t: '版本', w: 86, r: version => <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4, ...NUM_STYLE }}>
                  <b>{version.version == null ? '缺测' : 'V' + number(version.version)}</b>
                  {String(version.id) === String(selected.id) && <Tag c="blue">当前</Tag>}
                  {version.isActiveVersion && <Tag c="green">现行</Tag>}
                </span> },
                { k: 'approvalStatus', t: '状态', w: 88, r: version => statusTag(version.approvalStatus) },
                { k: 'createdBy', t: '编制人', w: 96, r: version => text(version.createdBy) },
                { k: 'createdAt', t: '创建时间', w: 145, r: version => <span style={NUM_STYLE}>{time(version.createdAt)}</span> },
                { k: 'id', t: '打开', w: 60, r: version => <Btn sm kind="link" onClick={() => setSelectedId(String(version.id))}>查看</Btn> },
              ]} />
            </div>
            <div className="dispatch-plans-t29__section">
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, marginBottom: 6 }}>
                <h4 style={{ margin: 0 }}>审批记录</h4>
                <Btn sm icon="file" disabled={!approvals.length} onClick={exportApprovalsCsv}>导出审批台账 CSV</Btn>
              </div>
              <Table rows={approvals} maxH="190px" empty="暂无审批记录" columns={[
                { k: 'createdAt', t: '时间', w: 145, r: record => <span style={NUM_STYLE}>{time(record.createdAt)}</span> },
                { k: 'action', t: '动作', w: 78, r: record => ACTION_LABEL[record.action] || text(record.action) },
                { k: 'department', t: '部门', w: 90, r: record => text(record.department) },
                { k: 'decision', t: '结论', w: 72, r: record => DECISION_LABEL[record.decision] || text(record.decision) },
                { k: 'actorName', t: '办理人', w: 100, r: record => text(record.actorName) },
                { k: 'status', t: '状态变化', w: 155, r: record => `${statusName(record.fromStatus)} → ${statusName(record.toStatus)}` },
                { k: 'comment', t: '办理意见', w: 200, r: record => text(record.comment) },
              ]} />
            </div>
          </div>}
        </Card>
      </section>
    </div>
    {editing && <PlanEditor key={editing.id || 'new'} plan={editing.id ? editing : null} plants={plants} types={types} busy={busy} onClose={() => setEditing(null)} onSave={savePlan} />}
    {action && selected && <ActionEditor key={action + ':' + selected.id} action={action} plan={selected} countersignSummary={countersignSummary} busy={busy} onClose={() => setAction('')} onSubmit={submitAction} />}
  </div>
}
