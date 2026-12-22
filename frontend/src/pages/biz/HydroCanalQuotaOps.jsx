import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, toast,
  PlantSelect, FilterBar, Tabs, Card, Table, Stat, Tag, Btn, Modal,
  Field, Input, Area, Select, fmtN, fmtT,
} from './kit'

const ROOT = '/t86-canal-quota'

const STATUS_TONE = {
  正常配水: 'green',
  超流红牌锁闸: 'red',
  定额耗尽: 'gray',
  待审批: 'orange',
  已核准解闸: 'green',
  已核销发放: 'green',
  已驳回: 'red',
}

const statusTag = v => <Tag c={STATUS_TONE[v] || 'gray'} dot>{v || '未知状态'}</Tag>
const listOf = st => (Array.isArray(st?.data?.list) ? st.data.list : [])

function safeNum(v, fallback = 0) {
  const n = Number(v)
  return Number.isFinite(n) ? n : fallback
}

function parseRequiredNum(raw, label) {
  const text = String(raw ?? '').trim()
  if (text === '') throw new Error(`请填写${label}`)
  const n = Number(text)
  if (!Number.isFinite(n)) throw new Error(`${label}必须为有效数值`)
  return n
}

function nowLocalInput() {
  const d = new Date()
  const pad = n => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

function toLocalISO(raw, label) {
  const text = String(raw ?? '').trim()
  if (!text) return undefined
  const d = new Date(text)
  if (Number.isNaN(d.getTime())) throw new Error(`${label}格式无效`)
  return d.toISOString()
}

const initQuotaForm = plantId => ({
  plantId,
  canalCode: '',
  canalName: '',
  year: String(new Date().getFullYear()),
  annualQuotaWanM3: '150',
  maxFlowM3s: '10.0',
})

const initReleaseForm = plantId => ({
  plantId,
  quotaId: '',
  releaseNo: '',
  flowM3s: '',
  volumeWanM3: '',
  releasedAt: nowLocalInput(),
  remark: '',
})

const initUnlockForm = plantId => ({
  plantId,
  quotaId: '',
  reqNo: '',
  checkNote: '',
})

const initRebateForm = plantId => ({
  plantId,
  quotaId: '',
  rebateNo: '',
  bankVoucher: '',
  savedWanM3: '',
  unitYuanPerWan: '1500',
  remark: '',
})

export default function HydroCanalQuotaOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('quotas')
  const [modal, setModal] = useState('')
  const [noteModal, setNoteModal] = useState(null)
  const [noteText, setNoteText] = useState('')
  const [quotaForm, setQuotaForm] = useState(() => initQuotaForm(''))
  const [releaseForm, setReleaseForm] = useState(() => initReleaseForm(''))
  const [unlockForm, setUnlockForm] = useState(() => initUnlockForm(''))
  const [rebateForm, setRebateForm] = useState(() => initRebateForm(''))
  const [tick, setTick] = useState(0)
  const [run, busy] = useAct()

  const params = useMemo(() => (plantId ? { plantId } : {}), [plantId])
  const quotasSt = useLoad(() => biz.get(`${ROOT}/quotas`, params), [plantId, tick])
  const releasesSt = useLoad(() => biz.get(`${ROOT}/releases`, params), [plantId, tick])
  const unlocksSt = useLoad(() => biz.get(`${ROOT}/unlocks`, params), [plantId, tick])
  const rebatesSt = useLoad(() => biz.get(`${ROOT}/rebates`, params), [plantId, tick])

  const quotas = listOf(quotasSt)
  const releases = listOf(releasesSt)
  const unlocks = listOf(unlocksSt)
  const rebates = listOf(rebatesSt)

  const plantMap = useMemo(
    () => new Map(plants.map(p => [safeNum(p.id), p.shortName || p.name || `灌区#${p.id}`])),
    [plants],
  )
  const quotaMap = useMemo(
    () => new Map(quotas.map(q => [safeNum(q.id), q])),
    [quotas],
  )

  const defaultPlantId = String(plantId || plants[0]?.id || '')

  // 厂站列表异步加载完成或弹窗打开时，自动补填默认归属水厂/灌区。
  useEffect(() => {
    if (!defaultPlantId) return
    if (modal === 'quota' && !quotaForm.plantId) {
      setQuotaForm(s => (s.plantId ? s : { ...s, plantId: defaultPlantId }))
    } else if (modal === 'release' && !releaseForm.plantId) {
      setReleaseForm(s => (s.plantId ? s : { ...s, plantId: defaultPlantId }))
    } else if (modal === 'unlock' && !unlockForm.plantId) {
      setUnlockForm(s => (s.plantId ? s : { ...s, plantId: defaultPlantId }))
    } else if (modal === 'rebate' && !rebateForm.plantId) {
      setRebateForm(s => (s.plantId ? s : { ...s, plantId: defaultPlantId }))
    }
  }, [modal, defaultPlantId, quotaForm.plantId, releaseForm.plantId, unlockForm.plantId, rebateForm.plantId])

  const refresh = () => setTick(n => n + 1)
  const closeModal = () => setModal('')
  const closeNoteModal = () => {
    setNoteModal(null)
    setNoteText('')
  }

  const execAction = async (fn, okMsg, after) => {
    const ok = await run(fn, okMsg)
    if (ok) {
      if (after) after()
      refresh()
    }
  }

  const openModal = kind => {
    const pid = defaultPlantId
    if (kind === 'quota') setQuotaForm(initQuotaForm(pid))
    if (kind === 'release') setReleaseForm(initReleaseForm(pid))
    if (kind === 'unlock') setUnlockForm(initUnlockForm(pid))
    if (kind === 'rebate') setRebateForm(initRebateForm(pid))
    setModal(kind)
  }

  const openNoteAction = (kind, row) => {
    setNoteText('')
    setNoteModal({ kind, row })
  }

  const quotaLabel = id => {
    const q = quotaMap.get(safeNum(id))
    return q ? `${q.canalCode} · ${q.canalName || q.canalCode}` : `干支渠#${safeNum(id)}`
  }

  const releaseQuotaOptions = useMemo(() => ([
    { v: '', n: '请选择放水干支渠' },
    ...quotas
      .filter(q => !releaseForm.plantId || String(q.plantId) === String(releaseForm.plantId))
      .map(q => ({
        v: String(q.id),
        n: `${q.canalCode} · ${q.canalName}（余 ${fmtN(q.remainingWanM3, 4)} 万m³ · 限流 ${fmtN(q.maxFlowM3s, 2)} m³/s · ${q.status}）`,
      })),
  ]), [quotas, releaseForm.plantId])

  const lockedQuotaOptions = useMemo(() => ([
    { v: '', n: '请选择超流红牌锁闸干支渠' },
    ...quotas
      .filter(q => q.status === '超流红牌锁闸' && (!unlockForm.plantId || String(q.plantId) === String(unlockForm.plantId)))
      .map(q => ({
        v: String(q.id),
        n: `${q.canalCode} · ${q.canalName}（红牌锁闸人：${q.lastLocker || '--'}）`,
      })),
  ]), [quotas, unlockForm.plantId])

  const rebateQuotaOptions = useMemo(() => ([
    { v: '', n: '请选择可回购节余水量的干支渠' },
    ...quotas
      .filter(q => q.status !== '超流红牌锁闸'
        && safeNum(q.remainingWanM3, 0) > 0
        && (!rebateForm.plantId || String(q.plantId) === String(rebateForm.plantId)))
      .map(q => ({
        v: String(q.id),
        n: `${q.canalCode} · ${q.canalName}（剩余可回购 ${fmtN(q.remainingWanM3, 4)} 万m³）`,
      })),
  ]), [quotas, rebateForm.plantId])

  const rebatePreviewYuan = useMemo(() => {
    const saved = Number(String(rebateForm.savedWanM3 ?? '').trim())
    const unit = Number(String(rebateForm.unitYuanPerWan ?? '').trim())
    if (!Number.isFinite(saved) || !Number.isFinite(unit) || saved <= 0 || unit <= 0) return null
    const prod = saved * unit
    if (!Number.isFinite(prod)) return null
    return prod
  }, [rebateForm.savedWanM3, rebateForm.unitYuanPerWan])

  const stats = useMemo(() => {
    const annualSum = quotas.reduce((s, q) => s + safeNum(q.annualQuotaWanM3, 0), 0)
    const usedSum = quotas.reduce((s, q) => s + safeNum(q.usedWanM3, 0), 0)
    const remSum = quotas.reduce((s, q) => s + safeNum(q.remainingWanM3, 0), 0)
    const lockedCount = quotas.filter(q => q.status === '超流红牌锁闸').length
    const exhaustedCount = quotas.filter(q => q.status === '定额耗尽').length
    const overFlowCount = releases.filter(r => r.overFlow).length
    const pendingUnlocks = unlocks.filter(u => u.status === '待审批').length
    const pendingRebates = rebates.filter(r => r.status === '待审批').length
    const paidRebateYuan = rebates
      .filter(r => r.status === '已核销发放')
      .reduce((s, r) => s + safeNum(r.rebateYuan, 0), 0)
    return {
      annualSum,
      usedSum,
      remSum,
      lockedCount,
      exhaustedCount,
      overFlowCount,
      pendingUnlocks,
      pendingRebates,
      paidRebateYuan,
    }
  }, [quotas, releases, unlocks, rebates])

  const tabs = useMemo(() => [
    { k: 'quotas', n: '干支渠定额台账', c: quotas.length },
    { k: 'releases', n: '渠首开闸放水核销', c: releases.length },
    { k: 'unlocks', n: '超流红牌解闸双签', c: unlocks.length },
    { k: 'rebates', n: '节水回购补贴双签', c: rebates.length },
  ], [quotas.length, releases.length, unlocks.length, rebates.length])

  const loadErr = [quotasSt, releasesSt, unlocksSt, rebatesSt].find(x => x.error)

  const quotaCols = [
    { k: 'canalCode', t: '干支渠编码' },
    { k: 'plantId', t: '归属水厂/灌区', r: row => plantMap.get(safeNum(row.plantId)) || `灌区#${safeNum(row.plantId)}` },
    { k: 'canalName', t: '干支渠名称', r: row => row.canalName || row.canalCode },
    { k: 'year', t: '年度', num: true, r: row => `${safeNum(row.year)}年` },
    { k: 'annualQuotaWanM3', t: '年度定额(万m³)', num: true, r: row => fmtN(row.annualQuotaWanM3, 4) },
    { k: 'usedWanM3', t: '已放水核销(万m³)', num: true, r: row => fmtN(row.usedWanM3, 4) },
    { k: 'remainingWanM3', t: '剩余可用(万m³)', num: true, r: row => fmtN(row.remainingWanM3, 4) },
    { k: 'maxFlowM3s', t: '限流红线(m³/s)', num: true, r: row => fmtN(row.maxFlowM3s, 2) },
    { k: 'lastLocker', t: '红牌触发人', r: row => row.lastLocker || '--' },
    { k: 'lastLockAt', t: '最近锁闸时间', r: row => fmtT(row.lastLockAt) },
    { k: 'status', t: '管控状态', r: row => statusTag(row.status) },
  ]

  const releaseCols = [
    { k: 'releaseNo', t: '放水核销单号' },
    { k: 'quotaId', t: '所属干支渠', r: row => quotaLabel(row.quotaId) },
    {
      k: 'flowM3s',
      t: '实测流量(m³/s)',
      num: true,
      r: row => {
        const v = safeNum(row.flowM3s, 0)
        return <span style={row.overFlow ? { color: '#ef4444', fontWeight: 600 } : undefined}>{fmtN(v, 2)}</span>
      },
    },
    { k: 'volumeWanM3', t: '本次水量(万m³)', num: true, r: row => fmtN(row.volumeWanM3, 4) },
    {
      k: 'overFlow',
      t: '过流门禁判定',
      r: row => (row.overFlow ? <Tag c="red" dot>超流红牌锁闸</Tag> : <Tag c="green" dot>合规核销放水</Tag>),
    },
    { k: 'operator', t: '闸门经办人', r: row => row.operator || '--' },
    { k: 'releasedAt', t: '开闸时间', r: row => fmtT(row.releasedAt) },
    { k: 'remark', t: '放水说明', r: row => row.remark || '--' },
  ]

  const unlockCols = [
    { k: 'reqNo', t: '解闸审批单号' },
    { k: 'quotaId', t: '关联干支渠', r: row => quotaLabel(row.quotaId) },
    { k: 'checkNote', t: '安全复检说明', r: row => row.checkNote || '--' },
    { k: 'creator', t: '申请人', r: row => row.creator || '--' },
    { k: 'approver', t: '三方审批人', r: row => row.approver || '--' },
    { k: 'approvedAt', t: '审批时间', r: row => fmtT(row.approvedAt) },
    { k: 'reviewNote', t: '审批意见', r: row => row.reviewNote || '--' },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
    {
      k: 'op',
      t: '操作',
      r: row => row.status === '待审批' && (
        <div style={{ display: 'flex', gap: 6 }}>
          <Btn
            sm
            kind="ok"
            loading={busy}
            onClick={() => execAction(
              () => biz.put(`${ROOT}/unlocks/${safeNum(row.id)}/approve`, {}),
              '已通过三方异人双签核准解闸，渠段恢复配水状态',
            )}
          >
            核准解闸
          </Btn>
          <Btn sm kind="danger" loading={busy} onClick={() => openNoteAction('rejectUnlock', row)}>
            驳回
          </Btn>
        </div>
      ),
    },
  ]

  const rebateCols = [
    { k: 'rebateNo', t: '节水补贴单号' },
    { k: 'quotaId', t: '关联干支渠', r: row => quotaLabel(row.quotaId) },
    { k: 'bankVoucher', t: '银行凭证号' },
    { k: 'savedWanM3', t: '节水回购量(万m³)', num: true, r: row => fmtN(row.savedWanM3, 4) },
    { k: 'unitYuanPerWan', t: '补贴单价(元/万m³)', num: true, r: row => fmtN(row.unitYuanPerWan, 2) },
    { k: 'rebateYuan', t: '补贴金额(元)', num: true, r: row => fmtN(row.rebateYuan, 2) },
    { k: 'creator', t: '申请人', r: row => row.creator || '--' },
    { k: 'approver', t: '双签审批人', r: row => row.approver || '--' },
    { k: 'approvedAt', t: '核销时间', r: row => fmtT(row.approvedAt) },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
    {
      k: 'op',
      t: '操作',
      r: row => row.status === '待审批' && (
        <div style={{ display: 'flex', gap: 6 }}>
          <Btn
            sm
            kind="pri"
            loading={busy}
            onClick={() => execAction(
              () => biz.put(`${ROOT}/rebates/${safeNum(row.id)}/approve`, {}),
              '节水回购补贴已异人双签核销发放，并同步扣减剩余可回购水量',
            )}
          >
            核销发放
          </Btn>
          <Btn sm kind="danger" loading={busy} onClick={() => openNoteAction('rejectRebate', row)}>
            驳回
          </Btn>
        </div>
      ),
    },
  ]

  const submitQuota = () => {
    let payload
    try {
      const pid = parseRequiredNum(quotaForm.plantId, '归属水厂/灌区')
      const year = parseRequiredNum(quotaForm.year, '配水年度')
      if (!Number.isInteger(year) || year < 2020 || year > 2100) {
        throw new Error('配水年度必须为 2020 至 2100 之间的整数')
      }
      const annualQuotaWanM3 = parseRequiredNum(quotaForm.annualQuotaWanM3, '年度农业配水定额')
      const maxFlowM3s = parseRequiredNum(quotaForm.maxFlowM3s, '渠首最大安全过流流量')
      const canalCode = quotaForm.canalCode.trim()
      const canalName = quotaForm.canalName.trim()
      if (!canalCode) throw new Error('请填写干支渠编码')
      if (!canalName) throw new Error('请填写干支渠名称')
      payload = {
        plantId: pid,
        canalCode,
        canalName,
        year,
        annualQuotaWanM3,
        maxFlowM3s,
      }
    } catch (e) {
      toast.err(e.message)
      return
    }
    execAction(() => biz.post(`${ROOT}/quotas`, payload), '干支渠年度农业配水定额台账已建档', closeModal)
  }

  const submitRelease = () => {
    let payload
    try {
      const pid = parseRequiredNum(releaseForm.plantId, '归属水厂/灌区')
      const qid = parseRequiredNum(releaseForm.quotaId, '放水干支渠')
      const flowM3s = parseRequiredNum(releaseForm.flowM3s, '实测开闸流量')
      const volumeWanM3 = parseRequiredNum(releaseForm.volumeWanM3, '本次放水量')
      const releasedAt = toLocalISO(releaseForm.releasedAt, '开闸放水时间')
      const releaseNo = releaseForm.releaseNo.trim()
      if (!releaseNo) throw new Error('请填写放水核销单号')
      payload = {
        plantId: pid,
        quotaId: qid,
        releaseNo,
        flowM3s,
        volumeWanM3,
        releasedAt,
        remark: releaseForm.remark.trim(),
      }
    } catch (e) {
      toast.err(e.message)
      return
    }
    execAction(() => biz.post(`${ROOT}/releases`, payload), '渠首开闸放水记录已提交并完成过流/定额原子核销', closeModal)
  }

  const submitUnlock = () => {
    let payload
    try {
      const pid = parseRequiredNum(unlockForm.plantId, '归属水厂/灌区')
      const qid = parseRequiredNum(unlockForm.quotaId, '超流红牌锁闸干支渠')
      const reqNo = unlockForm.reqNo.trim()
      const checkNote = unlockForm.checkNote.trim()
      if (!reqNo) throw new Error('请填写解闸审批单号')
      if (!checkNote) throw new Error('请填写安全复检说明')
      payload = {
        plantId: pid,
        quotaId: qid,
        reqNo,
        checkNote,
      }
    } catch (e) {
      toast.err(e.message)
      return
    }
    execAction(() => biz.post(`${ROOT}/unlocks`, payload), '超流红牌安全复检解闸申请单已提交待三方双签', closeModal)
  }

  const submitRebate = () => {
    let payload
    try {
      const pid = parseRequiredNum(rebateForm.plantId, '归属水厂/灌区')
      const qid = parseRequiredNum(rebateForm.quotaId, '关联干支渠')
      const savedWanM3 = parseRequiredNum(rebateForm.savedWanM3, '节水回购水量')
      const unitYuanPerWan = parseRequiredNum(rebateForm.unitYuanPerWan, '节水补贴单价')
      const rebateNo = rebateForm.rebateNo.trim()
      const bankVoucher = rebateForm.bankVoucher.trim()
      if (!rebateNo) throw new Error('请填写节水补贴单号')
      if (!bankVoucher) throw new Error('请填写银行凭证号')
      payload = {
        plantId: pid,
        quotaId: qid,
        rebateNo,
        bankVoucher,
        savedWanM3,
        unitYuanPerWan,
        remark: rebateForm.remark.trim(),
      }
    } catch (e) {
      toast.err(e.message)
      return
    }
    execAction(() => biz.post(`${ROOT}/rebates`, payload), '节水回购补贴核销单已提交待异人双签发放', closeModal)
  }

  const submitNoteAction = () => {
    if (!noteModal) return
    const { kind, row } = noteModal
    const id = safeNum(row.id)
    const body = noteText.trim() ? { reason: noteText.trim(), remark: noteText.trim() } : {}
    if (kind === 'rejectUnlock') {
      execAction(() => biz.put(`${ROOT}/unlocks/${id}/reject`, body), '超流红牌解闸审批单已异人驳回', closeNoteModal)
    } else if (kind === 'rejectRebate') {
      execAction(() => biz.put(`${ROOT}/rebates/${id}/reject`, body), '节水回购补贴单已异人驳回', closeNoteModal)
    }
  }

  const noteModalMeta = {
    rejectUnlock: {
      title: '异人驳回解闸申请单',
      ok: '确认驳回',
      kind: 'danger',
      placeholder: '选填驳回原因（例如渠首启闭机限位复测记录不完整）',
    },
    rejectRebate: {
      title: '异人驳回节水回购补贴单',
      ok: '确认驳回',
      kind: 'danger',
      placeholder: '选填驳回原因（例如银行凭证附件或节水量核算待补充）',
    },
  }

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">数字灌区用水定额原子核销、超流锁闸与节水回购管控</h2>
          <p className="biz-muted">
            干支渠年度农业配水定额原子扣减防超用、渠首超流自动红牌锁闸落库、安全复检三方异人双签解闸与节水回购补贴防反复套补核销
          </p>
        </div>
      </div>

      {loadErr && <div className="biz-alert biz-err">加载失败：{loadErr.error}</div>}

      <div className="biz-stats" style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 12, marginBottom: 14 }}>
        <Stat
          k="年度农业配水定额"
          v={fmtN(stats.annualSum, 2)}
          unit="万m³"
          tone="blue"
          sub={`干支渠 ${quotas.length} 条 · 定额耗尽 ${stats.exhaustedCount} 条`}
        />
        <Stat
          k="剩余可用配水定额"
          v={fmtN(stats.remSum, 2)}
          unit="万m³"
          tone="green"
          sub={`已放水核销 ${fmtN(stats.usedSum, 2)} 万m³`}
        />
        <Stat
          k="超流红牌锁闸渠段"
          v={stats.lockedCount}
          unit="条"
          tone="red"
          sub={`超流触发 ${stats.overFlowCount} 次 · 待审解闸 ${stats.pendingUnlocks} 宗`}
        />
        <Stat
          k="已核销节水补贴"
          v={fmtN(stats.paidRebateYuan, 2)}
          unit="元"
          tone="orange"
          sub={`待双签补贴单 ${stats.pendingRebates} 宗`}
        />
      </div>

      <FilterBar right={<Btn onClick={refresh}>刷新</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <Tabs items={tabs} value={tab} onChange={setTab} />

      {tab === 'quotas' && (
        <Card
          title="干支渠年度农业配水定额台账"
          sub="管控各干支渠年度定额、已放水核销量、剩余可配/可回购水量及渠首最大安全过流红线"
          ext={<Btn kind="pri" onClick={() => openModal('quota')}>+ 登记渠段定额</Btn>}
        >
          <Table columns={quotaCols} rows={quotas} loading={quotasSt.loading} empty="暂无干支渠年度配水定额台账" />
        </Card>
      )}

      {tab === 'releases' && (
        <Card
          title="渠首开闸放水与定额原子核销单"
          sub="实测流量超过限流红线自动持久化落库并触发超流红牌锁闸（不扣负定额）；正常放水原子扣减定额防并发超用"
          ext={<Btn kind="pri" onClick={() => openModal('release')}>+ 开闸放水核销</Btn>}
        >
          <Table columns={releaseCols} rows={releases} loading={releasesSt.loading} empty="暂无渠首开闸放水核销记录" />
        </Card>
      )}

      {tab === 'unlocks' && (
        <Card
          title="超流红牌安全复检解闸三方双签"
          sub="仅超流红牌锁闸渠段可提交且禁止重复待审；审批人须同时不同于解闸申请人与红牌触发人"
          ext={<Btn kind="pri" onClick={() => openModal('unlock')}>+ 提交复检解闸</Btn>}
        >
          <Table columns={unlockCols} rows={unlocks} loading={unlocksSt.loading} empty="暂无超流红牌解闸审批单" />
        </Card>
      )}

      {tab === 'rebates' && (
        <Card
          title="灌区节水精准补贴/水权回购核销单"
          sub="超流红牌锁闸渠段禁办；核销发放执行异人双签并原子扣减渠段剩余可回购水量，严防同一节余水量反复套补"
          ext={<Btn kind="pri" onClick={() => openModal('rebate')}>+ 申请节水补贴</Btn>}
        >
          <Table columns={rebateCols} rows={rebates} loading={rebatesSt.loading} empty="暂无节水回购补贴核销单" />
        </Card>
      )}

      {modal === 'quota' && (
        <Modal
          title="登记灌区干支渠年度配水定额"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitQuota}>确认建档</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属水厂/灌区" req>
              <PlantSelect
                plants={plants}
                all="请选择归属水厂/灌区"
                value={quotaForm.plantId}
                onChange={v => setQuotaForm(s => ({ ...s, plantId: v }))}
              />
            </Field>
            <Field label="干支渠编码" req>
              <Input placeholder="例如 CQ-CNL-202601" value={quotaForm.canalCode} onChange={v => setQuotaForm(s => ({ ...s, canalCode: v }))} />
            </Field>
            <Field label="干支渠名称" req>
              <Input placeholder="例如 东干渠一分干灌区" value={quotaForm.canalName} onChange={v => setQuotaForm(s => ({ ...s, canalName: v }))} />
            </Field>
            <Field label="配水年度" req>
              <Input type="number" min="2020" max="2100" step="1" value={quotaForm.year} onChange={v => setQuotaForm(s => ({ ...s, year: v }))} />
            </Field>
            <Field label="年度配水定额（万m³）" req>
              <Input type="number" min="0.0001" step="0.0001" value={quotaForm.annualQuotaWanM3} onChange={v => setQuotaForm(s => ({ ...s, annualQuotaWanM3: v }))} />
            </Field>
            <Field label="渠首最大安全流量（m³/s）" req hint="实测开闸流量超过此阈值将自动红牌锁闸">
              <Input type="number" min="0.0001" step="0.01" value={quotaForm.maxFlowM3s} onChange={v => setQuotaForm(s => ({ ...s, maxFlowM3s: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'release' && (
        <Modal
          title="登记渠首开闸放水与定额原子核销"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitRelease}>提交核销</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属水厂/灌区" req>
              <PlantSelect
                plants={plants}
                all="请选择归属水厂/灌区"
                value={releaseForm.plantId}
                onChange={v => setReleaseForm(s => ({ ...s, plantId: v, quotaId: '' }))}
              />
            </Field>
            <Field label="所属干支渠" req>
              <Select value={releaseForm.quotaId} onChange={v => setReleaseForm(s => ({ ...s, quotaId: v }))} options={releaseQuotaOptions} />
            </Field>
            <Field label="放水核销单号" req>
              <Input placeholder="例如 CQ-REL-202601" value={releaseForm.releaseNo} onChange={v => setReleaseForm(s => ({ ...s, releaseNo: v }))} />
            </Field>
            <Field label="开闸放水时间" req hint="不得晚于当前时间">
              <Input type="datetime-local" value={releaseForm.releasedAt} onChange={v => setReleaseForm(s => ({ ...s, releasedAt: v }))} />
            </Field>
            <Field label="实测开闸流量（m³/s）" req hint="大于渠段限流红线将自动红牌锁闸">
              <Input type="number" min="0.0001" step="0.01" placeholder="例如 8.5" value={releaseForm.flowM3s} onChange={v => setReleaseForm(s => ({ ...s, flowM3s: v }))} />
            </Field>
            <Field label="本次放水量（万m³）" req>
              <Input type="number" min="0.0001" step="0.0001" placeholder="例如 12.5" value={releaseForm.volumeWanM3} onChange={v => setReleaseForm(s => ({ ...s, volumeWanM3: v }))} />
            </Field>
            <Field label="放水调度说明" full>
              <Area rows={3} placeholder="记录轮灌片区、启闭闸门开度及渠道巡视情况" value={releaseForm.remark} onChange={v => setReleaseForm(s => ({ ...s, remark: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'unlock' && (
        <Modal
          title="提交超流红牌安全复检解闸申请"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="ok" loading={busy} onClick={submitUnlock}>提交待审批</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属水厂/灌区" req>
              <PlantSelect
                plants={plants}
                all="请选择归属水厂/灌区"
                value={unlockForm.plantId}
                onChange={v => setUnlockForm(s => ({ ...s, plantId: v, quotaId: '' }))}
              />
            </Field>
            <Field label="超流红牌锁闸干支渠" req>
              <Select value={unlockForm.quotaId} onChange={v => setUnlockForm(s => ({ ...s, quotaId: v }))} options={lockedQuotaOptions} />
            </Field>
            <Field label="解闸审批单号" req full>
              <Input placeholder="例如 CQ-UNL-202601" value={unlockForm.reqNo} onChange={v => setUnlockForm(s => ({ ...s, reqNo: v }))} />
            </Field>
            <Field label="安全复检说明" req full>
              <Area rows={3} placeholder="说明启闭机限位整改、渠道边坡安全巡检及复测过流可控结论" value={unlockForm.checkNote} onChange={v => setUnlockForm(s => ({ ...s, checkNote: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'rebate' && (
        <Modal
          title="申请节水精准补贴/水权回购核销"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitRebate}>提交待审批</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属水厂/灌区" req>
              <PlantSelect
                plants={plants}
                all="请选择归属水厂/灌区"
                value={rebateForm.plantId}
                onChange={v => setRebateForm(s => ({ ...s, plantId: v, quotaId: '' }))}
              />
            </Field>
            <Field label="关联干支渠" req>
              <Select value={rebateForm.quotaId} onChange={v => setRebateForm(s => ({ ...s, quotaId: v }))} options={rebateQuotaOptions} />
            </Field>
            <Field label="补贴核销单号" req>
              <Input placeholder="例如 CQ-RBT-202601" value={rebateForm.rebateNo} onChange={v => setRebateForm(s => ({ ...s, rebateNo: v }))} />
            </Field>
            <Field label="银行凭证号" req>
              <Input placeholder="例如 BV-CQ-202601" value={rebateForm.bankVoucher} onChange={v => setRebateForm(s => ({ ...s, bankVoucher: v }))} />
            </Field>
            <Field label="节水回购水量（万m³）" req>
              <Input type="number" min="0.0001" step="0.0001" placeholder="例如 10.5" value={rebateForm.savedWanM3} onChange={v => setRebateForm(s => ({ ...s, savedWanM3: v }))} />
            </Field>
            <Field
              label="补贴单价（元/万m³）"
              req
              hint={rebatePreviewYuan !== null ? `预计补贴金额约 ${fmtN(rebatePreviewYuan, 2)} 元（以服务端核算为准）` : '服务端自动核算金额并校验防溢出'}
            >
              <Input type="number" min="0.01" step="0.01" value={rebateForm.unitYuanPerWan} onChange={v => setRebateForm(s => ({ ...s, unitYuanPerWan: v }))} />
            </Field>
            <Field label="节水回购说明" full>
              <Area rows={3} placeholder="说明渠道衬砌、滴灌改造或用水户协会节水验收依据" value={rebateForm.remark} onChange={v => setRebateForm(s => ({ ...s, remark: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {noteModal && (
        <Modal
          title={noteModalMeta[noteModal.kind]?.title || '确认操作'}
          onClose={closeNoteModal}
          width={460}
          footer={(
            <>
              <Btn onClick={closeNoteModal}>取消</Btn>
              <Btn kind={noteModalMeta[noteModal.kind]?.kind || 'pri'} loading={busy} onClick={submitNoteAction}>
                {noteModalMeta[noteModal.kind]?.ok || '确定'}
              </Btn>
            </>
          )}
        >
          <Field label="驳回/审批意见（选填）" full>
            <Area
              rows={3}
              placeholder={noteModalMeta[noteModal.kind]?.placeholder || '填写操作备注'}
              value={noteText}
              onChange={setNoteText}
            />
          </Field>
        </Modal>
      )}
    </div>
  )
}
