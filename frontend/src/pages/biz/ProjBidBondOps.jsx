import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, PlantSelect, Tabs, Card, Table, Stat,
  Tag, Btn, Modal, Field, Input, Area, Select, Check, FilterBar, toast, fmtN, fmtT,
} from './kit'

const ROOT = '/t80-proj-bid'

const TABS = [
  { k: 'tenders', n: '招标标段台账' },
  { k: 'bonds', n: '保证金托管' },
  { k: 'refunds', n: '退付/转履约双签' },
  { k: 'protests', n: '质疑投诉闭环' },
]

const REFUND_TYPE_OPTIONS = [
  { v: '未中标退付', n: '未中标退付' },
  { v: '废标退付', n: '废标退付' },
  { v: '中标转履约', n: '中标转履约' },
]

const STATUS_MAP = {
  招标中: '招标中',
  已定标: '已定标',
  已废标: '已废标',
  质疑冻结: '质疑冻结',
  托管中: '托管中',
  已转履约保函: '已转履约保函',
  已退付: '已退付',
  待双签: '待双签',
  已办结: '已办结',
  调查中: '调查中',
  已答复闭环: '已答复闭环',
}

const STATUS_COLOR = {
  招标中: 'blue',
  已定标: 'green',
  已废标: 'gray',
  质疑冻结: 'red',
  托管中: 'blue',
  已转履约保函: 'green',
  已退付: 'gray',
  待双签: 'orange',
  已办结: 'green',
  调查中: 'red',
  已答复闭环: 'green',
}

const statusText = v => STATUS_MAP[v] || '其他状态'
const statusTag = v => <Tag c={STATUS_COLOR[v] || 'gray'} dot>{statusText(v)}</Tag>
const listOf = st => st.data?.list || []
const safeNum = v => {
  const n = Number(v)
  return Number.isFinite(n) ? n : 0
}
const parseReqNum = v => (String(v ?? '').trim() === '' ? NaN : Number(v))
const calcLimitYuan = (budgetYuan, bondRatePct) => Math.round(safeNum(budgetYuan) * safeNum(bondRatePct)) / 100

const initTenderForm = plantId => ({
  plantId,
  tenderCode: '',
  tenderName: '',
  budgetYuan: '1000000',
  bondRatePct: '2.0',
})

const initBondForm = plantId => ({
  plantId,
  tenderId: '',
  bondNo: '',
  bidderCode: '',
  bidderName: '',
  amountYuan: '',
  bankReceiptNo: '',
  isWinner: false,
})

const initRefundForm = plantId => ({
  plantId,
  bondId: '',
  refundNo: '',
  refundType: '未中标退付',
})

const initProtestForm = plantId => ({
  plantId,
  tenderId: '',
  protestNo: '',
  bidderName: '',
  reason: '',
})

export default function ProjBidBondOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('tenders')
  const [modal, setModal] = useState('')
  const [tick, setTick] = useState(0)
  const [tenderForm, setTenderForm] = useState(() => initTenderForm(''))
  const [bondForm, setBondForm] = useState(() => initBondForm(''))
  const [refundForm, setRefundForm] = useState(() => initRefundForm(''))
  const [protestForm, setProtestForm] = useState(() => initProtestForm(''))
  const [resolveTarget, setResolveTarget] = useState(null)
  const [resolveNote, setResolveNote] = useState('')
  const [run, busy] = useAct()

  const params = plantId ? { plantId } : {}
  const tendersSt = useLoad(() => biz.get(ROOT + '/tenders', params), [plantId, tick])
  const bondsSt = useLoad(() => biz.get(ROOT + '/bonds', params), [plantId, tick])
  const refundsSt = useLoad(() => biz.get(ROOT + '/refunds', params), [plantId, tick])
  const protestsSt = useLoad(() => biz.get(ROOT + '/protests', params), [plantId, tick])

  const tenders = listOf(tendersSt)
  const bonds = listOf(bondsSt)
  const refunds = listOf(refundsSt)
  const protests = listOf(protestsSt)

  const tenderMap = useMemo(() => new Map(tenders.map(x => [x.id, x])), [tenders])
  const bondMap = useMemo(() => new Map(bonds.map(x => [x.id, x])), [bonds])

  const refresh = () => setTick(n => n + 1)
  const closeModal = () => {
    setModal('')
    setResolveTarget(null)
    setResolveNote('')
  }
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
    if (kind === 'tender') setTenderForm(initTenderForm(pid))
    if (kind === 'bond') setBondForm(initBondForm(pid))
    if (kind === 'refund') setRefundForm(initRefundForm(pid))
    if (kind === 'protest') setProtestForm(initProtestForm(pid))
    setModal(kind)
  }

  useEffect(() => {
    if (!modal || !plants.length) return
    const fallback = String(plantId || plants[0]?.id || '')
    if (!fallback) return
    if (modal === 'tender' && !tenderForm.plantId) setTenderForm(s => (s.plantId ? s : { ...s, plantId: fallback }))
    if (modal === 'bond' && !bondForm.plantId) setBondForm(s => (s.plantId ? s : { ...s, plantId: fallback }))
    if (modal === 'refund' && !refundForm.plantId) setRefundForm(s => (s.plantId ? s : { ...s, plantId: fallback }))
    if (modal === 'protest' && !protestForm.plantId) setProtestForm(s => (s.plantId ? s : { ...s, plantId: fallback }))
  }, [modal, plants, plantId, tenderForm.plantId, bondForm.plantId, refundForm.plantId, protestForm.plantId])

  const openResolveModal = row => {
    setResolveTarget(row)
    setResolveNote('')
    setModal('resolve')
  }

  const frozenTenderCount = tenders.filter(x => x.status === '质疑冻结').length
  const escrowedBondSum = bonds
    .filter(x => x.status === '托管中')
    .reduce((sum, x) => sum + safeNum(x.amountYuan), 0)
  const pendingRefundCount = refunds.filter(x => x.status === '待双签').length
  const openProtestCount = protests.filter(x => x.status === '调查中').length

  const loadErr = [tendersSt, bondsSt, refundsSt, protestsSt].find(x => x.error)

  const biddingTenderOptions = useMemo(() => ([
    { v: '', n: '请选择招标中标段' },
    ...tenders
      .filter(x => x.status === '招标中' && (!bondForm.plantId || String(x.plantId) === String(bondForm.plantId)))
      .map(x => ({
        v: String(x.id),
        n: `${x.tenderCode} · ${x.tenderName}（上限 ${fmtN(calcLimitYuan(x.budgetYuan, x.bondRatePct), 2)} 元）`,
      })),
  ]), [tenders, bondForm.plantId])

  const allTenderOptionsForProtest = useMemo(() => ([
    { v: '', n: '请选择关联工程标段' },
    ...tenders
      .filter(x => !protestForm.plantId || String(x.plantId) === String(protestForm.plantId))
      .map(x => ({
        v: String(x.id),
        n: `${x.tenderCode} · ${x.tenderName}（${statusText(x.status)}）`,
      })),
  ]), [tenders, protestForm.plantId])

  const escrowedBondOptions = useMemo(() => ([
    { v: '', n: '请选择托管中保证金' },
    ...bonds
      .filter(x => x.status === '托管中' && (!refundForm.plantId || String(x.plantId) === String(refundForm.plantId)))
      .map(x => {
        const td = tenderMap.get(x.tenderId)
        const roleTag = x.isWinner ? '中标人' : '未中标'
        return {
          v: String(x.id),
          n: `${x.bondNo} · ${x.bidderName}（${roleTag} · ${fmtN(safeNum(x.amountYuan), 2)} 元${td ? ' · ' + td.tenderCode : ''}）`,
        }
      }),
  ]), [bonds, refundForm.plantId, tenderMap])

  const selectedBondForRefund = useMemo(
    () => bondMap.get(Number(refundForm.bondId)) || null,
    [bondMap, refundForm.bondId],
  )

  const tenderCols = [
    { k: 'tenderCode', t: '标段编号' },
    { k: 'tenderName', t: '工程标段名称' },
    { k: 'budgetYuan', t: '工程估算价(元)', num: true, r: row => fmtN(safeNum(row.budgetYuan), 2) },
    { k: 'bondRatePct', t: '保证金比例(%)', num: true, r: row => fmtN(safeNum(row.bondRatePct), 2) },
    { k: 'limitYuan', t: '2%红线限额(元)', num: true, r: row => fmtN(calcLimitYuan(row.budgetYuan, row.bondRatePct), 2) },
    { k: 'prevStatus', t: '冻结前状态', r: row => row.prevStatus ? statusTag(row.prevStatus) : '--' },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
  ]

  const bondCols = [
    { k: 'bondNo', t: '托管单号' },
    { k: 'tenderId', t: '关联标段', r: row => tenderMap.get(row.tenderId)?.tenderCode || `#${row.tenderId}` },
    { k: 'bidderCode', t: '投标人代码' },
    { k: 'bidderName', t: '投标人名称' },
    { k: 'amountYuan', t: '托管金额(元)', num: true, r: row => fmtN(safeNum(row.amountYuan), 2) },
    { k: 'bankReceiptNo', t: '银行回单号' },
    { k: 'isWinner', t: '中标标记', r: row => row.isWinner ? <Tag c="green">中标人</Tag> : <Tag c="gray">非中标</Tag> },
    { k: 'paidAt', t: '缴款时间', r: row => fmtT(row.paidAt) },
    { k: 'creator', t: '登记人', r: row => row.creator || '--' },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
  ]

  const refundCols = [
    { k: 'refundNo', t: '退付单号' },
    { k: 'tenderId', t: '关联标段', r: row => tenderMap.get(row.tenderId)?.tenderCode || `#${row.tenderId}` },
    { k: 'bondId', t: '关联保证金', r: row => bondMap.get(row.bondId)?.bondNo || `#${row.bondId}` },
    { k: 'refundType', t: '办理类型', r: row => <Tag c={row.refundType === '中标转履约' ? 'purple' : 'blue'}>{row.refundType || '--'}</Tag> },
    { k: 'refundYuan', t: '退付/转履约金额(元)', num: true, r: row => fmtN(safeNum(row.refundYuan), 2) },
    { k: 'proposer', t: '申请人', r: row => row.proposer || '--' },
    { k: 'approver', t: '双签审批人', r: row => row.approver || '--' },
    { k: 'approvedAt', t: '办结时间', r: row => fmtT(row.approvedAt) },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
    {
      k: 'op',
      t: '操作',
      r: row => row.status === '待双签' && (
        <Btn
          sm
          kind="ok"
          loading={busy}
          onClick={() => execAction(() => biz.put(`${ROOT}/refunds/${row.id}/approve`, {}), '保证金退付/转履约已完成异人双签办结')}
        >
          异人双签审批
        </Btn>
      ),
    },
  ]

  const protestCols = [
    { k: 'protestNo', t: '质疑单号' },
    { k: 'tenderId', t: '关联标段', r: row => tenderMap.get(row.tenderId)?.tenderCode || `#${row.tenderId}` },
    { k: 'bidderName', t: '质疑投标人' },
    { k: 'reason', t: '质疑事由', r: row => row.reason || '--' },
    { k: 'filedAt', t: '受理时间', r: row => fmtT(row.filedAt) },
    { k: 'reporter', t: '受理人', r: row => row.reporter || '--' },
    { k: 'resolver', t: '答复闭环人', r: row => row.resolver || '--' },
    { k: 'resolutionNote', t: '答复结论', r: row => row.resolutionNote || '--' },
    { k: 'resolvedAt', t: '闭环时间', r: row => fmtT(row.resolvedAt) },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
    {
      k: 'op',
      t: '操作',
      r: row => row.status === '调查中' && (
        <Btn
          sm
          kind="pri"
          loading={busy}
          onClick={() => openResolveModal(row)}
        >
          答复闭环
        </Btn>
      ),
    },
  ]

  const submitTender = () => {
    const pid = parseReqNum(tenderForm.plantId)
    const budgetYuan = parseReqNum(tenderForm.budgetYuan)
    const bondRatePct = parseReqNum(tenderForm.bondRatePct)
    if (!Number.isFinite(pid) || pid <= 0) {
      toast.err('请选择归属厂站')
      return
    }
    if (!Number.isFinite(budgetYuan) || budgetYuan <= 0) {
      toast.err('工程估算价必须为大于 0 的有效数值')
      return
    }
    if (!Number.isFinite(bondRatePct) || bondRatePct <= 0 || bondRatePct > 2) {
      toast.err('保证金比例须大于 0 且不超过 2%')
      return
    }
    return execAction(
      () => biz.post(`${ROOT}/tenders`, {
        plantId: pid,
        tenderCode: tenderForm.tenderCode.trim(),
        tenderName: tenderForm.tenderName.trim(),
        budgetYuan,
        bondRatePct,
      }),
      '涉水工程招标标段已立项',
      true,
    )
  }

  const submitBond = () => {
    const pid = parseReqNum(bondForm.plantId)
    const tid = parseReqNum(bondForm.tenderId)
    const amountYuan = parseReqNum(bondForm.amountYuan)
    if (!Number.isFinite(pid) || pid <= 0) {
      toast.err('请选择归属厂站')
      return
    }
    if (!Number.isFinite(tid) || tid <= 0) {
      toast.err('请选择关联招标标段')
      return
    }
    if (!Number.isFinite(amountYuan) || amountYuan <= 0) {
      toast.err('缴款金额必须为大于 0 的有效数值')
      return
    }
    return execAction(
      () => biz.post(`${ROOT}/bonds`, {
        plantId: pid,
        tenderId: tid,
        bondNo: bondForm.bondNo.trim(),
        bidderCode: bondForm.bidderCode.trim(),
        bidderName: bondForm.bidderName.trim(),
        amountYuan,
        bankReceiptNo: bondForm.bankReceiptNo.trim(),
        isWinner: Boolean(bondForm.isWinner),
      }),
      '投标保证金托管登记已完成',
      true,
    )
  }

  const submitRefund = () => {
    const pid = parseReqNum(refundForm.plantId)
    const bid = parseReqNum(refundForm.bondId)
    if (!Number.isFinite(pid) || pid <= 0) {
      toast.err('请选择归属厂站')
      return
    }
    if (!Number.isFinite(bid) || bid <= 0) {
      toast.err('请选择关联托管保证金')
      return
    }
    return execAction(
      () => biz.post(`${ROOT}/refunds`, {
        plantId: pid,
        bondId: bid,
        tenderId: Number(selectedBondForRefund?.tenderId || 0),
        refundNo: refundForm.refundNo.trim(),
        refundType: refundForm.refundType,
      }),
      '退付/转履约申请已提交待异人双签',
      true,
    )
  }

  const submitProtest = () => {
    const pid = parseReqNum(protestForm.plantId)
    const tid = parseReqNum(protestForm.tenderId)
    if (!Number.isFinite(pid) || pid <= 0) {
      toast.err('请选择归属厂站')
      return
    }
    if (!Number.isFinite(tid) || tid <= 0) {
      toast.err('请选择关联工程标段')
      return
    }
    return execAction(
      () => biz.post(`${ROOT}/protests`, {
        plantId: pid,
        tenderId: tid,
        protestNo: protestForm.protestNo.trim(),
        bidderName: protestForm.bidderName.trim(),
        reason: protestForm.reason.trim(),
      }),
      '质疑投诉已受理并自动冻结对应标段',
      true,
    )
  }

  const submitResolveProtest = () => {
    if (!resolveTarget) return
    return execAction(
      () => biz.put(`${ROOT}/protests/${Number(resolveTarget.id)}/resolve`, {
        resolutionNote: resolveNote.trim(),
      }),
      '质疑投诉已异人答复闭环',
      true,
    )
  }

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">涉水工程投标保证金与质疑冻结管理</h2>
          <p className="biz-muted">投标保证金 2% 比例红线托管、银行回单唯一防重、质疑投诉联动冻结门禁及退付/转履约保函异人双签</p>
        </div>
      </div>

      {loadErr && <div className="biz-alert biz-err">加载失败：{loadErr.error}</div>}

      <div className="biz-stats" style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 12, marginBottom: 14 }}>
        <Stat k="招标标段总数" v={tenders.length} unit="个" tone="blue" sub={`质疑冻结 ${frozenTenderCount} 个`} />
        <Stat k="托管中保证金" v={fmtN(escrowedBondSum, 2)} unit="元" tone="green" sub={`共 ${bonds.length} 笔台账`} />
        <Stat k="待双签退付/转履约" v={pendingRefundCount} unit="笔" tone="orange" />
        <Stat k="调查中质疑投诉" v={openProtestCount} unit="宗" tone="red" />
      </div>

      <FilterBar right={<Btn onClick={refresh}>刷新</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <Tabs items={TABS} value={tab} onChange={setTab} />

      {tab === 'tenders' && (
        <Card
          title="招标标段台账"
          sub="遵循《招标投标法实施条例》，保证金比例严控在工程估算价 2% 红线以内"
          ext={<Btn kind="pri" onClick={() => openModal('tender')}>+ 新建招标标段</Btn>}
        >
          <Table columns={tenderCols} rows={tenders} loading={tendersSt.loading} empty="暂无工程招标标段记录" />
        </Card>
      )}

      {tab === 'bonds' && (
        <Card
          title="保证金托管登记"
          sub="同标段同投标人及银行回单号唯一防重，金额不得突破标段法定保证金限额"
          ext={<Btn kind="pri" onClick={() => openModal('bond')}>+ 登记保证金托管</Btn>}
        >
          <Table columns={bondCols} rows={bonds} loading={bondsSt.loading} empty="暂无保证金托管台账" />
        </Card>
      )}

      {tab === 'refunds' && (
        <Card
          title="退付/转履约保函双签"
          sub="标段质疑冻结或存在调查中质疑时强制阻断放款，须异人双签办结且同一保证金仅允许申请一次"
          ext={<Btn kind="pri" onClick={() => openModal('refund')}>+ 发起退付/转履约</Btn>}
        >
          <Table columns={refundCols} rows={refunds} loading={refundsSt.loading} empty="暂无退付或转履约双签单" />
        </Card>
      )}

      {tab === 'protests' && (
        <Card
          title="质疑投诉闭环管理"
          sub="受理质疑自动冻结标段并保留原状态；全部调查中质疑异人答复闭环后自动恢复原标段状态"
          ext={<Btn kind="pri" onClick={() => openModal('protest')}>+ 受理质疑投诉</Btn>}
        >
          <Table columns={protestCols} rows={protests} loading={protestsSt.loading} empty="暂无质疑投诉记录" />
        </Card>
      )}

      {modal === 'tender' && (
        <Modal
          title="新建涉水工程招标标段"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitTender}>确认立项</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={tenderForm.plantId} onChange={v => setTenderForm(s => ({ ...s, plantId: v }))} />
            </Field>
            <Field label="标段编号" req>
              <Input placeholder="例如 PB-TND-202601" value={tenderForm.tenderCode} onChange={v => setTenderForm(s => ({ ...s, tenderCode: v }))} />
            </Field>
            <Field label="标段名称" req full>
              <Input placeholder="例如 净水厂深度处理工艺改造工程" value={tenderForm.tenderName} onChange={v => setTenderForm(s => ({ ...s, tenderName: v }))} />
            </Field>
            <Field label="工程估算价（元）" req>
              <Input type="number" min="1" step="1000" value={tenderForm.budgetYuan} onChange={v => setTenderForm(s => ({ ...s, budgetYuan: v }))} />
            </Field>
            <Field label="保证金比例（%，≤ 2.0%）" req hint={`法定保证金上限：${fmtN(calcLimitYuan(tenderForm.budgetYuan, tenderForm.bondRatePct), 2)} 元`}>
              <Input type="number" min="0.01" max="2" step="0.1" value={tenderForm.bondRatePct} onChange={v => setTenderForm(s => ({ ...s, bondRatePct: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'bond' && (
        <Modal
          title="登记投标保证金托管"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitBond}>确认托管登记</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={bondForm.plantId} onChange={v => setBondForm(s => ({ ...s, plantId: v, tenderId: '' }))} />
            </Field>
            <Field label="关联招标标段" req>
              <Select value={bondForm.tenderId} onChange={v => setBondForm(s => ({ ...s, tenderId: v }))} options={biddingTenderOptions} />
            </Field>
            <Field label="托管单号" req>
              <Input placeholder="例如 PB-BND-202601" value={bondForm.bondNo} onChange={v => setBondForm(s => ({ ...s, bondNo: v }))} />
            </Field>
            <Field label="投标人统一代码" req>
              <Input placeholder="例如 BID-91310001" value={bondForm.bidderCode} onChange={v => setBondForm(s => ({ ...s, bidderCode: v }))} />
            </Field>
            <Field label="投标人名称" req full>
              <Input placeholder="输入投标单位全称" value={bondForm.bidderName} onChange={v => setBondForm(s => ({ ...s, bidderName: v }))} />
            </Field>
            <Field label="缴款金额（元）" req>
              <Input type="number" min="0.01" step="0.01" value={bondForm.amountYuan} onChange={v => setBondForm(s => ({ ...s, amountYuan: v }))} />
            </Field>
            <Field label="银行回单号（唯一防重）" req>
              <Input placeholder="输入银行电子回单号" value={bondForm.bankReceiptNo} onChange={v => setBondForm(s => ({ ...s, bankReceiptNo: v }))} />
            </Field>
            <Field label="中标候选标记" full>
              <Check checked={bondForm.isWinner} onChange={v => setBondForm(s => ({ ...s, isWinner: v }))}>
                标记为中标人（后续可申请中标转履约保函）
              </Check>
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'refund' && (
        <Modal
          title="发起保证金退付/转履约申请"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitRefund}>提交待双签</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={refundForm.plantId} onChange={v => setRefundForm(s => ({ ...s, plantId: v, bondId: '' }))} />
            </Field>
            <Field label="退付单号" req>
              <Input placeholder="例如 PB-RFD-202601" value={refundForm.refundNo} onChange={v => setRefundForm(s => ({ ...s, refundNo: v }))} />
            </Field>
            <Field label="关联托管保证金" req full hint={selectedBondForRefund ? `服务端将强制按实缴金额 ${fmtN(safeNum(selectedBondForRefund.amountYuan), 2)} 元锁定退付/转履约金额` : '请选择托管中状态的保证金'}>
              <Select value={refundForm.bondId} onChange={v => setRefundForm(s => ({ ...s, bondId: v }))} options={escrowedBondOptions} />
            </Field>
            <Field label="办理类型" req full>
              <Select value={refundForm.refundType} onChange={v => setRefundForm(s => ({ ...s, refundType: v }))} options={REFUND_TYPE_OPTIONS} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'protest' && (
        <Modal
          title="受理招投标质疑投诉"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="danger" loading={busy} onClick={submitProtest}>受理并冻结标段</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={protestForm.plantId} onChange={v => setProtestForm(s => ({ ...s, plantId: v, tenderId: '' }))} />
            </Field>
            <Field label="关联工程标段" req>
              <Select value={protestForm.tenderId} onChange={v => setProtestForm(s => ({ ...s, tenderId: v }))} options={allTenderOptionsForProtest} />
            </Field>
            <Field label="质疑单号" req>
              <Input placeholder="例如 PB-PRT-202601" value={protestForm.protestNo} onChange={v => setProtestForm(s => ({ ...s, protestNo: v }))} />
            </Field>
            <Field label="质疑投标人名称" req>
              <Input placeholder="输入提出质疑的投标人名称" value={protestForm.bidderName} onChange={v => setProtestForm(s => ({ ...s, bidderName: v }))} />
            </Field>
            <Field label="质疑投诉事由" req full>
              <Area rows={3} placeholder="详细填写异议条款、评审争议点及佐证说明" value={protestForm.reason} onChange={v => setProtestForm(s => ({ ...s, reason: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'resolve' && resolveTarget && (
        <Modal
          title={`质疑投诉答复闭环 · ${resolveTarget.protestNo}`}
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} disabled={!resolveNote.trim()} onClick={submitResolveProtest}>确认答复闭环</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="关联标段">
              <Input value={tenderMap.get(resolveTarget.tenderId)?.tenderCode || `#${resolveTarget.tenderId}`} disabled />
            </Field>
            <Field label="质疑投标人">
              <Input value={resolveTarget.bidderName || '--'} disabled />
            </Field>
            <Field label="原质疑事由" full>
              <Area rows={2} value={resolveTarget.reason || '--'} disabled />
            </Field>
            <Field label="书面答复结论" req full hint="须由非登记人异人答复；当标段下无其他调查中质疑时自动解冻并恢复原状态">
              <Area rows={4} placeholder="请输入书面核查意见与答复结论（必填）" value={resolveNote} onChange={setResolveNote} />
            </Field>
          </div>
        </Modal>
      )}
    </div>
  )
}
