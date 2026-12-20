// T48-02：营销营业 CIS 深度闭环 — 阶梯水价方案、水费账单核算收缴与欠费停复水审批
import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, BizIcon, Card, Stat, Tag, Btn, Tabs, Table, Pager,
  Modal, Field, Input, Area, Select, PlantSelect, Search, FilterBar, Check, Steps,
  BizChart, fmtN, fmtT, today, thisMonth,
} from './kit'
import { exportCsv } from './ReportMonthly'

const NUM_STYLE = { fontVariantNumeric: 'tabular-nums' }
const PAGE_SIZE = 20

const CAT_OPTIONS = [
  { v: 'resident', n: '居民生活' },
  { v: 'non_resident', n: '非居民工商业' },
  { v: 'special', n: '特种行业' },
  { v: 'public_welfare', n: '学校公益' },
]
const CAT_NAME = Object.fromEntries(CAT_OPTIONS.map(x => [x.v, x.n]))
const CAT_COLOR = {
  resident: 'blue',
  non_resident: 'purple',
  special: 'orange',
  public_welfare: 'green',
}

const BILL_STATUS = {
  unpaid: ['blue', '待收缴'],
  partial: ['orange', '部分收缴'],
  paid: ['green', '已结清'],
  overdue: ['red', '逾期欠费'],
}

const SHUTOFF_STATUS = {
  reminded: ['orange', '已催告待审'],
  approved: ['blue', '已批待停水'],
  shutoff: ['red', '已停水待复'],
  restored: ['green', '已核验复水'],
  cancelled: ['gray', '已取消'],
}

const SHUTOFF_STEPS = [
  { k: 'reminded', n: '催告登记' },
  { k: 'approved', n: '双人审批' },
  { k: 'shutoff', n: '派单停水' },
  { k: 'restored', n: '核验复水' },
]

const PAY_CHANNELS = ['微信', '支付宝', '银行托收', '对公转账', '柜面']
const NOTICE_CHANNELS = ['短信+纸质催告单', 'EMS 函告', '电话告知+纸质催告单']

function sortFocusTop(list, focusId) {
  if (!focusId || !Array.isArray(list) || !list.length) return list || []
  const hit = list.filter(x => Number(x?.id) === focusId)
  if (!hit.length) return list
  return [...hit, ...list.filter(x => Number(x?.id) !== focusId)]
}

function FocusBadge({ id, focusId }) {
  return focusId > 0 && Number(id) === focusId ? <Tag c="blue" dot>当前定位</Tag> : null
}

function fmtMoney(v) {
  if (v == null || v === '' || Number.isNaN(Number(v))) return '--'
  return `¥${fmtN(v, 2)}`
}

function fmtCount(v) {
  if (v == null || v === '' || Number.isNaN(Number(v))) return '--'
  return String(v)
}

function fmtDateTime(v) {
  if (!v || /^0001-/.test(String(v))) return '--'
  return fmtT(v)
}

function stepIdxOf(status) {
  const idx = SHUTOFF_STEPS.findIndex(x => x.k === status)
  return idx >= 0 ? idx : 0
}

export default function CisBillingOps() {
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('public.appeal.handle') || can('public.appeal.visit') || can('finance.edit')
  const canApprove = can('finance.approve') || can('public.appeal.visit') || can('public.appeal.handle')
  const [qs, setQs] = useQS()
  const rawTab = qs('tab')
  const tab = rawTab === 'tariffs' ? 'tariffs' : rawTab === 'shutoffs' ? 'shutoffs' : 'bills'
  const focusId = Number(qs('id')) || null
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const ov = useLoad(() => biz.get('/t48-cis/overview', { plantId }), [plantId])
  const d = ov.data
  const billing = d?.billing
  const shutoff = d?.shutoff

  const rateVal = billing?.collectionRatePct == null ? '--' : fmtN(billing.collectionRatePct, 1)

  const structOption = useMemo(() => {
    const byCat = billing?.byCategory
    if (!byCat) return null
    const keys = ['resident', 'non_resident', 'special', 'public_welfare']
    return {
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      legend: { top: 0, right: 8 },
      grid: { left: 56, right: 20, top: 36, bottom: 28 },
      xAxis: { type: 'category', data: keys.map(k => CAT_NAME[k]) },
      yAxis: { type: 'value', name: '元' },
      series: [
        { name: '应收金额', type: 'bar', barMaxWidth: 26, itemStyle: { color: '#1677ff', borderRadius: [4, 4, 0, 0] }, data: keys.map(k => byCat[k]?.receivable ?? null) },
        { name: '实收金额', type: 'bar', barMaxWidth: 26, itemStyle: { color: '#10b981', borderRadius: [4, 4, 0, 0] }, data: keys.map(k => byCat[k]?.paid ?? null) },
        { name: '待收欠费', type: 'bar', barMaxWidth: 26, itemStyle: { color: '#f59e0b', borderRadius: [4, 4, 0, 0] }, data: keys.map(k => byCat[k]?.unpaid ?? null) },
      ],
    }
  }, [billing])

  const shareOption = useMemo(() => {
    const byCat = billing?.byCategory
    if (!byCat) return null
    const items = ['resident', 'non_resident', 'special', 'public_welfare']
      .map(k => ({ name: CAT_NAME[k], value: byCat[k]?.receivable ?? null }))
      .filter(x => x.value != null && x.value > 0)
    if (!items.length) return null
    return {
      tooltip: { trigger: 'item', formatter: '{b}：¥{c}（{d}%）' },
      legend: { bottom: 0, icon: 'roundRect', itemWidth: 10, itemHeight: 10 },
      series: [{
        type: 'pie',
        radius: ['42%', '68%'],
        center: ['50%', '44%'],
        label: { formatter: '{b}\n{d}%', fontSize: 12 },
        data: items,
      }],
    }
  }, [billing])

  return <>
    <div className="biz-page-hd">
      <div>
        <h2 className="biz-page-t">营销营业 CIS：阶梯水费核算与欠费停复水闭环</h2>
        <div className="biz-page-s">居民三阶梯（1:1.5:3 仅基本水价累进）· 代征污水处理费与水资源税按总水量统一征收 · 居民逾期满 60 天且双人审批停水红线</div>
      </div>
      <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
    </div>

    {focusId > 0 && (
      <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, marginBottom: 12, background: '#eff6ff', borderColor: '#bfdbfe', color: '#1e3a8a' }}>
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          <BizIcon n="pin" s={15} c="#1677ff" />
          当前定位单据 <b>#{focusId}</b>
        </span>
        <Btn sm icon="x" onClick={() => setQs({ id: '' })}>清除定位</Btn>
      </div>
    )}

    <div className="biz-stats" style={{ marginBottom: 14 }}>
      <Stat
        k="应收水费总额"
        v={billing?.totalReceivable == null ? '--' : fmtN(billing.totalReceivable, 2)}
        unit={billing?.totalReceivable == null ? '' : '元'}
        icon="money"
        tone="blue"
        sub={billing ? `账单总数 ${fmtCount(billing.totalBills)} 笔 / 已结清 ${fmtCount(billing.paidBills)} 笔` : '加载中'}
        onClick={() => setQs({ tab: 'bills' })}
      />
      <Stat
        k="当期水费实收率"
        v={rateVal}
        unit={rateVal === '--' ? '' : '%'}
        icon="trendUp"
        tone="green"
        sub={billing ? `累计实收 ${fmtMoney(billing.totalPaid)}` : '加载中'}
        onClick={() => setQs({ tab: 'bills' })}
      />
      <Stat
        k="逾期欠费总额"
        v={billing?.totalOverdue == null ? '--' : fmtN(billing.totalOverdue, 2)}
        unit={billing?.totalOverdue == null ? '' : '元'}
        icon="alert"
        tone="red"
        sub={billing ? `逾期账单 ${fmtCount(billing.overdueBills)} 笔` : '加载中'}
        onClick={() => setQs({ tab: 'bills' })}
      />
      <Stat
        k="在办停复水审批单"
        v={shutoff?.inFlight ?? '--'}
        unit="单"
        icon="shield"
        tone="orange"
        sub={shutoff ? `待审 ${fmtCount(shutoff.reminded)} / 待停 ${fmtCount(shutoff.approved)} / 已停 ${fmtCount(shutoff.shutoff)}` : '加载中'}
        onClick={() => setQs({ tab: 'shutoffs' })}
      />
    </div>

    <div className="biz-grid2" style={{ marginBottom: 14 }}>
      <Card title="水费应收实收结构（按用水性质）" icon="chart" sub="元">
        <BizChart option={structOption} height={240} />
      </Card>
      <Card title="应收账单用水性质占比" icon="drop" sub="居民 / 非居民 / 特种 / 公益">
        <BizChart option={shareOption} height={240} />
      </Card>
    </div>

    <Tabs
      value={tab}
      onChange={k => setQs({ tab: k })}
      items={[
        { k: 'bills', n: '水费账单与缴费核销', icon: 'file', c: billing?.overdueBills || null },
        { k: 'tariffs', n: '阶梯水价与代征方案', icon: 'sliders' },
        { k: 'shutoffs', n: '欠费催缴与停复水闭环', icon: 'lock', c: shutoff?.inFlight || null },
      ]}
    />

    {tab === 'bills' && <BillsTab plants={plants} plantId={plantId} canEdit={canEdit} focusId={focusId} onChanged={ov.reload} />}
    {tab === 'tariffs' && <TariffsTab canEdit={canEdit} />}
    {tab === 'shutoffs' && <ShutoffsTab plants={plants} plantId={plantId} canEdit={canEdit} canApprove={canApprove} focusId={focusId} onChanged={ov.reload} />}
  </>
}

function BillsTab({ plants, plantId, canEdit, focusId, onChanged }) {
  const [page, setPage] = useState(1)
  const [status, setStatus] = useState('')
  const [cat, setCat] = useState('')
  const [q, setQ] = useState('')
  const [showCalc, setShowCalc] = useState(false)
  const [payRow, setPayRow] = useState(null)

  const st = useLoad(() => biz.get('/t48-cis/bills', { plantId, status, userCategory: cat, q, page, size: PAGE_SIZE }), [plantId, status, cat, q, page])
  const rows = useMemo(() => sortFocusTop(st.data?.list, focusId), [st.data?.list, focusId])

  const doExport = () => {
    exportCsv(
      `水费账单与收缴台账_${today()}.csv`,
      ['账单编号', '片区', '户号', '客户名称', '用水性质', '水价方案', '账期', '水量(m³)', '一/二/三阶水量', '基本水费(元)', '污水费(元)', '水资源税(元)', '违约金(元)', '应收合计(元)', '实收(元)', '未收(元)', '逾期天数', '状态', '发票号'],
      rows.map(r => [
        r.billCode, r.plantName, r.accountNo, r.customerName, CAT_NAME[r.userCategory] || r.userCategory,
        r.planCode, r.period, r.usageM3, `${r.tier1M3}/${r.tier2M3}/${r.tier3M3}`,
        r.baseWaterFee, r.sewageFee, r.resourceFee, r.lateFee, r.totalAmount,
        r.paidAmount, r.unpaidAmount, r.overdueDays, (BILL_STATUS[r.status] || ['', r.status])[1], r.invoiceNo,
      ])
    )
  }

  const columns = [
    {
      k: 'billCode', t: '账单编号 / 账期', w: 175,
      r: r => <div>
        <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
          <span style={{ ...NUM_STYLE, fontWeight: 600 }}>{r.billCode}</span>
          <FocusBadge id={r.id} focusId={focusId} />
        </div>
        <div className="biz-muted" style={{ fontSize: 12 }}>{r.period} · {r.plantName || '--'}</div>
      </div>,
    },
    {
      k: 'customerName', t: '客户 / 户号 / 性质', w: 220,
      r: r => <div>
        <div style={{ fontWeight: 500 }}>{r.customerName}</div>
        <div style={{ display: 'flex', alignItems: 'center', gap: 6, marginTop: 2 }}>
          <span className="biz-muted" style={{ fontSize: 12, ...NUM_STYLE }}>{r.accountNo}</span>
          <Tag c={CAT_COLOR[r.userCategory] || 'gray'}>{CAT_NAME[r.userCategory] || r.userCategory}</Tag>
        </div>
      </div>,
    },
    {
      k: 'usageM3', t: '阶梯水量拆解 (m³)', num: true, w: 155,
      r: r => <div style={NUM_STYLE}>
        <div><b>{fmtN(r.usageM3, 1)}</b></div>
        <div className="biz-muted" style={{ fontSize: 11 }}>一:{fmtN(r.tier1M3, 1)} 二:{fmtN(r.tier2M3, 1)} 三:{fmtN(r.tier3M3, 1)}</div>
      </div>,
    },
    {
      k: 'fees', t: '基本 / 污水 / 资源税', num: true, w: 170,
      r: r => <div style={{ ...NUM_STYLE, fontSize: 12 }}>
        <div>{fmtMoney(r.baseWaterFee)}</div>
        <div className="biz-muted">{fmtMoney(r.sewageFee)} / {fmtMoney(r.resourceFee)}</div>
      </div>,
    },
    {
      k: 'totalAmount', t: '应收 / 未收余额', num: true, w: 145,
      r: r => <div style={NUM_STYLE}>
        <div><b>{fmtMoney(r.totalAmount)}</b></div>
        <div style={{ fontSize: 12, color: r.unpaidAmount > 0.01 ? '#dc2626' : '#059669' }}>未收 {fmtMoney(r.unpaidAmount)}</div>
      </div>,
    },
    {
      k: 'status', t: '状态 / 逾期', w: 125,
      r: r => {
        const s = BILL_STATUS[r.status] || ['gray', r.status]
        return <div>
          <Tag c={s[0]} dot>{s[1]}</Tag>
          {r.overdueDays > 0 && <div style={{ fontSize: 11, color: '#dc2626', marginTop: 2 }}>逾期 {r.overdueDays} 天</div>}
          {r.invoiceNo && <div className="biz-muted" style={{ fontSize: 11, marginTop: 2, ...NUM_STYLE }}>{r.invoiceNo}</div>}
        </div>
      },
    },
    {
      k: 'op', t: '操作', w: 100, fixed: 'right',
      r: r => canEdit && r.status !== 'paid' && r.unpaidAmount > 0.01
        ? <Btn sm kind="pri" onClick={() => setPayRow(r)}>缴费核销</Btn>
        : <span className="biz-muted" style={{ fontSize: 12 }}>{r.payChannel || '--'}</span>,
    },
  ]

  return <>
    <Card flush>
      <FilterBar right={<>
        <Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>
        <Btn sm icon="file" onClick={doExport}>导出 CSV</Btn>
        {canEdit && <Btn sm kind="pri" icon="plus" onClick={() => setShowCalc(true)}>新建核算账单</Btn>}
      </>}>
        <Select value={status} onChange={v => { setStatus(v); setPage(1) }} all="全部状态"
          options={Object.entries(BILL_STATUS).map(([v, x]) => ({ v, n: x[1] }))} />
        <Select value={cat} onChange={v => { setCat(v); setPage(1) }} all="全部用水性质" options={CAT_OPTIONS} />
        <Search value={q} onChange={v => { setQ(v); setPage(1) }} placeholder="账单号 / 户号 / 户名" />
      </FilterBar>
      <Table columns={columns} rows={rows} loading={st.loading} empty="暂无水费账单记录" />
      <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />
    </Card>

    {showCalc && <BillCalcModal plants={plants} defaultPlantId={plantId} onClose={() => setShowCalc(false)} onDone={() => { setShowCalc(false); st.reload(); onChanged() }} />}
    {payRow && <BillPayModal row={payRow} onClose={() => setPayRow(null)} onDone={() => { setPayRow(null); st.reload(); onChanged() }} />}
  </>
}

function BillCalcModal({ plants, defaultPlantId, onClose, onDone }) {
  const tarSt = useLoad(() => biz.get('/t48-cis/tariffs', { status: 'active' }), [])
  const tariffs = tarSt.data?.list || []
  const [f, setF] = useState({
    plantId: defaultPlantId || (plants[0] ? String(plants[0].id) : ''),
    accountNo: '',
    customerName: '',
    planCode: 'TP-SZ-2026-RES',
    meterNo: '',
    period: thisMonth(),
    prevReading: '',
    currReading: '',
    lateFee: '',
    overdueDays: '',
  })
  const [preview, setPreview] = useState(null)
  const [run, busy] = useAct()

  const set = (k, v) => setF(x => ({ ...x, [k]: v }))

  const doPreview = () => {
    const prev = Number(f.prevReading)
    const curr = Number(f.currReading)
    if (f.prevReading === '' || f.currReading === '' || !Number.isFinite(prev) || !Number.isFinite(curr)) {
      return window.alert('请填写有效的上期起度与本期止度')
    }
    run(() => biz.post('/t48-cis/bills/calculate', {
      planCode: f.planCode,
      prevReading: prev,
      currReading: curr,
      lateFee: f.lateFee === '' ? 0 : Number(f.lateFee),
      dryRun: true,
    })).then(res => { if (res) setPreview(res.calculation) })
  }

  const submit = () => {
    run(() => biz.post('/t48-cis/bills/calculate', {
      plantId: Number(f.plantId),
      accountNo: f.accountNo.trim(),
      customerName: f.customerName.trim(),
      planCode: f.planCode,
      meterNo: f.meterNo.trim(),
      period: f.period,
      prevReading: Number(f.prevReading),
      currReading: Number(f.currReading),
      lateFee: f.lateFee === '' ? 0 : Number(f.lateFee),
      overdueDays: f.overdueDays === '' ? 0 : Number(f.overdueDays),
      dryRun: false,
    }), '水费账单已核算生成').then(res => { if (res) onDone() })
  }

  return <Modal title="新建水费核算账单（支持实时阶梯试算）" onClose={onClose} width={640} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn icon="activity" loading={busy} onClick={doPreview}>实时阶梯试算</Btn>
    <Btn kind="pri" loading={busy} onClick={submit}>生成正式账单</Btn>
  </>}>
    <div className="biz-grid2">
      <Field label="营业片区 / 厂站" req><PlantSelect plants={plants} all={false} value={f.plantId} onChange={v => set('plantId', v)} /></Field>
      <Field label="水价方案" req>
        <Select value={f.planCode} onChange={v => { set('planCode', v); setPreview(null) }}
          options={tariffs.map(t => ({ v: t.planCode, n: `${t.planCode} · ${CAT_NAME[t.userCategory] || t.userCategory}` }))} />
      </Field>
      <Field label="供水户号" req><Input value={f.accountNo} onChange={v => set('accountNo', v)} placeholder="如 KH-GS-100238" /></Field>
      <Field label="客户名称" req><Input value={f.customerName} onChange={v => set('customerName', v)} placeholder="真实户名或单位名称" /></Field>
      <Field label="计费账期" req><Input type="month" value={f.period} onChange={v => set('period', v)} /></Field>
      <Field label="绑定水表号"><Input value={f.meterNo} onChange={v => set('meterNo', v)} placeholder="如 WM-DN20-20240511" /></Field>
      <Field label="上期表底起度 (m³)" req><Input type="number" value={f.prevReading} onChange={v => set('prevReading', v)} /></Field>
      <Field label="本期抄见止度 (m³)" req><Input type="number" value={f.currReading} onChange={v => set('currReading', v)} /></Field>
      <Field label="违约金 (元)"><Input type="number" value={f.lateFee} onChange={v => set('lateFee', v)} placeholder="选填" /></Field>
      <Field label="逾期天数"><Input type="number" value={f.overdueDays} onChange={v => set('overdueDays', v)} placeholder="新出账填 0" /></Field>
    </div>
    {preview && (
      <div className="biz-alert" style={{ marginTop: 12, background: '#f0f9ff', borderColor: '#bae6fd', color: '#0c4a6e' }}>
        <div style={{ fontWeight: 600, marginBottom: 6 }}>试算拆分结果（总水量 {fmtN(preview.usageM3, 2)} m³）：</div>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 8, fontSize: 13, ...NUM_STYLE }}>
          <span>一阶：{fmtN(preview.tier1M3, 2)} m³</span>
          <span>二阶：{fmtN(preview.tier2M3, 2)} m³</span>
          <span>三阶：{fmtN(preview.tier3M3, 2)} m³</span>
          <span>基本水费：{fmtMoney(preview.baseWaterFee)}</span>
          <span>代征污水费：{fmtMoney(preview.sewageFee)}</span>
          <span>水资源税：{fmtMoney(preview.resourceFee)}</span>
        </div>
        <div style={{ marginTop: 8, fontWeight: 700, fontSize: 15, ...NUM_STYLE }}>
          应收合计：{fmtMoney(preview.totalAmount)}（违约金 {fmtMoney(preview.lateFee)}）
        </div>
      </div>
    )}
  </Modal>
}

function BillPayModal({ row, onClose, onDone }) {
  const [amount, setAmount] = useState(String(row.unpaidAmount))
  const [channel, setChannel] = useState('微信')
  const [invoiceNo, setInvoiceNo] = useState('')
  const [run, busy] = useAct()

  const submit = () => {
    run(() => biz.post(`/t48-cis/bills/${row.id}/pay`, {
      amount: Number(amount),
      payChannel: channel,
      invoiceNo: invoiceNo.trim(),
    }), '缴费核销成功').then(res => { if (res) onDone() })
  }

  return <Modal title={`水费缴费核销 · ${row.billCode}`} onClose={onClose} width={480} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={submit}>确认核销收款</Btn>
  </>}>
    <div style={{ marginBottom: 12, fontSize: 13, lineHeight: 1.7 }}>
      <div>客户：<b>{row.customerName}</b>（{row.accountNo}）</div>
      <div style={NUM_STYLE}>应收总额：{fmtMoney(row.totalAmount)} · 已收：{fmtMoney(row.paidAmount)} · <span style={{ color: '#dc2626', fontWeight: 600 }}>未收余额：{fmtMoney(row.unpaidAmount)}</span></div>
    </div>
    <Field label="本次缴费金额 (元)" req><Input type="number" value={amount} onChange={setAmount} /></Field>
    <Field label="缴费渠道" req><Select value={channel} onChange={setChannel} options={PAY_CHANNELS} /></Field>
    <Field label="电子发票号（全额结清留空自动生成）"><Input value={invoiceNo} onChange={setInvoiceNo} placeholder="如 FP-SZ-202612-8099" /></Field>
  </Modal>
}

function TariffsTab({ canEdit }) {
  const st = useLoad(() => biz.get('/t48-cis/tariffs'), [])
  const [showAdd, setShowAdd] = useState(false)
  const rows = st.data?.list || []

  const columns = [
    { k: 'planCode', t: '方案编码 / 名称', w: 260, r: r => <div><div style={{ fontWeight: 600, ...NUM_STYLE }}>{r.planCode}</div><div className="biz-muted" style={{ fontSize: 12 }}>{r.planName}</div></div> },
    { k: 'userCategory', t: '用水性质', w: 115, r: r => <Tag c={CAT_COLOR[r.userCategory] || 'gray'}>{CAT_NAME[r.userCategory] || r.userCategory}</Tag> },
    {
      k: 'limits', t: '阶梯分档上限', w: 145,
      r: r => r.userCategory === 'resident'
        ? <span style={NUM_STYLE}>≤{r.tier1LimitM3} / ≤{r.tier2LimitM3} m³（{r.periodUnit === 'year' ? '年' : '月'}）</span>
        : <span className="biz-muted">单一水价</span>,
    },
    {
      k: 'prices', t: '基本水价 (1/2/3阶)', num: true, w: 175,
      r: r => <span style={NUM_STYLE}>{fmtN(r.tier1BasePrice, 2)} / {fmtN(r.tier2BasePrice, 2)} / {fmtN(r.tier3BasePrice, 2)}</span>,
    },
    {
      k: 'fees', t: '代征污水 / 资源税', num: true, w: 150,
      r: r => <span style={NUM_STYLE}>{fmtN(r.sewageFeeRate, 2)} / {fmtN(r.resourceFeeRate, 2)} 元/m³</span>,
    },
    { k: 'effectiveFrom', t: '生效日期', w: 110, r: r => <span style={NUM_STYLE}>{r.effectiveFrom || '--'}</span> },
    { k: 'status', t: '状态', w: 90, r: r => <Tag c={r.status === 'active' ? 'green' : 'gray'} dot>{r.status === 'active' ? '执行中' : '已停用'}</Tag> },
  ]

  return <>
    <Card flush>
      <FilterBar right={<>
        <Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>
        {canEdit && <Btn sm kind="pri" icon="plus" onClick={() => setShowAdd(true)}>新增水价方案</Btn>}
      </>}>
        <span className="biz-muted" style={{ fontSize: 13 }}>依据发改委城镇供水价格管理办法：居民三阶梯仅对基本水价执行 1:1.5:3 累进，代征污水处理费与水资源税按总水量统一征收。</span>
      </FilterBar>
      <Table columns={columns} rows={rows} loading={st.loading} empty="暂无水价方案" />
    </Card>
    {showAdd && <TariffAddModal onClose={() => setShowAdd(false)} onDone={() => { setShowAdd(false); st.reload() }} />}
  </>
}

function TariffAddModal({ onClose, onDone }) {
  const [f, setF] = useState({
    planCode: '', planName: '', userCategory: 'resident', periodUnit: 'month',
    tier1LimitM3: '18', tier2LimitM3: '25', tier1BasePrice: '2.15',
    tier2BasePrice: '3.23', tier3BasePrice: '6.45', sewageFeeRate: '1.45',
    resourceFeeRate: '0.20', effectiveFrom: today(), note: '',
  })
  const [run, busy] = useAct()
  const set = (k, v) => setF(x => ({ ...x, [k]: v }))

  const submit = () => {
    run(() => biz.post('/t48-cis/tariffs', {
      ...f,
      tier1LimitM3: Number(f.tier1LimitM3),
      tier2LimitM3: Number(f.tier2LimitM3),
      tier1BasePrice: Number(f.tier1BasePrice),
      tier2BasePrice: Number(f.tier2BasePrice),
      tier3BasePrice: Number(f.tier3BasePrice),
      sewageFeeRate: Number(f.sewageFeeRate),
      resourceFeeRate: Number(f.resourceFeeRate),
    }), '水价方案已创建').then(res => { if (res) onDone() })
  }

  return <Modal title="新增阶梯水价方案" onClose={onClose} width={580} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={submit}>保存方案</Btn>
  </>}>
    <div className="biz-grid2">
      <Field label="方案编码"><Input value={f.planCode} onChange={v => set('planCode', v)} placeholder="留空自动生成 TP-SZ-..." /></Field>
      <Field label="用水性质" req><Select value={f.userCategory} onChange={v => set('userCategory', v)} options={CAT_OPTIONS} /></Field>
      <Field label="方案名称" req full><Input value={f.planName} onChange={v => set('planName', v)} placeholder="如 苏州市居民生活用水阶梯水价（2026修订版）" /></Field>
      <Field label="阶梯周期"><Select value={f.periodUnit} onChange={v => set('periodUnit', v)} options={[{ v: 'month', n: '月度' }, { v: 'year', n: '年度' }]} /></Field>
      <Field label="生效日期" req><Input type="date" value={f.effectiveFrom} onChange={v => set('effectiveFrom', v)} /></Field>
      <Field label="一阶上限 (m³)"><Input type="number" value={f.tier1LimitM3} onChange={v => set('tier1LimitM3', v)} /></Field>
      <Field label="二阶上限 (m³)"><Input type="number" value={f.tier2LimitM3} onChange={v => set('tier2LimitM3', v)} /></Field>
      <Field label="一阶基本水价 (元/m³)" req><Input type="number" value={f.tier1BasePrice} onChange={v => set('tier1BasePrice', v)} /></Field>
      <Field label="二阶基本水价 (元/m³)"><Input type="number" value={f.tier2BasePrice} onChange={v => set('tier2BasePrice', v)} /></Field>
      <Field label="三阶基本水价 (元/m³)"><Input type="number" value={f.tier3BasePrice} onChange={v => set('tier3BasePrice', v)} /></Field>
      <Field label="代征污水处理费 (元/m³)"><Input type="number" value={f.sewageFeeRate} onChange={v => set('sewageFeeRate', v)} /></Field>
      <Field label="水资源税 (元/m³)"><Input type="number" value={f.resourceFeeRate} onChange={v => set('resourceFeeRate', v)} /></Field>
      <Field label="政策备注" full><Area value={f.note} onChange={v => set('note', v)} rows={2} /></Field>
    </div>
  </Modal>
}

function ShutoffsTab({ plantId, canEdit, canApprove, focusId, onChanged }) {
  const [page, setPage] = useState(1)
  const [status, setStatus] = useState('')
  const [q, setQ] = useState('')
  const [showAdd, setShowAdd] = useState(false)
  const [approveRow, setApproveRow] = useState(null)
  const [restoreRow, setRestoreRow] = useState(null)
  const [run, busy] = useAct()

  const st = useLoad(() => biz.get('/t48-cis/shutoffs', { plantId, status, q, page, size: PAGE_SIZE }), [plantId, status, q, page])
  const rows = useMemo(() => sortFocusTop(st.data?.list, focusId), [st.data?.list, focusId])

  const doExec = r => {
    if (!window.confirm(`确认对 ${r.customerName}（${r.orderCode}）执行停水并自动派发外勤工单？`)) return
    run(() => biz.post(`/t48-cis/shutoffs/${r.id}/execute-shutoff`, {}), '已执行停水并联动生成外勤工单')
      .then(res => { if (res) { st.reload(); onChanged() } })
  }

  const doExport = () => {
    exportCsv(
      `欠费停复水审批单_${today()}.csv`,
      ['停水单号', '关联账单', '户号', '客户名称', '性质', '欠费金额(元)', '逾期天数', '催告渠道', '申请人', '审批人', '执行人', '关联工单', '复水依据', '状态'],
      rows.map(r => [
        r.orderCode, r.billCode, r.accountNo, r.customerName, CAT_NAME[r.userCategory] || r.userCategory,
        r.arrearsAmount, r.overdueDays, r.noticeChannel, r.applicantName, r.approverName,
        r.executorName, r.workOrderCode, r.restoreBasis, (SHUTOFF_STATUS[r.status] || ['', r.status])[1],
      ])
    )
  }

  const columns = [
    {
      k: 'orderCode', t: '停水单号 / 关联账单', w: 185,
      r: r => <div>
        <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
          <span style={{ ...NUM_STYLE, fontWeight: 600 }}>{r.orderCode}</span>
          <FocusBadge id={r.id} focusId={focusId} />
        </div>
        <div className="biz-muted" style={{ fontSize: 12, ...NUM_STYLE }}>{r.billCode} · {r.plantName || '--'}</div>
      </div>,
    },
    {
      k: 'customerName', t: '户名 / 红线校验', w: 230,
      r: r => {
        const resBlocked = r.userCategory === 'resident' && r.overdueDays < 60
        return <div>
          <div style={{ fontWeight: 500 }}>{r.customerName}</div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap', marginTop: 2 }}>
            <Tag c={CAT_COLOR[r.userCategory] || 'gray'}>{CAT_NAME[r.userCategory] || r.userCategory}</Tag>
            <span style={{ fontSize: 12, color: resBlocked ? '#dc2626' : '#64748b', ...NUM_STYLE }}>
              逾期 {r.overdueDays} 天
            </span>
            {resBlocked && <Tag c="red">未满60天禁停</Tag>}
          </div>
        </div>
      },
    },
    {
      k: 'arrearsAmount', t: '欠费金额', num: true, w: 115,
      r: r => <b style={{ color: '#dc2626', ...NUM_STYLE }}>{fmtMoney(r.arrearsAmount)}</b>,
    },
    {
      k: 'flow', t: '4 步闭环进度', w: 270,
      r: r => <div style={{ minWidth: 240 }}>
        <Steps items={SHUTOFF_STEPS.map(x => x.n)} cur={stepIdxOf(r.status)} finished={r.status === 'restored'} />
        <div className="biz-muted" style={{ fontSize: 11, marginTop: 4 }}>
          申：{r.applicantName || '--'} · 审：{r.approverName || '--'} {r.workOrderCode ? `· 工单：${r.workOrderCode}` : ''}
        </div>
      </div>,
    },
    {
      k: 'status', t: '状态 / 催告时间', w: 145,
      r: r => {
        const s = SHUTOFF_STATUS[r.status] || ['gray', r.status]
        return <div>
          <Tag c={s[0]} dot>{s[1]}</Tag>
          <div className="biz-muted" style={{ fontSize: 11, marginTop: 2 }}>{fmtDateTime(r.noticeSentAt)}</div>
        </div>
      },
    },
    {
      k: 'op', t: '操作', w: 130, fixed: 'right',
      r: r => <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
        {r.status === 'reminded' && canApprove && <Btn sm kind="pri" onClick={() => setApproveRow(r)}>审批</Btn>}
        {r.status === 'approved' && canEdit && <Btn sm kind="danger" loading={busy} onClick={() => doExec(r)}>执行停水</Btn>}
        {r.status === 'shutoff' && canEdit && <Btn sm kind="ok" onClick={() => setRestoreRow(r)}>核验复水</Btn>}
        {r.status === 'restored' && <span className="biz-muted" style={{ fontSize: 12 }}>{r.restoreBasis || '已复水'}</span>}
      </div>,
    },
  ]

  return <>
    <div className="biz-alert" style={{ marginBottom: 12, background: '#fff7ed', borderColor: '#fed7aa', color: '#9a3412', fontSize: 13 }}>
      <BizIcon n="shield" s={14} c="#c2410c" style={{ verticalAlign: -2, marginRight: 6 }} />
      <b>民生保障红线：</b>居民用户须逾期满 <b>60 天</b>且完成书面/短信催告后方可审批停水（非居民 ≥ 30 天）；停水审批人与申请人严禁同一人；复水前必须核验账单结清或填写分期还款协议编号。
    </div>
    <Card flush>
      <FilterBar right={<>
        <Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>
        <Btn sm icon="file" onClick={doExport}>导出 CSV</Btn>
        {canEdit && <Btn sm kind="pri" icon="plus" onClick={() => setShowAdd(true)}>发起停水单</Btn>}
      </>}>
        <Select value={status} onChange={v => { setStatus(v); setPage(1) }} all="全部状态"
          options={Object.entries(SHUTOFF_STATUS).map(([v, x]) => ({ v, n: x[1] }))} />
        <Search value={q} onChange={v => { setQ(v); setPage(1) }} placeholder="停水单号 / 账单 / 户名" />
      </FilterBar>
      <Table columns={columns} rows={rows} loading={st.loading} empty="暂无停复水审批单" />
      <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />
    </Card>

    {showAdd && <ShutoffAddModal plantId={plantId} onClose={() => setShowAdd(false)} onDone={() => { setShowAdd(false); st.reload(); onChanged() }} />}
    {approveRow && <ShutoffApproveModal row={approveRow} onClose={() => setApproveRow(null)} onDone={() => { setApproveRow(null); st.reload(); onChanged() }} />}
    {restoreRow && <ShutoffRestoreModal row={restoreRow} onClose={() => setRestoreRow(null)} onDone={() => { setRestoreRow(null); st.reload(); onChanged() }} />}
  </>
}

function ShutoffAddModal({ plantId, onClose, onDone }) {
  const billSt = useLoad(() => biz.get('/t48-cis/bills', { plantId, size: 100 }), [plantId])
  const unpaidBills = (billSt.data?.list || []).filter(b => b.status !== 'paid' && b.unpaidAmount > 0.01)
  const [f, setF] = useState({
    billId: '',
    noticeChannel: NOTICE_CHANNELS[0],
    markNoticed: true,
    noticeSentAt: today(),
    shutoffReason: '',
  })
  const [run, busy] = useAct()
  const set = (k, v) => setF(x => ({ ...x, [k]: v }))

  const submit = () => {
    if (!f.billId) return window.alert('请选择待催缴的欠费账单')
    run(() => biz.post('/t48-cis/shutoffs', {
      billId: Number(f.billId),
      noticeChannel: f.noticeChannel,
      markNoticed: f.markNoticed,
      noticeSentAt: f.markNoticed ? f.noticeSentAt : '',
      shutoffReason: f.shutoffReason.trim(),
    }), '欠费停水申请单已发起').then(res => { if (res) onDone() })
  }

  return <Modal title="发起欠费催缴与停水申请单" onClose={onClose} width={540} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={submit}>提交停水申请</Btn>
  </>}>
    <Field label="关联欠费账单" req>
      <Select value={f.billId} onChange={v => set('billId', v)} all="请选择欠费账单"
        options={unpaidBills.map(b => ({ v: String(b.id), n: `${b.billCode} · ${b.customerName}（未收 ¥${fmtN(b.unpaidAmount, 2)}，逾期 ${b.overdueDays} 天）` }))} />
    </Field>
    <div className="biz-grid2">
      <Field label="催告渠道"><Select value={f.noticeChannel} onChange={v => set('noticeChannel', v)} options={NOTICE_CHANNELS} /></Field>
      <Field label="催告发送日期"><Input type="date" value={f.noticeSentAt} onChange={v => set('noticeSentAt', v)} disabled={!f.markNoticed} /></Field>
    </div>
    <Field><Check checked={f.markNoticed} onChange={v => set('markNoticed', v)}>已完成书面/短信催告告知</Check></Field>
    <Field label="申请停水原因"><Area value={f.shutoffReason} onChange={v => set('shutoffReason', v)} rows={2} placeholder="留空自动依据账单欠费情况生成" /></Field>
  </Modal>
}

function ShutoffApproveModal({ row, onClose, onDone }) {
  const [approverName, setApproverName] = useState('')
  const [noticeSentAt, setNoticeSentAt] = useState(row.noticeSentAt ? String(row.noticeSentAt).slice(0, 10) : today())
  const [run, busy] = useAct()

  const submit = () => {
    run(() => biz.post(`/t48-cis/shutoffs/${row.id}/approve`, {
      approverName: approverName.trim(),
      noticeSentAt: row.noticeSentAt ? '' : noticeSentAt,
    }), '停水审批已通过').then(res => { if (res) onDone() })
  }

  return <Modal title={`审批停水申请 · ${row.orderCode}`} onClose={onClose} width={480} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={submit}>批准停水</Btn>
  </>}>
    <div style={{ marginBottom: 12, fontSize: 13, lineHeight: 1.7 }}>
      <div>客户：<b>{row.customerName}</b>（{CAT_NAME[row.userCategory] || row.userCategory}）</div>
      <div>欠费：<b style={{ color: '#dc2626', ...NUM_STYLE }}>{fmtMoney(row.arrearsAmount)}</b> · 逾期 <b>{row.overdueDays}</b> 天</div>
      <div>原申请人：<b>{row.applicantName || '--'}</b>（审批人严禁与申请人相同）</div>
    </div>
    <Field label="审批人姓名（留空取当前登录账号）"><Input value={approverName} onChange={setApproverName} placeholder="如 沈佳宁" /></Field>
    {!row.noticeSentAt && <Field label="补录催告发送日期" req><Input type="date" value={noticeSentAt} onChange={setNoticeSentAt} /></Field>}
  </Modal>
}

function ShutoffRestoreModal({ row, onClose, onDone }) {
  const [basis, setBasis] = useState('')
  const [run, busy] = useAct()

  const submit = () => {
    run(() => biz.post(`/t48-cis/shutoffs/${row.id}/restore`, { restoreBasis: basis.trim() }), '复水核验通过，已办理复水')
      .then(res => { if (res) onDone() })
  }

  return <Modal title={`核验复水 · ${row.orderCode}`} onClose={onClose} width={480} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="ok" loading={busy} onClick={submit}>确认复水</Btn>
  </>}>
    <div style={{ marginBottom: 12, fontSize: 13, lineHeight: 1.7 }}>
      <div>客户：<b>{row.customerName}</b>（关联账单 {row.billCode}）</div>
      <div className="biz-muted">若账单已全额结清可留空自动带出电子发票号；否则必须填写经审批的分期还款协议编号。</div>
    </div>
    <Field label="复水核验依据（结清凭证号或分期协议号）"><Input value={basis} onChange={setBasis} placeholder="如 分期协议：FQ-SZ-202612-032" /></Field>
  </Modal>
}
