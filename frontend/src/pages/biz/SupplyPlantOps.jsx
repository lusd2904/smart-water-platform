// T49-01：供水制水厂生产运行、滤池反洗/消毒CT值精算、取水许可与 GB 5749-2022 97项水质全分析公示
import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, BizIcon, Card, Stat, Tag, Btn, Tabs,
  Table, Pager, Drawer, Modal, Field, Input, Area, Select, Check, PlantSelect, Search,
  FilterBar, BizChart, Steps, AttachPanel, toast, askText, fmtN, fmtT, today,
} from './kit'
import { exportCsv } from './ReportMonthly'

const NUM_STYLE = { fontVariantNumeric: 'tabular-nums' }
const PAGE_SIZE = 15

const LOG_STATUS_META = {
  draft: ['orange', '草稿待确认'],
  confirmed: ['green', '已确认出厂'],
}

const FILTER_STATUS_META = {
  normal: ['green', '工艺正常'],
  warning: ['red', '指标预警'],
  rectified: ['blue', '已整改闭环'],
}

const PERMIT_STATUS_META = {
  valid: ['green', '正常有效'],
  expiring: ['orange', '临期预警'],
  over_quota: ['red', '超配额预警'],
  expired: ['gray', '已过期'],
}

const SOURCE_TYPE_OPTS = [
  { v: 'lake', n: '湖泊水源' },
  { v: 'river', n: '江河水源' },
  { v: 'reservoir', n: '水库水源' },
  { v: 'groundwater', n: '地下水源' },
]

const GRADE_OPTS = [
  { v: 'I', n: 'I 类' },
  { v: 'II', n: 'II 类' },
  { v: 'III', n: 'III 类' },
  { v: 'IV', n: 'IV 类' },
]

const REPORT_TYPE_OPTS = [
  { v: 'full_97', n: '97项全分析（半年）' },
  { v: 'routine_43', n: '43项常规（月度）' },
  { v: 'daily_9', n: '9项快检（每日）' },
]

const REPORT_TYPE_ITEMS = {
  full_97: 97,
  routine_43: 43,
  daily_9: 9,
}

const REPORT_STATUS_META = {
  draft: ['gray', '待审核'],
  reviewed: ['blue', '已审核待公示'],
  published: ['green', '已公示发布'],
}

const SAMPLE_POINT_OPTS = ['出厂水', '管网末梢水', '二次供水龙头水']

const FILTER_GROUP_OPTS = ['1# V型滤池', '2# V型滤池', '1# 炭砂生物滤池', '2# 炭砂生物滤池', '超滤膜组A', '超滤膜组B', '1# 虹吸滤池', '2# 翻板滤池']

function showN(v, digits = 2) {
  if (v == null || v === '' || Number.isNaN(Number(v))) return '--'
  return fmtN(Number(v), digits)
}

function showPct(v, digits = 2) {
  if (v == null || v === '' || Number.isNaN(Number(v))) return '--'
  return `${fmtN(Number(v), digits)}%`
}

function parseJsonObj(raw) {
  if (!raw) return null
  try {
    const o = typeof raw === 'string' ? JSON.parse(raw) : raw
    return o && typeof o === 'object' ? o : null
  } catch {
    return null
  }
}

export default function SupplyPlantOps() {
  const [qs, setQs] = useQS()
  const rawTab = qs('tab')
  const tab = ['plant-logs', 'filter-disinfect', 'intake-permits', 'gb5749'].includes(rawTab) ? rawTab : 'plant-logs'
  const focusId = Number(qs('id')) || null
  const topPlantId = qs('plantId')
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('report.daily.edit') || can('order.dispatch.edit')
  const canApprove = can('report.daily.approve') || can('assess.score')
  const canLabEdit = can('report.lab.edit') || can('report.daily.edit')

  const ov = useLoad(() => biz.get('/t48-supply-rural/overview', { plantId: topPlantId }), [topPlantId])
  const d = ov.data

  const dailyTrendOpt = useMemo(() => {
    const list = d?.plantDailyTrend || []
    if (!list.length) return null
    return {
      legend: { data: ['日出厂水量(万m³)', '综合自用水率(%)'], top: 0, left: 'center' },
      grid: { left: 54, right: 56, top: 52, bottom: 34 },
      xAxis: { type: 'category', data: list.map(x => String(x.date || '').slice(5)), axisLabel: { fontSize: 11 } },
      yAxis: [
        { type: 'value', name: '万m³', min: 0 },
        { type: 'value', name: '自用水率(%)', min: 0, max: 8 },
      ],
      tooltip: { trigger: 'axis' },
      series: [
        { name: '日出厂水量(万m³)', type: 'bar', barMaxWidth: 26, itemStyle: { color: '#1677ff', borderRadius: [4, 4, 0, 0] }, data: list.map(x => x.treatedWanM3 ?? null) },
        { name: '综合自用水率(%)', type: 'line', yAxisIndex: 1, smooth: true, itemStyle: { color: '#0ea5e9' }, data: list.map(x => x.selfUseRatePct ?? null) },
      ],
    }
  }, [d?.plantDailyTrend])

  const ctChartOpt = useMemo(() => {
    const list = d?.filterSeries || []
    if (!list.length) return null
    return {
      legend: { data: ['平均实测CT值(mg·min/L)', '最低核定CT限值(mg·min/L)', '泵组效率(%)'], top: 0, left: 'center' },
      grid: { left: 56, right: 56, top: 52, bottom: 36 },
      xAxis: { type: 'category', data: list.map(x => x.name), axisLabel: { interval: 0, fontSize: 11, rotate: list.length > 4 ? 14 : 0 } },
      yAxis: [
        { type: 'value', name: 'CT值', min: 0 },
        { type: 'value', name: '泵效(%)', min: 50, max: 100 },
      ],
      tooltip: { trigger: 'axis' },
      series: [
        { name: '平均实测CT值(mg·min/L)', type: 'bar', barMaxWidth: 24, itemStyle: { color: '#10b981', borderRadius: [4, 4, 0, 0] }, data: list.map(x => x.avgCtValue ?? null) },
        { name: '最低核定CT限值(mg·min/L)', type: 'line', symbol: 'diamond', symbolSize: 7, itemStyle: { color: '#ef4444' }, lineStyle: { type: 'dashed' }, data: list.map(x => x.ctRequired ?? null) },
        { name: '泵组效率(%)', type: 'line', yAxisIndex: 1, smooth: true, itemStyle: { color: '#8b5cf6' }, data: list.map(x => x.pumpEffPct ?? null) },
      ],
    }
  }, [d?.filterSeries])

  const plantChartOpt = useMemo(() => {
    const list = d?.plantLogSeries || []
    if (!list.length) return null
    return {
      legend: { data: ['累计出厂量(万m³)', '平均自用水率(%)'], top: 0, left: 'center' },
      grid: { left: 56, right: 56, top: 52, bottom: 36 },
      xAxis: { type: 'category', data: list.map(x => x.name), axisLabel: { interval: 0, fontSize: 11, rotate: list.length > 4 ? 14 : 0 } },
      yAxis: [
        { type: 'value', name: '万m³', min: 0 },
        { type: 'value', name: '自用水率(%)', min: 0, max: 10 },
      ],
      tooltip: { trigger: 'axis' },
      series: [
        { name: '累计出厂量(万m³)', type: 'bar', barMaxWidth: 28, itemStyle: { color: '#0284c7', borderRadius: [4, 4, 0, 0] }, data: list.map(x => x.treatedWanM3 ?? null) },
        { name: '平均自用水率(%)', type: 'line', yAxisIndex: 1, smooth: true, itemStyle: { color: '#f59e0b' }, data: list.map(x => x.selfUseRatePct ?? null) },
      ],
    }
  }, [d?.plantLogSeries])

  const quotaChartOpt = useMemo(() => {
    const list = d?.intakeQuotaSeries || []
    if (!list.length) return null
    return {
      legend: { data: ['年度取水配额占用率(%)'], top: 0, left: 'center' },
      grid: { left: 54, right: 60, top: 52, bottom: 38 },
      xAxis: { type: 'category', data: list.map(x => x.label), axisLabel: { interval: 0, fontSize: 11, rotate: list.length > 4 ? 14 : 0 } },
      yAxis: { type: 'value', name: '占用率(%)', min: 0 },
      tooltip: {
        trigger: 'axis',
        valueFormatter: v => (v == null ? '--' : `${fmtN(v, 2)}%`),
      },
      series: [
        {
          name: '年度取水配额占用率(%)',
          type: 'bar',
          barMaxWidth: 30,
          data: list.map(x => ({
            value: x.usagePct ?? null,
            itemStyle: { color: Number(x.usagePct) > 100 ? '#ef4444' : Number(x.usagePct) >= 90 ? '#f59e0b' : '#1677ff', borderRadius: [4, 4, 0, 0] },
          })),
          markLine: {
            symbol: 'none',
            lineStyle: { color: '#ef4444', type: 'dashed' },
            label: { formatter: '100%红线', color: '#ef4444' },
            data: [{ yAxis: 100 }],
          },
        },
      ],
    }
  }, [d?.intakeQuotaSeries])

  return <>
    <div className="biz-page-hd">
      <div>
        <h2 className="biz-page-t">供水制水厂核心工艺链、取水许可与水质全分析公示</h2>
        <div className="biz-page-s">
          混凝沉淀 → 滤池反冲洗 → 消毒 CT 值精算 → 清水池 → 二级泵房能效 · 取水总量红线管控 · GB 5749-2022（43常规+54扩展=97项）分组明细与公示打印
        </div>
      </div>
    </div>

    <FilterBar right={<Btn sm icon="refresh" onClick={ov.reload}>刷新总览</Btn>}>
      <PlantSelect bizType="water_supply" value={topPlantId} onChange={v => setQs({ plantId: v, id: '' })} />
    </FilterBar>

    <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', marginBottom: 12 }}>
      <Stat k="制水总出厂量" v={showN(d?.totalTreatedWanM3, 2)} unit="万m³" icon="drop" tone="blue" sub={`生产台账 ${d?.plantLogCount ?? '--'} 条 · 合格率 ${showPct(d?.plantQualityPassPct, 1)}`} />
      <Stat k="CT 消毒达标率" v={showN(d?.ctPassRatePct, 2)} unit="%" icon="activity" tone={d?.ctPassRatePct != null && Number(d.ctPassRatePct) < 100 ? 'orange' : 'green'} color={d?.ctPassRatePct != null && Number(d.ctPassRatePct) < 100 ? '#d97706' : '#047857'} sub={`平均 CT ${showN(d?.avgCtValue, 2)} mg·min/L · 预警 ${d?.filterWarningCount ?? '--'} 条`} />
      <Stat k="泵组综合效率" v={showN(d?.avgPumpEffPct, 2)} unit="%" icon="zap" tone="purple" color="#6d28d9" sub={`平均过滤周期 ${showN(d?.filterBackwashAvgH, 1)} h`} />
      <Stat k="平均自用水率" v={showN(d?.avgSelfUseRatePct, 2)} unit="%" icon="gauge" tone="aqua" color={d?.avgSelfUseRatePct != null && Number(d.avgSelfUseRatePct) > 5 ? '#d97706' : '#047857'} sub="行业内控基准 ≤ 5.0%" />
      <Stat k="GB 5749 合格率" v={showN(d?.gb5749PassRatePct, 2)} unit="%" icon="flask" tone="green" color="#047857" sub={`97项全分析 ${d?.gb5749Full97Count ?? '--'} 份 / 共 ${d?.gb5749ReportCount ?? '--'} 份`} />
      <Stat k="取水配额综合占用" v={showN(d?.intakeQuotaUsagePct, 2)} unit="%" icon="shield" tone={Number(d?.overQuotaCount) > 0 ? 'red' : 'blue'} color={Number(d?.overQuotaCount) > 0 ? '#dc2626' : undefined} sub={`超配额预警 ${d?.overQuotaCount ?? '--'} 证 / 共 ${d?.intakePermitCount ?? '--'} 证`} />
    </div>

    <div className="biz-grid2" style={{ marginBottom: 12 }}>
      <Card title="近多日制水出厂量与自用水率趋势" icon="chart" sub="连续运行监测曲线">
        <BizChart option={dailyTrendOpt} height={240} />
      </Card>
      <Card title="各水厂实测 CT 值 vs 低温核定限值" icon="activity" sub="水温<10℃执行15.0 mg·min/L">
        <BizChart option={ctChartOpt} height={240} />
      </Card>
      <Card title="各水厂累计制水量与自用水率对比" icon="factory" sub="质量守恒与能耗基准">
        <BizChart option={plantChartOpt} height={240} />
      </Card>
      <Card title="水源地年度取水配额占用进度" icon="target" sub="红线 100% 预警">
        <BizChart option={quotaChartOpt} height={240} />
      </Card>
    </div>

    {focusId && (
      <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, marginBottom: 12, background: '#eff6ff', borderColor: '#bfdbfe', color: '#1e3a8a' }}>
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          <BizIcon n="pin" s={15} c="#1677ff" />
          已定位记录 <b>#{focusId}</b>，对应表格行已高亮显示。
        </span>
        <Btn sm onClick={() => setQs({ id: '' })}>清除定位</Btn>
      </div>
    )}

    <Tabs
      value={tab}
      onChange={k => setQs({ tab: k, id: '' })}
      items={[
        { k: 'plant-logs', n: '制水生产运行与趋势', icon: 'factory', c: d?.plantLogCount },
        { k: 'filter-disinfect', n: '滤池反冲洗、消毒CT值与泵效', icon: 'sliders', c: d?.filterWarningCount || null },
        { k: 'intake-permits', n: '水源地取水许可与红线配额', icon: 'shield', c: d?.overQuotaCount || null },
        { k: 'gb5749', n: 'GB 5749-2022 97项全分析公示', icon: 'flask', c: d?.gb5749ReportCount },
      ]}
    />

    {tab === 'plant-logs' && (
      <PlantLogsTab topPlantId={topPlantId} focusId={focusId} canEdit={canEdit} canApprove={canApprove} onChanged={ov.reload} />
    )}
    {tab === 'filter-disinfect' && (
      <FilterDisinfectTab topPlantId={topPlantId} focusId={focusId} canEdit={canEdit} canApprove={canApprove} onChanged={ov.reload} />
    )}
    {tab === 'intake-permits' && (
      <IntakePermitsTab topPlantId={topPlantId} focusId={focusId} canEdit={canEdit} onChanged={ov.reload} />
    )}
    {tab === 'gb5749' && (
      <Gb5749Tab topPlantId={topPlantId} focusId={focusId} canLabEdit={canLabEdit} canApprove={canApprove} onChanged={ov.reload} />
    )}
  </>
}

// ---------------------------------------------------------------- Tab 1：制水生产运行与全景详情抽屉

function PlantLogsTab({ topPlantId, focusId, canEdit, canApprove, onChanged }) {
  const plants = usePlants()
  const [status, setStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [openCreate, setOpenCreate] = useState(false)
  const [detailId, setDetailId] = useState(null)
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t48-supply-rural/plant-logs', { plantId: topPlantId, status, kw, page, size: PAGE_SIZE }),
    [topPlantId, status, kw, page],
  )
  const rows = st.data?.list || []

  const detailSt = useLoad(
    () => detailId ? biz.get(`/t48-supply-rural/plant-logs/${detailId}/detail`) : Promise.resolve(null),
    [detailId],
  )
  const dt = detailSt.data

  const [form, setForm] = useState(() => ({
    plantId: topPlantId || '',
    waterworksName: '',
    logDate: today(),
    designCapWanM3D: '40',
    rawWaterWanM3: '',
    treatedWanM3: '',
    rawTurbidityNtu: '8.5',
    outTurbidityNtu: '0.15',
    outResidualCl: '0.62',
    pipeEndCl: '0.26',
    outPressureMpa: '0.34',
    powerKwhKm3: '250',
    pacDosageMgL: '14.5',
    chlorineDosageMgL: '1.85',
    operatorName: '',
    note: '',
  }))

  const submitCreate = () => {
    const pid = Number(form.plantId || topPlantId || plants[0]?.id)
    if (!pid) return toast.err('请选择所属厂站')
    const raw = Number(form.rawWaterWanM3)
    const treated = Number(form.treatedWanM3)
    if (!Number.isFinite(raw) || raw <= 0) return toast.err('取原水量必须大于 0')
    if (!Number.isFinite(treated) || treated < 0) return toast.err('制水出厂量必须为非负数值')
    run(() => biz.post('/t48-supply-rural/plant-logs', {
      plantId: pid,
      waterworksName: form.waterworksName,
      logDate: form.logDate,
      designCapWanM3D: Number(form.designCapWanM3D),
      rawWaterWanM3: raw,
      treatedWanM3: treated,
      rawTurbidityNtu: Number(form.rawTurbidityNtu),
      outTurbidityNtu: Number(form.outTurbidityNtu),
      outResidualCl: Number(form.outResidualCl),
      pipeEndCl: Number(form.pipeEndCl),
      outPressureMpa: Number(form.outPressureMpa),
      powerKwhKm3: Number(form.powerKwhKm3),
      pacDosageMgL: Number(form.pacDosageMgL),
      chlorineDosageMgL: Number(form.chlorineDosageMgL),
      operatorName: form.operatorName,
      note: form.note,
    }), '制水运行日志已录入').then(res => {
      if (res) { setOpenCreate(false); st.reload(); onChanged() }
    })
  }

  const doConfirm = async (row, e) => {
    if (e) e.stopPropagation()
    let note = row.note || ''
    if (!row.qualityPass) {
      const inp = await askText('水质未达标，请填写异常处置说明后确认', {
        required: true, danger: true, placeholder: '必填：排泥/补氯/复检措施',
      })
      if (inp == null) return
      note = inp
    }
    run(() => biz.post(`/t48-supply-rural/plant-logs/${row.id}/confirm`, { note }), '已确认出厂台账')
      .then(res => { if (res) { st.reload(); detailSt.reload(); onChanged() } })
  }

  const doExport = () => {
    exportCsv('制水厂生产运行台账.csv',
      ['日志编码', '制水厂', '日期', '取原水(万m³)', '出厂水(万m³)', '自用水率(%)', '原水浊度', '出厂浊度', '出厂余氯', '末梢余氯', '千吨水电耗', '水质判定', '状态', '值班员', '备注'],
      rows.map(r => [
        r.logCode, r.waterworksName, r.logDate, r.rawWaterWanM3, r.treatedWanM3, r.selfUseRatePct,
        r.rawTurbidityNtu, r.outTurbidityNtu, r.outResidualCl, r.pipeEndCl, r.powerKwhKm3,
        r.qualityPass ? '合格' : '超标', LOG_STATUS_META[r.status]?.[1] || r.status, r.operatorName, r.note,
      ]))
  }

  const cols = [
    { k: 'logCode', t: '日志编码', w: 145 },
    { k: 'waterworksName', t: '制水厂', w: 124 },
    { k: 'logDate', t: '日期', w: 102 },
    { k: 'rawWaterWanM3', t: '取原水(万m³)', num: true, r: r => <span style={NUM_STYLE}>{showN(r.rawWaterWanM3, 2)}</span> },
    { k: 'treatedWanM3', t: '出厂量(万m³)', num: true, r: r => <span style={NUM_STYLE}>{showN(r.treatedWanM3, 2)}</span> },
    { k: 'selfUseRatePct', t: '自用水率', num: true, r: r => <span style={{ ...NUM_STYLE, color: Number(r.selfUseRatePct) > 5 ? '#d97706' : '#047857' }}>{showPct(r.selfUseRatePct, 2)}</span> },
    { k: 'outTurbidityNtu', t: '出厂浊度(NTU)', num: true, r: r => <span style={{ ...NUM_STYLE, color: Number(r.outTurbidityNtu) > 1 ? '#dc2626' : undefined }}>{showN(r.outTurbidityNtu, 2)}</span> },
    { k: 'outResidualCl', t: '出厂余氯', num: true, r: r => <span style={NUM_STYLE}>{showN(r.outResidualCl, 2)}</span> },
    { k: 'pipeEndCl', t: '末梢余氯', num: true, r: r => <span style={NUM_STYLE}>{showN(r.pipeEndCl, 2)}</span> },
    { k: 'powerKwhKm3', t: '千吨水电耗', num: true, r: r => <span style={NUM_STYLE}>{showN(r.powerKwhKm3, 1)}</span> },
    { k: 'qualityPass', t: 'GB5749判定', w: 94, r: r => r.qualityPass ? <Tag c="green" dot>合格</Tag> : <Tag c="red" dot>超标</Tag> },
    { k: 'status', t: '状态', w: 96, r: r => <Tag c={LOG_STATUS_META[r.status]?.[0] || 'gray'}>{LOG_STATUS_META[r.status]?.[1] || r.status}</Tag> },
    { k: 'op', t: '操作', w: 158, fixed: 'right', r: r => (
      <div style={{ display: 'inline-flex', gap: 6 }} onClick={e => e.stopPropagation()}>
        <Btn sm icon="eye" onClick={() => setDetailId(r.id)}>详情</Btn>
        {r.status === 'draft' && canApprove
          ? <Btn sm kind="ok" loading={busy} onClick={e => doConfirm(r, e)}>确认</Btn>
          : null}
      </div>
    ) },
  ]

  return <Card title="制水厂生产运行与工艺质控日报" icon="factory" sub="点击任意行查看质量守恒核算、关联滤池CT值与取水配额全景" flush>
    <div style={{ padding: '12px 14px 0' }}>
      <FilterBar right={<>
        <Btn sm icon="file" onClick={doExport} disabled={!rows.length}>导出CSV</Btn>
        <Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>
        {canEdit && <Btn sm kind="pri" icon="plus" onClick={() => setOpenCreate(true)}>录入日报</Btn>}
      </>}>
        <Select value={status} onChange={v => { setStatus(v); setPage(1) }} all="全部状态"
          options={[{ v: 'draft', n: '草稿待确认' }, { v: 'confirmed', n: '已确认出厂' }]} />
        <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="编码/水厂/值班员" />
      </FilterBar>
    </div>
    <Table columns={cols} rows={rows} loading={st.loading} selected={focusId} onRow={r => setDetailId(r.id)} empty="暂无制水运行记录" />
    <div style={{ padding: '0 14px 12px' }}>
      <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />
    </div>

    {openCreate && (
      <Modal title="录入制水厂生产运行日志" onClose={() => setOpenCreate(false)} width={640}
        footer={<><Btn onClick={() => setOpenCreate(false)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitCreate}>保存草稿</Btn></>}>
        <div className="biz-grid2">
          <Field label="所属厂站" req><PlantSelect bizType="water_supply" value={form.plantId} onChange={v => setForm(f => ({ ...f, plantId: v }))} all={false} /></Field>
          <Field label="制水厂名称" req><Input value={form.waterworksName} onChange={v => setForm(f => ({ ...f, waterworksName: v }))} placeholder="如：白洋湾水厂" /></Field>
          <Field label="运行日期" req><Input type="date" value={form.logDate} onChange={v => setForm(f => ({ ...f, logDate: v }))} /></Field>
          <Field label="设计规模 (万m³/d)"><Input type="number" value={form.designCapWanM3D} onChange={v => setForm(f => ({ ...f, designCapWanM3D: v }))} /></Field>
          <Field label="取原水量 (万m³)" req><Input type="number" value={form.rawWaterWanM3} onChange={v => setForm(f => ({ ...f, rawWaterWanM3: v }))} /></Field>
          <Field label="制水出厂量 (万m³)" req><Input type="number" value={form.treatedWanM3} onChange={v => setForm(f => ({ ...f, treatedWanM3: v }))} /></Field>
          <Field label="原水浊度 (NTU)"><Input type="number" value={form.rawTurbidityNtu} onChange={v => setForm(f => ({ ...f, rawTurbidityNtu: v }))} /></Field>
          <Field label="出厂水浊度 (NTU)" hint="GB 5749 限值 ≤ 1.0"><Input type="number" value={form.outTurbidityNtu} onChange={v => setForm(f => ({ ...f, outTurbidityNtu: v }))} /></Field>
          <Field label="出厂游离氯 (mg/L)" hint="0.3 ~ 2.0"><Input type="number" value={form.outResidualCl} onChange={v => setForm(f => ({ ...f, outResidualCl: v }))} /></Field>
          <Field label="末梢余氯 (mg/L)" hint="≥ 0.05"><Input type="number" value={form.pipeEndCl} onChange={v => setForm(f => ({ ...f, pipeEndCl: v }))} /></Field>
          <Field label="千吨水电耗 (kWh/千m³)"><Input type="number" value={form.powerKwhKm3} onChange={v => setForm(f => ({ ...f, powerKwhKm3: v }))} /></Field>
          <Field label="PAC 投加量 (mg/L)"><Input type="number" value={form.pacDosageMgL} onChange={v => setForm(f => ({ ...f, pacDosageMgL: v }))} /></Field>
          <Field label="次氯酸钠投加量 (mg/L)"><Input type="number" value={form.chlorineDosageMgL} onChange={v => setForm(f => ({ ...f, chlorineDosageMgL: v }))} /></Field>
          <Field label="值班员"><Input value={form.operatorName} onChange={v => setForm(f => ({ ...f, operatorName: v }))} placeholder="留空默认当前账号" /></Field>
          <Field label="备注说明" full><Area value={form.note} onChange={v => setForm(f => ({ ...f, note: v }))} rows={2} placeholder="工艺工况、反冲洗或异常处置说明" /></Field>
        </div>
      </Modal>
    )}

    {detailId && (
      <Drawer
        title={`制水运行全景档案 · ${dt?.log?.logCode || `#${detailId}`}`}
        sub={dt?.log ? `${dt.log.waterworksName} · ${dt.log.logDate} · 设计规模 ${showN(dt.log.designCapWanM3D, 1)} 万m³/d` : '正在加载关联工艺链数据…'}
        onClose={() => setDetailId(null)}
        width={780}
        footer={dt?.log?.status === 'draft' && canApprove ? (
          <Btn kind="ok" icon="checkCircle" loading={busy} onClick={() => doConfirm(dt.log)}>确认出厂台账</Btn>
        ) : null}
      >
        {detailSt.loading && !dt ? (
          <div className="biz-muted" style={{ padding: 24, textAlign: 'center' }}>正在聚合制水工艺链、取水许可与水质报告…</div>
        ) : dt?.log ? (
          <>
            <Card title="质量守恒核算与产水能耗指标" icon="drop" style={{ marginBottom: 12 }}>
              <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 10, marginBottom: 12 }}>
                <div style={{ padding: 10, borderRadius: 8, background: '#eff6ff', border: '1px solid #bfdbfe' }}>
                  <div className="biz-muted" style={{ fontSize: 12 }}>取原水量</div>
                  <div style={{ ...NUM_STYLE, fontSize: 18, fontWeight: 700, color: '#1d4ed8' }}>{showN(dt.log.rawWaterWanM3, 2)} <small style={{ fontSize: 11 }}>万m³</small></div>
                </div>
                <div style={{ padding: 10, borderRadius: 8, background: '#ecfdf5', border: '1px solid #a7f3d0' }}>
                  <div className="biz-muted" style={{ fontSize: 12 }}>制水出厂量</div>
                  <div style={{ ...NUM_STYLE, fontSize: 18, fontWeight: 700, color: '#047857' }}>{showN(dt.log.treatedWanM3, 2)} <small style={{ fontSize: 11 }}>万m³</small></div>
                </div>
                <div style={{ padding: 10, borderRadius: 8, background: '#fffbeb', border: '1px solid #fde68a' }}>
                  <div className="biz-muted" style={{ fontSize: 12 }}>厂内自用水量（守恒差）</div>
                  <div style={{ ...NUM_STYLE, fontSize: 18, fontWeight: 700, color: '#b45309' }}>{showN(dt.selfUseWanM3, 2)} <small style={{ fontSize: 11 }}>万m³</small></div>
                </div>
                <div style={{ padding: 10, borderRadius: 8, background: '#f5f3ff', border: '1px solid #ddd6fe' }}>
                  <div className="biz-muted" style={{ fontSize: 12 }}>产能负荷率</div>
                  <div style={{ ...NUM_STYLE, fontSize: 18, fontWeight: 700, color: '#6d28d9' }}>{showPct(dt.loadRatePct, 1)}</div>
                </div>
              </div>
              <div className="biz-grid2" style={{ fontSize: 13, gap: 8 }}>
                <div><span className="biz-muted">自用水率：</span><b style={NUM_STYLE}>{showPct(dt.log.selfUseRatePct, 2)}</b></div>
                <div><span className="biz-muted">千吨水电耗：</span><b style={NUM_STYLE}>{showN(dt.log.powerKwhKm3, 1)} kWh/千m³</b></div>
                <div><span className="biz-muted">原水/出厂浊度：</span><b style={NUM_STYLE}>{showN(dt.log.rawTurbidityNtu, 2)} → {showN(dt.log.outTurbidityNtu, 2)} NTU</b></div>
                <div><span className="biz-muted">出厂/末梢余氯：</span><b style={NUM_STYLE}>{showN(dt.log.outResidualCl, 2)} / {showN(dt.log.pipeEndCl, 2)} mg/L</b></div>
                <div><span className="biz-muted">PAC 投加量：</span><span style={NUM_STYLE}>{showN(dt.log.pacDosageMgL, 2)} mg/L</span></div>
                <div><span className="biz-muted">次氯酸钠投加量：</span><span style={NUM_STYLE}>{showN(dt.log.chlorineDosageMgL, 2)} mg/L</span></div>
                <div><span className="biz-muted">值班/确认人：</span>{dt.log.operatorName || '--'} / {dt.log.confirmedBy || '待确认'}</div>
                <div><span className="biz-muted">运行备注：</span>{dt.log.note || '--'}</div>
              </div>
            </Card>

            <Card title="关联水厂近期滤池反冲洗与消毒 CT 值记录" icon="sliders" sub="最近 5 条工艺单" style={{ marginBottom: 12 }} flush>
              <Table
                columns={[
                  { k: 'recordDate', t: '日期', w: 96 },
                  { k: 'filterGroup', t: '滤池组别', w: 125 },
                  { k: 'postTurbidityNtu', t: '滤后浊度', num: true, r: r => <span style={NUM_STYLE}>{showN(r.postTurbidityNtu, 2)}</span> },
                  { k: 'headLossM', t: '水损(m)', num: true, r: r => <span style={{ ...NUM_STYLE, color: Number(r.headLossM) > 2.2 ? '#dc2626' : undefined }}>{showN(r.headLossM, 2)}</span> },
                  { k: 'ctValue', t: 'CT实测/限值', num: true, r: r => <span style={NUM_STYLE}>{showN(r.ctValue, 2)} / {showN(r.ctRequired, 1)}</span> },
                  { k: 'pumpEffPct', t: '泵效(%)', num: true, r: r => <span style={NUM_STYLE}>{showN(r.pumpEffPct, 1)}</span> },
                  { k: 'ctPass', t: '判定', w: 80, r: r => r.ctPass ? <Tag c="green">达标</Tag> : <Tag c="red">偏低</Tag> },
                ]}
                rows={dt.recentFilters || []}
                empty="该水厂暂无滤池与 CT 工艺记录"
              />
            </Card>

            <Card title="关联水源地取水许可配额进度" icon="shield" style={{ marginBottom: 12 }}>
              {(dt.intakePermits || []).length ? (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
                  {dt.intakePermits.map(p => {
                    const pct = Number(p.usagePct)
                    const barColor = pct > 100 ? '#ef4444' : pct >= 90 ? '#f59e0b' : '#1677ff'
                    return (
                      <div key={p.id} style={{ padding: '10px 12px', borderRadius: 8, background: '#f8fafc', border: '1px solid #e2e8f0' }}>
                        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 6, fontSize: 13 }}>
                          <span><b>{p.sourceName}</b> <span className="biz-muted">({p.permitCode} · {p.waterQualityGrade}类)</span></span>
                          <Tag c={PERMIT_STATUS_META[p.status]?.[0] || 'gray'} dot>{PERMIT_STATUS_META[p.status]?.[1] || p.status}</Tag>
                        </div>
                        <div style={{ height: 8, borderRadius: 99, background: '#e2e8f0', overflow: 'hidden', marginBottom: 6 }}>
                          <div style={{ width: `${Math.min(100, Math.max(0, Number.isFinite(pct) ? pct : 0))}%`, height: '100%', background: barColor }} />
                        </div>
                        <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12 }} className="biz-muted">
                          <span style={NUM_STYLE}>已取 {showN(p.usedYtdWanM3, 1)} / 配额 {showN(p.annualQuotaWanM3, 1)} 万m³</span>
                          <b style={{ ...NUM_STYLE, color: barColor }}>占用率 {showPct(p.usagePct, 2)}</b>
                        </div>
                      </div>
                    )
                  })}
                </div>
              ) : <div className="biz-muted">暂无关联取水许可证</div>}
            </Card>

            <Card title="最新 GB 5749-2022 水质达标摘要" icon="flask">
              {(dt.latestReports || []).length ? (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                  {dt.latestReports.map(rep => (
                    <div key={rep.id} style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', padding: '8px 12px', borderRadius: 8, background: '#f8fafc', border: '1px solid #e2e8f0', fontSize: 13 }}>
                      <div>
                        <b>{rep.reportCode}</b> · {rep.samplePoint} · <span className="biz-muted">{rep.reportTypeName || rep.reportType} ({rep.sampleDate})</span>
                      </div>
                      <div style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
                        <span style={{ ...NUM_STYLE, fontWeight: 600, color: rep.passedItems < rep.totalItems ? '#dc2626' : '#047857' }}>{rep.passedItems}/{rep.totalItems} ({showPct(rep.passRatePct, 2)})</span>
                        <Tag c={REPORT_STATUS_META[rep.status]?.[0] || 'gray'}>{REPORT_STATUS_META[rep.status]?.[1] || rep.status}</Tag>
                      </div>
                    </div>
                  ))}
                </div>
              ) : <div className="biz-muted">暂无最新 GB 5749-2022 检测报告</div>}
            </Card>
          </>
        ) : null}
      </Drawer>
    )}
  </Card>
}

// ---------------------------------------------------------------- Tab 2：滤池反冲洗、消毒 CT 值精算与泵组能效

function FilterDisinfectTab({ topPlantId, focusId, canEdit, canApprove, onChanged }) {
  const plants = usePlants()
  const [status, setStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [openCreate, setOpenCreate] = useState(false)
  const [rectifyTarget, setRectifyTarget] = useState(null)
  const [rectifyForm, setRectifyForm] = useState({ note: '', postTurbidityNtu: '', disinfectClMgL: '', headLossM: '' })
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t48-supply-rural/filter-disinfect', { plantId: topPlantId, status, kw, page, size: PAGE_SIZE }),
    [topPlantId, status, kw, page],
  )
  const rows = st.data?.list || []

  const [form, setForm] = useState(() => ({
    plantId: topPlantId || '',
    waterworksName: '',
    recordDate: today(),
    filterGroup: '1# V型滤池',
    filterRunHours: '36',
    preTurbidityNtu: '1.45',
    postTurbidityNtu: '0.12',
    headLossM: '1.95',
    backwashMinutes: '16',
    initialDrainMin: '5',
    contactTankMin: '45',
    baffleFactor: '0.62',
    disinfectClMgL: '0.65',
    waterTempC: '8.5',
    pumpEffPct: '80.5',
    clearTankLevelPct: '64',
    operatorName: '',
    forceAbnormal: false,
    note: '',
  }))

  // 前端实时精算预览（最终以服务端结果为准）
  const preview = useMemo(() => {
    const cl = Number(form.disinfectClMgL)
    const t = Number(form.contactTankMin)
    const bf = Number(form.baffleFactor)
    const temp = Number(form.waterTempC)
    const postT = Number(form.postTurbidityNtu)
    if (!Number.isFinite(cl) || !Number.isFinite(t) || !Number.isFinite(bf) || t <= 0 || bf <= 0) return null
    const ct = Math.round(cl * t * bf * 100) / 100
    const req = temp < 10 ? 15.0 : 10.0
    const pass = ct >= req && postT <= 0.5
    return { ct, req, pass }
  }, [form.disinfectClMgL, form.contactTankMin, form.baffleFactor, form.waterTempC, form.postTurbidityNtu])

  const submitCreate = () => {
    const pid = Number(form.plantId || topPlantId || plants[0]?.id)
    if (!pid) return toast.err('请选择所属厂站')
    run(() => biz.post('/t48-supply-rural/filter-disinfect', {
      plantId: pid,
      waterworksName: form.waterworksName,
      recordDate: form.recordDate,
      filterGroup: form.filterGroup,
      filterRunHours: Number(form.filterRunHours),
      preTurbidityNtu: Number(form.preTurbidityNtu),
      postTurbidityNtu: Number(form.postTurbidityNtu),
      headLossM: Number(form.headLossM),
      backwashMinutes: Number(form.backwashMinutes),
      initialDrainMin: Number(form.initialDrainMin),
      contactTankMin: Number(form.contactTankMin),
      baffleFactor: Number(form.baffleFactor),
      disinfectClMgL: Number(form.disinfectClMgL),
      waterTempC: Number(form.waterTempC),
      pumpEffPct: Number(form.pumpEffPct),
      clearTankLevelPct: Number(form.clearTankLevelPct),
      operatorName: form.operatorName,
      forceAbnormal: form.forceAbnormal,
      note: form.note,
    }), '滤池反冲洗与消毒 CT 记录已入库').then(res => {
      if (res) { setOpenCreate(false); st.reload(); onChanged() }
    })
  }

  const submitRectify = () => {
    if (!rectifyForm.note.trim()) return toast.err('请填写整改闭环说明')
    const payload = { note: rectifyForm.note.trim() }
    if (rectifyForm.postTurbidityNtu !== '') payload.postTurbidityNtu = Number(rectifyForm.postTurbidityNtu)
    if (rectifyForm.disinfectClMgL !== '') payload.disinfectClMgL = Number(rectifyForm.disinfectClMgL)
    if (rectifyForm.headLossM !== '') payload.headLossM = Number(rectifyForm.headLossM)
    run(() => biz.post(`/t48-supply-rural/filter-disinfect/${rectifyTarget.id}/rectify`, payload), '已完成整改闭环并重算 CT 值')
      .then(res => { if (res) { setRectifyTarget(null); st.reload(); onChanged() } })
  }

  const doExport = () => {
    exportCsv('滤池反冲洗与消毒CT值台账.csv',
      ['记录编码', '制水厂', '日期', '滤池组别', '过滤周期(h)', '滤前浊度', '滤后浊度', '水头损失(m)', '反洗历时(min)', '初滤排放(min)', '接触时间T(min)', '折流系数', '游离氯C(mg/L)', '水温(℃)', 'CT实测', 'CT限值', 'CT达标', '泵组效率(%)', '清水池液位(%)', '状态', '值班员', '备注'],
      rows.map(r => [
        r.recordCode, r.waterworksName, r.recordDate, r.filterGroup, r.filterRunHours,
        r.preTurbidityNtu, r.postTurbidityNtu, r.headLossM, r.backwashMinutes, r.initialDrainMin,
        r.contactTankMin, r.baffleFactor, r.disinfectClMgL, r.waterTempC, r.ctValue, r.ctRequired,
        r.ctPass ? '达标' : '未达标', r.pumpEffPct, r.clearTankLevelPct,
        FILTER_STATUS_META[r.status]?.[1] || r.status, r.operatorName, r.note,
      ]))
  }

  const cols = [
    { k: 'recordCode', t: '工艺单号', w: 155 },
    { k: 'waterworksName', t: '制水厂', w: 120 },
    { k: 'recordDate', t: '日期', w: 100 },
    { k: 'filterGroup', t: '滤池/膜组', w: 125 },
    { k: 'filterRunHours', t: '周期(h)', num: true, r: r => <span style={NUM_STYLE}>{showN(r.filterRunHours, 1)}</span> },
    { k: 'turb', t: '滤前/滤后(NTU)', num: true, r: r => <span style={NUM_STYLE}>{showN(r.preTurbidityNtu, 2)} → <b style={{ color: Number(r.postTurbidityNtu) <= 0.15 ? '#047857' : Number(r.postTurbidityNtu) > 0.5 ? '#dc2626' : '#d97706' }}>{showN(r.postTurbidityNtu, 2)}</b></span> },
    { k: 'headLossM', t: '水损(m)', num: true, r: r => <span style={{ ...NUM_STYLE, color: Number(r.headLossM) > 2.2 ? '#dc2626' : undefined, fontWeight: Number(r.headLossM) > 2.2 ? 600 : 400 }}>{showN(r.headLossM, 2)}</span> },
    { k: 'backwash', t: '反洗/初排(min)', num: true, r: r => <span style={NUM_STYLE}>{showN(r.backwashMinutes, 0)} / {showN(r.initialDrainMin, 1)}</span> },
    { k: 'waterTempC', t: '水温(℃)', num: true, r: r => <span style={{ ...NUM_STYLE, color: Number(r.waterTempC) < 10 ? '#0284c7' : undefined }}>{showN(r.waterTempC, 1)}</span> },
    { k: 'ct', t: 'CT实测/限值', num: true, r: r => <span style={{ ...NUM_STYLE, fontWeight: 600, color: r.ctPass ? '#047857' : '#dc2626' }}>{showN(r.ctValue, 2)} / {showN(r.ctRequired, 1)}</span> },
    { k: 'pumpEffPct', t: '泵效(%)', num: true, r: r => <span style={NUM_STYLE}>{showN(r.pumpEffPct, 1)}</span> },
    { k: 'clearTankLevelPct', t: '清水池(%)', num: true, r: r => <span style={{ ...NUM_STYLE, color: (Number(r.clearTankLevelPct) < 35 || Number(r.clearTankLevelPct) > 85) ? '#d97706' : undefined }}>{showN(r.clearTankLevelPct, 1)}</span> },
    { k: 'status', t: '状态', w: 102, r: r => <Tag c={FILTER_STATUS_META[r.status]?.[0] || 'gray'} dot>{FILTER_STATUS_META[r.status]?.[1] || r.status}</Tag> },
    { k: 'op', t: '操作', w: 105, fixed: 'right', r: r => (
      r.status === 'warning' && (canApprove || canEdit)
        ? <Btn sm kind="soft" icon="wrench" onClick={() => { setRectifyTarget(r); setRectifyForm({ note: '', postTurbidityNtu: String(r.postTurbidityNtu ?? ''), disinfectClMgL: String(r.disinfectClMgL ?? ''), headLossM: String(r.headLossM ?? '') }) }}>整改闭环</Btn>
        : <span className="biz-muted">{r.operatorName || '--'}</span>
    ) },
  ]

  return <Card title="滤池反冲洗、消毒 CT 值精算与二级泵房能效台账" icon="sliders" sub="CT = 游离氯C × 停留时间T × 折流系数(T10/T)；水温<10℃核定15.0 mg·min/L" flush>
    <div style={{ padding: '12px 14px 0' }}>
      <FilterBar right={<>
        <Btn sm icon="file" onClick={doExport} disabled={!rows.length}>导出CSV</Btn>
        <Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>
        {canEdit && <Btn sm kind="pri" icon="plus" onClick={() => setOpenCreate(true)}>录入工艺单</Btn>}
      </>}>
        <Select value={status} onChange={v => { setStatus(v); setPage(1) }} all="全部状态"
          options={[{ v: 'normal', n: '工艺正常' }, { v: 'warning', n: '指标预警' }, { v: 'rectified', n: '已整改闭环' }]} />
        <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="单号/水厂/滤池组/值班员" />
      </FilterBar>
    </div>
    <Table columns={cols} rows={rows} loading={st.loading} selected={focusId} empty="暂无滤池反冲洗与消毒 CT 记录" />
    <div style={{ padding: '0 14px 12px' }}>
      <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />
    </div>

    {openCreate && (
      <Modal title="录入滤池反冲洗与消毒 CT 值工艺单" onClose={() => setOpenCreate(false)} width={700}
        footer={<><Btn onClick={() => setOpenCreate(false)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitCreate}>保存并精算 CT</Btn></>}>
        {preview && (
          <div style={{ padding: '10px 12px', borderRadius: 8, marginBottom: 12, background: preview.pass ? '#ecfdf5' : '#fef2f2', border: `1px solid ${preview.pass ? '#a7f3d0' : '#fecaca'}`, display: 'flex', justifyContent: 'space-between', alignItems: 'center', fontSize: 13 }}>
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
              <BizIcon n={preview.pass ? 'checkCircle' : 'alert'} s={16} c={preview.pass ? '#047857' : '#dc2626'} />
              实时预核算：CT 值 <b style={NUM_STYLE}>{showN(preview.ct, 2)}</b> mg·min/L（限值 ≥ <b style={NUM_STYLE}>{showN(preview.req, 1)}</b> mg·min/L，{Number(form.waterTempC) < 10 ? '低温严格档' : '常温档'}）
            </span>
            <Tag c={preview.pass ? 'green' : 'red'}>{preview.pass ? '预判达标' : '预判预警'}</Tag>
          </div>
        )}
        <div className="biz-grid2">
          <Field label="所属厂站" req><PlantSelect bizType="water_supply" value={form.plantId} onChange={v => setForm(f => ({ ...f, plantId: v }))} all={false} /></Field>
          <Field label="制水厂名称" req><Input value={form.waterworksName} onChange={v => setForm(f => ({ ...f, waterworksName: v }))} placeholder="如：白洋湾水厂" /></Field>
          <Field label="记录日期" req><Input type="date" value={form.recordDate} onChange={v => setForm(f => ({ ...f, recordDate: v }))} /></Field>
          <Field label="滤池/膜组" req><Select value={form.filterGroup} onChange={v => setForm(f => ({ ...f, filterGroup: v }))} options={FILTER_GROUP_OPTS} /></Field>
          <Field label="过滤周期 (h)" hint="典型 24~48h"><Input type="number" value={form.filterRunHours} onChange={v => setForm(f => ({ ...f, filterRunHours: v }))} /></Field>
          <Field label="反冲洗水头损失 (m)" hint="触发值通常 1.8~2.2m"><Input type="number" value={form.headLossM} onChange={v => setForm(f => ({ ...f, headLossM: v }))} /></Field>
          <Field label="滤前沉后水浊度 (NTU)" req><Input type="number" value={form.preTurbidityNtu} onChange={v => setForm(f => ({ ...f, preTurbidityNtu: v }))} /></Field>
          <Field label="滤后水浊度 (NTU)" req hint="优质 ≤ 0.15，限值 ≤ 0.5"><Input type="number" value={form.postTurbidityNtu} onChange={v => setForm(f => ({ ...f, postTurbidityNtu: v }))} /></Field>
          <Field label="气水反洗总历时 (min)"><Input type="number" value={form.backwashMinutes} onChange={v => setForm(f => ({ ...f, backwashMinutes: v }))} /></Field>
          <Field label="初滤水排放时间 (min)" hint="防浊度穿透"><Input type="number" value={form.initialDrainMin} onChange={v => setForm(f => ({ ...f, initialDrainMin: v }))} /></Field>
          <Field label="清水池有效停留时间 T (min)" req><Input type="number" value={form.contactTankMin} onChange={v => setForm(f => ({ ...f, contactTankMin: v }))} /></Field>
          <Field label="折流系数 T10/T" req hint="区间 (0, 1]，典型 0.5~0.7"><Input type="number" step="0.01" value={form.baffleFactor} onChange={v => setForm(f => ({ ...f, baffleFactor: v }))} /></Field>
          <Field label="接触池出口游离氯 C (mg/L)" req><Input type="number" step="0.01" value={form.disinfectClMgL} onChange={v => setForm(f => ({ ...f, disinfectClMgL: v }))} /></Field>
          <Field label="水温 (℃)" hint="<10℃ 核定 CT ≥ 15.0"><Input type="number" step="0.1" value={form.waterTempC} onChange={v => setForm(f => ({ ...f, waterTempC: v }))} /></Field>
          <Field label="二级泵房泵组效率 (%)" hint="典型 74~84%"><Input type="number" step="0.1" value={form.pumpEffPct} onChange={v => setForm(f => ({ ...f, pumpEffPct: v }))} /></Field>
          <Field label="清水池液位 (%)" hint="安全区间 35~85%"><Input type="number" step="0.1" value={form.clearTankLevelPct} onChange={v => setForm(f => ({ ...f, clearTankLevelPct: v }))} /></Field>
          <Field label="值班员"><Input value={form.operatorName} onChange={v => setForm(f => ({ ...f, operatorName: v }))} placeholder="留空默认当前账号" /></Field>
          <Field label="异常处理放行">
            <div style={{ paddingTop: 6 }}>
              <Check checked={form.forceAbnormal} onChange={v => setForm(f => ({ ...f, forceAbnormal: v }))}>允许录入滤后浊度反常记录（须填说明）</Check>
            </div>
          </Field>
          <Field label="备注说明" full><Area value={form.note} onChange={v => setForm(f => ({ ...f, note: v }))} rows={2} placeholder="反冲洗工况、低温调参或异常原因说明" /></Field>
        </div>
      </Modal>
    )}

    {rectifyTarget && (
      <Modal title={`工艺预警整改闭环 · ${rectifyTarget.recordCode}`} onClose={() => setRectifyTarget(null)} width={520}
        footer={<><Btn onClick={() => setRectifyTarget(null)}>取消</Btn><Btn kind="ok" loading={busy} onClick={submitRectify}>确认闭环</Btn></>}>
        <div className="biz-muted" style={{ marginBottom: 10, fontSize: 13 }}>
          {rectifyTarget.waterworksName} · {rectifyTarget.filterGroup} · 原水损 {showN(rectifyTarget.headLossM, 2)} m · 原 CT {showN(rectifyTarget.ctValue, 2)} / {showN(rectifyTarget.ctRequired, 1)}
        </div>
        <div className="biz-grid2">
          <Field label="复检滤后浊度 (NTU)"><Input type="number" step="0.01" value={rectifyForm.postTurbidityNtu} onChange={v => setRectifyForm(f => ({ ...f, postTurbidityNtu: v }))} /></Field>
          <Field label="复检出口游离氯 (mg/L)"><Input type="number" step="0.01" value={rectifyForm.disinfectClMgL} onChange={v => setRectifyForm(f => ({ ...f, disinfectClMgL: v }))} /></Field>
          <Field label="反洗后水头损失 (m)"><Input type="number" step="0.01" value={rectifyForm.headLossM} onChange={v => setRectifyForm(f => ({ ...f, headLossM: v }))} /></Field>
          <Field label="整改与复检说明" req full><Area value={rectifyForm.note} onChange={v => setRectifyForm(f => ({ ...f, note: v }))} rows={3} placeholder="必填：如已完成强化气水反冲洗并排放初滤水6分钟，复检恢复正常" /></Field>
        </div>
      </Modal>
    )}
  </Card>
}

// ---------------------------------------------------------------- Tab 3：取水许可证与年配额

function IntakePermitsTab({ topPlantId, focusId, canEdit, onChanged }) {
  const plants = usePlants()
  const [status, setStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [openCreate, setOpenCreate] = useState(false)
  const [intakeTarget, setIntakeTarget] = useState(null)
  const [deltaWanM3, setDeltaWanM3] = useState('')
  const [intakeNote, setIntakeNote] = useState('')
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t48-supply-rural/intake-permits', { plantId: topPlantId, status, kw, page, size: PAGE_SIZE }),
    [topPlantId, status, kw, page],
  )
  const rows = st.data?.list || []

  const [form, setForm] = useState(() => ({
    permitCode: '',
    plantId: topPlantId || '',
    waterworksName: '',
    sourceName: '',
    sourceType: 'lake',
    waterQualityGrade: 'II',
    annualQuotaWanM3: '10000',
    usedYtdWanM3: '0',
    taxRateYuanM3: '0.20',
    validFrom: today(),
    validUntil: '',
    approvingOrg: '江苏省水利厅',
    note: '',
  }))

  const submitCreate = () => {
    const pid = Number(form.plantId || topPlantId || plants[0]?.id)
    if (!pid) return toast.err('请选择所属厂站')
    run(() => biz.post('/t48-supply-rural/intake-permits', {
      ...form,
      plantId: pid,
      annualQuotaWanM3: Number(form.annualQuotaWanM3),
      usedYtdWanM3: Number(form.usedYtdWanM3),
      taxRateYuanM3: Number(form.taxRateYuanM3),
    }), '取水许可证已登记').then(res => {
      if (res) { setOpenCreate(false); st.reload(); onChanged() }
    })
  }

  const submitIntake = () => {
    const dVal = Number(deltaWanM3)
    if (!Number.isFinite(dVal) || dVal <= 0) return toast.err('取水增量必须大于 0')
    run(() => biz.post(`/t48-supply-rural/intake-permits/${intakeTarget.id}/record-intake`, {
      deltaWanM3: dVal,
      note: intakeNote,
    }), '取水增量已登记并更新配额').then(res => {
      if (res) { setIntakeTarget(null); setDeltaWanM3(''); setIntakeNote(''); st.reload(); onChanged() }
    })
  }

  const doExport = () => {
    exportCsv('水源地取水许可台账.csv',
      ['许可证号', '制水厂', '水源地', '类型', '水质类别', '年配额(万m³)', '累计取水(万m³)', '占用率(%)', '税率(元/m³)', '有效期起', '有效期止', '审批机关', '状态', '备注'],
      rows.map(r => [
        r.permitCode, r.waterworksName, r.sourceName, r.sourceTypeName || r.sourceType, r.waterQualityGrade,
        r.annualQuotaWanM3, r.usedYtdWanM3, r.usagePct, r.taxRateYuanM3, r.validFrom, r.validUntil,
        r.approvingOrg, PERMIT_STATUS_META[r.status]?.[1] || r.status, r.note,
      ]))
  }

  const cols = [
    { k: 'permitCode', t: '许可证编号', w: 150 },
    { k: 'waterworksName', t: '制水厂', w: 120 },
    { k: 'sourceName', t: '水源地名称', w: 160 },
    { k: 'sourceTypeName', t: '类型', w: 86, r: r => r.sourceTypeName || r.sourceType || '--' },
    { k: 'waterQualityGrade', t: '水质类别', w: 80, r: r => <Tag c="blue">{r.waterQualityGrade}类</Tag> },
    { k: 'annualQuotaWanM3', t: '年配额(万m³)', num: true, r: r => <span style={NUM_STYLE}>{showN(r.annualQuotaWanM3, 1)}</span> },
    { k: 'usedYtdWanM3', t: '已取水(万m³)', num: true, r: r => <span style={NUM_STYLE}>{showN(r.usedYtdWanM3, 1)}</span> },
    { k: 'usagePct', t: '占用率', num: true, r: r => <span style={{ ...NUM_STYLE, fontWeight: 600, color: Number(r.usagePct) > 100 ? '#dc2626' : Number(r.usagePct) >= 90 ? '#d97706' : '#047857' }}>{showPct(r.usagePct, 2)}</span> },
    { k: 'validUntil', t: '有效期止', w: 105 },
    { k: 'approvingOrg', t: '审批机关', w: 115 },
    { k: 'status', t: '状态', w: 102, r: r => <Tag c={PERMIT_STATUS_META[r.status]?.[0] || 'gray'} dot>{PERMIT_STATUS_META[r.status]?.[1] || r.status}</Tag> },
    { k: 'op', t: '操作', w: 110, fixed: 'right', r: r => (
      canEdit ? <Btn sm kind="soft" onClick={() => { setIntakeTarget(r); setDeltaWanM3(''); setIntakeNote('') }}>登记取水</Btn> : '--'
    ) },
  ]

  return <Card title="水源地取水许可证与年取水总量配额" icon="shield" flush>
    <div style={{ padding: '12px 14px 0' }}>
      <FilterBar right={<>
        <Btn sm icon="file" onClick={doExport} disabled={!rows.length}>导出CSV</Btn>
        <Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>
        {canEdit && <Btn sm kind="pri" icon="plus" onClick={() => setOpenCreate(true)}>新增取水证</Btn>}
      </>}>
        <Select value={status} onChange={v => { setStatus(v); setPage(1) }} all="全部状态"
          options={[{ v: 'valid', n: '正常有效' }, { v: 'expiring', n: '临期预警' }, { v: 'over_quota', n: '超配额预警' }, { v: 'expired', n: '已过期' }]} />
        <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="证号/水厂/水源地" />
      </FilterBar>
    </div>
    <Table columns={cols} rows={rows} loading={st.loading} selected={focusId} empty="暂无取水许可证记录" />
    <div style={{ padding: '0 14px 12px' }}>
      <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />
    </div>

    {openCreate && (
      <Modal title="新增水源地取水许可证" onClose={() => setOpenCreate(false)} width={600}
        footer={<><Btn onClick={() => setOpenCreate(false)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitCreate}>提交保存</Btn></>}>
        <div className="biz-grid2">
          <Field label="许可证编号" req><Input value={form.permitCode} onChange={v => setForm(f => ({ ...f, permitCode: v }))} placeholder="如：WL-SZ-2026-007" /></Field>
          <Field label="所属厂站" req><PlantSelect bizType="water_supply" value={form.plantId} onChange={v => setForm(f => ({ ...f, plantId: v }))} all={false} /></Field>
          <Field label="制水厂名称" req><Input value={form.waterworksName} onChange={v => setForm(f => ({ ...f, waterworksName: v }))} /></Field>
          <Field label="水源地名称" req><Input value={form.sourceName} onChange={v => setForm(f => ({ ...f, sourceName: v }))} /></Field>
          <Field label="水源类型"><Select value={form.sourceType} onChange={v => setForm(f => ({ ...f, sourceType: v }))} options={SOURCE_TYPE_OPTS} /></Field>
          <Field label="水质类别 (GB 3838)"><Select value={form.waterQualityGrade} onChange={v => setForm(f => ({ ...f, waterQualityGrade: v }))} options={GRADE_OPTS} /></Field>
          <Field label="年许可取水总量 (万m³)" req><Input type="number" value={form.annualQuotaWanM3} onChange={v => setForm(f => ({ ...f, annualQuotaWanM3: v }))} /></Field>
          <Field label="水资源税率 (元/m³)"><Input type="number" value={form.taxRateYuanM3} onChange={v => setForm(f => ({ ...f, taxRateYuanM3: v }))} /></Field>
          <Field label="有效期起" req><Input type="date" value={form.validFrom} onChange={v => setForm(f => ({ ...f, validFrom: v }))} /></Field>
          <Field label="有效期止" req><Input type="date" value={form.validUntil} onChange={v => setForm(f => ({ ...f, validUntil: v }))} /></Field>
          <Field label="审批机关" full><Input value={form.approvingOrg} onChange={v => setForm(f => ({ ...f, approvingOrg: v }))} /></Field>
          <Field label="备注说明" full><Area value={form.note} onChange={v => setForm(f => ({ ...f, note: v }))} rows={2} /></Field>
        </div>
      </Modal>
    )}

    {intakeTarget && (
      <Modal title={`登记取水增量 · ${intakeTarget.permitCode}`} onClose={() => setIntakeTarget(null)} width={480}
        footer={<><Btn onClick={() => setIntakeTarget(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitIntake}>确认登记</Btn></>}>
        <div className="biz-muted" style={{ marginBottom: 10 }}>
          {intakeTarget.waterworksName} · 年配额 {showN(intakeTarget.annualQuotaWanM3, 1)} 万m³ · 当前已取 {showN(intakeTarget.usedYtdWanM3, 1)} 万m³（{showPct(intakeTarget.usagePct, 2)}）
        </div>
        <Field label="本次取水增量 (万m³)" req><Input type="number" value={deltaWanM3} onChange={setDeltaWanM3} placeholder="必须大于 0" /></Field>
        <Field label="说明 / 超配额应急报备" hint="累计超过 100% 年度配额时必填">
          <Area value={intakeNote} onChange={setIntakeNote} rows={3} placeholder="如超配额请说明应急调增依据及报备机关" />
        </Field>
      </Modal>
    )}
  </Card>
}

// ---------------------------------------------------------------- Tab 4：GB 5749-2022 97项全分析与公示单打印抽屉

function Gb5749Tab({ topPlantId, focusId, canLabEdit, canApprove, onChanged }) {
  const plants = usePlants()
  const [reportType, setReportType] = useState('')
  const [status, setStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [openCreate, setOpenCreate] = useState(false)
  const [detailId, setDetailId] = useState(null)
  const [collapsedGroups, setCollapsedGroups] = useState({})
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t48-supply-rural/gb5749-reports', { plantId: topPlantId, reportType, status, kw, page, size: PAGE_SIZE }),
    [topPlantId, reportType, status, kw, page],
  )
  const rows = st.data?.list || []

  const detailSt = useLoad(
    () => detailId ? biz.get(`/t48-supply-rural/gb5749-reports/${detailId}/detail`) : Promise.resolve(null),
    [detailId],
  )
  const det = detailSt.data
  const detail = det?.report
  const categories = det?.categories || []
  const metricsObj = useMemo(() => parseJsonObj(detail?.keyMetricsJson), [detail])

  const [form, setForm] = useState(() => ({
    reportCode: '',
    plantId: topPlantId || '',
    waterworksName: '',
    samplePoint: '出厂水',
    reportType: 'full_97',
    sampleDate: today(),
    labName: '国家城市供水水质监测网苏州监测站',
    cmaCertNo: '',
    totalItems: '97',
    passedItems: '97',
    failedSummary: '',
    keyMetricsJson: '{"浊度_NTU":"0.12 (限值≤1.0)","游离氯_mgL":"0.60 (限值0.3~2.0)","总大肠菌群":"未检出"}',
    testerName: '',
    rectifyNote: '',
  }))

  const onTypeChange = v => {
    const items = REPORT_TYPE_ITEMS[v] ?? 97
    setForm(f => ({ ...f, reportType: v, totalItems: String(items), passedItems: String(items) }))
  }

  const submitCreate = () => {
    const pid = Number(form.plantId || topPlantId || plants[0]?.id)
    if (!pid) return toast.err('请选择所属厂站')
    run(() => biz.post('/t48-supply-rural/gb5749-reports', {
      ...form,
      plantId: pid,
      standardVersion: 'GB 5749-2022',
      totalItems: Number(form.totalItems),
      passedItems: Number(form.passedItems),
    }), 'GB 5749-2022 检测报告已录入').then(res => {
      if (res) { setOpenCreate(false); st.reload(); onChanged() }
    })
  }

  const doReview = async (row, e) => {
    if (e) e.stopPropagation()
    const rev = await askText(`异人审核 · ${row.reportCode}`, {
      required: false,
      placeholder: '选填：输入审核人姓名（留空取当前账号，严禁与检测人同人）',
      okText: '审核通过',
    })
    if (rev == null) return
    run(() => biz.post(`/t48-supply-rural/gb5749-reports/${row.id}/review`, { reviewerName: rev }), '异人审核通过')
      .then(res => { if (res) { st.reload(); detailSt.reload(); onChanged() } })
  }

  const doPublish = async (row, e) => {
    if (e) e.stopPropagation()
    let rectify = row.rectifyNote || ''
    if (row.passedItems < row.totalItems) {
      const inp = await askText('存在不合格项，请填写整改复检闭环说明', {
        required: true, danger: true, placeholder: '必填：整改措施及复检合格结论', okText: '确认公示',
      })
      if (inp == null) return
      rectify = inp
    }
    run(() => biz.post(`/t48-supply-rural/gb5749-reports/${row.id}/publish`, { rectifyNote: rectify }), '水质报告已公示发布')
      .then(res => { if (res) { st.reload(); detailSt.reload(); onChanged() } })
  }

  const doExport = () => {
    exportCsv('GB5749-2022水质检测报告.csv',
      ['报告编号', '制水厂', '采样点', '报告类型', '标准版本', '采样日期', '检测机构', 'CMA证号', '检测项数', '合格项数', '合格率(%)', '不合格详情', '状态', '检测人', '审核人'],
      rows.map(r => [
        r.reportCode, r.waterworksName, r.samplePoint, r.reportTypeName || r.reportType, r.standardVersion,
        r.sampleDate, r.labName, r.cmaCertNo, r.totalItems, r.passedItems, r.passRatePct,
        r.failedSummary, REPORT_STATUS_META[r.status]?.[1] || r.status, r.testerName, r.reviewerName,
      ]))
  }

  const toggleGroup = key => setCollapsedGroups(prev => ({ ...prev, [key]: !prev[key] }))

  const handlePrint = () => {
    window.print()
  }

  const stepCur = detail?.status === 'published' ? 3 : detail?.status === 'reviewed' ? 2 : 0

  const cols = [
    { k: 'reportCode', t: '报告编号', w: 165 },
    { k: 'waterworksName', t: '制水厂', w: 120 },
    { k: 'samplePoint', t: '采样点', w: 112 },
    { k: 'reportTypeName', t: '报告类型', w: 135, r: r => <Tag c={r.reportType === 'full_97' ? 'purple' : 'blue'}>{r.reportTypeName || r.reportType}</Tag> },
    { k: 'standardVersion', t: '执行标准', w: 112 },
    { k: 'sampleDate', t: '采样日期', w: 102 },
    { k: 'items', t: '合格/总项', num: true, r: r => <span style={NUM_STYLE}>{r.passedItems}/{r.totalItems}</span> },
    { k: 'passRatePct', t: '合格率', num: true, r: r => <span style={{ ...NUM_STYLE, color: Number(r.passRatePct) < 100 ? '#dc2626' : '#047857' }}>{showPct(r.passRatePct, 2)}</span> },
    { k: 'status', t: '状态', w: 112, r: r => <Tag c={REPORT_STATUS_META[r.status]?.[0] || 'gray'} dot>{REPORT_STATUS_META[r.status]?.[1] || r.status}</Tag> },
    { k: 'op', t: '操作', w: 185, fixed: 'right', r: r => (
      <div style={{ display: 'inline-flex', gap: 6 }} onClick={e => e.stopPropagation()}>
        <Btn sm icon="eye" onClick={() => setDetailId(r.id)}>明细</Btn>
        {r.status === 'draft' && canApprove && <Btn sm kind="soft" loading={busy} onClick={e => doReview(r, e)}>审核</Btn>}
        {r.status === 'reviewed' && canApprove && <Btn sm kind="ok" loading={busy} onClick={e => doPublish(r, e)}>公示</Btn>}
      </div>
    ) },
  ]

  return <Card title="GB 5749-2022 97项全分析与常规水质公示" icon="flask" sub="常规43项（微生物3+毒理15+感官化学17+放射性2+消毒剂6）+ 扩展54项 = 97项" flush>
    <style>{`
      @media print {
        body * { visibility: hidden !important; }
        #t49-gb5749-print-sheet, #t49-gb5749-print-sheet * { visibility: visible !important; }
        #t49-gb5749-print-sheet {
          position: fixed !important;
          left: 0 !important;
          top: 0 !important;
          width: 100% !important;
          background: #fff !important;
          padding: 20px !important;
          z-index: 99999 !important;
          color: #000 !important;
        }
        .t49-no-print { display: none !important; }
      }
    `}</style>
    <div style={{ padding: '12px 14px 0' }}>
      <FilterBar right={<>
        <Btn sm icon="file" onClick={doExport} disabled={!rows.length}>导出CSV</Btn>
        <Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>
        {canLabEdit && <Btn sm kind="pri" icon="plus" onClick={() => setOpenCreate(true)}>录入报告</Btn>}
      </>}>
        <Select value={reportType} onChange={v => { setReportType(v); setPage(1) }} all="全部类型" options={REPORT_TYPE_OPTS} />
        <Select value={status} onChange={v => { setStatus(v); setPage(1) }} all="全部状态"
          options={[{ v: 'draft', n: '待审核' }, { v: 'reviewed', n: '已审核待公示' }, { v: 'published', n: '已公示发布' }]} />
        <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="编号/水厂/CMA机构" />
      </FilterBar>
    </div>
    <Table columns={cols} rows={rows} loading={st.loading} selected={focusId} onRow={r => setDetailId(r.id)} empty="暂无水质检测报告" />
    <div style={{ padding: '0 14px 12px' }}>
      <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />
    </div>

    {openCreate && (
      <Modal title="录入 GB 5749-2022 水质检测报告" onClose={() => setOpenCreate(false)} width={640}
        footer={<><Btn onClick={() => setOpenCreate(false)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitCreate}>提交报告</Btn></>}>
        <div className="biz-grid2">
          <Field label="报告编号" hint="留空自动生成"><Input value={form.reportCode} onChange={v => setForm(f => ({ ...f, reportCode: v }))} /></Field>
          <Field label="所属厂站" req><PlantSelect bizType="water_supply" value={form.plantId} onChange={v => setForm(f => ({ ...f, plantId: v }))} all={false} /></Field>
          <Field label="制水厂名称" req><Input value={form.waterworksName} onChange={v => setForm(f => ({ ...f, waterworksName: v }))} /></Field>
          <Field label="采样点" req><Select value={form.samplePoint} onChange={v => setForm(f => ({ ...f, samplePoint: v }))} options={SAMPLE_POINT_OPTS} /></Field>
          <Field label="报告类型" req><Select value={form.reportType} onChange={onTypeChange} options={REPORT_TYPE_OPTS} /></Field>
          <Field label="采样日期" req><Input type="date" value={form.sampleDate} onChange={v => setForm(f => ({ ...f, sampleDate: v }))} /></Field>
          <Field label="检测机构 (CMA)" req><Input value={form.labName} onChange={v => setForm(f => ({ ...f, labName: v }))} /></Field>
          <Field label="CMA 证书号"><Input value={form.cmaCertNo} onChange={v => setForm(f => ({ ...f, cmaCertNo: v }))} /></Field>
          <Field label="总检测项数" hint="严格对齐 97/43/9"><Input type="number" value={form.totalItems} onChange={v => setForm(f => ({ ...f, totalItems: v }))} /></Field>
          <Field label="合格项数" req><Input type="number" value={form.passedItems} onChange={v => setForm(f => ({ ...f, passedItems: v }))} /></Field>
          <Field label="检测人"><Input value={form.testerName} onChange={v => setForm(f => ({ ...f, testerName: v }))} placeholder="留空默认当前账号" /></Field>
          <Field label="不合格指标详情"><Input value={form.failedSummary} onChange={v => setForm(f => ({ ...f, failedSummary: v }))} placeholder="全部合格可留空" /></Field>
          <Field label="代表指标 JSON" full><Area value={form.keyMetricsJson} onChange={v => setForm(f => ({ ...f, keyMetricsJson: v }))} rows={3} /></Field>
          <Field label="整改复检说明" full><Area value={form.rectifyNote} onChange={v => setForm(f => ({ ...f, rectifyNote: v }))} rows={2} /></Field>
        </div>
      </Modal>
    )}

    {detailId && (
      <Drawer
        title={`GB 5749-2022 报告分组明细 · ${detail?.reportCode || `#${detailId}`}`}
        sub={detail ? `${detail.waterworksName} · ${detail.standardVersion} · ${detail.samplePoint}` : '正在加载结构化分组明细…'}
        onClose={() => setDetailId(null)}
        width={820}
        ext={detail ? (
          <Btn sm kind="pri" icon="file" className="t49-no-print" onClick={handlePrint}>打印水质公示单</Btn>
        ) : null}
        footer={detail ? (
          <div style={{ display: 'flex', gap: 8 }} className="t49-no-print">
            {detail.status === 'draft' && canApprove && <Btn kind="soft" loading={busy} onClick={() => doReview(detail)}>异人审核通过</Btn>}
            {detail.status === 'reviewed' && canApprove && <Btn kind="ok" loading={busy} onClick={() => doPublish(detail)}>公示发布</Btn>}
            <Btn icon="file" onClick={handlePrint}>打印水质公示单</Btn>
          </div>
        ) : null}
      >
        {detailSt.loading && !detail ? (
          <div className="biz-muted" style={{ padding: 24, textAlign: 'center' }}>正在加载 GB 5749-2022 分组指标明细…</div>
        ) : detail ? (
          <div id="t49-gb5749-print-sheet">
            <div style={{ borderBottom: '2px solid #1e3a8a', paddingBottom: 10, marginBottom: 14, display: 'flex', justifyContent: 'space-between', alignItems: 'flex-end' }}>
              <div>
                <div style={{ fontSize: 18, fontWeight: 700, color: '#0f172a' }}>{det?.publicNotice?.title || `${detail.waterworksName} 供水水质公示单`}</div>
                <div className="biz-muted" style={{ fontSize: 12, marginTop: 4 }}>
                  报告编号：{detail.reportCode} · 采样日期：{detail.sampleDate} · 采样点位：{detail.samplePoint} · 依据：{detail.standardVersion}
                </div>
              </div>
              <div style={{ textAlign: 'right', fontSize: 12 }} className="biz-muted">
                <div>{det?.publicNotice?.issuedBy || '供水生产与水质管理部'}</div>
                <div>出具时间：{det?.publicNotice?.issuedAt || '--'}</div>
              </div>
            </div>

            <div className="t49-no-print" style={{ marginBottom: 14 }}>
              <Steps
                cur={stepCur}
                finished={detail.status === 'published'}
                items={[
                  { n: 'CMA检测录入', sub: detail.testerName || '--' },
                  { n: '异人复核校验', sub: detail.reviewerName || '待审核' },
                  { n: '公众水质公示', sub: detail.publishedAt ? fmtT(detail.publishedAt) : '待公示' },
                ]}
              />
            </div>

            <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', marginBottom: 14 }}>
              <Stat k="检测总项数" v={detail.totalItems ?? '--'} unit="项" />
              <Stat k="常规指标构成" v={det?.routineCount ?? '--'} unit="项" sub="3+15+17+2+6=43" />
              <Stat k="扩展指标" v={det?.extCount ?? '--'} unit="项" sub="GB 5749 表3" />
              <Stat k="综合合格率" v={showN(detail.passRatePct, 2)} unit="%" color={Number(detail.passRatePct) < 100 ? '#dc2626' : '#047857'} sub={`${detail.passedItems}/${detail.totalItems} 项合格`} />
            </div>

            <Card title="检测机构与合规闭环信息" icon="clipboard" style={{ marginBottom: 12 }}>
              <div className="biz-grid2" style={{ gap: 8, fontSize: 13 }}>
                <div><span className="biz-muted">CMA 检测机构：</span>{detail.labName || '--'}</div>
                <div><span className="biz-muted">CMA 证书号：</span>{detail.cmaCertNo || '--'}</div>
                <div><span className="biz-muted">检测人员：</span>{detail.testerName || '--'}</div>
                <div><span className="biz-muted">复核审核人：</span>{detail.reviewerName || '--'}</div>
                <div style={{ gridColumn: '1 / -1' }}><span className="biz-muted">综合结论：</span><b>{det?.publicNotice?.conclusion || '--'}</b></div>
                <div style={{ gridColumn: '1 / -1' }}><span className="biz-muted">不合格详情：</span>{detail.failedSummary || '全部合格'}</div>
                <div style={{ gridColumn: '1 / -1' }}><span className="biz-muted">整改/公示说明：</span>{detail.rectifyNote || '--'}</div>
              </div>
            </Card>

            <Card title="GB 5749-2022 分组指标明细表" icon="list" sub="点击组标题可折叠/展开" style={{ marginBottom: 12 }}>
              {categories.length ? (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
                  {categories.map(grp => {
                    const collapsed = !!collapsedGroups[grp.groupKey]
                    const grpOk = grp.passCount === grp.totalCount
                    return (
                      <div key={grp.groupKey} style={{ border: '1px solid #e2e8f0', borderRadius: 8, overflow: 'hidden' }}>
                        <div
                          onClick={() => toggleGroup(grp.groupKey)}
                          style={{ padding: '8px 12px', background: grp.scope === 'extended' ? '#f5f3ff' : '#f8fafc', display: 'flex', justifyContent: 'space-between', alignItems: 'center', cursor: 'pointer', fontSize: 13 }}
                        >
                          <div style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
                            <Tag c={grp.scope === 'extended' ? 'purple' : 'blue'}>{grp.scope === 'extended' ? '表3 扩展' : '表1/表2 常规'}</Tag>
                            <b>{grp.groupName}</b>
                            <span className="biz-muted" style={{ fontSize: 12 }}>（{grp.standard}）</span>
                          </div>
                          <div style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
                            <span style={{ ...NUM_STYLE, fontWeight: 600, color: grpOk ? '#047857' : '#dc2626' }}>{grp.passCount}/{grp.totalCount} 项合格</span>
                            <BizIcon n={collapsed ? 'chevRight' : 'chevDown'} s={14} c="#64748b" className="t49-no-print" />
                          </div>
                        </div>
                        {!collapsed && (
                          <div style={{ overflowX: 'auto' }}>
                            <table className="biz-table" style={{ margin: 0 }}>
                              <thead>
                                <tr>
                                  <th>代表指标名称</th>
                                  <th style={{ width: 150 }}>GB 5749-2022 限值</th>
                                  <th style={{ width: 120, textAlign: 'right' }}>实测值</th>
                                  <th style={{ width: 96 }}>单位</th>
                                  <th style={{ width: 92 }}>单项结论</th>
                                </tr>
                              </thead>
                              <tbody>
                                {(grp.items || []).map((it, idx) => (
                                  <tr key={`${grp.groupKey}-${idx}`}>
                                    <td>{it.name}</td>
                                    <td className="biz-muted">{it.limit}</td>
                                    <td style={{ ...NUM_STYLE, textAlign: 'right', fontWeight: 600 }}>{it.value}</td>
                                    <td className="biz-muted">{it.unit}</td>
                                    <td><Tag c={it.result === '合格' ? 'green' : 'red'}>{it.result}</Tag></td>
                                  </tr>
                                ))}
                              </tbody>
                            </table>
                          </div>
                        )}
                      </div>
                    )
                  })}
                </div>
              ) : metricsObj && Object.keys(metricsObj).length ? (
                <div style={{ display: 'grid', gridTemplateColumns: 'repeat(2, minmax(0, 1fr))', gap: 8 }}>
                  {Object.entries(metricsObj).map(([k, v]) => (
                    <div key={k} style={{ padding: '8px 10px', border: '1px solid #e2e8f0', borderRadius: 8, background: '#f8fafc', fontSize: 13 }}>
                      <div className="biz-muted" style={{ fontSize: 12 }}>{k}</div>
                      <b>{String(v ?? '--')}</b>
                    </div>
                  ))}
                </div>
              ) : (
                <div className="biz-muted">暂无结构化分组明细</div>
              )}
            </Card>
          </div>
        ) : null}
        {detail && (
          <div className="t49-no-print" style={{ marginTop: 12 }}>
            <AttachPanel bizType="gb5749" bizId={detail.id} plantId={detail.plantId} canEdit={canLabEdit} title="佐证附件与影像留档" />
          </div>
        )}
      </Drawer>
    )}
  </Card>
}
