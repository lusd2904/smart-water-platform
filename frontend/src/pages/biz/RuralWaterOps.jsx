// T48-03：农村供排一站一档、水费收缴长效管护与农污季节性启停合规报备
import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, BizIcon, Card, Stat, Tag, Btn, Tabs,
  Table, Pager, Modal, Field, Input, Area, Select, Check, PlantSelect, Search,
  FilterBar, BizChart, toast, askText, fmtN, fmtT, today, thisMonth,
} from './kit'
import { exportCsv } from './ReportMonthly'

const NUM_STYLE = { fontVariantNumeric: 'tabular-nums' }
const PAGE_SIZE = 15

const CAT_OPTS = [
  { v: 'rural_supply', n: '农村供水站' },
  { v: 'rural_sewage', n: '农村生活污水处理站' },
]

const RUN_STATUS_META = {
  running: ['green', '正常运行'],
  seasonal_stop: ['purple', '季节性停运'],
  fault: ['red', '故障待修'],
  maint: ['orange', '计划检修'],
}

const FEE_STATUS_META = {
  collecting: ['orange', '收缴中'],
  verified: ['green', '已核验锁账'],
}

const STOP_STATUS_META = {
  submitted: ['orange', '待审批'],
  approved: ['blue', '已批准待执行'],
  active_stop: ['purple', '停运报备中'],
  resumed: ['green', '已复运闭环'],
  rejected: ['red', '已驳回'],
}

const REASON_OPTS = [
  { v: 'winter_low_temp', n: '冬季结冰低温' },
  { v: 'village_empty', n: '季节空心村无进水' },
  { v: 'pipeline_upgrade', n: '管网改造施工' },
  { v: 'extreme_weather', n: '极端天气应急' },
]

const ACTION_OPTS = [
  { v: 'seasonal_stop', n: '申请季节性停运' },
  { v: 'resume_run', n: '申请复运恢复' },
]

function showN(v, digits = 2) {
  if (v == null || v === '' || Number.isNaN(Number(v))) return '--'
  return fmtN(Number(v), digits)
}

function showPct(v, digits = 2) {
  if (v == null || v === '' || Number.isNaN(Number(v))) return '--'
  return `${fmtN(Number(v), digits)}%`
}

export default function RuralWaterOps() {
  const [qs, setQs] = useQS()
  const rawTab = qs('tab')
  const tab = ['stations', 'fees', 'seasonal'].includes(rawTab) ? rawTab : 'stations'
  const focusId = Number(qs('id')) || null
  const topPlantId = qs('plantId')
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('order.dispatch.edit') || can('report.daily.edit')
  const canApprove = can('assess.score') || can('report.daily.approve')

  const ov = useLoad(() => biz.get('/t48-supply-rural/overview', { plantId: topPlantId }), [topPlantId])
  const d = ov.data

  const townChartOpt = useMemo(() => {
    const list = d?.townStatusSeries || []
    if (!list.length) return null
    return {
      legend: { data: ['正常运行', '季节性停运', '计划检修', '故障待修'], top: 0, right: 8 },
      grid: { left: 48, right: 20, top: 44, bottom: 32 },
      xAxis: { type: 'category', data: list.map(x => x.town), axisLabel: { interval: 0, fontSize: 11 } },
      yAxis: { type: 'value', name: '站点数', min: 0, minInterval: 1 },
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      series: [
        { name: '正常运行', type: 'bar', stack: 'st', barMaxWidth: 32, itemStyle: { color: '#10b981' }, data: list.map(x => x.running ?? null) },
        { name: '季节性停运', type: 'bar', stack: 'st', barMaxWidth: 32, itemStyle: { color: '#8b5cf6' }, data: list.map(x => x.seasonalStop ?? null) },
        { name: '计划检修', type: 'bar', stack: 'st', barMaxWidth: 32, itemStyle: { color: '#f59e0b' }, data: list.map(x => x.maint ?? null) },
        { name: '故障待修', type: 'bar', stack: 'st', barMaxWidth: 32, itemStyle: { color: '#ef4444' }, data: list.map(x => x.fault ?? null) },
      ],
    }
  }, [d?.townStatusSeries])

  const feeChartOpt = useMemo(() => {
    const list = d?.villageFeeSeries || []
    if (!list.length) return null
    return {
      legend: { data: ['水费收缴率(%)', '装表率(%)'], top: 0, right: 8 },
      grid: { left: 48, right: 20, top: 44, bottom: 36 },
      xAxis: { type: 'category', data: list.map(x => x.label), axisLabel: { interval: 0, fontSize: 11 } },
      yAxis: { type: 'value', name: '占比(%)', min: 0, max: 100 },
      tooltip: { trigger: 'axis', valueFormatter: v => (v == null ? '--' : `${fmtN(v, 2)}%`) },
      series: [
        { name: '水费收缴率(%)', type: 'bar', barMaxWidth: 22, itemStyle: { color: '#1677ff' }, data: list.map(x => x.collectionRatePct ?? null) },
        { name: '装表率(%)', type: 'bar', barMaxWidth: 22, itemStyle: { color: '#0ea5e9' }, data: list.map(x => x.meterRatePct ?? null) },
      ],
    }
  }, [d?.villageFeeSeries])

  return <>
    <div className="biz-page-hd">
      <div>
        <h2 className="biz-page-t">农村供排一站一档、水费收缴与季节性启停报备</h2>
        <div className="biz-page-s">
          覆盖农村供水工程与农污治理设施档案 · 抄表装表率与水费收缴长效管护 · 农污低温/农闲季节性停运环保合规报备审批与站点状态联动
        </div>
      </div>
    </div>

    <FilterBar right={<Btn sm icon="refresh" onClick={ov.reload}>刷新总览</Btn>}>
      <PlantSelect value={topPlantId} onChange={v => setQs({ plantId: v, id: '' })} />
    </FilterBar>

    <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', marginBottom: 12 }}>
      <Stat k="农村供排站总数" v={d?.ruralStationCount ?? '--'} unit="座" icon="layers" tone="blue" sub={`双在线率 ${showPct(d?.ruralOnlineRatePct, 1)}`} />
      <Stat k="农水平均装表率" v={showN(d?.avgMeterRatePct, 2)} unit="%" icon="gauge" tone="aqua" color="#0891b2" sub="一户一表到户覆盖" />
      <Stat k="平均水费收缴率" v={showN(d?.avgFeeCollectPct, 2)} unit="%" icon="money" tone="green" color="#047857" sub="长效管护经费保障" />
      <Stat k="季节性停运报备中" v={d?.seasonalStopActive ?? '--'} unit="座" icon="pause" tone="purple" color="#7c3aed" sub={`待审批 ${d?.seasonalPending ?? '--'} 单`} />
    </div>

    <div className="biz-grid2" style={{ marginBottom: 12 }}>
      <Card title="乡镇农村站点运行状态分布" icon="chart" sub="含合规季节性停运">
        <BizChart option={townChartOpt} height={240} />
      </Card>
      <Card title="各村农水收缴率与装表率排行" icon="money" sub="按收缴率降序">
        <BizChart option={feeChartOpt} height={240} />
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
        { k: 'stations', n: '农村供排一站一档与运行状态', icon: 'layers', c: d?.ruralStationCount },
        { k: 'fees', n: '农水装表率与水费收缴长效管护', icon: 'money' },
        { k: 'seasonal', n: '农污季节性启停环保报备审批', icon: 'calendar', c: d?.seasonalPending || null },
      ]}
    />

    {tab === 'stations' && (
      <StationsTab topPlantId={topPlantId} focusId={focusId} canEdit={canEdit} onChanged={ov.reload} />
    )}
    {tab === 'fees' && (
      <FeesTab topPlantId={topPlantId} focusId={focusId} canEdit={canEdit} onChanged={ov.reload} />
    )}
    {tab === 'seasonal' && (
      <SeasonalTab topPlantId={topPlantId} focusId={focusId} canEdit={canEdit} canApprove={canApprove} onChanged={ov.reload} />
    )}
  </>
}

// ---------------------------------------------------------------- Tab 1：农村一站一档

function StationsTab({ topPlantId, focusId, canEdit, onChanged }) {
  const plants = usePlants()
  const [category, setCategory] = useState('')
  const [runStatus, setRunStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [editing, setEditing] = useState(null)
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t48-supply-rural/rural-stations', { plantId: topPlantId, category, runStatus, kw, page, size: PAGE_SIZE }),
    [topPlantId, category, runStatus, kw, page],
  )
  const rows = st.data?.list || []

  const openNew = () => setEditing({
    isNew: true,
    stationCode: '',
    plantId: topPlantId || (plants[0] ? String(plants[0].id) : ''),
    townName: '',
    villageName: '',
    stationName: '',
    stationCategory: 'rural_sewage',
    designCapM3D: '100',
    processType: 'A2O+人工湿地',
    householdsCovered: '180',
    populationCovered: '560',
    powerOnline: true,
    flowOnline: true,
    runStatus: 'running',
    patrolCycleDays: '7',
    lastPatrolDate: today(),
    maintainerName: '',
    maintainerPhone: '',
    note: '',
  })

  const openEdit = r => setEditing({
    isNew: false,
    id: r.id,
    stationCode: r.stationCode,
    plantId: String(r.plantId),
    townName: r.townName,
    villageName: r.villageName,
    stationName: r.stationName,
    stationCategory: r.stationCategory,
    designCapM3D: String(r.designCapM3D ?? ''),
    processType: r.processType || '',
    householdsCovered: String(r.householdsCovered ?? ''),
    populationCovered: String(r.populationCovered ?? ''),
    powerOnline: !!r.powerOnline,
    flowOnline: !!r.flowOnline,
    runStatus: r.runStatus,
    patrolCycleDays: String(r.patrolCycleDays ?? 7),
    lastPatrolDate: r.lastPatrolDate || '',
    maintainerName: r.maintainerName || '',
    maintainerPhone: r.maintainerPhone || '',
    note: r.note || '',
  })

  const save = () => {
    const pid = Number(editing.plantId || topPlantId || plants[0]?.id)
    if (!pid) return toast.err('请选择所属厂站')
    const payload = {
      ...editing,
      plantId: pid,
      designCapM3D: Number(editing.designCapM3D),
      householdsCovered: Number(editing.householdsCovered),
      populationCovered: Number(editing.populationCovered),
      patrolCycleDays: Number(editing.patrolCycleDays),
    }
    const req = editing.isNew
      ? biz.post('/t48-supply-rural/rural-stations', payload)
      : biz.put(`/t48-supply-rural/rural-stations/${editing.id}`, payload)
    run(() => req, editing.isNew ? '农村站点档案已新建' : '农村站点档案已更新').then(res => {
      if (res) { setEditing(null); st.reload(); onChanged() }
    })
  }

  const doExport = () => {
    exportCsv('农村供排一站一档.csv',
      ['站点编码', '乡镇', '行政村', '站点名称', '类别', '设计规模(m³/d)', '工艺类型', '覆盖户数', '受益人口', '电表在线', '流量在线', '运行状态', '巡检周期(天)', '最近巡检', '运维责任人', '联系电话'],
      rows.map(r => [
        r.stationCode, r.townName, r.villageName, r.stationName, r.categoryName || r.stationCategory,
        r.designCapM3D, r.processType, r.householdsCovered, r.populationCovered,
        r.powerOnline ? '在线' : '离线', r.flowOnline ? '在线' : '离线',
        RUN_STATUS_META[r.runStatus]?.[1] || r.runStatus, r.patrolCycleDays, r.lastPatrolDate, r.maintainerName, r.maintainerPhone,
      ]))
  }

  const cols = [
    { k: 'stationCode', t: '站点编码', w: 112 },
    { k: 'townName', t: '乡镇', w: 88 },
    { k: 'villageName', t: '行政村', w: 92 },
    { k: 'stationName', t: '站点名称', w: 185 },
    { k: 'categoryName', t: '类型', w: 120, r: r => <Tag c={r.stationCategory === 'rural_supply' ? 'blue' : 'aqua'}>{r.categoryName || r.stationCategory}</Tag> },
    { k: 'designCapM3D', t: '规模(m³/d)', num: true, r: r => <span style={NUM_STYLE}>{showN(r.designCapM3D, 0)}</span> },
    { k: 'processType', t: '工艺类型', w: 145 },
    { k: 'householdsCovered', t: '覆盖户数', num: true, r: r => <span style={NUM_STYLE}>{r.householdsCovered ?? '--'}</span> },
    { k: 'iot', t: '电表/流量', w: 110, r: r => (
      <div style={{ display: 'inline-flex', gap: 4 }}>
        <Tag c={r.powerOnline ? 'green' : 'gray'}>电</Tag>
        <Tag c={r.flowOnline ? 'green' : 'gray'}>流</Tag>
      </div>
    ) },
    { k: 'runStatus', t: '运行状态', w: 110, r: r => <Tag c={RUN_STATUS_META[r.runStatus]?.[0] || 'gray'} dot>{RUN_STATUS_META[r.runStatus]?.[1] || r.runStatus}</Tag> },
    { k: 'maintainerName', t: '运维责任人', w: 115 },
    { k: 'op', t: '操作', w: 88, fixed: 'right', r: r => (
      canEdit ? <Btn sm onClick={() => openEdit(r)}>编辑</Btn> : '--'
    ) },
  ]

  return <Card title="农村供水与生活污水设施一站一档" icon="layers" flush>
    <div style={{ padding: '12px 14px 0' }}>
      <FilterBar right={<>
        <Btn sm icon="file" onClick={doExport} disabled={!rows.length}>导出CSV</Btn>
        <Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>
        {canEdit && <Btn sm kind="pri" icon="plus" onClick={openNew}>新增站点</Btn>}
      </>}>
        <Select value={category} onChange={v => { setCategory(v); setPage(1) }} all="全部类型" options={CAT_OPTS} />
        <Select value={runStatus} onChange={v => { setRunStatus(v); setPage(1) }} all="全部状态"
          options={Object.entries(RUN_STATUS_META).map(([v, [, n]]) => ({ v, n }))} />
        <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="编码/乡镇/村/站点名" />
      </FilterBar>
    </div>
    <Table columns={cols} rows={rows} loading={st.loading} selected={focusId} empty="暂无农村站点档案" />
    <div style={{ padding: '0 14px 12px' }}>
      <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />
    </div>

    {editing && (
      <Modal title={editing.isNew ? '新增农村供排站点档案' : `编辑站点档案 · ${editing.stationCode}`} onClose={() => setEditing(null)} width={640}
        footer={<><Btn onClick={() => setEditing(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>保存档案</Btn></>}>
        <div className="biz-grid2">
          <Field label="站点编码" hint="留空自动生成"><Input value={editing.stationCode} disabled={!editing.isNew} onChange={v => setEditing(f => ({ ...f, stationCode: v }))} /></Field>
          <Field label="所属厂站" req><PlantSelect value={editing.plantId} onChange={v => setEditing(f => ({ ...f, plantId: v }))} all={false} /></Field>
          <Field label="乡镇名" req><Input value={editing.townName} onChange={v => setEditing(f => ({ ...f, townName: v }))} /></Field>
          <Field label="行政村名" req><Input value={editing.villageName} onChange={v => setEditing(f => ({ ...f, villageName: v }))} /></Field>
          <Field label="站点名称" req full><Input value={editing.stationName} onChange={v => setEditing(f => ({ ...f, stationName: v }))} /></Field>
          <Field label="站点类别"><Select value={editing.stationCategory} onChange={v => setEditing(f => ({ ...f, stationCategory: v }))} options={CAT_OPTS} /></Field>
          <Field label="设计规模 (m³/d)" req><Input type="number" value={editing.designCapM3D} onChange={v => setEditing(f => ({ ...f, designCapM3D: v }))} /></Field>
          <Field label="工艺类型"><Input value={editing.processType} onChange={v => setEditing(f => ({ ...f, processType: v }))} /></Field>
          <Field label="运行状态"><Select value={editing.runStatus} onChange={v => setEditing(f => ({ ...f, runStatus: v }))} options={Object.entries(RUN_STATUS_META).map(([v, [, n]]) => ({ v, n }))} /></Field>
          <Field label="覆盖户数"><Input type="number" value={editing.householdsCovered} onChange={v => setEditing(f => ({ ...f, householdsCovered: v }))} /></Field>
          <Field label="受益人口"><Input type="number" value={editing.populationCovered} onChange={v => setEditing(f => ({ ...f, populationCovered: v }))} /></Field>
          <Field label="巡检周期 (天)"><Input type="number" value={editing.patrolCycleDays} onChange={v => setEditing(f => ({ ...f, patrolCycleDays: v }))} /></Field>
          <Field label="最近巡检日期"><Input type="date" value={editing.lastPatrolDate} onChange={v => setEditing(f => ({ ...f, lastPatrolDate: v }))} /></Field>
          <Field label="运维责任人"><Input value={editing.maintainerName} onChange={v => setEditing(f => ({ ...f, maintainerName: v }))} /></Field>
          <Field label="联系电话"><Input value={editing.maintainerPhone} onChange={v => setEditing(f => ({ ...f, maintainerPhone: v }))} /></Field>
          <Field label="物联网在线">
            <div style={{ display: 'flex', gap: 16, paddingTop: 6 }}>
              <Check checked={editing.powerOnline} onChange={v => setEditing(f => ({ ...f, powerOnline: v }))}>电表在线</Check>
              <Check checked={editing.flowOnline} onChange={v => setEditing(f => ({ ...f, flowOnline: v }))}>流量计在线</Check>
            </div>
          </Field>
          <Field label="备注说明" full><Area value={editing.note} onChange={v => setEditing(f => ({ ...f, note: v }))} rows={2} /></Field>
        </div>
      </Modal>
    )}
  </Card>
}

// ---------------------------------------------------------------- Tab 2：农村水费收缴

function FeesTab({ topPlantId, focusId, canEdit, onChanged }) {
  const plants = usePlants()
  const [period, setPeriod] = useState('')
  const [status, setStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [openCreate, setOpenCreate] = useState(false)
  const [collectTarget, setCollectTarget] = useState(null)
  const [deltaYuan, setDeltaYuan] = useState('')
  const [collectNote, setCollectNote] = useState('')
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t48-supply-rural/rural-fees', { plantId: topPlantId, period, status, kw, page, size: PAGE_SIZE }),
    [topPlantId, period, status, kw, page],
  )
  const rows = st.data?.list || []

  const [form, setForm] = useState(() => ({
    collectionCode: '',
    plantId: topPlantId || '',
    stationCode: '',
    townName: '',
    villageName: '',
    period: thisMonth(),
    totalHouseholds: '',
    meteredHouseholds: '',
    receivableYuan: '',
    collectedYuan: '0',
    subsidyYuan: '0',
    collectorName: '',
    note: '',
  }))

  const submitCreate = () => {
    const pid = Number(form.plantId || topPlantId || plants[0]?.id)
    if (!pid) return toast.err('请选择所属厂站')
    run(() => biz.post('/t48-supply-rural/rural-fees', {
      ...form,
      plantId: pid,
      totalHouseholds: Number(form.totalHouseholds),
      meteredHouseholds: Number(form.meteredHouseholds),
      receivableYuan: Number(form.receivableYuan),
      collectedYuan: Number(form.collectedYuan),
      subsidyYuan: Number(form.subsidyYuan),
    }), '水费收缴台账已登记').then(res => {
      if (res) { setOpenCreate(false); st.reload(); onChanged() }
    })
  }

  const submitCollect = () => {
    const dVal = Number(deltaYuan)
    if (!Number.isFinite(dVal) || dVal <= 0) return toast.err('收缴金额必须大于 0')
    run(() => biz.post(`/t48-supply-rural/rural-fees/${collectTarget.id}/record-collect`, {
      deltaYuan: dVal,
      note: collectNote,
    }), '收缴增量已登记').then(res => {
      if (res) { setCollectTarget(null); setDeltaYuan(''); setCollectNote(''); st.reload(); onChanged() }
    })
  }

  const doExport = () => {
    exportCsv('农村水费收缴台账.csv',
      ['台账编码', '账期', '站点编码', '乡镇', '行政村', '总户数', '装表户数', '装表率(%)', '应收(元)', '实收(元)', '收缴率(%)', '财政补贴(元)', '收费员', '状态'],
      rows.map(r => [
        r.collectionCode, r.period, r.stationCode, r.townName, r.villageName, r.totalHouseholds,
        r.meteredHouseholds, r.meterRatePct, r.receivableYuan, r.collectedYuan, r.collectionRatePct,
        r.subsidyYuan, r.collectorName, FEE_STATUS_META[r.status]?.[1] || r.status,
      ]))
  }

  const cols = [
    { k: 'collectionCode', t: '台账编码', w: 135 },
    { k: 'period', t: '账期', w: 88 },
    { k: 'townName', t: '乡镇', w: 88 },
    { k: 'villageName', t: '行政村', w: 92 },
    { k: 'meter', t: '装表/总户', num: true, r: r => <span style={NUM_STYLE}>{r.meteredHouseholds}/{r.totalHouseholds}</span> },
    { k: 'meterRatePct', t: '装表率', num: true, r: r => <span style={NUM_STYLE}>{showPct(r.meterRatePct, 2)}</span> },
    { k: 'receivableYuan', t: '应收(元)', num: true, r: r => <span style={NUM_STYLE}>{showN(r.receivableYuan, 2)}</span> },
    { k: 'collectedYuan', t: '实收(元)', num: true, r: r => <span style={NUM_STYLE}>{showN(r.collectedYuan, 2)}</span> },
    { k: 'collectionRatePct', t: '收缴率', num: true, r: r => <span style={{ ...NUM_STYLE, fontWeight: 600, color: Number(r.collectionRatePct) >= 95 ? '#047857' : Number(r.collectionRatePct) >= 85 ? '#d97706' : '#dc2626' }}>{showPct(r.collectionRatePct, 2)}</span> },
    { k: 'subsidyYuan', t: '补贴(元)', num: true, r: r => <span style={NUM_STYLE}>{showN(r.subsidyYuan, 2)}</span> },
    { k: 'status', t: '状态', w: 100, r: r => <Tag c={FEE_STATUS_META[r.status]?.[0] || 'gray'} dot>{FEE_STATUS_META[r.status]?.[1] || r.status}</Tag> },
    { k: 'op', t: '操作', w: 105, fixed: 'right', r: r => (
      r.status === 'collecting' && canEdit
        ? <Btn sm kind="soft" onClick={() => { setCollectTarget(r); setDeltaYuan(''); setCollectNote('') }}>登记收缴</Btn>
        : <span className="biz-muted">{r.collectorName || '--'}</span>
    ) },
  ]

  return <Card title="农村供水抄表水费收缴与长效管护率" icon="money" flush>
    <div style={{ padding: '12px 14px 0' }}>
      <FilterBar right={<>
        <Btn sm icon="file" onClick={doExport} disabled={!rows.length}>导出CSV</Btn>
        <Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>
        {canEdit && <Btn sm kind="pri" icon="plus" onClick={() => setOpenCreate(true)}>新增账单</Btn>}
      </>}>
        <Input type="month" value={period} onChange={v => { setPeriod(v); setPage(1) }} style={{ width: 150 }} />
        <Select value={status} onChange={v => { setStatus(v); setPage(1) }} all="全部状态"
          options={[{ v: 'collecting', n: '收缴中' }, { v: 'verified', n: '已核验锁账' }]} />
        <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="编码/乡镇/村/收费员" />
      </FilterBar>
    </div>
    <Table columns={cols} rows={rows} loading={st.loading} selected={focusId} empty="暂无水费收缴记录" />
    <div style={{ padding: '0 14px 12px' }}>
      <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />
    </div>

    {openCreate && (
      <Modal title="新增农村水费收缴台账" onClose={() => setOpenCreate(false)} width={600}
        footer={<><Btn onClick={() => setOpenCreate(false)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitCreate}>保存台账</Btn></>}>
        <div className="biz-grid2">
          <Field label="所属厂站" req><PlantSelect value={form.plantId} onChange={v => setForm(f => ({ ...f, plantId: v }))} all={false} /></Field>
          <Field label="账期" req><Input type="month" value={form.period} onChange={v => setForm(f => ({ ...f, period: v }))} /></Field>
          <Field label="关联站点编码"><Input value={form.stationCode} onChange={v => setForm(f => ({ ...f, stationCode: v }))} placeholder="如：RF-WZ-001" /></Field>
          <Field label="乡镇名" req><Input value={form.townName} onChange={v => setForm(f => ({ ...f, townName: v }))} /></Field>
          <Field label="行政村名" req><Input value={form.villageName} onChange={v => setForm(f => ({ ...f, villageName: v }))} /></Field>
          <Field label="收费员"><Input value={form.collectorName} onChange={v => setForm(f => ({ ...f, collectorName: v }))} placeholder="留空取当前账号" /></Field>
          <Field label="总户数" req><Input type="number" value={form.totalHouseholds} onChange={v => setForm(f => ({ ...f, totalHouseholds: v }))} /></Field>
          <Field label="装表到户数" req><Input type="number" value={form.meteredHouseholds} onChange={v => setForm(f => ({ ...f, meteredHouseholds: v }))} /></Field>
          <Field label="应收水费 (元)" req><Input type="number" value={form.receivableYuan} onChange={v => setForm(f => ({ ...f, receivableYuan: v }))} /></Field>
          <Field label="已实收水费 (元)"><Input type="number" value={form.collectedYuan} onChange={v => setForm(f => ({ ...f, collectedYuan: v }))} /></Field>
          <Field label="财政/村集体补贴 (元)" full><Input type="number" value={form.subsidyYuan} onChange={v => setForm(f => ({ ...f, subsidyYuan: v }))} /></Field>
          <Field label="备注说明" full><Area value={form.note} onChange={v => setForm(f => ({ ...f, note: v }))} rows={2} /></Field>
        </div>
      </Modal>
    )}

    {collectTarget && (
      <Modal title={`登记水费收缴 · ${collectTarget.villageName}`} onClose={() => setCollectTarget(null)} width={460}
        footer={<><Btn onClick={() => setCollectTarget(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitCollect}>确认入账</Btn></>}>
        <div className="biz-muted" style={{ marginBottom: 10 }}>
          {collectTarget.period} · 应收 {showN(collectTarget.receivableYuan, 2)} 元 · 已收 {showN(collectTarget.collectedYuan, 2)} 元（{showPct(collectTarget.collectionRatePct, 2)}）
        </div>
        <Field label="本次实收增量 (元)" req><Input type="number" value={deltaYuan} onChange={setDeltaYuan} placeholder="不能超过未收余额" /></Field>
        <Field label="备注说明"><Area value={collectNote} onChange={setCollectNote} rows={2} /></Field>
      </Modal>
    )}
  </Card>
}

// ---------------------------------------------------------------- Tab 3：农污季节性启停环保报备

function SeasonalTab({ topPlantId, focusId, canEdit, canApprove, onChanged }) {
  const plants = usePlants()
  const [status, setStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [openCreate, setOpenCreate] = useState(false)
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t48-supply-rural/seasonal-stops', { plantId: topPlantId, status, kw, page, size: PAGE_SIZE }),
    [topPlantId, status, kw, page],
  )
  const rows = st.data?.list || []

  const [form, setForm] = useState(() => ({
    plantId: topPlantId || '',
    stationCode: '',
    stationName: '',
    actionType: 'seasonal_stop',
    reasonCategory: 'winter_low_temp',
    reasonDetail: '',
    plannedStartDate: today(),
    plannedEndDate: '',
    minInflowM3D: '0',
    envBackupMeasures: '',
    applicantName: '',
  }))

  const submitCreate = () => {
    const pid = Number(form.plantId || topPlantId || plants[0]?.id)
    run(() => biz.post('/t48-supply-rural/seasonal-stops', {
      ...form,
      plantId: pid,
      minInflowM3D: Number(form.minInflowM3D),
    }), '季节性启停报备已提交').then(res => {
      if (res) { setOpenCreate(false); st.reload(); onChanged() }
    })
  }

  const doApprove = async row => {
    const note = await askText(`批准报备 · ${row.reportCode}`, {
      required: false,
      placeholder: '选填：审批意见（严禁申请人与审批人同人）',
      okText: '批准报备',
    })
    if (note == null) return
    run(() => biz.post(`/t48-supply-rural/seasonal-stops/${row.id}/approve`, { reviewNote: note }), '报备单已批准')
      .then(res => { if (res) { st.reload(); onChanged() } })
  }

  const doReject = async row => {
    const note = await askText(`驳回报备 · ${row.reportCode}`, {
      required: true, danger: true, placeholder: '必填：驳回意见', okText: '确认驳回',
    })
    if (note == null) return
    run(() => biz.post(`/t48-supply-rural/seasonal-stops/${row.id}/reject`, { reviewNote: note }), '报备单已驳回')
      .then(res => { if (res) { st.reload(); onChanged() } })
  }

  const doActivate = row => {
    run(() => biz.post(`/t48-supply-rural/seasonal-stops/${row.id}/activate`, {}), '已启用停运并联动更新站点为季节性停运')
      .then(res => { if (res) { st.reload(); onChanged() } })
  }

  const doResume = async row => {
    const note = await askText(`复运恢复 · ${row.stationName}`, {
      required: false, placeholder: '选填：复运验收与进出水水质说明', okText: '确认复运',
    })
    if (note == null) return
    run(() => biz.post(`/t48-supply-rural/seasonal-stops/${row.id}/resume`, { reviewNote: note }), '已复运闭环并联动恢复站点运行')
      .then(res => { if (res) { st.reload(); onChanged() } })
  }

  const doExport = () => {
    exportCsv('农污季节性启停环保报备台账.csv',
      ['报备单号', '站点编码', '站点名称', '动作类型', '原因类别', '原因详情', '计划起', '计划止', '近7日日均进水(m³)', '应急保障措施', '申请人', '审批人', '状态', '复运时间'],
      rows.map(r => [
        r.reportCode, r.stationCode, r.stationName, r.actionTypeName || r.actionType,
        r.reasonCategoryName || r.reasonCategory, r.reasonDetail, r.plannedStartDate, r.plannedEndDate,
        r.minInflowM3D, r.envBackupMeasures, r.applicantName, r.approverName,
        STOP_STATUS_META[r.status]?.[1] || r.status, r.resumedAt ? fmtT(r.resumedAt) : '--',
      ]))
  }

  const cols = [
    { k: 'reportCode', t: '报备单号', w: 128 },
    { k: 'stationCode', t: '站点编码', w: 108 },
    { k: 'stationName', t: '站点名称', w: 165 },
    { k: 'reasonCategoryName', t: '原因类别', w: 125, r: r => r.reasonCategoryName || r.reasonCategory || '--' },
    { k: 'range', t: '计划启停周期', w: 175, r: r => `${r.plannedStartDate} ~ ${r.plannedEndDate}` },
    { k: 'minInflowM3D', t: '日均进水(m³)', num: true, r: r => <span style={NUM_STYLE}>{showN(r.minInflowM3D, 1)}</span> },
    { k: 'applicantName', t: '申请人', w: 86 },
    { k: 'approverName', t: '审批人', w: 86, r: r => r.approverName || '--' },
    { k: 'status', t: '状态', w: 112, r: r => <Tag c={STOP_STATUS_META[r.status]?.[0] || 'gray'} dot>{STOP_STATUS_META[r.status]?.[1] || r.status}</Tag> },
    { k: 'op', t: '联动审批操作', w: 205, fixed: 'right', r: r => (
      <div style={{ display: 'inline-flex', gap: 6 }}>
        {r.status === 'submitted' && canApprove && <>
          <Btn sm kind="ok" loading={busy} onClick={() => doApprove(r)}>批准</Btn>
          <Btn sm kind="danger" loading={busy} onClick={() => doReject(r)}>驳回</Btn>
        </>}
        {r.status === 'approved' && canEdit && (
          <Btn sm kind="pri" icon="pause" loading={busy} onClick={() => doActivate(r)}>启用停运</Btn>
        )}
        {r.status === 'active_stop' && canEdit && (
          <Btn sm kind="ok" icon="play" loading={busy} onClick={() => doResume(r)}>复运恢复</Btn>
        )}
        {(r.status === 'resumed' || r.status === 'rejected') && (
          <span className="biz-muted">{r.reviewNote || '--'}</span>
        )}
      </div>
    ) },
  ]

  return <Card title="农污站点季节性启停环保合规报备" icon="calendar" sub="启用/复运事务联动更新站点档案状态" flush>
    <div style={{ padding: '12px 14px 0' }}>
      <FilterBar right={<>
        <Btn sm icon="file" onClick={doExport} disabled={!rows.length}>导出CSV</Btn>
        <Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>
        {canEdit && <Btn sm kind="pri" icon="plus" onClick={() => setOpenCreate(true)}>提交报备</Btn>}
      </>}>
        <Select value={status} onChange={v => { setStatus(v); setPage(1) }} all="全部状态"
          options={Object.entries(STOP_STATUS_META).map(([v, [, n]]) => ({ v, n }))} />
        <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="单号/站点/申请人" />
      </FilterBar>
    </div>
    <Table columns={cols} rows={rows} loading={st.loading} selected={focusId} empty="暂无季节性启停报备单" />
    <div style={{ padding: '0 14px 12px' }}>
      <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />
    </div>

    {openCreate && (
      <Modal title="提交农污季节性启停合规报备" onClose={() => setOpenCreate(false)} width={620}
        footer={<><Btn onClick={() => setOpenCreate(false)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitCreate}>提交审批</Btn></>}>
        <div className="biz-grid2">
          <Field label="所属厂站" req><PlantSelect value={form.plantId} onChange={v => setForm(f => ({ ...f, plantId: v }))} all={false} /></Field>
          <Field label="站点编码" req><Input value={form.stationCode} onChange={v => setForm(f => ({ ...f, stationCode: v }))} placeholder="如：RF-WZ-002" /></Field>
          <Field label="站点名称" hint="匹配档案时可留空"><Input value={form.stationName} onChange={v => setForm(f => ({ ...f, stationName: v }))} /></Field>
          <Field label="报备动作"><Select value={form.actionType} onChange={v => setForm(f => ({ ...f, actionType: v }))} options={ACTION_OPTS} /></Field>
          <Field label="原因类别"><Select value={form.reasonCategory} onChange={v => setForm(f => ({ ...f, reasonCategory: v }))} options={REASON_OPTS} /></Field>
          <Field label="近7日日均进水量 (m³/d)"><Input type="number" value={form.minInflowM3D} onChange={v => setForm(f => ({ ...f, minInflowM3D: v }))} /></Field>
          <Field label="计划开始日期" req><Input type="date" value={form.plannedStartDate} onChange={v => setForm(f => ({ ...f, plannedStartDate: v }))} /></Field>
          <Field label="计划结束日期" req><Input type="date" value={form.plannedEndDate} onChange={v => setForm(f => ({ ...f, plannedEndDate: v }))} /></Field>
          <Field label="申请人"><Input value={form.applicantName} onChange={v => setForm(f => ({ ...f, applicantName: v }))} placeholder="留空取当前账号" /></Field>
          <Field label="原因详述" req full><Area value={form.reasonDetail} onChange={v => setForm(f => ({ ...f, reasonDetail: v }))} rows={2} placeholder="写明气温/进水量/管网改造依据" /></Field>
          <Field label="应急收集/清掏保障措施" req full hint="停运期间必须落实临时收集转运措施">
            <Area value={form.envBackupMeasures} onChange={v => setForm(f => ({ ...f, envBackupMeasures: v }))} rows={3} placeholder="如：调节池暂存，每7日吸污车转运至镇区污水厂集中处置" />
          </Field>
        </div>
      </Modal>
    )}
  </Card>
}
