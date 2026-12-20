// T50-01：供水管网阀门全生命周期管理与爆管关阀停水影响推演仿真引擎
import React, { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, BizIcon, Card, Stat, Tag, Btn, Tabs,
  Table, Pager, Drawer, Modal, Field, Input, Area, Select, Check, PlantSelect, Search,
  FilterBar, BizChart, Steps, AttachPanel, Loading, toast, fmtN, fmtT, today,
} from './kit'
import { exportCsv } from './ReportMonthly'

const SupplyDmaOps = lazy(() => import('./SupplyDmaOps'))

const NUM_STYLE = { fontVariantNumeric: 'tabular-nums' }
const PAGE_SIZE = 15

const VALVE_TYPE_META = {
  gate: ['blue', '闸阀'],
  butterfly: ['purple', '蝶阀'],
  prv: ['aqua', '减压阀'],
  air: ['green', '排气阀'],
  check: ['orange', '止回阀'],
}

const WELL_COND_META = {
  good: ['green', '完好正常'],
  silted: ['orange', '井室淤积'],
  flooded: ['blue', '井室积水'],
  stuck: ['red', '锈死卡涩'],
}

const SIM_STATUS_META = {
  simulated: ['blue', '推演完成'],
  dispatched: ['orange', '已派单抢修'],
  isolating: ['purple', '关阀隔离中'],
  restored: ['green', '冲洗复水闭环'],
}

const SIM_STEPS = [
  { key: 'simulated', n: '水力仿真推演', sub: '孔口漏损与关阀' },
  { key: 'dispatched', n: '派发抢修工单', sub: '联动工单中心' },
  { key: 'isolating', n: '关阀隔离作业', sub: '一次/扩大闭水' },
  { key: 'restored', n: '排气冲洗复水', sub: '浊度余氯达标' },
]

const BURST_DN_OPTS = [150, 200, 300, 400, 500, 600, 800, 1000, 1200]
const VALVE_DN_OPTS = [100, 150, 200, 300, 400, 500, 600, 800, 1000, 1200]
const PRESET_ZONES = ['DMA-GS-01', 'DMA-GS-02', 'DMA-XC-01', 'DMA-WZ-01', 'DMA-GX-01', 'DMA-GY-01']

function showN(v, digits = 2) {
  if (v == null || v === '' || Number.isNaN(Number(v))) return '--'
  return fmtN(Number(v), digits)
}

function showPct(v, digits = 1) {
  if (v == null || v === '' || Number.isNaN(Number(v))) return '--'
  return `${fmtN(Number(v), digits)}%`
}

function parseJsonArr(raw) {
  if (!raw) return []
  try {
    const arr = typeof raw === 'string' ? JSON.parse(raw) : raw
    return Array.isArray(arr) ? arr : []
  } catch {
    return []
  }
}

function simStepIdx(status) {
  const i = SIM_STEPS.findIndex(s => s.key === status)
  return i < 0 ? 0 : i
}

export default function SupplyValveSimOps() {
  const [qs, setQs] = useQS()
  const rawTab = qs('tab')
  const tab = ['simulations', 'valves', 'dma'].includes(rawTab) ? rawTab : 'simulations'
  const rawFocusId = Number(qs('id'))
  const focusId = Number.isFinite(rawFocusId) && rawFocusId > 0 ? rawFocusId : 0
  const topPlantId = qs('plantId')
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('order.dispatch.edit') || can('report.daily.edit')

  const ov = useLoad(() => biz.get('/t50-supply-eng/overview', { plantId: topPlantId }), [topPlantId])
  const d = ov.data
  const zoneOptions = useMemo(() => {
    const set = new Set([...(d?.zoneCodes || []), ...PRESET_ZONES])
    return [...set]
  }, [d?.zoneCodes])

  const valveCondOpt = useMemo(() => {
    const list = d?.valveCondSeries || []
    if (!list.length) return null
    const colorMap = { good: '#10b981', silted: '#f59e0b', flooded: '#0ea5e9', stuck: '#ef4444' }
    return {
      legend: { data: list.map(x => x.name), top: 0, left: 'center' },
      tooltip: { trigger: 'item', formatter: '{b}: {c} 只 ({d}%)' },
      series: [{
        name: '阀门井室状态',
        type: 'pie',
        radius: ['42%', '68%'],
        center: ['50%', '58%'],
        itemStyle: { borderRadius: 6, borderColor: '#fff', borderWidth: 2 },
        label: { formatter: '{b}\n{c}只', fontSize: 11 },
        data: list.map(x => ({
          name: x.name,
          value: x.count ?? 0,
          itemStyle: { color: colorMap[x.condition] || '#64748b' },
        })),
      }],
    }
  }, [d?.valveCondSeries])

  const simLossOpt = useMemo(() => {
    const list = d?.simSeries || []
    if (!list.length) return null
    return {
      legend: { data: ['预计总漏损(m³)', '受影响户数(户)', '应急水车(台次)'], top: 0, left: 'center' },
      grid: { left: 56, right: 56, top: 50, bottom: 44 },
      tooltip: { trigger: 'axis' },
      xAxis: {
        type: 'category',
        data: list.map(x => String(x.simCode || '').replace('SIM-202612-', 'S')),
        axisLabel: { interval: 0, fontSize: 11 },
      },
      yAxis: [
        { type: 'value', name: '水量(m³)', min: 0 },
        { type: 'value', name: '户数(户)', min: 0 },
      ],
      series: [
        {
          name: '预计总漏损(m³)',
          type: 'bar',
          barMaxWidth: 26,
          data: list.map(x => ({
            value: x.estTotalLossM3 ?? null,
            itemStyle: { color: x.expanded ? '#ef4444' : '#1677ff', borderRadius: [4, 4, 0, 0] },
          })),
        },
        {
          name: '受影响户数(户)',
          type: 'line',
          yAxisIndex: 1,
          smooth: true,
          symbolSize: 7,
          itemStyle: { color: '#f59e0b' },
          data: list.map(x => x.affectedHouseholds ?? null),
        },
        {
          name: '应急水车(台次)',
          type: 'scatter',
          yAxisIndex: 1,
          symbolSize: 9,
          itemStyle: { color: '#7c3aed' },
          data: list.map(x => x.tankerCountNeeded ?? null),
        },
      ],
    }
  }, [d?.simSeries])

  return <>
    <style>{`
      .t50v-print-sheet { display: none; }
      @media print {
        body * { visibility: hidden !important; }
        #t50-burst-notice-print, #t50-burst-notice-print * { visibility: visible !important; }
        #t50-burst-notice-print {
          display: block !important;
          position: fixed !important;
          left: 0 !important;
          top: 0 !important;
          width: 100% !important;
          background: #fff !important;
          padding: 28px 34px !important;
          z-index: 99999 !important;
          color: #0f172a !important;
        }
      }
      .t50v-kpi-row {
        display: grid;
        grid-template-columns: repeat(6, minmax(0, 1fr));
        gap: 12px;
        margin-bottom: 14px;
      }
      .t50v-chart-2 {
        display: grid;
        grid-template-columns: 1fr 1.4fr;
        gap: 14px;
        margin-bottom: 14px;
      }
      .t50v-sandbox {
        background: linear-gradient(135deg, #f0f9ff 0%, #ffffff 55%, #fef2f2 100%);
        border: 1px solid #bae6fd;
        border-radius: 12px;
        padding: 16px;
        margin-bottom: 14px;
      }
      .t50v-sandbox-form {
        display: grid;
        grid-template-columns: 1.1fr 1.1fr 1.5fr 0.85fr 0.85fr 0.8fr auto;
        gap: 10px;
        align-items: end;
      }
      .t50v-res-grid {
        display: grid;
        grid-template-columns: repeat(4, minmax(0, 1fr));
        gap: 10px;
        margin-top: 14px;
      }
      .t50v-valve-cmp {
        display: grid;
        grid-template-columns: repeat(3, minmax(0, 1fr));
        gap: 10px;
        margin-top: 12px;
      }
      @media (max-width: 1280px) {
        .t50v-kpi-row { grid-template-columns: repeat(3, minmax(0, 1fr)); }
        .t50v-chart-2 { grid-template-columns: 1fr; }
        .t50v-sandbox-form { grid-template-columns: repeat(2, minmax(0, 1fr)); }
        .t50v-valve-cmp { grid-template-columns: 1fr; }
      }
    `}</style>

    <div className="t50v-kpi-row">
      <Stat k="管网关键阀门" v={d?.valveTotal ?? '--'} unit="只" icon="sliders" tone="blue"
        sub={d ? `骨干主管关键阀 ${d.valveCriticalTotal} 只` : 'DN100~DN1200 全周期'} onClick={() => setQs({ tab: 'valves' })} />
      <Stat k="阀门完好率" v={d ? showPct(d.valveGoodRatePct, 1) : '--'} icon="checkSq" tone="green"
        sub="周期活动保养合格比例" onClick={() => setQs({ tab: 'valves' })} />
      <Stat k="锈死卡涩失效阀" v={d?.valveStuckCount ?? '--'} unit="只" icon="alert"
        tone={d?.valveStuckCount > 0 ? 'red' : 'green'}
        color={d?.valveStuckCount > 0 ? '#dc2626' : '#047857'}
        sub="爆管推演自动触发扩大关阀" onClick={() => setQs({ tab: 'valves' })} />
      <Stat k="爆管推演场次" v={d?.simTotal ?? '--'} unit="场" icon="activity" tone="aqua"
        sub={d ? `触发二次扩大关阀 ${d.simExpandedCount} 场` : '孔口出流机理计算'} onClick={() => setQs({ tab: 'simulations' })} />
      <Stat k="累计估算漏损" v={d ? showN(d.simTotalEstLossM3, 1) : '--'} unit="m³" icon="drop" tone="orange"
        sub="Cd=0.62 局部撕裂等效估算" onClick={() => setQs({ tab: 'simulations' })} />
      <Stat k="应急送水车需求" v={d?.simTotalTankers ?? '--'} unit="台次" icon="route" tone="purple"
        sub="按110L/人·d保供标准测算" onClick={() => setQs({ tab: 'simulations' })} />
    </div>

    {tab !== 'dma' && (
      <div className="t50v-chart-2">
        <Card title="管网阀门井室健康状态分布" icon="sliders" sub="完好 / 淤积 / 积水 / 锈死卡涩实时占比">
          <BizChart option={valveCondOpt} height={250} />
        </Card>
        <Card title="爆管仿真漏损水量与停水户数评估" icon="chart" sub="红色柱体表示命中锈死阀并触发二次扩大关阀方案">
          <BizChart option={simLossOpt} height={250} />
        </Card>
      </div>
    )}

    {focusId > 0 && tab !== 'dma' && (
      <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, marginBottom: 12, background: '#eff6ff', borderColor: '#bfdbfe', color: '#1e3a8a' }}>
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          <BizIcon n="pin" s={15} c="#1677ff" />
          正在定位待办单据 <b>#{focusId}</b>
        </span>
        <Btn sm onClick={() => setQs({ id: '' })}>清除定位</Btn>
      </div>
    )}

    <Tabs
      value={tab}
      onChange={t => setQs({ tab: t })}
      items={[
        { k: 'simulations', n: '爆管关阀仿真与应急处置单', icon: 'zap', c: d?.simTotal },
        { k: 'valves', n: '管网关键阀门与周期保养台账', icon: 'wrench', c: d?.valveStuckCount },
        { k: 'dma', n: 'DMA 水平衡分析', icon: 'activity' },
      ]}
    />

    {tab === 'simulations' && (
      <SimulationsTab topPlantId={topPlantId} focusId={focusId} zoneOptions={zoneOptions} canEdit={canEdit} onChanged={ov.reload} />
    )}
    {tab === 'valves' && (
      <ValvesTab topPlantId={topPlantId} focusId={focusId} zoneOptions={zoneOptions} canEdit={canEdit} onChanged={ov.reload} />
    )}
    {tab === 'dma' && (
      <Suspense fallback={<Loading />}><SupplyDmaOps embedded /></Suspense>
    )}
  </>
}

// ---------------------------------------------------------------- Tab 1：可交互爆管仿真沙盘 + 应急处置单

function SimulationsTab({ topPlantId, focusId, zoneOptions, canEdit, onChanged }) {
  const plants = usePlants()
  const [zoneFilter, setZoneFilter] = useState('')
  const [statusFilter, setStatusFilter] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [detailId, setDetailId] = useState(null)
  const openedRef = useRef('')
  const [lastSim, setLastSim] = useState(null) // 沙盘实时返回结果
  const [dispatchModal, setDispatchModal] = useState(null)
  const [restoreModal, setRestoreModal] = useState(null)
  const [assignee, setAssignee] = useState('管网应急抢修一班')
  const [flushChecked, setFlushChecked] = useState(false)
  const [run, busy] = useAct()

  const [sandbox, setSandbox] = useState({
    plantId: topPlantId || '',
    zoneCode: 'DMA-GS-01',
    burstLocation: '干将东路相门桥东主干段',
    burstPipeDn: '600',
    workPressureMpa: '0.36',
    burstHours: '6',
  })

  const st = useLoad(
    () => biz.get('/t50-supply-eng/burst-sims', { plantId: topPlantId, zoneCode: zoneFilter, status: statusFilter, kw, page, size: PAGE_SIZE }),
    [topPlantId, zoneFilter, statusFilter, kw, page],
  )
  const rows = st.data?.list || []

  useEffect(() => {
    if (!focusId || st.loading) return
    const key = `simulations:${focusId}`
    if (openedRef.current === key) return
    openedRef.current = key
    setDetailId(focusId)
  }, [focusId, st.loading])

  const detailSt = useLoad(
    () => detailId ? biz.get(`/t50-supply-eng/burst-sims/${detailId}/detail`) : Promise.resolve(null),
    [detailId],
  )
  const dt = detailSt.data?.simulation
  const dtPrimary = detailSt.data?.primaryValves || []
  const dtStuck = detailSt.data?.stuckValves || []
  const dtExpanded = detailSt.data?.expandedValves || []
  const dtKeyUsers = detailSt.data?.keyUsers || []

  const runSimulation = () => {
    const pid = Number(sandbox.plantId || topPlantId || plants[0]?.id)
    if (!pid) return toast.err('请选择所属供水厂站')
    if (!sandbox.zoneCode || !sandbox.burstLocation.trim()) {
      return toast.err('请选择压力分区并输入爆管路段')
    }
    run(() => biz.post('/t50-supply-eng/burst-sims/simulate', {
      plantId: pid,
      zoneCode: sandbox.zoneCode,
      burstLocation: sandbox.burstLocation.trim(),
      burstPipeDn: Number(sandbox.burstPipeDn),
      workPressureMpa: Number(sandbox.workPressureMpa),
      burstHours: Number(sandbox.burstHours),
    }), '水力关阀推演完成').then(res => {
      if (res && res.simulation) {
        setLastSim(res)
        st.reload()
        onChanged()
      }
    })
  }

  const submitDispatch = () => {
    if (!dispatchModal) return
    run(() => biz.post(`/t50-supply-eng/burst-sims/${dispatchModal.id}/dispatch`, {
      assignee: assignee.trim() || '管网应急抢修一班',
    }), '已派发联动抢修工单').then(res => {
      if (res) {
        setDispatchModal(null)
        st.reload()
        if (detailId === dispatchModal.id) detailSt.reload()
        onChanged()
      }
    })
  }

  const submitRestore = () => {
    if (!restoreModal) return
    run(() => biz.post(`/t50-supply-eng/burst-sims/${restoreModal.id}/restore`, {
      flushVerified: flushChecked,
    }), '排气冲洗核验合格，已恢复正常供水闭环').then(res => {
      if (res) {
        setRestoreModal(null)
        setFlushChecked(false)
        st.reload()
        if (detailId === restoreModal.id) detailSt.reload()
        onChanged()
      }
    })
  }

  const doExport = () => {
    exportCsv('爆管关阀仿真与停水处置台账.csv',
      ['仿真编号', '压力分区', '爆管位置', '管径(DN)', '压力(MPa)', '历时(h)', '瞬时漏损(m³/h)', '总漏损(m³)', '停水户数', '送水车(台次)', '扩大关阀', '状态', '关联工单'],
      rows.map(r => [
        r.simCode, r.zoneCode, r.burstLocation, r.burstPipeDn, r.workPressureMpa, r.burstHours,
        r.estLeakRateM3H, r.estTotalLossM3, r.affectedHouseholds, r.tankerCountNeeded,
        r.expandedTriggered ? '是' : '否', SIM_STATUS_META[r.status]?.[1] || r.status, r.workOrderCode,
      ]))
  }

  const cols = [
    { k: 'simCode', t: '仿真编号', w: 152 },
    { k: 'burstLocation', t: '爆管路段 / 压力分区', r: r => (
      <div>
        <div style={{ fontWeight: 600, color: '#0f172a' }}>{r.burstLocation}</div>
        <div className="biz-muted" style={{ fontSize: 12 }}>{r.zoneCode} · {r.plantName || '--'}</div>
      </div>
    ) },
    { k: 'burstPipeDn', t: '管径 / 压力', w: 112, num: true, r: r => <span style={NUM_STYLE}>DN{r.burstPipeDn} · {showN(r.workPressureMpa, 2)}</span> },
    { k: 'estLeakRateM3H', t: '漏损流量(m³/h)', w: 118, num: true, r: r => <span style={{ ...NUM_STYLE, color: '#b45309', fontWeight: 600 }}>{showN(r.estLeakRateM3H, 1)}</span> },
    { k: 'affectedHouseholds', t: '影响户数', w: 92, num: true, r: r => <span style={NUM_STYLE}>{r.affectedHouseholds} 户</span> },
    { k: 'tankerCountNeeded', t: '水车台次', w: 84, num: true, r: r => <span style={{ ...NUM_STYLE, color: '#7c3aed', fontWeight: 600 }}>{r.tankerCountNeeded} 台</span> },
    { k: 'expandedTriggered', t: '关阀级别', w: 114, r: r => (
      r.expandedTriggered
        ? <Tag c="red" dot>二次扩大关阀</Tag>
        : <Tag c="green" dot>一次正常隔离</Tag>
    ) },
    { k: 'status', t: '处置状态', w: 112, r: r => <Tag c={SIM_STATUS_META[r.status]?.[0] || 'gray'}>{SIM_STATUS_META[r.status]?.[1]}</Tag> },
    { k: 'workOrderCode', t: '关联工单', w: 148, r: r => r.workOrderCode ? <span style={{ ...NUM_STYLE, fontSize: 12 }}>{r.workOrderCode}</span> : <span className="biz-muted">待派单</span> },
    { k: 'op', t: '操作', w: 178, fixed: 'right', r: r => (
      <div style={{ display: 'inline-flex', gap: 6 }} onClick={e => e.stopPropagation()}>
        <Btn sm icon="eye" onClick={() => setDetailId(r.id)}>公告</Btn>
        {canEdit && r.status === 'simulated' && <Btn sm kind="soft" icon="send" onClick={() => { setAssignee('管网应急抢修一班'); setDispatchModal(r) }}>派单</Btn>}
        {canEdit && (r.status === 'dispatched' || r.status === 'isolating') && <Btn sm kind="ok" icon="checkCircle" onClick={() => { setFlushChecked(false); setRestoreModal(r) }}>复水</Btn>}
      </div>
    ) },
  ]

  return <>
    {/* 可交互爆管关阀与停水影响仿真沙盘 */}
    <div className="t50v-sandbox">
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 12 }}>
        <div>
          <div style={{ fontSize: 15, fontWeight: 700, color: '#0c4a6e', display: 'flex', alignItems: 'center', gap: 7 }}>
            <BizIcon n="compass" s={18} c="#0284c7" />
            实时爆管关阀与停水影响仿真沙盘
          </div>
          <div style={{ fontSize: 12, color: '#475569', marginTop: 2 }}>
            真实读取同分区阀门库状态；若一次关阀清单命中 <b>锈死卡涩阀</b>，系统自动升级为 <b>二次扩大关阀方案</b> 并重算停水户数与送水车台次！
          </div>
        </div>
        <Tag c="blue" icon="cpu">孔口出流机理引擎 Cd=0.62</Tag>
      </div>

      <div className="t50v-sandbox-form">
        <Field label="所属厂站">
          <PlantSelect bizType="water_supply" plants={plants} value={sandbox.plantId || topPlantId || String(plants[0]?.id || '')} onChange={v => setSandbox(s => ({ ...s, plantId: v }))} all={false} />
        </Field>
        <Field label="压力分区 (DMA)">
          <Select value={sandbox.zoneCode} onChange={v => setSandbox(s => ({ ...s, zoneCode: v }))} options={zoneOptions} />
        </Field>
        <Field label="爆管路段位置">
          <Input value={sandbox.burstLocation} onChange={v => setSandbox(s => ({ ...s, burstLocation: v }))} placeholder="输入爆管路段/交叉口" />
        </Field>
        <Field label="爆管口径">
          <Select value={sandbox.burstPipeDn} onChange={v => setSandbox(s => ({ ...s, burstPipeDn: v }))} options={BURST_DN_OPTS.map(x => ({ v: String(x), n: `DN${x}` }))} />
        </Field>
        <Field label="管压 (MPa)">
          <Input type="number" step="0.02" value={sandbox.workPressureMpa} onChange={v => setSandbox(s => ({ ...s, workPressureMpa: v }))} />
        </Field>
        <Field label="历时 (h)">
          <Input type="number" step="0.5" value={sandbox.burstHours} onChange={v => setSandbox(s => ({ ...s, burstHours: v }))} />
        </Field>
        <Btn kind="pri" icon="play" loading={busy} onClick={runSimulation} style={{ height: 36 }}>运行水力关阀推演</Btn>
      </div>

      {lastSim && (
        <div style={{ marginTop: 14, paddingTop: 14, borderTop: '1px dashed #93c5fd' }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 6 }}>
            <div style={{ fontWeight: 700, fontSize: 13, color: '#0f172a', display: 'flex', alignItems: 'center', gap: 8 }}>
              最新推演：{lastSim.simulation.simCode}（{lastSim.simulation.burstLocation} · DN{lastSim.simulation.burstPipeDn}）
              {lastSim.stuckValves?.length > 0
                ? <Tag c="red" dot>已命中 {lastSim.stuckValves.length} 只锈死卡涩阀，触发二次扩大关阀！</Tag>
                : <Tag c="green" dot>一次关阀全部完好可用</Tag>}
            </div>
            <Btn sm kind="soft" icon="file" onClick={() => setDetailId(lastSim.simulation.id)}>查看停水公告与派单</Btn>
          </div>

          <div className="t50v-res-grid">
            <div style={{ background: '#fff', border: '1px solid #e2e8f0', borderRadius: 8, padding: '10px 12px' }}>
              <div className="biz-muted" style={{ fontSize: 12 }}>孔口估算漏损流量</div>
              <div style={{ fontSize: 19, fontWeight: 700, color: '#0284c7', ...NUM_STYLE }}>{showN(lastSim.simulation.estLeakRateM3H, 1)} <small style={{ fontSize: 11 }}>m³/h</small></div>
              <div className="biz-muted" style={{ fontSize: 11 }}>总漏损：{showN(lastSim.simulation.estTotalLossM3, 1)} m³</div>
            </div>
            <div style={{ background: '#fff', border: '1px solid #e2e8f0', borderRadius: 8, padding: '10px 12px' }}>
              <div className="biz-muted" style={{ fontSize: 12 }}>受影响停水户数</div>
              <div style={{ fontSize: 19, fontWeight: 700, color: lastSim.stuckValves?.length > 0 ? '#dc2626' : '#0f172a', ...NUM_STYLE }}>{lastSim.simulation.affectedHouseholds} <small style={{ fontSize: 11 }}>户</small></div>
              <div className="biz-muted" style={{ fontSize: 11 }}>预计停水：{showN(lastSim.simulation.burstHours, 1)} 小时</div>
            </div>
            <div style={{ background: '#fff', border: '1px solid #e2e8f0', borderRadius: 8, padding: '10px 12px' }}>
              <div className="biz-muted" style={{ fontSize: 12 }}>应急送水车调派</div>
              <div style={{ fontSize: 19, fontWeight: 700, color: '#7c3aed', ...NUM_STYLE }}>{lastSim.simulation.tankerCountNeeded} <small style={{ fontSize: 11 }}>台次</small></div>
              <div className="biz-muted" style={{ fontSize: 11 }}>单车12m³标准容积测算</div>
            </div>
            <div style={{ background: '#fff', border: '1px solid #e2e8f0', borderRadius: 8, padding: '10px 12px' }}>
              <div className="biz-muted" style={{ fontSize: 12 }}>重点保障单位</div>
              <div style={{ fontSize: 19, fontWeight: 700, color: '#b45309', ...NUM_STYLE }}>{lastSim.keyUsers?.length ?? 0} <small style={{ fontSize: 11 }}>家</small></div>
              <div className="biz-muted" style={{ fontSize: 11 }}>医院 / 学校 / 消防重点</div>
            </div>
          </div>

          <div className="t50v-valve-cmp">
            <div style={{ background: '#f8fafc', border: '1px solid #cbd5e1', borderRadius: 8, padding: 10 }}>
              <div style={{ fontWeight: 700, fontSize: 12, color: '#334155', marginBottom: 6 }}>① 一次关阀清单（{lastSim.primaryValves?.length ?? 0} 只）</div>
              {(lastSim.primaryValves || []).map(v => (
                <div key={v.valveCode} style={{ fontSize: 12, padding: '3px 0', display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                  <span><b>{v.valveCode}</b> {v.roadSection}</span>
                  <Tag c={v.wellCondition === 'stuck' ? 'red' : 'green'}>{v.wellCondName}</Tag>
                </div>
              ))}
            </div>
            <div style={{ background: lastSim.stuckValves?.length ? '#fef2f2' : '#f0fdf4', border: `1px solid ${lastSim.stuckValves?.length ? '#fecaca' : '#a7f3d0'}`, borderRadius: 8, padding: 10 }}>
              <div style={{ fontWeight: 700, fontSize: 12, color: lastSim.stuckValves?.length ? '#b91c1c' : '#047857', marginBottom: 6 }}>
                ② 卡涩失效阀预警（{lastSim.stuckValves?.length ?? 0} 只）
              </div>
              {lastSim.stuckValves?.length ? lastSim.stuckValves.map(v => (
                <div key={v.valveCode} style={{ fontSize: 12, padding: '3px 0', color: '#991b1b' }}>
                  <b>{v.valveCode}</b>（DN{v.pipeDn} · {v.roadSection}）锈死失效！
                </div>
              )) : <div style={{ fontSize: 12, color: '#047857' }}>一次关阀均完好，无需扩大隔离范围</div>}
            </div>
            <div style={{ background: lastSim.expandedValves?.length ? '#fffbeb' : '#f8fafc', border: `1px solid ${lastSim.expandedValves?.length ? '#fde68a' : '#cbd5e1'}`, borderRadius: 8, padding: 10 }}>
              <div style={{ fontWeight: 700, fontSize: 12, color: '#92400e', marginBottom: 6 }}>③ 二次扩大关阀方案（{lastSim.expandedValves?.length ?? 0} 只）</div>
              {lastSim.expandedValves?.length ? lastSim.expandedValves.map(v => (
                <div key={v.valveCode} style={{ fontSize: 12, padding: '3px 0', display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                  <span><b>{v.valveCode}</b> {v.roadSection}</span>
                  <Tag c="orange">扩大增关</Tag>
                </div>
              )) : <div className="biz-muted" style={{ fontSize: 12 }}>未触发二次扩大关阀</div>}
            </div>
          </div>
        </div>
      )}
    </div>

    <Card title="爆管关阀仿真推演与停水应急处置台账" icon="clipboard" sub="完整记录每次水力仿真方案、关联抢修工单与复水排气冲洗核验闭环" flush>
      <FilterBar
        right={<>
          <Btn icon="refresh" onClick={st.reload}>刷新</Btn>
          <Btn icon="file" onClick={doExport}>导出CSV</Btn>
        </>}
      >
        <Select value={zoneFilter} onChange={v => { setZoneFilter(v); setPage(1) }} all="全部分区" options={zoneOptions} />
        <Select value={statusFilter} onChange={v => { setStatusFilter(v); setPage(1) }} all="全部处置态"
          options={Object.entries(SIM_STATUS_META).map(([v, m]) => ({ v, n: m[1] }))} />
        <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="编号/路段/分区" />
      </FilterBar>

      <Table columns={cols} rows={rows} loading={st.loading} selected={focusId > 0 ? focusId : null} onRow={r => setDetailId(r.id)} empty="暂无爆管仿真推演记录" />
      <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />
    </Card>

    {dispatchModal && (
      <Modal title={`派发爆管抢修工单 · ${dispatchModal.simCode}`} width={520} onClose={() => setDispatchModal(null)}
        footer={<><Btn onClick={() => setDispatchModal(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitDispatch}>确认派发抢修单</Btn></>}
      >
        <div className="biz-alert biz-warn" style={{ marginBottom: 12 }}>
          将在事务内自动创建优先级 <b>1（紧急）</b> 的 <code>WorkOrder</code> 抢修工单，并同步附带《紧急停水通知公告》与关阀清单。
        </div>
        <Field label="抢修责任班组" req><Input value={assignee} onChange={setAssignee} /></Field>
        <div className="biz-muted" style={{ fontSize: 12, marginTop: 8 }}>
          爆管位置：{dispatchModal.burstLocation}（DN{dispatchModal.burstPipeDn} · 预计历时 {dispatchModal.burstHours}h · 调派水车 {dispatchModal.tankerCountNeeded} 台次）
        </div>
      </Modal>
    )}

    {restoreModal && (
      <Modal title={`复水前排气冲洗核验闭环 · ${restoreModal.simCode}`} width={540} onClose={() => setRestoreModal(null)}
        footer={<><Btn onClick={() => setRestoreModal(null)}>取消</Btn><Btn kind="ok" loading={busy} onClick={submitRestore}>确认恢复供水闭环</Btn></>}
      >
        <div className="biz-alert biz-warn" style={{ marginBottom: 12 }}>
          <strong>安全硬门禁：</strong>未完成管网末端排气冲洗及浊度/余氯复测确认前，严禁开启主干阀恢复供水（服务端将拦截 HTTP 400）。
        </div>
        <Check checked={flushChecked} onChange={setFlushChecked}>
          我已确认：爆管修复完毕、管段高点复合排气阀已排空空气、末端消火栓放水冲洗清澈（浊度 ≤ 1.0 NTU、游离氯 ≥ 0.3 mg/L），准予复水闭环。
        </Check>
      </Modal>
    )}

    {detailId && (
      <Drawer
        title={dt ? `爆管应急与停水公告 · ${dt.simCode}` : '爆管仿真详情'}
        sub={dt ? `${dt.zoneCode} · ${dt.burstLocation} · DN${dt.burstPipeDn}` : ''}
        width={820}
        onClose={() => setDetailId(null)}
        ext={dt && <Btn sm icon="file" onClick={() => window.print()}>打印《紧急停水通知公告》</Btn>}
        footer={dt && <>
          {canEdit && dt.status === 'simulated' && <Btn kind="pri" icon="send" onClick={() => { setAssignee('管网应急抢修一班'); setDispatchModal(dt) }}>派发抢修工单</Btn>}
          {canEdit && (dt.status === 'dispatched' || dt.status === 'isolating') && <Btn kind="ok" icon="checkCircle" onClick={() => { setFlushChecked(false); setRestoreModal(dt) }}>排气冲洗核验复水</Btn>}
          <span className="biz-sp" />
          <Btn onClick={() => setDetailId(null)}>关闭</Btn>
        </>}
      >
        {!dt ? <div className="biz-muted">加载中…</div> : <>
          <div style={{ marginBottom: 16 }}>
            <Steps items={SIM_STEPS} cur={simStepIdx(dt.status)} finished={dt.status === 'restored'} />
          </div>

          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, 1fr)', gap: 10, marginBottom: 14 }}>
            <div style={{ background: '#f0f9ff', borderRadius: 8, padding: 10 }}>
              <div className="biz-muted" style={{ fontSize: 12 }}>瞬时漏损流量</div>
              <div style={{ fontSize: 18, fontWeight: 700, color: '#0369a1', ...NUM_STYLE }}>{showN(dt.estLeakRateM3H, 1)} <small style={{ fontSize: 11 }}>m³/h</small></div>
            </div>
            <div style={{ background: '#fffbeb', borderRadius: 8, padding: 10 }}>
              <div className="biz-muted" style={{ fontSize: 12 }}>预计总漏损量</div>
              <div style={{ fontSize: 18, fontWeight: 700, color: '#b45309', ...NUM_STYLE }}>{showN(dt.estTotalLossM3, 1)} <small style={{ fontSize: 11 }}>m³</small></div>
            </div>
            <div style={{ background: dtStuck.length ? '#fef2f2' : '#f8fafc', borderRadius: 8, padding: 10 }}>
              <div className="biz-muted" style={{ fontSize: 12 }}>受影响停水户数</div>
              <div style={{ fontSize: 18, fontWeight: 700, color: dtStuck.length ? '#dc2626' : '#0f172a', ...NUM_STYLE }}>{dt.affectedHouseholds} <small style={{ fontSize: 11 }}>户</small></div>
            </div>
            <div style={{ background: '#f5f3ff', borderRadius: 8, padding: 10 }}>
              <div className="biz-muted" style={{ fontSize: 12 }}>调派应急水车</div>
              <div style={{ fontSize: 18, fontWeight: 700, color: '#6d28d9', ...NUM_STYLE }}>{dt.tankerCountNeeded} <small style={{ fontSize: 11 }}>台次</small></div>
            </div>
          </div>

          {dtStuck.length > 0 && (
            <div className="biz-alert biz-err" style={{ marginBottom: 14 }}>
              <strong>二次扩大关阀风险预警：</strong>一次关阀清单中检测到 {dtStuck.map(v => `${v.valveCode}(${v.roadSection})`).join('、')} 锈死卡涩失效，已自动联动扩大关阀 {dtExpanded.length} 只外围控制阀，请调度中心同步扩大停水告知范围！
            </div>
          )}

          <Card title="一次关阀 vs 二次扩大关阀阀门对比表" icon="sliders" style={{ marginBottom: 14 }} flush>
            <Table
              rowKey="valveCode"
              rows={[
                ...dtPrimary.map(v => ({ ...v, stageTag: v.wellCondition === 'stuck' ? '一次(失效卡涩)' : '一次关阀' })),
                ...dtExpanded.map(v => ({ ...v, stageTag: '二次扩大增关' })),
              ]}
              columns={[
                { k: 'stageTag', t: '关阀层级', w: 120, r: v => <Tag c={v.wellCondition === 'stuck' ? 'red' : v.role === 'expanded_backup' ? 'orange' : 'blue'}>{v.stageTag}</Tag> },
                { k: 'valveCode', t: '阀门编码', w: 124 },
                { k: 'roadSection', t: '所在路段' },
                { k: 'pipeDn', t: '口径', w: 74, num: true, r: v => <span style={NUM_STYLE}>DN{v.pipeDn}</span> },
                { k: 'valveTypeName', t: '类型', w: 72 },
                { k: 'fullTurns', t: '满圈数', w: 70, num: true },
                { k: 'wellCondName', t: '状态', w: 92, r: v => <Tag c={WELL_COND_META[v.wellCondition]?.[0] || 'gray'}>{v.wellCondName}</Tag> },
              ]}
              empty="无匹配阀门"
            />
          </Card>

          <Card title="受影响重点保障单位与应急送水保供方案" icon="building" style={{ marginBottom: 14 }} flush>
            <Table
              rowKey="name"
              rows={dtKeyUsers}
              columns={[
                { k: 'name', t: '重点单位名称', w: 210 },
                { k: 'category', t: '类别', w: 110, r: u => <Tag c={u.category === '医院' ? 'red' : u.category === '消防重点单位' ? 'orange' : 'blue'}>{u.category}</Tag> },
                { k: 'level', t: '保障等级', w: 84, r: u => <Tag c={u.level === '特级' ? 'red' : 'purple'}>{u.level}</Tag> },
                { k: 'measure', t: '应急保障预案' },
              ]}
              empty="无重点保障单位"
            />
          </Card>

          <Card title="规范《紧急停水通知公告》预览" icon="bell">
            <pre style={{
              whiteSpace: 'pre-wrap',
              fontFamily: 'inherit',
              fontSize: 13,
              lineHeight: 1.75,
              background: '#f8fafc',
              border: '1px solid #e2e8f0',
              borderRadius: 8,
              padding: 14,
              margin: 0,
              color: '#1e293b',
            }}>{dt.noticeText}</pre>
            <div style={{ marginTop: 10, fontSize: 12, color: '#64748b', display: 'flex', justifyContent: 'space-between' }}>
              <span>复水排气冲洗核验：{dt.flushVerified ? '已通过核验' : '待核验'}</span>
              <span>关联抢修工单：{dt.workOrderCode || '未派单'}</span>
            </div>
          </Card>

          <div style={{ marginTop: 14 }}>
            <AttachPanel bizType="burst_sim" bizId={dt.id} plantId={dt.plantId} canEdit={canEdit} title="佐证附件与影像留档" />
          </div>

          {/* 专用打印区：《紧急停水通知公告》 */}
          <div id="t50-burst-notice-print" className="t50v-print-sheet">
            <div style={{ border: '2px solid #b91c1c', padding: 24, borderRadius: 4 }}>
              <h1 style={{ textAlign: 'center', color: '#b91c1c', margin: '0 0 8px', fontSize: 24, letterSpacing: 2 }}>紧 急 停 水 通 知 公 告</h1>
              <p style={{ textAlign: 'center', fontSize: 12, color: '#475569', margin: '0 0 18px', borderBottom: '1px solid #cbd5e1', paddingBottom: 10 }}>
                苏州水务集团调度指挥中心　｜　公告编号：{dt.simCode}　｜　发布日期：{today()}
              </p>
              <div style={{ whiteSpace: 'pre-wrap', fontSize: 14, lineHeight: 2, color: '#0f172a' }}>{dt.noticeText}</div>
              <div style={{ marginTop: 28, display: 'flex', justifyContent: 'space-between', fontSize: 13, borderTop: '1px solid #cbd5e1', paddingTop: 12 }}>
                <span>调度核发人：{dt.operatorName || '值班调度长'}</span>
                <span>24小时抢修热线：0512-65111515</span>
                <span>单位公章：苏州水务集团</span>
              </div>
            </div>
          </div>
        </>}
      </Drawer>
    )}
  </>
}

// ---------------------------------------------------------------- Tab 2：管网关键阀门全生命周期与周期保养台账

function ValvesTab({ topPlantId, focusId, zoneOptions, canEdit, onChanged }) {
  const plants = usePlants()
  const [zoneCode, setZoneCode] = useState('')
  const [wellCondition, setWellCondition] = useState('')
  const [valveType, setValveType] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [openCreate, setOpenCreate] = useState(false)
  const [exerciseValve, setExerciseValve] = useState(null)
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t50-supply-eng/valves', { plantId: topPlantId, zoneCode, wellCondition, valveType, kw, page, size: PAGE_SIZE }),
    [topPlantId, zoneCode, wellCondition, valveType, kw, page],
  )
  const rows = st.data?.list || []

  const [createForm, setCreateForm] = useState({
    plantId: topPlantId || '',
    valveCode: '',
    roadSection: '',
    zoneCode: 'DMA-GS-01',
    pipeDn: '400',
    valveType: 'gate',
    turnDir: 'clockwise',
    fullTurns: '42',
    currentTurns: '42',
    buriedDepthM: '1.9',
    wellCondition: 'good',
    upstreamNode: '',
    downstreamNode: '',
    criticalFlag: true,
    note: '',
  })

  const [exForm, setExForm] = useState({
    currentTurns: '',
    wellCondition: 'good',
    exerciseDate: today(),
    note: '',
  })

  const submitCreate = () => {
    const pid = Number(createForm.plantId || topPlantId || plants[0]?.id)
    if (!pid) return toast.err('请选择所属供水厂站')
    if (!createForm.roadSection.trim() || !createForm.zoneCode.trim()) {
      return toast.err('请填写所在路段与分区编码')
    }
    run(() => biz.post('/t50-supply-eng/valves', {
      plantId: pid,
      valveCode: createForm.valveCode.trim(),
      roadSection: createForm.roadSection.trim(),
      zoneCode: createForm.zoneCode.trim(),
      pipeDn: Number(createForm.pipeDn),
      valveType: createForm.valveType,
      turnDir: createForm.turnDir,
      fullTurns: Number(createForm.fullTurns),
      currentTurns: Number(createForm.currentTurns),
      buriedDepthM: Number(createForm.buriedDepthM),
      wellCondition: createForm.wellCondition,
      upstreamNode: createForm.upstreamNode.trim(),
      downstreamNode: createForm.downstreamNode.trim(),
      criticalFlag: createForm.criticalFlag,
      note: createForm.note.trim(),
    }), '关键阀门档案已创建').then(res => {
      if (res) {
        setOpenCreate(false)
        setCreateForm(f => ({ ...f, valveCode: '', roadSection: '', note: '' }))
        st.reload()
        onChanged()
      }
    })
  }

  const submitExercise = () => {
    if (!exerciseValve) return
    run(() => biz.post(`/t50-supply-eng/valves/${exerciseValve.id}/exercise`, {
      currentTurns: Number(exForm.currentTurns),
      wellCondition: exForm.wellCondition,
      exerciseDate: exForm.exerciseDate,
      note: exForm.note.trim(),
    }), exForm.wellCondition === 'stuck'
      ? '已标记为锈死卡涩阀！前往仿真沙盘运行该分区推演将自动触发二次扩大关阀'
      : '阀门启闭保养记录已更新').then(res => {
      if (res) {
        setExerciseValve(null)
        st.reload()
        onChanged()
      }
    })
  }

  const quickToggleStuck = (r, targetCond) => {
    run(() => biz.post(`/t50-supply-eng/valves/${r.id}/exercise`, {
      currentTurns: r.currentTurns,
      wellCondition: targetCond,
      exerciseDate: today(),
      note: targetCond === 'stuck' ? '现场巡检发现丝杆锈死卡涩，已联动仿真标记失效' : '经除锈注油保养后恢复正常启闭',
    }), targetCond === 'stuck'
      ? `${r.valveCode} 已设为锈死卡涩，仿真沙盘将自动扩大关阀`
      : `${r.valveCode} 已恢复完好正常`).then(res => {
      if (res) {
        st.reload()
        onChanged()
      }
    })
  }

  const doExport = () => {
    exportCsv('供水管网关键阀门台账.csv',
      ['阀门编码', '厂站', '所在路段', '压力分区', '口径(DN)', '类型', '旋向', '满开圈数', '当前圈数', '开度(%)', '埋深(m)', '状态', '上次保养', '关键阀'],
      rows.map(r => [
        r.valveCode, r.plantName, r.roadSection, r.zoneCode, r.pipeDn,
        r.valveTypeName, r.turnDirName, r.fullTurns, r.currentTurns, r.openPct,
        r.buriedDepthM, r.wellCondName, r.lastExerciseDate, r.criticalFlag ? '是' : '否',
      ]))
  }

  const cols = [
    { k: 'valveCode', t: '阀门编码', w: 138, r: r => (
      <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
        <b style={NUM_STYLE}>{r.valveCode}</b>
        {r.criticalFlag && <Tag c="purple">关键</Tag>}
      </div>
    ) },
    { k: 'roadSection', t: '所在路段 / 节点', r: r => (
      <div>
        <div style={{ fontWeight: 600, color: '#0f172a' }}>{r.roadSection}</div>
        <div className="biz-muted" style={{ fontSize: 12 }}>{r.zoneCode} · {r.upstreamNode || '--'} → {r.downstreamNode || '--'}</div>
      </div>
    ) },
    { k: 'pipeDn', t: '口径', w: 80, num: true, r: r => <span style={NUM_STYLE}>DN{r.pipeDn}</span> },
    { k: 'valveType', t: '类型', w: 80, r: r => <Tag c={VALVE_TYPE_META[r.valveType]?.[0] || 'blue'}>{VALVE_TYPE_META[r.valveType]?.[1]}</Tag> },
    { k: 'turns', t: '圈数 / 开度', w: 126, num: true, r: r => (
      <span style={NUM_STYLE}>{r.currentTurns}/{r.fullTurns} 圈 · <b>{showPct(r.openPct, 0)}</b></span>
    ) },
    { k: 'buriedDepthM', t: '埋深(m)', w: 78, num: true, r: r => <span style={NUM_STYLE}>{showN(r.buriedDepthM, 2)}</span> },
    { k: 'wellCondition', t: '井室/阀体状态', w: 112, r: r => <Tag c={WELL_COND_META[r.wellCondition]?.[0] || 'gray'} dot>{WELL_COND_META[r.wellCondition]?.[1]}</Tag> },
    { k: 'lastExerciseDate', t: '上次活动保养', w: 108 },
    { k: 'op', t: '操作', w: 196, fixed: 'right', r: r => (
      <div style={{ display: 'inline-flex', gap: 6 }} onClick={e => e.stopPropagation()}>
        {canEdit && <Btn sm icon="wrench" onClick={() => {
          setExForm({ currentTurns: String(r.currentTurns), wellCondition: r.wellCondition, exerciseDate: today(), note: '' })
          setExerciseValve(r)
        }}>保养</Btn>}
        {canEdit && r.wellCondition !== 'stuck' && (
          <Btn sm kind="danger" onClick={() => quickToggleStuck(r, 'stuck')}>设为卡涩</Btn>
        )}
        {canEdit && r.wellCondition === 'stuck' && (
          <Btn sm kind="ok" onClick={() => quickToggleStuck(r, 'good')}>恢复完好</Btn>
        )}
      </div>
    ) },
  ]

  return <Card title="供水管网关键阀门全生命周期与启闭维保台账" icon="wrench" sub="支持一键切换“锈死卡涩”状态，实时前往爆管仿真沙盘验证自动触发二次扩大关阀" flush>
    <FilterBar
      right={<>
        <Btn icon="refresh" onClick={st.reload}>刷新</Btn>
        <Btn icon="file" onClick={doExport}>导出CSV</Btn>
        {canEdit && <Btn kind="pri" icon="plus" onClick={() => setOpenCreate(true)}>新增阀门</Btn>}
      </>}
    >
      <Select value={zoneCode} onChange={v => { setZoneCode(v); setPage(1) }} all="全部分区" options={zoneOptions} />
      <Select value={wellCondition} onChange={v => { setWellCondition(v); setPage(1) }} all="全部状态"
        options={Object.entries(WELL_COND_META).map(([v, m]) => ({ v, n: m[1] }))} />
      <Select value={valveType} onChange={v => { setValveType(v); setPage(1) }} all="全部类型"
        options={Object.entries(VALVE_TYPE_META).map(([v, m]) => ({ v, n: m[1] }))} />
      <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="编号/路段/分区" />
    </FilterBar>

    <Table columns={cols} rows={rows} loading={st.loading} selected={focusId > 0 ? focusId : null} empty="暂无阀门档案数据" />
    <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />

    {openCreate && (
      <Modal title="新建供水管网关键阀门档案" width={660} onClose={() => setOpenCreate(false)}
        footer={<><Btn onClick={() => setOpenCreate(false)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitCreate}>确认新建</Btn></>}
      >
        <div className="biz-form">
          <Field label="所属厂站" req><PlantSelect bizType="water_supply" plants={plants} value={createForm.plantId || topPlantId || String(plants[0]?.id || '')} onChange={v => setCreateForm(f => ({ ...f, plantId: v }))} all={false} /></Field>
          <Field label="阀门编码" hint="留空由系统自动编号"><Input value={createForm.valveCode} onChange={v => setCreateForm(f => ({ ...f, valveCode: v }))} placeholder="如：V-DN500-020" /></Field>
          <Field label="所在路段" req><Input value={createForm.roadSection} onChange={v => setCreateForm(f => ({ ...f, roadSection: v }))} placeholder="如：十全街人民路口" /></Field>
          <Field label="所属 DMA 分区" req><Select value={createForm.zoneCode} onChange={v => setCreateForm(f => ({ ...f, zoneCode: v }))} options={zoneOptions} /></Field>
          <Field label="公称口径 (DN)" req><Select value={createForm.pipeDn} onChange={v => setCreateForm(f => ({ ...f, pipeDn: v }))} options={VALVE_DN_OPTS.map(x => ({ v: String(x), n: `DN${x}` }))} /></Field>
          <Field label="阀门类型" req><Select value={createForm.valveType} onChange={v => setCreateForm(f => ({ ...f, valveType: v }))} options={Object.entries(VALVE_TYPE_META).map(([v, m]) => ({ v, n: m[1] }))} /></Field>
          <Field label="关闭旋向"><Select value={createForm.turnDir} onChange={v => setCreateForm(f => ({ ...f, turnDir: v }))} options={[{ v: 'clockwise', n: '顺时针关' }, { v: 'ccw', n: '逆时针关' }]} /></Field>
          <Field label="井室状态"><Select value={createForm.wellCondition} onChange={v => setCreateForm(f => ({ ...f, wellCondition: v }))} options={Object.entries(WELL_COND_META).map(([v, m]) => ({ v, n: m[1] }))} /></Field>
          <Field label="满开总圈数"><Input type="number" value={createForm.fullTurns} onChange={v => setCreateForm(f => ({ ...f, fullTurns: v }))} /></Field>
          <Field label="当前实测圈数"><Input type="number" value={createForm.currentTurns} onChange={v => setCreateForm(f => ({ ...f, currentTurns: v }))} /></Field>
          <Field label="埋深 (m)"><Input type="number" step="0.05" value={createForm.buriedDepthM} onChange={v => setCreateForm(f => ({ ...f, buriedDepthM: v }))} /></Field>
          <Field label="骨干关键阀"><Check checked={createForm.criticalFlag} onChange={v => setCreateForm(f => ({ ...f, criticalFlag: v }))}>纳入骨干主管关键控制阀清单</Check></Field>
          <Field label="上游节点"><Input value={createForm.upstreamNode} onChange={v => setCreateForm(f => ({ ...f, upstreamNode: v }))} placeholder="如：N-GS-105" /></Field>
          <Field label="下游节点"><Input value={createForm.downstreamNode} onChange={v => setCreateForm(f => ({ ...f, downstreamNode: v }))} placeholder="如：N-GS-106" /></Field>
        </div>
      </Modal>
    )}

    {exerciseValve && (
      <Modal title={`阀门启闭活动保养 · ${exerciseValve.valveCode}`} width={540} onClose={() => setExerciseValve(null)}
        footer={<><Btn onClick={() => setExerciseValve(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitExercise}>保存保养记录</Btn></>}
      >
        <div className="biz-muted" style={{ marginBottom: 12 }}>
          {exerciseValve.roadSection}（DN{exerciseValve.pipeDn} · {exerciseValve.zoneCode} · 满开总圈数 <b>{exerciseValve.fullTurns}</b>）
        </div>
        <div className="biz-form">
          <Field label="实测开启圈数" req hint={`硬门禁：0 ~ ${exerciseValve.fullTurns} 圈`}>
            <Input type="number" bad={Number(exForm.currentTurns) < 0 || Number(exForm.currentTurns) > exerciseValve.fullTurns}
              value={exForm.currentTurns} onChange={v => setExForm(f => ({ ...f, currentTurns: v }))} />
          </Field>
          <Field label="井室与阀体状态" req>
            <Select value={exForm.wellCondition} onChange={v => setExForm(f => ({ ...f, wellCondition: v }))}
              options={Object.entries(WELL_COND_META).map(([v, m]) => ({ v, n: m[1] }))} />
          </Field>
          <Field label="保养日期"><Input type="date" value={exForm.exerciseDate} onChange={v => setExForm(f => ({ ...f, exerciseDate: v }))} /></Field>
          <Field label="保养备注" full><Area rows={2} value={exForm.note} onChange={v => setExForm(f => ({ ...f, note: v }))} placeholder="记录丝杆注油、抽排积水或卡涩原因" /></Field>
        </div>
      </Modal>
    )}
  </Card>
}
