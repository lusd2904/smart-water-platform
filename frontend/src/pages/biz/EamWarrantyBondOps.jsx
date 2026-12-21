import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, PlantSelect, Tabs, Card, Table, Stat,
  Tag, Btn, Modal, Field, Input, Area, Select, FilterBar, fmtN, fmtT,
} from './kit'

const ROOT = '/t84-eam-warranty'

const TABS = [
  { k: 'contracts', n: '质保合同与质保金' },
  { k: 'defects', n: '故障报修与锁付' },
  { k: 'deductions', n: '违约扣减质保金' },
  { k: 'releases', n: '期满双签解付' },
]

const SEVERITY_OPTIONS = [
  { v: '一般', n: '一般' },
  { v: '重大', n: '重大' },
]

const STATUS_COLOR = {
  质保履约中: 'blue',
  故障锁付中: 'red',
  已结清解付: 'green',
  待厂商响应: 'red',
  已修复待验收: 'orange',
  已验收闭环: 'green',
  待核定: 'orange',
  已核定扣款: 'green',
  已驳回: 'gray',
  待审批: 'orange',
  已核准解付: 'green',
}

const statusTag = v => <Tag c={STATUS_COLOR[v] || 'gray'} dot>{v || '未知状态'}</Tag>
const listOf = st => st.data?.list || []
const safeNum = v => {
  const n = Number(v)
  return Number.isFinite(n) ? n : 0
}
const calcMaxRetention = contractYuan => Math.floor(safeNum(contractYuan) * 5) / 100

function parseRequiredNum(raw, label) {
  const text = String(raw ?? '').trim()
  if (text === '') throw new Error(`请填写${label}`)
  const val = Number(text)
  if (!Number.isFinite(val)) throw new Error(`${label}不是有效数值`)
  return val
}

function toIsoString(raw, label, required = true) {
  const text = String(raw ?? '').trim()
  if (!text) {
    if (required) throw new Error(`请选择${label}`)
    return null
  }
  const d = new Date(text)
  if (Number.isNaN(d.getTime())) throw new Error(`${label}格式无效`)
  return d.toISOString()
}

function toLocalDatetimeInput(d) {
  const pad = n => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

const initContractForm = plantId => {
  const start = new Date()
  const expire = new Date(start.getTime())
  expire.setFullYear(expire.getFullYear() + 1)
  return {
    plantId,
    contractNo: '',
    equipName: '',
    vendorName: '',
    contractYuan: '',
    retentionYuan: '',
    startAt: toLocalDatetimeInput(start),
    expireAt: toLocalDatetimeInput(expire),
  }
}

const initDefectForm = plantId => ({
  plantId,
  contractId: '',
  defectNo: '',
  severity: '一般',
  faultDesc: '',
  reportedAt: toLocalDatetimeInput(new Date()),
})

const initDeductForm = plantId => ({
  plantId,
  contractId: '',
  defectId: '',
  deductNo: '',
  amountYuan: '',
  reason: '',
})

const initReleaseForm = plantId => ({
  plantId,
  contractId: '',
  releaseNo: '',
  bankVoucher: '',
})

export default function EamWarrantyBondOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('contracts')
  const [modal, setModal] = useState('')
  const [tick, setTick] = useState(0)
  const [contractForm, setContractForm] = useState(() => initContractForm(''))
  const [defectForm, setDefectForm] = useState(() => initDefectForm(''))
  const [deductForm, setDeductForm] = useState(() => initDeductForm(''))
  const [releaseForm, setReleaseForm] = useState(() => initReleaseForm(''))
  const [run, busy] = useAct()

  const params = plantId ? { plantId } : {}
  const contractsSt = useLoad(() => biz.get(`${ROOT}/contracts`, params), [plantId, tick])
  const defectsSt = useLoad(() => biz.get(`${ROOT}/defects`, params), [plantId, tick])
  const deductionsSt = useLoad(() => biz.get(`${ROOT}/deductions`, params), [plantId, tick])
  const releasesSt = useLoad(() => biz.get(`${ROOT}/releases`, params), [plantId, tick])

  const contracts = listOf(contractsSt)
  const defects = listOf(defectsSt)
  const deductions = listOf(deductionsSt)
  const releases = listOf(releasesSt)

  const contractMap = useMemo(() => new Map(contracts.map(x => [x.id, x])), [contracts])
  const defectMap = useMemo(() => new Map(defects.map(x => [x.id, x])), [defects])

  const refresh = () => setTick(n => n + 1)
  const closeModal = () => setModal('')
  const defaultPlant = () => String(plantId || plants[0]?.id || '')

  const execAction = async (fn, okMsg, closeAfter = false) => {
    const ok = await run(fn, okMsg)
    if (ok) {
      if (closeAfter) closeModal()
      refresh()
    }
  }

  const openModal = kind => {
    const pid = defaultPlant()
    if (kind === 'contract') setContractForm(initContractForm(pid))
    if (kind === 'defect') setDefectForm(initDefectForm(pid))
    if (kind === 'deduct') setDeductForm(initDeductForm(pid))
    if (kind === 'release') setReleaseForm(initReleaseForm(pid))
    setModal(kind)
  }

  const lockedContractCount = contracts.filter(x => x.status === '故障锁付中').length
  const remainingBondSum = contracts
    .filter(x => x.status !== '已结清解付')
    .reduce((sum, x) => sum + safeNum(x.remainingYuan), 0)
  const deductedBondSum = contracts.reduce((sum, x) => sum + safeNum(x.deductedYuan), 0)
  const openDefectCount = defects.filter(x => x.status !== '已验收闭环').length
  const pendingDeductCount = deductions.filter(x => x.status === '待核定').length
  const pendingReleaseCount = releases.filter(x => x.status === '待审批').length
  const releasedCount = contracts.filter(x => x.status === '已结清解付').length

  const loadErr = [contractsSt, defectsSt, deductionsSt, releasesSt].find(x => x.error)

  const activeContractsForDefect = useMemo(() => ([
    { v: '', n: '请选择未结清质保合同' },
    ...contracts
      .filter(x => x.status !== '已结清解付' && (!defectForm.plantId || String(x.plantId) === String(defectForm.plantId)))
      .map(x => ({
        v: String(x.id),
        n: `${x.contractNo} · ${x.equipName}（到期 ${fmtT(x.expireAt)}）`,
      })),
  ]), [contracts, defectForm.plantId])

  const activeContractsForDeduct = useMemo(() => ([
    { v: '', n: '请选择关联质保合同' },
    ...contracts
      .filter(x => x.status !== '已结清解付' && (!deductForm.plantId || String(x.plantId) === String(deductForm.plantId)))
      .map(x => ({
        v: String(x.id),
        n: `${x.contractNo} · ${x.equipName}（余额 ${fmtN(safeNum(x.remainingYuan), 2)} 元）`,
      })),
  ]), [contracts, deductForm.plantId])

  const defectsForDeduct = useMemo(() => ([
    { v: '', n: '请选择同合同故障单' },
    ...defects
      .filter(x => (
        (!deductForm.plantId || String(x.plantId) === String(deductForm.plantId))
        && (!deductForm.contractId || String(x.contractId) === String(deductForm.contractId))
      ))
      .map(x => ({
        v: String(x.id),
        n: `${x.defectNo} · ${x.severity}（${x.status}）`,
      })),
  ]), [defects, deductForm.plantId, deductForm.contractId])

  const contractsForRelease = useMemo(() => ([
    { v: '', n: '请选择期满可解付合同' },
    ...contracts
      .filter(x => x.status !== '已结清解付' && (!releaseForm.plantId || String(x.plantId) === String(releaseForm.plantId)))
      .map(x => ({
        v: String(x.id),
        n: `${x.contractNo} · ${x.equipName}（余款 ${fmtN(safeNum(x.remainingYuan), 2)} 元 · 到期 ${fmtT(x.expireAt)}）`,
      })),
  ]), [contracts, releaseForm.plantId])

  const selectedContractForRelease = useMemo(
    () => contractMap.get(Number(releaseForm.contractId)) || null,
    [contractMap, releaseForm.contractId],
  )

  const contractCols = [
    { k: 'contractNo', t: '合同编号' },
    { k: 'equipName', t: '核心机电设备' },
    { k: 'vendorName', t: '设备厂商' },
    { k: 'contractYuan', t: '合同总额(元)', num: true, r: row => fmtN(safeNum(row.contractYuan), 2) },
    { k: 'retentionYuan', t: '质保金总额(元)', num: true, r: row => fmtN(safeNum(row.retentionYuan), 2) },
    { k: 'deductedYuan', t: '累计核扣(元)', num: true, r: row => fmtN(safeNum(row.deductedYuan), 2) },
    { k: 'remainingYuan', t: '剩余质保金(元)', num: true, r: row => fmtN(safeNum(row.remainingYuan), 2) },
    { k: 'startAt', t: '质保起始', r: row => fmtT(row.startAt) },
    { k: 'expireAt', t: '质保到期', r: row => fmtT(row.expireAt) },
    { k: 'creator', t: '登记人', r: row => row.creator || '--' },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
  ]

  const defectCols = [
    { k: 'defectNo', t: '故障单号' },
    { k: 'contractId', t: '关联合同', r: row => contractMap.get(row.contractId)?.contractNo || `#${row.contractId}` },
    { k: 'severity', t: '故障级别', r: row => <Tag c={row.severity === '重大' ? 'red' : 'blue'}>{row.severity || '--'}</Tag> },
    { k: 'faultDesc', t: '故障现象描述', r: row => row.faultDesc || '--' },
    { k: 'reportedAt', t: '上报时间', r: row => fmtT(row.reportedAt) },
    { k: 'reporter', t: '报修人', r: row => row.reporter || '--' },
    { k: 'verifier', t: '验收人', r: row => row.verifier || '--' },
    { k: 'verifiedAt', t: '验收时间', r: row => fmtT(row.verifiedAt) },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
    {
      k: 'op',
      t: '操作',
      r: row => row.status !== '已验收闭环' && (
        <Btn
          sm
          kind="ok"
          loading={busy}
          onClick={() => execAction(() => biz.put(`${ROOT}/defects/${row.id}/verify`, {}), '设备故障已完成异人验收闭环')}
        >
          异人验收闭环
        </Btn>
      ),
    },
  ]

  const deductionCols = [
    { k: 'deductNo', t: '扣款单号' },
    { k: 'contractId', t: '关联合同', r: row => contractMap.get(row.contractId)?.contractNo || `#${row.contractId}` },
    { k: 'defectId', t: '关联故障单', r: row => defectMap.get(row.defectId)?.defectNo || `#${row.defectId}` },
    { k: 'amountYuan', t: '扣减金额(元)', num: true, r: row => fmtN(safeNum(row.amountYuan), 2) },
    { k: 'reason', t: '违约扣款事由', r: row => row.reason || '--' },
    { k: 'creator', t: '发起人', r: row => row.creator || '--' },
    { k: 'approver', t: '双签审批人', r: row => row.approver || '--' },
    { k: 'approvedAt', t: '审批时间', r: row => fmtT(row.approvedAt) },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
    {
      k: 'op',
      t: '操作',
      r: row => row.status === '待核定' && (
        <span style={{ display: 'inline-flex', gap: 6 }}>
          <Btn
            sm
            kind="ok"
            loading={busy}
            onClick={() => execAction(() => biz.put(`${ROOT}/deductions/${row.id}/approve`, {}), '质保金扣减单已异人核定扣款')}
          >
            核定扣款
          </Btn>
          <Btn
            sm
            kind="danger"
            loading={busy}
            onClick={() => execAction(() => biz.put(`${ROOT}/deductions/${row.id}/reject`, {}), '质保金扣减单已驳回')}
          >
            驳回
          </Btn>
        </span>
      ),
    },
  ]

  const releaseCols = [
    { k: 'releaseNo', t: '解付单号' },
    { k: 'contractId', t: '关联合同', r: row => contractMap.get(row.contractId)?.contractNo || `#${row.contractId}` },
    { k: 'bankVoucher', t: '银行解付凭证号' },
    { k: 'releaseYuan', t: '核定解付金额(元)', num: true, r: row => fmtN(safeNum(row.releaseYuan), 2) },
    { k: 'creator', t: '申请人', r: row => row.creator || '--' },
    { k: 'approver', t: '双签审批人', r: row => row.approver || '--' },
    { k: 'approvedAt', t: '审批时间', r: row => fmtT(row.approvedAt) },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
    {
      k: 'op',
      t: '操作',
      r: row => row.status === '待审批' && (
        <span style={{ display: 'inline-flex', gap: 6 }}>
          <Btn
            sm
            kind="ok"
            loading={busy}
            onClick={() => execAction(() => biz.put(`${ROOT}/releases/${row.id}/approve`, {}), '质保期满余款已完成异人双签核准解付')}
          >
            核准解付
          </Btn>
          <Btn
            sm
            kind="danger"
            loading={busy}
            onClick={() => execAction(() => biz.put(`${ROOT}/releases/${row.id}/reject`, {}), '质保金解付申请单已驳回')}
          >
            驳回
          </Btn>
        </span>
      ),
    },
  ]

  const submitContract = () => execAction(
    async () => {
      const pid = parseRequiredNum(contractForm.plantId, '归属厂站')
      if (pid <= 0) throw new Error('请选择归属厂站')
      const contractYuan = parseRequiredNum(contractForm.contractYuan, '合同总金额')
      const retentionYuan = parseRequiredNum(contractForm.retentionYuan, '质保金总额')
      const startAt = toIsoString(contractForm.startAt, '质保起始时间', true)
      const expireAt = toIsoString(contractForm.expireAt, '质保到期时间', true)
      return biz.post(`${ROOT}/contracts`, {
        plantId: pid,
        contractNo: contractForm.contractNo.trim(),
        equipName: contractForm.equipName.trim(),
        vendorName: contractForm.vendorName.trim(),
        contractYuan,
        retentionYuan,
        startAt,
        expireAt,
      })
    },
    '核心设备质保合同已建档',
    true,
  )

  const submitDefect = () => execAction(
    async () => {
      const pid = parseRequiredNum(defectForm.plantId, '归属厂站')
      if (pid <= 0) throw new Error('请选择归属厂站')
      const cid = parseRequiredNum(defectForm.contractId, '关联质保合同')
      if (cid <= 0) throw new Error('请选择关联质保合同')
      const reportedAt = toIsoString(defectForm.reportedAt, '故障上报时间', false)
      return biz.post(`${ROOT}/defects`, {
        plantId: pid,
        contractId: cid,
        defectNo: defectForm.defectNo.trim(),
        severity: defectForm.severity,
        faultDesc: defectForm.faultDesc.trim(),
        reportedAt,
      })
    },
    '质保期设备故障已登记并自动触发合同故障锁付',
    true,
  )

  const submitDeduction = () => execAction(
    async () => {
      const pid = parseRequiredNum(deductForm.plantId, '归属厂站')
      if (pid <= 0) throw new Error('请选择归属厂站')
      const cid = parseRequiredNum(deductForm.contractId, '关联质保合同')
      if (cid <= 0) throw new Error('请选择关联质保合同')
      const did = parseRequiredNum(deductForm.defectId, '关联故障单')
      if (did <= 0) throw new Error('请选择关联故障单')
      const amountYuan = parseRequiredNum(deductForm.amountYuan, '扣减质保金金额')
      return biz.post(`${ROOT}/deductions`, {
        plantId: pid,
        contractId: cid,
        defectId: did,
        deductNo: deductForm.deductNo.trim(),
        amountYuan,
        reason: deductForm.reason.trim(),
      })
    },
    '质保金违约扣减单已发起，等待异人双签核定',
    true,
  )

  const submitRelease = () => execAction(
    async () => {
      const pid = parseRequiredNum(releaseForm.plantId, '归属厂站')
      if (pid <= 0) throw new Error('请选择归属厂站')
      const cid = parseRequiredNum(releaseForm.contractId, '关联质保合同')
      if (cid <= 0) throw new Error('请选择关联质保合同')
      return biz.post(`${ROOT}/releases`, {
        plantId: pid,
        contractId: cid,
        releaseNo: releaseForm.releaseNo.trim(),
        bankVoucher: releaseForm.bankVoucher.trim(),
      })
    },
    '质保期满余款解付申请已提交，等待异人双签审批',
    true,
  )

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">大型机电设备质保锁赔与期满解付管控</h2>
          <p className="biz-muted">质保金 5% 限额托管、故障报修联动锁付、违约扣款防负余额及质保期满余款异人双签解付闭环</p>
        </div>
      </div>

      {loadErr && <div className="biz-alert biz-err">加载失败：{loadErr.error}</div>}

      <div className="biz-stats" style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 12, marginBottom: 14 }}>
        <Stat k="质保合同总数" v={contracts.length} unit="份" tone="blue" sub={`故障锁付中 ${lockedContractCount} 份`} />
        <Stat k="托管质保金余额" v={fmtN(remainingBondSum, 2)} unit="元" tone="green" sub={`累计已核扣 ${fmtN(deductedBondSum, 2)} 元`} />
        <Stat k="未闭环故障单" v={openDefectCount} unit="单" tone="red" sub={`待核定扣款 ${pendingDeductCount} 笔`} />
        <Stat k="待双签解付单" v={pendingReleaseCount} unit="笔" tone="orange" sub={`已结清解付 ${releasedCount} 份`} />
      </div>

      <FilterBar right={<Btn onClick={refresh}>刷新</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <Tabs items={TABS} value={tab} onChange={setTab} />

      {tab === 'contracts' && (
        <Card
          title="质保合同与质保金托管台账"
          sub="质保金总额服务端强制不得超过合同总金额的 5%，存在未闭环故障时自动切换为故障锁付中"
          ext={<Btn kind="pri" onClick={() => openModal('contract')}>+ 新建质保合同</Btn>}
        >
          <Table columns={contractCols} rows={contracts} loading={contractsSt.loading} empty="暂无设备质保合同台账" />
        </Card>
      )}

      {tab === 'defects' && (
        <Card
          title="质保期设备故障报修与锁付"
          sub="仅允许对未结清合同在质保期内登记故障并自动锁付；全部故障异人验收闭环后自动恢复质保履约中"
          ext={<Btn kind="pri" onClick={() => openModal('defect')}>+ 登记故障锁付</Btn>}
        >
          <Table columns={defectCols} rows={defects} loading={defectsSt.loading} empty="暂无质保期设备故障记录" />
        </Card>
      )}

      {tab === 'deductions' && (
        <Card
          title="厂商响应超时/代修违约质保金扣减"
          sub="核定扣款执行异人双签与并发原子扣减校验，严禁超扣导致负质保金余额"
          ext={<Btn kind="pri" onClick={() => openModal('deduct')}>+ 发起质保金扣减</Btn>}
        >
          <Table columns={deductionCols} rows={deductions} loading={deductionsSt.loading} empty="暂无质保金扣减单记录" />
        </Card>
      )}

      {tab === 'releases' && (
        <Card
          title="质保期满余款双签解付审批"
          sub="强制校验质保已届满、无未闭环故障、无待核定扣款且银行凭证唯一防重，支持扣完 0 元结清"
          ext={<Btn kind="pri" onClick={() => openModal('release')}>+ 申请期满解付</Btn>}
        >
          <Table columns={releaseCols} rows={releases} loading={releasesSt.loading} empty="暂无期满解付审批单" />
        </Card>
      )}

      {modal === 'contract' && (
        <Modal
          title="新建大型机电设备质保合同"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitContract}>确认建档</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={contractForm.plantId} onChange={v => setContractForm(s => ({ ...s, plantId: v }))} />
            </Field>
            <Field label="质保合同编号" req>
              <Input placeholder="例如 EW-CON-202601" value={contractForm.contractNo} onChange={v => setContractForm(s => ({ ...s, contractNo: v }))} />
            </Field>
            <Field label="核心机电设备名称" req>
              <Input placeholder="例如 高压变频离心送水泵组" value={contractForm.equipName} onChange={v => setContractForm(s => ({ ...s, equipName: v }))} />
            </Field>
            <Field label="设备厂商名称" req>
              <Input placeholder="输入设备制造或成套供应商全称" value={contractForm.vendorName} onChange={v => setContractForm(s => ({ ...s, vendorName: v }))} />
            </Field>
            <Field label="合同总金额（元）" req>
              <Input type="number" min="0.01" step="0.01" placeholder="输入合同总价" value={contractForm.contractYuan} onChange={v => setContractForm(s => ({ ...s, contractYuan: v }))} />
            </Field>
            <Field label="质保金总额（元，≤ 5%）" req hint={contractForm.contractYuan ? `5% 限额上限：${fmtN(calcMaxRetention(contractForm.contractYuan), 2)} 元` : '不得超过合同总金额的 5%'}>
              <Input type="number" min="0.01" step="0.01" placeholder="输入质保金托管总额" value={contractForm.retentionYuan} onChange={v => setContractForm(s => ({ ...s, retentionYuan: v }))} />
            </Field>
            <Field label="质保起始时间" req>
              <Input type="datetime-local" value={contractForm.startAt} onChange={v => setContractForm(s => ({ ...s, startAt: v }))} />
            </Field>
            <Field label="质保到期时间" req>
              <Input type="datetime-local" value={contractForm.expireAt} onChange={v => setContractForm(s => ({ ...s, expireAt: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'defect' && (
        <Modal
          title="登记质保期设备故障并锁付"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="danger" loading={busy} onClick={submitDefect}>确认登记并锁付</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={defectForm.plantId} onChange={v => setDefectForm(s => ({ ...s, plantId: v, contractId: '' }))} />
            </Field>
            <Field label="关联质保合同" req>
              <Select value={defectForm.contractId} onChange={v => setDefectForm(s => ({ ...s, contractId: v }))} options={activeContractsForDefect} />
            </Field>
            <Field label="故障单号" req>
              <Input placeholder="例如 EW-DEF-202601" value={defectForm.defectNo} onChange={v => setDefectForm(s => ({ ...s, defectNo: v }))} />
            </Field>
            <Field label="严重级别" req>
              <Select value={defectForm.severity} onChange={v => setDefectForm(s => ({ ...s, severity: v }))} options={SEVERITY_OPTIONS} />
            </Field>
            <Field label="故障上报时间" req full hint="不得晚于当前时间且必须在合同质保期内">
              <Input type="datetime-local" value={defectForm.reportedAt} onChange={v => setDefectForm(s => ({ ...s, reportedAt: v }))} />
            </Field>
            <Field label="故障现象与处置要求" req full>
              <Area rows={3} placeholder="详述机电设备异常部位、监测参数及厂商响应要求" value={defectForm.faultDesc} onChange={v => setDefectForm(s => ({ ...s, faultDesc: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'deduct' && (
        <Modal
          title="发起违约质保金扣减单"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitDeduction}>提交待核定</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={deductForm.plantId} onChange={v => setDeductForm(s => ({ ...s, plantId: v, contractId: '', defectId: '' }))} />
            </Field>
            <Field label="关联质保合同" req>
              <Select value={deductForm.contractId} onChange={v => setDeductForm(s => ({ ...s, contractId: v, defectId: '' }))} options={activeContractsForDeduct} />
            </Field>
            <Field label="关联故障单" req>
              <Select value={deductForm.defectId} onChange={v => setDeductForm(s => ({ ...s, defectId: v }))} options={defectsForDeduct} />
            </Field>
            <Field label="扣款单号" req>
              <Input placeholder="例如 EW-DED-202601" value={deductForm.deductNo} onChange={v => setDeductForm(s => ({ ...s, deductNo: v }))} />
            </Field>
            <Field label="扣减质保金金额（元）" req full>
              <Input type="number" min="0.01" step="0.01" placeholder="不得超过当前合同剩余质保金" value={deductForm.amountYuan} onChange={v => setDeductForm(s => ({ ...s, amountYuan: v }))} />
            </Field>
            <Field label="违约扣款事由" req full>
              <Area rows={3} placeholder="说明厂商超期响应、第三方代修费用核算依据" value={deductForm.reason} onChange={v => setDeductForm(s => ({ ...s, reason: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'release' && (
        <Modal
          title="申请质保期满余款解付"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitRelease}>提交双签审批</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={releaseForm.plantId} onChange={v => setReleaseForm(s => ({ ...s, plantId: v, contractId: '' }))} />
            </Field>
            <Field label="解付单号" req>
              <Input placeholder="例如 EW-REL-202601" value={releaseForm.releaseNo} onChange={v => setReleaseForm(s => ({ ...s, releaseNo: v }))} />
            </Field>
            <Field
              label="关联质保合同"
              req
              full
              hint={selectedContractForRelease
                ? `服务端将按最新剩余质保金 ${fmtN(safeNum(selectedContractForRelease.remainingYuan), 2)} 元核定解付（允许 0 元结清），到期时间：${fmtT(selectedContractForRelease.expireAt)}`
                : '须满足质保期届满、无未闭环故障且无待核定扣款'}
            >
              <Select value={releaseForm.contractId} onChange={v => setReleaseForm(s => ({ ...s, contractId: v }))} options={contractsForRelease} />
            </Field>
            <Field label="银行解付凭证号（唯一防重）" req full>
              <Input placeholder="输入银行电子付款回单/保函解付凭证号" value={releaseForm.bankVoucher} onChange={v => setReleaseForm(s => ({ ...s, bankVoucher: v }))} />
            </Field>
          </div>
        </Modal>
      )}
    </div>
  )
}
