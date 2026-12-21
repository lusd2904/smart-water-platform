import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, toast, fmtN, fmtT,
  Tabs, Card, Table, Stat, Tag, Btn, FilterBar, PlantSelect, Modal, Field, Input, Select, Area,
} from './kit'

const ROOT = '/t83-data-arch'

const TABS = [
  { k: 'batches', n: '归档批次台账' },
  { k: 'holds', n: '司法保全冻结' },
  { k: 'destroys', n: '期满销毁双签' },
  { k: 'certs', n: '销毁电子存证' },
]

const DOMAIN_OPTIONS = ['供水SCADA', '水质CMA', '热线工单', '财务计费', '政务报送'].map(v => ({ v, n: v }))

const SEC_LEVEL_OPTIONS = [
  { v: '内部', n: '内部（最短留存 365 天）' },
  { v: '受控', n: '受控（最短留存 1095 天）' },
  { v: '涉密', n: '涉密（最短留存 1825 天）' },
]

const MIN_RETENTION_DAYS = {
  内部: 365,
  受控: 1095,
  涉密: 1825,
}

const METHOD_OPTIONS = ['物理消磁', '密码擦除', '受控覆写'].map(v => ({ v, n: v }))

const STATUS_COLOR = {
  留存保护中: 'blue',
  司法保全冻结: 'red',
  待销毁: 'orange',
  已销毁: 'gray',
  生效中: 'red',
  已解除: 'green',
  待审批: 'orange',
  已核准: 'green',
  已驳回: 'gray',
}

const SEC_COLOR = {
  内部: 'blue',
  受控: 'orange',
  涉密: 'red',
}

const statusTag = s => <Tag c={STATUS_COLOR[s] || 'gray'} dot>{s || '未知状态'}</Tag>
const secTag = s => <Tag c={SEC_COLOR[s] || 'gray'}>{s || '--'}</Tag>
const listOf = st => st.data?.list || []
const safeNum = v => {
  const n = Number(v)
  return Number.isFinite(n) ? n : 0
}

function parseRequiredNum(raw, label, { integer = false, min = 0 } = {}) {
  const s = String(raw ?? '').trim()
  if (!s) {
    toast.err(`请填写${label}`)
    return null
  }
  const n = Number(s)
  if (!Number.isFinite(n) || n <= min) {
    toast.err(`${label}必须为大于 ${min} 的有效数字`)
    return null
  }
  if (integer && !Number.isInteger(n)) {
    toast.err(`${label}必须为大于 ${min} 的整数`)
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

function initBatchForm(plantId = '') {
  const now = new Date()
  const retain = new Date(now.getTime() + 1096 * 24 * 3600 * 1000)
  return {
    plantId,
    batchNo: '',
    datasetName: '',
    dataDomain: '供水SCADA',
    secLevel: '受控',
    recordCount: '',
    sizeMb: '',
    archivedAt: toLocalDateTimeInput(now),
    retainUntil: toLocalDateTimeInput(retain),
  }
}

function initHoldForm(plantId = '', batchId = '') {
  return {
    plantId,
    batchId,
    holdNo: '',
    caseNo: '',
    reason: '',
    issuedAt: toLocalDateTimeInput(new Date()),
  }
}

function initDestroyForm(plantId = '', batchId = '') {
  return {
    plantId,
    batchId,
    reqNo: '',
    method: '密码擦除',
    reason: '',
  }
}

export default function DataRetentionArchOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('batches')
  const [tick, setTick] = useState(0)
  const [modal, setModal] = useState('')

  const [batchForm, setBatchForm] = useState(() => initBatchForm(''))
  const [holdForm, setHoldForm] = useState(() => initHoldForm('', ''))
  const [destroyForm, setDestroyForm] = useState(() => initDestroyForm('', ''))
  const [releaseTarget, setReleaseTarget] = useState(null)
  const [releaseNote, setReleaseNote] = useState('')
  const [reviewTarget, setReviewTarget] = useState(null)
  const [reviewMode, setReviewMode] = useState('approve')
  const [reviewNote, setReviewNote] = useState('')

  const [run, busy] = useAct()
  const params = useMemo(() => (plantId ? { plantId } : {}), [plantId])

  const batchesSt = useLoad(() => biz.get(ROOT + '/batches', params), [plantId, tick])
  const holdsSt = useLoad(() => biz.get(ROOT + '/holds', params), [plantId, tick])
  const destroysSt = useLoad(() => biz.get(ROOT + '/destroys', params), [plantId, tick])
  const certsSt = useLoad(() => biz.get(ROOT + '/certs', params), [plantId, tick])

  const batches = listOf(batchesSt)
  const holds = listOf(holdsSt)
  const destroys = listOf(destroysSt)
  const certs = listOf(certsSt)

  const batchMap = useMemo(() => new Map(batches.map(b => [b.id, b])), [batches])
  const destroyMap = useMemo(() => new Map(destroys.map(d => [d.id, d])), [destroys])

  const defaultPlantId = String(plantId || plants[0]?.id || '')
  const refresh = () => setTick(n => n + 1)
  const closeModal = () => {
    setModal('')
    setReleaseTarget(null)
    setReleaseNote('')
    setReviewTarget(null)
    setReviewNote('')
  }

  const execAndRefresh = async (fn, okMsg, closeAfter = true) => {
    const ok = await run(fn, okMsg)
    if (ok) {
      if (closeAfter) closeModal()
      refresh()
    }
  }

  const frozenBatchCount = batches.filter(b => b.status === '司法保全冻结').length
  const activeHoldCount = holds.filter(h => h.status === '生效中').length
  const pendingDestroyCount = destroys.filter(d => d.status === '待审批').length
  const loadErr = [batchesSt, holdsSt, destroysSt, certsSt].find(s => s.error)

  const holdableBatchOptions = useMemo(() => ([
    { v: '', n: '请选择可冻结归档批次' },
    ...batches
      .filter(b => b.status !== '已销毁' && (!holdForm.plantId || String(b.plantId) === String(holdForm.plantId)))
      .map(b => ({
        v: String(b.id),
        n: `${b.batchNo} · ${b.dataDomain}（${b.secLevel} · ${b.status}）`,
      })),
  ]), [batches, holdForm.plantId])

  const destroyableBatchOptions = useMemo(() => ([
    { v: '', n: '请选择留存期满且未冻结批次' },
    ...batches
      .filter(b => b.status === '留存保护中' && (!destroyForm.plantId || String(b.plantId) === String(destroyForm.plantId)))
      .map(b => {
        const expired = b.retainUntil && new Date(b.retainUntil).getTime() <= Date.now()
        return {
          v: String(b.id),
          n: `${b.batchNo} · ${b.dataDomain}（${b.secLevel} · ${expired ? '已到期' : '保护期内'}）`,
        }
      }),
  ]), [batches, destroyForm.plantId])

  const openHoldForBatch = row => {
    setHoldForm(initHoldForm(String(row.plantId), String(row.id)))
    setModal('hold')
  }

  const openDestroyForBatch = row => {
    setDestroyForm(initDestroyForm(String(row.plantId), String(row.id)))
    setModal('destroy')
  }

  const openReleaseModal = row => {
    setReleaseTarget(row)
    setReleaseNote('')
    setModal('release')
  }

  const openReviewModal = (row, mode) => {
    setReviewTarget(row)
    setReviewMode(mode)
    setReviewNote('')
    setModal('review')
  }

  const batchCols = [
    { k: 'batchNo', t: '归档批次号', r: r => r.batchNo || '--' },
    { k: 'datasetName', t: '数据集名称', r: r => r.datasetName || '--' },
    { k: 'dataDomain', t: '数据域', r: r => <Tag c="blue">{r.dataDomain || '--'}</Tag> },
    { k: 'secLevel', t: '数据分级', r: r => secTag(r.secLevel) },
    { k: 'recordCount', t: '记录条数', num: true, r: r => safeNum(r.recordCount).toLocaleString('zh-CN') },
    { k: 'sizeMb', t: '体量(MB)', num: true, r: r => fmtN(safeNum(r.sizeMb), 2) },
    { k: 'archivedAt', t: '归档时间', r: r => fmtT(r.archivedAt) },
    { k: 'retainUntil', t: '留存到期时间', r: r => fmtT(r.retainUntil) },
    { k: 'creator', t: '归档人', r: r => r.creator || '--' },
    { k: 'status', t: '状态', r: r => statusTag(r.status) },
    {
      k: 'op',
      t: '操作',
      r: r => (
        <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
          {r.status !== '已销毁' && (
            <Btn sm kind="danger" onClick={() => openHoldForBatch(r)}>司法冻结</Btn>
          )}
          {r.status === '留存保护中' && (
            <Btn sm kind="pri" onClick={() => openDestroyForBatch(r)}>申请销毁</Btn>
          )}
          {r.status === '已销毁' && <span className="biz-muted">--</span>}
        </div>
      ),
    },
  ]

  const holdCols = [
    { k: 'holdNo', t: '冻结单号', r: r => r.holdNo || '--' },
    { k: 'batchId', t: '关联归档批次', r: r => batchMap.get(r.batchId)?.batchNo || `#${safeNum(r.batchId)}` },
    { k: 'caseNo', t: '案件/审计文号', r: r => r.caseNo || '--' },
    { k: 'reason', t: '冻结事由', r: r => r.reason || '--' },
    { k: 'issuer', t: '下达人', r: r => r.issuer || '--' },
    { k: 'issuedAt', t: '下达时间', r: r => fmtT(r.issuedAt) },
    { k: 'releaser', t: '解除审批人', r: r => r.releaser || '--' },
    { k: 'releasedAt', t: '解除时间', r: r => fmtT(r.releasedAt) },
    { k: 'status', t: '状态', r: r => statusTag(r.status) },
    {
      k: 'op',
      t: '操作',
      r: r => (
        r.status === '生效中'
          ? <Btn sm kind="ok" loading={busy} onClick={() => openReleaseModal(r)}>异人解除冻结</Btn>
          : <span className="biz-muted">--</span>
      ),
    },
  ]

  const destroyCols = [
    { k: 'reqNo', t: '销毁申请单号', r: r => r.reqNo || '--' },
    { k: 'batchId', t: '关联归档批次', r: r => batchMap.get(r.batchId)?.batchNo || `#${safeNum(r.batchId)}` },
    { k: 'method', t: '销毁方式', r: r => <Tag c="purple">{r.method || '--'}</Tag> },
    { k: 'reason', t: '申请说明', r: r => r.reason || '--' },
    { k: 'creator', t: '申请人', r: r => r.creator || '--' },
    { k: 'approver', t: '双签审批人', r: r => r.approver || '--' },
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
              <Btn sm kind="ok" loading={busy} onClick={() => openReviewModal(r, 'approve')}>双签核准</Btn>
              <Btn sm kind="danger" loading={busy} onClick={() => openReviewModal(r, 'reject')}>驳回</Btn>
            </div>
          )
          : <span className="biz-muted">--</span>
      ),
    },
  ]

  const certCols = [
    { k: 'certNo', t: '销毁存证编号', r: r => r.certNo || '--' },
    { k: 'batchNo', t: '归档批次号', r: r => r.batchNo || batchMap.get(r.batchId)?.batchNo || `#${safeNum(r.batchId)}` },
    { k: 'reqId', t: '关联销毁单', r: r => destroyMap.get(r.reqId)?.reqNo || `#${safeNum(r.reqId)}` },
    { k: 'method', t: '执行销毁方式', r: r => <Tag c="purple">{r.method || '--'}</Tag> },
    {
      k: 'digestSha256',
      t: 'SHA-256 存证摘要',
      r: r => (
        <span title={r.digestSha256 || ''} style={{ fontFamily: 'monospace', fontSize: 12 }}>
          {r.digestSha256 ? `${r.digestSha256.slice(0, 16)}…${r.digestSha256.slice(-8)}` : '--'}
        </span>
      ),
    },
    { k: 'issuer', t: '签发审批人', r: r => r.issuer || '--' },
    { k: 'issuedAt', t: '签发时间', r: r => fmtT(r.issuedAt) },
  ]

  const submitBatch = async () => {
    const pid = parseRequiredNum(batchForm.plantId, '归属厂站', { integer: true, min: 0 })
    if (pid === null) return
    const batchNo = batchForm.batchNo.trim()
    if (!batchNo) { toast.err('请填写归档批次号'); return }
    const recordCount = parseRequiredNum(batchForm.recordCount, '归档记录条数', { integer: true, min: 0 })
    if (recordCount === null) return
    const sizeMb = parseRequiredNum(batchForm.sizeMb, '归档数据体量(MB)', { min: 0 })
    if (sizeMb === null) return
    const archivedAt = parseDateTimeIso(batchForm.archivedAt, '归档时间', true)
    if (archivedAt === undefined) return
    const retainUntil = parseDateTimeIso(batchForm.retainUntil, '留存到期时间', true)
    if (retainUntil === undefined) return

    await execAndRefresh(
      () => biz.post(ROOT + '/batches', {
        plantId: pid,
        batchNo,
        datasetName: batchForm.datasetName.trim(),
        dataDomain: batchForm.dataDomain,
        secLevel: batchForm.secLevel,
        recordCount,
        sizeMb,
        archivedAt,
        retainUntil,
      }),
      '政务数据归档批次已登记并进入留存保护期',
    )
  }

  const submitHold = async () => {
    const pid = parseRequiredNum(holdForm.plantId, '归属厂站', { integer: true, min: 0 })
    if (pid === null) return
    const bid = parseRequiredNum(holdForm.batchId, '关联归档批次', { integer: true, min: 0 })
    if (bid === null) return
    const holdNo = holdForm.holdNo.trim()
    const caseNo = holdForm.caseNo.trim()
    const reason = holdForm.reason.trim()
    if (!holdNo || !caseNo || !reason) {
      toast.err('冻结单号、案件/审计文号与冻结事由均不能为空')
      return
    }
    const issuedAt = parseDateTimeIso(holdForm.issuedAt, '冻结下达时间', false)
    if (issuedAt === undefined) return

    const payload = {
      plantId: pid,
      batchId: bid,
      holdNo,
      caseNo,
      reason,
    }
    if (issuedAt) payload.issuedAt = issuedAt

    await execAndRefresh(
      () => biz.post(ROOT + '/holds', payload),
      '司法保全冻结单已生效，归档批次已锁定禁删',
    )
  }

  const submitRelease = async () => {
    if (!releaseTarget) return
    await execAndRefresh(
      () => biz.put(`${ROOT}/holds/${safeNum(releaseTarget.id)}/release`, {
        releaseNote: releaseNote.trim(),
      }),
      '司法保全冻结单已异人双签解除',
    )
  }

  const submitDestroy = async () => {
    const pid = parseRequiredNum(destroyForm.plantId, '归属厂站', { integer: true, min: 0 })
    if (pid === null) return
    const bid = parseRequiredNum(destroyForm.batchId, '关联归档批次', { integer: true, min: 0 })
    if (bid === null) return
    const reqNo = destroyForm.reqNo.trim()
    if (!reqNo) { toast.err('请填写销毁申请单号'); return }

    await execAndRefresh(
      () => biz.post(ROOT + '/destroys', {
        plantId: pid,
        batchId: bid,
        reqNo,
        method: destroyForm.method,
        reason: destroyForm.reason.trim(),
      }),
      '期满销毁申请已提交，等待异人双签审批',
    )
  }

  const submitReview = async () => {
    if (!reviewTarget) return
    const endpoint = reviewMode === 'approve'
      ? `${ROOT}/destroys/${safeNum(reviewTarget.id)}/approve`
      : `${ROOT}/destroys/${safeNum(reviewTarget.id)}/reject`
    const okMsg = reviewMode === 'approve'
      ? '期满销毁已双签核准，归档批次已销毁并颁发唯一电子存证'
      : '销毁申请单已驳回'
    await execAndRefresh(
      () => biz.put(endpoint, { reviewNote: reviewNote.trim() }),
      okMsg,
    )
  }

  const selectedMinDays = MIN_RETENTION_DAYS[batchForm.secLevel] || 365

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">政务数据归档留存与销毁双签管控</h2>
          <p className="biz-muted">分级法定最短留存期禁删锁、司法保全/审计冻结门禁、期满销毁异人双签与 SHA-256 电子存证原子发证</p>
        </div>
      </div>

      {loadErr && <div className="biz-alert biz-err">加载失败：{loadErr.error}</div>}

      <div className="biz-stats" style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 12, marginBottom: 14 }}>
        <Stat k="归档批次总数" v={batches.length} unit="批" tone="blue" sub={`已销毁 ${batches.filter(b => b.status === '已销毁').length} 批`} />
        <Stat k="司法保全冻结" v={frozenBatchCount} unit="批" tone={frozenBatchCount ? 'red' : 'green'} sub={`生效冻结单 ${activeHoldCount} 份`} />
        <Stat k="待审批销毁单" v={pendingDestroyCount} unit="单" tone={pendingDestroyCount ? 'orange' : 'green'} />
        <Stat k="已发销毁电子存证" v={certs.length} unit="份" tone="purple" />
      </div>

      <FilterBar right={<Btn sm kind="soft" onClick={refresh}>刷新</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <Tabs items={TABS} value={tab} onChange={setTab} />

      {tab === 'batches' && (
        <Card
          title="政务数据归档批次台账"
          sub="按密级强制校核最短法定留存天数（涉密 ≥1825天 / 受控 ≥1095天 / 内部 ≥365天），留存期内严禁销毁"
          ext={<Btn sm kind="pri" onClick={() => { setBatchForm(initBatchForm(defaultPlantId)); setModal('batch') }}>+ 登记归档批次</Btn>}
        >
          <Table columns={batchCols} rows={batches} loading={batchesSt.loading} empty="暂无政务数据归档批次记录" />
        </Card>
      )}

      {tab === 'holds' && (
        <Card
          title="司法保全与审计冻结单"
          sub="下达冻结单自动锁定批次为司法保全冻结并阻断销毁；须异人双签解除且同批次无生效冻结单时方可恢复留存保护中"
          ext={<Btn sm kind="danger" onClick={() => { setHoldForm(initHoldForm(defaultPlantId, '')); setModal('hold') }}>+ 下达司法冻结</Btn>}
        >
          <Table columns={holdCols} rows={holds} loading={holdsSt.loading} empty="暂无司法保全或审计冻结单" />
        </Card>
      )}

      {tab === 'destroys' && (
        <Card
          title="期满销毁申请与双签审批"
          sub="强校验留存期届满且无生效冻结单，同批次严禁重复待审批申请；异人双签核准后事务内原子销毁并唯一发证"
          ext={<Btn sm kind="pri" onClick={() => { setDestroyForm(initDestroyForm(defaultPlantId, '')); setModal('destroy') }}>+ 发起期满销毁</Btn>}
        >
          <Table columns={destroyCols} rows={destroys} loading={destroysSt.loading} empty="暂无期满销毁申请记录" />
        </Card>
      )}

      {tab === 'certs' && (
        <Card
          title="数据销毁电子存证台账"
          sub="由服务端在双签核准事务内自动签发并生成 SHA-256 哈希摘要，一包一证严防重复签发"
        >
          <Table columns={certCols} rows={certs} loading={certsSt.loading} empty="暂无数据销毁电子存证" />
        </Card>
      )}

      {modal === 'batch' && (
        <Modal
          title="登记政务数据归档批次"
          onClose={closeModal}
          footer={(
            <>
              <Btn sm onClick={closeModal}>取消</Btn>
              <Btn sm kind="pri" loading={busy} onClick={submitBatch}>确认归档登记</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={batchForm.plantId} onChange={v => setBatchForm(f => ({ ...f, plantId: v }))} />
            </Field>
            <Field label="归档批次号" req>
              <Input placeholder="例如 DA-BAT-202601" value={batchForm.batchNo} onChange={v => setBatchForm(f => ({ ...f, batchNo: v }))} />
            </Field>
            <Field label="数据集名称" full>
              <Input placeholder="例如 2026年Q1出厂水水质CMA检测归档包" value={batchForm.datasetName} onChange={v => setBatchForm(f => ({ ...f, datasetName: v }))} />
            </Field>
            <Field label="数据域" req>
              <Select value={batchForm.dataDomain} onChange={v => setBatchForm(f => ({ ...f, dataDomain: v }))} options={DOMAIN_OPTIONS} />
            </Field>
            <Field label="数据分级" req hint={`当前分级法定最短留存期：不少于 ${selectedMinDays} 天`}>
              <Select value={batchForm.secLevel} onChange={v => setBatchForm(f => ({ ...f, secLevel: v }))} options={SEC_LEVEL_OPTIONS} />
            </Field>
            <Field label="归档记录条数" req>
              <Input type="number" min="1" step="1" placeholder="请输入正整数" value={batchForm.recordCount} onChange={v => setBatchForm(f => ({ ...f, recordCount: v }))} />
            </Field>
            <Field label="数据体量（MB）" req>
              <Input type="number" min="0.01" step="0.01" placeholder="保留两位小数" value={batchForm.sizeMb} onChange={v => setBatchForm(f => ({ ...f, sizeMb: v }))} />
            </Field>
            <Field label="归档时间" req hint="不得晚于当前时间">
              <Input type="datetime-local" value={batchForm.archivedAt} onChange={v => setBatchForm(f => ({ ...f, archivedAt: v }))} />
            </Field>
            <Field label="留存到期时间" req hint={`须晚于归档时间至少 ${selectedMinDays} 天`}>
              <Input type="datetime-local" value={batchForm.retainUntil} onChange={v => setBatchForm(f => ({ ...f, retainUntil: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'hold' && (
        <Modal
          title="下达司法保全 / 审计冻结单"
          onClose={closeModal}
          footer={(
            <>
              <Btn sm onClick={closeModal}>取消</Btn>
              <Btn sm kind="danger" loading={busy} onClick={submitHold}>确认下达并冻结</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={holdForm.plantId} onChange={v => setHoldForm(f => ({ ...f, plantId: v, batchId: '' }))} />
            </Field>
            <Field label="目标归档批次" req>
              <Select value={holdForm.batchId} onChange={v => setHoldForm(f => ({ ...f, batchId: v }))} options={holdableBatchOptions} />
            </Field>
            <Field label="冻结单号" req>
              <Input placeholder="例如 DA-HOLD-202601" value={holdForm.holdNo} onChange={v => setHoldForm(f => ({ ...f, holdNo: v }))} />
            </Field>
            <Field label="案件号 / 审计文号" req>
              <Input placeholder="例如 （2026）水审保字第018号" value={holdForm.caseNo} onChange={v => setHoldForm(f => ({ ...f, caseNo: v }))} />
            </Field>
            <Field label="冻结下达时间" full hint="不得晚于当前时间">
              <Input type="datetime-local" value={holdForm.issuedAt} onChange={v => setHoldForm(f => ({ ...f, issuedAt: v }))} />
            </Field>
            <Field label="保全冻结事由" req full>
              <Area rows={3} placeholder="填写司法协查、合规审计或争议保全具体事由" value={holdForm.reason} onChange={v => setHoldForm(f => ({ ...f, reason: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'release' && releaseTarget && (
        <Modal
          title={`异人双签解除司法冻结 · ${releaseTarget.holdNo}`}
          onClose={closeModal}
          footer={(
            <>
              <Btn sm onClick={closeModal}>取消</Btn>
              <Btn sm kind="ok" loading={busy} onClick={submitRelease}>确认解除冻结</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="关联归档批次">
              <Input value={batchMap.get(releaseTarget.batchId)?.batchNo || `#${safeNum(releaseTarget.batchId)}`} disabled />
            </Field>
            <Field label="案件/审计文号">
              <Input value={releaseTarget.caseNo || '--'} disabled />
            </Field>
            <Field label="解除冻结复核说明" full hint="须由与冻结下达人不同的审批人执行；仅当该批次无其他生效冻结单时恢复为留存保护中">
              <Area rows={3} placeholder="填写解除裁定文号或审计结案核验说明（选填）" value={releaseNote} onChange={setReleaseNote} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'destroy' && (
        <Modal
          title="提交期满数据销毁申请"
          onClose={closeModal}
          footer={(
            <>
              <Btn sm onClick={closeModal}>取消</Btn>
              <Btn sm kind="pri" loading={busy} onClick={submitDestroy}>提交待双签审批</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={destroyForm.plantId} onChange={v => setDestroyForm(f => ({ ...f, plantId: v, batchId: '' }))} />
            </Field>
            <Field label="待销毁归档批次" req hint="服务端将严格校验留存期届满、非司法冻结且无重复待审批单">
              <Select value={destroyForm.batchId} onChange={v => setDestroyForm(f => ({ ...f, batchId: v }))} options={destroyableBatchOptions} />
            </Field>
            <Field label="销毁申请单号" req>
              <Input placeholder="例如 DA-REQ-202601" value={destroyForm.reqNo} onChange={v => setDestroyForm(f => ({ ...f, reqNo: v }))} />
            </Field>
            <Field label="销毁方式" req>
              <Select value={destroyForm.method} onChange={v => setDestroyForm(f => ({ ...f, method: v }))} options={METHOD_OPTIONS} />
            </Field>
            <Field label="销毁申请说明" full>
              <Area rows={3} placeholder="填写到期核验结论、介质清理范围与备份副本同步销毁方案" value={destroyForm.reason} onChange={v => setDestroyForm(f => ({ ...f, reason: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'review' && reviewTarget && (
        <Modal
          title={`${reviewMode === 'approve' ? '异人双签核准销毁并原子发证' : '驳回销毁申请'} · ${reviewTarget.reqNo}`}
          onClose={closeModal}
          footer={(
            <>
              <Btn sm onClick={closeModal}>取消</Btn>
              <Btn sm kind={reviewMode === 'approve' ? 'ok' : 'danger'} loading={busy} onClick={submitReview}>
                {reviewMode === 'approve' ? '确认核准销毁并签发存证' : '确认驳回申请'}
              </Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="关联归档批次">
              <Input value={batchMap.get(reviewTarget.batchId)?.batchNo || `#${safeNum(reviewTarget.batchId)}`} disabled />
            </Field>
            <Field label="销毁方式">
              <Input value={reviewTarget.method || '--'} disabled />
            </Field>
            <Field
              label={reviewMode === 'approve' ? '双签核准意见' : '驳回说明'}
              full
              hint={reviewMode === 'approve'
                ? '须由与申请人不同的审批人执行；事务内将再次行锁核验无生效冻结单且已到期，并自动签发唯一 SHA-256 电子存证'
                : '驳回后若批次无生效冻结单与其他待审批销毁单，批次将自动恢复为留存保护中'}
            >
              <Area rows={3} placeholder="填写审批核验或驳回意见（选填）" value={reviewNote} onChange={setReviewNote} />
            </Field>
          </div>
        </Modal>
      )}
    </div>
  )
}
