// T48-02 / T49-02：营销营业 CIS 深度闭环
//   - 水费账单、一键月度批量出账、实时阶梯试算（联动多人口扩容）与缴费核销
//   - 电子水费通知单 / 专用收据打印与全景详情抽屉
//   - 多人口/合表户阶梯基数扩容核定台账
//   - 账单冲红、错抄更正与表后暗漏减免退补审批
//   - 欠费催缴与停复水审批闭环及全过程时间线
import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, BizIcon, Card, Stat, Tag, Btn, Tabs, Table, Pager,
  Modal, Drawer, Field, Input, Area, Select, PlantSelect, Search, FilterBar, Check, Steps, Loading, Empty,
  BizChart, AttachPanel, toast, fmtN, fmtT, today, thisMonth,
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

const POP_STATUS = {
  submitted: ['orange', '待复核'],
  approved: ['green', '已核准生效'],
  expired: ['gray', '已到期'],
  rejected: ['red', '已驳回'],
}

const ADJ_TYPES = [
  { v: 'credit_reduce', n: '错抄核减 (-)' },
  { v: 'leak_waiver', n: '表后暗漏减免 (-)' },
  { v: 'red_reverse', n: '账单冲红 (-)' },
  { v: 'debit_supplement', n: '漏抄补收 (+)' },
]
const ADJ_TYPE_MAP = Object.fromEntries(ADJ_TYPES.map(x => [x.v, x.n]))
const ADJ_TYPE_COLOR = {
  credit_reduce: 'blue',
  leak_waiver: 'purple',
  red_reverse: 'red',
  debit_supplement: 'orange',
}
const ADJ_STATUS = {
  submitted: ['orange', '待审批'],
  approved: ['green', '已入账'],
  rejected: ['red', '已驳回'],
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

function resolveTab(raw) {
  if (raw === 'tariffs' || raw === 'pop' || raw === 'adjustments' || raw === 'shutoffs') return raw
  return 'bills'
}

function TimelineList({ items }) {
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
      {items.map((it, idx) => (
        <div key={idx} style={{ display: 'flex', gap: 12, alignItems: 'flex-start' }}>
          <div style={{
            width: 10, height: 10, borderRadius: '50%', marginTop: 6, flex: 'none',
            background: it.done ? '#10b981' : it.active ? '#1677ff' : '#cbd5e1',
            boxShadow: it.active ? '0 0 0 4px rgba(22,119,255,.15)' : 'none',
          }} />
          <div style={{ flex: 1, borderBottom: idx < items.length - 1 ? '1px dashed #e2e8f0' : 'none', paddingBottom: 8 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
              <b style={{ color: it.done || it.active ? '#0f172a' : '#94a3b8' }}>{it.title}</b>
              <span className="biz-muted" style={{ fontSize: 12, ...NUM_STYLE }}>{it.time || '未发生'}</span>
            </div>
            {it.desc && <div className="biz-muted" style={{ fontSize: 12, marginTop: 2 }}>{it.desc}</div>}
          </div>
        </div>
      ))}
    </div>
  )
}

export default function CisBillingOps() {
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('public.appeal.handle') || can('public.appeal.visit') || can('finance.edit')
  const canApprove = can('finance.approve') || can('public.appeal.visit') || can('public.appeal.handle')
  const [qs, setQs] = useQS()
  const tab = resolveTab(qs('tab'))
  const focusId = Number(qs('id')) || null
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const ov = useLoad(() => biz.get('/t48-cis/overview', { plantId }), [plantId])
  const d = ov.data
  const billing = d?.billing
  const shutoff = d?.shutoff
  const monthlyTrend = d?.monthlyTrend || billing?.monthlyTrend || []
  const popApprovedCount = d?.popApprovedCount ?? billing?.popApprovedCount
  const pendingAdjCount = d?.pendingAdjCount ?? billing?.pendingAdjCount

  const rateVal = billing?.collectionRatePct == null ? '--' : fmtN(billing.collectionRatePct, 1)

  const trendOption = useMemo(() => {
    if (!monthlyTrend.length) return null
    return {
      tooltip: { trigger: 'axis', axisPointer: { type: 'cross' } },
      legend: { top: 0, left: 'center' },
      grid: { left: 62, right: 54, top: 44, bottom: 32 },
      xAxis: { type: 'category', data: monthlyTrend.map(x => x.period) },
      yAxis: [
        { type: 'value', name: '元' },
        { type: 'value', name: '收缴率%', min: 0, max: 100, splitLine: { show: false } },
      ],
      series: [
        {
          name: '应收金额', type: 'bar', barMaxWidth: 28,
          itemStyle: { color: '#1677ff', borderRadius: [4, 4, 0, 0] },
          data: monthlyTrend.map(x => x.receivable ?? null),
        },
        {
          name: '实收金额', type: 'bar', barMaxWidth: 28,
          itemStyle: { color: '#10b981', borderRadius: [4, 4, 0, 0] },
          data: monthlyTrend.map(x => x.paid ?? null),
        },
        {
          name: '收缴率', type: 'line', yAxisIndex: 1, smooth: true,
          symbolSize: 7, lineStyle: { width: 2.5, color: '#f59e0b' },
          itemStyle: { color: '#f59e0b' },
          data: monthlyTrend.map(x => x.collectionRatePct ?? null),
        },
      ],
    }
  }, [monthlyTrend])

  const structOption = useMemo(() => {
    const byCat = billing?.byCategory
    if (!byCat) return null
    const keys = ['resident', 'non_resident', 'special', 'public_welfare']
    return {
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      legend: { top: 0, left: 'center' },
      grid: { left: 62, right: 24, top: 44, bottom: 32 },
      xAxis: { type: 'category', data: keys.map(k => CAT_NAME[k]), axisLabel: { interval: 0, fontSize: 12 } },
      yAxis: { type: 'value', name: '元' },
      series: [
        { name: '应收金额', type: 'bar', barMaxWidth: 22, itemStyle: { color: '#1677ff', borderRadius: [4, 4, 0, 0] }, data: keys.map(k => byCat[k]?.receivable ?? null) },
        { name: '实收金额', type: 'bar', barMaxWidth: 22, itemStyle: { color: '#10b981', borderRadius: [4, 4, 0, 0] }, data: keys.map(k => byCat[k]?.paid ?? null) },
        { name: '待收欠费', type: 'bar', barMaxWidth: 22, itemStyle: { color: '#f59e0b', borderRadius: [4, 4, 0, 0] }, data: keys.map(k => byCat[k]?.unpaid ?? null) },
      ],
    }
  }, [billing])

  return <>
    <style>{`
      @media print {
        body * { visibility: hidden !important; }
        #cis-receipt-print, #cis-receipt-print * { visibility: visible !important; }
        #cis-receipt-print {
          position: fixed !important; left: 0 !important; top: 0 !important;
          width: 100% !important; padding: 24px !important; background: #fff !important;
          box-shadow: none !important; border: 1px solid #0f172a !important; z-index: 99999 !important;
        }
        .no-print { display: none !important; }
      }
    `}</style>

    <div className="biz-page-hd">
      <div>
        <h2 className="biz-page-t">营销营业 CIS：阶梯扩容、批量出账、冲红退补与停复水闭环</h2>
        <div className="biz-page-s">居民三阶梯（1:1.5:3 仅基本水价累进）· 5口及以上每增1人月增5m³扩容 · 退补调账双人审批原子入账 · 居民逾期满60天停水红线</div>
      </div>
      <PlantSelect bizType="water_supply" plants={plants} value={plantId} onChange={setPlantId} />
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
        sub={billing ? `账单 ${fmtCount(billing.totalBills)} 笔 / 已结清 ${fmtCount(billing.paidBills)} 笔 · 多人口扩容 ${fmtCount(popApprovedCount)} 户` : '加载中'}
        onClick={() => setQs({ tab: 'bills' })}
      />
      <Stat
        k="当期水费实收率"
        v={rateVal}
        unit={rateVal === '--' ? '' : '%'}
        icon="trendUp"
        tone="green"
        sub={billing ? `累计实收 ${fmtMoney(billing.totalPaid)} / 待审调账 ${fmtCount(pendingAdjCount)} 笔` : '加载中'}
        onClick={() => setQs({ tab: 'adjustments' })}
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
      <Card title="近 3 个月水费应收 / 实收与收缴率趋势" icon="calendar" sub="元 / %">
        <BizChart option={trendOption} height={250} />
      </Card>
      <Card title="水费应收实收结构（按用水性质）" icon="chart" sub="元">
        <BizChart option={structOption} height={250} />
      </Card>
    </div>

    <Tabs
      value={tab}
      onChange={k => setQs({ tab: k })}
      items={[
        { k: 'bills', n: '水费账单与批量出账', icon: 'file', c: billing?.overdueBills || null },
        { k: 'tariffs', n: '阶梯水价方案', icon: 'sliders' },
        { k: 'pop', n: '多人口阶梯扩容核定', icon: 'users', c: popApprovedCount || null },
        { k: 'adjustments', n: '冲红与退补调账审批', icon: 'clipboard', c: pendingAdjCount || null },
        { k: 'shutoffs', n: '欠费催缴与停复水闭环', icon: 'lock', c: shutoff?.inFlight || null },
      ]}
    />

    {tab === 'bills' && <BillsTab plants={plants} plantId={plantId} canEdit={canEdit} focusId={focusId} onChanged={ov.reload} />}
    {tab === 'tariffs' && <TariffsTab canEdit={canEdit} />}
    {tab === 'pop' && <PopExpansionTab plants={plants} plantId={plantId} canEdit={canEdit} canApprove={canApprove} onChanged={ov.reload} />}
    {tab === 'adjustments' && <BillAdjustmentsTab plantId={plantId} canEdit={canEdit} canApprove={canApprove} onChanged={ov.reload} />}
    {tab === 'shutoffs' && <ShutoffsTab plantId={plantId} canEdit={canEdit} canApprove={canApprove} focusId={focusId} onChanged={ov.reload} />}
  </>
}

function BillsTab({ plants, plantId, canEdit, focusId, onChanged }) {
  const [page, setPage] = useState(1)
  const [status, setStatus] = useState('')
  const [cat, setCat] = useState('')
  const [period, setPeriod] = useState('')
  const [q, setQ] = useState('')
  const [showCalc, setShowCalc] = useState(false)
  const [showBatch, setShowBatch] = useState(false)
  const [payRow, setPayRow] = useState(null)
  const [detailId, setDetailId] = useState(null)

  const st = useLoad(
    () => biz.get('/t48-cis/bills', { plantId, status, userCategory: cat, period, q, page, size: PAGE_SIZE }),
    [plantId, status, cat, period, q, page]
  )
  const rows = useMemo(() => sortFocusTop(st.data?.list, focusId), [st.data?.list, focusId])

  const doExport = () => {
    exportCsv(
      `水费账单与收缴台账_${today()}.csv`,
      ['账单编号', '片区', '户号', '客户名称', '用水性质', '水价方案', '账期', '水量(m³)', '一/二/三阶水量', '多人口扩容(m³)', '基本水费(元)', '污水费(元)', '水资源税(元)', '违约金(元)', '应收合计(元)', '实收(元)', '未收(元)', '逾期天数', '状态', '发票号'],
      rows.map(r => [
        r.billCode, r.plantName, r.accountNo, r.customerName, CAT_NAME[r.userCategory] || r.userCategory,
        r.planCode, r.period, r.usageM3, `${r.tier1M3}/${r.tier2M3}/${r.tier3M3}`, r.popExpandedM3 ?? '',
        r.baseWaterFee, r.sewageFee, r.resourceFee, r.lateFee, r.totalAmount,
        r.paidAmount, r.unpaidAmount, r.overdueDays, (BILL_STATUS[r.status] || ['', r.status])[1], r.invoiceNo,
      ])
    )
  }

  const columns = [
    {
      k: 'billCode', t: '账单编号 / 账期', w: 185,
      r: r => <div>
        <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
          <span style={{ ...NUM_STYLE, fontWeight: 600, color: '#1677ff' }}>{r.billCode}</span>
          <FocusBadge id={r.id} focusId={focusId} />
        </div>
        <div className="biz-muted" style={{ fontSize: 12 }}>{r.period} · {r.plantName || '--'}</div>
      </div>,
    },
    {
      k: 'customerName', t: '客户 / 户号 / 性质', w: 235,
      r: r => <div>
        <div style={{ fontWeight: 500 }}>{r.customerName}</div>
        <div style={{ display: 'flex', alignItems: 'center', gap: 6, marginTop: 2, flexWrap: 'wrap' }}>
          <span className="biz-muted" style={{ fontSize: 12, ...NUM_STYLE }}>{r.accountNo}</span>
          <Tag c={CAT_COLOR[r.userCategory] || 'gray'}>{CAT_NAME[r.userCategory] || r.userCategory}</Tag>
          {r.popExpandedM3 > 0 && <Tag c="green">扩容+{fmtN(r.popExpandedM3, 0)}m³</Tag>}
        </div>
      </div>,
    },
    {
      k: 'usageM3', t: '阶梯水量拆解 (m³)', num: true, w: 160,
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
      k: 'op', t: '操作', w: 150, fixed: 'right',
      r: r => <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }} onClick={e => e.stopPropagation()}>
        <Btn sm kind="soft" icon="eye" onClick={() => setDetailId(r.id)}>详情</Btn>
        {canEdit && r.status !== 'paid' && r.unpaidAmount > 0.01 && (
          <Btn sm kind="pri" onClick={() => setPayRow(r)}>核销</Btn>
        )}
      </div>,
    },
  ]

  return <>
    <Card flush>
      <FilterBar right={<>
        <Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>
        <Btn sm icon="file" onClick={doExport}>导出 CSV</Btn>
        {canEdit && <Btn sm kind="soft" icon="layers" onClick={() => setShowBatch(true)}>一键批量月度出账</Btn>}
        {canEdit && <Btn sm kind="pri" icon="plus" onClick={() => setShowCalc(true)}>新建核算账单</Btn>}
      </>}>
        <Select value={status} onChange={v => { setStatus(v); setPage(1) }} all="全部状态"
          options={Object.entries(BILL_STATUS).map(([v, x]) => ({ v, n: x[1] }))} />
        <Select value={cat} onChange={v => { setCat(v); setPage(1) }} all="全部用水性质" options={CAT_OPTIONS} />
        <Input type="month" value={period} onChange={v => { setPeriod(v); setPage(1) }} style={{ width: 145 }} />
        <Search value={q} onChange={v => { setQ(v); setPage(1) }} placeholder="账单号 / 户号 / 户名" />
      </FilterBar>
      <Table columns={columns} rows={rows} loading={st.loading} onRow={r => setDetailId(r.id)} empty="暂无水费账单记录" />
      <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />
    </Card>

    {showCalc && <BillCalcModal plants={plants} defaultPlantId={plantId} onClose={() => setShowCalc(false)} onDone={() => { setShowCalc(false); st.reload(); onChanged() }} />}
    {showBatch && <BillBatchModal plants={plants} defaultPlantId={plantId} onClose={() => setShowBatch(false)} onDone={() => { st.reload(); onChanged() }} />}
    {payRow && <BillPayModal row={payRow} onClose={() => setPayRow(null)} onDone={() => { setPayRow(null); st.reload(); onChanged() }} />}
    {detailId != null && <BillDetailDrawer billId={detailId} onClose={() => setDetailId(null)} onPay={r => { setDetailId(null); setPayRow(r) }} canEdit={canEdit} />}
  </>
}

function BillBatchModal({ plants, defaultPlantId, onClose, onDone }) {
  const [period, setPeriod] = useState(thisMonth())
  const [plantId, setPlantId] = useState(defaultPlantId || '')
  const [dueDate, setDueDate] = useState('')
  const [result, setResult] = useState(null)
  const [run, busy] = useAct()

  const submit = () => {
    run(() => biz.post('/t48-cis/bills/batch-generate', {
      period,
      plantId: plantId ? Number(plantId) : 0,
      dueDate: dueDate.trim(),
    }), '月度批量出账任务执行完成').then(res => {
      if (res) {
        setResult(res)
        onDone()
      }
    })
  }

  return <Modal title="一键批量月度出账（幂等不重复）" onClose={onClose} width={540} footer={<>
    <Btn onClick={onClose}>关闭</Btn>
    <Btn kind="pri" icon="layers" loading={busy} onClick={submit}>立即批量生成账单</Btn>
  </>}>
    <div className="biz-alert" style={{ marginBottom: 12, background: '#f0f9ff', borderColor: '#bae6fd', color: '#0c4a6e', fontSize: 13 }}>
      自动依据有效抄表户档案、现行水价方案及已核准的<b>多人口阶梯扩容</b>规则生成当期账单；同一厂站、同一户号、同一账期已存在账单将自动跳过，确保幂等不重复。
    </div>
    <div className="biz-grid2">
      <Field label="出账账期" req><Input type="month" value={period} onChange={setPeriod} /></Field>
      <Field label="营业片区 / 厂站（留空全部可见片区）"><PlantSelect bizType="water_supply" plants={plants} value={plantId} onChange={setPlantId} /></Field>
      <Field label="缴费截止日（留空默认+20天）" full><Input type="date" value={dueDate} onChange={setDueDate} /></Field>
    </div>
    {result && (
      <div className="biz-alert" style={{ marginTop: 12, background: '#ecfdf5', borderColor: '#a7f3d0', color: '#065f46', fontSize: 13 }}>
        <div style={{ fontWeight: 700, marginBottom: 4 }}>账期 {result.period} 批量出账结果：</div>
        <div style={{ display: 'flex', gap: 18, flexWrap: 'wrap', ...NUM_STYLE }}>
          <span>新生成：<b>{result.createdCount}</b> 笔</span>
          <span>已存在跳过：<b>{result.skippedCount}</b> 笔</span>
          <span>新增应收总额：<b>{fmtMoney(result.totalReceivable)}</b></span>
        </div>
      </div>
    )}
  </Modal>
}

function BillDetailDrawer({ billId, onClose, onPay, canEdit }) {
  const st = useLoad(() => biz.get(`/t48-cis/bills/${billId}/detail`), [billId])
  const d = st.data
  const bill = d?.bill
  const plan = d?.plan
  const pop = d?.popExpansion
  const receipt = d?.receipt
  const adjustments = d?.adjustments || []
  const shutoffs = d?.shutoffs || []

  const totalUsage = bill && Number(bill.usageM3) > 0 ? Number(bill.usageM3) : 1
  const t1Pct = bill ? Math.round(Number(bill.tier1M3) / totalUsage * 100) : 0
  const t2Pct = bill ? Math.round(Number(bill.tier2M3) / totalUsage * 100) : 0
  const t3Pct = bill ? Math.max(0, 100 - t1Pct - t2Pct) : 0

  return (
    <Drawer
      title={bill ? `账单全景详情 · ${bill.billCode}` : '账单全景详情'}
      sub={bill ? `${bill.customerName}（${bill.accountNo}）· ${bill.period}` : ''}
      width={780}
      onClose={onClose}
      ext={bill && <Btn sm kind="pri" icon="file" onClick={() => window.print()}>打印电子水费通知单 / 收据</Btn>}
      footer={<div className="no-print" style={{ display: 'flex', gap: 8, justifyContent: 'flex-end', width: '100%' }}>
        <Btn onClick={onClose}>关闭</Btn>
        {canEdit && bill && bill.status !== 'paid' && bill.unpaidAmount > 0.01 && (
          <Btn kind="pri" onClick={() => onPay(bill)}>办理缴费核销</Btn>
        )}
      </div>}
    >
      {st.loading && !d ? <Loading st={st} /> : !bill ? <Empty text="未找到账单详情" /> : (
        <div id="cis-receipt-print" style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
          <div style={{ border: '1px solid #cbd5e1', borderRadius: 10, padding: 16, background: '#fff' }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', borderBottom: '2px solid #0f172a', paddingBottom: 10, marginBottom: 12 }}>
              <div>
                <div style={{ fontSize: 18, fontWeight: 700, color: '#0f172a' }}>{receipt?.title || '电子水费通知单'}</div>
                <div className="biz-muted" style={{ fontSize: 12, marginTop: 2 }}>
                  开具单位：{receipt?.issuer || bill.plantName} · 凭证号：<span style={NUM_STYLE}>{receipt?.noticeNo || bill.billCode}</span>
                </div>
              </div>
              <div style={{ textAlign: 'right' }}>
                <Tag c={(BILL_STATUS[bill.status] || ['gray'])[0]} dot>{(BILL_STATUS[bill.status] || ['', bill.status])[1]}</Tag>
                <div className="biz-muted" style={{ fontSize: 11, marginTop: 4, ...NUM_STYLE }}>生成：{receipt?.issuedAt || '--'}</div>
              </div>
            </div>

            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 10, fontSize: 13 }}>
              <div><span className="biz-muted">供水户号：</span><b style={NUM_STYLE}>{bill.accountNo}</b></div>
              <div><span className="biz-muted">客户名称：</span><b>{bill.customerName}</b></div>
              <div><span className="biz-muted">用水性质：</span><Tag c={CAT_COLOR[bill.userCategory] || 'gray'}>{CAT_NAME[bill.userCategory] || bill.userCategory}</Tag></div>
              <div><span className="biz-muted">关联表号：</span><span style={NUM_STYLE}>{bill.meterNo || '--'}</span></div>
              <div><span className="biz-muted">计费账期：</span><b style={NUM_STYLE}>{bill.period}</b></div>
              <div><span className="biz-muted">缴费截止：</span><span style={NUM_STYLE}>{bill.dueDate || '--'}</span></div>
              <div><span className="biz-muted">上期起度：</span><span style={NUM_STYLE}>{fmtN(bill.prevReading, 2)} m³</span></div>
              <div><span className="biz-muted">本期止度：</span><span style={NUM_STYLE}>{fmtN(bill.currReading, 2)} m³</span></div>
              <div><span className="biz-muted">本期水量：</span><b style={{ color: '#1677ff', ...NUM_STYLE }}>{fmtN(bill.usageM3, 2)} m³</b></div>
              {bill.invoiceNo && <div style={{ gridColumn: '1 / -1' }}><span className="biz-muted">电子发票号：</span><b style={NUM_STYLE}>{bill.invoiceNo}</b>（渠道：{bill.payChannel || '--'}）</div>}
            </div>

            {pop && (
              <div style={{ marginTop: 12, padding: '8px 12px', borderRadius: 8, background: '#ecfdf5', border: '1px solid #6ee7b7', color: '#065f46', fontSize: 12.5 }}>
                <BizIcon n="users" s={14} c="#059669" style={{ verticalAlign: -2, marginRight: 6 }} />
                <b>已扩容 +{fmtN(d.popExpandedM3, 1)} m³/月</b> · {d.popExpandNote}
              </div>
            )}
          </div>

          <Card title="阶梯水量分档可视化拆解" icon="sliders" sub={plan ? `适用方案 ${plan.planCode}` : ''}>
            <div style={{ display: 'flex', height: 22, borderRadius: 6, overflow: 'hidden', background: '#f1f5f9', marginBottom: 10 }}>
              {t1Pct > 0 && <div title={`一阶 ${bill.tier1M3} m³`} style={{ width: `${t1Pct}%`, background: '#1677ff', color: '#fff', fontSize: 11, display: 'flex', alignItems: 'center', justifyContent: 'center' }}>{t1Pct >= 14 ? `一阶 ${t1Pct}%` : ''}</div>}
              {t2Pct > 0 && <div title={`二阶 ${bill.tier2M3} m³`} style={{ width: `${t2Pct}%`, background: '#f59e0b', color: '#fff', fontSize: 11, display: 'flex', alignItems: 'center', justifyContent: 'center' }}>{t2Pct >= 14 ? `二阶 ${t2Pct}%` : ''}</div>}
              {t3Pct > 0 && <div title={`三阶 ${bill.tier3M3} m³`} style={{ width: `${t3Pct}%`, background: '#ef4444', color: '#fff', fontSize: 11, display: 'flex', alignItems: 'center', justifyContent: 'center' }}>{t3Pct >= 14 ? `三阶 ${t3Pct}%` : ''}</div>}
            </div>
            <table className="biz-table" style={{ fontSize: 13 }}>
              <thead>
                <tr>
                  <th>分档</th>
                  <th style={{ textAlign: 'right' }}>执行上限 (m³)</th>
                  <th style={{ textAlign: 'right' }}>本档水量 (m³)</th>
                  <th style={{ textAlign: 'right' }}>基本水价 (元/m³)</th>
                  <th style={{ textAlign: 'right' }}>小计 (元)</th>
                </tr>
              </thead>
              <tbody style={NUM_STYLE}>
                {(receipt?.tierBreakdown || []).map((tb, idx) => (
                  <tr key={idx}>
                    <td><b>{tb.tier}</b>{pop && idx < 2 && <span style={{ color: '#059669', fontSize: 11, marginLeft: 6 }}>含扩容+{fmtN(d.popExpandedM3, 0)}m³</span>}</td>
                    <td style={{ textAlign: 'right' }}>{tb.limitM3 > 0 ? `≤ ${fmtN(tb.limitM3, 1)}` : '超出部分 / 单一'}</td>
                    <td style={{ textAlign: 'right' }}>{fmtN(tb.usageM3, 2)}</td>
                    <td style={{ textAlign: 'right' }}>{fmtN(tb.price, 2)}</td>
                    <td style={{ textAlign: 'right' }}><b>{fmtMoney(tb.subtotal)}</b></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </Card>

          <Card title="费用组成与收缴结算明细" icon="money">
            <table className="biz-table" style={{ fontSize: 13 }}>
              <tbody style={NUM_STYLE}>
                <tr><td>基本水费（阶梯累进合计）</td><td style={{ textAlign: 'right' }}><b>{fmtMoney(bill.baseWaterFee)}</b></td></tr>
                <tr><td>代征污水处理费（按总水量 {fmtN(bill.usageM3, 2)} m³ × {fmtN(plan?.sewageFeeRate, 2)}）</td><td style={{ textAlign: 'right' }}>{fmtMoney(bill.sewageFee)}</td></tr>
                <tr><td>水资源税（按总水量 {fmtN(bill.usageM3, 2)} m³ × {fmtN(plan?.resourceFeeRate, 2)}）</td><td style={{ textAlign: 'right' }}>{fmtMoney(bill.resourceFee)}</td></tr>
                <tr><td>违约金（逾期 {bill.overdueDays} 天）</td><td style={{ textAlign: 'right' }}>{fmtMoney(bill.lateFee)}</td></tr>
                <tr style={{ background: '#f8fafc' }}>
                  <td><b>应收合计</b></td>
                  <td style={{ textAlign: 'right', fontSize: 16, color: '#0f172a' }}><b>{fmtMoney(bill.totalAmount)}</b></td>
                </tr>
                <tr>
                  <td>已收金额 / 未收余额</td>
                  <td style={{ textAlign: 'right' }}>
                    <span style={{ color: '#059669', marginRight: 14 }}>已收 {fmtMoney(bill.paidAmount)}</span>
                    <b style={{ color: bill.unpaidAmount > 0.01 ? '#dc2626' : '#059669' }}>未收 {fmtMoney(bill.unpaidAmount)}</b>
                  </td>
                </tr>
              </tbody>
            </table>
            <div className="biz-muted" style={{ fontSize: 11.5, marginTop: 10 }}>
              {receipt?.payAdvice}
            </div>
          </Card>

          <div className="no-print">
            <Card title="关联冲红 / 退补调账记录" icon="clipboard" sub={`共 ${adjustments.length} 条`}>
              {!adjustments.length ? <div className="biz-muted" style={{ fontSize: 13 }}>暂无关联冲红或退补调账单。</div> : (
                <table className="biz-table" style={{ fontSize: 12.5 }}>
                  <thead><tr><th>单号</th><th>类型</th><th style={{ textAlign: 'right' }}>金额</th><th>凭证</th><th>状态</th></tr></thead>
                  <tbody>
                    {adjustments.map(a => (
                      <tr key={a.id}>
                        <td style={NUM_STYLE}><b>{a.adjCode}</b></td>
                        <td><Tag c={ADJ_TYPE_COLOR[a.adjType] || 'gray'}>{ADJ_TYPE_MAP[a.adjType] || a.adjType}</Tag></td>
                        <td style={{ textAlign: 'right', ...NUM_STYLE }}>{a.adjType === 'debit_supplement' ? '+' : '-'}{fmtMoney(a.adjustAmount)}</td>
                        <td style={NUM_STYLE}>{a.evidenceNo}</td>
                        <td><Tag c={(ADJ_STATUS[a.status] || ['gray'])[0]} dot>{(ADJ_STATUS[a.status] || ['', a.status])[1]}</Tag></td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              )}
            </Card>
          </div>

          <div className="no-print">
            <Card title="关联停复水闭环进度" icon="lock" sub={`共 ${shutoffs.length} 单`}>
              {!shutoffs.length ? <div className="biz-muted" style={{ fontSize: 13 }}>该账单暂无关联催缴停复水单。</div> : shutoffs.map(so => (
                <div key={so.id} style={{ padding: '8px 0', borderBottom: '1px dashed #e2e8f0' }}>
                  <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: 8 }}>
                    <b style={NUM_STYLE}>{so.orderCode}</b>
                    <Tag c={(SHUTOFF_STATUS[so.status] || ['gray'])[0]} dot>{(SHUTOFF_STATUS[so.status] || ['', so.status])[1]}</Tag>
                  </div>
                  <Steps items={SHUTOFF_STEPS.map(x => x.n)} cur={stepIdxOf(so.status)} finished={so.status === 'restored'} />
                  <div className="biz-muted" style={{ fontSize: 12, marginTop: 6 }}>
                    催告：{fmtDateTime(so.noticeSentAt)} · 审批：{fmtDateTime(so.approvedAt)} · 停水：{fmtDateTime(so.shutoffAt)} · 复水：{fmtDateTime(so.restoredAt)}
                  </div>
                </div>
              ))}
            </Card>
          </div>

          <div className="no-print">
            <AttachPanel bizType="cis_bill" bizId={bill.id} plantId={bill.plantId} canEdit={canEdit} title="佐证附件与影像留档" />
          </div>
        </div>
      )}
    </Drawer>
  )
}

function BillCalcModal({ plants, defaultPlantId, onClose, onDone }) {
  const tarSt = useLoad(() => biz.get('/t48-cis/tariffs', { status: 'active' }), [])
  const accSt = useLoad(() => biz.get('/t48-cis/cis-accounts', { keyword: '' }), [])
  const tariffs = tarSt.data?.list || []
  const accounts = accSt.data?.list || []
  const [selectedAccId, setSelectedAccId] = useState('')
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

  const pickAccount = accId => {
    setSelectedAccId(accId)
    if (!accId) return
    const acc = accounts.find(a => String(a.id) === String(accId))
    if (!acc) return
    setF(x => ({
      ...x,
      plantId: acc.plantId != null ? String(acc.plantId) : x.plantId,
      accountNo: acc.accountCode || x.accountNo,
      customerName: acc.customerName || x.customerName,
      meterNo: acc.meterCode || x.meterNo,
      prevReading: acc.lastReading != null ? String(acc.lastReading) : x.prevReading,
    }))
    setPreview(null)
    toast.ok(`已自动回填营业户档：${acc.accountCode || ''} ${acc.customerName || ''}`)
  }

  const doPreview = () => {
    const prev = Number(f.prevReading)
    const curr = Number(f.currReading)
    if (f.prevReading === '' || f.currReading === '' || !Number.isFinite(prev) || !Number.isFinite(curr)) {
      return window.alert('请填写有效的上期起度与本期止度')
    }
    run(() => biz.post('/t48-cis/bills/calculate', {
      accountNo: f.accountNo.trim(),
      period: f.period,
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

  return <Modal title="新建水费核算账单（自动联动多人口扩容）" onClose={onClose} width={660} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn icon="activity" loading={busy} onClick={doPreview}>实时阶梯试算</Btn>
    <Btn kind="pri" loading={busy} onClick={submit}>生成正式账单</Btn>
  </>}>
    <div className="biz-grid2">
      <Field label="从营业户档选择客户" full hint="选中后自动回填户号、户名、绑定水表号与上次抄见读数">
        <Select
          value={selectedAccId}
          onChange={pickAccount}
          all="手动输入或从现有营业户档快捷选择…"
          options={accounts.map(a => ({
            v: String(a.id),
            n: `${a.accountCode} · ${a.customerName}${a.meterCode ? `（表号 ${a.meterCode}${a.meterDnMm ? ` / DN${a.meterDnMm}` : ''}）` : ''}`,
          }))}
        />
      </Field>
      <Field label="营业片区 / 厂站" req><PlantSelect bizType="water_supply" plants={plants} all={false} value={f.plantId} onChange={v => set('plantId', v)} /></Field>
      <Field label="水价方案" req>
        <Select value={f.planCode} onChange={v => { set('planCode', v); setPreview(null) }}
          options={tariffs.map(t => ({ v: t.planCode, n: `${t.planCode} · ${CAT_NAME[t.userCategory] || t.userCategory}` }))} />
      </Field>
      <Field label="供水户号" req hint="填写已核准扩容户号可试算扩容后阶梯"><Input value={f.accountNo} onChange={v => set('accountNo', v)} placeholder="如 KH-GS-126508" /></Field>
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
        {preview.popExpandedM3 > 0 && (
          <div style={{ marginBottom: 8, padding: '6px 10px', borderRadius: 6, background: '#ecfdf5', color: '#065f46', fontSize: 12 }}>
            <b>已触发多人口扩容：</b>{preview.popExpandNote}
          </div>
        )}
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
      k: 'limits', t: '阶梯分档上限', w: 155,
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
        <span className="biz-muted" style={{ fontSize: 13 }}>发改委政策：居民三阶梯仅对基本水价执行 1:1.5:3 累进；5 口及以上合表/多人口户核准后月增 5m³/人一二阶梯基数。</span>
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
      <Field label="方案名称" req full><Input value={f.planName} onChange={v => set('planName', v)} placeholder="如 苏州市居民生活用水阶梯水价" /></Field>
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

// ---------------------------------------------------------------- 多人口/合表户阶梯扩容核定 Tab

function PopExpansionTab({ plants, plantId, canEdit, canApprove, onChanged }) {
  const [page, setPage] = useState(1)
  const [status, setStatus] = useState('')
  const [q, setQ] = useState('')
  const [showAdd, setShowAdd] = useState(false)
  const [reviewRow, setReviewRow] = useState(null)

  const st = useLoad(() => biz.get('/t48-cis/pop-expansions', { plantId, status, q, page, size: PAGE_SIZE }), [plantId, status, q, page])
  const rows = st.data?.list || []

  const columns = [
    {
      k: 'appCode', t: '申请编号 / 片区', w: 170,
      r: r => <div><div style={{ fontWeight: 600, ...NUM_STYLE }}>{r.appCode}</div><div className="biz-muted" style={{ fontSize: 12 }}>{r.plantName || '--'}</div></div>,
    },
    {
      k: 'customerName', t: '供水户名 / 户号', w: 230,
      r: r => <div><div style={{ fontWeight: 500 }}>{r.customerName}</div><div className="biz-muted" style={{ fontSize: 12, ...NUM_STYLE }}>{r.accountNo}</div></div>,
    },
    {
      k: 'populationCount', t: '核定人口 / 扩容基数', w: 185,
      r: r => <div style={NUM_STYLE}>
        <div><b>{r.populationCount} 人</b>（超标准 +{r.extraPeople} 人）</div>
        <Tag c="green">一二阶梯 +{fmtN(r.extraM3PerMonth, 0)} m³/月</Tag>
      </div>,
    },
    {
      k: 'voucher', t: '核验凭证 / 有效期', w: 205,
      r: r => <div style={{ fontSize: 12, ...NUM_STYLE }}>
        <div>{r.idProofVoucher}</div>
        <div className="biz-muted">{r.validFrom} 至 {r.validUntil}</div>
      </div>,
    },
    {
      k: 'status', t: '状态 / 经办人', w: 160,
      r: r => {
        const s = POP_STATUS[r.status] || ['gray', r.status]
        return <div>
          <Tag c={s[0]} dot>{s[1]}</Tag>
          <div className="biz-muted" style={{ fontSize: 11, marginTop: 2 }}>申:{r.applicantName || '--'} · 核:{r.approverName || '--'}</div>
        </div>
      },
    },
    {
      k: 'op', t: '操作', w: 125, fixed: 'right',
      r: r => r.status === 'submitted' && canApprove
        ? <Btn sm kind="pri" onClick={() => setReviewRow(r)}>复核审批</Btn>
        : <span className="biz-muted" style={{ fontSize: 12 }}>{r.note ? r.note.slice(0, 12) : '--'}</span>,
    },
  ]

  return <>
    <div className="biz-alert" style={{ marginBottom: 12, background: '#ecfdf5', borderColor: '#a7f3d0', color: '#065f46', fontSize: 13 }}>
      <BizIcon n="users" s={14} c="#059669" style={{ verticalAlign: -2, marginRight: 6 }} />
      <b>多人口阶梯扩容政策：</b>标准 4 口之家执行基础阶梯上限；第 5 口起每增 1 人月增 <b>5 m³</b> 一、二阶梯水量上限。核准生效后，出账计算自动联动扩容。
    </div>
    <Card flush>
      <FilterBar right={<>
        <Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>
        {canEdit && <Btn sm kind="pri" icon="plus" onClick={() => setShowAdd(true)}>申报多人口扩容</Btn>}
      </>}>
        <Select value={status} onChange={v => { setStatus(v); setPage(1) }} all="全部状态"
          options={Object.entries(POP_STATUS).map(([v, x]) => ({ v, n: x[1] }))} />
        <Search value={q} onChange={v => { setQ(v); setPage(1) }} placeholder="申请单号 / 户号 / 凭证号" />
      </FilterBar>
      <Table columns={columns} rows={rows} loading={st.loading} empty="暂无多人口阶梯扩容申请" />
      <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />
    </Card>

    {showAdd && <PopAddModal plants={plants} defaultPlantId={plantId} onClose={() => setShowAdd(false)} onDone={() => { setShowAdd(false); st.reload(); onChanged() }} />}
    {reviewRow && <PopReviewModal row={reviewRow} onClose={() => setReviewRow(null)} onDone={() => { setReviewRow(null); st.reload(); onChanged() }} />}
  </>
}

function PopAddModal({ plants, defaultPlantId, onClose, onDone }) {
  const [f, setF] = useState({
    plantId: defaultPlantId || (plants[0] ? String(plants[0].id) : ''),
    accountNo: '', customerName: '', populationCount: '5', idProofVoucher: '',
    validFrom: today(), validUntil: `${Number(today().slice(0, 4)) + 2}${today().slice(4)}`,
    applicantName: '', note: '',
  })
  const [run, busy] = useAct()
  const set = (k, v) => setF(x => ({ ...x, [k]: v }))
  const popNum = Number(f.populationCount)
  const extraM3 = Number.isFinite(popNum) && popNum >= 5 ? (popNum - 4) * 5 : 0

  const submit = () => {
    run(() => biz.post('/t48-cis/pop-expansions', {
      ...f,
      plantId: Number(f.plantId),
      populationCount: Number(f.populationCount),
    }), '多人口扩容申请已提交').then(res => { if (res) onDone() })
  }

  return <Modal title="申报多人口 / 合表户阶梯扩容" onClose={onClose} width={560} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={submit}>提交核定申请</Btn>
  </>}>
    <div className="biz-grid2">
      <Field label="营业片区 / 厂站" req><PlantSelect bizType="water_supply" plants={plants} all={false} value={f.plantId} onChange={v => set('plantId', v)} /></Field>
      <Field label="供水户号" req><Input value={f.accountNo} onChange={v => set('accountNo', v)} placeholder="如 KH-GS-126508" /></Field>
      <Field label="客户名称" req full><Input value={f.customerName} onChange={v => set('customerName', v)} /></Field>
      <Field label="核定常住人口 (须 ≥ 5)" req hint={extraM3 > 0 ? `自动计算：一二阶梯各月增 +${extraM3} m³` : '少于 5 人不可扩容'}>
        <Input type="number" value={f.populationCount} onChange={v => set('populationCount', v)} />
      </Field>
      <Field label="户口本/居住证核验编号" req><Input value={f.idProofVoucher} onChange={v => set('idProofVoucher', v)} placeholder="如 HKB-SZGS-320508-9901" /></Field>
      <Field label="生效起始日" req><Input type="date" value={f.validFrom} onChange={v => set('validFrom', v)} /></Field>
      <Field label="有效期截止日" req><Input type="date" value={f.validUntil} onChange={v => set('validUntil', v)} /></Field>
      <Field label="经办申请人（留空取当前用户）"><Input value={f.applicantName} onChange={v => set('applicantName', v)} /></Field>
      <Field label="核验备注" full><Area value={f.note} onChange={v => set('note', v)} rows={2} /></Field>
    </div>
  </Modal>
}

function PopReviewModal({ row, onClose, onDone }) {
  const [approverName, setApproverName] = useState('')
  const [note, setNote] = useState('')
  const [run, busy] = useAct()

  const doAction = act => {
    const label = act === 'approve' ? '已核准生效，出账自动联动扩容' : '已驳回多人口扩容申请'
    run(() => biz.post(`/t48-cis/pop-expansions/${row.id}/${act}`, {
      approverName: approverName.trim(),
      note: note.trim(),
    }), label).then(res => { if (res) onDone() })
  }

  return <Modal title={`复核多人口扩容 · ${row.appCode}`} onClose={onClose} width={500} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="danger" icon="xCircle" loading={busy} onClick={() => doAction('reject')}>驳回</Btn>
    <Btn kind="ok" icon="checkCircle" loading={busy} onClick={() => doAction('approve')}>核准生效</Btn>
  </>}>
    <div style={{ marginBottom: 12, fontSize: 13, lineHeight: 1.7 }}>
      <div>户名：<b>{row.customerName}</b>（{row.accountNo}）</div>
      <div>人口：<b>{row.populationCount} 人</b> · 月扩容：<b style={{ color: '#059669' }}>+{fmtN(row.extraM3PerMonth, 1)} m³/月</b></div>
      <div>原申请人：<b>{row.applicantName || '--'}</b>（审批人严禁与申请人相同）</div>
      <div>凭证编号：<b style={NUM_STYLE}>{row.idProofVoucher}</b></div>
    </div>
    <Field label="审批人姓名（留空取当前账号）"><Input value={approverName} onChange={setApproverName} placeholder="如 沈佳宁" /></Field>
    <Field label="复核意见"><Area value={note} onChange={setNote} rows={2} /></Field>
  </Modal>
}

// ---------------------------------------------------------------- 水费账单冲红、退补与暗漏减免审批 Tab

function BillAdjustmentsTab({ plantId, canEdit, canApprove, onChanged }) {
  const [page, setPage] = useState(1)
  const [status, setStatus] = useState('')
  const [adjType, setAdjType] = useState('')
  const [q, setQ] = useState('')
  const [showAdd, setShowAdd] = useState(false)
  const [reviewRow, setReviewRow] = useState(null)

  const st = useLoad(() => biz.get('/t48-cis/bill-adjustments', { plantId, status, adjType, q, page, size: PAGE_SIZE }), [plantId, status, adjType, q, page])
  const rows = st.data?.list || []

  const columns = [
    {
      k: 'adjCode', t: '调账单号 / 关联账单', w: 185,
      r: r => <div><div style={{ fontWeight: 600, ...NUM_STYLE }}>{r.adjCode}</div><div className="biz-muted" style={{ fontSize: 12, ...NUM_STYLE }}>{r.billCode} · {r.plantName || '--'}</div></div>,
    },
    {
      k: 'customerName', t: '客户 / 户号', w: 215,
      r: r => <div><div style={{ fontWeight: 500 }}>{r.customerName}</div><div className="biz-muted" style={{ fontSize: 12, ...NUM_STYLE }}>{r.accountNo}</div></div>,
    },
    {
      k: 'adjType', t: '调账类型 / 金额', w: 175,
      r: r => <div>
        <Tag c={ADJ_TYPE_COLOR[r.adjType] || 'gray'}>{ADJ_TYPE_MAP[r.adjType] || r.adjType}</Tag>
        <div style={{ fontWeight: 700, marginTop: 3, color: r.adjType === 'debit_supplement' ? '#d97706' : '#059669', ...NUM_STYLE }}>
          {r.adjType === 'debit_supplement' ? '+' : '-'}{fmtMoney(r.adjustAmount)}
        </div>
      </div>,
    },
    {
      k: 'evidenceNo', t: '佐证编号 / 原因说明', w: 245,
      r: r => <div style={{ fontSize: 12 }}>
        <div style={NUM_STYLE}><b>{r.evidenceNo}</b></div>
        <div className="biz-muted">{r.reasonDetail}</div>
      </div>,
    },
    {
      k: 'status', t: '状态 / 经办人', w: 155,
      r: r => {
        const s = ADJ_STATUS[r.status] || ['gray', r.status]
        return <div>
          <Tag c={s[0]} dot>{s[1]}</Tag>
          <div className="biz-muted" style={{ fontSize: 11, marginTop: 2 }}>申:{r.applicantName || '--'} · 审:{r.approverName || '--'}</div>
        </div>
      },
    },
    {
      k: 'op', t: '操作', w: 110, fixed: 'right',
      r: r => r.status === 'submitted' && canApprove
        ? <Btn sm kind="pri" onClick={() => setReviewRow(r)}>审批入账</Btn>
        : <span className="biz-muted" style={{ fontSize: 12 }}>{fmtDateTime(r.approvedAt)}</span>,
    },
  ]

  return <>
    <div className="biz-alert" style={{ marginBottom: 12, background: '#fff7ed', borderColor: '#fed7aa', color: '#9a3412', fontSize: 13 }}>
      <BizIcon n="shield" s={14} c="#c2410c" style={{ verticalAlign: -2, marginRight: 6 }} />
      <b>内控审批硬门禁：</b>所有冲红、错抄核减、表后暗漏减免与补收申请须附佐证编号；审批人与申请人严禁同人；核准通过后在数据库事务内原子更新关联账单应收/未收余额。
    </div>
    <Card flush>
      <FilterBar right={<>
        <Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>
        {canEdit && <Btn sm kind="pri" icon="plus" onClick={() => setShowAdd(true)}>发起冲红退补</Btn>}
      </>}>
        <Select value={status} onChange={v => { setStatus(v); setPage(1) }} all="全部状态"
          options={Object.entries(ADJ_STATUS).map(([v, x]) => ({ v, n: x[1] }))} />
        <Select value={adjType} onChange={v => { setAdjType(v); setPage(1) }} all="全部调账类型" options={ADJ_TYPES} />
        <Search value={q} onChange={v => { setQ(v); setPage(1) }} placeholder="调账单号 / 账单 / 佐证号" />
      </FilterBar>
      <Table columns={columns} rows={rows} loading={st.loading} empty="暂无冲红与退补调账记录" />
      <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />
    </Card>

    {showAdd && <AdjAddModal plantId={plantId} onClose={() => setShowAdd(false)} onDone={() => { setShowAdd(false); st.reload(); onChanged() }} />}
    {reviewRow && <AdjReviewModal row={reviewRow} onClose={() => setReviewRow(null)} onDone={() => { setReviewRow(null); st.reload(); onChanged() }} />}
  </>
}

function AdjAddModal({ plantId, onClose, onDone }) {
  const billSt = useLoad(() => biz.get('/t48-cis/bills', { plantId, size: 100 }), [plantId])
  const bills = billSt.data?.list || []
  const [f, setF] = useState({
    billId: '', adjType: 'credit_reduce', adjustYuan: '', evidenceNo: '', reasonDetail: '', applicantName: '',
  })
  const [run, busy] = useAct()
  const set = (k, v) => setF(x => ({ ...x, [k]: v }))

  const submit = () => {
    if (!f.billId) return window.alert('请选择需要调账的水费账单')
    run(() => biz.post('/t48-cis/bill-adjustments', {
      billId: Number(f.billId),
      adjType: f.adjType,
      adjustYuan: Number(f.adjustYuan),
      evidenceNo: f.evidenceNo.trim(),
      reasonDetail: f.reasonDetail.trim(),
      applicantName: f.applicantName.trim(),
    }), '冲红退补审批单已发起').then(res => { if (res) onDone() })
  }

  return <Modal title="发起水费账单冲红 / 退补调账申请" onClose={onClose} width={560} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={submit}>提交审批</Btn>
  </>}>
    <Field label="关联水费账单" req>
      <Select value={f.billId} onChange={v => set('billId', v)} all="请选择关联账单"
        options={bills.map(b => ({ v: String(b.id), n: `${b.billCode} · ${b.customerName}（应收 ¥${fmtN(b.totalAmount, 2)} / 未收 ¥${fmtN(b.unpaidAmount, 2)}）` }))} />
    </Field>
    <div className="biz-grid2">
      <Field label="调账类型" req><Select value={f.adjType} onChange={v => set('adjType', v)} options={ADJ_TYPES} /></Field>
      <Field label="调整金额 (元，填正数)" req><Input type="number" value={f.adjustYuan} onChange={v => set('adjustYuan', v)} placeholder="如 120.00" /></Field>
      <Field label="佐证凭证编号（照片/维修发票）" req><Input value={f.evidenceNo} onChange={v => set('evidenceNo', v)} placeholder="如 WX-SZGS-202612-099" /></Field>
      <Field label="申请人（留空取当前账号）"><Input value={f.applicantName} onChange={v => set('applicantName', v)} /></Field>
      <Field label="详细原因说明" req full><Area value={f.reasonDetail} onChange={v => set('reasonDetail', v)} rows={3} /></Field>
    </div>
  </Modal>
}

function AdjReviewModal({ row, onClose, onDone }) {
  const [approverName, setApproverName] = useState('')
  const [reviewNote, setReviewNote] = useState('')
  const [run, busy] = useAct()

  const doAction = act => {
    const label = act === 'approve' ? '调账审批通过，已原子更新关联账单金额' : '已驳回调账申请'
    run(() => biz.post(`/t48-cis/bill-adjustments/${row.id}/${act}`, {
      approverName: approverName.trim(),
      reviewNote: reviewNote.trim(),
    }), label).then(res => { if (res) onDone() })
  }

  return <Modal title={`审批冲红退补 · ${row.adjCode}`} onClose={onClose} width={500} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="danger" icon="xCircle" loading={busy} onClick={() => doAction('reject')}>驳回</Btn>
    <Btn kind="ok" icon="checkCircle" loading={busy} onClick={() => doAction('approve')}>批准并入账</Btn>
  </>}>
    <div style={{ marginBottom: 12, fontSize: 13, lineHeight: 1.7 }}>
      <div>关联账单：<b style={NUM_STYLE}>{row.billCode}</b> · 客户：<b>{row.customerName}</b></div>
      <div>调账类型：<Tag c={ADJ_TYPE_COLOR[row.adjType] || 'gray'}>{ADJ_TYPE_MAP[row.adjType] || row.adjType}</Tag> · 金额：<b style={NUM_STYLE}>{row.adjType === 'debit_supplement' ? '+' : '-'}{fmtMoney(row.adjustAmount)}</b></div>
      <div>原申请人：<b>{row.applicantName || '--'}</b>（严禁同人自审）</div>
      <div>原因：{row.reasonDetail}</div>
    </div>
    <Field label="审批人姓名（留空取当前账号）"><Input value={approverName} onChange={setApproverName} placeholder="如 沈佳宁" /></Field>
    <Field label="审批意见"><Area value={reviewNote} onChange={setReviewNote} rows={2} /></Field>
  </Modal>
}

// ---------------------------------------------------------------- 欠费催缴与停复水审批闭环 Tab

function ShutoffsTab({ plantId, canEdit, canApprove, focusId, onChanged }) {
  const [page, setPage] = useState(1)
  const [status, setStatus] = useState('')
  const [q, setQ] = useState('')
  const [showAdd, setShowAdd] = useState(false)
  const [approveRow, setApproveRow] = useState(null)
  const [restoreRow, setRestoreRow] = useState(null)
  const [timelineRow, setTimelineRow] = useState(null)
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
      k: 'flow', t: '4 步闭环进度', w: 265,
      r: r => <div style={{ minWidth: 235 }}>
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
      k: 'op', t: '操作', w: 185, fixed: 'right',
      r: r => <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
        <Btn sm kind="soft" icon="clock" onClick={() => setTimelineRow(r)}>时间线</Btn>
        {r.status === 'reminded' && canApprove && <Btn sm kind="pri" onClick={() => setApproveRow(r)}>审批</Btn>}
        {r.status === 'approved' && canEdit && <Btn sm kind="danger" loading={busy} onClick={() => doExec(r)}>停水</Btn>}
        {r.status === 'shutoff' && canEdit && <Btn sm kind="ok" onClick={() => setRestoreRow(r)}>复水</Btn>}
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
    {timelineRow && <ShutoffTimelineDrawer row={timelineRow} onClose={() => setTimelineRow(null)} />}
  </>
}

function ShutoffTimelineDrawer({ row, onClose }) {
  const items = [
    {
      title: '1. 欠费催告告知登记',
      time: fmtDateTime(row.noticeSentAt),
      done: !!row.noticeSentAt,
      active: row.status === 'reminded',
      desc: `渠道：${row.noticeChannel || '--'} · 申请人：${row.applicantName || '--'} · 原因：${row.shutoffReason || '--'}`,
    },
    {
      title: '2. 双人不相容审批',
      time: fmtDateTime(row.approvedAt),
      done: !!row.approvedAt,
      active: row.status === 'approved',
      desc: row.approverName ? `审批人：${row.approverName}（已校验红线与分离原则）` : '等待独立审批人复核（居民满 60 天 / 非居民满 30 天）',
    },
    {
      title: '3. 关阀停水与外勤工单联动',
      time: fmtDateTime(row.shutoffAt),
      done: !!row.shutoffAt,
      active: row.status === 'shutoff',
      desc: row.workOrderCode ? `执行人：${row.executorName || '--'} · 联动工单：${row.workOrderCode}` : '尚未派发外勤关阀停水工单',
    },
    {
      title: '4. 结清 / 分期协议核验复水',
      time: fmtDateTime(row.restoredAt),
      done: row.status === 'restored',
      active: false,
      desc: row.restoreBasis ? `复水依据：${row.restoreBasis}` : '待用户全额结清账单或签署经审批的分期协议后复水',
    },
  ]

  return (
    <Drawer
      title={`停复水全过程时间线 · ${row.orderCode}`}
      sub={`${row.customerName}（${row.accountNo}）· 关联账单 ${row.billCode}`}
      width={560}
      onClose={onClose}
    >
      <div style={{ marginBottom: 16 }}>
        <Steps items={SHUTOFF_STEPS.map(x => x.n)} cur={stepIdxOf(row.status)} finished={row.status === 'restored'} />
      </div>
      <Card title="闭环关键信息" icon="info" style={{ marginBottom: 14 }}>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(2, minmax(0, 1fr))', gap: 10, fontSize: 13 }}>
          <div><span className="biz-muted">用水性质：</span><Tag c={CAT_COLOR[row.userCategory] || 'gray'}>{CAT_NAME[row.userCategory] || row.userCategory}</Tag></div>
          <div><span className="biz-muted">逾期天数：</span><b style={{ color: '#dc2626', ...NUM_STYLE }}>{row.overdueDays} 天</b></div>
          <div><span className="biz-muted">欠费金额：</span><b style={{ color: '#dc2626', ...NUM_STYLE }}>{fmtMoney(row.arrearsAmount)}</b></div>
          <div><span className="biz-muted">当前状态：</span><Tag c={(SHUTOFF_STATUS[row.status] || ['gray'])[0]} dot>{(SHUTOFF_STATUS[row.status] || ['', row.status])[1]}</Tag></div>
        </div>
      </Card>
      <Card title="全过程流转时间线" icon="clock">
        <TimelineList items={items} />
      </Card>
    </Drawer>
  )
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
