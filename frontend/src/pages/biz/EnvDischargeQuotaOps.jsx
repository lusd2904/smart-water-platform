import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, PlantSelect, Tabs, Card, Table, Stat,
  Tag, Btn, Modal, Field, Input, Area, Select, FilterBar, fmtN, fmtT,
  toast, askText,
} from './kit'

const ROOT = '/t84-env-discharge'

const TABS = [
  { k: 'quotas', n: '排污许可配额' },
  { k: 'samples', n: '排口监测核销' },
  { k: 'rectifies', n: '超标溯源整改' },
  { k: 'unlocks', n: '复测解锁双签' },
]

const POLLUTANT_OPTIONS = [
  { v: 'COD', n: 'COD（化学需氧量）' },
  { v: '氨氮', n: '氨氮（NH3-N）' },
  { v: '总氮', n: '总氮（TN）' },
  { v: '总磷', n: '总磷（TP）' },
]

const POLLUTANT_COLOR = {
  COD: 'blue',
  氨氮: 'purple',
  总氮: 'orange',
  总磷: 'green',
}

const STATUS_COLOR = {
  正常受控: 'green',
  超标红牌锁排: 'red',
  总量耗尽: 'gray',
  整改中: 'orange',
  已验收闭环: 'green',
  待审批: 'orange',
  已核准解锁: 'green',
  已驳回: 'red',
}

const statusTag = v => <Tag c={STATUS_COLOR[v] || 'gray'} dot>{v || '未知状态'}</Tag>
const pollutantTag = v => <Tag c={POLLUTANT_COLOR[v] || 'blue'}>{v || '--'}</Tag>
const listOf = st => Array.isArray(st?.data?.list) ? st.data.list : []

const pad2 = n => String(n).padStart(2, '0')
const toLocalInputValue = d => (
  `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}T${pad2(d.getHours())}:${pad2(d.getMinutes())}`
)
const defaultValidUntilLocal = () => {
  const d = new Date()
  d.setFullYear(d.getFullYear() + 1)
  return toLocalInputValue(d)
}

function parseRequiredNum(raw, label) {
  const text = String(raw ?? '').trim()
  if (text === '') throw new Error(`请填写${label}`)
  const value = Number(text)
  if (!Number.isFinite(value)) throw new Error(`${label}不是有效数值`)
  return value
}

function parseOptionalInt(raw, label) {
  const text = String(raw ?? '').trim()
  if (text === '') return 0
  const value = Number(text)
  if (!Number.isFinite(value) || value < 0) throw new Error(`${label}不是有效编号`)
  return Math.trunc(value)
}

function toISOStringField(raw, label, required = false) {
  const text = String(raw ?? '').trim()
  if (text === '') {
    if (required) throw new Error(`请选择${label}`)
    return ''
  }
  const d = new Date(text)
  if (Number.isNaN(d.getTime())) throw new Error(`${label}时间格式无效`)
  return d.toISOString()
}

const initQuotaForm = plantId => ({
  plantId,
  permitNo: '',
  pollutant: 'COD',
  year: String(new Date().getFullYear()),
  limitTon: '',
  concLimitMgL: '',
  validUntil: defaultValidUntilLocal(),
})

const initSampleForm = plantId => ({
  plantId,
  quotaId: '',
  sampleNo: '',
  flowM3: '',
  concMgL: '',
  sampledAt: toLocalInputValue(new Date()),
  remark: '',
})

const initRectifyForm = plantId => ({
  plantId,
  quotaId: '',
  orderNo: '',
  rootCause: '',
  actionPlan: '',
})

const initUnlockForm = plantId => ({
  plantId,
  quotaId: '',
  reqNo: '',
  retestSampleId: '',
  remark: '',
})

export default function EnvDischargeQuotaOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [pollutant, setPollutant] = useState('')
  const [tab, setTab] = useState('quotas')
  const [modal, setModal] = useState('')
  const [tick, setTick] = useState(0)

  const [quotaForm, setQuotaForm] = useState(() => initQuotaForm(''))
  const [sampleForm, setSampleForm] = useState(() => initSampleForm(''))
  const [rectifyForm, setRectifyForm] = useState(() => initRectifyForm(''))
  const [unlockForm, setUnlockForm] = useState(() => initUnlockForm(''))
  const [run, busy] = useAct()

  const baseParams = plantId ? { plantId } : {}
  const quotaParams = {
    ...(plantId ? { plantId } : {}),
    ...(pollutant ? { pollutant } : {}),
  }

  const quotasSt = useLoad(() => biz.get(ROOT + '/quotas', quotaParams), [plantId, pollutant, tick])
  const samplesSt = useLoad(() => biz.get(ROOT + '/samples', baseParams), [plantId, tick])
  const rectifiesSt = useLoad(() => biz.get(ROOT + '/rectifies', baseParams), [plantId, tick])
  const unlocksSt = useLoad(() => biz.get(ROOT + '/unlocks', baseParams), [plantId, tick])

  const quotas = listOf(quotasSt)
  const samples = listOf(samplesSt)
  const rectifies = listOf(rectifiesSt)
  const unlocks = listOf(unlocksSt)

  const quotaMap = useMemo(() => new Map(quotas.map(q => [Number(q.id), q])), [quotas])
  const sampleMap = useMemo(() => new Map(samples.map(s => [Number(s.id), s])), [samples])
  const plantMap = useMemo(() => new Map(plants.map(p => [Number(p.id), p.shortName || p.name || `#${p.id}`])), [plants])

  const refresh = () => setTick(n => n + 1)
  const closeModal = () => setModal('')
  const defaultPlant = () => String(plantId || plants[0]?.id || '')

  const execAction = async (fn, okMsg, closeAfter = false) => {
    const res = await run(fn, okMsg)
    if (res) {
      if (closeAfter) closeModal()
      refresh()
    }
    return res
  }

  const openModal = kind => {
    const pid = defaultPlant()
    if (kind === 'quota') setQuotaForm(initQuotaForm(pid))
    if (kind === 'sample') setSampleForm(initSampleForm(pid))
    if (kind === 'rectify') setRectifyForm(initRectifyForm(pid))
    if (kind === 'unlock') setUnlockForm(initUnlockForm(pid))
    setModal(kind)
  }

  const lockedCount = quotas.filter(q => q.status === '超标红牌锁排').length
  const exhaustedCount = quotas.filter(q => q.status === '总量耗尽').length
  const exceededSamplesCount = samples.filter(s => s.exceeded).length
  const openRectifiesCount = rectifies.filter(r => r.status === '整改中').length
  const pendingUnlocksCount = unlocks.filter(u => u.status === '待审批').length
  const totalLimitTon = quotas.reduce((sum, q) => sum + (Number(q.limitTon) || 0), 0)
  const totalUsedTon = quotas.reduce((sum, q) => sum + (Number(q.usedTon) || 0), 0)

  const loadErr = [quotasSt, samplesSt, rectifiesSt, unlocksSt].find(x => x.error)

  const tabItems = TABS.map(t => {
    if (t.k === 'rectifies' && openRectifiesCount) return { ...t, c: openRectifiesCount }
    if (t.k === 'unlocks' && pendingUnlocksCount) return { ...t, c: pendingUnlocksCount }
    return t
  })

  const quotaLabel = id => {
    const q = quotaMap.get(Number(id))
    return q ? `${q.permitNo} · ${q.pollutant}(${q.year})` : `配额#${id}`
  }

  const sampleLabel = id => {
    if (!id) return '--'
    const s = sampleMap.get(Number(id))
    return s ? `${s.sampleNo}（${fmtN(s.concMgL, 2)} mg/L）` : `监测#${id}`
  }

  const sampleQuotaOptions = useMemo(() => ([
    { v: '', n: '请选择归属厂站的排污配额' },
    ...quotas
      .filter(q => !sampleForm.plantId || String(q.plantId) === String(sampleForm.plantId))
      .map(q => ({
        v: String(q.id),
        n: `${q.permitNo} · ${q.pollutant}（红线 ${fmtN(q.concLimitMgL, 2)} mg/L · 余 ${fmtN(q.remainingTon, 4)} t · ${q.status}）`,
      })),
  ]), [quotas, sampleForm.plantId])

  const rectifyQuotaOptions = useMemo(() => ([
    { v: '', n: '请选择关联排污配额' },
    ...quotas
      .filter(q => !rectifyForm.plantId || String(q.plantId) === String(rectifyForm.plantId))
      .map(q => ({
        v: String(q.id),
        n: `${q.permitNo} · ${q.pollutant}（${q.status}）`,
      })),
  ]), [quotas, rectifyForm.plantId])

  const lockedQuotaOptions = useMemo(() => ([
    { v: '', n: '请选择超标红牌锁排配额' },
    ...quotas
      .filter(q => q.status === '超标红牌锁排' && (!unlockForm.plantId || String(q.plantId) === String(unlockForm.plantId)))
      .map(q => ({
        v: String(q.id),
        n: `${q.permitNo} · ${q.pollutant}（锁排基线 #${q.lastLockId || 0}）`,
      })),
  ]), [quotas, unlockForm.plantId])

  const retestSampleOptions = useMemo(() => {
    const q = quotaMap.get(Number(unlockForm.quotaId))
    const lockId = Number(q?.lastLockId || 0)
    const lockAtMs = q?.lastLockAt ? new Date(q.lastLockAt).getTime() : 0
    return [
      { v: '', n: '自动校验锁排后最新合规复测（可选指定）' },
      ...samples
        .filter(s => {
          if (unlockForm.plantId && String(s.plantId) !== String(unlockForm.plantId)) return false
          if (unlockForm.quotaId && String(s.quotaId) !== String(unlockForm.quotaId)) return false
          if (s.exceeded) return false
          if (lockId > 0 && Number(s.id) <= lockId) return false
          if (lockAtMs > 0 && s.sampledAt && new Date(s.sampledAt).getTime() <= lockAtMs) return false
          return true
        })
        .map(s => ({
          v: String(s.id),
          n: `${s.sampleNo} · ${fmtN(s.concMgL, 2)} mg/L · ${fmtT(s.sampledAt)}`,
        })),
    ]
  }, [samples, quotaMap, unlockForm.plantId, unlockForm.quotaId])

  const quotaCols = [
    { k: 'plantId', t: '所属厂站', r: row => plantMap.get(Number(row.plantId)) || `厂站#${row.plantId}` },
    { k: 'permitNo', t: '排污许可证号' },
    { k: 'pollutant', t: '污染物', r: row => pollutantTag(row.pollutant) },
    { k: 'year', t: '年度', align: 'center', r: row => `${row.year} 年` },
    { k: 'limitTon', t: '核定总量(t)', num: true, r: row => fmtN(row.limitTon, 4) },
    { k: 'usedTon', t: '已核销(t)', num: true, r: row => fmtN(row.usedTon, 4) },
    { k: 'remainingTon', t: '剩余配额(t)', num: true, r: row => fmtN(row.remainingTon, 4) },
    { k: 'concLimitMgL', t: '浓度红线(mg/L)', num: true, r: row => fmtN(row.concLimitMgL, 2) },
    { k: 'validUntil', t: '许可证有效期', r: row => fmtT(row.validUntil) },
    { k: 'lastLockAt', t: '最近锁排时间', r: row => fmtT(row.lastLockAt) },
    { k: 'status', t: '管控状态', r: row => statusTag(row.status) },
  ]

  const sampleCols = [
    { k: 'sampleNo', t: '监测单号' },
    { k: 'plantId', t: '所属厂站', r: row => plantMap.get(Number(row.plantId)) || `厂站#${row.plantId}` },
    { k: 'quotaId', t: '关联配额', r: row => quotaLabel(row.quotaId) },
    { k: 'flowM3', t: '排放水量(m³)', num: true, r: row => fmtN(row.flowM3, 2) },
    {
      k: 'concMgL',
      t: '实测浓度(mg/L)',
      num: true,
      r: row => (
        <span style={row.exceeded ? { color: '#ef4444', fontWeight: 600 } : undefined}>
          {fmtN(row.concMgL, 2)}
        </span>
      ),
    },
    { k: 'loadTon', t: '核算负荷(t)', num: true, r: row => fmtN(row.loadTon, 4) },
    {
      k: 'exceeded',
      t: '达标判定',
      r: row => row.exceeded
        ? <Tag c="red" dot>超标锁排</Tag>
        : <Tag c="green" dot>达标核销</Tag>,
    },
    { k: 'sampler', t: '监测采样人', r: row => row.sampler || '--' },
    { k: 'sampledAt', t: '采样时间', r: row => fmtT(row.sampledAt) },
    { k: 'remark', t: '备注', r: row => row.remark || '--' },
  ]

  const rectifyCols = [
    { k: 'orderNo', t: '整改单号' },
    { k: 'plantId', t: '所属厂站', r: row => plantMap.get(Number(row.plantId)) || `厂站#${row.plantId}` },
    { k: 'quotaId', t: '关联配额', r: row => quotaLabel(row.quotaId) },
    { k: 'rootCause', t: '超标溯源原因', r: row => row.rootCause || '--' },
    { k: 'actionPlan', t: '整改处置方案', r: row => row.actionPlan || '--' },
    { k: 'creator', t: '发起人', r: row => row.creator || '--' },
    { k: 'verifier', t: '验收人', r: row => row.verifier || '--' },
    { k: 'verifiedAt', t: '验收闭环时间', r: row => fmtT(row.verifiedAt) },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
    {
      k: 'op',
      t: '操作',
      r: row => row.status === '整改中' && (
        <Btn
          sm
          kind="ok"
          loading={busy}
          onClick={() => execAction(() => biz.put(`${ROOT}/rectifies/${Number(row.id)}/verify`, {}), '整改单已完成异人双签验收闭环')}
        >
          异人验收闭环
        </Btn>
      ),
    },
  ]

  const unlockCols = [
    { k: 'reqNo', t: '解锁单号' },
    { k: 'plantId', t: '所属厂站', r: row => plantMap.get(Number(row.plantId)) || `厂站#${row.plantId}` },
    { k: 'quotaId', t: '关联配额', r: row => quotaLabel(row.quotaId) },
    { k: 'retestSampleId', t: '关联复测记录', r: row => sampleLabel(row.retestSampleId) },
    { k: 'creator', t: '申请人', r: row => row.creator || '--' },
    { k: 'approver', t: '核准/驳回人', r: row => row.approver || '--' },
    { k: 'approvedAt', t: '审批时间', r: row => fmtT(row.approvedAt) },
    { k: 'remark', t: '说明/意见', r: row => row.remark || '--' },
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
            onClick={() => execAction(() => biz.put(`${ROOT}/unlocks/${Number(row.id)}/approve`, {}), '已完成三方异人双签核准并恢复排污配额')}
          >
            核准解锁
          </Btn>
          <Btn
            sm
            kind="danger"
            loading={busy}
            onClick={async () => {
              const reason = await askText('驳回排口复测解锁申请', {
                placeholder: '填写驳回意见（选填）',
                okText: '确认驳回',
                danger: true,
              })
              if (reason === null) return
              await execAction(
                () => biz.put(`${ROOT}/unlocks/${Number(row.id)}/reject`, { remark: reason }),
                '已驳回排口复测解锁申请',
              )
            }}
          >
            驳回
          </Btn>
        </div>
      ),
    },
  ]

  const submitQuota = () => execAction(
    async () => {
      const pid = parseRequiredNum(quotaForm.plantId, '归属厂站')
      const year = Math.trunc(parseRequiredNum(quotaForm.year, '核定年度'))
      const limitTon = parseRequiredNum(quotaForm.limitTon, '年度核定总量(吨)')
      const concLimitMgL = parseRequiredNum(quotaForm.concLimitMgL, '浓度排放红线(mg/L)')
      const validUntil = toISOStringField(quotaForm.validUntil, '许可证有效期截止时间', true)
      return biz.post(`${ROOT}/quotas`, {
        plantId: pid,
        permitNo: quotaForm.permitNo.trim(),
        pollutant: quotaForm.pollutant,
        year,
        limitTon,
        concLimitMgL,
        validUntil,
      })
    },
    '排污许可年度总量配额已登记',
    true,
  )

  const submitSample = async () => {
    const res = await run(async () => {
      const pid = parseRequiredNum(sampleForm.plantId, '归属厂站')
      const qid = parseRequiredNum(sampleForm.quotaId, '关联排污配额')
      const flowM3 = parseRequiredNum(sampleForm.flowM3, '排放水量(m³)')
      const concMgL = parseRequiredNum(sampleForm.concMgL, '实测浓度(mg/L)')
      const sampledAt = toISOStringField(sampleForm.sampledAt, '监测采样时间', false)
      return biz.post(`${ROOT}/samples`, {
        plantId: pid,
        quotaId: qid,
        sampleNo: sampleForm.sampleNo.trim(),
        flowM3,
        concMgL,
        sampledAt,
        remark: sampleForm.remark.trim(),
      })
    })
    if (res) {
      if (res.exceeded) {
        toast.err('实测浓度超过排放红线！违法证据已持久化留档并自动触发红牌锁排')
      } else {
        toast.ok('监测达标并已完成污染物总量配额原子核销')
      }
      closeModal()
      refresh()
    }
  }

  const submitRectify = () => execAction(
    async () => {
      const pid = parseRequiredNum(rectifyForm.plantId, '归属厂站')
      const qid = parseRequiredNum(rectifyForm.quotaId, '关联排污配额')
      return biz.post(`${ROOT}/rectifies`, {
        plantId: pid,
        quotaId: qid,
        orderNo: rectifyForm.orderNo.trim(),
        rootCause: rectifyForm.rootCause.trim(),
        actionPlan: rectifyForm.actionPlan.trim(),
      })
    },
    '超标溯源整改处置单已提交',
    true,
  )

  const submitUnlock = () => execAction(
    async () => {
      const pid = parseRequiredNum(unlockForm.plantId, '归属厂站')
      const qid = parseRequiredNum(unlockForm.quotaId, '超标红牌锁排配额')
      const retestSampleId = parseOptionalInt(unlockForm.retestSampleId, '复测监测记录')
      return biz.post(`${ROOT}/unlocks`, {
        plantId: pid,
        quotaId: qid,
        reqNo: unlockForm.reqNo.trim(),
        retestSampleId,
        remark: unlockForm.remark.trim(),
      })
    },
    '排口复测解锁申请已提交待三方异人审批',
    true,
  )

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">厂站排污许可总量原子核销与超标红牌锁排</h2>
          <p className="biz-muted">年度污染物总量刚性核销、在线/手工超标留证落库自动红牌锁排、异人整改闭环与复测三方双签解锁</p>
        </div>
      </div>

      {loadErr && <div className="biz-alert biz-err">加载失败：{loadErr.error}</div>}

      <div className="biz-stats" style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 12, marginBottom: 14 }}>
        <Stat
          k="排污许可配额"
          v={quotas.length}
          unit="项"
          tone="blue"
          sub={`核定 ${fmtN(totalLimitTon, 2)} t · 已用 ${fmtN(totalUsedTon, 2)} t`}
        />
        <Stat
          k="超标红牌锁排"
          v={lockedCount}
          unit="项"
          tone="red"
          sub={`总量耗尽 ${exhaustedCount} 项 · 超标监测 ${exceededSamplesCount} 次`}
        />
        <Stat
          k="整改中处置单"
          v={openRectifiesCount}
          unit="单"
          tone="orange"
          sub="须异人验收闭环后方可核准解锁"
        />
        <Stat
          k="待审批解锁申请"
          v={pendingUnlocksCount}
          unit="单"
          tone="purple"
          sub="校验最新复测达标与三方异人双签"
        />
      </div>

      <FilterBar right={<Btn onClick={refresh}>刷新</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
        <Select
          value={pollutant}
          onChange={setPollutant}
          all="全部污染物"
          options={POLLUTANT_OPTIONS}
          style={{ minWidth: 150 }}
        />
      </FilterBar>

      <Tabs items={tabItems} value={tab} onChange={setTab} />

      {tab === 'quotas' && (
        <Card
          title="排污许可年度总量配额台账"
          sub="总量余额刚性防超扣，归零自动转入总量耗尽；浓度超红线自动红牌锁排并单调推进锁排基线"
          ext={<Btn kind="pri" onClick={() => openModal('quota')}>+ 登记排污配额</Btn>}
        >
          <Table columns={quotaCols} rows={quotas} loading={quotasSt.loading} empty="暂无排污许可总量配额记录" />
        </Card>
      )}

      {tab === 'samples' && (
        <Card
          title="排口在线/手工监测与总量核销"
          sub="服务端按 流量 × 浓度 / 10^6 自动核算负荷（吨）；超标记录不回滚留证落库并立即红牌锁排"
          ext={<Btn kind="pri" onClick={() => openModal('sample')}>+ 录入监测核销</Btn>}
        >
          <Table columns={sampleCols} rows={samples} loading={samplesSt.loading} empty="暂无排口监测与核销记录" />
        </Card>
      )}

      {tab === 'rectifies' && (
        <Card
          title="超标整改与排口溯源处置单"
          sub="整改单验收闭环强制异人双签，禁止同人自建自验；存在整改中单据时硬拦截解锁"
          ext={<Btn kind="pri" onClick={() => openModal('rectify')}>+ 发起溯源整改</Btn>}
        >
          <Table columns={rectifyCols} rows={rectifies} loading={rectifiesSt.loading} empty="暂无超标整改处置单" />
        </Card>
      )}

      {tab === 'unlocks' && (
        <Card
          title="排口复测解锁恢复排污审批"
          sub="核准前强制校验无在途整改、最新一条监测记录合格且晚于锁排基线，且审批人与申请人、锁排人、复测人三方均不同"
          ext={<Btn kind="pri" onClick={() => openModal('unlock')}>+ 申请复测解锁</Btn>}
        >
          <Table columns={unlockCols} rows={unlocks} loading={unlocksSt.loading} empty="暂无排口复测解锁申请" />
        </Card>
      )}

      {modal === 'quota' && (
        <Modal
          title="登记排污许可年度总量配额"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitQuota}>确认登记</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={quotaForm.plantId} onChange={v => setQuotaForm(s => ({ ...s, plantId: v }))} />
            </Field>
            <Field label="排污许可证号" req>
              <Input placeholder="例如 ED-PM-2026-001" value={quotaForm.permitNo} onChange={v => setQuotaForm(s => ({ ...s, permitNo: v }))} />
            </Field>
            <Field label="污染物因子" req>
              <Select value={quotaForm.pollutant} onChange={v => setQuotaForm(s => ({ ...s, pollutant: v }))} options={POLLUTANT_OPTIONS} />
            </Field>
            <Field label="核定年度" req>
              <Input type="number" min="2020" max="2100" step="1" value={quotaForm.year} onChange={v => setQuotaForm(s => ({ ...s, year: v }))} />
            </Field>
            <Field label="年度核定总量（吨）" req>
              <Input type="number" min="0.0001" step="0.0001" placeholder="须大于 0" value={quotaForm.limitTon} onChange={v => setQuotaForm(s => ({ ...s, limitTon: v }))} />
            </Field>
            <Field label="浓度排放红线（mg/L）" req>
              <Input type="number" min="0.0001" step="0.01" placeholder="超红线即自动锁排" value={quotaForm.concLimitMgL} onChange={v => setQuotaForm(s => ({ ...s, concLimitMgL: v }))} />
            </Field>
            <Field label="许可证有效期截止时间" req full>
              <Input type="datetime-local" value={quotaForm.validUntil} onChange={v => setQuotaForm(s => ({ ...s, validUntil: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'sample' && (
        <Modal
          title="录入排口监测与污染物总量核销"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitSample}>提交监测核销</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={sampleForm.plantId} onChange={v => setSampleForm(s => ({ ...s, plantId: v, quotaId: '' }))} />
            </Field>
            <Field label="排污许可配额" req>
              <Select value={sampleForm.quotaId} onChange={v => setSampleForm(s => ({ ...s, quotaId: v }))} options={sampleQuotaOptions} />
            </Field>
            <Field label="监测采样单号" req>
              <Input placeholder="例如 ED-SP-2026-001" value={sampleForm.sampleNo} onChange={v => setSampleForm(s => ({ ...s, sampleNo: v }))} />
            </Field>
            <Field label="监测采样时间" hint="不得晚于当前时间 1 分钟以上">
              <Input type="datetime-local" value={sampleForm.sampledAt} onChange={v => setSampleForm(s => ({ ...s, sampledAt: v }))} />
            </Field>
            <Field label="排放水量（m³）" req>
              <Input type="number" min="0.0001" step="0.01" placeholder="输入本次核销排放水量" value={sampleForm.flowM3} onChange={v => setSampleForm(s => ({ ...s, flowM3: v }))} />
            </Field>
            <Field label="实测浓度（mg/L）" req hint="若高于配额红线，将留证落库并立即红牌锁排">
              <Input type="number" min="0.0001" step="0.01" placeholder="输入排口实测浓度" value={sampleForm.concMgL} onChange={v => setSampleForm(s => ({ ...s, concMgL: v }))} />
            </Field>
            <Field label="监测与工况说明" full>
              <Area rows={3} placeholder="记录在线仪表比对情况、排口编号或复测说明" value={sampleForm.remark} onChange={v => setSampleForm(s => ({ ...s, remark: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'rectify' && (
        <Modal
          title="发起超标溯源整改处置单"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitRectify}>提交整改单</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={rectifyForm.plantId} onChange={v => setRectifyForm(s => ({ ...s, plantId: v, quotaId: '' }))} />
            </Field>
            <Field label="关联排污配额" req>
              <Select value={rectifyForm.quotaId} onChange={v => setRectifyForm(s => ({ ...s, quotaId: v }))} options={rectifyQuotaOptions} />
            </Field>
            <Field label="整改处置单号" req full>
              <Input placeholder="例如 ED-RC-2026-001" value={rectifyForm.orderNo} onChange={v => setRectifyForm(s => ({ ...s, orderNo: v }))} />
            </Field>
            <Field label="超标溯源原因" req full>
              <Area rows={3} placeholder="分析进水冲击负荷、工艺参数波动、设备故障等直接根因" value={rectifyForm.rootCause} onChange={v => setRectifyForm(s => ({ ...s, rootCause: v }))} />
            </Field>
            <Field label="整改处置与防控方案" req full>
              <Area rows={3} placeholder="详述应急加药、曝气调控、备用设备投运与防复发措施" value={rectifyForm.actionPlan} onChange={v => setRectifyForm(s => ({ ...s, actionPlan: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'unlock' && (
        <Modal
          title="提交排口复测解锁恢复排污申请"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="ok" loading={busy} onClick={submitUnlock}>提交待审批</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={unlockForm.plantId} onChange={v => setUnlockForm(s => ({ ...s, plantId: v, quotaId: '', retestSampleId: '' }))} />
            </Field>
            <Field label="超标红牌锁排配额" req>
              <Select value={unlockForm.quotaId} onChange={v => setUnlockForm(s => ({ ...s, quotaId: v, retestSampleId: '' }))} options={lockedQuotaOptions} />
            </Field>
            <Field label="解锁申请单号" req>
              <Input placeholder="例如 ED-ULK-2026-001" value={unlockForm.reqNo} onChange={v => setUnlockForm(s => ({ ...s, reqNo: v }))} />
            </Field>
            <Field label="锁排后合规复测记录" hint="审批时强制校验最新一条监测记录合规且晚于锁排基线">
              <Select value={unlockForm.retestSampleId} onChange={v => setUnlockForm(s => ({ ...s, retestSampleId: v }))} options={retestSampleOptions} />
            </Field>
            <Field label="复测解锁申请说明" full>
              <Area rows={3} placeholder="说明整改验收闭环情况及排口连续复测达标结论" value={unlockForm.remark} onChange={v => setUnlockForm(s => ({ ...s, remark: v }))} />
            </Field>
          </div>
        </Modal>
      )}
    </div>
  )
}
