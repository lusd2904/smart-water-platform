import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, toast, fmtN, fmtT,
  Tabs, Card, Table, Stat, Tag, Btn, FilterBar, PlantSelect, Modal, Field, Input, Select, Area,
} from './kit'

const ROOT = '/t85-ai-voice'

const TABS = [
  { k: 'scripts', n: '话术双签与配额' },
  { k: 'tasks', n: '防扰民外呼任务' },
  { k: 'complaints', n: '市民投诉与熔断' },
  { k: 'resumes', n: '熔断整改复呼审批' },
]

const SCENE_OPTIONS = [
  { v: '停水抢修通知', n: '停水抢修通知（仅 08:00-21:59）' },
  { v: '水费账单提醒', n: '水费账单提醒（仅 08:00-21:59）' },
  { v: '水质公开回访', n: '水质公开回访（仅 08:00-21:59）' },
  { v: '应急防汛叫应', n: '应急防汛叫应（允许全天候 00:00-23:59）' },
]

const SEVERITY_OPTIONS = [
  { v: '一般建议', n: '一般建议（记录留痕，不触发停呼）' },
  { v: '重大骚扰或幻觉', n: '重大骚扰或幻觉（原子熔断停呼）' },
]

const STATUS_COLOR = {
  待审签: 'orange',
  已生效: 'green',
  投诉熔断停呼: 'red',
  已驳回: 'gray',
  已下发: 'blue',
  已取消: 'gray',
  待核查: 'orange',
  已核销闭环: 'green',
  待审批: 'orange',
  已核准复呼: 'green',
}

const SEVERITY_COLOR = {
  一般建议: 'blue',
  重大骚扰或幻觉: 'red',
}

const SCENE_COLOR = {
  停水抢修通知: 'orange',
  水费账单提醒: 'blue',
  水质公开回访: 'purple',
  应急防汛叫应: 'red',
}

const statusTag = s => <Tag c={STATUS_COLOR[s] || 'gray'} dot>{s || '未知状态'}</Tag>
const severityTag = s => <Tag c={SEVERITY_COLOR[s] || 'gray'}>{s || '--'}</Tag>
const sceneTag = s => <Tag c={SCENE_COLOR[s] || 'blue'}>{s || '--'}</Tag>
const listOf = st => st.data?.list || []
const safeNum = v => {
  const n = Number(v)
  return Number.isFinite(n) ? n : 0
}

function parseRequiredNum(raw, label, { integer = true, min = 1, max = Number.POSITIVE_INFINITY } = {}) {
  const s = String(raw ?? '').trim()
  if (!s) {
    toast.err(`请填写${label}`)
    return null
  }
  const n = Number(s)
  if (!Number.isFinite(n)) {
    toast.err(`${label}必须为有效数字`)
    return null
  }
  if (integer && !Number.isInteger(n)) {
    toast.err(`${label}必须为整数`)
    return null
  }
  if (n < min || n > max) {
    const rangeMsg = Number.isFinite(max) ? `${min} 至 ${max}` : `不小于 ${min}`
    toast.err(`${label}必须在 ${rangeMsg} 范围内`)
    return null
  }
  return n
}

function toLocalDateTimeInput(date) {
  const d = new Date(date)
  if (Number.isNaN(d.getTime())) return ''
  const pad = n => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

function parseDateTimeIso(raw, label, required = false) {
  const s = String(raw ?? '').trim()
  if (!s) {
    if (required) {
      toast.err(`请选择${label}`)
      return undefined
    }
    return null
  }
  const d = new Date(s)
  if (Number.isNaN(d.getTime())) {
    toast.err(`${label}时间格式无效`)
    return undefined
  }
  return d.toISOString()
}

function fmtHourWindow(h) {
  const n = Number(h)
  if (!Number.isInteger(n) || n < 0 || n > 23) return '--'
  const hh = String(n).padStart(2, '0')
  return `${hh}:00-${hh}:59`
}

function initScriptForm(plantId = '') {
  return {
    plantId,
    scriptCode: '',
    sceneType: '停水抢修通知',
    dailyCap: '500',
    content: '',
  }
}

function initTaskForm(plantId = '', scriptId = '') {
  return {
    plantId,
    scriptId,
    taskNo: '',
    targetCount: '',
    callWindowHour: '10',
    scheduledAt: toLocalDateTimeInput(new Date()),
  }
}

function initComplaintForm(plantId = '', scriptId = '', taskId = '') {
  return {
    plantId,
    scriptId,
    taskId,
    complaintNo: '',
    severity: '重大骚扰或幻觉',
    reportedAt: toLocalDateTimeInput(new Date()),
    detail: '',
  }
}

function initResumeForm(plantId = '', scriptId = '') {
  return {
    plantId,
    scriptId,
    reqNo: '',
    rectifyNote: '',
  }
}

export default function AiVoiceCallOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('scripts')
  const [tick, setTick] = useState(0)
  const [modal, setModal] = useState('')

  const [scriptForm, setScriptForm] = useState(() => initScriptForm(''))
  const [taskForm, setTaskForm] = useState(() => initTaskForm('', ''))
  const [complaintForm, setComplaintForm] = useState(() => initComplaintForm('', '', ''))
  const [resumeForm, setResumeForm] = useState(() => initResumeForm('', ''))

  const [scriptReviewTarget, setScriptReviewTarget] = useState(null)
  const [scriptReviewMode, setScriptReviewMode] = useState('approve')
  const [scriptReviewNote, setScriptReviewNote] = useState('')

  const [closeTarget, setCloseTarget] = useState(null)
  const [closeNote, setCloseNote] = useState('')

  const [resumeReviewTarget, setResumeReviewTarget] = useState(null)
  const [resumeReviewMode, setResumeReviewMode] = useState('approve')
  const [resumeReviewNote, setResumeReviewNote] = useState('')

  const [run, busy] = useAct()
  const params = useMemo(() => (plantId ? { plantId } : {}), [plantId])

  const scriptsSt = useLoad(() => biz.get(ROOT + '/scripts', params), [plantId, tick])
  const tasksSt = useLoad(() => biz.get(ROOT + '/tasks', params), [plantId, tick])
  const complaintsSt = useLoad(() => biz.get(ROOT + '/complaints', params), [plantId, tick])
  const resumesSt = useLoad(() => biz.get(ROOT + '/resumes', params), [plantId, tick])

  const scripts = listOf(scriptsSt)
  const tasks = listOf(tasksSt)
  const complaints = listOf(complaintsSt)
  const resumes = listOf(resumesSt)

  const scriptMap = useMemo(() => new Map(scripts.map(s => [s.id, s])), [scripts])
  const taskMap = useMemo(() => new Map(tasks.map(t => [t.id, t])), [tasks])

  const defaultPlantId = String(plantId || plants[0]?.id || '')

  useEffect(() => {
    if (!modal || !defaultPlantId) return
    if (modal === 'script' && !scriptForm.plantId) {
      setScriptForm(f => (f.plantId ? f : { ...f, plantId: defaultPlantId }))
    } else if (modal === 'task' && !taskForm.plantId) {
      setTaskForm(f => (f.plantId ? f : { ...f, plantId: defaultPlantId }))
    } else if (modal === 'complaint' && !complaintForm.plantId) {
      setComplaintForm(f => (f.plantId ? f : { ...f, plantId: defaultPlantId }))
    } else if (modal === 'resume' && !resumeForm.plantId) {
      setResumeForm(f => (f.plantId ? f : { ...f, plantId: defaultPlantId }))
    }
  }, [modal, defaultPlantId, scriptForm.plantId, taskForm.plantId, complaintForm.plantId, resumeForm.plantId])
  const refresh = () => setTick(n => n + 1)

  const closeModal = () => {
    setModal('')
    setScriptReviewTarget(null)
    setScriptReviewNote('')
    setCloseTarget(null)
    setCloseNote('')
    setResumeReviewTarget(null)
    setResumeReviewNote('')
  }

  const execAndRefresh = async (fn, okMsg, closeAfter = true) => {
    const ok = await run(fn, okMsg)
    if (ok) {
      if (closeAfter) closeModal()
      refresh()
    }
  }

  const activeScriptCount = scripts.filter(s => s.status === '已生效').length
  const trippedScriptCount = scripts.filter(s => s.status === '投诉熔断停呼').length
  const openComplaintCount = complaints.filter(c => c.status === '待核查').length
  const pendingResumeCount = resumes.filter(r => r.status === '待审批').length
  const totalUsedToday = scripts.reduce((acc, s) => acc + safeNum(s.usedToday), 0)
  const loadErr = [scriptsSt, tasksSt, complaintsSt, resumesSt].find(s => s.error)

  const activeScriptOptions = useMemo(() => ([
    { v: '', n: '请选择已生效话术模板' },
    ...scripts
      .filter(s => s.status === '已生效' && (!taskForm.plantId || String(s.plantId) === String(taskForm.plantId)))
      .map(s => ({
        v: String(s.id),
        n: `${s.scriptCode} · ${s.sceneType}（剩余配额 ${Math.max(0, safeNum(s.dailyCap) - safeNum(s.usedToday))}/${safeNum(s.dailyCap)}）`,
      })),
  ]), [scripts, taskForm.plantId])

  const complaintScriptOptions = useMemo(() => ([
    { v: '', n: '请选择关联话术模板' },
    ...scripts
      .filter(s => (s.status === '已生效' || s.status === '投诉熔断停呼') && (!complaintForm.plantId || String(s.plantId) === String(complaintForm.plantId)))
      .map(s => ({
        v: String(s.id),
        n: `${s.scriptCode} · ${s.sceneType}（${s.status}）`,
      })),
  ]), [scripts, complaintForm.plantId])

  const complaintTaskOptions = useMemo(() => ([
    { v: '', n: '不绑定具体外呼任务（选填）' },
    ...tasks
      .filter(t => (!complaintForm.plantId || String(t.plantId) === String(complaintForm.plantId))
        && (!complaintForm.scriptId || String(t.scriptId) === String(complaintForm.scriptId)))
      .map(t => ({
        v: String(t.id),
        n: `${t.taskNo} · ${fmtHourWindow(t.callWindowHour)}（${safeNum(t.targetCount)} 户）`,
      })),
  ]), [tasks, complaintForm.plantId, complaintForm.scriptId])

  const trippedScriptOptions = useMemo(() => ([
    { v: '', n: '请选择投诉熔断停呼话术' },
    ...scripts
      .filter(s => s.status === '投诉熔断停呼' && (!resumeForm.plantId || String(s.plantId) === String(resumeForm.plantId)))
      .map(s => ({
        v: String(s.id),
        n: `${s.scriptCode} · ${s.sceneType}（熔断人：${s.lastLocker || '--'}）`,
      })),
  ]), [scripts, resumeForm.plantId])

  const openScriptReview = (row, mode) => {
    setScriptReviewTarget(row)
    setScriptReviewMode(mode)
    setScriptReviewNote('')
    setModal('scriptReview')
  }

  const openTaskForScript = row => {
    setTaskForm(initTaskForm(String(row.plantId), String(row.id)))
    setModal('task')
  }

  const openComplaintForScript = row => {
    setComplaintForm(initComplaintForm(String(row.plantId), String(row.id), ''))
    setModal('complaint')
  }

  const openResumeForScript = row => {
    setResumeForm(initResumeForm(String(row.plantId), String(row.id)))
    setModal('resume')
  }

  const openCloseComplaint = row => {
    setCloseTarget(row)
    setCloseNote('')
    setModal('closeComplaint')
  }

  const openResumeReview = (row, mode) => {
    setResumeReviewTarget(row)
    setResumeReviewMode(mode)
    setResumeReviewNote('')
    setModal('resumeReview')
  }

  const scriptCols = [
    { k: 'scriptCode', t: '话术编码', r: r => r.scriptCode || '--' },
    { k: 'sceneType', t: '外呼场景', r: r => sceneTag(r.sceneType) },
    {
      k: 'content',
      t: '话术正文摘要',
      r: r => (
        <span title={r.content || ''}>
          {r.content && r.content.length > 36 ? `${r.content.slice(0, 36)}…` : (r.content || '--')}
        </span>
      ),
    },
    { k: 'charLen', t: '字数', num: true, r: r => `${safeNum(r.charLen)} 字` },
    {
      k: 'quota',
      t: '当日配额（已用/上限）',
      num: true,
      r: r => `${fmtN(safeNum(r.usedToday), 0)} / ${fmtN(safeNum(r.dailyCap), 0)}`,
    },
    { k: 'creator', t: '创建人', r: r => r.creator || '--' },
    { k: 'approver', t: '审签人', r: r => r.approver || '--' },
    { k: 'approvedAt', t: '审签时间', r: r => fmtT(r.approvedAt) },
    {
      k: 'lastLock',
      t: '最近熔断记录',
      r: r => (r.lastLockAt ? `${r.lastLocker || '--'} · ${fmtT(r.lastLockAt)}` : '--'),
    },
    { k: 'status', t: '状态', r: r => statusTag(r.status) },
    {
      k: 'op',
      t: '操作',
      r: r => (
        <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
          {r.status === '待审签' && (
            <>
              <Btn sm kind="ok" loading={busy} onClick={() => openScriptReview(r, 'approve')}>审签生效</Btn>
              <Btn sm kind="danger" loading={busy} onClick={() => openScriptReview(r, 'reject')}>驳回</Btn>
            </>
          )}
          {r.status === '已生效' && (
            <>
              <Btn sm kind="pri" onClick={() => openTaskForScript(r)}>下发外呼</Btn>
              <Btn sm kind="danger" onClick={() => openComplaintForScript(r)}>登记投诉</Btn>
            </>
          )}
          {r.status === '投诉熔断停呼' && (
            <>
              <Btn sm kind="pri" onClick={() => openResumeForScript(r)}>提交复呼</Btn>
              <Btn sm kind="danger" onClick={() => openComplaintForScript(r)}>追加投诉</Btn>
            </>
          )}
          {r.status === '已驳回' && <span className="biz-muted">--</span>}
        </div>
      ),
    },
  ]

  const taskCols = [
    { k: 'taskNo', t: '外呼任务单号', r: r => r.taskNo || '--' },
    {
      k: 'scriptId',
      t: '关联话术',
      r: r => {
        const s = scriptMap.get(r.scriptId)
        return s ? `${s.scriptCode}（${s.sceneType}）` : `#${safeNum(r.scriptId)}`
      },
    },
    { k: 'targetCount', t: '目标户数', num: true, r: r => fmtN(safeNum(r.targetCount), 0) },
    {
      k: 'callWindowHour',
      t: '拨打时段',
      r: r => {
        const night = safeNum(r.callWindowHour) < 8 || safeNum(r.callWindowHour) > 21
        return <Tag c={night ? 'red' : 'blue'}>{fmtHourWindow(r.callWindowHour)}</Tag>
      },
    },
    { k: 'scheduledAt', t: '计划下发时间', r: r => fmtT(r.scheduledAt) },
    { k: 'creator', t: '下发人', r: r => r.creator || '--' },
    { k: 'status', t: '状态', r: r => statusTag(r.status) },
  ]

  const complaintCols = [
    { k: 'complaintNo', t: '投诉单号', r: r => r.complaintNo || '--' },
    {
      k: 'scriptId',
      t: '关联话术',
      r: r => scriptMap.get(r.scriptId)?.scriptCode || `#${safeNum(r.scriptId)}`,
    },
    {
      k: 'taskId',
      t: '关联任务单',
      r: r => (r.taskId ? (taskMap.get(r.taskId)?.taskNo || `#${safeNum(r.taskId)}`) : '--'),
    },
    { k: 'severity', t: '严重级别', r: r => severityTag(r.severity) },
    { k: 'detail', t: '市民投诉详情', r: r => r.detail || '--' },
    { k: 'reporter', t: '上报人', r: r => r.reporter || '--' },
    { k: 'reportedAt', t: '上报时间', r: r => fmtT(r.reportedAt) },
    { k: 'closer', t: '核销人', r: r => r.closer || '--' },
    { k: 'closedAt', t: '闭环时间', r: r => fmtT(r.closedAt) },
    { k: 'status', t: '状态', r: r => statusTag(r.status) },
    {
      k: 'op',
      t: '操作',
      r: r => (
        r.status === '待核查'
          ? <Btn sm kind="ok" loading={busy} onClick={() => openCloseComplaint(r)}>异人核销闭环</Btn>
          : <span className="biz-muted">--</span>
      ),
    },
  ]

  const resumeCols = [
    { k: 'reqNo', t: '复呼审批单号', r: r => r.reqNo || '--' },
    {
      k: 'scriptId',
      t: '关联熔断话术',
      r: r => {
        const s = scriptMap.get(r.scriptId)
        return s ? `${s.scriptCode}（${s.status}）` : `#${safeNum(r.scriptId)}`
      },
    },
    { k: 'rectifyNote', t: '整改复呼说明', r: r => r.rectifyNote || '--' },
    { k: 'creator', t: '申请人', r: r => r.creator || '--' },
    { k: 'approver', t: '三方审批人', r: r => r.approver || '--' },
    { k: 'approvedAt', t: '审批时间', r: r => fmtT(r.approvedAt) },
    { k: 'reviewNote', t: '审批意见', r: r => r.reviewNote || '--' },
    { k: 'status', t: '状态', r: r => statusTag(r.status) },
    {
      k: 'op',
      t: '操作',
      r: r => (
        r.status === '待审批'
          ? (
            <div style={{ display: 'flex', gap: 6 }}>
              <Btn sm kind="ok" loading={busy} onClick={() => openResumeReview(r, 'approve')}>三方核准复呼</Btn>
              <Btn sm kind="danger" loading={busy} onClick={() => openResumeReview(r, 'reject')}>驳回</Btn>
            </div>
          )
          : <span className="biz-muted">--</span>
      ),
    },
  ]

  const liveCharCount = [...scriptForm.content.trim()].length
  const liveCharValid = liveCharCount >= 20 && liveCharCount <= 500
  const selectedTaskScript = scriptMap.get(Number(taskForm.scriptId))

  const submitScript = async () => {
    const pid = parseRequiredNum(scriptForm.plantId, '归属厂站', { integer: true, min: 1 })
    if (pid === null) return
    const scriptCode = scriptForm.scriptCode.trim()
    if (!scriptCode) { toast.err('请填写话术编码'); return }
    const content = scriptForm.content.trim()
    const contentLen = [...content].length
    if (contentLen < 20 || contentLen > 500) {
      toast.err('话术正文字符数必须在 20 至 500 字之间')
      return
    }
    const dailyCap = parseRequiredNum(scriptForm.dailyCap, '当日外呼配额上限', { integer: true, min: 1 })
    if (dailyCap === null) return

    // 严禁发送 charLen，由服务端按 utf8.RuneCountInString 强制核算持久化。
    await execAndRefresh(
      () => biz.post(ROOT + '/scripts', {
        plantId: pid,
        scriptCode,
        sceneType: scriptForm.sceneType,
        content,
        dailyCap,
      }),
      'AI 语音外呼话术已提交，等待异人双签审签生效',
    )
  }

  const submitScriptReview = async () => {
    if (!scriptReviewTarget) return
    const endpoint = scriptReviewMode === 'approve'
      ? `${ROOT}/scripts/${safeNum(scriptReviewTarget.id)}/approve`
      : `${ROOT}/scripts/${safeNum(scriptReviewTarget.id)}/reject`
    const okMsg = scriptReviewMode === 'approve'
      ? '话术已异人双签审签生效，可按日配额开展外呼'
      : '话术模板已驳回'
    await execAndRefresh(
      () => biz.put(endpoint, { reviewNote: scriptReviewNote.trim() }),
      okMsg,
    )
  }

  const submitTask = async () => {
    const pid = parseRequiredNum(taskForm.plantId, '归属厂站', { integer: true, min: 1 })
    if (pid === null) return
    const sid = parseRequiredNum(taskForm.scriptId, '关联已生效话术', { integer: true, min: 1 })
    if (sid === null) return
    const taskNo = taskForm.taskNo.trim()
    if (!taskNo) { toast.err('请填写外呼任务单号'); return }
    const targetCount = parseRequiredNum(taskForm.targetCount, '外呼目标户数', { integer: true, min: 1 })
    if (targetCount === null) return
    const callWindowHour = parseRequiredNum(taskForm.callWindowHour, '拨打时段小时', { integer: true, min: 0, max: 23 })
    if (callWindowHour === null) return
    const scheduledAt = parseDateTimeIso(taskForm.scheduledAt, '计划下发时间', false)
    if (scheduledAt === undefined) return

    const payload = {
      plantId: pid,
      scriptId: sid,
      taskNo,
      targetCount,
      callWindowHour,
    }
    if (scheduledAt) payload.scheduledAt = scheduledAt

    await execAndRefresh(
      () => biz.post(ROOT + '/tasks', payload),
      'AI 语音外呼任务已原子扣减当日配额并成功下发',
    )
  }

  const submitComplaint = async () => {
    const pid = parseRequiredNum(complaintForm.plantId, '归属厂站', { integer: true, min: 1 })
    if (pid === null) return
    const sid = parseRequiredNum(complaintForm.scriptId, '关联话术模板', { integer: true, min: 1 })
    if (sid === null) return
    const complaintNo = complaintForm.complaintNo.trim()
    const detail = complaintForm.detail.trim()
    if (!complaintNo || !detail) {
      toast.err('投诉单号与市民投诉详情均不能为空')
      return
    }
    let tid = 0
    if (String(complaintForm.taskId ?? '').trim() !== '') {
      const parsedTaskId = parseRequiredNum(complaintForm.taskId, '关联外呼任务单', { integer: true, min: 1 })
      if (parsedTaskId === null) return
      tid = parsedTaskId
    }
    const reportedAt = parseDateTimeIso(complaintForm.reportedAt, '投诉上报时间', false)
    if (reportedAt === undefined) return

    const payload = {
      plantId: pid,
      scriptId: sid,
      complaintNo,
      severity: complaintForm.severity,
      detail,
    }
    if (tid > 0) payload.taskId = tid
    if (reportedAt) payload.reportedAt = reportedAt

    const okMsg = complaintForm.severity === '重大骚扰或幻觉'
      ? '重大投诉已落库，对应话术已原子触发投诉熔断停呼'
      : '市民建议投诉已登记待核查'
    await execAndRefresh(
      () => biz.post(ROOT + '/complaints', payload),
      okMsg,
    )
  }

  const submitCloseComplaint = async () => {
    if (!closeTarget) return
    await execAndRefresh(
      () => biz.put(`${ROOT}/complaints/${safeNum(closeTarget.id)}/close`, {
        closeNote: closeNote.trim(),
      }),
      '市民投诉已异人双签核销闭环',
    )
  }

  const submitResume = async () => {
    const pid = parseRequiredNum(resumeForm.plantId, '归属厂站', { integer: true, min: 1 })
    if (pid === null) return
    const sid = parseRequiredNum(resumeForm.scriptId, '关联熔断话术', { integer: true, min: 1 })
    if (sid === null) return
    const reqNo = resumeForm.reqNo.trim()
    const rectifyNote = resumeForm.rectifyNote.trim()
    if (!reqNo || !rectifyNote) {
      toast.err('复呼申请单号与整改说明均不能为空')
      return
    }
    await execAndRefresh(
      () => biz.post(ROOT + '/resumes', {
        plantId: pid,
        scriptId: sid,
        reqNo,
        rectifyNote,
      }),
      '熔断话术整改复呼申请已提交，等待三方异人双签审批',
    )
  }

  const submitResumeReview = async () => {
    if (!resumeReviewTarget) return
    const endpoint = resumeReviewMode === 'approve'
      ? `${ROOT}/resumes/${safeNum(resumeReviewTarget.id)}/approve`
      : `${ROOT}/resumes/${safeNum(resumeReviewTarget.id)}/reject`
    const okMsg = resumeReviewMode === 'approve'
      ? '已通过三方异人审批，熔断话术已原子恢复为已生效'
      : '复呼申请单已驳回'
    await execAndRefresh(
      () => biz.put(endpoint, { reviewNote: resumeReviewNote.trim() }),
      okMsg,
    )
  }

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">96xxx AI 语音客服外呼话术双签与防扰民熔断管控</h2>
          <p className="biz-muted">话术字数刚性校验与异人双签上线、非防汛场景夜间防扰民拦截、原子日配额防超发及重大投诉自动熔断与三方复呼审批</p>
        </div>
      </div>

      {loadErr && <div className="biz-alert biz-err">加载失败：{loadErr.error}</div>}

      <div className="biz-stats" style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 12, marginBottom: 14 }}>
        <Stat k="已生效话术模板" v={activeScriptCount} unit="套" tone="green" sub={`总计 ${scripts.length} 套话术`} />
        <Stat k="今日已外呼配额" v={totalUsedToday} unit="户" tone="blue" sub={`累计任务 ${tasks.length} 单`} />
        <Stat k="投诉熔断停呼" v={trippedScriptCount} unit="套" tone={trippedScriptCount ? 'red' : 'green'} sub={`待核查投诉 ${openComplaintCount} 件`} />
        <Stat k="待审批复呼单" v={pendingResumeCount} unit="单" tone={pendingResumeCount ? 'orange' : 'purple'} />
      </div>

      <FilterBar right={<Btn sm kind="soft" onClick={refresh}>刷新</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <Tabs items={TABS} value={tab} onChange={setTab} />

      {tab === 'scripts' && (
        <Card
          title="AI 语音外呼话术模板与日配额台账"
          sub="话术正文由服务端强制校验 20-500 字并持久化；仅异人双签审签生效后可开展外呼"
          ext={<Btn sm kind="pri" onClick={() => { setScriptForm(initScriptForm(defaultPlantId)); setModal('script') }}>+ 新建话术模板</Btn>}
        >
          <Table columns={scriptCols} rows={scripts} loading={scriptsSt.loading} empty="暂无 AI 语音话术模板" />
        </Card>
      )}

      {tab === 'tasks' && (
        <Card
          title="批量 AI 语音外呼任务单"
          sub="非应急防汛叫应场景仅允许 08:00-21:59 时段外呼，事务内原子扣减话术日配额严禁超发"
          ext={<Btn sm kind="pri" onClick={() => { setTaskForm(initTaskForm(defaultPlantId, '')); setModal('task') }}>+ 下发外呼任务</Btn>}
        >
          <Table columns={taskCols} rows={tasks} loading={tasksSt.loading} empty="暂无批量 AI 语音外呼任务" />
        </Card>
      )}

      {tab === 'complaints' && (
        <Card
          title="市民骚扰、误呼与 AI 幻觉投诉台账"
          sub="上报重大骚扰或幻觉投诉立即将对应话术原子置为投诉熔断停呼并单调推进锁基线，须异人双签核销闭环"
          ext={<Btn sm kind="danger" onClick={() => { setComplaintForm(initComplaintForm(defaultPlantId, '', '')); setModal('complaint') }}>+ 上报市民投诉</Btn>}
        >
          <Table columns={complaintCols} rows={complaints} loading={complaintsSt.loading} empty="暂无市民投诉记录" />
        </Card>
      )}

      {tab === 'resumes' && (
        <Card
          title="熔断话术整改复呼审批"
          sub="要求该话术下全部投诉均已核销闭环，且审批人须同时不同于申请人与熔断触发人（三方异人双签）"
          ext={<Btn sm kind="pri" onClick={() => { setResumeForm(initResumeForm(defaultPlantId, '')); setModal('resume') }}>+ 提交复呼申请</Btn>}
        >
          <Table columns={resumeCols} rows={resumes} loading={resumesSt.loading} empty="暂无熔断话术整改复呼审批单" />
        </Card>
      )}

      {modal === 'script' && (
        <Modal
          title="新建 AI 语音外呼话术模板"
          onClose={closeModal}
          footer={(
            <>
              <Btn sm onClick={closeModal}>取消</Btn>
              <Btn sm kind="pri" loading={busy} onClick={submitScript}>提交待审签</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={scriptForm.plantId} onChange={v => setScriptForm(f => ({ ...f, plantId: v }))} />
            </Field>
            <Field label="话术编码" req>
              <Input placeholder="例如 AV-SCR-202601" value={scriptForm.scriptCode} onChange={v => setScriptForm(f => ({ ...f, scriptCode: v }))} />
            </Field>
            <Field label="外呼场景" req>
              <Select value={scriptForm.sceneType} onChange={v => setScriptForm(f => ({ ...f, sceneType: v }))} options={SCENE_OPTIONS} />
            </Field>
            <Field label="单日外呼配额上限（户）" req>
              <Input type="number" min="1" step="1" placeholder="请输入不小于 1 的整数" value={scriptForm.dailyCap} onChange={v => setScriptForm(f => ({ ...f, dailyCap: v }))} />
            </Field>
            <Field
              label="话术播报正文"
              req
              full
              hint={(
                <span>
                  只读实时字数：<strong style={{ color: liveCharValid ? '#10b981' : '#ef4444' }}>{liveCharCount}</strong> / 500（服务端强制校验 20-500 字，不信任前端字数）
                </span>
              )}
            >
              <Area rows={4} placeholder="请输入 20 至 500 字的 96xxx 标准 AI 语音外呼播报口径" value={scriptForm.content} onChange={v => setScriptForm(f => ({ ...f, content: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'scriptReview' && scriptReviewTarget && (
        <Modal
          title={`${scriptReviewMode === 'approve' ? '异人双签审签话术生效' : '驳回话术模板'} · ${scriptReviewTarget.scriptCode}`}
          onClose={closeModal}
          footer={(
            <>
              <Btn sm onClick={closeModal}>取消</Btn>
              <Btn sm kind={scriptReviewMode === 'approve' ? 'ok' : 'danger'} loading={busy} onClick={submitScriptReview}>
                {scriptReviewMode === 'approve' ? '确认审签生效' : '确认驳回'}
              </Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="外呼场景">
              <Input value={scriptReviewTarget.sceneType || '--'} disabled />
            </Field>
            <Field label="服务端核定字数">
              <Input value={`${safeNum(scriptReviewTarget.charLen)} 字`} disabled />
            </Field>
            <Field label="话术正文内容" full>
              <Area rows={3} value={scriptReviewTarget.content || ''} disabled />
            </Field>
            <Field label={scriptReviewMode === 'approve' ? '审签意见' : '驳回原因'} full hint="须由与话术创建人不同的审批人执行双签">
              <Area rows={2} placeholder="填写审签核验或驳回修改意见（选填）" value={scriptReviewNote} onChange={setScriptReviewNote} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'task' && (
        <Modal
          title="下发批量 AI 语音外呼任务单"
          onClose={closeModal}
          footer={(
            <>
              <Btn sm onClick={closeModal}>取消</Btn>
              <Btn sm kind="pri" loading={busy} onClick={submitTask}>原子扣配额并下发</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={taskForm.plantId} onChange={v => setTaskForm(f => ({ ...f, plantId: v, scriptId: '' }))} />
            </Field>
            <Field label="目标已生效话术" req>
              <Select value={taskForm.scriptId} onChange={v => setTaskForm(f => ({ ...f, scriptId: v }))} options={activeScriptOptions} />
            </Field>
            <Field label="外呼任务单号" req>
              <Input placeholder="例如 AV-TSK-202601" value={taskForm.taskNo} onChange={v => setTaskForm(f => ({ ...f, taskNo: v }))} />
            </Field>
            <Field label="外呼目标户数" req>
              <Input type="number" min="1" step="1" placeholder="请输入不小于 1 的整数" value={taskForm.targetCount} onChange={v => setTaskForm(f => ({ ...f, targetCount: v }))} />
            </Field>
            <Field
              label="拨打时段小时（0-23）"
              req
              hint={selectedTaskScript?.sceneType === '应急防汛叫应'
                ? '应急防汛叫应允许 0-23 全天候拨打'
                : '非应急防汛场景严禁夜间 [0-7, 22-23]，仅允许 8-21'}
            >
              <Input type="number" min="0" max="23" step="1" placeholder="输入 0 至 23 的整数小时" value={taskForm.callWindowHour} onChange={v => setTaskForm(f => ({ ...f, callWindowHour: v }))} />
            </Field>
            <Field label="计划下发时间" hint="不得晚于当前时间">
              <Input type="datetime-local" value={taskForm.scheduledAt} onChange={v => setTaskForm(f => ({ ...f, scheduledAt: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'complaint' && (
        <Modal
          title="上报市民骚扰 / 误呼 / AI 幻觉投诉单"
          onClose={closeModal}
          footer={(
            <>
              <Btn sm onClick={closeModal}>取消</Btn>
              <Btn sm kind="danger" loading={busy} onClick={submitComplaint}>确认上报投诉</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={complaintForm.plantId} onChange={v => setComplaintForm(f => ({ ...f, plantId: v, scriptId: '', taskId: '' }))} />
            </Field>
            <Field label="关联话术模板" req>
              <Select value={complaintForm.scriptId} onChange={v => setComplaintForm(f => ({ ...f, scriptId: v, taskId: '' }))} options={complaintScriptOptions} />
            </Field>
            <Field label="关联外呼任务单">
              <Select value={complaintForm.taskId} onChange={v => setComplaintForm(f => ({ ...f, taskId: v }))} options={complaintTaskOptions} />
            </Field>
            <Field label="投诉单号" req>
              <Input placeholder="例如 AV-CMP-202601" value={complaintForm.complaintNo} onChange={v => setComplaintForm(f => ({ ...f, complaintNo: v }))} />
            </Field>
            <Field label="严重级别" req>
              <Select value={complaintForm.severity} onChange={v => setComplaintForm(f => ({ ...f, severity: v }))} options={SEVERITY_OPTIONS} />
            </Field>
            <Field label="投诉上报时间" hint="不得晚于当前时间">
              <Input type="datetime-local" value={complaintForm.reportedAt} onChange={v => setComplaintForm(f => ({ ...f, reportedAt: v }))} />
            </Field>
            <Field label="市民投诉详情" req full>
              <Area rows={3} placeholder="详细记录市民反映的骚扰时段、误呼号码或 AI 幻觉播报内容" value={complaintForm.detail} onChange={v => setComplaintForm(f => ({ ...f, detail: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'closeComplaint' && closeTarget && (
        <Modal
          title={`异人双签核销投诉闭环 · ${closeTarget.complaintNo}`}
          onClose={closeModal}
          footer={(
            <>
              <Btn sm onClick={closeModal}>取消</Btn>
              <Btn sm kind="ok" loading={busy} onClick={submitCloseComplaint}>确认核销闭环</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="关联话术">
              <Input value={scriptMap.get(closeTarget.scriptId)?.scriptCode || `#${safeNum(closeTarget.scriptId)}`} disabled />
            </Field>
            <Field label="投诉级别">
              <Input value={closeTarget.severity || '--'} disabled />
            </Field>
            <Field label="核查核销说明" full hint="须由与投诉上报人不同的复核人员执行闭环核销">
              <Area rows={3} placeholder="填写回访致歉结果、录音复核与问题根因处置结论（选填）" value={closeNote} onChange={setCloseNote} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'resume' && (
        <Modal
          title="提交熔断话术整改复呼申请单"
          onClose={closeModal}
          footer={(
            <>
              <Btn sm onClick={closeModal}>取消</Btn>
              <Btn sm kind="pri" loading={busy} onClick={submitResume}>提交待三方审批</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={resumeForm.plantId} onChange={v => setResumeForm(f => ({ ...f, plantId: v, scriptId: '' }))} />
            </Field>
            <Field label="目标熔断话术" req hint="仅投诉熔断停呼状态的话术可提交，且同话术严禁重复待审批复呼单">
              <Select value={resumeForm.scriptId} onChange={v => setResumeForm(f => ({ ...f, scriptId: v }))} options={trippedScriptOptions} />
            </Field>
            <Field label="复呼申请单号" req full>
              <Input placeholder="例如 AV-RES-202601" value={resumeForm.reqNo} onChange={v => setResumeForm(f => ({ ...f, reqNo: v }))} />
            </Field>
            <Field label="话术整改与拨测验证说明" req full>
              <Area rows={3} placeholder="填写口径修订内容、防幻觉约束与内测拨测验收结果" value={resumeForm.rectifyNote} onChange={v => setResumeForm(f => ({ ...f, rectifyNote: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'resumeReview' && resumeReviewTarget && (
        <Modal
          title={`${resumeReviewMode === 'approve' ? '三方异人双签核准复呼' : '驳回复呼申请'} · ${resumeReviewTarget.reqNo}`}
          onClose={closeModal}
          footer={(
            <>
              <Btn sm onClick={closeModal}>取消</Btn>
              <Btn sm kind={resumeReviewMode === 'approve' ? 'ok' : 'danger'} loading={busy} onClick={submitResumeReview}>
                {resumeReviewMode === 'approve' ? '确认核准复呼并恢复生效' : '确认驳回申请'}
              </Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="关联熔断话术">
              <Input value={scriptMap.get(resumeReviewTarget.scriptId)?.scriptCode || `#${safeNum(resumeReviewTarget.scriptId)}`} disabled />
            </Field>
            <Field label="复呼申请人">
              <Input value={resumeReviewTarget.creator || '--'} disabled />
            </Field>
            <Field label="整改说明" full>
              <Area rows={2} value={resumeReviewTarget.rectifyNote || ''} disabled />
            </Field>
            <Field
              label={resumeReviewMode === 'approve' ? '三方复呼审批意见' : '驳回说明'}
              full
              hint={resumeReviewMode === 'approve'
                ? '须校验该话术下无任何待核查投诉，且审批人须同时不同于申请人与熔断触发人'
                : '须由与复呼申请人不同的人员执行驳回'}
            >
              <Area rows={2} placeholder="填写审批或驳回意见（选填）" value={resumeReviewNote} onChange={setResumeReviewNote} />
            </Field>
          </div>
        </Modal>
      )}
    </div>
  )
}
