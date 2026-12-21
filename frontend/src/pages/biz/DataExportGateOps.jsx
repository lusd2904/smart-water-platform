import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, toast, fmtN, fmtT,
  Tabs, Card, Table, Stat, Tag, Btn, FilterBar, PlantSelect, Modal, Field, Input, Select, Area, Check,
} from './kit'

const ROOT = '/t86-data-export'

const TABS = [
  { k: 'datasets', n: '涉敏数据集目录' },
  { k: 'orders', n: '导出审批与下载配额' },
  { k: 'incidents', n: '外泄溯源与熔断' },
  { k: 'unfreezes', n: '熔断整改解封双签' },
]

const DOMAIN_OPTIONS = [
  { v: '水厂SCADA', n: '水厂SCADA' },
  { v: '营销户表', n: '营销户表' },
  { v: '财务票据', n: '财务票据' },
  { v: '流域监测', n: '流域监测' },
]

const SEC_LEVEL_OPTIONS = [
  { v: '一般', n: '一般（可选开启脱敏水印）' },
  { v: '重要', n: '重要（服务端强制脱敏水印）' },
  { v: '核心', n: '核心（服务端强制脱敏水印）' },
]

const SEVERITY_OPTIONS = [
  { v: '一般违规', n: '一般违规（留痕督办，不触发熔断）' },
  { v: '严重外泄', n: '严重外泄（原子熔断禁出并吊销已核准导出单）' },
]

const STATUS_COLOR = {
  开放审批: 'green',
  安全熔断禁出: 'red',
  待审批: 'orange',
  已核准可下: 'blue',
  次数耗尽: 'gray',
  已驳回: 'gray',
  安全吊销: 'red',
  待处置: 'orange',
  已核销闭环: 'green',
  已核准解封: 'green',
}

const SEC_LEVEL_COLOR = {
  一般: 'blue',
  重要: 'orange',
  核心: 'red',
}

const SEVERITY_COLOR = {
  一般违规: 'orange',
  严重外泄: 'red',
}

const statusTag = s => <Tag c={STATUS_COLOR[s] || 'gray'} dot>{s || '未知状态'}</Tag>
const secLevelTag = s => <Tag c={SEC_LEVEL_COLOR[s] || 'gray'}>{s || '--'}</Tag>
const severityTag = s => <Tag c={SEVERITY_COLOR[s] || 'gray'}>{s || '--'}</Tag>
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

function initDatasetForm(plantId = '') {
  return {
    plantId,
    datasetCode: '',
    datasetName: '',
    domainName: '水厂SCADA',
    secLevel: '核心',
    maxRowsPerExport: '50000',
    requireWatermark: true,
  }
}

function initOrderForm(plantId = '', datasetId = '') {
  const nextDay = new Date(Date.now() + 24 * 3600 * 1000)
  return {
    plantId,
    datasetId,
    orderNo: '',
    targetOrg: '',
    rowCount: '',
    maskVerified: true,
    watermarkCode: '',
    maxDownloads: '3',
    expireAt: toLocalDateTimeInput(nextDay),
  }
}

function initIncidentForm(plantId = '', datasetId = '', orderId = '') {
  return {
    plantId,
    datasetId,
    orderId,
    incidentNo: '',
    severity: '严重外泄',
    detectedAt: toLocalDateTimeInput(new Date()),
    evidenceDesc: '',
  }
}

function initUnfreezeForm(plantId = '', datasetId = '') {
  return {
    plantId,
    datasetId,
    reqNo: '',
    auditNote: '',
  }
}

export default function DataExportGateOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('datasets')
  const [tick, setTick] = useState(0)
  const [modal, setModal] = useState('')

  const [datasetForm, setDatasetForm] = useState(() => initDatasetForm(''))
  const [orderForm, setOrderForm] = useState(() => initOrderForm('', ''))
  const [incidentForm, setIncidentForm] = useState(() => initIncidentForm('', '', ''))
  const [unfreezeForm, setUnfreezeForm] = useState(() => initUnfreezeForm('', ''))

  const [orderReviewTarget, setOrderReviewTarget] = useState(null)
  const [orderReviewMode, setOrderReviewMode] = useState('approve')
  const [orderReviewNote, setOrderReviewNote] = useState('')

  const [closeTarget, setCloseTarget] = useState(null)
  const [closeNote, setCloseNote] = useState('')

  const [unfreezeReviewTarget, setUnfreezeReviewTarget] = useState(null)
  const [unfreezeReviewMode, setUnfreezeReviewMode] = useState('approve')
  const [unfreezeReviewNote, setUnfreezeReviewNote] = useState('')

  const [run, busy] = useAct()
  const params = useMemo(() => (plantId ? { plantId } : {}), [plantId])

  const datasetsSt = useLoad(() => biz.get(ROOT + '/datasets', params), [plantId, tick])
  const ordersSt = useLoad(() => biz.get(ROOT + '/orders', params), [plantId, tick])
  const incidentsSt = useLoad(() => biz.get(ROOT + '/incidents', params), [plantId, tick])
  const unfreezesSt = useLoad(() => biz.get(ROOT + '/unfreezes', params), [plantId, tick])

  const datasets = listOf(datasetsSt)
  const orders = listOf(ordersSt)
  const incidents = listOf(incidentsSt)
  const unfreezes = listOf(unfreezesSt)

  const datasetMap = useMemo(() => new Map(datasets.map(d => [d.id, d])), [datasets])
  const orderMap = useMemo(() => new Map(orders.map(o => [o.id, o])), [orders])
  const plantNameMap = useMemo(() => {
    const m = new Map()
    plants.forEach(p => m.set(p.id, p.shortName || p.name || `厂站#${p.id}`))
    return m
  }, [plants])

  const defaultPlantId = String(plantId || plants[0]?.id || '')

  // 弹窗打开或厂站列表异步加载完成时自动补填默认归属厂站，避免首开为空。
  useEffect(() => {
    if (!defaultPlantId) return
    if (modal === 'dataset' && !datasetForm.plantId) {
      setDatasetForm(f => (f.plantId ? f : { ...f, plantId: defaultPlantId }))
    } else if (modal === 'order' && !orderForm.plantId) {
      setOrderForm(f => (f.plantId ? f : { ...f, plantId: defaultPlantId }))
    } else if (modal === 'incident' && !incidentForm.plantId) {
      setIncidentForm(f => (f.plantId ? f : { ...f, plantId: defaultPlantId }))
    } else if (modal === 'unfreeze' && !unfreezeForm.plantId) {
      setUnfreezeForm(f => (f.plantId ? f : { ...f, plantId: defaultPlantId }))
    }
  }, [modal, defaultPlantId, datasetForm.plantId, orderForm.plantId, incidentForm.plantId, unfreezeForm.plantId])

  const refresh = () => setTick(n => n + 1)

  const closeModal = () => {
    setModal('')
    setOrderReviewTarget(null)
    setOrderReviewNote('')
    setCloseTarget(null)
    setCloseNote('')
    setUnfreezeReviewTarget(null)
    setUnfreezeReviewNote('')
  }

  const execAndRefresh = async (fn, okMsg, closeAfter = true) => {
    const ok = await run(fn, okMsg)
    if (ok) {
      if (closeAfter) closeModal()
      refresh()
    }
  }

  const openDatasetCount = datasets.filter(d => d.status === '开放审批').length
  const frozenDatasetCount = datasets.filter(d => d.status === '安全熔断禁出').length
  const activeOrderCount = orders.filter(o => o.status === '已核准可下').length
  const totalUsedDownloads = orders.reduce((acc, o) => acc + safeNum(o.usedDownloads), 0)
  const pendingIncidentCount = incidents.filter(i => i.status === '待处置').length
  const pendingUnfreezeCount = unfreezes.filter(u => u.status === '待审批').length
  const loadErr = [datasetsSt, ordersSt, incidentsSt, unfreezesSt].find(s => s.error)

  const openDatasetOptions = useMemo(() => ([
    { v: '', n: '请选择开放审批中的涉敏数据集' },
    ...datasets
      .filter(d => d.status === '开放审批' && (!orderForm.plantId || String(d.plantId) === String(orderForm.plantId)))
      .map(d => ({
        v: String(d.id),
        n: `${d.datasetCode} · ${d.domainName}（${d.secLevel} · 单次上限 ${fmtN(safeNum(d.maxRowsPerExport), 0)} 行）`,
      })),
  ]), [datasets, orderForm.plantId])

  const incidentDatasetOptions = useMemo(() => ([
    { v: '', n: '请选择关联涉敏数据集' },
    ...datasets
      .filter(d => !incidentForm.plantId || String(d.plantId) === String(incidentForm.plantId))
      .map(d => ({
        v: String(d.id),
        n: `${d.datasetCode} · ${d.domainName}（${d.status}）`,
      })),
  ]), [datasets, incidentForm.plantId])

  const incidentOrderOptions = useMemo(() => ([
    { v: '', n: '不绑定具体导出单（选填）' },
    ...orders
      .filter(o => (!incidentForm.plantId || String(o.plantId) === String(incidentForm.plantId))
        && (!incidentForm.datasetId || String(o.datasetId) === String(incidentForm.datasetId)))
      .map(o => ({
        v: String(o.id),
        n: `${o.orderNo} · ${o.targetOrg}（${o.status} · 水印 ${o.watermarkCode || '无'}）`,
      })),
  ]), [orders, incidentForm.plantId, incidentForm.datasetId])

  const frozenDatasetOptions = useMemo(() => ([
    { v: '', n: '请选择安全熔断禁出的数据集' },
    ...datasets
      .filter(d => d.status === '安全熔断禁出' && (!unfreezeForm.plantId || String(d.plantId) === String(unfreezeForm.plantId)))
      .map(d => ({
        v: String(d.id),
        n: `${d.datasetCode} · ${d.domainName}（熔断人：${d.lastLocker || '--'}）`,
      })),
  ]), [datasets, unfreezeForm.plantId])

  const selectedOrderDataset = datasetMap.get(Number(orderForm.datasetId))
  const isStrictWatermark = datasetForm.secLevel === '重要' || datasetForm.secLevel === '核心'

  const openOrderForDataset = row => {
    setOrderForm(initOrderForm(String(row.plantId), String(row.id)))
    setModal('order')
  }

  const openIncidentForDataset = row => {
    setIncidentForm(initIncidentForm(String(row.plantId), String(row.id), ''))
    setModal('incident')
  }

  const openIncidentForOrder = row => {
    setIncidentForm(initIncidentForm(String(row.plantId), String(row.datasetId), String(row.id)))
    setModal('incident')
  }

  const openUnfreezeForDataset = row => {
    setUnfreezeForm(initUnfreezeForm(String(row.plantId), String(row.id)))
    setModal('unfreeze')
  }

  const openOrderReview = (row, mode) => {
    setOrderReviewTarget(row)
    setOrderReviewMode(mode)
    setOrderReviewNote('')
    setModal('orderReview')
  }

  const openCloseIncident = row => {
    setCloseTarget(row)
    setCloseNote('')
    setModal('closeIncident')
  }

  const openUnfreezeReview = (row, mode) => {
    setUnfreezeReviewTarget(row)
    setUnfreezeReviewMode(mode)
    setUnfreezeReviewNote('')
    setModal('unfreezeReview')
  }

  const handleDownloadOrder = async row => {
    await execAndRefresh(
      () => biz.put(`${ROOT}/orders/${safeNum(row.id)}/download`, {}),
      `导出单 ${row.orderNo} 已原子核销 1 次下载配额`,
      false,
    )
  }

  const datasetCols = [
    { k: 'datasetCode', t: '数据集编码', r: r => r.datasetCode || '--' },
    { k: 'datasetName', t: '数据集名称', r: r => r.datasetName || r.datasetCode || '--' },
    { k: 'plantId', t: '归属厂站', r: r => plantNameMap.get(r.plantId) || `厂站#${safeNum(r.plantId)}` },
    { k: 'domainName', t: '政务业务域', r: r => <Tag c="blue">{r.domainName || '--'}</Tag> },
    { k: 'secLevel', t: '数据密级', r: r => secLevelTag(r.secLevel) },
    { k: 'maxRowsPerExport', t: '单次行数上限', num: true, r: r => fmtN(safeNum(r.maxRowsPerExport), 0) },
    {
      k: 'requireWatermark',
      t: '脱敏水印门禁',
      r: r => (r.requireWatermark ? <Tag c="purple">强制开启</Tag> : <Tag c="gray">按需配置</Tag>),
    },
    { k: 'creator', t: '建档人', r: r => r.creator || '--' },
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
          {r.status === '开放审批' && (
            <>
              <Btn sm kind="pri" onClick={() => openOrderForDataset(r)}>申请导出</Btn>
              <Btn sm kind="danger" onClick={() => openIncidentForDataset(r)}>上报外泄</Btn>
            </>
          )}
          {r.status === '安全熔断禁出' && (
            <>
              <Btn sm kind="pri" onClick={() => openUnfreezeForDataset(r)}>申请解封</Btn>
              <Btn sm kind="danger" onClick={() => openIncidentForDataset(r)}>追加外泄</Btn>
            </>
          )}
        </div>
      ),
    },
  ]

  const orderCols = [
    { k: 'orderNo', t: '导出审批单号', r: r => r.orderNo || '--' },
    {
      k: 'datasetId',
      t: '关联涉敏数据集',
      r: r => {
        const d = datasetMap.get(r.datasetId)
        return d ? `${d.datasetCode}（${d.secLevel}）` : `#${safeNum(r.datasetId)}`
      },
    },
    { k: 'targetOrg', t: '数据接收单位', r: r => r.targetOrg || '--' },
    { k: 'rowCount', t: '导出行数', num: true, r: r => fmtN(safeNum(r.rowCount), 0) },
    {
      k: 'watermark',
      t: '脱敏与水印',
      r: r => (
        <span>
          {r.maskVerified ? <Tag c="green">已脱敏</Tag> : <Tag c="orange">未核验</Tag>}{' '}
          <span>{r.watermarkCode || '无水印码'}</span>
        </span>
      ),
    },
    {
      k: 'downloads',
      t: '下载配额（已用/上限）',
      num: true,
      r: r => `${safeNum(r.usedDownloads)} / ${safeNum(r.maxDownloads)}`,
    },
    { k: 'expireAt', t: '有效期截止', r: r => fmtT(r.expireAt) },
    { k: 'creator', t: '申请人', r: r => r.creator || '--' },
    { k: 'approver', t: '审批人', r: r => r.approver || '--' },
    { k: 'approvedAt', t: '审批时间', r: r => fmtT(r.approvedAt) },
    { k: 'status', t: '状态', r: r => statusTag(r.status) },
    {
      k: 'op',
      t: '操作',
      r: r => (
        <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
          {r.status === '待审批' && (
            <>
              <Btn sm kind="ok" loading={busy} onClick={() => openOrderReview(r, 'approve')}>异人核准</Btn>
              <Btn sm kind="danger" loading={busy} onClick={() => openOrderReview(r, 'reject')}>驳回</Btn>
            </>
          )}
          {r.status === '已核准可下' && (
            <>
              <Btn sm kind="pri" loading={busy} onClick={() => handleDownloadOrder(r)}>下载核销</Btn>
              <Btn sm kind="danger" onClick={() => openIncidentForOrder(r)}>水印外泄</Btn>
            </>
          )}
          {r.status !== '待审批' && r.status !== '已核准可下' && <span className="biz-muted">--</span>}
        </div>
      ),
    },
  ]

  const incidentCols = [
    { k: 'incidentNo', t: '外泄事件单号', r: r => r.incidentNo || '--' },
    {
      k: 'datasetId',
      t: '关联数据集',
      r: r => datasetMap.get(r.datasetId)?.datasetCode || `#${safeNum(r.datasetId)}`,
    },
    {
      k: 'orderId',
      t: '溯源导出单',
      r: r => (r.orderId ? (orderMap.get(r.orderId)?.orderNo || `#${safeNum(r.orderId)}`) : '--'),
    },
    { k: 'severity', t: '严重级别', r: r => severityTag(r.severity) },
    { k: 'evidenceDesc', t: '水印溯源证据描述', r: r => r.evidenceDesc || '--' },
    { k: 'detectedAt', t: '发现时间', r: r => fmtT(r.detectedAt) },
    { k: 'reporter', t: '上报人', r: r => r.reporter || '--' },
    { k: 'closer', t: '核销人', r: r => r.closer || '--' },
    { k: 'closedAt', t: '闭环时间', r: r => fmtT(r.closedAt) },
    { k: 'status', t: '状态', r: r => statusTag(r.status) },
    {
      k: 'op',
      t: '操作',
      r: r => (
        r.status === '待处置'
          ? <Btn sm kind="ok" loading={busy} onClick={() => openCloseIncident(r)}>异人核销闭环</Btn>
          : <span className="biz-muted">--</span>
      ),
    },
  ]

  const unfreezeCols = [
    { k: 'reqNo', t: '解封审批单号', r: r => r.reqNo || '--' },
    {
      k: 'datasetId',
      t: '关联熔断数据集',
      r: r => {
        const d = datasetMap.get(r.datasetId)
        return d ? `${d.datasetCode}（${d.status}）` : `#${safeNum(r.datasetId)}`
      },
    },
    { k: 'auditNote', t: '整改复核说明', r: r => r.auditNote || '--' },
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
              <Btn sm kind="ok" loading={busy} onClick={() => openUnfreezeReview(r, 'approve')}>三方核准解封</Btn>
              <Btn sm kind="danger" loading={busy} onClick={() => openUnfreezeReview(r, 'reject')}>驳回</Btn>
            </div>
          )
          : <span className="biz-muted">--</span>
      ),
    },
  ]

  const submitDataset = async () => {
    const pid = parseRequiredNum(datasetForm.plantId, '归属厂站', { integer: true, min: 1 })
    if (pid === null) return
    const datasetCode = datasetForm.datasetCode.trim()
    if (!datasetCode) {
      toast.err('请填写数据集编码')
      return
    }
    const maxRowsPerExport = parseRequiredNum(datasetForm.maxRowsPerExport, '单次最大导出行数', { integer: true, min: 1 })
    if (maxRowsPerExport === null) return

    await execAndRefresh(
      () => biz.post(ROOT + '/datasets', {
        plantId: pid,
        datasetCode,
        datasetName: datasetForm.datasetName.trim(),
        domainName: datasetForm.domainName,
        secLevel: datasetForm.secLevel,
        maxRowsPerExport,
        requireWatermark: isStrictWatermark ? true : Boolean(datasetForm.requireWatermark),
      }),
      '涉敏数据集目录已登记建档',
    )
  }

  const submitOrder = async () => {
    const pid = parseRequiredNum(orderForm.plantId, '归属厂站', { integer: true, min: 1 })
    if (pid === null) return
    const did = parseRequiredNum(orderForm.datasetId, '关联涉敏数据集', { integer: true, min: 1 })
    if (did === null) return
    const orderNo = orderForm.orderNo.trim()
    const targetOrg = orderForm.targetOrg.trim()
    if (!orderNo || !targetOrg) {
      toast.err('导出单号与数据接收单位均不能为空')
      return
    }
    const rowCount = parseRequiredNum(orderForm.rowCount, '申请导出行数', { integer: true, min: 1 })
    if (rowCount === null) return
    const maxDownloads = parseRequiredNum(orderForm.maxDownloads, '允许下载次数上限', { integer: true, min: 1, max: 5 })
    if (maxDownloads === null) return
    const expireAt = parseDateTimeIso(orderForm.expireAt, '有效期截止时间', true)
    if (expireAt === undefined) return

    await execAndRefresh(
      () => biz.post(ROOT + '/orders', {
        plantId: pid,
        datasetId: did,
        orderNo,
        targetOrg,
        rowCount,
        maskVerified: Boolean(orderForm.maskVerified),
        watermarkCode: orderForm.watermarkCode.trim(),
        maxDownloads,
        expireAt,
      }),
      '批量数据导出审批单已提交，等待异人双签核准',
    )
  }

  const submitOrderReview = async () => {
    if (!orderReviewTarget) return
    const endpoint = orderReviewMode === 'approve'
      ? `${ROOT}/orders/${safeNum(orderReviewTarget.id)}/approve`
      : `${ROOT}/orders/${safeNum(orderReviewTarget.id)}/reject`
    const okMsg = orderReviewMode === 'approve'
      ? '导出审批单已异人双签核准，进入已核准可下状态'
      : '导出审批单已驳回'
    await execAndRefresh(
      () => biz.put(endpoint, { reviewNote: orderReviewNote.trim() }),
      okMsg,
    )
  }

  const submitIncident = async () => {
    const pid = parseRequiredNum(incidentForm.plantId, '归属厂站', { integer: true, min: 1 })
    if (pid === null) return
    const did = parseRequiredNum(incidentForm.datasetId, '关联涉敏数据集', { integer: true, min: 1 })
    if (did === null) return
    const incidentNo = incidentForm.incidentNo.trim()
    const evidenceDesc = incidentForm.evidenceDesc.trim()
    if (!incidentNo || !evidenceDesc) {
      toast.err('外泄事件单号与水印溯源证据描述均不能为空')
      return
    }
    let oid = 0
    if (String(incidentForm.orderId ?? '').trim() !== '') {
      const parsedOrderId = parseRequiredNum(incidentForm.orderId, '溯源导出单', { integer: true, min: 1 })
      if (parsedOrderId === null) return
      oid = parsedOrderId
    }
    const detectedAt = parseDateTimeIso(incidentForm.detectedAt, '外泄发现时间', false)
    if (detectedAt === undefined) return

    const payload = {
      plantId: pid,
      datasetId: did,
      incidentNo,
      severity: incidentForm.severity,
      evidenceDesc,
    }
    if (oid > 0) payload.orderId = oid
    if (detectedAt) payload.detectedAt = detectedAt

    const okMsg = incidentForm.severity === '严重外泄'
      ? '严重外泄事件已落库，已原子熔断数据集并吊销关联已核准导出单'
      : '一般违规事件已登记待处置'
    await execAndRefresh(
      () => biz.post(ROOT + '/incidents', payload),
      okMsg,
    )
  }

  const submitCloseIncident = async () => {
    if (!closeTarget) return
    await execAndRefresh(
      () => biz.put(`${ROOT}/incidents/${safeNum(closeTarget.id)}/close`, {
        closeNote: closeNote.trim(),
      }),
      '外泄溯源事件已异人双签核销闭环',
    )
  }

  const submitUnfreeze = async () => {
    const pid = parseRequiredNum(unfreezeForm.plantId, '归属厂站', { integer: true, min: 1 })
    if (pid === null) return
    const did = parseRequiredNum(unfreezeForm.datasetId, '关联熔断数据集', { integer: true, min: 1 })
    if (did === null) return
    const reqNo = unfreezeForm.reqNo.trim()
    const auditNote = unfreezeForm.auditNote.trim()
    if (!reqNo || !auditNote) {
      toast.err('解封申请单号与整改复核说明均不能为空')
      return
    }
    await execAndRefresh(
      () => biz.post(ROOT + '/unfreezes', {
        plantId: pid,
        datasetId: did,
        reqNo,
        auditNote,
      }),
      '熔断数据集整改解封申请已提交，等待三方异人双签审批',
    )
  }

  const submitUnfreezeReview = async () => {
    if (!unfreezeReviewTarget) return
    const endpoint = unfreezeReviewMode === 'approve'
      ? `${ROOT}/unfreezes/${safeNum(unfreezeReviewTarget.id)}/approve`
      : `${ROOT}/unfreezes/${safeNum(unfreezeReviewTarget.id)}/reject`
    const okMsg = unfreezeReviewMode === 'approve'
      ? '已通过三方异人审批，熔断数据集已原子恢复为开放审批'
      : '解封申请单已驳回'
    await execAndRefresh(
      () => biz.put(endpoint, { reviewNote: unfreezeReviewNote.trim() }),
      okMsg,
    )
  }

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">政务涉敏数据导出脱敏水印门禁与外泄熔断管控</h2>
          <p className="biz-muted">重要/核心级数据集强制脱敏水印核验、单次导出行数限额、原子下载次数配额核销及严重外泄一键熔断吊销与三方解封双签</p>
        </div>
      </div>

      {loadErr && <div className="biz-alert biz-err">加载失败：{loadErr.error}</div>}

      <div className="biz-stats" style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 12, marginBottom: 14 }}>
        <Stat k="开放审批数据集" v={openDatasetCount} unit="套" tone="green" sub={`目录总计 ${datasets.length} 套`} />
        <Stat k="可下载导出单" v={activeOrderCount} unit="单" tone="blue" sub={`累计已核销下载 ${totalUsedDownloads} 次`} />
        <Stat k="安全熔断禁出" v={frozenDatasetCount} unit="套" tone={frozenDatasetCount ? 'red' : 'green'} sub={`待处置外泄事件 ${pendingIncidentCount} 件`} />
        <Stat k="待审批解封单" v={pendingUnfreezeCount} unit="单" tone={pendingUnfreezeCount ? 'orange' : 'purple'} />
      </div>

      <FilterBar right={<Btn sm kind="soft" onClick={refresh}>刷新</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <Tabs items={TABS} value={tab} onChange={setTab} />

      {tab === 'datasets' && (
        <Card
          title="涉敏可导出政务数据集目录台账"
          sub="密级为重要或核心时由服务端强制开启脱敏水印门禁，单次导出行数须大于等于 1"
          ext={<Btn sm kind="pri" onClick={() => { setDatasetForm(initDatasetForm(defaultPlantId)); setModal('dataset') }}>+ 登记涉敏数据集</Btn>}
        >
          <Table columns={datasetCols} rows={datasets} loading={datasetsSt.loading} empty="暂无涉敏政务数据集台账" />
        </Card>
      )}

      {tab === 'orders' && (
        <Card
          title="批量数据导出审批与下载次数配额单"
          sub="核准须满足脱敏水印门禁、有效期与异人双签；执行下载采用事务原子配额核销，并发抢下绝不超次"
          ext={<Btn sm kind="pri" onClick={() => { setOrderForm(initOrderForm(defaultPlantId, '')); setModal('order') }}>+ 发起导出申请</Btn>}
        >
          <Table columns={orderCols} rows={orders} loading={ordersSt.loading} empty="暂无批量数据导出审批单" />
        </Card>
      )}

      {tab === 'incidents' && (
        <Card
          title="数据外泄 / 违规传播水印溯源事件单"
          sub="上报严重外泄立即原子熔断对应数据集、单调推进锁基线，并将关联已核准可下导出单原子吊销为安全吊销"
          ext={<Btn sm kind="danger" onClick={() => { setIncidentForm(initIncidentForm(defaultPlantId, '', '')); setModal('incident') }}>+ 上报外泄事件</Btn>}
        >
          <Table columns={incidentCols} rows={incidents} loading={incidentsSt.loading} empty="暂无数据外泄溯源事件" />
        </Card>
      )}

      {tab === 'unfreezes' && (
        <Card
          title="熔断数据集整改解封双签审批单"
          sub="仅安全熔断禁出数据集可提交；核准解封强制当前锁定读校验无待处置事件，且审批人须同时不同于申请人与熔断触发人"
          ext={<Btn sm kind="pri" onClick={() => { setUnfreezeForm(initUnfreezeForm(defaultPlantId, '')); setModal('unfreeze') }}>+ 提交解封申请</Btn>}
        >
          <Table columns={unfreezeCols} rows={unfreezes} loading={unfreezesSt.loading} empty="暂无熔断数据集解封审批单" />
        </Card>
      )}

      {modal === 'dataset' && (
        <Modal
          title="登记涉敏可导出政务数据集"
          onClose={closeModal}
          footer={(
            <>
              <Btn sm onClick={closeModal}>取消</Btn>
              <Btn sm kind="pri" loading={busy} onClick={submitDataset}>确认建档</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={datasetForm.plantId} onChange={v => setDatasetForm(f => ({ ...f, plantId: v }))} />
            </Field>
            <Field label="数据集编码" req>
              <Input placeholder="例如 DE-DS-202601" value={datasetForm.datasetCode} onChange={v => setDatasetForm(f => ({ ...f, datasetCode: v }))} />
            </Field>
            <Field label="数据集名称" full>
              <Input placeholder="选填，留空时默认与数据集编码一致" value={datasetForm.datasetName} onChange={v => setDatasetForm(f => ({ ...f, datasetName: v }))} />
            </Field>
            <Field label="政务业务域" req>
              <Select value={datasetForm.domainName} onChange={v => setDatasetForm(f => ({ ...f, domainName: v }))} options={DOMAIN_OPTIONS} />
            </Field>
            <Field label="数据密级" req>
              <Select
                value={datasetForm.secLevel}
                onChange={v => setDatasetForm(f => ({
                  ...f,
                  secLevel: v,
                  requireWatermark: (v === '重要' || v === '核心') ? true : f.requireWatermark,
                }))}
                options={SEC_LEVEL_OPTIONS}
              />
            </Field>
            <Field label="单次最大导出行数" req>
              <Input type="number" min="1" step="1" placeholder="请输入不小于 1 的整数" value={datasetForm.maxRowsPerExport} onChange={v => setDatasetForm(f => ({ ...f, maxRowsPerExport: v }))} />
            </Field>
            <Field
              label="脱敏水印门禁"
              hint={isStrictWatermark ? '重要/核心级数据集由服务端强制开启脱敏水印门禁' : '一般密级数据集可按需勾选'}
            >
              <Check
                checked={isStrictWatermark ? true : datasetForm.requireWatermark}
                disabled={isStrictWatermark}
                onChange={v => setDatasetForm(f => ({ ...f, requireWatermark: v }))}
              >
                强制要求脱敏核验与暗水印编码
              </Check>
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'order' && (
        <Modal
          title="发起批量数据导出审批单"
          onClose={closeModal}
          footer={(
            <>
              <Btn sm onClick={closeModal}>取消</Btn>
              <Btn sm kind="pri" loading={busy} onClick={submitOrder}>提交待异人核准</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={orderForm.plantId} onChange={v => setOrderForm(f => ({ ...f, plantId: v, datasetId: '' }))} />
            </Field>
            <Field label="目标涉敏数据集" req>
              <Select value={orderForm.datasetId} onChange={v => setOrderForm(f => ({ ...f, datasetId: v }))} options={openDatasetOptions} />
            </Field>
            <Field label="导出审批单号" req>
              <Input placeholder="例如 DE-ORD-202601" value={orderForm.orderNo} onChange={v => setOrderForm(f => ({ ...f, orderNo: v }))} />
            </Field>
            <Field label="数据接收单位" req>
              <Input placeholder="例如 市水务局运行监管处" value={orderForm.targetOrg} onChange={v => setOrderForm(f => ({ ...f, targetOrg: v }))} />
            </Field>
            <Field
              label="申请导出行数"
              req
              hint={selectedOrderDataset ? `须在 1 至 ${fmtN(safeNum(selectedOrderDataset.maxRowsPerExport), 0)} 行之间` : '须不超过所属数据集单次导出上限'}
            >
              <Input type="number" min="1" step="1" placeholder="请输入导出行数" value={orderForm.rowCount} onChange={v => setOrderForm(f => ({ ...f, rowCount: v }))} />
            </Field>
            <Field label="允许下载次数上限（1-5）" req>
              <Input type="number" min="1" max="5" step="1" placeholder="1 至 5 的整数" value={orderForm.maxDownloads} onChange={v => setOrderForm(f => ({ ...f, maxDownloads: v }))} />
            </Field>
            <Field label="有效期截止时间" req hint="必须晚于当前时间">
              <Input type="datetime-local" value={orderForm.expireAt} onChange={v => setOrderForm(f => ({ ...f, expireAt: v }))} />
            </Field>
            <Field
              label="数字水印编码"
              hint={selectedOrderDataset?.requireWatermark ? '所选数据集强制要求非空数字水印编码' : '若数据集开启水印门禁则必填'}
            >
              <Input placeholder="例如 WM-GOV-202601" value={orderForm.watermarkCode} onChange={v => setOrderForm(f => ({ ...f, watermarkCode: v }))} />
            </Field>
            <Field label="脱敏核验确认" full>
              <Check checked={orderForm.maskVerified} onChange={v => setOrderForm(f => ({ ...f, maskVerified: v }))}>
                已按涉敏字段规范完成脱敏预处理核验（开启水印门禁的数据集核准前必勾）
              </Check>
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'orderReview' && orderReviewTarget && (
        <Modal
          title={`${orderReviewMode === 'approve' ? '异人双签核准导出' : '驳回导出审批单'} · ${orderReviewTarget.orderNo}`}
          onClose={closeModal}
          footer={(
            <>
              <Btn sm onClick={closeModal}>取消</Btn>
              <Btn sm kind={orderReviewMode === 'approve' ? 'ok' : 'danger'} loading={busy} onClick={submitOrderReview}>
                {orderReviewMode === 'approve' ? '确认核准可下' : '确认驳回'}
              </Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="关联数据集">
              <Input value={datasetMap.get(orderReviewTarget.datasetId)?.datasetCode || `#${safeNum(orderReviewTarget.datasetId)}`} disabled />
            </Field>
            <Field label="接收单位 / 行数">
              <Input value={`${orderReviewTarget.targetOrg || '--'} · ${fmtN(safeNum(orderReviewTarget.rowCount), 0)} 行`} disabled />
            </Field>
            <Field label="脱敏与水印编码">
              <Input value={`${orderReviewTarget.maskVerified ? '已脱敏核验' : '未脱敏核验'} / ${orderReviewTarget.watermarkCode || '无'}`} disabled />
            </Field>
            <Field label="有效期截止">
              <Input value={fmtT(orderReviewTarget.expireAt)} disabled />
            </Field>
            <Field label={orderReviewMode === 'approve' ? '核准意见' : '驳回原因'} full hint="须由与导出申请人不同的审批人执行异人双签">
              <Area rows={2} placeholder="填写脱敏水印复核或驳回意见（选填）" value={orderReviewNote} onChange={setOrderReviewNote} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'incident' && (
        <Modal
          title="上报数据外泄 / 违规传播水印溯源事件"
          onClose={closeModal}
          footer={(
            <>
              <Btn sm onClick={closeModal}>取消</Btn>
              <Btn sm kind="danger" loading={busy} onClick={submitIncident}>确认上报事件</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={incidentForm.plantId} onChange={v => setIncidentForm(f => ({ ...f, plantId: v, datasetId: '', orderId: '' }))} />
            </Field>
            <Field label="关联涉敏数据集" req>
              <Select value={incidentForm.datasetId} onChange={v => setIncidentForm(f => ({ ...f, datasetId: v, orderId: '' }))} options={incidentDatasetOptions} />
            </Field>
            <Field label="溯源导出审批单">
              <Select value={incidentForm.orderId} onChange={v => setIncidentForm(f => ({ ...f, orderId: v }))} options={incidentOrderOptions} />
            </Field>
            <Field label="外泄事件单号" req>
              <Input placeholder="例如 DE-INC-202601" value={incidentForm.incidentNo} onChange={v => setIncidentForm(f => ({ ...f, incidentNo: v }))} />
            </Field>
            <Field label="严重级别" req>
              <Select value={incidentForm.severity} onChange={v => setIncidentForm(f => ({ ...f, severity: v }))} options={SEVERITY_OPTIONS} />
            </Field>
            <Field label="外泄发现时间" hint="不得晚于当前时间">
              <Input type="datetime-local" value={incidentForm.detectedAt} onChange={v => setIncidentForm(f => ({ ...f, detectedAt: v }))} />
            </Field>
            <Field label="水印溯源证据描述" req full>
              <Area rows={3} placeholder="记录外泄渠道、提取到的暗水印编码、违规传播范围及取证结论" value={incidentForm.evidenceDesc} onChange={v => setIncidentForm(f => ({ ...f, evidenceDesc: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'closeIncident' && closeTarget && (
        <Modal
          title={`异人双签核销外泄事件闭环 · ${closeTarget.incidentNo}`}
          onClose={closeModal}
          footer={(
            <>
              <Btn sm onClick={closeModal}>取消</Btn>
              <Btn sm kind="ok" loading={busy} onClick={submitCloseIncident}>确认核销闭环</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="关联数据集">
              <Input value={datasetMap.get(closeTarget.datasetId)?.datasetCode || `#${safeNum(closeTarget.datasetId)}`} disabled />
            </Field>
            <Field label="事件级别">
              <Input value={closeTarget.severity || '--'} disabled />
            </Field>
            <Field label="处置核销说明" full hint="须由与外泄事件上报人不同的人员执行核销闭环">
              <Area rows={3} placeholder="填写外泄副本追回、终端清理与问责闭环说明（选填）" value={closeNote} onChange={setCloseNote} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'unfreeze' && (
        <Modal
          title="提交熔断数据集整改解封审批单"
          onClose={closeModal}
          footer={(
            <>
              <Btn sm onClick={closeModal}>取消</Btn>
              <Btn sm kind="pri" loading={busy} onClick={submitUnfreeze}>提交待三方审批</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={unfreezeForm.plantId} onChange={v => setUnfreezeForm(f => ({ ...f, plantId: v, datasetId: '' }))} />
            </Field>
            <Field label="目标熔断数据集" req hint="仅安全熔断禁出状态数据集可提交，且同数据集禁止重复待审批解封单">
              <Select value={unfreezeForm.datasetId} onChange={v => setUnfreezeForm(f => ({ ...f, datasetId: v }))} options={frozenDatasetOptions} />
            </Field>
            <Field label="解封申请单号" req full>
              <Input placeholder="例如 DE-UNF-202601" value={unfreezeForm.reqNo} onChange={v => setUnfreezeForm(f => ({ ...f, reqNo: v }))} />
            </Field>
            <Field label="整改复核说明" req full>
              <Area rows={3} placeholder="填写脱敏策略升级、水印追溯加固与安全审计复检结论" value={unfreezeForm.auditNote} onChange={v => setUnfreezeForm(f => ({ ...f, auditNote: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'unfreezeReview' && unfreezeReviewTarget && (
        <Modal
          title={`${unfreezeReviewMode === 'approve' ? '三方异人双签核准解封' : '驳回解封申请'} · ${unfreezeReviewTarget.reqNo}`}
          onClose={closeModal}
          footer={(
            <>
              <Btn sm onClick={closeModal}>取消</Btn>
              <Btn sm kind={unfreezeReviewMode === 'approve' ? 'ok' : 'danger'} loading={busy} onClick={submitUnfreezeReview}>
                {unfreezeReviewMode === 'approve' ? '确认核准解封并开放审批' : '确认驳回申请'}
              </Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="关联熔断数据集">
              <Input value={datasetMap.get(unfreezeReviewTarget.datasetId)?.datasetCode || `#${safeNum(unfreezeReviewTarget.datasetId)}`} disabled />
            </Field>
            <Field label="解封申请人">
              <Input value={unfreezeReviewTarget.creator || '--'} disabled />
            </Field>
            <Field label="整改复核说明" full>
              <Area rows={2} value={unfreezeReviewTarget.auditNote || ''} disabled />
            </Field>
            <Field
              label={unfreezeReviewMode === 'approve' ? '三方解封审批意见' : '驳回说明'}
              full
              hint={unfreezeReviewMode === 'approve'
                ? '须校验该数据集下无任何待处置外泄事件且存在已闭环事件，且审批人须同时不同于申请人与熔断触发人'
                : '须由与解封申请人不同的人员执行驳回'}
            >
              <Area rows={2} placeholder="填写审批或驳回意见（选填）" value={unfreezeReviewNote} onChange={setUnfreezeReviewNote} />
            </Field>
          </div>
        </Modal>
      )}
    </div>
  )
}
