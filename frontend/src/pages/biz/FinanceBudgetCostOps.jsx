// T48/T49：全面预算管理（逐笔明细与调剂审批）/ 吨水六维全成本（多期趋势与敏感性测算）/ 应收账龄与催收履历
import React, { useMemo, useState } from 'react'
import { exportCsv } from './ReportMonthly'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, BizIcon, askText,
  Card, Stat, Tag, Btn, Tabs, Table, Pager, Modal, Drawer,
  Field, Input, Area, Select, PlantSelect, Search, FilterBar,
  BizChart, fmtN, fmtT, today, thisMonth,
} from './kit'

const PAGE_SIZE = 10
const NUM_STYLE = { fontVariantNumeric: 'tabular-nums' }

const COST_CENTERS = ['制水生产', '污水运营', '管网养护', '泵站运行', '机关管理']
const BUDGET_CATS = ['电费', '药剂费', '人工成本', '维修大修', '污泥处置', '折旧摊销', '管理费']

const ALERT_META = {
  green: ['green', '绿灯受控 (<85%)'],
  yellow: ['orange', '黄灯预警 (85%-100%)'],
  red: ['red', '红灯超支 (>100%)'],
}

const TXN_TYPE_OPTS = [
  { v: 'expense', n: '实付支出' },
  { v: 'commit', n: '合同承诺' },
  { v: 'adjust_add', n: '预算追加' },
  { v: 'adjust_cut', n: '预算核减' },
]
const TXN_TYPE_META = {
  expense: ['blue', '实付支出'],
  commit: ['purple', '合同承诺'],
  adjust_add: ['orange', '预算追加'],
  adjust_cut: ['gray', '预算核减'],
}
const TXN_STATUS_META = {
  submitted: ['orange', '待审批'],
  approved: ['green', '已批准入账'],
  rejected: ['red', '已驳回'],
}

const PLANT_TYPE_META = {
  water_supply: ['aqua', '供水厂'],
  wwtp: ['blue', '污水厂'],
}

const COST_STATUS_META = {
  draft: ['gray', '暂估草稿'],
  confirmed: ['green', '已核定归档'],
}

const CUST_TYPES = [
  { v: 'gov_fiscal', n: '政府财政拨付' },
  { v: 'industrial', n: '工业企业' },
  { v: 'commercial', n: '商业综合体' },
  { v: 'resident_pool', n: '居民代收资金池' },
  { v: 'reclaimed', n: '再生水客户' },
]
const CUST_TYPE_NAME = Object.fromEntries(CUST_TYPES.map(x => [x.v, x.n]))

const AGING_BUCKETS = [
  { v: '0-30', n: '0-30天 (0%)' },
  { v: '31-90', n: '31-90天 (2%)' },
  { v: '91-180', n: '91-180天 (5%)' },
  { v: '181-365', n: '181-365天 (20%)' },
  { v: '365+', n: '365天以上 (50%)' },
]
const AGING_TIERS = [
  { bucket: '0-30', rate: 0 },
  { bucket: '31-90', rate: 2 },
  { bucket: '91-180', rate: 5 },
  { bucket: '181-365', rate: 20 },
  { bucket: '365+', rate: 50 },
]

const DUNNING_META = {
  normal: ['gray', '正常回款中'],
  reminded: ['blue', '已函告提醒'],
  escalated: ['orange', '升级督办催收'],
  legal: ['red', '法务介入'],
  settled: ['green', '已全额结清'],
}
const DUNNING_OPTS = [
  { v: 'reminded', n: '已函告提醒' },
  { v: 'escalated', n: '升级督办催收' },
  { v: 'legal', n: '法务介入' },
]

const ACTION_TYPE_OPTS = [
  { v: 'phone', n: '电话催收' },
  { v: 'letter', n: '书面函告' },
  { v: 'onsite', n: '上门催缴' },
  { v: 'lawyer', n: '律师函/法务' },
]
const ACTION_TYPE_META = {
  phone: ['blue', '电话催收', 'phone', '#1677ff'],
  letter: ['aqua', '书面函告', 'file', '#0891b2'],
  onsite: ['orange', '上门催缴', 'user', '#d97706'],
  lawyer: ['red', '律师函/法务', 'alert', '#dc2626'],
  collect: ['green', '实收回款', 'checkCircle', '#059669'],
}

function fmtVal(v, dec = 2) {
  if (v == null || v === '' || Number.isNaN(Number(v))) return '--'
  return fmtN(Number(v), dec)
}

function safeNum(v) {
  const n = Number(v)
  return Number.isFinite(n) ? n : 0
}

function parseNumStrict(raw) {
  const s = String(raw ?? '').trim()
  if (s === '') return null
  const n = Number(s)
  return Number.isFinite(n) ? n : NaN
}

function sortFocusTop(list, focusId) {
  if (!focusId || !Array.isArray(list) || !list.length) return list || []
  const hit = list.filter(x => Number(x?.id) === focusId)
  if (!hit.length) return list
  return [...hit, ...list.filter(x => Number(x?.id) !== focusId)]
}

function FocusBadge({ id, focusId }) {
  return focusId != null && Number(id) === focusId ? <Tag c="blue" dot>当前定位</Tag> : null
}

function tagOf(dict, code) {
  const item = dict[code] || ['gray', code || '--']
  return <Tag c={item[0]} dot>{item[1]}</Tag>
}

function BudgetMeter({ rate, alertLevel }) {
  const pct = Math.max(0, Math.min(120, safeNum(rate)))
  const barW = Math.min(100, (pct / 120) * 100)
  const color = alertLevel === 'red' ? '#ef4444' : alertLevel === 'yellow' ? '#f59e0b' : '#10b981'
  const warnLeft = (85 / 120) * 100
  const redLeft = (100 / 120) * 100
  return (
    <div style={{ position: 'relative', height: 10, background: '#e2e8f0', borderRadius: 5, overflow: 'visible', width: '100%' }}>
      <div style={{ width: `${barW}%`, height: '100%', background: color, borderRadius: 5, transition: 'width .25s ease' }} />
      <div title="85% 黄灯预警线" style={{ position: 'absolute', left: `${warnLeft}%`, top: -3, bottom: -3, width: 1.5, background: '#d97706' }} />
      <div title="100% 红灯控制线" style={{ position: 'absolute', left: `${redLeft}%`, top: -3, bottom: -3, width: 1.5, background: '#dc2626' }} />
    </div>
  )
}

export default function FinanceBudgetCostOps() {
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('finance.edit') || can('finance.approve')
  const canApprove = can('finance.approve')
  const [qs, setQs] = useQS()
  const rawTab = qs('tab')
  const tab = rawTab === 'unit-costs' ? 'unit-costs' : rawTab === 'ar-ledgers' ? 'ar-ledgers' : 'budgets'
  const rawFocus = Number(qs('id'))
  const focusId = Number.isFinite(rawFocus) && rawFocus > 0 ? rawFocus : null

  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const ov = useLoad(() => biz.get('/t48-budget-safety/overview', { plantId }), [plantId])
  const d = ov.data

  const budgetChartOpt = useMemo(() => {
    const items = d?.charts?.budgetExec || []
    if (!items.length) return null
    const sorted = [...items].slice(0, 10).reverse()
    return {
      tooltip: {
        trigger: 'axis',
        axisPointer: { type: 'shadow' },
        formatter: params => {
          const p = params?.[0]
          if (!p) return ''
          const row = sorted[p.dataIndex]
          return `${row.label} (${row.budgetCode})<br/>执行率：<b>${fmtVal(row.execRatePct, 2)}%</b><br/>已用+承诺：${fmtVal(row.usedWan)} / 预算 ${fmtVal(row.budgetWan)} 万元`
        },
      },
      legend: { show: false },
      grid: { left: 122, right: 34, top: 30, bottom: 26 },
      xAxis: { type: 'value', name: '%', max: v => Math.max(115, Math.ceil(v.max / 10) * 10) },
      yAxis: { type: 'category', data: sorted.map(x => x.label), axisLabel: { fontSize: 11 } },
      series: [{
        name: '预算执行率',
        type: 'bar',
        barMaxWidth: 18,
        data: sorted.map(x => ({
          value: x.execRatePct,
          itemStyle: {
            borderRadius: [0, 4, 4, 0],
            color: x.alertLevel === 'red' ? '#ef4444' : x.alertLevel === 'yellow' ? '#f59e0b' : '#10b981',
          },
        })),
        markLine: {
          silent: true,
          symbol: 'none',
          label: { formatter: '{b}', fontSize: 11 },
          data: [
            { xAxis: 85, name: '预警85%', lineStyle: { color: '#f59e0b', type: 'dashed' } },
            { xAxis: 100, name: '红线100%', lineStyle: { color: '#ef4444', type: 'dashed' } },
          ],
        },
      }],
    }
  }, [d])

  const secondChartOpt = useMemo(() => {
    if (tab === 'ar-ledgers') {
      const buckets = d?.charts?.arAging || []
      if (!buckets.length) return null
      return {
        tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
        legend: { top: 0, left: 'center' },
        grid: { left: 56, right: 24, top: 44, bottom: 28 },
        xAxis: { type: 'category', data: buckets.map(x => x.bucket + '天') },
        yAxis: { type: 'value', name: '万元' },
        series: [
          { name: '未收余额(万元)', type: 'bar', barMaxWidth: 28, itemStyle: { color: '#1677ff', borderRadius: [4, 4, 0, 0] }, data: buckets.map(x => x.outstandingWan) },
          { name: '坏账准备(万元)', type: 'bar', barMaxWidth: 28, itemStyle: { color: '#ef4444', borderRadius: [4, 4, 0, 0] }, data: buckets.map(x => x.provisionWan) },
        ],
      }
    }
    const bench = d?.charts?.unitCostBench || []
    if (!bench.length) return null
    return {
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      legend: { top: 0, left: 'center', textStyle: { fontSize: 11 } },
      grid: { left: 52, right: 20, top: 56, bottom: 28 },
      xAxis: { type: 'category', data: bench.map(x => x.plantName || `厂站${x.plantId}`) },
      yAxis: { type: 'value', name: '元/m³' },
      series: [
        { name: '电费', type: 'bar', stack: 'cost', barMaxWidth: 34, itemStyle: { color: '#1677ff' }, data: bench.map(x => x.power) },
        { name: '药剂费', type: 'bar', stack: 'cost', itemStyle: { color: '#0ea5e9' }, data: bench.map(x => x.chem) },
        { name: '人工成本', type: 'bar', stack: 'cost', itemStyle: { color: '#10b981' }, data: bench.map(x => x.labor) },
        { name: '维修大修', type: 'bar', stack: 'cost', itemStyle: { color: '#f59e0b' }, data: bench.map(x => x.maint) },
        { name: '污泥/原水', type: 'bar', stack: 'cost', itemStyle: { color: '#8b5cf6' }, data: bench.map(x => x.sludgeOrRaw) },
        { name: '折旧管理', type: 'bar', stack: 'cost', itemStyle: { color: '#64748b' }, data: bench.map(x => x.deprecAdmin) },
        { name: '标杆值', type: 'line', symbolSize: 8, itemStyle: { color: '#ef4444' }, lineStyle: { width: 2, type: 'dashed' }, data: bench.map(x => x.benchmarkYuan) },
      ],
    }
  }, [d, tab])

  const trendChartOpt = useMemo(() => {
    const items = d?.charts?.unitCostTrend || d?.unitCostTrend || []
    if (!items.length) return null
    return {
      tooltip: { trigger: 'axis' },
      legend: { top: 0, left: 'center', textStyle: { fontSize: 11 } },
      grid: { left: 54, right: 54, top: 48, bottom: 28 },
      xAxis: { type: 'category', data: items.map(x => x.period) },
      yAxis: [
        { type: 'value', name: '元/m³', scale: true },
        { type: 'value', name: '万m³', splitLine: { show: false } },
      ],
      series: [
        { name: '总水量(万m³)', type: 'bar', yAxisIndex: 1, barMaxWidth: 36, itemStyle: { color: 'rgba(14,165,233,0.22)', borderRadius: [4, 4, 0, 0] }, data: items.map(x => x.volumeWanM3) },
        { name: '加权吨水全成本', type: 'line', smooth: true, symbolSize: 8, itemStyle: { color: '#1677ff' }, lineStyle: { width: 2.5 }, data: items.map(x => x.unitCostYuan) },
        { name: '集团平均标杆', type: 'line', smooth: true, symbolSize: 7, itemStyle: { color: '#ef4444' }, lineStyle: { width: 2, type: 'dashed' }, data: items.map(x => x.benchmarkYuan) },
      ],
    }
  }, [d])

  const bud = d?.budget
  const uc = d?.unitCost
  const ar = d?.ar
  const execRateText = bud?.execRatePct == null ? '--' : fmtN(bud.execRatePct, 1)
  const avgUnitText = uc?.avgUnitYuan == null ? '--' : fmtN(uc.avgUnitYuan, 3)

  return <>
    {focusId != null && (
      <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, marginBottom: 12, background: '#eff6ff', borderColor: '#bfdbfe', color: '#1e3a8a' }}>
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          <BizIcon n="pin" s={15} c="#1677ff" />
          当前定位台账记录 <b>#{focusId}</b>
        </span>
        <Btn sm icon="x" onClick={() => setQs({ id: '' })}>清除定位</Btn>
      </div>
    )}

    <FilterBar
      style={{ marginBottom: 12 }}
      right={<Btn sm icon="refresh" onClick={ov.reload}>刷新总览</Btn>}
    >
      <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      <span className="biz-muted" style={{ fontSize: 12 }}>
        {bud ? `预算分布：绿灯 ${bud.greenCount ?? '--'} / 黄灯 ${bud.yellowCount ?? '--'} / 红灯 ${bud.redCount ?? '--'} · 待审调剂 ${bud.pendingTxns ?? '--'} 笔` : '加载预算分布中…'}
      </span>
    </FilterBar>

    <div className="biz-stats" style={{ marginBottom: 14, gridTemplateColumns: 'repeat(4, minmax(0, 1fr))' }}>
      <Stat
        k="年度预算总盘子"
        v={bud?.totalWan == null ? '--' : fmtN(bud.totalWan, 1)}
        unit={bud?.totalWan == null ? '' : '万元'}
        icon="money"
        tone="blue"
        sub={bud ? `已执行 ${fmtVal(bud.executedWan, 1)} / 承诺 ${fmtVal(bud.committedWan, 1)} 万` : '--'}
      />
      <Stat
        k="综合执行率 / 待审调剂"
        v={execRateText}
        unit={execRateText === '--' ? '' : '%'}
        icon="gauge"
        tone={bud?.redCount > 0 ? 'red' : bud?.yellowCount > 0 ? 'orange' : 'green'}
        color={bud?.redCount > 0 ? '#dc2626' : bud?.yellowCount > 0 ? '#d97706' : '#059669'}
        sub={bud ? `红灯 ${bud.redCount ?? '--'} 项 · 待审 ${bud.pendingTxns ?? '--'} 笔` : '--'}
      />
      <Stat
        k={`当期吨水均值 (${uc?.latestPeriod || '--'})`}
        v={avgUnitText}
        unit={avgUnitText === '--' ? '' : '元/m³'}
        icon="drop"
        tone="aqua"
        sub={uc ? `连续多期核算 ${uc.count ?? '--'} 条` : '--'}
      />
      <Stat
        k="应收未收 / 坏账准备"
        v={ar?.outstandingWan == null ? '--' : fmtN(ar.outstandingWan, 1)}
        unit={ar?.outstandingWan == null ? '' : '万元'}
        icon="alert"
        tone={ar?.badDebtProvisionWan > 0 ? 'orange' : 'green'}
        sub={ar ? `逾期 ${fmtVal(ar.overdueWan, 1)} 万 · 坏账计提 ${fmtVal(ar.badDebtProvisionWan, 2)} 万` : '--'}
      />
    </div>

    <div className="biz-grid2" style={{ marginBottom: 14 }}>
      <Card icon="chart" title="全面预算执行率红黄绿灯监控" sub="含已签合同承诺额 · 85% 预警 / 100% 红线">
        <BizChart option={budgetChartOpt} height={256} />
      </Card>
      <Card
        icon={tab === 'ar-ledgers' ? 'clock' : 'layers'}
        title={tab === 'ar-ledgers' ? '应收账龄分布与坏账准备计提' : '最新账期吨水六维成本构成对标'}
        sub={tab === 'ar-ledgers' ? '按账龄 0% / 2% / 5% / 20% / 50% 阶梯计提' : '万元/万m³ = 元/m³ · 虚线为集团标杆值'}
      >
        <BizChart option={secondChartOpt} height={256} />
      </Card>
    </div>

    {tab === 'unit-costs' && trendChartOpt && (
      <Card icon="trendUp" title="近 3 个月吨水全成本与处理水量综合走势" sub="集团合并加权口径 · 点击下方任意厂站核算行可打开交互式敏感性测算沙盘" style={{ marginBottom: 14 }}>
        <BizChart option={trendChartOpt} height={220} />
      </Card>
    )}

    <Tabs
      value={tab}
      onChange={t => setQs({ tab: t })}
      items={[
        { k: 'budgets', n: '全面预算与逐笔调剂', icon: 'target', c: (safeNum(bud?.redCount) + safeNum(bud?.pendingTxns)) > 0 ? (safeNum(bud?.redCount) + safeNum(bud?.pendingTxns)) : null },
        { k: 'unit-costs', n: '吨水六维成本与测算', icon: 'list' },
        { k: 'ar-ledgers', n: '应收账龄与催收履历', icon: 'money' },
      ]}
    />

    {tab === 'budgets' && (
      <BudgetsTab plants={plants} plantId={plantId} canEdit={canEdit} canApprove={canApprove} focusId={focusId} onChanged={ov.reload} />
    )}
    {tab === 'unit-costs' && (
      <UnitCostsTab plants={plants} plantId={plantId} canEdit={canEdit} canApprove={canApprove} focusId={focusId} onChanged={ov.reload} />
    )}
    {tab === 'ar-ledgers' && (
      <ArLedgersTab plants={plants} plantId={plantId} canEdit={canEdit} focusId={focusId} onChanged={ov.reload} />
    )}
  </>
}

// ========================================================================= 1. 全面预算与逐笔调剂审批

function BudgetsTab({ plants, plantId, canEdit, canApprove, focusId, onChanged }) {
  const [alertLevel, setAlertLevel] = useState('')
  const [costCenter, setCostCenter] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [createOpen, setCreateOpen] = useState(false)
  const [expRow, setExpRow] = useState(null)
  const [detailId, setDetailId] = useState(null)
  const [detailTick, setDetailTick] = useState(0)
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t48-budget-safety/budgets', { plantId, alertLevel, costCenter, kw, page, size: PAGE_SIZE }),
    [plantId, alertLevel, costCenter, kw, page]
  )
  const rows = useMemo(() => sortFocusTop(st.data?.list || [], focusId), [st.data, focusId])

  const exportRows = () => {
    if (!rows.length) return
    exportCsv(
      `全面预算执行台账_第${page}页.csv`,
      ['预算编码', '厂站', '年度', '成本中心', '科目', '年度预算(万元)', '已执行(万元)', '已承诺(万元)', '执行率(%)', '预警灯', '责任人', '状态', '备注'],
      rows.map(r => [
        r.budgetCode, r.plantName, r.budgetYear, r.costCenter, r.category,
        r.annualBudgetWan, r.executedWan, r.committedWan, r.execRatePct,
        ALERT_META[r.alertLevel]?.[1] || r.alertLevel, r.ownerName, r.status === 'locked' ? '已锁定' : '执行中', r.note || '',
      ])
    )
  }

  return <>
    <Card
      flush
      title="厂站全面预算执行明细"
      sub="点击任意行打开逐笔支出与预算追加/核减审批抽屉"
      ext={<>
        <Btn sm icon="file" onClick={exportRows} disabled={!rows.length}>导出 CSV</Btn>
        {canEdit && <Btn sm kind="pri" icon="plus" onClick={() => setCreateOpen(true)}>新建预算</Btn>}
      </>}
    >
      <div style={{ padding: '10px 14px 0' }}>
        <FilterBar right={<Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>}>
          <Select value={costCenter} onChange={v => { setPage(1); setCostCenter(v) }} all="全部成本中心" options={COST_CENTERS} />
          <Select value={alertLevel} onChange={v => { setPage(1); setAlertLevel(v) }} all="全部预警灯"
            options={[{ v: 'red', n: '红灯超支' }, { v: 'yellow', n: '黄灯预警' }, { v: 'green', n: '绿灯受控' }]} />
          <Search value={kw} onChange={v => { setPage(1); setKw(v) }} placeholder="编码/责任人/备注" />
        </FilterBar>
      </div>
      <Table
        loading={st.loading}
        rows={rows}
        onRow={r => setDetailId(r.id)}
        empty="暂无全面预算记录"
        columns={[
          { k: 'budgetCode', t: '预算编码', w: 150, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><b style={NUM_STYLE}>{r.budgetCode}</b><FocusBadge id={r.id} focusId={focusId} /></div> },
          { k: 'plantName', t: '厂站', w: 106, r: r => r.plantName || '--' },
          { k: 'costCenter', t: '成本中心 / 科目', w: 150, r: r => <span>{r.costCenter} <span className="biz-muted">· {r.category}</span></span> },
          { k: 'annualBudgetWan', t: '年度预算(万)', w: 105, num: true, r: r => fmtVal(r.annualBudgetWan) },
          { k: 'executedWan', t: '已执行(万)', w: 96, num: true, r: r => fmtVal(r.executedWan) },
          { k: 'committedWan', t: '已承诺(万)', w: 96, num: true, r: r => fmtVal(r.committedWan) },
          {
            k: 'execRatePct', t: '执行率 / 灯号', w: 160, r: r => (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6 }}>
                  <span style={{ ...NUM_STYLE, fontWeight: 600, color: r.alertLevel === 'red' ? '#dc2626' : r.alertLevel === 'yellow' ? '#d97706' : '#059669' }}>
                    {fmtVal(r.execRatePct, 2)}%
                  </span>
                  {tagOf(ALERT_META, r.alertLevel)}
                </div>
                <BudgetMeter rate={r.execRatePct} alertLevel={r.alertLevel} />
              </div>
            ),
          },
          { k: 'ownerName', t: '责任人', w: 80, r: r => r.ownerName || '--' },
          { k: 'status', t: '状态', w: 82, r: r => r.status === 'locked' ? <Tag c="gray" icon="lock">已锁定</Tag> : <Tag c="blue">执行中</Tag> },
          {
            k: 'op', t: '操作', w: 175, fixed: 'right', r: r => (
              <div style={{ display: 'flex', gap: 6 }} onClick={e => e.stopPropagation()}>
                <Btn sm icon="eye" onClick={() => setDetailId(r.id)}>明细/调剂</Btn>
                {canEdit && r.status !== 'locked' && <Btn sm kind="pri" onClick={() => setExpRow(r)}>登记</Btn>}
              </div>
            ),
          },
        ]}
      />
      <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />
    </Card>

    {createOpen && (
      <BudgetCreateModal
        plants={plants}
        busy={busy}
        onClose={() => setCreateOpen(false)}
        onSubmit={body => run(() => biz.post('/t48-budget-safety/budgets', body), '预算条目已创建').then(x => {
          if (x) { setCreateOpen(false); st.reload(); onChanged() }
        })}
      />
    )}

    {expRow && (
      <BudgetExpenseModal
        row={expRow}
        busy={busy}
        onClose={() => setExpRow(null)}
        onSubmit={body => run(() => biz.post(`/t48-budget-safety/budgets/${expRow.id}/expense`, body), '发生额已登记并重算预警灯').then(x => {
          if (x) { setExpRow(null); st.reload(); setDetailTick(t => t + 1); onChanged() }
        })}
      />
    )}

    {detailId != null && (
      <BudgetDetailDrawer
        budgetId={detailId}
        reloadTick={detailTick}
        canEdit={canEdit}
        canApprove={canApprove}
        onClose={() => setDetailId(null)}
        onChanged={() => { st.reload(); onChanged() }}
      />
    )}
  </>
}

function BudgetDetailDrawer({ budgetId, reloadTick, canEdit, canApprove, onClose, onChanged }) {
  const det = useLoad(() => biz.get(`/t48-budget-safety/budgets/${budgetId}/detail`), [budgetId, reloadTick])
  const [run, busy] = useAct()
  const [showForm, setShowForm] = useState(false)
  const [form, setForm] = useState({
    txnType: 'adjust_add',
    amountWan: '',
    refDocNo: '',
    txnDate: today(),
    summary: '',
  })

  const b = det.data?.budget
  const txns = det.data?.txns || []
  const sum = det.data?.summary
  const remaining = det.data?.remainingWan

  const submitTxn = () => {
    const amt = parseNumStrict(form.amountWan)
    if (amt == null || !Number.isFinite(amt) || amt <= 0) return window.alert('金额须大于 0（万元）')
    if (!form.summary.trim()) return window.alert('请填写业务摘要或追加/核减理由')
    run(
      () => biz.post('/t48-budget-safety/budget-txns', {
        budgetId,
        txnType: form.txnType,
        amountWan: amt,
        refDocNo: form.refDocNo.trim(),
        txnDate: form.txnDate,
        summary: form.summary.trim(),
      }),
      '申请单已提交，等待异人审批'
    ).then(x => {
      if (x) {
        setShowForm(false)
        setForm({ txnType: 'adjust_add', amountWan: '', refDocNo: '', txnDate: today(), summary: '' })
        det.reload()
        onChanged()
      }
    })
  }

  const approveTxn = async t => {
    const note = await askText(`批准单据 ${t.txnCode}（${TXN_TYPE_META[t.txnType]?.[1]} ${fmtVal(t.amountWan)} 万）`, {
      placeholder: '审核意见（选填），确认后将原子更新主表预算与红黄绿灯',
      okText: '确认批准',
    })
    if (note === null) return
    run(
      () => biz.post(`/t48-budget-safety/budget-txns/${t.id}/approve`, { reviewNote: note || '审核通过，已同步更新年度预算台账' }),
      '审批通过并已原子更新预算主表'
    ).then(x => {
      if (x) { det.reload(); onChanged() }
    })
  }

  const rejectTxn = async t => {
    const note = await askText(`驳回单据 ${t.txnCode}`, {
      required: true,
      danger: true,
      placeholder: '必填：请填写驳回理由',
      okText: '确认驳回',
    })
    if (!note) return
    run(
      () => biz.post(`/t48-budget-safety/budget-txns/${t.id}/reject`, { reviewNote: note }),
      '已驳回该预算申请单'
    ).then(x => {
      if (x) { det.reload(); onChanged() }
    })
  }

  return (
    <Drawer
      width={800}
      title={b ? `预算执行明细 & 调剂审批 · ${b.budgetCode}` : '预算执行明细加载中…'}
      sub={b ? `${b.plantName || '--'} · ${b.budgetYear}年 · ${b.costCenter} / ${b.category} · 责任人：${b.ownerName || '--'}` : ''}
      onClose={onClose}
      ext={b && canEdit && b.status !== 'locked' && (
        <Btn sm kind="pri" icon="plus" onClick={() => setShowForm(s => !s)}>
          {showForm ? '收起申请表单' : '发起支出/预算追加'}
        </Btn>
      )}
    >
      {det.loading && !b ? (
        <div className="biz-loading">正在读取预算详情与审批流水…</div>
      ) : b ? <>
        <div style={{ background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: 10, padding: 14, marginBottom: 14 }}>
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 8 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
              <b style={{ fontSize: 15 }}>执行进度与红黄绿灯管控</b>
              {tagOf(ALERT_META, b.alertLevel)}
              {b.status === 'locked' && <Tag c="gray" icon="lock">已锁定</Tag>}
            </div>
            <span style={{ ...NUM_STYLE, fontSize: 18, fontWeight: 700, color: b.alertLevel === 'red' ? '#dc2626' : b.alertLevel === 'yellow' ? '#d97706' : '#059669' }}>
              {fmtVal(b.execRatePct, 2)}%
            </span>
          </div>
          <BudgetMeter rate={b.execRatePct} alertLevel={b.alertLevel} />
          <div className="biz-stats" style={{ marginTop: 14, gridTemplateColumns: 'repeat(4, minmax(0, 1fr))' }}>
            <div style={{ background: '#fff', padding: '10px 12px', borderRadius: 8, border: '1px solid #e6ecf5' }}>
              <div className="biz-muted" style={{ fontSize: 11 }}>年度预算(万)</div>
              <div style={{ ...NUM_STYLE, fontSize: 18, fontWeight: 700 }}>{fmtVal(b.annualBudgetWan)}</div>
            </div>
            <div style={{ background: '#fff', padding: '10px 12px', borderRadius: 8, border: '1px solid #e6ecf5' }}>
              <div className="biz-muted" style={{ fontSize: 11 }}>实付已执行(万)</div>
              <div style={{ ...NUM_STYLE, fontSize: 18, fontWeight: 700, color: '#1677ff' }}>{fmtVal(b.executedWan)}</div>
            </div>
            <div style={{ background: '#fff', padding: '10px 12px', borderRadius: 8, border: '1px solid #e6ecf5' }}>
              <div className="biz-muted" style={{ fontSize: 11 }}>合同已承诺(万)</div>
              <div style={{ ...NUM_STYLE, fontSize: 18, fontWeight: 700, color: '#7c3aed' }}>{fmtVal(b.committedWan)}</div>
            </div>
            <div style={{ background: '#fff', padding: '10px 12px', borderRadius: 8, border: '1px solid #e6ecf5' }}>
              <div className="biz-muted" style={{ fontSize: 11 }}>剩余可用(万)</div>
              <div style={{ ...NUM_STYLE, fontSize: 18, fontWeight: 700, color: safeNum(remaining) < 0 ? '#dc2626' : '#059669' }}>{fmtVal(remaining)}</div>
            </div>
          </div>
          {b.note && (
            <div className="biz-muted" style={{ fontSize: 12, marginTop: 10 }}>
              编制说明 / 管控备注：{b.note}
            </div>
          )}
        </div>

        {showForm && (
          <Card icon="plus" title="发起逐笔支出 / 合同承诺 / 预算追加核减申请" sub="审批人须与申请人异人" style={{ marginBottom: 14 }}>
            <div className="biz-form biz-two">
              <Field label="单据类型" req>
                <Select value={form.txnType} onChange={v => setForm(x => ({ ...x, txnType: v }))} options={TXN_TYPE_OPTS} />
              </Field>
              <Field label="发生金额(万元)" req>
                <Input type="number" step="0.01" value={form.amountWan} onChange={v => setForm(x => ({ ...x, amountWan: v }))} placeholder="> 0" />
              </Field>
              <Field label="关联合同/报销单号">
                <Input value={form.refDocNo} onChange={v => setForm(x => ({ ...x, refDocNo: v }))} placeholder="如：SQ-TJ-2026-03" />
              </Field>
              <Field label="业务日期" req>
                <Input type="date" value={form.txnDate} onChange={v => setForm(x => ({ ...x, txnDate: v }))} />
              </Field>
              <Field label="业务摘要 / 调剂理由" req full>
                <Area rows={2} value={form.summary} onChange={v => setForm(x => ({ ...x, summary: v }))} placeholder="必填：说明支出用途、合同依据或追加/核减必要性" />
              </Field>
            </div>
            <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8, marginTop: 10 }}>
              <Btn onClick={() => setShowForm(false)}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitTxn}>提交申请</Btn>
            </div>
          </Card>
        )}

        <Card
          flush
          icon="list"
          title={`逐笔执行与调剂流水 (${txns.length} 笔)`}
          sub={sum ? `待审 ${sum.pendingCount} 笔 · 已批支出 ${fmtVal(sum.approvedExpense)} 万 · 已批追加 ${fmtVal(sum.approvedAdd)} 万` : ''}
        >
          <Table
            rows={txns}
            empty="暂无逐笔预算流水，可点击右上角「发起支出/预算追加」"
            columns={[
              { k: 'txnCode', t: '单号 / 日期', w: 145, r: t => <div><b style={NUM_STYLE}>{t.txnCode}</b><div className="biz-muted" style={{ fontSize: 11 }}>{t.txnDate}</div></div> },
              { k: 'txnType', t: '类型', w: 88, r: t => tagOf(TXN_TYPE_META, t.txnType) },
              { k: 'amountWan', t: '金额(万)', w: 84, num: true, r: t => <b style={{ ...NUM_STYLE, color: t.txnType === 'adjust_add' ? '#059669' : t.txnType === 'adjust_cut' ? '#64748b' : '#0f172a' }}>{t.txnType === 'adjust_add' ? '+' : t.txnType === 'adjust_cut' ? '-' : ''}{fmtVal(t.amountWan)}</b> },
              { k: 'summary', t: '摘要 / 关联合同', w: 190, r: t => <div><div style={{ fontSize: 12 }}>{t.summary}</div>{t.refDocNo && <div className="biz-muted" style={{ fontSize: 11 }}>单据：{t.refDocNo}</div>}</div> },
              { k: 'applicantName', t: '申请 / 审批人', w: 105, r: t => <div style={{ fontSize: 12 }}><div>申：{t.applicantName || '--'}</div><div className="biz-muted">审：{t.approverName || '--'}</div></div> },
              { k: 'txnStatus', t: '状态 / 意见', w: 110, r: t => <div>{tagOf(TXN_STATUS_META, t.txnStatus)}{t.reviewNote && <div className="biz-muted" style={{ fontSize: 11, marginTop: 2 }}>{t.reviewNote}</div>}</div> },
              {
                k: 'op', t: '审批', w: 112, fixed: 'right', r: t => t.txnStatus === 'submitted' && canApprove ? (
                  <div style={{ display: 'flex', gap: 4 }}>
                    <Btn sm kind="ok" disabled={busy} onClick={() => approveTxn(t)}>批准</Btn>
                    <Btn sm kind="danger" disabled={busy} onClick={() => rejectTxn(t)}>驳回</Btn>
                  </div>
                ) : <span className="biz-muted" style={{ fontSize: 12 }}>{t.txnStatus === 'submitted' ? '待审' : '已办结'}</span>,
              },
            ]}
          />
        </Card>
      </> : <div className="biz-alert biz-err">{det.error || '未能加载预算详情'}</div>}
    </Drawer>
  )
}

function BudgetCreateModal({ plants, busy, onClose, onSubmit }) {
  const [f, setF] = useState({
    plantId: plants[0] ? String(plants[0].id) : '',
    budgetYear: String(new Date().getFullYear()),
    costCenter: COST_CENTERS[1],
    category: BUDGET_CATS[0],
    annualBudgetWan: '',
    executedWan: '0',
    committedWan: '0',
    ownerName: '',
    note: '',
  })
  const save = () => {
    const budget = parseNumStrict(f.annualBudgetWan)
    const exec = parseNumStrict(f.executedWan)
    const comm = parseNumStrict(f.committedWan)
    if (!f.plantId) return window.alert('请选择厂站')
    if (budget == null || !Number.isFinite(budget) || budget <= 0) return window.alert('年度预算金额须大于 0')
    if (!Number.isFinite(exec) || exec < 0 || !Number.isFinite(comm) || comm < 0) return window.alert('已执行与已承诺金额不得为负数')
    const rate = (exec + comm) / budget * 100
    if (rate > 100 && !f.note.trim()) return window.alert('执行率超过 100%（红灯），必须在备注中填写超支原因')
    onSubmit({
      plantId: Number(f.plantId),
      budgetYear: Number(f.budgetYear),
      costCenter: f.costCenter,
      category: f.category,
      annualBudgetWan: budget,
      executedWan: exec,
      committedWan: comm,
      ownerName: f.ownerName.trim(),
      note: f.note.trim(),
    })
  }
  return <Modal title="新建全面预算条目" onClose={onClose} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={save}>确认创建</Btn>
  </>}>
    <div className="biz-form biz-two">
      <Field label="所属厂站" req><PlantSelect plants={plants} all={false} value={f.plantId} onChange={v => setF(x => ({ ...x, plantId: v }))} /></Field>
      <Field label="预算年度" req><Input type="number" value={f.budgetYear} onChange={v => setF(x => ({ ...x, budgetYear: v }))} /></Field>
      <Field label="成本中心" req><Select value={f.costCenter} onChange={v => setF(x => ({ ...x, costCenter: v }))} options={COST_CENTERS} /></Field>
      <Field label="预算科目" req><Select value={f.category} onChange={v => setF(x => ({ ...x, category: v }))} options={BUDGET_CATS} /></Field>
      <Field label="年度预算(万元)" req><Input type="number" step="0.01" value={f.annualBudgetWan} onChange={v => setF(x => ({ ...x, annualBudgetWan: v }))} /></Field>
      <Field label="责任人"><Input value={f.ownerName} onChange={v => setF(x => ({ ...x, ownerName: v }))} placeholder="如：陈志远" /></Field>
      <Field label="已执行金额(万元)"><Input type="number" step="0.01" value={f.executedWan} onChange={v => setF(x => ({ ...x, executedWan: v }))} /></Field>
      <Field label="已承诺金额(万元)"><Input type="number" step="0.01" value={f.committedWan} onChange={v => setF(x => ({ ...x, committedWan: v }))} /></Field>
      <Field label="编制说明 / 超支原因" full><Area value={f.note} onChange={v => setF(x => ({ ...x, note: v }))} placeholder="若初始执行率 > 100% 必须填写超支原因" /></Field>
    </div>
  </Modal>
}

function BudgetExpenseModal({ row, busy, onClose, onSubmit }) {
  const [execDelta, setExecDelta] = useState('')
  const [commDelta, setCommDelta] = useState('')
  const [note, setNote] = useState('')

  const eVal = parseNumStrict(execDelta)
  const cVal = parseNumStrict(commDelta)
  const addE = eVal != null && Number.isFinite(eVal) ? eVal : 0
  const addC = cVal != null && Number.isFinite(cVal) ? cVal : 0
  const previewRate = row.annualBudgetWan > 0
    ? ((row.executedWan + addE + row.committedWan + addC) / row.annualBudgetWan) * 100
    : null
  const isRed = previewRate != null && previewRate > 100

  const save = () => {
    if (eVal != null && (!Number.isFinite(eVal) || eVal < 0)) return window.alert('新增实际发生额不得为负数')
    if (cVal != null && !Number.isFinite(cVal)) return window.alert('新增承诺金额须为有效数字')
    if (addE === 0 && addC === 0) return window.alert('请至少填写一项非零金额')
    if (isRed && !note.trim()) return window.alert('录入后将触发超支红灯（>100%），必须填写超支原因！')
    onSubmit({ executedDeltaWan: addE, committedDeltaWan: addC, note: note.trim() })
  }

  return <Modal title={`录入预算发生额 · ${row.budgetCode}`} onClose={onClose} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind={isRed ? 'danger' : 'pri'} loading={busy} onClick={save}>{isRed ? '超支登记（红灯）' : '确认录入'}</Btn>
  </>}>
    <div className="biz-alert" style={{ marginBottom: 12, background: isRed ? '#fef2f2' : '#f8fafc', borderColor: isRed ? '#fecaca' : '#e2e8f0', color: isRed ? '#991b1b' : '#334155' }}>
      当前预算 <b>{fmtVal(row.annualBudgetWan)}</b> 万 · 已执行 {fmtVal(row.executedWan)} 万 · 已承诺 {fmtVal(row.committedWan)} 万<br />
      录入后预计执行率：<b style={NUM_STYLE}>{previewRate == null ? '--' : `${previewRate.toFixed(2)}%`}</b>
      {isRed && <span style={{ marginLeft: 8, fontWeight: 600 }}>⚠ 将触发红灯超支拦截，请务必填写超支原因</span>}
    </div>
    <div className="biz-form biz-two">
      <Field label="新增实际发生额(万元)"><Input type="number" step="0.01" value={execDelta} onChange={setExecDelta} placeholder=">= 0" /></Field>
      <Field label="新增/冲减承诺额(万元)" hint="转实际发生时可填负数冲减"><Input type="number" step="0.01" value={commDelta} onChange={setCommDelta} placeholder="可为负以冲减待付" /></Field>
      <Field label="业务摘要 / 超支原因" req={isRed} full>
        <Area value={note} onChange={setNote} placeholder={isRed ? '必填：请说明超支原因与后续管控措施' : '选填：单据号或说明'} />
      </Field>
    </div>
  </Modal>
}

// ========================================================================= 2. 吨水六维全成本与交互式敏感性测算

function UnitCostsTab({ plants, plantId, canEdit, canApprove, focusId, onChanged }) {
  const [plantType, setPlantType] = useState('')
  const [status, setStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [editRow, setEditRow] = useState(null)
  const [detailId, setDetailId] = useState(null)
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t48-budget-safety/unit-costs', { plantId, plantType, status, kw, page, size: PAGE_SIZE }),
    [plantId, plantType, status, kw, page]
  )
  const rows = useMemo(() => sortFocusTop(st.data?.list || [], focusId), [st.data, focusId])

  const confirmRow = r => {
    if (!window.confirm(`确认核定核算单 ${r.costCode}（吨水全成本 ${fmtVal(r.unitCostYuan, 4)} 元/m³）？核定后将锁定禁止修改。`)) return
    run(() => biz.post(`/t48-budget-safety/unit-costs/${r.id}/confirm`, {}), '核算单已核定归档').then(x => {
      if (x) { st.reload(); onChanged() }
    })
  }

  const exportRows = () => {
    if (!rows.length) return
    exportCsv(
      `吨水六维全成本_第${page}页.csv`,
      ['核算单号', '厂站', '账期', '类型', '水量(万m³)', '电费(万)', '药剂费(万)', '人工(万)', '维修(万)', '污泥/原水(万)', '折旧管理(万)', '总成本(万)', '吨水成本(元/m³)', '标杆(元/m³)', '偏差(%)', '状态'],
      rows.map(r => [
        r.costCode, r.plantName, r.period, r.plantType === 'water_supply' ? '供水' : '污水',
        r.volumeWanM3, r.powerCostWan, r.chemCostWan, r.laborCostWan, r.maintCostWan, r.sludgeOrRawCostWan, r.deprecAdminCostWan,
        r.totalCostWan, r.unitCostYuan, r.benchmarkYuan, r.variancePct, r.status === 'confirmed' ? '已核定' : '草稿',
      ])
    )
  }

  return <>
    <Card
      flush
      title="吨水六维全成本核算台账"
      sub="万元 ÷ 万m³ = 元/m³ · 点击任意行打开近 3 月趋势与交互式敏感性测算沙盘"
      ext={<>
        <Btn sm icon="file" onClick={exportRows} disabled={!rows.length}>导出 CSV</Btn>
        {canEdit && <Btn sm kind="pri" icon="plus" onClick={() => setEditRow({})}>新建核算单</Btn>}
      </>}
    >
      <div style={{ padding: '10px 14px 0' }}>
        <FilterBar right={<Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>}>
          <Select value={plantType} onChange={v => { setPage(1); setPlantType(v) }} all="全部类型"
            options={[{ v: 'wwtp', n: '污水厂' }, { v: 'water_supply', n: '供水厂' }]} />
          <Select value={status} onChange={v => { setPage(1); setStatus(v) }} all="全部状态"
            options={[{ v: 'draft', n: '暂估草稿' }, { v: 'confirmed', n: '已核定' }]} />
          <Search value={kw} onChange={v => { setPage(1); setKw(v) }} placeholder="单号/账期/备注" />
        </FilterBar>
      </div>
      <Table
        loading={st.loading}
        rows={rows}
        onRow={r => setDetailId(r.id)}
        empty="暂无吨水全成本核算记录"
        columns={[
          { k: 'costCode', t: '核算单号', w: 145, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><b style={NUM_STYLE}>{r.costCode}</b><FocusBadge id={r.id} focusId={focusId} /></div> },
          { k: 'plantName', t: '厂站 / 类型', w: 145, r: r => <div>{r.plantName || '--'}<div style={{ marginTop: 2 }}>{tagOf(PLANT_TYPE_META, r.plantType)}</div></div> },
          { k: 'period', t: '账期', w: 84, r: r => <span style={NUM_STYLE}>{r.period}</span> },
          { k: 'volumeWanM3', t: '水量(万m³)', w: 94, num: true, r: r => fmtVal(r.volumeWanM3) },
          { k: 'totalCostWan', t: '总成本(万)', w: 96, num: true, r: r => <b>{fmtVal(r.totalCostWan)}</b> },
          { k: 'unitCostYuan', t: '吨水成本(元/m³)', w: 118, num: true, r: r => <b style={{ color: r.benchmarkYuan > 0 && r.unitCostYuan > r.benchmarkYuan ? '#dc2626' : '#059669' }}>{fmtVal(r.unitCostYuan, 4)}</b> },
          { k: 'benchmarkYuan', t: '标杆 / 偏差', w: 112, num: true, r: r => <span>{fmtVal(r.benchmarkYuan, 2)}<div className="biz-muted" style={{ fontSize: 11 }}>{r.variancePct == null ? '--' : `${r.variancePct > 0 ? '+' : ''}${fmtVal(r.variancePct, 1)}%`}</div></span> },
          { k: 'status', t: '状态', w: 98, r: r => tagOf(COST_STATUS_META, r.status) },
          {
            k: 'op', t: '操作', w: 205, fixed: 'right', r: r => (
              <div style={{ display: 'flex', gap: 6 }} onClick={e => e.stopPropagation()}>
                <Btn sm icon="sliders" onClick={() => setDetailId(r.id)}>趋势/测算</Btn>
                {r.status !== 'confirmed' && canEdit && <Btn sm onClick={() => setEditRow(r)}>编辑</Btn>}
                {r.status !== 'confirmed' && canApprove && <Btn sm kind="ok" disabled={busy} onClick={() => confirmRow(r)}>核定</Btn>}
              </div>
            ),
          },
        ]}
      />
      <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />
    </Card>

    {editRow && (
      <UnitCostModal
        plants={plants}
        row={editRow.id ? editRow : null}
        busy={busy}
        onClose={() => setEditRow(null)}
        onSubmit={body => {
          const req = editRow.id
            ? biz.put(`/t48-budget-safety/unit-costs/${editRow.id}`, body)
            : biz.post('/t48-budget-safety/unit-costs', body)
          run(() => req, editRow.id ? '核算草稿已更新' : '核算单已创建').then(x => {
            if (x) { setEditRow(null); st.reload(); onChanged() }
          })
        }}
      />
    )}

    {detailId != null && (
      <UnitCostDetailDrawer
        costId={detailId}
        onClose={() => setDetailId(null)}
      />
    )}
  </>
}

function UnitCostDetailDrawer({ costId, onClose }) {
  const det = useLoad(() => biz.get(`/t48-budget-safety/unit-costs/${costId}/detail`), [costId])
  const [powerPct, setPowerPct] = useState(0)
  const [chemPct, setChemPct] = useState(0)
  const [volPct, setVolPct] = useState(0)

  const uc = det.data?.unitCost
  const trend = det.data?.trend || []
  const comp = det.data?.composition || []
  const bm = det.data?.benchmarks

  const sim = useMemo(() => {
    if (!uc) return null
    const baseVol = safeNum(uc.volumeWanM3)
    const newVol = baseVol * (1 + volPct / 100)
    const newPower = safeNum(uc.powerCostWan) * (1 + powerPct / 100) * (1 + volPct / 100 * 0.65)
    const newChem = safeNum(uc.chemCostWan) * (1 + chemPct / 100) * (1 + volPct / 100 * 0.8)
    const fixedOther = safeNum(uc.laborCostWan) + safeNum(uc.maintCostWan) + safeNum(uc.sludgeOrRawCostWan) + safeNum(uc.deprecAdminCostWan)
    const newTotal = newPower + newChem + fixedOther
    const newUnit = newVol > 0 ? newTotal / newVol : 0
    const baseUnit = safeNum(uc.unitCostYuan)
    const bench = safeNum(uc.benchmarkYuan)
    const diffBase = newUnit - baseUnit
    const diffPct = baseUnit > 0 ? (diffBase / baseUnit) * 100 : 0
    const diffBench = newUnit - bench
    // 相对于当前基准单价的年化经营盈亏影响（正数表示节支增利，负数表示成本上升减利）
    const annualPnlVsBase = (baseUnit - newUnit) * newVol * 12
    const annualPnlVsBench = bench > 0 ? (bench - newUnit) * newVol * 12 : 0
    return { newVol, newTotal, newUnit, diffBase, diffPct, diffBench, annualPnlVsBase, annualPnlVsBench, baseUnit, bench }
  }, [uc, powerPct, chemPct, volPct])

  const trendOpt = useMemo(() => {
    if (!trend.length) return null
    return {
      tooltip: { trigger: 'axis' },
      legend: { top: 0, left: 'center', textStyle: { fontSize: 11 } },
      grid: { left: 50, right: 20, top: 44, bottom: 26 },
      xAxis: { type: 'category', data: trend.map(x => x.period) },
      yAxis: { type: 'value', name: '元/m³', scale: true },
      series: [
        { name: '电费', type: 'bar', stack: 'u', barMaxWidth: 32, itemStyle: { color: '#1677ff' }, data: trend.map(x => x.power) },
        { name: '药剂费', type: 'bar', stack: 'u', itemStyle: { color: '#0ea5e9' }, data: trend.map(x => x.chem) },
        { name: '人工成本', type: 'bar', stack: 'u', itemStyle: { color: '#10b981' }, data: trend.map(x => x.labor) },
        { name: '维修大修', type: 'bar', stack: 'u', itemStyle: { color: '#f59e0b' }, data: trend.map(x => x.maint) },
        { name: '污泥/原水', type: 'bar', stack: 'u', itemStyle: { color: '#8b5cf6' }, data: trend.map(x => x.sludgeOrRaw) },
        { name: '折旧管理', type: 'bar', stack: 'u', itemStyle: { color: '#64748b' }, data: trend.map(x => x.deprecAdmin) },
        { name: '集团标杆', type: 'line', symbolSize: 8, itemStyle: { color: '#ef4444' }, lineStyle: { width: 2, type: 'dashed' }, data: trend.map(x => x.benchmarkYuan) },
      ],
    }
  }, [trend])

  const simChartOpt = useMemo(() => {
    if (!sim) return null
    return {
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      legend: { top: 0, left: 'center', show: false },
      grid: { left: 52, right: 20, top: 24, bottom: 26 },
      xAxis: { type: 'category', data: ['当前实绩', '沙盘测算值', '集团标杆值'] },
      yAxis: { type: 'value', name: '元/m³', scale: true },
      series: [{
        name: '吨水全成本',
        type: 'bar',
        barMaxWidth: 46,
        data: [
          { value: Number(sim.baseUnit.toFixed(4)), itemStyle: { color: '#1677ff', borderRadius: [4, 4, 0, 0] } },
          { value: Number(sim.newUnit.toFixed(4)), itemStyle: { color: sim.newUnit > sim.bench && sim.bench > 0 ? '#ef4444' : '#10b981', borderRadius: [4, 4, 0, 0] } },
          { value: Number(sim.bench.toFixed(4)), itemStyle: { color: '#94a3b8', borderRadius: [4, 4, 0, 0] } },
        ],
        label: { show: true, position: 'top', formatter: p => `${Number(p.value).toFixed(4)}` },
      }],
    }
  }, [sim])

  const setPreset = (p, c, v) => { setPowerPct(p); setChemPct(c); setVolPct(v) }

  return (
    <Drawer
      width={820}
      title={uc ? `吨水六维成本趋势与敏感性测算 · ${uc.costCode}` : '吨水成本详情加载中…'}
      sub={uc ? `${uc.plantName || '--'} · 账期 ${uc.period} · ${uc.plantType === 'water_supply' ? '供水厂（含原水费口径）' : '污水厂（含污泥处置口径）'}` : ''}
      onClose={onClose}
    >
      {det.loading && !uc ? (
        <div className="biz-loading">正在加载多期成本趋势与对标参数…</div>
      ) : uc ? <>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 10, marginBottom: 14 }}>
          {comp.map(item => (
            <div key={item.key} style={{ background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: 8, padding: '10px 12px' }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12, marginBottom: 4 }}>
                <span className="biz-muted">{item.label}</span>
                <b style={NUM_STYLE}>{fmtVal(item.sharePct, 1)}%</b>
              </div>
              <div style={{ ...NUM_STYLE, fontSize: 16, fontWeight: 700, color: '#0f172a' }}>
                {fmtVal(item.unitYuan, 4)} <small className="biz-muted" style={{ fontSize: 11, fontWeight: 400 }}>元/m³</small>
              </div>
              <div className="biz-muted" style={{ fontSize: 11, ...NUM_STYLE }}>{fmtVal(item.amountWan)} 万元/月</div>
            </div>
          ))}
        </div>

        <Card icon="chart" title="近多期吨水六维成本构成走势与标杆对标" sub={bm ? `当期同行均值 ${fmtVal(bm.peerAvgUnitYuan, 4)} 元/m³ · 较集团标杆 ${bm.unitVsBenchmarkYuan > 0 ? '+' : ''}${fmtVal(bm.unitVsBenchmarkYuan, 4)} 元/m³` : ''} style={{ marginBottom: 14 }}>
          <BizChart option={trendOpt} height={220} />
        </Card>

        <Card
          icon="sliders"
          title="交互式经营敏感性测算沙盘（±20%）"
          sub="模拟电价、药价与处理水量波动对吨水成本与年化盈亏的即时影响"
          ext={<div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
            <Btn sm onClick={() => setPreset(10, 0, 0)}>电价+10%</Btn>
            <Btn sm onClick={() => setPreset(0, -10, 0)}>药耗-10%</Btn>
            <Btn sm onClick={() => setPreset(0, 0, -15)}>枯水水量-15%</Btn>
            <Btn sm kind="soft" onClick={() => setPreset(0, 0, 0)}>重置基准</Btn>
          </div>}
        >
          <div className="biz-grid2" style={{ gap: 16, alignItems: 'start' }}>
            <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
              <SimSlider label="电价变动幅度" value={powerPct} onChange={setPowerPct} note="按 65% 水量弹性估算变动电耗" />
              <SimSlider label="药剂价格/单耗变动" value={chemPct} onChange={setChemPct} note="按 80% 水量弹性估算变动药耗" />
              <SimSlider label="处理/供水量变动" value={volPct} onChange={setVolPct} note="固定折旧与人工摊薄效应" />

              {sim && (
                <div style={{ background: '#eff6ff', border: '1px solid #bfdbfe', borderRadius: 8, padding: 12 }}>
                  <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: 6 }}>
                    <span style={{ fontSize: 12, color: '#1e3a8a' }}>测算吨水全成本</span>
                    <b style={{ ...NUM_STYLE, fontSize: 18, color: sim.newUnit > sim.bench && sim.bench > 0 ? '#dc2626' : '#059669' }}>
                      {sim.newUnit.toFixed(4)} 元/m³
                    </b>
                  </div>
                  <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12, marginBottom: 4 }}>
                    <span className="biz-muted">较当前实绩偏差</span>
                    <b style={{ ...NUM_STYLE, color: sim.diffBase > 0 ? '#dc2626' : sim.diffBase < 0 ? '#059669' : '#334155' }}>
                      {sim.diffBase > 0 ? '+' : ''}{sim.diffBase.toFixed(4)} 元/m³（{sim.diffPct > 0 ? '+' : ''}{sim.diffPct.toFixed(2)}%）
                    </b>
                  </div>
                  <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12, marginBottom: 4 }}>
                    <span className="biz-muted">较集团标杆差值</span>
                    <b style={{ ...NUM_STYLE, color: sim.diffBench > 0 ? '#dc2626' : '#059669' }}>
                      {sim.diffBench > 0 ? '+' : ''}{sim.diffBench.toFixed(4)} 元/m³
                    </b>
                  </div>
                  <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12, paddingTop: 6, borderTop: '1px dashed #93c5fd' }}>
                    <span style={{ color: '#1e3a8a' }}>年化盈亏影响（较当前基准）</span>
                    <b style={{ ...NUM_STYLE, fontSize: 14, color: sim.annualPnlVsBase < 0 ? '#dc2626' : '#059669' }}>
                      {sim.annualPnlVsBase > 0 ? '+' : ''}{fmtVal(sim.annualPnlVsBase, 1)} 万元/年
                    </b>
                  </div>
                  <div className="biz-muted" style={{ fontSize: 11, marginTop: 4 }}>
                    按测算月水量 {fmtVal(sim.newVol, 1)} 万m³ × 12 个月折算；正值代表节支增利，负值代表增本减利。
                  </div>
                </div>
              )}
            </div>
            <div>
              <div style={{ fontSize: 12, fontWeight: 600, marginBottom: 6, color: '#334155' }}>测算成本 vs 实绩 vs 集团标杆</div>
              <BizChart option={simChartOpt} height={240} />
            </div>
          </div>
        </Card>
      </> : <div className="biz-alert biz-err">{det.error || '未能加载吨水成本详情'}</div>}
    </Drawer>
  )
}

function SimSlider({ label, value, onChange, note }) {
  const color = value > 0 ? '#dc2626' : value < 0 ? '#059669' : '#1677ff'
  return (
    <div style={{ background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: 8, padding: '8px 12px' }}>
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 4 }}>
        <span style={{ fontSize: 13, fontWeight: 600 }}>{label}</span>
        <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
          <input
            type="number"
            min={-20}
            max={20}
            step={1}
            value={value}
            onChange={e => {
              const n = Number(e.target.value)
              if (Number.isFinite(n)) onChange(Math.max(-20, Math.min(20, n)))
            }}
            className="biz-in"
            style={{ width: 64, padding: '2px 6px', textAlign: 'right', ...NUM_STYLE }}
          />
          <span style={{ ...NUM_STYLE, fontWeight: 700, color, width: 22 }}>%</span>
        </div>
      </div>
      <input
        type="range"
        min={-20}
        max={20}
        step={1}
        value={value}
        onChange={e => onChange(Number(e.target.value))}
        style={{ width: '100%', accentColor: color }}
      />
      <div className="biz-muted" style={{ fontSize: 11 }}>{note}</div>
    </div>
  )
}

function UnitCostModal({ plants, row, busy, onClose, onSubmit }) {
  const [f, setF] = useState({
    plantId: row ? String(row.plantId) : (plants[0] ? String(plants[0].id) : ''),
    period: row?.period || thisMonth(),
    plantType: row?.plantType || 'wwtp',
    volumeWanM3: row ? String(row.volumeWanM3) : '',
    powerCostWan: row ? String(row.powerCostWan) : '0',
    chemCostWan: row ? String(row.chemCostWan) : '0',
    laborCostWan: row ? String(row.laborCostWan) : '0',
    maintCostWan: row ? String(row.maintCostWan) : '0',
    sludgeOrRawCostWan: row ? String(row.sludgeOrRawCostWan) : '0',
    deprecAdminCostWan: row ? String(row.deprecAdminCostWan) : '0',
    benchmarkYuan: row ? String(row.benchmarkYuan) : '1.08',
    note: row?.note || '',
  })

  const dims = [
    ['powerCostWan', '电费(万)'],
    ['chemCostWan', '药剂费(万)'],
    ['laborCostWan', '人工成本(万)'],
    ['maintCostWan', '维修大修(万)'],
    ['sludgeOrRawCostWan', f.plantType === 'water_supply' ? '原水费/水资源税(万)' : '污泥处置费(万)'],
    ['deprecAdminCostWan', '折旧与分摊管理费(万)'],
  ]

  const vol = parseNumStrict(f.volumeWanM3)
  const dimNums = dims.map(([k]) => parseNumStrict(f[k]))
  const sumValid = dimNums.every(n => n != null && Number.isFinite(n) && n >= 0)
  const totalPreview = sumValid ? dimNums.reduce((acc, n) => acc + n, 0) : null
  const unitPreview = totalPreview != null && vol != null && Number.isFinite(vol) && vol > 0 ? totalPreview / vol : null

  const save = () => {
    if (vol == null || !Number.isFinite(vol) || vol <= 0) return window.alert('水量必须大于 0')
    if (!sumValid) return window.alert('六维成本分项均须为非负有效数字')
    const bm = parseNumStrict(f.benchmarkYuan)
    if (bm == null || !Number.isFinite(bm) || bm < 0) return window.alert('标杆成本不得为负数')
    onSubmit({
      plantId: Number(f.plantId),
      period: f.period,
      plantType: f.plantType,
      volumeWanM3: vol,
      powerCostWan: dimNums[0],
      chemCostWan: dimNums[1],
      laborCostWan: dimNums[2],
      maintCostWan: dimNums[3],
      sludgeOrRawCostWan: dimNums[4],
      deprecAdminCostWan: dimNums[5],
      benchmarkYuan: bm,
      note: f.note.trim(),
    })
  }

  return <Modal width={640} title={row ? `编辑核算草稿 · ${row.costCode}` : '新建吨水六维全成本核算单'} onClose={onClose} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={save}>保存草稿</Btn>
  </>}>
    <div className="biz-alert" style={{ marginBottom: 12 }}>
      实时预览：总成本 <b style={NUM_STYLE}>{fmtVal(totalPreview)}</b> 万元 · 吨水全成本 <b style={NUM_STYLE}>{fmtVal(unitPreview, 4)}</b> 元/m³
    </div>
    <div className="biz-form biz-two">
      <Field label="所属厂站" req><PlantSelect plants={plants} all={false} value={f.plantId} onChange={v => setF(x => ({ ...x, plantId: v }))} disabled={!!row} /></Field>
      <Field label="核算账期" req><Input type="month" value={f.period} onChange={v => setF(x => ({ ...x, period: v }))} disabled={!!row} /></Field>
      <Field label="厂站口径" req><Select value={f.plantType} onChange={v => setF(x => ({ ...x, plantType: v }))} options={[{ v: 'wwtp', n: '污水处理厂' }, { v: 'water_supply', n: '供水净水厂' }]} disabled={!!row} /></Field>
      <Field label="当月水量(万m³)" req><Input type="number" step="0.01" value={f.volumeWanM3} onChange={v => setF(x => ({ ...x, volumeWanM3: v }))} /></Field>
      {dims.map(([k, lbl]) => (
        <Field key={k} label={lbl} req><Input type="number" step="0.01" value={f[k]} onChange={v => setF(x => ({ ...x, [k]: v }))} /></Field>
      ))}
      <Field label="行业/集团标杆(元/m³)"><Input type="number" step="0.01" value={f.benchmarkYuan} onChange={v => setF(x => ({ ...x, benchmarkYuan: v }))} /></Field>
      <Field label="核算备注" full><Area value={f.note} onChange={v => setF(x => ({ ...x, note: v }))} /></Field>
    </div>
  </Modal>
}

// ========================================================================= 3. 应收账龄与催收履历

function ArLedgersTab({ plants, plantId, canEdit, focusId, onChanged }) {
  const [agingBucket, setAgingBucket] = useState('')
  const [dunningStatus, setDunningStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [createOpen, setCreateOpen] = useState(false)
  const [collectRow, setCollectRow] = useState(null)
  const [dunRow, setDunRow] = useState(null)
  const [detailId, setDetailId] = useState(null)
  const [detailTick, setDetailTick] = useState(0)
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t48-budget-safety/ar-ledgers', { plantId, agingBucket, dunningStatus, kw, page, size: PAGE_SIZE }),
    [plantId, agingBucket, dunningStatus, kw, page]
  )
  const rows = useMemo(() => sortFocusTop(st.data?.list || [], focusId), [st.data, focusId])

  const exportRows = () => {
    if (!rows.length) return
    exportCsv(
      `应收账龄催收台账_第${page}页.csv`,
      ['台账编码', '厂站', '客户名称', '客户类型', '合同号', '账期', '应收(万)', '已收(万)', '未收(万)', '逾期天数', '账龄档', '计提比例(%)', '坏账准备(万)', '催收状态', '最近催收说明'],
      rows.map(r => [
        r.ledgerCode, r.plantName, r.customerName, CUST_TYPE_NAME[r.customerType] || r.customerType,
        r.contractNo, r.period, r.receivableWan, r.collectedWan, r.outstandingWan, r.overdueDays,
        r.agingBucket, r.badDebtRatePct, r.badDebtProvisionWan, DUNNING_META[r.dunningStatus]?.[1] || r.dunningStatus, r.lastDunningNote || '',
      ])
    )
  }

  return <>
    <Card
      flush
      title="应收账龄与坏账催收台账"
      sub="点击任意客户行查看完整历史催收跟进与分期回款时间线"
      ext={<>
        <Btn sm icon="file" onClick={exportRows} disabled={!rows.length}>导出 CSV</Btn>
        {canEdit && <Btn sm kind="pri" icon="plus" onClick={() => setCreateOpen(true)}>新建应收台账</Btn>}
      </>}
    >
      <div style={{ padding: '10px 14px 0' }}>
        <FilterBar right={<Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>}>
          <Select value={agingBucket} onChange={v => { setPage(1); setAgingBucket(v) }} all="全部账龄" options={AGING_BUCKETS} />
          <Select value={dunningStatus} onChange={v => { setPage(1); setDunningStatus(v) }} all="全部催收状态"
            options={Object.entries(DUNNING_META).map(([v, [, n]]) => ({ v, n }))} />
          <Search value={kw} onChange={v => { setPage(1); setKw(v) }} placeholder="客户/合同/编号" />
        </FilterBar>
      </div>
      <Table
        loading={st.loading}
        rows={rows}
        onRow={r => setDetailId(r.id)}
        empty="暂无应收账龄记录"
        columns={[
          { k: 'ledgerCode', t: '台账编码', w: 140, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><b style={NUM_STYLE}>{r.ledgerCode}</b><FocusBadge id={r.id} focusId={focusId} /></div> },
          { k: 'customerName', t: '客户名称 / 类型', w: 220, r: r => <div><b>{r.customerName}</b><div className="biz-muted" style={{ fontSize: 12 }}>{CUST_TYPE_NAME[r.customerType] || r.customerType} · {r.contractNo || '--'}</div></div> },
          { k: 'receivableWan', t: '应收(万)', w: 90, num: true, r: r => fmtVal(r.receivableWan) },
          { k: 'outstandingWan', t: '未收余额(万)', w: 98, num: true, r: r => <b style={{ color: r.outstandingWan > 0 ? '#dc2626' : '#059669' }}>{fmtVal(r.outstandingWan)}</b> },
          { k: 'agingBucket', t: '账龄 / 逾期', w: 100, r: r => <span style={NUM_STYLE}>{r.agingBucket}天<div className="biz-muted" style={{ fontSize: 11 }}>{r.overdueDays} 天</div></span> },
          { k: 'badDebtProvisionWan', t: '坏账准备(万)', w: 102, num: true, r: r => <span>{fmtVal(r.badDebtProvisionWan)}<div className="biz-muted" style={{ fontSize: 11 }}>({fmtVal(r.badDebtRatePct, 0)}%)</div></span> },
          { k: 'dunningStatus', t: '催收状态', w: 112, r: r => tagOf(DUNNING_META, r.dunningStatus) },
          { k: 'lastDunningNote', t: '最新跟进', w: 165, r: r => <span className="biz-muted" style={{ fontSize: 12 }}>{r.lastDunningNote || '--'}{r.lastDunningAt ? ` (${fmtT(r.lastDunningAt)})` : ''}</span> },
          {
            k: 'op', t: '操作', w: 205, fixed: 'right', r: r => (
              <div style={{ display: 'flex', gap: 6 }} onClick={e => e.stopPropagation()}>
                <Btn sm icon="clock" onClick={() => setDetailId(r.id)}>催收履历</Btn>
                {canEdit && r.dunningStatus !== 'settled' && <Btn sm kind="ok" onClick={() => setCollectRow(r)}>回款</Btn>}
                {canEdit && r.dunningStatus !== 'settled' && <Btn sm kind="pri" onClick={() => setDunRow(r)}>催收</Btn>}
              </div>
            ),
          },
        ]}
      />
      <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />
    </Card>

    {createOpen && (
      <ArCreateModal
        plants={plants}
        busy={busy}
        onClose={() => setCreateOpen(false)}
        onSubmit={body => run(() => biz.post('/t48-budget-safety/ar-ledgers', body), '应收台账已创建').then(x => {
          if (x) { setCreateOpen(false); st.reload(); onChanged() }
        })}
      />
    )}

    {collectRow && (
      <ArCollectModal
        row={collectRow}
        busy={busy}
        onClose={() => setCollectRow(null)}
        onSubmit={body => run(() => biz.post(`/t48-budget-safety/ar-ledgers/${collectRow.id}/collect`, body), '回款已入账并写入历史流水').then(x => {
          if (x) { setCollectRow(null); st.reload(); setDetailTick(t => t + 1); onChanged() }
        })}
      />
    )}

    {dunRow && (
      <ArDunningModal
        row={dunRow}
        busy={busy}
        onClose={() => setDunRow(null)}
        onSubmit={body => run(() => biz.post(`/t48-budget-safety/ar-ledgers/${dunRow.id}/dunning`, body), '催收记录已写入历史流水').then(x => {
          if (x) { setDunRow(null); st.reload(); setDetailTick(t => t + 1); onChanged() }
        })}
      />
    )}

    {detailId != null && (
      <ArLedgerDetailDrawer
        ledgerId={detailId}
        reloadTick={detailTick}
        canEdit={canEdit}
        onClose={() => setDetailId(null)}
        onChanged={() => { st.reload(); onChanged() }}
      />
    )}
  </>
}

function ArLedgerDetailDrawer({ ledgerId, reloadTick, canEdit, onClose, onChanged }) {
  const det = useLoad(() => biz.get(`/t48-budget-safety/ar-ledgers/${ledgerId}/detail`), [ledgerId, reloadTick])
  const [run, busy] = useAct()
  const [mode, setMode] = useState('') // '' | 'dunning' | 'collect'
  const [dunForm, setDunForm] = useState({
    actionType: 'phone',
    dunningStatus: 'reminded',
    actionDate: today(),
    contactPerson: '',
    promisedDate: '',
    voucherNo: '',
    note: '',
  })
  const [colForm, setColForm] = useState({
    amountWan: '',
    actionDate: today(),
    contactPerson: '',
    voucherNo: '',
    note: '',
  })

  const lg = det.data?.ledger
  const logs = det.data?.logs || []
  const sum = det.data?.summary
  const formula = det.data?.badDebtFormula

  const submitDun = () => {
    if (!dunForm.note.trim()) return window.alert('请填写催收沟通结果或函件说明')
    run(
      () => biz.post(`/t48-budget-safety/ar-ledgers/${ledgerId}/dunning`, {
        dunningStatus: dunForm.dunningStatus,
        actionType: dunForm.actionType,
        actionDate: dunForm.actionDate,
        contactPerson: dunForm.contactPerson.trim(),
        promisedDate: dunForm.promisedDate,
        voucherNo: dunForm.voucherNo.trim(),
        note: dunForm.note.trim(),
      }),
      '催收记录已归档并自动写入时间线'
    ).then(x => {
      if (x) {
        setMode('')
        setDunForm({ actionType: 'phone', dunningStatus: 'reminded', actionDate: today(), contactPerson: '', promisedDate: '', voucherNo: '', note: '' })
        det.reload()
        onChanged()
      }
    })
  }

  const submitCol = () => {
    const amt = parseNumStrict(colForm.amountWan)
    if (amt == null || !Number.isFinite(amt) || amt <= 0) return window.alert('回款金额须大于 0')
    if (lg && amt > safeNum(lg.outstandingWan) + 0.0001) return window.alert(`回款金额不可超过未收余额 ${fmtVal(lg.outstandingWan)} 万元`)
    run(
      () => biz.post(`/t48-budget-safety/ar-ledgers/${ledgerId}/collect`, {
        amountWan: amt,
        actionDate: colForm.actionDate,
        contactPerson: colForm.contactPerson.trim(),
        voucherNo: colForm.voucherNo.trim(),
        note: colForm.note.trim(),
      }),
      '回款已入账并自动写入时间线'
    ).then(x => {
      if (x) {
        setMode('')
        setColForm({ amountWan: '', actionDate: today(), contactPerson: '', voucherNo: '', note: '' })
        det.reload()
        onChanged()
      }
    })
  }

  return (
    <Drawer
      width={780}
      title={lg ? `应收账龄催收履历 · ${lg.ledgerCode}` : '应收账龄详情加载中…'}
      sub={lg ? `${lg.customerName} · ${CUST_TYPE_NAME[lg.customerType] || lg.customerType} · 合同 ${lg.contractNo || '--'}` : ''}
      onClose={onClose}
      ext={lg && canEdit && lg.dunningStatus !== 'settled' && (
        <div style={{ display: 'flex', gap: 6 }}>
          <Btn sm kind={mode === 'collect' ? 'ok' : undefined} onClick={() => setMode(m => m === 'collect' ? '' : 'collect')}>快捷回款</Btn>
          <Btn sm kind={mode === 'dunning' ? 'pri' : undefined} onClick={() => setMode(m => m === 'dunning' ? '' : 'dunning')}>登记催收</Btn>
        </div>
      )}
    >
      {det.loading && !lg ? (
        <div className="biz-loading">正在加载账龄公式与历史催收时间线…</div>
      ) : lg ? <>
        <div style={{ background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: 10, padding: 14, marginBottom: 14 }}>
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 10 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
              <BizIcon n="info" s={16} c="#1677ff" />
              <b>坏账准备阶梯计提公式核验</b>
            </div>
            {tagOf(DUNNING_META, lg.dunningStatus)}
          </div>
          <div style={{ background: '#eff6ff', border: '1px solid #bfdbfe', borderRadius: 8, padding: '8px 12px', fontSize: 13, color: '#1e3a8a', ...NUM_STYLE, marginBottom: 10 }}>
            {formula}
          </div>
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(5, minmax(0, 1fr))', gap: 6 }}>
            {AGING_TIERS.map(tier => {
              const active = lg.agingBucket === tier.bucket && lg.outstandingWan > 0
              return (
                <div key={tier.bucket} style={{
                  padding: '6px 8px', borderRadius: 6, textAlign: 'center', fontSize: 11, ...NUM_STYLE,
                  background: active ? '#fee2e2' : '#fff',
                  border: active ? '1.5px solid #ef4444' : '1px solid #e2e8f0',
                  color: active ? '#991b1b' : '#475569',
                  fontWeight: active ? 700 : 400,
                }}>
                  <div>{tier.bucket}天</div>
                  <div>{tier.rate}%</div>
                </div>
              )
            })}
          </div>
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 10, marginTop: 12 }}>
            <div><span className="biz-muted" style={{ fontSize: 11 }}>应收总额(万)</span><div style={{ ...NUM_STYLE, fontWeight: 700, fontSize: 16 }}>{fmtVal(lg.receivableWan)}</div></div>
            <div><span className="biz-muted" style={{ fontSize: 11 }}>已回款(万)</span><div style={{ ...NUM_STYLE, fontWeight: 700, fontSize: 16, color: '#059669' }}>{fmtVal(lg.collectedWan)}</div></div>
            <div><span className="biz-muted" style={{ fontSize: 11 }}>未收余额(万)</span><div style={{ ...NUM_STYLE, fontWeight: 700, fontSize: 16, color: lg.outstandingWan > 0 ? '#dc2626' : '#059669' }}>{fmtVal(lg.outstandingWan)}</div></div>
            <div><span className="biz-muted" style={{ fontSize: 11 }}>坏账准备(万)</span><div style={{ ...NUM_STYLE, fontWeight: 700, fontSize: 16, color: '#d97706' }}>{fmtVal(lg.badDebtProvisionWan)}</div></div>
          </div>
        </div>

        {mode === 'dunning' && (
          <Card icon="phone" title="登记催收跟进（自动追加时间线）" style={{ marginBottom: 14 }}>
            <div className="biz-form biz-two">
              <Field label="催收方式" req><Select value={dunForm.actionType} onChange={v => setDunForm(x => ({ ...x, actionType: v }))} options={ACTION_TYPE_OPTS} /></Field>
              <Field label="更新催收状态" req><Select value={dunForm.dunningStatus} onChange={v => setDunForm(x => ({ ...x, dunningStatus: v }))} options={DUNNING_OPTS} /></Field>
              <Field label="跟进日期" req><Input type="date" value={dunForm.actionDate} onChange={v => setDunForm(x => ({ ...x, actionDate: v }))} /></Field>
              <Field label="承诺回款日"><Input type="date" value={dunForm.promisedDate} onChange={v => setDunForm(x => ({ ...x, promisedDate: v }))} /></Field>
              <Field label="客户对接人"><Input value={dunForm.contactPerson} onChange={v => setDunForm(x => ({ ...x, contactPerson: v }))} placeholder="如：王财务/张经理" /></Field>
              <Field label="函件/回执编号"><Input value={dunForm.voucherNo} onChange={v => setDunForm(x => ({ ...x, voucherNo: v }))} placeholder="选填" /></Field>
              <Field label="催收结果与纪要" req full><Area rows={2} value={dunForm.note} onChange={v => setDunForm(x => ({ ...x, note: v }))} /></Field>
            </div>
            <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8, marginTop: 10 }}>
              <Btn onClick={() => setMode('')}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitDun}>保存催收流水</Btn>
            </div>
          </Card>
        )}

        {mode === 'collect' && (
          <Card icon="money" title="快捷登记回款（自动追加时间线）" style={{ marginBottom: 14 }}>
            <div className="biz-form biz-two">
              <Field label={`本次回款金额(万，≤${fmtVal(lg.outstandingWan)})`} req>
                <Input type="number" step="0.01" value={colForm.amountWan} onChange={v => setColForm(x => ({ ...x, amountWan: v }))} />
              </Field>
              <Field label="回款日期" req><Input type="date" value={colForm.actionDate} onChange={v => setColForm(x => ({ ...x, actionDate: v }))} /></Field>
              <Field label="银行回单编号"><Input value={colForm.voucherNo} onChange={v => setColForm(x => ({ ...x, voucherNo: v }))} placeholder="如：YH-20261220-02" /></Field>
              <Field label="客户对接人"><Input value={colForm.contactPerson} onChange={v => setColForm(x => ({ ...x, contactPerson: v }))} /></Field>
              <Field label="备注说明" full><Area rows={2} value={colForm.note} onChange={v => setColForm(x => ({ ...x, note: v }))} /></Field>
            </div>
            <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8, marginTop: 10 }}>
              <Btn onClick={() => setMode('')}>取消</Btn>
              <Btn kind="ok" loading={busy} onClick={submitCol}>确认回款入账</Btn>
            </div>
          </Card>
        )}

        <Card
          icon="clock"
          title={`历史催收与分期回款时间线 (${logs.length} 条)`}
          sub={sum ? `累计催收 ${sum.dunningCount} 次 · 回款 ${sum.collectCount} 笔（${fmtVal(sum.collectedSum)} 万）` : ''}
        >
          {!logs.length ? (
            <div className="biz-muted" style={{ textAlign: 'center', padding: '18px 0' }}>暂无历史催收或回款流水</div>
          ) : (
            <div style={{ position: 'relative', paddingLeft: 26, display: 'flex', flexDirection: 'column', gap: 14 }}>
              <div style={{ position: 'absolute', left: 9, top: 6, bottom: 6, width: 2, background: '#e2e8f0' }} />
              {logs.map(item => {
                const meta = ACTION_TYPE_META[item.actionType] || ['gray', item.actionType, 'clock', '#64748b']
                return (
                  <div key={item.id} style={{ position: 'relative', background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: 8, padding: '10px 12px' }}>
                    <span style={{
                      position: 'absolute', left: -26, top: 10, width: 20, height: 20, borderRadius: '50%',
                      background: '#fff', border: `2px solid ${meta[3]}`, display: 'inline-flex', alignItems: 'center', justifyContent: 'center',
                    }}>
                      <BizIcon n={meta[2]} s={11} c={meta[3]} />
                    </span>
                    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 6, marginBottom: 4 }}>
                      <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                        <Tag c={meta[0]}>{meta[1]}</Tag>
                        <b style={{ ...NUM_STYLE, fontSize: 12 }}>{item.actionDate}</b>
                        {item.amountWan > 0 && <b style={{ ...NUM_STYLE, color: '#059669' }}>+{fmtVal(item.amountWan)} 万元</b>}
                      </div>
                      <span className="biz-muted" style={{ fontSize: 11 }}>{item.logCode} · 经办：{item.operatorName || '--'}</span>
                    </div>
                    <div style={{ fontSize: 13, color: '#0f172a' }}>{item.resultNote}</div>
                    <div className="biz-muted" style={{ fontSize: 11, marginTop: 4, display: 'flex', gap: 14, flexWrap: 'wrap' }}>
                      {item.contactPerson && <span>对接人：{item.contactPerson}</span>}
                      {item.promisedDate && <span>承诺回款日：{item.promisedDate}</span>}
                      {item.voucherNo && <span>凭证/函件号：{item.voucherNo}</span>}
                    </div>
                  </div>
                )
              })}
            </div>
          )}
        </Card>
      </> : <div className="biz-alert biz-err">{det.error || '未能加载应收账龄详情'}</div>}
    </Drawer>
  )
}

function ArCreateModal({ plants, busy, onClose, onSubmit }) {
  const [f, setF] = useState({
    plantId: plants[0] ? String(plants[0].id) : '',
    customerName: '',
    customerType: 'industrial',
    contractNo: '',
    period: thisMonth(),
    receivableWan: '',
    collectedWan: '0',
    overdueDays: '0',
    ownerName: '',
  })
  const save = () => {
    const rec = parseNumStrict(f.receivableWan)
    const col = parseNumStrict(f.collectedWan)
    const days = parseNumStrict(f.overdueDays)
    if (!f.customerName.trim()) return window.alert('请填写客户名称')
    if (rec == null || !Number.isFinite(rec) || rec <= 0) return window.alert('应收总额须大于 0')
    if (!Number.isFinite(col) || col < 0 || col > rec) return window.alert('已收金额须在 0 与应收总额之间')
    if (!Number.isFinite(days) || days < 0) return window.alert('逾期天数不得为负数')
    onSubmit({
      plantId: Number(f.plantId),
      customerName: f.customerName.trim(),
      customerType: f.customerType,
      contractNo: f.contractNo.trim(),
      period: f.period,
      receivableWan: rec,
      collectedWan: col,
      overdueDays: Math.floor(days),
      ownerName: f.ownerName.trim(),
    })
  }
  return <Modal title="新建应收账龄台账" onClose={onClose} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={save}>确认创建</Btn>
  </>}>
    <div className="biz-form biz-two">
      <Field label="所属厂站" req><PlantSelect plants={plants} all={false} value={f.plantId} onChange={v => setF(x => ({ ...x, plantId: v }))} /></Field>
      <Field label="客户类型" req><Select value={f.customerType} onChange={v => setF(x => ({ ...x, customerType: v }))} options={CUST_TYPES} /></Field>
      <Field label="客户名称" req full><Input value={f.customerName} onChange={v => setF(x => ({ ...x, customerName: v }))} /></Field>
      <Field label="合同编号"><Input value={f.contractNo} onChange={v => setF(x => ({ ...x, contractNo: v }))} /></Field>
      <Field label="账期" req><Input type="month" value={f.period} onChange={v => setF(x => ({ ...x, period: v }))} /></Field>
      <Field label="应收总额(万)" req><Input type="number" step="0.01" value={f.receivableWan} onChange={v => setF(x => ({ ...x, receivableWan: v }))} /></Field>
      <Field label="已收金额(万)"><Input type="number" step="0.01" value={f.collectedWan} onChange={v => setF(x => ({ ...x, collectedWan: v }))} /></Field>
      <Field label="逾期天数"><Input type="number" value={f.overdueDays} onChange={v => setF(x => ({ ...x, overdueDays: v }))} /></Field>
      <Field label="跟进责任人"><Input value={f.ownerName} onChange={v => setF(x => ({ ...x, ownerName: v }))} /></Field>
    </div>
  </Modal>
}

function ArCollectModal({ row, busy, onClose, onSubmit }) {
  const [amount, setAmount] = useState('')
  const [voucherNo, setVoucherNo] = useState('')
  const [note, setNote] = useState('')
  const save = () => {
    const n = parseNumStrict(amount)
    if (n == null || !Number.isFinite(n) || n <= 0) return window.alert('回款金额须大于 0')
    if (n > row.outstandingWan + 0.0001) return window.alert(`回款金额不可超过未收余额 ${fmtVal(row.outstandingWan)} 万元`)
    onSubmit({ amountWan: n, voucherNo: voucherNo.trim(), note: note.trim() })
  }
  return <Modal title={`登记回款 · ${row.ledgerCode}`} onClose={onClose} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="ok" loading={busy} onClick={save}>确认入账</Btn>
  </>}>
    <div className="biz-alert" style={{ marginBottom: 12 }}>
      客户：<b>{row.customerName}</b> · 未收余额：<b style={{ color: '#dc2626', ...NUM_STYLE }}>{fmtVal(row.outstandingWan)} 万元</b><br />
      全额清零后系统将自动置为「已全额结清」，逾期天数与坏账准备自动归零，并自动追加历史回款流水。
    </div>
    <div className="biz-form biz-two">
      <Field label="本次回款金额(万元)" req><Input type="number" step="0.01" value={amount} onChange={setAmount} placeholder={`<= ${fmtVal(row.outstandingWan)}`} /></Field>
      <Field label="银行回单编号"><Input value={voucherNo} onChange={setVoucherNo} placeholder="选填" /></Field>
      <Field label="回款备注" full><Area value={note} onChange={setNote} /></Field>
    </div>
  </Modal>
}

function ArDunningModal({ row, busy, onClose, onSubmit }) {
  const [actionType, setActionType] = useState('letter')
  const [status, setStatus] = useState(row.dunningStatus === 'normal' ? 'reminded' : row.dunningStatus === 'reminded' ? 'escalated' : 'legal')
  const [contactPerson, setContactPerson] = useState('')
  const [promisedDate, setPromisedDate] = useState('')
  const [note, setNote] = useState('')
  const save = () => {
    if (!note.trim()) return window.alert('请填写催收记录说明')
    onSubmit({ actionType, dunningStatus: status, contactPerson: contactPerson.trim(), promisedDate, note: note.trim() })
  }
  return <Modal title={`催收登记 · ${row.ledgerCode}`} onClose={onClose} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={save}>保存催收记录</Btn>
  </>}>
    <div className="biz-form biz-two">
      <Field label="催收方式" req><Select value={actionType} onChange={setActionType} options={ACTION_TYPE_OPTS} /></Field>
      <Field label="更新催收状态" req><Select value={status} onChange={setStatus} options={DUNNING_OPTS} /></Field>
      <Field label="客户对接人"><Input value={contactPerson} onChange={setContactPerson} /></Field>
      <Field label="承诺回款日"><Input type="date" value={promisedDate} onChange={setPromisedDate} /></Field>
      <Field label="催收沟通记录 / 法务函件说明" req full><Area value={note} onChange={setNote} placeholder="必填：记录联系人、承诺付款时间或法务进展" /></Field>
    </div>
  </Modal>
}
