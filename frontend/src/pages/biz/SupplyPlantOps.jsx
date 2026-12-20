// T48-03：供水制水厂生产运行、水源地取水许可与 GB 5749-2022 97项水质全分析公示
import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, BizIcon, Card, Stat, Tag, Btn, Tabs,
  Table, Pager, Drawer, Modal, Field, Input, Area, Select, PlantSelect, Search,
  FilterBar, BizChart, toast, askText, fmtN, fmtT, today,
} from './kit'
import { exportCsv } from './ReportMonthly'

const NUM_STYLE = { fontVariantNumeric: 'tabular-nums' }
const PAGE_SIZE = 15

const LOG_STATUS_META = {
  draft: ['orange', '草稿待确认'],
  confirmed: ['green', '已确认出厂'],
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
  const tab = ['plant-logs', 'intake-permits', 'gb5749'].includes(rawTab) ? rawTab : 'plant-logs'
  const focusId = Number(qs('id')) || null
  const topPlantId = qs('plantId')
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('report.daily.edit') || can('order.dispatch.edit')
  const canApprove = can('report.daily.approve') || can('assess.score')
  const canLabEdit = can('report.lab.edit') || can('report.daily.edit')

  const ov = useLoad(() => biz.get('/t48-supply-rural/overview', { plantId: topPlantId }), [topPlantId])
  const d = ov.data

  const plantChartOpt = useMemo(() => {
    const list = d?.plantLogSeries || []
    if (!list.length) return null
    return {
      legend: { data: ['制水出厂量(万m³)', '自用水率(%)'], top: 0, left: 'center' },
      grid: { left: 52, right: 56, top: 52, bottom: 32 },
      xAxis: { type: 'category', data: list.map(x => x.name), axisLabel: { interval: 0, fontSize: 11 } },
      yAxis: [
        { type: 'value', name: '万m³', min: 0 },
        { type: 'value', name: '自用水率(%)', min: 0, max: 10 },
      ],
      tooltip: { trigger: 'axis' },
      series: [
        { name: '制水出厂量(万m³)', type: 'bar', barMaxWidth: 30, data: list.map(x => x.treatedWanM3 ?? null) },
        { name: '自用水率(%)', type: 'line', yAxisIndex: 1, smooth: true, data: list.map(x => x.selfUseRatePct ?? null) },
      ],
    }
  }, [d?.plantLogSeries])

  const quotaChartOpt = useMemo(() => {
    const list = d?.intakeQuotaSeries || []
    if (!list.length) return null
    return {
      legend: { data: ['年度取水配额占用率(%)'], top: 0, right: 10 },
      grid: { left: 52, right: 24, top: 44, bottom: 36 },
      xAxis: { type: 'category', data: list.map(x => x.label), axisLabel: { interval: 0, fontSize: 11 } },
      yAxis: { type: 'value', name: '占用率(%)', min: 0 },
      tooltip: {
        trigger: 'axis',
        valueFormatter: v => (v == null ? '--' : `${fmtN(v, 2)}%`),
      },
      series: [
        {
          name: '年度取水配额占用率(%)',
          type: 'bar',
          barMaxWidth: 32,
          data: list.map(x => ({
            value: x.usagePct ?? null,
            itemStyle: { color: Number(x.usagePct) > 100 ? '#ef4444' : Number(x.usagePct) >= 90 ? '#f59e0b' : '#1677ff' },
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
        <h2 className="biz-page-t">供水制水厂生产运行、取水许可与水质全分析</h2>
        <div className="biz-page-s">
          自用水率与质量守恒核算 · 水利部门年度取水总量配额红线管控 · GB 5749-2022（43常规+54扩展=97项）全分析异人复核与公示闭环
        </div>
      </div>
    </div>

    <FilterBar
      right={<>
        <Btn sm icon="refresh" onClick={ov.reload}>刷新总览</Btn>
      </>}
    >
      <PlantSelect value={topPlantId} onChange={v => setQs({ plantId: v, id: '' })} />
    </FilterBar>

    <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', marginBottom: 12 }}>
      <Stat k="制水总出厂量" v={showN(d?.totalTreatedWanM3, 2)} unit="万m³" icon="drop" tone="blue" sub={`累计台账 ${d?.plantLogCount ?? '--'} 条`} />
      <Stat k="平均自用水率" v={showN(d?.avgSelfUseRatePct, 2)} unit="%" icon="gauge" tone="aqua" color={d?.avgSelfUseRatePct != null && Number(d.avgSelfUseRatePct) > 5 ? '#d97706' : '#047857'} sub="行业正常控制 ≤ 5.0%" />
      <Stat k="GB 5749 合格率" v={showN(d?.gb5749PassRatePct, 2)} unit="%" icon="flask" tone="green" color="#047857" sub={`97项全分析 ${d?.gb5749Full97Count ?? '--'} 份 / 共 ${d?.gb5749ReportCount ?? '--'} 份`} />
      <Stat k="取水配额综合占用" v={showN(d?.intakeQuotaUsagePct, 2)} unit="%" icon="shield" tone={Number(d?.overQuotaCount) > 0 ? 'red' : 'blue'} color={Number(d?.overQuotaCount) > 0 ? '#dc2626' : undefined} sub={`超配额预警 ${d?.overQuotaCount ?? '--'} 证`} />
    </div>

    <div className="biz-grid2" style={{ marginBottom: 12 }}>
      <Card title="各水厂制水量与自用水率对比" icon="chart" sub="质量守恒与能耗基准">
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
        { k: 'plant-logs', n: '制水厂生产运行与出厂水质', icon: 'factory', c: d?.plantLogCount },
        { k: 'intake-permits', n: '水源地取水许可与年配额管控', icon: 'shield', c: d?.overQuotaCount || null },
        { k: 'gb5749', n: 'GB 5749-2022 97项全分析公示', icon: 'flask', c: d?.gb5749ReportCount },
      ]}
    />

    {tab === 'plant-logs' && (
      <PlantLogsTab topPlantId={topPlantId} focusId={focusId} canEdit={canEdit} canApprove={canApprove} onChanged={ov.reload} />
    )}
    {tab === 'intake-permits' && (
      <IntakePermitsTab topPlantId={topPlantId} focusId={focusId} canEdit={canEdit} onChanged={ov.reload} />
    )}
    {tab === 'gb5749' && (
      <Gb5749Tab topPlantId={topPlantId} focusId={focusId} canLabEdit={canLabEdit} canApprove={canApprove} onChanged={ov.reload} />
    )}
  </>
}

// ---------------------------------------------------------------- Tab 1：制水厂生产运行

function PlantLogsTab({ topPlantId, focusId, canEdit, canApprove, onChanged }) {
  const plants = usePlants()
  const [status, setStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [openCreate, setOpenCreate] = useState(false)
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t48-supply-rural/plant-logs', { plantId: topPlantId, status, kw, page, size: PAGE_SIZE }),
    [topPlantId, status, kw, page],
  )
  const rows = st.data?.list || []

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

  const doConfirm = async row => {
    let note = row.note || ''
    if (!row.qualityPass) {
      const inp = await askText('水质未达标，请填写异常处置说明后确认', {
        required: true, danger: true, placeholder: '必填：排泥/补氯/复检措施',
      })
      if (inp == null) return
      note = inp
    }
    run(() => biz.post(`/t48-supply-rural/plant-logs/${row.id}/confirm`, { note }), '已确认出厂台账')
      .then(res => { if (res) { st.reload(); onChanged() } })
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
    { k: 'waterworksName', t: '制水厂', w: 120 },
    { k: 'logDate', t: '日期', w: 105 },
    { k: 'rawWaterWanM3', t: '取原水(万m³)', num: true, r: r => <span style={NUM_STYLE}>{showN(r.rawWaterWanM3, 2)}</span> },
    { k: 'treatedWanM3', t: '出厂量(万m³)', num: true, r: r => <span style={NUM_STYLE}>{showN(r.treatedWanM3, 2)}</span> },
    { k: 'selfUseRatePct', t: '自用水率', num: true, r: r => <span style={{ ...NUM_STYLE, color: Number(r.selfUseRatePct) > 5 ? '#d97706' : '#047857' }}>{showPct(r.selfUseRatePct, 2)}</span> },
    { k: 'outTurbidityNtu', t: '出厂浊度(NTU)', num: true, r: r => <span style={{ ...NUM_STYLE, color: Number(r.outTurbidityNtu) > 1 ? '#dc2626' : undefined }}>{showN(r.outTurbidityNtu, 2)}</span> },
    { k: 'outResidualCl', t: '出厂余氯', num: true, r: r => <span style={NUM_STYLE}>{showN(r.outResidualCl, 2)}</span> },
    { k: 'pipeEndCl', t: '末梢余氯', num: true, r: r => <span style={NUM_STYLE}>{showN(r.pipeEndCl, 2)}</span> },
    { k: 'powerKwhKm3', t: '千吨水电耗', num: true, r: r => <span style={NUM_STYLE}>{showN(r.powerKwhKm3, 1)}</span> },
    { k: 'qualityPass', t: 'GB5749判定', w: 96, r: r => r.qualityPass ? <Tag c="green" dot>合格</Tag> : <Tag c="red" dot>超标</Tag> },
    { k: 'status', t: '状态', w: 100, r: r => <Tag c={LOG_STATUS_META[r.status]?.[0] || 'gray'}>{LOG_STATUS_META[r.status]?.[1] || r.status}</Tag> },
    { k: 'op', t: '操作', w: 100, fixed: 'right', r: r => (
      r.status === 'draft' && canApprove
        ? <Btn sm kind="ok" loading={busy} onClick={() => doConfirm(r)}>确认出厂</Btn>
        : <span className="biz-muted">{r.confirmedBy || r.operatorName || '--'}</span>
    ) },
  ]

  return <Card title="制水厂生产运行与工艺质控日报" icon="factory" flush>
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
    <Table columns={cols} rows={rows} loading={st.loading} selected={focusId} empty="暂无制水运行记录" />
    <div style={{ padding: '0 14px 12px' }}>
      <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />
    </div>

    {openCreate && (
      <Modal title="录入制水厂生产运行日志" onClose={() => setOpenCreate(false)} width={640}
        footer={<><Btn onClick={() => setOpenCreate(false)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitCreate}>保存草稿</Btn></>}>
        <div className="biz-grid2">
          <Field label="所属厂站" req><PlantSelect value={form.plantId} onChange={v => setForm(f => ({ ...f, plantId: v }))} all={false} /></Field>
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
  </Card>
}

// ---------------------------------------------------------------- Tab 2：取水许可证与年配额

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
    { k: 'permitCode', t: '许可证编号', w: 155 },
    { k: 'waterworksName', t: '制水厂', w: 115 },
    { k: 'sourceName', t: '水源地名称', w: 155 },
    { k: 'sourceTypeName', t: '类型', w: 88, r: r => r.sourceTypeName || r.sourceType || '--' },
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
          <Field label="许可证编号" req><Input value={form.permitCode} onChange={v => setForm(f => ({ ...f, permitCode: v }))} placeholder="如：WL-SZ-2026-005" /></Field>
          <Field label="所属厂站" req><PlantSelect value={form.plantId} onChange={v => setForm(f => ({ ...f, plantId: v }))} all={false} /></Field>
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

// ---------------------------------------------------------------- Tab 3：GB 5749-2022 97项全分析

function Gb5749Tab({ topPlantId, focusId, canLabEdit, canApprove, onChanged }) {
  const plants = usePlants()
  const [reportType, setReportType] = useState('')
  const [status, setStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [openCreate, setOpenCreate] = useState(false)
  const [detail, setDetail] = useState(null)
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t48-supply-rural/gb5749-reports', { plantId: topPlantId, reportType, status, kw, page, size: PAGE_SIZE }),
    [topPlantId, reportType, status, kw, page],
  )
  const rows = st.data?.list || []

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

  const doReview = async row => {
    const rev = await askText(`异人审核 · ${row.reportCode}`, {
      required: false,
      placeholder: '选填：输入审核人姓名（留空取当前账号，严禁与检测人同人）',
      okText: '审核通过',
    })
    if (rev == null) return
    run(() => biz.post(`/t48-supply-rural/gb5749-reports/${row.id}/review`, { reviewerName: rev }), '异人审核通过')
      .then(res => { if (res) { st.reload(); onChanged() } })
  }

  const doPublish = async row => {
    let rectify = row.rectifyNote || ''
    if (row.passedItems < row.totalItems) {
      const inp = await askText('存在不合格项，请填写整改复检闭环说明', {
        required: true, danger: true, placeholder: '必填：整改措施及复检合格结论', okText: '确认公示',
      })
      if (inp == null) return
      rectify = inp
    }
    run(() => biz.post(`/t48-supply-rural/gb5749-reports/${row.id}/publish`, { rectifyNote: rectify }), '水质报告已公示发布')
      .then(res => { if (res) { st.reload(); onChanged() } })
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

  const cols = [
    { k: 'reportCode', t: '报告编号', w: 165 },
    { k: 'waterworksName', t: '制水厂', w: 110 },
    { k: 'samplePoint', t: '采样点', w: 110 },
    { k: 'reportTypeName', t: '报告类型', w: 135, r: r => <Tag c={r.reportType === 'full_97' ? 'purple' : 'blue'}>{r.reportTypeName || r.reportType}</Tag> },
    { k: 'standardVersion', t: '执行标准', w: 112 },
    { k: 'sampleDate', t: '采样日期', w: 102 },
    { k: 'items', t: '合格/总项', num: true, r: r => <span style={NUM_STYLE}>{r.passedItems}/{r.totalItems}</span> },
    { k: 'passRatePct', t: '合格率', num: true, r: r => <span style={{ ...NUM_STYLE, color: Number(r.passRatePct) < 100 ? '#dc2626' : '#047857' }}>{showPct(r.passRatePct, 2)}</span> },
    { k: 'status', t: '状态', w: 110, r: r => <Tag c={REPORT_STATUS_META[r.status]?.[0] || 'gray'} dot>{REPORT_STATUS_META[r.status]?.[1] || r.status}</Tag> },
    { k: 'op', t: '操作', w: 185, fixed: 'right', r: r => (
      <div style={{ display: 'inline-flex', gap: 6 }}>
        <Btn sm icon="eye" onClick={() => setDetail(r)}>明细</Btn>
        {r.status === 'draft' && canApprove && <Btn sm kind="soft" loading={busy} onClick={() => doReview(r)}>审核</Btn>}
        {r.status === 'reviewed' && canApprove && <Btn sm kind="ok" loading={busy} onClick={() => doPublish(r)}>公示</Btn>}
      </div>
    ) },
  ]

  const metricsObj = useMemo(() => parseJsonObj(detail?.keyMetricsJson), [detail])

  return <Card title="GB 5749-2022 97项全分析与常规水质公示" icon="flask" sub="现行43项常规+54项扩展" flush>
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
    <Table columns={cols} rows={rows} loading={st.loading} selected={focusId} empty="暂无水质检测报告" />
    <div style={{ padding: '0 14px 12px' }}>
      <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />
    </div>

    {openCreate && (
      <Modal title="录入 GB 5749-2022 水质检测报告" onClose={() => setOpenCreate(false)} width={640}
        footer={<><Btn onClick={() => setOpenCreate(false)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitCreate}>提交报告</Btn></>}>
        <div className="biz-grid2">
          <Field label="报告编号" hint="留空自动生成"><Input value={form.reportCode} onChange={v => setForm(f => ({ ...f, reportCode: v }))} /></Field>
          <Field label="所属厂站" req><PlantSelect value={form.plantId} onChange={v => setForm(f => ({ ...f, plantId: v }))} all={false} /></Field>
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

    {detail && (
      <Drawer title={`水质检测报告明细 · ${detail.reportCode}`} sub={`${detail.waterworksName} · ${detail.standardVersion} · ${detail.samplePoint}`}
        onClose={() => setDetail(null)} width={600}>
        <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', marginBottom: 14 }}>
          <Stat k="检测总项数" v={detail.totalItems ?? '--'} unit="项" />
          <Stat k="合格项数" v={detail.passedItems ?? '--'} unit="项" color={detail.passedItems < detail.totalItems ? '#dc2626' : '#047857'} />
          <Stat k="综合合格率" v={showN(detail.passRatePct, 2)} unit="%" color={Number(detail.passRatePct) < 100 ? '#dc2626' : '#047857'} />
        </div>
        <Card title="基础信息与审核闭环" icon="clipboard" style={{ marginBottom: 12 }}>
          <div className="biz-grid2" style={{ gap: 10, fontSize: 13 }}>
            <div><span className="biz-muted">CMA机构：</span>{detail.labName || '--'}</div>
            <div><span className="biz-muted">CMA证号：</span>{detail.cmaCertNo || '--'}</div>
            <div><span className="biz-muted">采样日期：</span>{detail.sampleDate || '--'}</div>
            <div><span className="biz-muted">当前状态：</span><Tag c={REPORT_STATUS_META[detail.status]?.[0] || 'gray'}>{REPORT_STATUS_META[detail.status]?.[1] || detail.status}</Tag></div>
            <div><span className="biz-muted">检测人：</span>{detail.testerName || '--'}</div>
            <div><span className="biz-muted">审核人：</span>{detail.reviewerName || '--'}</div>
            <div style={{ gridColumn: '1 / -1' }}><span className="biz-muted">不合格详情：</span>{detail.failedSummary || '全部合格'}</div>
            <div style={{ gridColumn: '1 / -1' }}><span className="biz-muted">整改/公示说明：</span>{detail.rectifyNote || '--'}</div>
            {detail.publishedAt && <div style={{ gridColumn: '1 / -1' }}><span className="biz-muted">公示时间：</span>{fmtT(detail.publishedAt)}</div>}
          </div>
        </Card>
        <Card title="GB 5749-2022 关键代表指标明细" icon="flask">
          {metricsObj && Object.keys(metricsObj).length ? (
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(2, minmax(0, 1fr))', gap: 8 }}>
              {Object.entries(metricsObj).map(([k, v]) => (
                <div key={k} style={{ padding: '8px 10px', border: '1px solid #e2e8f0', borderRadius: 8, background: '#f8fafc', fontSize: 13 }}>
                  <div className="biz-muted" style={{ fontSize: 12, marginBottom: 2 }}>{k}</div>
                  <div style={{ fontWeight: 600, display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 6 }}>
                    <span>{String(v ?? '--')}</span>
                    <Tag c={detail.passedItems === detail.totalItems ? 'green' : 'blue'}>达标核验</Tag>
                  </div>
                </div>
              ))}
            </div>
          ) : (
            <div className="biz-muted">暂无关键指标 JSON 明细</div>
          )}
        </Card>
      </Drawer>
    )}
  </Card>
}
