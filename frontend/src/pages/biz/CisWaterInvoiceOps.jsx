import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, toast,
  PlantSelect, FilterBar, Tabs, Card, Table, Stat, Tag, Btn, Modal, Field, Input, Area, Select,
  fmtN, fmtT, thisMonth,
} from './kit'

const ROOT = '/t84-cis-invoice'

const INVOICE_TYPE_OPTIONS = [
  { v: '数电专票', n: '数电专票' },
  { v: '数电普票', n: '数电普票' },
]

const STATUS_TONE = {
  可开票: 'blue',
  已开足: 'green',
  月结锁定: 'gray',
  正常有效: 'green',
  红冲待审: 'orange',
  已红冲: 'red',
  待审核: 'orange',
  已核准红冲: 'green',
  已驳回: 'gray',
  待定稿: 'orange',
  已结账: 'green',
}

const statusTag = v => <Tag c={STATUS_TONE[v] || 'gray'} dot>{v || '未知状态'}</Tag>
const listOf = st => (Array.isArray(st?.data?.list) ? st.data.list : [])

function parseRequiredNum(raw, label) {
  const text = String(raw ?? '').trim()
  if (!text) {
    toast.err(`请填写${label}`)
    return null
  }
  const num = Number(text)
  if (!Number.isFinite(num)) {
    toast.err(`${label}必须为有效数字`)
    return null
  }
  return num
}

const initBillForm = plantId => ({
  plantId,
  billNo: '',
  customerName: '',
  taxNo: '',
  periodMonth: thisMonth(),
  paidYuan: '',
})

const initInvoiceForm = plantId => ({
  plantId,
  billId: '',
  invoiceNo: '',
  invoiceType: '数电专票',
  amountYuan: '',
  issuedAt: '',
})

const initRedForm = plantId => ({
  plantId,
  invoiceId: '',
  redNo: '',
  reason: '',
})

const initCloseForm = (plantId, periodMonth) => ({
  plantId,
  periodMonth: periodMonth || thisMonth(),
})

export default function CisWaterInvoiceOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [periodMonth, setPeriodMonth] = useState('')
  const [tab, setTab] = useState('bills')
  const [modal, setModal] = useState('')
  const [tick, setTick] = useState(0)

  const [billForm, setBillForm] = useState(() => initBillForm(''))
  const [invoiceForm, setInvoiceForm] = useState(() => initInvoiceForm(''))
  const [redForm, setRedForm] = useState(() => initRedForm(''))
  const [closeForm, setCloseForm] = useState(() => initCloseForm('', ''))
  const [run, busy] = useAct()

  const baseParams = useMemo(() => ({ plantId }), [plantId])
  const monthParams = useMemo(() => ({ plantId, periodMonth }), [plantId, periodMonth])

  const billsSt = useLoad(() => biz.get(`${ROOT}/bills`, monthParams), [plantId, periodMonth, tick])
  const invoicesSt = useLoad(() => biz.get(`${ROOT}/invoices`, baseParams), [plantId, tick])
  const redNotesSt = useLoad(() => biz.get(`${ROOT}/red-notes`, baseParams), [plantId, tick])
  const closesSt = useLoad(() => biz.get(`${ROOT}/tax-closes`, monthParams), [plantId, periodMonth, tick])

  const bills = listOf(billsSt)
  const invoices = listOf(invoicesSt)
  const redNotes = listOf(redNotesSt)
  const closes = listOf(closesSt)

  const plantNameMap = useMemo(() => {
    const m = new Map()
    plants.forEach(p => m.set(p.id, p.shortName || p.name || `水厂#${p.id}`))
    return m
  }, [plants])

  const billMap = useMemo(() => new Map(bills.map(b => [b.id, b])), [bills])
  const invoiceMap = useMemo(() => new Map(invoices.map(i => [i.id, i])), [invoices])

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
    if (kind === 'bill') setBillForm(initBillForm(pid))
    if (kind === 'invoice') setInvoiceForm(initInvoiceForm(pid))
    if (kind === 'red') setRedForm(initRedForm(pid))
    if (kind === 'close') setCloseForm(initCloseForm(pid, periodMonth))
    setModal(kind)
  }

  const openBillOptions = useMemo(() => ([
    { v: '', n: '请选择可开票水费账单' },
    ...bills
      .filter(b => b.status === '可开票' && (!invoiceForm.plantId || String(b.plantId) === String(invoiceForm.plantId)))
      .map(b => ({
        v: String(b.id),
        n: `${b.billNo} · ${b.customerName}（${b.periodMonth}，余 ${fmtN(b.remainingYuan, 2)} 元）`,
      })),
  ]), [bills, invoiceForm.plantId])

  const validInvoiceOptions = useMemo(() => ([
    { v: '', n: '请选择正常有效数电发票' },
    ...invoices
      .filter(inv => inv.status === '正常有效' && (!redForm.plantId || String(inv.plantId) === String(redForm.plantId)))
      .map(inv => ({
        v: String(inv.id),
        n: `${inv.invoiceNo} · ${inv.invoiceType}（${fmtN(inv.amountYuan, 2)} 元）`,
      })),
  ]), [invoices, redForm.plantId])

  const stats = useMemo(() => {
    const paidSum = bills.reduce((s, b) => s + (Number(b.paidYuan) || 0), 0)
    const remainingSum = bills.reduce((s, b) => s + (Number(b.remainingYuan) || 0), 0)
    const validInvoiceSum = invoices
      .filter(inv => inv.status === '正常有效')
      .reduce((s, inv) => s + (Number(inv.amountYuan) || 0), 0)
    const pendingRedCount = redNotes.filter(r => r.status === '待审核').length
    const closedMonthCount = closes.filter(c => c.status === '已结账').length
    return { paidSum, remainingSum, validInvoiceSum, pendingRedCount, closedMonthCount }
  }, [bills, invoices, redNotes, closes])

  const tabs = useMemo(() => [
    { k: 'bills', n: '可开票水费账单', c: bills.length },
    { k: 'invoices', n: '水费数电发票', c: invoices.length },
    { k: 'red-notes', n: '红字冲销双签', c: stats.pendingRedCount || redNotes.length },
    { k: 'tax-closes', n: '月度税控结账', c: closes.length },
  ], [bills.length, invoices.length, redNotes.length, closes.length, stats.pendingRedCount])

  const loadErr = [billsSt, invoicesSt, redNotesSt, closesSt].find(x => x.error)

  const billCols = [
    { k: 'billNo', t: '账单编号' },
    { k: 'plantId', t: '归属水厂', r: row => plantNameMap.get(row.plantId) || `水厂#${row.plantId}` },
    { k: 'customerName', t: '客户名称' },
    { k: 'taxNo', t: '纳税人识别号' },
    { k: 'periodMonth', t: '所属账期' },
    { k: 'paidYuan', t: '实收金额(元)', num: true, r: row => fmtN(row.paidYuan, 2) },
    { k: 'invoicedYuan', t: '已开票(元)', num: true, r: row => fmtN(row.invoicedYuan, 2) },
    { k: 'remainingYuan', t: '剩余可开票(元)', num: true, r: row => fmtN(row.remainingYuan, 2) },
    { k: 'creator', t: '登记人', r: row => row.creator || '--' },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
  ]

  const invoiceCols = [
    { k: 'invoiceNo', t: '数电发票号码' },
    { k: 'plantId', t: '归属水厂', r: row => plantNameMap.get(row.plantId) || `水厂#${row.plantId}` },
    {
      k: 'billId',
      t: '关联账单',
      r: row => {
        const b = billMap.get(row.billId)
        return b ? `${b.billNo} · ${b.customerName}` : `账单#${row.billId}`
      },
    },
    { k: 'invoiceType', t: '发票类型', r: row => <Tag c={row.invoiceType === '数电专票' ? 'purple' : 'blue'}>{row.invoiceType}</Tag> },
    { k: 'amountYuan', t: '开票金额(元)', num: true, r: row => fmtN(row.amountYuan, 2) },
    { k: 'issuer', t: '开票人', r: row => row.issuer || '--' },
    { k: 'issuedAt', t: '开票时间', r: row => fmtT(row.issuedAt) },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
  ]

  const redCols = [
    { k: 'redNo', t: '红冲单号' },
    { k: 'plantId', t: '归属水厂', r: row => plantNameMap.get(row.plantId) || `水厂#${row.plantId}` },
    {
      k: 'invoiceId',
      t: '原发票号码',
      r: row => invoiceMap.get(row.invoiceId)?.invoiceNo || `发票#${row.invoiceId}`,
    },
    {
      k: 'billId',
      t: '关联账单',
      r: row => billMap.get(row.billId)?.billNo || `账单#${row.billId}`,
    },
    { k: 'amountYuan', t: '红冲金额(元)', num: true, r: row => fmtN(row.amountYuan, 2) },
    { k: 'reason', t: '红冲事由', r: row => row.reason || '--' },
    { k: 'creator', t: '申请人', r: row => row.creator || '--' },
    { k: 'approver', t: '双签复核人', r: row => row.approver || '--' },
    { k: 'approvedAt', t: '审批时间', r: row => fmtT(row.approvedAt) },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
    {
      k: 'op',
      t: '操作',
      r: row => row.status === '待审核' && (
        <div style={{ display: 'flex', gap: 6 }}>
          <Btn
            sm
            kind="ok"
            loading={busy}
            onClick={() => execAction(() => biz.put(`${ROOT}/red-notes/${row.id}/approve`, {}), '红字冲销已三方双签核准并回补账单额度')}
          >
            核准红冲
          </Btn>
          <Btn
            sm
            kind="danger"
            loading={busy}
            onClick={() => execAction(() => biz.put(`${ROOT}/red-notes/${row.id}/reject`, {}), '红字冲销已异人驳回，原发票已恢复正常有效')}
          >
            驳回
          </Btn>
        </div>
      ),
    },
  ]

  const closeCols = [
    { k: 'plantId', t: '归属水厂', r: row => plantNameMap.get(row.plantId) || `水厂#${row.plantId}` },
    { k: 'periodMonth', t: '税控月份' },
    { k: 'totalIssuedYuan', t: '当月蓝字开票(元)', num: true, r: row => fmtN(row.totalIssuedYuan, 2) },
    { k: 'totalRedYuan', t: '当月已红冲(元)', num: true, r: row => fmtN(row.totalRedYuan, 2) },
    {
      k: 'openRedCount',
      t: '待审红冲(笔)',
      num: true,
      r: row => (Number(row.openRedCount) > 0
        ? <Tag c="red">{row.openRedCount}</Tag>
        : <Tag c="green">0</Tag>),
    },
    { k: 'creator', t: '制单人', r: row => row.creator || '--' },
    { k: 'approver', t: '结账复核人', r: row => row.approver || '--' },
    { k: 'closedAt', t: '结账时间', r: row => fmtT(row.closedAt) },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
    {
      k: 'op',
      t: '操作',
      r: row => row.status === '待定稿' && (
        <Btn
          sm
          kind="pri"
          loading={busy}
          onClick={() => execAction(() => biz.put(`${ROOT}/tax-closes/${row.id}/close`, {}), '月度税控已双签结账，当月水费账单已锁定')}
        >
          双签结账
        </Btn>
      ),
    },
  ]

  const submitBill = () => {
    const pid = parseRequiredNum(billForm.plantId, '归属水厂')
    if (pid == null || pid <= 0) return
    const paidYuan = parseRequiredNum(billForm.paidYuan, '实收可开票金额')
    if (paidYuan == null) return
    if (paidYuan <= 0) {
      toast.err('实收可开票金额必须大于 0')
      return
    }
    execAction(
      () => biz.post(`${ROOT}/bills`, {
        plantId: pid,
        billNo: billForm.billNo.trim(),
        customerName: billForm.customerName.trim(),
        taxNo: billForm.taxNo.trim(),
        periodMonth: billForm.periodMonth.trim(),
        paidYuan,
      }),
      '已实收可开票水费账单登记成功',
      true,
    )
  }

  const submitInvoice = () => {
    const pid = parseRequiredNum(invoiceForm.plantId, '归属水厂')
    if (pid == null || pid <= 0) return
    const billId = parseRequiredNum(invoiceForm.billId, '关联水费账单')
    if (billId == null || billId <= 0) return
    const amountYuan = parseRequiredNum(invoiceForm.amountYuan, '开票金额')
    if (amountYuan == null) return
    if (amountYuan <= 0) {
      toast.err('开票金额必须大于 0')
      return
    }
    const payload = {
      plantId: pid,
      billId,
      invoiceNo: invoiceForm.invoiceNo.trim(),
      invoiceType: invoiceForm.invoiceType,
      amountYuan,
    }
    const rawIssuedAt = String(invoiceForm.issuedAt || '').trim()
    if (rawIssuedAt) {
      const dt = new Date(rawIssuedAt)
      if (Number.isNaN(dt.getTime())) {
        toast.err('开票时间格式无效')
        return
      }
      payload.issuedAt = dt.toISOString()
    }
    execAction(
      () => biz.post(`${ROOT}/invoices`, payload),
      '水费数电发票开具成功',
      true,
    )
  }

  const submitRedNote = () => {
    const pid = parseRequiredNum(redForm.plantId, '归属水厂')
    if (pid == null || pid <= 0) return
    const invoiceId = parseRequiredNum(redForm.invoiceId, '关联原发票')
    if (invoiceId == null || invoiceId <= 0) return
    execAction(
      () => biz.post(`${ROOT}/red-notes`, {
        plantId: pid,
        invoiceId,
        redNo: redForm.redNo.trim(),
        reason: redForm.reason.trim(),
      }),
      '红字冲销申请已提交，原发票已置为红冲待审',
      true,
    )
  }

  const submitTaxClose = () => {
    const pid = parseRequiredNum(closeForm.plantId, '归属水厂')
    if (pid == null || pid <= 0) return
    execAction(
      () => biz.post(`${ROOT}/tax-closes`, {
        plantId: pid,
        periodMonth: closeForm.periodMonth.trim(),
      }),
      '月度税控结账草稿已生成/刷新',
      true,
    )
  }

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">水费数电专票防超开与税控月结</h2>
          <p className="biz-muted">实收水费账单可开票额度原子扣减、红字冲销三方异人双签回补、月度税控结账强锁闭环</p>
        </div>
      </div>

      {loadErr && <div className="biz-alert biz-err">加载失败：{loadErr.error}</div>}

      <div className="biz-stats" style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 12, marginBottom: 14 }}>
        <Stat k="实收可开票总额" v={fmtN(stats.paidSum, 2)} unit="元" tone="blue" sub={`账单 ${bills.length} 笔`} />
        <Stat k="剩余可开票额度" v={fmtN(stats.remainingSum, 2)} unit="元" tone="aqua" />
        <Stat k="正常有效开票额" v={fmtN(stats.validInvoiceSum, 2)} unit="元" tone="green" sub={`发票 ${invoices.length} 张`} />
        <Stat k="待审红冲单" v={stats.pendingRedCount} unit="笔" tone="orange" sub={`已结账月份 ${stats.closedMonthCount} 期`} />
      </div>

      <FilterBar right={<Btn sm onClick={refresh}>刷新</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
        <Input
          style={{ width: 150 }}
          placeholder="账期月份 YYYY-MM"
          value={periodMonth}
          onChange={setPeriodMonth}
        />
        {periodMonth && <Btn sm onClick={() => setPeriodMonth('')}>清除月份</Btn>}
      </FilterBar>

      <Tabs items={tabs} value={tab} onChange={setTab} />

      {tab === 'bills' && (
        <Card
          title="已实收可开票水费账单台账"
          sub="开票时在数据库事务内锁定账单并原子扣减剩余额度，额度归零自动置为已开足"
          ext={<Btn sm kind="pri" onClick={() => openModal('bill')}>+ 登记可开票账单</Btn>}
        >
          <Table columns={billCols} rows={bills} loading={billsSt.loading} empty="暂无可开票水费账单" />
        </Card>
      )}

      {tab === 'invoices' && (
        <Card
          title="水费数电发票台账"
          sub="严格校验剩余可开票额度与当月税控结账锁，严禁超额开票及结账后补开"
          ext={<Btn sm kind="pri" onClick={() => openModal('invoice')}>+ 开具数电发票</Btn>}
        >
          <Table columns={invoiceCols} rows={invoices} loading={invoicesSt.loading} empty="暂无水费数电发票记录" />
        </Card>
      )}

      {tab === 'red-notes' && (
        <Card
          title="红字冲销申请与三方异人双签"
          sub="核准红冲须审批人同时不同于红冲申请人与原开票人；核准后原子回补账单可开票额度，驳回后恢复原发票有效"
          ext={<Btn sm kind="pri" onClick={() => openModal('red')}>+ 发起红字冲销</Btn>}
        >
          <Table columns={redCols} rows={redNotes} loading={redNotesSt.loading} empty="暂无红字冲销申请单" />
        </Card>
      )}

      {tab === 'tax-closes' && (
        <Card
          title="月度税控结账锁"
          sub="刷新草稿仅更新聚合指标且保留原制单人；当月存在待审核红冲单时禁止结账定稿，定稿后自动锁定当月全部账单"
          ext={<Btn sm kind="pri" onClick={() => openModal('close')}>+ 生成/刷新月结草稿</Btn>}
        >
          <Table columns={closeCols} rows={closes} loading={closesSt.loading} empty="暂无月度税控结账记录" />
        </Card>
      )}

      {modal === 'bill' && (
        <Modal
          title="登记已实收可开票水费账单"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitBill}>确认登记</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属水厂" req>
              <PlantSelect plants={plants} all="请选择归属水厂" value={billForm.plantId} onChange={v => setBillForm(s => ({ ...s, plantId: v }))} />
            </Field>
            <Field label="账单编号" req>
              <Input placeholder="例如 CI-BILL-202612-01" value={billForm.billNo} onChange={v => setBillForm(s => ({ ...s, billNo: v }))} />
            </Field>
            <Field label="客户名称" req>
              <Input placeholder="开票购方单位或个人全称" value={billForm.customerName} onChange={v => setBillForm(s => ({ ...s, customerName: v }))} />
            </Field>
            <Field label="纳税人识别号" req>
              <Input placeholder="统一社会信用代码或税号" value={billForm.taxNo} onChange={v => setBillForm(s => ({ ...s, taxNo: v }))} />
            </Field>
            <Field label="所属账期" req hint="格式 YYYY-MM">
              <Input placeholder="2026-12" value={billForm.periodMonth} onChange={v => setBillForm(s => ({ ...s, periodMonth: v }))} />
            </Field>
            <Field label="实收可开票金额（元）" req>
              <Input type="number" min="0.01" step="0.01" placeholder="输入已实收水费金额" value={billForm.paidYuan} onChange={v => setBillForm(s => ({ ...s, paidYuan: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'invoice' && (
        <Modal
          title="开具水费数电发票"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitInvoice}>确认开票</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属水厂" req>
              <PlantSelect plants={plants} all="请选择归属水厂" value={invoiceForm.plantId} onChange={v => setInvoiceForm(s => ({ ...s, plantId: v, billId: '' }))} />
            </Field>
            <Field label="关联可开票账单" req>
              <Select value={invoiceForm.billId} onChange={v => setInvoiceForm(s => ({ ...s, billId: v }))} options={openBillOptions} />
            </Field>
            <Field label="数电发票号码" req>
              <Input placeholder="例如 CI-INV-202612-01" value={invoiceForm.invoiceNo} onChange={v => setInvoiceForm(s => ({ ...s, invoiceNo: v }))} />
            </Field>
            <Field label="发票类型" req>
              <Select value={invoiceForm.invoiceType} onChange={v => setInvoiceForm(s => ({ ...s, invoiceType: v }))} options={INVOICE_TYPE_OPTIONS} />
            </Field>
            <Field label="开票金额（元）" req>
              <Input type="number" min="0.01" step="0.01" placeholder="不得超过账单剩余可开票额度" value={invoiceForm.amountYuan} onChange={v => setInvoiceForm(s => ({ ...s, amountYuan: v }))} />
            </Field>
            <Field label="开票时间（可选）" hint="留空默认当前时间，不得晚于当前时间">
              <Input type="datetime-local" value={invoiceForm.issuedAt} onChange={v => setInvoiceForm(s => ({ ...s, issuedAt: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'red' && (
        <Modal
          title="发起红字冲销申请"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitRedNote}>提交待审核</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属水厂" req>
              <PlantSelect plants={plants} all="请选择归属水厂" value={redForm.plantId} onChange={v => setRedForm(s => ({ ...s, plantId: v, invoiceId: '' }))} />
            </Field>
            <Field label="原正常有效发票" req>
              <Select value={redForm.invoiceId} onChange={v => setRedForm(s => ({ ...s, invoiceId: v }))} options={validInvoiceOptions} />
            </Field>
            <Field label="红冲单号" req full>
              <Input placeholder="例如 CI-RED-202612-01" value={redForm.redNo} onChange={v => setRedForm(s => ({ ...s, redNo: v }))} />
            </Field>
            <Field label="红字冲销原因" req full>
              <Area rows={3} placeholder="说明换开专票、抬头更正或开票有误等红冲事由" value={redForm.reason} onChange={v => setRedForm(s => ({ ...s, reason: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'close' && (
        <Modal
          title="生成或刷新月度税控结账草稿"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitTaxClose}>生成/刷新草稿</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属水厂" req>
              <PlantSelect plants={plants} all="请选择归属水厂" value={closeForm.plantId} onChange={v => setCloseForm(s => ({ ...s, plantId: v }))} />
            </Field>
            <Field label="税控月份" req hint="若当月草稿已存在，仅刷新汇总指标并保留原制单人">
              <Input placeholder="2026-12" value={closeForm.periodMonth} onChange={v => setCloseForm(s => ({ ...s, periodMonth: v }))} />
            </Field>
          </div>
        </Modal>
      )}
    </div>
  )
}
