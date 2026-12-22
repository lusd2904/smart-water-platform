import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, toast, fmtN, fmtT,
  Tabs, Card, Table, Stat, Tag, Btn, FilterBar, PlantSelect, Modal, Field, Input, Select, Area,
} from './kit'

const ROOT = '/t85-ppp-avail'

const TABS = [
  { k: 'projects', n: 'PPP年度额度台账' },
  { k: 'evals', n: '季度绩效考核扣款' },
  { k: 'rectifies', n: '红牌整改解红审批' },
  { k: 'payments', n: '财政请款双签核销' },
]

const STATUS_COLOR = {
  履约考核中: 'blue',
  红牌暂停付费: 'red',
  年度付清: 'green',
  待复核: 'orange',
  已定稿: 'green',
  红牌拒付: 'red',
  待核验: 'orange',
  已验收解红: 'green',
  已驳回: 'gray',
  待拨付审批: 'orange',
  已核销拨付: 'green',
}

const statusTag = s => <Tag c={STATUS_COLOR[s] || 'gray'} dot>{s || '未知状态'}</Tag>
const listOf = st => st.data?.list || []
const safeNum = v => {
  const n = Number(v)
  return Number.isFinite(n) ? n : 0
}
const round2 = v => Math.round((Number(v) + Number.EPSILON) * 100) / 100

function parseRequiredNum(raw, label, { integer = false, min = 0, max = Infinity, minInclusive = false } = {}) {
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
  if (minInclusive ? n < min : n <= min) {
    toast.err(`${label}必须${minInclusive ? '不小于' : '大于'} ${min}`)
    return null
  }
  if (n > max) {
    toast.err(`${label}不得超过 ${max}`)
    return null
  }
  if (integer && !Number.isInteger(n)) {
    toast.err(`${label}必须为整数`)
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

function initProjectForm(plantId = '') {
  return {
    plantId,
    projCode: '',
    spvName: '',
    year: String(new Date().getFullYear()),
    annualCapYuan: '',
    minPassScore: '80',
  }
}

function initEvalForm(plantId = '', projId = '', year = new Date().getFullYear()) {
  return {
    plantId,
    projId,
    evalNo: '',
    quarter: `${year}-Q1`,
    baseFeeYuan: '',
    kpiScore: '',
    evaluatedAt: toLocalDateTimeInput(new Date()),
    note: '',
  }
}

function initRectifyForm(plantId = '', projId = '', evalId = '') {
  return {
    plantId,
    projId,
    evalId,
    rectifyNo: '',
    rectifyDesc: '',
  }
}

function initPaymentForm(plantId = '', projId = '', evalId = '') {
  return {
    plantId,
    projId,
    evalId,
    payNo: '',
    bankVoucher: '',
  }
}

export default function PppAvailPayOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('projects')
  const [tick, setTick] = useState(0)
  const [modal, setModal] = useState('')

  const [projForm, setProjForm] = useState(() => initProjectForm(''))
  const [evalForm, setEvalForm] = useState(() => initEvalForm('', ''))
  const [rectifyForm, setRectifyForm] = useState(() => initRectifyForm('', '', ''))
  const [payForm, setPayForm] = useState(() => initPaymentForm('', '', ''))

  const [actionTarget, setActionTarget] = useState(null)
  const [actionKind, setActionKind] = useState('')
  const [actionNote, setActionNote] = useState('')

  const [run, busy] = useAct()
  const params = useMemo(() => (plantId ? { plantId } : {}), [plantId])

  const projectsSt = useLoad(() => biz.get(ROOT + '/projects', params), [plantId, tick])
  const evalsSt = useLoad(() => biz.get(ROOT + '/evals', params), [plantId, tick])
  const rectifiesSt = useLoad(() => biz.get(ROOT + '/rectifies', params), [plantId, tick])
  const paymentsSt = useLoad(() => biz.get(ROOT + '/payments', params), [plantId, tick])

  const projects = listOf(projectsSt)
  const evals = listOf(evalsSt)
  const rectifies = listOf(rectifiesSt)
  const payments = listOf(paymentsSt)

  const projMap = useMemo(() => new Map(projects.map(p => [p.id, p])), [projects])
  const evalMap = useMemo(() => new Map(evals.map(e => [e.id, e])), [evals])

  const defaultPlantId = String(plantId || plants[0]?.id || '')

  useEffect(() => {
    if (!modal || !defaultPlantId) return
    if (modal === 'project' && !projForm.plantId) {
      setProjForm(f => (f.plantId ? f : { ...f, plantId: defaultPlantId }))
    } else if (modal === 'eval' && !evalForm.plantId) {
      setEvalForm(f => (f.plantId ? f : { ...f, plantId: defaultPlantId }))
    } else if (modal === 'rectify' && !rectifyForm.plantId) {
      setRectifyForm(f => (f.plantId ? f : { ...f, plantId: defaultPlantId }))
    } else if (modal === 'payment' && !payForm.plantId) {
      setPayForm(f => (f.plantId ? f : { ...f, plantId: defaultPlantId }))
    }
  }, [modal, defaultPlantId, projForm.plantId, evalForm.plantId, rectifyForm.plantId, payForm.plantId])
  const refresh = () => setTick(n => n + 1)
  const closeModal = () => {
    setModal('')
    setActionTarget(null)
    setActionKind('')
    setActionNote('')
  }

  const execAndRefresh = async (fn, okMsg) => {
    const ok = await run(fn, okMsg)
    if (ok) {
      closeModal()
      refresh()
    }
  }

  const totalCapYuan = useMemo(() => projects.reduce((acc, p) => acc + safeNum(p.annualCapYuan), 0), [projects])
  const totalPaidYuan = useMemo(() => projects.reduce((acc, p) => acc + safeNum(p.paidYuan), 0), [projects])
  const totalRemYuan = useMemo(() => projects.reduce((acc, p) => acc + safeNum(p.remainingYuan), 0), [projects])
  const redPausedCount = projects.filter(p => p.status === '红牌暂停付费').length
  const pendingReviewCount = evals.filter(e => e.status === '待复核').length
  const pendingRectifyCount = rectifies.filter(r => r.status === '待核验').length
  const pendingPayCount = payments.filter(p => p.status === '待拨付审批').length
  const loadErr = [projectsSt, evalsSt, rectifiesSt, paymentsSt].find(s => s.error)

  const evalProjOptions = useMemo(() => ([
    { v: '', n: '请选择 PPP 项目' },
    ...projects
      .filter(p => p.status !== '年度付清' && (!evalForm.plantId || String(p.plantId) === String(evalForm.plantId)))
      .map(p => ({
        v: String(p.id),
        n: `${p.projCode} · ${p.spvName}（${p.year}年 · 达标分 ${fmtN(p.minPassScore, 1)}）`,
      })),
  ]), [projects, evalForm.plantId])

  const redProjOptions = useMemo(() => ([
    { v: '', n: '请选择红牌暂停付费项目' },
    ...projects
      .filter(p => p.status === '红牌暂停付费' && (!rectifyForm.plantId || String(p.plantId) === String(rectifyForm.plantId)))
      .map(p => ({
        v: String(p.id),
        n: `${p.projCode} · ${p.spvName}（红牌考评 #${safeNum(p.lastRedEvalId)}）`,
      })),
  ]), [projects, rectifyForm.plantId])

  const activeProjOptions = useMemo(() => ([
    { v: '', n: '请选择履约考核中项目' },
    ...projects
      .filter(p => p.status === '履约考核中' && (!payForm.plantId || String(p.plantId) === String(payForm.plantId)))
      .map(p => ({
        v: String(p.id),
        n: `${p.projCode} · ${p.spvName}（剩余 ¥${fmtN(p.remainingYuan, 2)}）`,
      })),
  ]), [projects, payForm.plantId])

  const payableEvalOptions = useMemo(() => ([
    { v: '', n: '请选择已定稿且应付 > 0 的季度考评单' },
    ...evals
      .filter(e => e.status === '已定稿' && safeNum(e.payableYuan) > 0 && (!payForm.projId || String(e.projId) === String(payForm.projId)))
      .map(e => ({
        v: String(e.id),
        n: `${e.evalNo} · ${e.quarter}（得分 ${fmtN(e.kpiScore, 2)} · 应付 ¥${fmtN(e.payableYuan, 2)}）`,
      })),
  ]), [evals, payForm.projId])

  const selectedEvalProj = projMap.get(Number(evalForm.projId))
  const evalPreview = useMemo(() => {
    const scoreStr = String(evalForm.kpiScore ?? '').trim()
    const baseStr = String(evalForm.baseFeeYuan ?? '').trim()
    if (!scoreStr || !baseStr) return null
    const score = Number(scoreStr)
    const base = Number(baseStr)
    if (!Number.isFinite(score) || !Number.isFinite(base) || base <= 0 || score < 0 || score > 100) return null
    const minPass = safeNum(selectedEvalProj?.minPassScore || 80)
    if (score < 60) {
      return { red: true, deduct: round2(base), payable: 0, text: '得分低于 60 分红线：将自动红牌拒付并原子暂停项目付费！' }
    }
    if (score < minPass) {
      const deduct = Math.min(round2(base), round2(base * (minPass - score) * 0.02))
      const payable = Math.max(0, round2(base - deduct))
      return { red: false, deduct, payable, text: `低于基准分 ${fmtN(minPass - score, 2)} 分，按每低 1 分扣 2% 预估扣款 ¥${fmtN(deduct, 2)}，应付 ¥${fmtN(payable, 2)}` }
    }
    return { red: false, deduct: 0, payable: round2(base), text: `达到基准分 ${fmtN(minPass, 1)} 分，零扣款，全额应付 ¥${fmtN(round2(base), 2)}` }
  }, [evalForm.kpiScore, evalForm.baseFeeYuan, selectedEvalProj])

  const selectedPayEval = evalMap.get(Number(payForm.evalId))

  const openEvalForProject = row => {
    setEvalForm(initEvalForm(String(row.plantId), String(row.id), row.year || new Date().getFullYear()))
    setModal('eval')
  }

  const openRectifyForProject = row => {
    setRectifyForm(initRectifyForm(String(row.plantId), String(row.id), row.lastRedEvalId ? String(row.lastRedEvalId) : ''))
    setModal('rectify')
  }

  const openPaymentForEval = row => {
    setPayForm(initPaymentForm(String(row.plantId), String(row.projId), String(row.id)))
    setModal('payment')
  }

  const openActionModal = (target, kind) => {
    setActionTarget(target)
    setActionKind(kind)
    setActionNote('')
    setModal('action')
  }

  const submitProject = async () => {
    const pid = parseRequiredNum(projForm.plantId, '归属厂站', { integer: true, min: 0 })
    if (pid == null) return
    const projCode = projForm.projCode.trim()
    const spvName = projForm.spvName.trim()
    if (!projCode || !spvName) {
      toast.err('请填写项目编码与项目公司（SPV）名称')
      return
    }
    const year = parseRequiredNum(projForm.year, '考核年度', { integer: true, min: 2020, max: 2100, minInclusive: true })
    if (year == null) return
    const annualCapYuan = parseRequiredNum(projForm.annualCapYuan, '年度可用性付费上限', { min: 0 })
    if (annualCapYuan == null) return
    const minPassScore = parseRequiredNum(projForm.minPassScore, '达标基准分', { min: 60, max: 100, minInclusive: true })
    if (minPassScore == null) return

    await execAndRefresh(
      () => biz.post(ROOT + '/projects', {
        plantId: pid,
        projCode,
        spvName,
        year,
        annualCapYuan,
        minPassScore,
      }),
      'PPP 项目年度可用性付费额度台账已登记',
    )
  }

  const submitEval = async () => {
    const pid = parseRequiredNum(evalForm.plantId, '归属厂站', { integer: true, min: 0 })
    if (pid == null) return
    const projId = parseRequiredNum(evalForm.projId, '关联 PPP 项目', { integer: true, min: 0 })
    if (projId == null) return
    const evalNo = evalForm.evalNo.trim()
    const quarter = evalForm.quarter.trim()
    if (!evalNo || !quarter) {
      toast.err('请填写考评单号与考核季度（如 2026-Q1）')
      return
    }
    const baseFeeYuan = parseRequiredNum(evalForm.baseFeeYuan, '季度基准可用性付费', { min: 0 })
    if (baseFeeYuan == null) return
    const kpiScore = parseRequiredNum(evalForm.kpiScore, '季度绩效得分', { min: 0, max: 100, minInclusive: true })
    if (kpiScore == null) return
    const evaluatedAt = parseDateTimeIso(evalForm.evaluatedAt, '考评时间', true)
    if (evaluatedAt === undefined) return

    await execAndRefresh(
      () => biz.post(ROOT + '/evals', {
        plantId: pid,
        projId,
        evalNo,
        quarter,
        baseFeeYuan,
        kpiScore,
        evaluatedAt,
        note: evalForm.note.trim(),
      }),
      kpiScore < 60 ? '绩效低于 60 分：已落库红牌拒付并原子暂停该项目付费' : '季度绩效考评已提交，扣款与应付金额已由服务端核算',
    )
  }

  const submitRectify = async () => {
    const pid = parseRequiredNum(rectifyForm.plantId, '归属厂站', { integer: true, min: 0 })
    if (pid == null) return
    const projId = parseRequiredNum(rectifyForm.projId, '红牌项目', { integer: true, min: 0 })
    if (projId == null) return
    const rectifyNo = rectifyForm.rectifyNo.trim()
    const rectifyDesc = rectifyForm.rectifyDesc.trim()
    if (!rectifyNo || !rectifyDesc) {
      toast.err('请填写整改单号与违约整改说明')
      return
    }
    const proj = projMap.get(projId)
    const evalId = Number(rectifyForm.evalId) || safeNum(proj?.lastRedEvalId)
    await execAndRefresh(
      () => biz.post(ROOT + '/rectifies', {
        plantId: pid,
        projId,
        evalId,
        rectifyNo,
        rectifyDesc,
      }),
      '红牌整改解红申请已提交，等待三方异人核验',
    )
  }

  const submitPayment = async () => {
    const pid = parseRequiredNum(payForm.plantId, '归属厂站', { integer: true, min: 0 })
    if (pid == null) return
    const projId = parseRequiredNum(payForm.projId, '关联 PPP 项目', { integer: true, min: 0 })
    if (projId == null) return
    const evalId = parseRequiredNum(payForm.evalId, '已定稿季度考评单', { integer: true, min: 0 })
    if (evalId == null) return
    const payNo = payForm.payNo.trim()
    const bankVoucher = payForm.bankVoucher.trim()
    if (!payNo || !bankVoucher) {
      toast.err('请填写请款单号与国库/银行凭证号')
      return
    }

    await execAndRefresh(
      () => biz.post(ROOT + '/payments', {
        plantId: pid,
        projId,
        evalId,
        payNo,
        bankVoucher,
      }),
      '季度财政可用性付费请款单已提交，金额已按考评定稿单锁定',
    )
  }

  const submitAction = async () => {
    if (!actionTarget) return
    const id = safeNum(actionTarget.id)
    const note = actionNote.trim()
    const cfg = {
      reviewEval: { url: `${ROOT}/evals/${id}/review`, msg: '季度考评已异人复核定稿，可发起财政请款' },
      approveRectify: { url: `${ROOT}/rectifies/${id}/approve`, msg: '红牌整改已三方异人验收解红，项目恢复履约付费状态' },
      rejectRectify: { url: `${ROOT}/rectifies/${id}/reject`, msg: '红牌整改申诉已驳回' },
      approvePayment: { url: `${ROOT}/payments/${id}/approve`, msg: '财政请款已三方异人核销拨付，年度额度已原子扣减' },
      rejectPayment: { url: `${ROOT}/payments/${id}/reject`, msg: '财政请款单已驳回，可修正凭证后重提' },
    }[actionKind]
    if (!cfg) return
    await execAndRefresh(() => biz.put(cfg.url, { note, reviewNote: note }), cfg.msg)
  }

  const projectCols = [
    { k: 'projCode', t: '项目编码', r: r => r.projCode || '--' },
    { k: 'spvName', t: '项目公司（SPV）', r: r => r.spvName || '--' },
    { k: 'year', t: '考核年度', align: 'center', r: r => r.year || '--' },
    { k: 'minPassScore', t: '达标基准分', num: true, r: r => fmtN(safeNum(r.minPassScore), 1) },
    { k: 'annualCapYuan', t: '年度付费上限(元)', num: true, r: r => fmtN(safeNum(r.annualCapYuan), 2) },
    { k: 'paidYuan', t: '已核销拨付(元)', num: true, r: r => fmtN(safeNum(r.paidYuan), 2) },
    { k: 'remainingYuan', t: '剩余可用额度(元)', num: true, r: r => fmtN(safeNum(r.remainingYuan), 2) },
    { k: 'status', t: '履约状态', r: r => statusTag(r.status) },
    {
      k: 'op',
      t: '操作',
      fixed: 'right',
      r: r => (
        <div style={{ display: 'flex', gap: 6 }}>
          {r.status !== '年度付清' && (
            <Btn sm kind="soft" onClick={() => openEvalForProject(r)}>季度考评</Btn>
          )}
          {r.status === '红牌暂停付费' && (
            <Btn sm kind="danger" onClick={() => openRectifyForProject(r)}>申请解红</Btn>
          )}
        </div>
      ),
    },
  ]

  const evalCols = [
    { k: 'evalNo', t: '考评单号', r: r => r.evalNo || '--' },
    { k: 'projId', t: 'PPP项目', r: r => projMap.get(r.projId)?.projCode || `#${safeNum(r.projId)}` },
    { k: 'quarter', t: '考核季度', align: 'center', r: r => <Tag c="blue">{r.quarter || '--'}</Tag> },
    { k: 'baseFeeYuan', t: '基准付费(元)', num: true, r: r => fmtN(safeNum(r.baseFeeYuan), 2) },
    {
      k: 'kpiScore',
      t: '绩效得分',
      num: true,
      r: r => (
        <Tag c={safeNum(r.kpiScore) < 60 ? 'red' : safeNum(r.kpiScore) < safeNum(projMap.get(r.projId)?.minPassScore || 80) ? 'orange' : 'green'}>
          {fmtN(safeNum(r.kpiScore), 2)}
        </Tag>
      ),
    },
    { k: 'deductYuan', t: '自动扣款(元)', num: true, r: r => fmtN(safeNum(r.deductYuan), 2) },
    { k: 'payableYuan', t: '核定应付(元)', num: true, r: r => fmtN(safeNum(r.payableYuan), 2) },
    { k: 'evaluatedAt', t: '考评时间', r: r => fmtT(r.evaluatedAt) },
    { k: 'creator', t: '考评 / 复核人', r: r => `${r.creator || '--'} / ${r.reviewer || '待复核'}` },
    { k: 'status', t: '状态', r: r => statusTag(r.status) },
    {
      k: 'op',
      t: '操作',
      fixed: 'right',
      r: r => {
        const proj = projMap.get(r.projId)
        return (
          <div style={{ display: 'flex', gap: 6 }}>
            {r.status === '待复核' && (
              <Btn sm kind="pri" onClick={() => openActionModal(r, 'reviewEval')}>复核定稿</Btn>
            )}
            {r.status === '已定稿' && safeNum(r.payableYuan) > 0 && proj?.status === '履约考核中' && (
              <Btn sm kind="ok" onClick={() => openPaymentForEval(r)}>发起请款</Btn>
            )}
          </div>
        )
      },
    },
  ]

  const rectifyCols = [
    { k: 'rectifyNo', t: '整改单号', r: r => r.rectifyNo || '--' },
    { k: 'projId', t: 'PPP项目', r: r => projMap.get(r.projId)?.projCode || `#${safeNum(r.projId)}` },
    { k: 'evalId', t: '触发红牌考评', r: r => evalMap.get(r.evalId)?.evalNo || `#${safeNum(r.evalId)}` },
    { k: 'rectifyDesc', t: '违约整改说明', r: r => r.rectifyDesc || '--' },
    { k: 'creator', t: '申请人', r: r => r.creator || '--' },
    { k: 'approver', t: '核验审批人', r: r => r.approver || '--' },
    { k: 'approvedAt', t: '核验时间', r: r => fmtT(r.approvedAt) },
    { k: 'status', t: '状态', r: r => statusTag(r.status) },
    {
      k: 'op',
      t: '操作',
      fixed: 'right',
      r: r => r.status === '待核验' ? (
        <div style={{ display: 'flex', gap: 6 }}>
          <Btn sm kind="ok" onClick={() => openActionModal(r, 'approveRectify')}>验收解红</Btn>
          <Btn sm kind="danger" onClick={() => openActionModal(r, 'rejectRectify')}>驳回</Btn>
        </div>
      ) : null,
    },
  ]

  const paymentCols = [
    { k: 'payNo', t: '请款单号', r: r => r.payNo || '--' },
    { k: 'projId', t: 'PPP项目', r: r => projMap.get(r.projId)?.projCode || `#${safeNum(r.projId)}` },
    { k: 'evalId', t: '关联季度考评', r: r => evalMap.get(r.evalId)?.quarter || `#${safeNum(r.evalId)}` },
    { k: 'bankVoucher', t: '国库/银行凭证号', r: r => r.bankVoucher || '--' },
    { k: 'amountYuan', t: '请款金额(元)', num: true, r: r => fmtN(safeNum(r.amountYuan), 2) },
    { k: 'creator', t: '请款申请人', r: r => r.creator || '--' },
    { k: 'approver', t: '拨付审批人', r: r => r.approver || '--' },
    { k: 'approvedAt', t: '核销时间', r: r => fmtT(r.approvedAt) },
    { k: 'status', t: '状态', r: r => statusTag(r.status) },
    {
      k: 'op',
      t: '操作',
      fixed: 'right',
      r: r => r.status === '待拨付审批' ? (
        <div style={{ display: 'flex', gap: 6 }}>
          <Btn sm kind="ok" onClick={() => openActionModal(r, 'approvePayment')}>核销拨付</Btn>
          <Btn sm kind="danger" onClick={() => openActionModal(r, 'rejectPayment')}>驳回</Btn>
        </div>
      ) : null,
    },
  ]

  const actionMeta = {
    reviewEval: {
      title: `异人复核定稿 · ${actionTarget?.evalNo || ''}`,
      hint: '严格异人双签：复核人不得与考评登记人相同，定稿后方可发起财政请款。',
      btnText: '确认复核定稿',
      kind: 'pri',
    },
    approveRectify: {
      title: `三方异人验收解红 · ${actionTarget?.rectifyNo || ''}`,
      hint: '严格三方异人双签：审批人须不同于整改申请人且不同于触发红牌的考评人；核准后项目自动恢复履约考核中。',
      btnText: '确认验收解红',
      kind: 'ok',
    },
    rejectRectify: {
      title: `驳回红牌整改申诉 · ${actionTarget?.rectifyNo || ''}`,
      hint: '须由与申请人不同的审批人驳回；驳回后项目仍维持红牌暂停付费状态。',
      btnText: '确认驳回',
      kind: 'danger',
    },
    approvePayment: {
      title: `三方异人核销拨付 · ${actionTarget?.payNo || ''}`,
      hint: '严格三方异人双签：拨付审批人须不同于请款申请人且不同于季度考评定稿人；事务内原子防超年度上限与防一季双付。',
      btnText: '确认核销拨付',
      kind: 'ok',
    },
    rejectPayment: {
      title: `驳回财政请款单 · ${actionTarget?.payNo || ''}`,
      hint: '须由与申请人不同的审批人驳回；驳回后释放该季度在途请款锁，可更换凭证重新请款。',
      btnText: '确认驳回',
      kind: 'danger',
    },
  }[actionKind]

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">水务 PPP 可用性付费年度上限、绩效扣款与财政双签管控</h2>
          <p className="biz-muted">年度付费刚性封顶防超付、季度绩效低于达标分自动扣款、低于 60 分红牌拒付自动停付、三方异人双签解红与财政核销</p>
        </div>
      </div>

      {loadErr && <div className="biz-alert biz-err">加载失败：{loadErr.error}</div>}

      <div className="biz-stats" style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 12, marginBottom: 14 }}>
        <Stat k="PPP项目年度上限" v={fmtN(totalCapYuan / 10000, 2)} unit="万元" tone="blue" sub={`在管项目 ${projects.length} 个`} />
        <Stat k="已核销拨付总额" v={fmtN(totalPaidYuan / 10000, 2)} unit="万元" tone="green" sub={`剩余额度 ${fmtN(totalRemYuan / 10000, 2)} 万元`} />
        <Stat k="红牌暂停付费项目" v={redPausedCount} unit="个" tone={redPausedCount ? 'red' : 'green'} sub={`待核验解红单 ${pendingRectifyCount} 份`} />
        <Stat k="待办复核与拨付" v={pendingReviewCount + pendingPayCount} unit="单" tone={pendingReviewCount + pendingPayCount ? 'orange' : 'green'} sub={`待复核 ${pendingReviewCount} · 待拨付 ${pendingPayCount}`} />
      </div>

      <FilterBar right={<Btn sm kind="soft" onClick={refresh}>刷新</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <Tabs
        items={TABS.map(t => ({
          ...t,
          c: t.k === 'evals' ? pendingReviewCount : t.k === 'rectifies' ? pendingRectifyCount : t.k === 'payments' ? pendingPayCount : 0,
        }))}
        value={tab}
        onChange={setTab}
      />

      {tab === 'projects' && (
        <Card
          title="PPP / 特许经营项目可用性付费年度额度台账"
          sub="强约束达标基准分 [60, 100]（默认 80），累计核销拨付严禁突破年度上限，余额归零自动置为年度付清"
          ext={<Btn sm kind="pri" onClick={() => { setProjForm(initProjectForm(defaultPlantId)); setModal('project') }}>+ 登记 PPP 项目</Btn>}
        >
          <Table columns={projectCols} rows={projects} loading={projectsSt.loading} empty="暂无 PPP 项目年度额度台账" />
        </Card>
      )}

      {tab === 'evals' && (
        <Card
          title="季度绩效考核与自动扣款评定单"
          sub="得分 < 60 触发重大违约红牌拒付并原子暂停项目付费；60 至达标分每低 1 分自动扣 2%；定稿须异人双签"
          ext={<Btn sm kind="pri" onClick={() => { setEvalForm(initEvalForm(defaultPlantId, '')); setModal('eval') }}>+ 登记季度考评</Btn>}
        >
          <Table columns={evalCols} rows={evals} loading={evalsSt.loading} empty="暂无季度绩效考核评定单" />
        </Card>
      )}

      {tab === 'rectifies' && (
        <Card
          title="红牌违约整改验收与解红审批单"
          sub="仅红牌暂停付费项目可提交，同项目拦截重复待核验单；解红核准严格执行三方异人双签（≠ 申请人且 ≠ 触发红牌考评人）"
          ext={<Btn sm kind="danger" onClick={() => { setRectifyForm(initRectifyForm(defaultPlantId, '', '')); setModal('rectify') }}>+ 提交解红整改</Btn>}
        >
          <Table columns={rectifyCols} rows={rectifies} loading={rectifiesSt.loading} empty="暂无红牌违约整改审批单" />
        </Card>
      )}

      {tab === 'payments' && (
        <Card
          title="季度财政可用性付费请款核销单"
          sub="请款金额由服务端强制锁定为考评定稿应付额；核销拨付执行三方异人双签（≠ 申请人且 ≠ 考评定稿人）与防超付/防一季双付"
          ext={<Btn sm kind="pri" onClick={() => { setPayForm(initPaymentForm(defaultPlantId, '', '')); setModal('payment') }}>+ 发起财政请款</Btn>}
        >
          <Table columns={paymentCols} rows={payments} loading={paymentsSt.loading} empty="暂无季度财政请款核销单" />
        </Card>
      )}

      {modal === 'project' && (
        <Modal
          title="登记 PPP 项目年度可用性付费额度"
          onClose={closeModal}
          footer={(
            <>
              <Btn sm onClick={closeModal}>取消</Btn>
              <Btn sm kind="pri" loading={busy} onClick={submitProject}>确认登记</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={projForm.plantId} onChange={v => setProjForm(f => ({ ...f, plantId: v }))} />
            </Field>
            <Field label="项目编码" req>
              <Input placeholder="例如 PPP-2026-01" value={projForm.projCode} onChange={v => setProjForm(f => ({ ...f, projCode: v }))} />
            </Field>
            <Field label="项目公司（SPV）名称" req full>
              <Input placeholder="例如 清源城北水务特许经营项目公司（SPV）" value={projForm.spvName} onChange={v => setProjForm(f => ({ ...f, spvName: v }))} />
            </Field>
            <Field label="考核年度" req>
              <Input type="number" min="2020" max="2100" step="1" value={projForm.year} onChange={v => setProjForm(f => ({ ...f, year: v }))} />
            </Field>
            <Field label="达标基准分（60~100）" req hint="默认 80 分；低于基准分每分扣 2%">
              <Input type="number" min="60" max="100" step="0.5" value={projForm.minPassScore} onChange={v => setProjForm(f => ({ ...f, minPassScore: v }))} />
            </Field>
            <Field label="年度可用性付费上限（元）" req full>
              <Input type="number" min="0.01" step="0.01" placeholder="请输入大于 0 的金额（元）" value={projForm.annualCapYuan} onChange={v => setProjForm(f => ({ ...f, annualCapYuan: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'eval' && (
        <Modal
          title="登记季度绩效考核与自动扣款评定"
          onClose={closeModal}
          footer={(
            <>
              <Btn sm onClick={closeModal}>取消</Btn>
              <Btn sm kind="pri" loading={busy} onClick={submitEval}>提交并服务端核算</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={evalForm.plantId} onChange={v => setEvalForm(f => ({ ...f, plantId: v, projId: '' }))} />
            </Field>
            <Field label="关联 PPP 项目" req>
              <Select
                value={evalForm.projId}
                onChange={v => {
                  const p = projMap.get(Number(v))
                  setEvalForm(f => ({ ...f, projId: v, quarter: p ? `${p.year}-Q1` : f.quarter }))
                }}
                options={evalProjOptions}
              />
            </Field>
            <Field label="考评单号" req>
              <Input placeholder="例如 PA-EVAL-2026Q1-01" value={evalForm.evalNo} onChange={v => setEvalForm(f => ({ ...f, evalNo: v }))} />
            </Field>
            <Field label="考核季度（YYYY-Q[1-4]）" req>
              <Input placeholder="例如 2026-Q1" value={evalForm.quarter} onChange={v => setEvalForm(f => ({ ...f, quarter: v }))} />
            </Field>
            <Field label="季度基准可用性付费（元）" req>
              <Input type="number" min="0.01" step="0.01" placeholder="请输入基准付费金额" value={evalForm.baseFeeYuan} onChange={v => setEvalForm(f => ({ ...f, baseFeeYuan: v }))} />
            </Field>
            <Field label="季度绩效得分（0~100）" req hint="< 60 触发红牌拒付并暂停付费">
              <Input type="number" min="0" max="100" step="0.01" placeholder="请输入 0 至 100 分数" value={evalForm.kpiScore} onChange={v => setEvalForm(f => ({ ...f, kpiScore: v }))} />
            </Field>
            <Field label="考评时间" req full hint="不得晚于当前时间">
              <Input type="datetime-local" value={evalForm.evaluatedAt} onChange={v => setEvalForm(f => ({ ...f, evaluatedAt: v }))} />
            </Field>
            {evalPreview && (
              <div className={evalPreview.red ? 'biz-alert biz-err' : 'biz-alert'} style={{ gridColumn: '1 / -1', margin: 0 }}>
                {evalPreview.text}
              </div>
            )}
            <Field label="考评情况说明" full>
              <Area rows={3} placeholder="填写出厂水质、设施完好率、运行保障等扣分或达标说明（选填）" value={evalForm.note} onChange={v => setEvalForm(f => ({ ...f, note: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'rectify' && (
        <Modal
          title="提交红牌违约整改与解红申请"
          onClose={closeModal}
          footer={(
            <>
              <Btn sm onClick={closeModal}>取消</Btn>
              <Btn sm kind="danger" loading={busy} onClick={submitRectify}>提交待核验</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={rectifyForm.plantId} onChange={v => setRectifyForm(f => ({ ...f, plantId: v, projId: '', evalId: '' }))} />
            </Field>
            <Field label="红牌暂停付费项目" req>
              <Select
                value={rectifyForm.projId}
                onChange={v => {
                  const p = projMap.get(Number(v))
                  setRectifyForm(f => ({ ...f, projId: v, evalId: p?.lastRedEvalId ? String(p.lastRedEvalId) : '' }))
                }}
                options={redProjOptions}
              />
            </Field>
            <Field label="整改申诉单号" req full>
              <Input placeholder="例如 PA-REC-2026-01" value={rectifyForm.rectifyNo} onChange={v => setRectifyForm(f => ({ ...f, rectifyNo: v }))} />
            </Field>
            <Field label="违约整改落实与复测说明" req full>
              <Area rows={4} placeholder="详述重大违约整改措施、设备修复情况及第三方水质/运行复测达标结论" value={rectifyForm.rectifyDesc} onChange={v => setRectifyForm(f => ({ ...f, rectifyDesc: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'payment' && (
        <Modal
          title="发起季度财政可用性付费请款"
          onClose={closeModal}
          footer={(
            <>
              <Btn sm onClick={closeModal}>取消</Btn>
              <Btn sm kind="pri" loading={busy} onClick={submitPayment}>提交请款待双签</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={payForm.plantId} onChange={v => setPayForm(f => ({ ...f, plantId: v, projId: '', evalId: '' }))} />
            </Field>
            <Field label="履约考核中项目" req>
              <Select value={payForm.projId} onChange={v => setPayForm(f => ({ ...f, projId: v, evalId: '' }))} options={activeProjOptions} />
            </Field>
            <Field label="已定稿季度考评单" req full>
              <Select value={payForm.evalId} onChange={v => setPayForm(f => ({ ...f, evalId: v }))} options={payableEvalOptions} />
            </Field>
            <Field label="请款单号" req>
              <Input placeholder="例如 PA-PAY-2026Q2-01" value={payForm.payNo} onChange={v => setPayForm(f => ({ ...f, payNo: v }))} />
            </Field>
            <Field label="国库 / 银行凭证号" req>
              <Input placeholder="例如 CZ-VCH-2026Q2-001" value={payForm.bankVoucher} onChange={v => setPayForm(f => ({ ...f, bankVoucher: v }))} />
            </Field>
            <Field label="服务端锁定请款金额（元）" full hint="严格以季度考评定稿应付金额为准，禁止手工篡改">
              <Input value={selectedPayEval ? fmtN(safeNum(selectedPayEval.payableYuan), 2) : '请选择考评单自动带出'} disabled />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'action' && actionTarget && actionMeta && (
        <Modal
          title={actionMeta.title}
          onClose={closeModal}
          footer={(
            <>
              <Btn sm onClick={closeModal}>取消</Btn>
              <Btn sm kind={actionMeta.kind} loading={busy} onClick={submitAction}>{actionMeta.btnText}</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="审批 / 复核意见" full hint={actionMeta.hint}>
              <Area rows={3} placeholder="填写复核、验收或拨付核销意见（选填）" value={actionNote} onChange={setActionNote} />
            </Field>
          </div>
        </Modal>
      )}
    </div>
  )
}
