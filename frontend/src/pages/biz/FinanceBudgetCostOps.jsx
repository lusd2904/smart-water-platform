// T48-06：全面预算管理（红黄绿灯控费）/ 吨水六维全成本核算 / 应收账龄与坏账催收
import React, { useMemo, useState } from 'react'
import { exportCsv } from './ReportMonthly'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, BizIcon,
  Card, Stat, Tag, Btn, Tabs, Table, Pager, Modal,
  Field, Input, Area, Select, PlantSelect, Search, FilterBar,
  BizChart, fmtN, fmtT, thisMonth,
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

function fmtVal(v, dec = 2) {
  if (v == null || v === '' || Number.isNaN(Number(v))) return '--'
  return fmtN(Number(v), dec)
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
      grid: { left: 120, right: 32, top: 32, bottom: 26 },
      xAxis: { type: 'value', name: '%', max: v => Math.max(115, Math.ceil(v.max / 10) * 10) },
      yAxis: { type: 'category', data: sorted.map(x => x.label) },
      series: [{
        name: '预算执行率',
        type: 'bar',
        barMaxWidth: 20,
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
        legend: { top: 0, right: 10 },
        grid: { left: 54, right: 20, top: 34, bottom: 28 },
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
      grid: { left: 50, right: 18, top: 54, bottom: 28 },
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
        {bud ? `预算分布：绿灯 ${bud.greenCount ?? 0} / 黄灯 ${bud.yellowCount ?? 0} / 红灯 ${bud.redCount ?? 0}` : '加载预算分布中…'}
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
        k="综合执行率"
        v={execRateText}
        unit={execRateText === '--' ? '' : '%'}
        icon="gauge"
        tone={bud?.redCount > 0 ? 'red' : bud?.yellowCount > 0 ? 'orange' : 'green'}
        color={bud?.redCount > 0 ? '#dc2626' : bud?.yellowCount > 0 ? '#d97706' : '#059669'}
        sub={bud ? `超支红灯 ${bud.redCount ?? 0} 项 · 预警 ${bud.yellowCount ?? 0} 项` : '--'}
      />
      <Stat
        k={`当期吨水均值 (${uc?.latestPeriod || '--'})`}
        v={avgUnitText}
        unit={avgUnitText === '--' ? '' : '元/m³'}
        icon="drop"
        tone="aqua"
        sub={uc ? `累计核算单 ${uc.count ?? 0} 期` : '--'}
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
        <BizChart option={budgetChartOpt} height={250} />
      </Card>
      <Card
        icon={tab === 'ar-ledgers' ? 'clock' : 'layers'}
        title={tab === 'ar-ledgers' ? '应收账龄分布与坏账准备计提' : '最新账期吨水六维成本构成对标'}
        sub={tab === 'ar-ledgers' ? '按账龄 0% / 2% / 5% / 20% / 50% 阶梯计提' : '万元/万m³ = 元/m³ · 虚线为集团标杆值'}
      >
        <BizChart option={secondChartOpt} height={250} />
      </Card>
    </div>

    <Tabs
      value={tab}
      onChange={t => setQs({ tab: t })}
      items={[
        { k: 'budgets', n: '全面预算与红黄灯控费', icon: 'target', c: bud?.redCount > 0 ? bud.redCount : null },
        { k: 'unit-costs', n: '吨水六维全成本核算', icon: 'list' },
        { k: 'ar-ledgers', n: '应收账龄与坏账催收', icon: 'money' },
      ]}
    />

    {tab === 'budgets' && (
      <BudgetsTab plants={plants} plantId={plantId} canEdit={canEdit} focusId={focusId} onChanged={ov.reload} />
    )}
    {tab === 'unit-costs' && (
      <UnitCostsTab plants={plants} plantId={plantId} canEdit={canEdit} canApprove={canApprove} focusId={focusId} onChanged={ov.reload} />
    )}
    {tab === 'ar-ledgers' && (
      <ArLedgersTab plants={plants} plantId={plantId} canEdit={canEdit} focusId={focusId} onChanged={ov.reload} />
    )}
  </>
}

function BudgetsTab({ plants, plantId, canEdit, focusId, onChanged }) {
  const [alertLevel, setAlertLevel] = useState('')
  const [costCenter, setCostCenter] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [createOpen, setCreateOpen] = useState(false)
  const [expRow, setExpRow] = useState(null)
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
        empty="暂无全面预算记录"
        columns={[
          { k: 'budgetCode', t: '预算编码', w: 145, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><b style={NUM_STYLE}>{r.budgetCode}</b><FocusBadge id={r.id} focusId={focusId} /></div> },
          { k: 'plantName', t: '厂站', w: 110, r: r => r.plantName || '--' },
          { k: 'costCenter', t: '成本中心 / 科目', w: 150, r: r => <span>{r.costCenter} <span className="biz-muted">· {r.category}</span></span> },
          { k: 'annualBudgetWan', t: '年度预算(万)', w: 105, num: true, r: r => fmtVal(r.annualBudgetWan) },
          { k: 'executedWan', t: '已执行(万)', w: 100, num: true, r: r => fmtVal(r.executedWan) },
          { k: 'committedWan', t: '已承诺(万)', w: 100, num: true, r: r => fmtVal(r.committedWan) },
          {
            k: 'execRatePct', t: '执行率 / 灯号', w: 155, r: r => (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
                <span style={{ ...NUM_STYLE, fontWeight: 600, color: r.alertLevel === 'red' ? '#dc2626' : r.alertLevel === 'yellow' ? '#d97706' : '#059669' }}>
                  {fmtVal(r.execRatePct, 2)}%
                </span>
                {tagOf(ALERT_META, r.alertLevel)}
              </div>
            ),
          },
          { k: 'ownerName', t: '责任人', w: 86, r: r => r.ownerName || '--' },
          { k: 'status', t: '状态', w: 80, r: r => r.status === 'locked' ? <Tag c="gray" icon="lock">已锁定</Tag> : <Tag c="blue">执行中</Tag> },
          { k: 'note', t: '说明/超支原因', w: 180, r: r => <span className="biz-muted" style={{ fontSize: 12 }}>{r.note || '--'}</span> },
          {
            k: 'op', t: '操作', w: 135, fixed: 'right', r: r => canEdit && r.status !== 'locked' ? (
              <div style={{ display: 'flex', gap: 6 }}>
                <Btn sm kind="pri" onClick={() => setExpRow(r)}>录入发生额</Btn>
              </div>
            ) : <span className="biz-muted">{r.status === 'locked' ? '已锁定' : '只读'}</span>,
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
          if (x) { setExpRow(null); st.reload(); onChanged() }
        })}
      />
    )}
  </>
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

function UnitCostsTab({ plants, plantId, canEdit, canApprove, focusId, onChanged }) {
  const [plantType, setPlantType] = useState('')
  const [status, setStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [editRow, setEditRow] = useState(null)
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
      sub="万元 ÷ 万m³ = 元/m³"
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
        empty="暂无吨水全成本核算记录"
        columns={[
          { k: 'costCode', t: '核算单号', w: 145, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><b style={NUM_STYLE}>{r.costCode}</b><FocusBadge id={r.id} focusId={focusId} /></div> },
          { k: 'plantName', t: '厂站 / 类型', w: 145, r: r => <div>{r.plantName || '--'}<div style={{ marginTop: 2 }}>{tagOf(PLANT_TYPE_META, r.plantType)}</div></div> },
          { k: 'period', t: '账期', w: 82, r: r => <span style={NUM_STYLE}>{r.period}</span> },
          { k: 'volumeWanM3', t: '水量(万m³)', w: 94, num: true, r: r => fmtVal(r.volumeWanM3) },
          { k: 'totalCostWan', t: '总成本(万)', w: 96, num: true, r: r => <b>{fmtVal(r.totalCostWan)}</b> },
          { k: 'unitCostYuan', t: '吨水成本(元/m³)', w: 118, num: true, r: r => <b style={{ color: r.benchmarkYuan > 0 && r.unitCostYuan > r.benchmarkYuan ? '#dc2626' : '#059669' }}>{fmtVal(r.unitCostYuan, 4)}</b> },
          { k: 'benchmarkYuan', t: '标杆 / 偏差', w: 115, num: true, r: r => <span>{fmtVal(r.benchmarkYuan, 2)}<div className="biz-muted" style={{ fontSize: 11 }}>{r.variancePct == null ? '--' : `${r.variancePct > 0 ? '+' : ''}${fmtVal(r.variancePct, 1)}%`}</div></span> },
          { k: 'status', t: '状态', w: 100, r: r => tagOf(COST_STATUS_META, r.status) },
          {
            k: 'op', t: '操作', w: 130, fixed: 'right', r: r => r.status === 'confirmed'
              ? <span className="biz-muted">已锁定归档</span>
              : <div style={{ display: 'flex', gap: 6 }}>
                {canEdit && <Btn sm onClick={() => setEditRow(r)}>编辑</Btn>}
                {canApprove && <Btn sm kind="ok" disabled={busy} onClick={() => confirmRow(r)}>核定</Btn>}
              </div>,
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
  </>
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

function ArLedgersTab({ plants, plantId, canEdit, focusId, onChanged }) {
  const [agingBucket, setAgingBucket] = useState('')
  const [dunningStatus, setDunningStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [createOpen, setCreateOpen] = useState(false)
  const [collectRow, setCollectRow] = useState(null)
  const [dunRow, setDunRow] = useState(null)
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
        empty="暂无应收账龄记录"
        columns={[
          { k: 'ledgerCode', t: '台账编码', w: 140, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><b style={NUM_STYLE}>{r.ledgerCode}</b><FocusBadge id={r.id} focusId={focusId} /></div> },
          { k: 'customerName', t: '客户名称 / 类型', w: 220, r: r => <div><b>{r.customerName}</b><div className="biz-muted" style={{ fontSize: 12 }}>{CUST_TYPE_NAME[r.customerType] || r.customerType} · {r.contractNo || '--'}</div></div> },
          { k: 'receivableWan', t: '应收(万)', w: 92, num: true, r: r => fmtVal(r.receivableWan) },
          { k: 'outstandingWan', t: '未收余额(万)', w: 100, num: true, r: r => <b style={{ color: r.outstandingWan > 0 ? '#dc2626' : '#059669' }}>{fmtVal(r.outstandingWan)}</b> },
          { k: 'agingBucket', t: '账龄 / 逾期', w: 105, r: r => <span style={NUM_STYLE}>{r.agingBucket}天<div className="biz-muted" style={{ fontSize: 11 }}>{r.overdueDays} 天</div></span> },
          { k: 'badDebtProvisionWan', t: '坏账准备(万)', w: 105, num: true, r: r => <span>{fmtVal(r.badDebtProvisionWan)}<div className="biz-muted" style={{ fontSize: 11 }}>({fmtVal(r.badDebtRatePct, 0)}%)</div></span> },
          { k: 'dunningStatus', t: '催收状态', w: 115, r: r => tagOf(DUNNING_META, r.dunningStatus) },
          { k: 'lastDunningNote', t: '最新催收记录', w: 170, r: r => <span className="biz-muted" style={{ fontSize: 12 }}>{r.lastDunningNote || '--'}{r.lastDunningAt ? ` (${fmtT(r.lastDunningAt)})` : ''}</span> },
          {
            k: 'op', t: '操作', w: 145, fixed: 'right', r: r => r.dunningStatus === 'settled' || !canEdit
              ? <span className="biz-muted">{r.dunningStatus === 'settled' ? '已结清' : '只读'}</span>
              : <div style={{ display: 'flex', gap: 6 }}>
                <Btn sm kind="ok" onClick={() => setCollectRow(r)}>回款</Btn>
                <Btn sm kind="pri" onClick={() => setDunRow(r)}>催收</Btn>
              </div>,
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
        onSubmit={body => run(() => biz.post(`/t48-budget-safety/ar-ledgers/${collectRow.id}/collect`, body), '回款已入账').then(x => {
          if (x) { setCollectRow(null); st.reload(); onChanged() }
        })}
      />
    )}

    {dunRow && (
      <ArDunningModal
        row={dunRow}
        busy={busy}
        onClose={() => setDunRow(null)}
        onSubmit={body => run(() => biz.post(`/t48-budget-safety/ar-ledgers/${dunRow.id}/dunning`, body), '催收记录已登记').then(x => {
          if (x) { setDunRow(null); st.reload(); onChanged() }
        })}
      />
    )}
  </>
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
  const [note, setNote] = useState('')
  const save = () => {
    const n = parseNumStrict(amount)
    if (n == null || !Number.isFinite(n) || n <= 0) return window.alert('回款金额须大于 0')
    if (n > row.outstandingWan + 0.0001) return window.alert(`回款金额不可超过未收余额 ${fmtVal(row.outstandingWan)} 万元`)
    onSubmit({ amountWan: n, note: note.trim() })
  }
  return <Modal title={`登记回款 · ${row.ledgerCode}`} onClose={onClose} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="ok" loading={busy} onClick={save}>确认入账</Btn>
  </>}>
    <div className="biz-alert" style={{ marginBottom: 12 }}>
      客户：<b>{row.customerName}</b> · 未收余额：<b style={{ color: '#dc2626', ...NUM_STYLE }}>{fmtVal(row.outstandingWan)} 万元</b><br />
      全额清零后系统将自动置为「已全额结清」，逾期天数与坏账准备自动归零。
    </div>
    <div className="biz-form">
      <Field label="本次回款金额(万元)" req><Input type="number" step="0.01" value={amount} onChange={setAmount} placeholder={`<= ${fmtVal(row.outstandingWan)}`} /></Field>
      <Field label="回款备注 / 银行流水号"><Area value={note} onChange={setNote} /></Field>
    </div>
  </Modal>
}

function ArDunningModal({ row, busy, onClose, onSubmit }) {
  const [status, setStatus] = useState(row.dunningStatus === 'normal' ? 'reminded' : row.dunningStatus === 'reminded' ? 'escalated' : 'legal')
  const [note, setNote] = useState('')
  const save = () => {
    if (!note.trim()) return window.alert('请填写催收记录说明')
    onSubmit({ dunningStatus: status, note: note.trim() })
  }
  return <Modal title={`催收登记 · ${row.ledgerCode}`} onClose={onClose} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={save}>保存催收记录</Btn>
  </>}>
    <div className="biz-form">
      <Field label="更新催收状态" req><Select value={status} onChange={setStatus} options={DUNNING_OPTS} /></Field>
      <Field label="催收沟通记录 / 法务函件说明" req><Area value={note} onChange={setNote} placeholder="必填：记录联系人、承诺付款时间或法务进展" /></Field>
    </div>
  </Modal>
}
