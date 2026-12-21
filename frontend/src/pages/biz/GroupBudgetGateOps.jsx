import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, toast, PlantSelect, Tabs, Card, Table, Stat,
  Tag, Btn, Modal, Field, Input, Area, Select, FilterBar, fmtN, fmtT,
} from './kit'

const ROOT = '/t82-budget-cap'

const TABS = [
  { k: 'lines', n: '年度预算科目' },
  { k: 'spends', n: '刚性支付双签' },
  { k: 'addenda', n: '预算追加三重一大' },
  { k: 'locks', n: '年度封账审计' },
]

const YEAR_OPTIONS = [
  { v: '2024', n: '2024 年度' },
  { v: '2025', n: '2025 年度' },
  { v: '2026', n: '2026 年度' },
  { v: '2027', n: '2027 年度' },
]

const STATUS_COLOR = {
  执行中: 'blue',
  已锁账: 'gray',
  待双签支付: 'orange',
  已扣款支付: 'green',
  待三重一大双签: 'purple',
  已追加生效: 'green',
  待双签封账: 'orange',
  已年度封账: 'red',
}

const statusTag = v => <Tag c={STATUS_COLOR[v] || 'gray'} dot>{v || '未知状态'}</Tag>
const listOf = st => st.data?.list || []

const parseRequiredNum = (raw, label) => {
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
  return n
}

const initLineForm = (plantId, fiscalYear) => ({
  plantId,
  fiscalYear: fiscalYear || '2026',
  subjectCode: '',
  subjectName: '',
  capYuan: '',
})

const initSpendForm = plantId => ({
  plantId,
  lineId: '',
  spendNo: '',
  payeeName: '',
  amountYuan: '',
  purpose: '',
})

const initAddendumForm = plantId => ({
  plantId,
  lineId: '',
  addNo: '',
  addYuan: '',
  meetingResNo: '',
  reason: '',
})

const initLockForm = (plantId, fiscalYear) => ({
  plantId,
  fiscalYear: fiscalYear || '2026',
  lockNo: '',
})

export default function GroupBudgetGateOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [fiscalYear, setFiscalYear] = useState('')
  const [tab, setTab] = useState('lines')
  const [modal, setModal] = useState('')
  const [tick, setTick] = useState(0)

  const [lineForm, setLineForm] = useState(() => initLineForm('', '2026'))
  const [spendForm, setSpendForm] = useState(() => initSpendForm(''))
  const [addForm, setAddForm] = useState(() => initAddendumForm(''))
  const [lockForm, setLockForm] = useState(() => initLockForm('', '2026'))
  const [run, busy] = useAct()

  const baseParams = plantId ? { plantId } : {}
  const yearParams = {
    ...(plantId ? { plantId } : {}),
    ...(fiscalYear ? { fiscalYear } : {}),
  }

  const linesSt = useLoad(() => biz.get(ROOT + '/lines', yearParams), [plantId, fiscalYear, tick])
  const spendsSt = useLoad(() => biz.get(ROOT + '/spends', baseParams), [plantId, tick])
  const addendaSt = useLoad(() => biz.get(ROOT + '/addenda', baseParams), [plantId, tick])
  const locksSt = useLoad(() => biz.get(ROOT + '/locks', yearParams), [plantId, fiscalYear, tick])

  const lines = listOf(linesSt)
  const spends = listOf(spendsSt)
  const addenda = listOf(addendaSt)
  const locks = listOf(locksSt)

  const lineMap = useMemo(() => new Map(lines.map(x => [x.id, x])), [lines])
  const plantMap = useMemo(() => new Map(plants.map(p => [p.id, p.shortName || p.name])), [plants])

  const refresh = () => setTick(n => n + 1)
  const closeModal = () => setModal('')
  const defaultPlant = () => String(plantId || plants[0]?.id || '')

  useEffect(() => {
    if (!modal || !plants.length) return
    const pid = String(plantId || plants[0]?.id || '')
    if (!pid) return
    if (modal === 'line' && !lineForm.plantId) setLineForm(s => (s.plantId ? s : { ...s, plantId: pid }))
    if (modal === 'spend' && !spendForm.plantId) setSpendForm(s => (s.plantId ? s : { ...s, plantId: pid }))
    if (modal === 'addendum' && !addForm.plantId) setAddForm(s => (s.plantId ? s : { ...s, plantId: pid }))
    if (modal === 'lock' && !lockForm.plantId) setLockForm(s => (s.plantId ? s : { ...s, plantId: pid }))
  }, [modal, plants, plantId, lineForm.plantId, spendForm.plantId, addForm.plantId, lockForm.plantId])

  const execAction = async (fn, okMsg, closeAfter = false) => {
    const ok = await run(fn, okMsg)
    if (ok) {
      if (closeAfter) closeModal()
      refresh()
    }
  }

  const openModal = kind => {
    const pid = defaultPlant()
    const fy = fiscalYear || '2026'
    if (kind === 'line') setLineForm(initLineForm(pid, fy))
    if (kind === 'spend') setSpendForm(initSpendForm(pid))
    if (kind === 'addendum') setAddForm(initAddendumForm(pid))
    if (kind === 'lock') setLockForm(initLockForm(pid, fy))
    setModal(kind)
  }

  const totalCapYuan = lines.reduce((sum, x) => sum + (Number(x.capYuan) || 0), 0)
  const totalRemYuan = lines.reduce((sum, x) => sum + (Number(x.remainingYuan) || 0), 0)
  const totalSpentYuan = Math.max(0, totalCapYuan - totalRemYuan)
  const overallRatePct = totalCapYuan > 0 ? (totalSpentYuan / totalCapYuan) * 100 : 0
  const activeLineCount = lines.filter(x => x.status === '执行中').length
  const lockedLineCount = lines.filter(x => x.status === '已锁账').length
  const pendingSpendCount = spends.filter(x => x.status === '待双签支付').length
  const pendingAddCount = addenda.filter(x => x.status === '待三重一大双签').length
  const lockedYearCount = locks.filter(x => x.status === '已年度封账').length

  const loadErr = [linesSt, spendsSt, addendaSt, locksSt].find(x => x.error)

  const activeLineOptions = useMemo(() => ([
    { v: '', n: '请选择执行中预算科目' },
    ...lines
      .filter(x => x.status === '执行中' && (!spendForm.plantId || String(x.plantId) === String(spendForm.plantId)))
      .map(x => ({
        v: String(x.id),
        n: `[${x.fiscalYear}] ${x.subjectCode} · ${x.subjectName}（余 ${fmtN(x.remainingYuan, 2)} 元）`,
      })),
  ]), [lines, spendForm.plantId])

  const addLineOptions = useMemo(() => ([
    { v: '', n: '请选择执行中预算科目' },
    ...lines
      .filter(x => x.status === '执行中' && (!addForm.plantId || String(x.plantId) === String(addForm.plantId)))
      .map(x => ({
        v: String(x.id),
        n: `[${x.fiscalYear}] ${x.subjectCode} · ${x.subjectName}（封顶 ${fmtN(x.capYuan, 2)} 元）`,
      })),
  ]), [lines, addForm.plantId])

  const selectedAddLine = lineMap.get(Number(addForm.lineId))
  const addRedlineYuan = selectedAddLine ? Math.round(Number(selectedAddLine.capYuan || 0) * 10) / 100 : 0
  const overRedline = selectedAddLine && Number(addForm.addYuan) > addRedlineYuan

  const tabItems = TABS.map(t => {
    if (t.k === 'spends' && pendingSpendCount) return { ...t, c: pendingSpendCount }
    if (t.k === 'addenda' && pendingAddCount) return { ...t, c: pendingAddCount }
    return t
  })

  const lineCols = [
    { k: 'plantId', t: '所属厂站', r: row => plantMap.get(row.plantId) || `厂站#${row.plantId}` },
    { k: 'fiscalYear', t: '预算年度', align: 'center', r: row => `${row.fiscalYear} 年` },
    { k: 'subjectCode', t: '科目编码' },
    { k: 'subjectName', t: '科目名称' },
    { k: 'capYuan', t: '封顶额度(元)', num: true, r: row => fmtN(row.capYuan, 2) },
    {
      k: 'spentYuan',
      t: '已执行(元)',
      num: true,
      r: row => fmtN(Math.max(0, (Number(row.capYuan) || 0) - (Number(row.remainingYuan) || 0)), 2),
    },
    { k: 'remainingYuan', t: '可用余额(元)', num: true, r: row => fmtN(row.remainingYuan, 2) },
    {
      k: 'execRate',
      t: '执行率',
      num: true,
      r: row => {
        const cap = Number(row.capYuan) || 0
        const spent = Math.max(0, cap - (Number(row.remainingYuan) || 0))
        return cap > 0 ? `${fmtN((spent / cap) * 100, 2)}%` : '0%'
      },
    },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
  ]

  const spendCols = [
    { k: 'spendNo', t: '支付单号' },
    { k: 'plantId', t: '所属厂站', r: row => plantMap.get(row.plantId) || `厂站#${row.plantId}` },
    {
      k: 'lineId',
      t: '预算科目',
      r: row => {
        const ln = lineMap.get(row.lineId)
        return ln ? `${ln.subjectCode} · ${ln.subjectName}` : `科目#${row.lineId}`
      },
    },
    { k: 'payeeName', t: '收款单位' },
    { k: 'amountYuan', t: '申请金额(元)', num: true, r: row => fmtN(row.amountYuan, 2) },
    { k: 'purpose', t: '支付事由', r: row => row.purpose || '--' },
    { k: 'requestedAt', t: '申请时间', r: row => fmtT(row.requestedAt) },
    { k: 'applicant', t: '申请人', r: row => row.applicant || '--' },
    { k: 'approver', t: '双签审批人', r: row => row.approver || '--' },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
    {
      k: 'op',
      t: '操作',
      r: row => row.status === '待双签支付' && (
        <Btn
          sm
          kind="pri"
          loading={busy}
          onClick={() => execAction(() => biz.put(`${ROOT}/spends/${row.id}/approve`, {}), '支付申请已通过异人双签并刚性扣减预算额度')}
        >
          异人双签扣款
        </Btn>
      ),
    },
  ]

  const addCols = [
    { k: 'addNo', t: '追加单号' },
    { k: 'plantId', t: '所属厂站', r: row => plantMap.get(row.plantId) || `厂站#${row.plantId}` },
    {
      k: 'lineId',
      t: '预算科目',
      r: row => {
        const ln = lineMap.get(row.lineId)
        return ln ? `${ln.subjectCode} · ${ln.subjectName}` : `科目#${row.lineId}`
      },
    },
    { k: 'addYuan', t: '追加金额(元)', num: true, r: row => fmtN(row.addYuan, 2) },
    { k: 'meetingResNo', t: '三重一大决议号', r: row => row.meetingResNo || '--' },
    { k: 'reason', t: '追加事由', r: row => row.reason || '--' },
    { k: 'proposer', t: '提请人', r: row => row.proposer || '--' },
    { k: 'approver', t: '审批人', r: row => row.approver || '--' },
    { k: 'approvedAt', t: '生效时间', r: row => fmtT(row.approvedAt) },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
    {
      k: 'op',
      t: '操作',
      r: row => row.status === '待三重一大双签' && (
        <Btn
          sm
          kind="ok"
          loading={busy}
          onClick={() => execAction(() => biz.put(`${ROOT}/addenda/${row.id}/approve`, {}), '预算追加已通过异人双签并原子生效')}
        >
          三重一大双签
        </Btn>
      ),
    },
  ]

  const lockCols = [
    { k: 'lockNo', t: '封账单号' },
    { k: 'plantId', t: '所属厂站', r: row => plantMap.get(row.plantId) || `厂站#${row.plantId}` },
    { k: 'fiscalYear', t: '封账年度', align: 'center', r: row => `${row.fiscalYear} 年` },
    { k: 'totalCapYuan', t: '年度封顶总额(元)', num: true, r: row => fmtN(row.totalCapYuan, 2) },
    { k: 'totalSpentYuan', t: '累计已支付(元)', num: true, r: row => fmtN(row.totalSpentYuan, 2) },
    { k: 'execRatePct', t: '年度执行率', num: true, r: row => `${fmtN(row.execRatePct, 2)}%` },
    { k: 'creator', t: '发起人', r: row => row.creator || '--' },
    { k: 'approver', t: '封账审批人', r: row => row.approver || '--' },
    { k: 'lockedAt', t: '封账时间', r: row => fmtT(row.lockedAt) },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
    {
      k: 'op',
      t: '操作',
      r: row => row.status === '待双签封账' && (
        <Btn
          sm
          kind="danger"
          loading={busy}
          onClick={() => execAction(() => biz.put(`${ROOT}/locks/${row.id}/lock`, {}), '年度预算已完成异人双签封账并冻结全年度科目')}
        >
          双签封账冻结
        </Btn>
      ),
    },
  ]

  const submitLine = () => {
    if (!Number(lineForm.plantId)) {
      toast.err('请先选择归属厂站')
      return
    }
    const fy = parseRequiredNum(lineForm.fiscalYear, '预算年度')
    if (fy === null) return
    const capYuan = parseRequiredNum(lineForm.capYuan, '年度封顶额度')
    if (capYuan === null) return
    execAction(
      () => biz.post(`${ROOT}/lines`, {
        plantId: Number(lineForm.plantId),
        fiscalYear: fy,
        subjectCode: lineForm.subjectCode.trim(),
        subjectName: lineForm.subjectName.trim(),
        capYuan,
      }),
      '年度预算封顶科目已登记',
      true,
    )
  }

  const submitSpend = () => {
    if (!Number(spendForm.plantId) || !Number(spendForm.lineId)) {
      toast.err('请先选择归属厂站与预算科目')
      return
    }
    const amountYuan = parseRequiredNum(spendForm.amountYuan, '申请支付金额')
    if (amountYuan === null) return
    execAction(
      () => biz.post(`${ROOT}/spends`, {
        plantId: Number(spendForm.plantId),
        lineId: Number(spendForm.lineId),
        spendNo: spendForm.spendNo.trim(),
        payeeName: spendForm.payeeName.trim(),
        amountYuan,
        purpose: spendForm.purpose.trim(),
      }),
      '预算支付申请已提交待异人双签',
      true,
    )
  }

  const submitAddendum = () => {
    if (!Number(addForm.plantId) || !Number(addForm.lineId)) {
      toast.err('请先选择归属厂站与预算科目')
      return
    }
    const addYuan = parseRequiredNum(addForm.addYuan, '追加金额')
    if (addYuan === null) return
    execAction(
      () => biz.post(`${ROOT}/addenda`, {
        plantId: Number(addForm.plantId),
        lineId: Number(addForm.lineId),
        addNo: addForm.addNo.trim(),
        addYuan,
        meetingResNo: addForm.meetingResNo.trim(),
        reason: addForm.reason.trim(),
      }),
      '预算追加申请已提交待双签审批',
      true,
    )
  }

  const submitLock = () => {
    if (!Number(lockForm.plantId)) {
      toast.err('请先选择归属厂站')
      return
    }
    const fy = parseRequiredNum(lockForm.fiscalYear, '封账年度')
    if (fy === null) return
    execAction(
      () => biz.post(`${ROOT}/locks`, {
        plantId: Number(lockForm.plantId),
        fiscalYear: fy,
        lockNo: lockForm.lockNo.trim(),
      }),
      '年度封账审计单已生成待双签冻结',
      true,
    )
  }

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">集团全面预算科目封顶与刚性锁付审计</h2>
          <p className="biz-muted">年度预算科目封顶管控、并发原子扣减刚性锁付、超10%红线三重一大异人双签追加与年度执行冻结封账</p>
        </div>
      </div>

      {loadErr && <div className="biz-alert biz-err">加载失败：{loadErr.error}</div>}

      <div className="biz-stats" style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 12, marginBottom: 14 }}>
        <Stat
          k="预算封顶总额"
          v={fmtN(totalCapYuan, 2)}
          unit="元"
          tone="blue"
          sub={`已执行 ${fmtN(totalSpentYuan, 2)} 元（${fmtN(overallRatePct, 2)}%）`}
        />
        <Stat
          k="可用预算余额"
          v={fmtN(totalRemYuan, 2)}
          unit="元"
          tone="green"
          sub={`执行中 ${activeLineCount} 项 · 已锁账 ${lockedLineCount} 项`}
        />
        <Stat
          k="待双签支付 / 追加"
          v={pendingSpendCount + pendingAddCount}
          unit="笔"
          tone="orange"
          sub={`待支付 ${pendingSpendCount} 笔 · 待追加 ${pendingAddCount} 笔`}
        />
        <Stat
          k="年度封账审计单"
          v={locks.length}
          unit="份"
          tone="red"
          sub={`已年度封账 ${lockedYearCount} 份`}
        />
      </div>

      <FilterBar right={<Btn onClick={refresh}>刷新</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
        <Select
          value={fiscalYear}
          onChange={setFiscalYear}
          all="全部年度"
          options={YEAR_OPTIONS}
          style={{ minWidth: 130 }}
        />
      </FilterBar>

      <Tabs items={tabItems} value={tab} onChange={setTab} />

      {tab === 'lines' && (
        <Card
          title="年度预算科目封顶台账"
          sub="同厂站同年度科目编码唯一，封账年度禁止新增科目"
          ext={<Btn kind="pri" onClick={() => openModal('line')}>+ 新建预算科目</Btn>}
        >
          <Table columns={lineCols} rows={lines} loading={linesSt.loading} empty="暂无预算科目台账" />
        </Card>
      )}

      {tab === 'spends' && (
        <Card
          title="预算刚性支付双签"
          sub="异人双签审批并按剩余额度刚性条件原子扣减，杜绝并发超支与负余额"
          ext={<Btn kind="pri" onClick={() => openModal('spend')}>+ 发起支付申请</Btn>}
        >
          <Table columns={spendCols} rows={spends} loading={spendsSt.loading} empty="暂无预算支付申请" />
        </Card>
      )}

      {tab === 'addenda' && (
        <Card
          title="预算追加三重一大双签"
          sub="追加金额超过原预算额度 10% 红线时强制要求填报三重一大决议号，审批通过后原子递增科目封顶与余额"
          ext={<Btn kind="pri" onClick={() => openModal('addendum')}>+ 申请预算追加</Btn>}
        >
          <Table columns={addCols} rows={addenda} loading={addendaSt.loading} empty="暂无预算追加记录" />
        </Card>
      )}

      {tab === 'locks' && (
        <Card
          title="年度封账执行审计"
          sub="存在未审批支付或追加单时硬拦截封账；异人双签封账后整年度所有预算科目原子锁账冻结"
          ext={<Btn kind="pri" onClick={() => openModal('lock')}>+ 发起年度封账</Btn>}
        >
          <Table columns={lockCols} rows={locks} loading={locksSt.loading} empty="暂无年度封账审计单" />
        </Card>
      )}

      {modal === 'line' && (
        <Modal
          title="新建年度预算封顶科目"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitLine}>确认建账</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={lineForm.plantId} onChange={v => setLineForm(s => ({ ...s, plantId: v }))} />
            </Field>
            <Field label="预算年度" req>
              <Input type="number" min="2020" max="2100" step="1" value={lineForm.fiscalYear} onChange={v => setLineForm(s => ({ ...s, fiscalYear: v }))} />
            </Field>
            <Field label="科目编码" req>
              <Input placeholder="例如 BC-2026-CHEM-01" value={lineForm.subjectCode} onChange={v => setLineForm(s => ({ ...s, subjectCode: v }))} />
            </Field>
            <Field label="科目名称" req>
              <Input placeholder="例如 水处理药剂采购费" value={lineForm.subjectName} onChange={v => setLineForm(s => ({ ...s, subjectName: v }))} />
            </Field>
            <Field label="年度封顶额度（元）" req full>
              <Input type="number" min="0.01" step="0.01" placeholder="输入大于 0 的预算控制封顶额" value={lineForm.capYuan} onChange={v => setLineForm(s => ({ ...s, capYuan: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'spend' && (
        <Modal
          title="发起预算刚性支付申请"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitSpend}>提交待双签</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={spendForm.plantId} onChange={v => setSpendForm(s => ({ ...s, plantId: v, lineId: '' }))} />
            </Field>
            <Field label="预算科目" req>
              <Select value={spendForm.lineId} onChange={v => setSpendForm(s => ({ ...s, lineId: v }))} options={activeLineOptions} />
            </Field>
            <Field label="支付申请单号" req>
              <Input placeholder="例如 BC-PAY-2026-001" value={spendForm.spendNo} onChange={v => setSpendForm(s => ({ ...s, spendNo: v }))} />
            </Field>
            <Field label="收款单位" req>
              <Input placeholder="输入收款供应商或施工单位全称" value={spendForm.payeeName} onChange={v => setSpendForm(s => ({ ...s, payeeName: v }))} />
            </Field>
            <Field label="申请支付金额（元）" req full>
              <Input type="number" min="0.01" step="0.01" value={spendForm.amountYuan} onChange={v => setSpendForm(s => ({ ...s, amountYuan: v }))} />
            </Field>
            <Field label="支付事由与合同依据" full>
              <Area rows={3} placeholder="填写对应采购合同、验收进度及经费用途说明" value={spendForm.purpose} onChange={v => setSpendForm(s => ({ ...s, purpose: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'addendum' && (
        <Modal
          title="申请预算额度追加"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitAddendum}>提交追加审批</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={addForm.plantId} onChange={v => setAddForm(s => ({ ...s, plantId: v, lineId: '' }))} />
            </Field>
            <Field label="预算科目" req>
              <Select value={addForm.lineId} onChange={v => setAddForm(s => ({ ...s, lineId: v }))} options={addLineOptions} />
            </Field>
            <Field label="预算追加单号" req>
              <Input placeholder="例如 BC-ADD-2026-001" value={addForm.addNo} onChange={v => setAddForm(s => ({ ...s, addNo: v }))} />
            </Field>
            <Field
              label="追加金额（元）"
              req
              hint={selectedAddLine ? `10% 三重一大红线阈值：${fmtN(addRedlineYuan, 2)} 元` : undefined}
            >
              <Input type="number" min="0.01" step="0.01" value={addForm.addYuan} onChange={v => setAddForm(s => ({ ...s, addYuan: v }))} />
            </Field>
            <Field
              label="三重一大决议号"
              req={overRedline}
              full
              hint={overRedline ? '当前追加金额已超过原预算 10% 红线，必须填写三重一大决议号！' : '追加金额超过原预算 10% 时必填'}
            >
              <Input placeholder="例如 SWJT-SYD-2026-018" value={addForm.meetingResNo} onChange={v => setAddForm(s => ({ ...s, meetingResNo: v }))} />
            </Field>
            <Field label="预算追加事由" req full>
              <Area rows={3} placeholder="详述生产工况变化、应急采购需求及资金测算依据" value={addForm.reason} onChange={v => setAddForm(s => ({ ...s, reason: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'lock' && (
        <Modal
          title="发起年度预算执行封账审计"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="danger" loading={busy} onClick={submitLock}>生成封账审计单</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={lockForm.plantId} onChange={v => setLockForm(s => ({ ...s, plantId: v }))} />
            </Field>
            <Field label="封账年度" req>
              <Input type="number" min="2020" max="2100" step="1" value={lockForm.fiscalYear} onChange={v => setLockForm(s => ({ ...s, fiscalYear: v }))} />
            </Field>
            <Field label="封账审计单号" req full>
              <Input placeholder="例如 BC-LOCK-2026-P01" value={lockForm.lockNo} onChange={v => setLockForm(s => ({ ...s, lockNo: v }))} />
            </Field>
          </div>
        </Modal>
      )}
    </div>
  )
}
