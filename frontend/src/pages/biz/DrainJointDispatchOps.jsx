// T50-05 厂-网-泵-闸-河一体化暴雨情景水力联调推演与调度指令复盘闭环系统
import React, { useEffect, useMemo, useRef, useState } from 'react'
import {
  biz, useLoad, useAct, useBiz, useQS, usePlants, BizIcon, Tabs, Table, Pager, Card, Stat, Tag, Btn,
  Field, Input, Area, Select, Modal, Drawer, FilterBar, Search, PlantSelect, Steps, BizChart, AttachPanel, toast, fmtN, today,
} from './kit'
import { exportCsv } from './ReportMonthly'

const VALID_TABS = ['sims', 'cmds']

const RP_PRESETS = [
  { yr: 1, label: '1 年一遇', desc: '常遇降雨·管网满流校验', rainfallMm: 52, durationHours: 4, riverLevelM: 2.85, tone: 'green' },
  { yr: 5, label: '5 年一遇', desc: '设计重现·常规防汛联调', rainfallMm: 88, durationHours: 4, riverLevelM: 3.10, tone: 'blue' },
  { yr: 20, label: '20 年一遇', desc: '强暴雨·调蓄预腾空满负荷', rainfallMm: 132, durationHours: 5, riverLevelM: 3.35, tone: 'orange' },
  { yr: 50, label: '50 年一遇', desc: '超标极端·全要素应急强排', rainfallMm: 168, durationHours: 6, riverLevelM: 3.68, tone: 'red' },
]

const SIM_ST = {
  simulated: ['已推演待下发', 'gray'],
  dispatched: ['指令执行中', 'blue'],
  reviewed: ['全量已复盘', 'green'],
}

const TARGET_TYPE = {
  storage_tank: { label: '调蓄池', color: 'aqua', tag: 'blue', icon: 'layers' },
  sluice_gate: { label: '河道节制闸', color: 'purple', tag: 'purple', icon: 'sliders' },
  pump_station: { label: '排涝泵站', color: 'blue', tag: 'blue', icon: 'pump' },
  wwtp_inlet: { label: '污水厂调节', color: 'green', tag: 'green', icon: 'factory' },
}

const CMD_ST = {
  issued: ['已下达待签收', 'gray'],
  acked: ['已签收待执行', 'blue'],
  executed: ['已执行待复盘', 'orange'],
  reviewed: ['已复盘闭环', 'green'],
}

const CMD_STEPS = [
  { n: '下达指令', sub: '推演一键派发' },
  { n: '现场签收', sub: '责任人确认接令' },
  { n: '调度执行', sub: '泵闸池厂动作到位' },
  { n: '实测复盘', sub: '精算预演精度误差' },
]

const BASIN_PRESETS = [
  {
    name: '姑苏古城厂网河片区',
    catchmentKm2: 8.6,
    runoffCoeff: 0.76,
    riverLevelM: 3.65,
    storageCapWanM3: 18.5,
    pumpCapM3S: 42.0,
    wwtpMaxShockM3H: 7200,
  },
  {
    name: '园区金鸡湖流域',
    catchmentKm2: 11.2,
    runoffCoeff: 0.72,
    riverLevelM: 3.25,
    storageCapWanM3: 24.0,
    pumpCapM3S: 56.0,
    wwtpMaxShockM3H: 8500,
  },
  {
    name: '高新区狮山排涝片区',
    catchmentKm2: 9.8,
    runoffCoeff: 0.70,
    riverLevelM: 3.40,
    storageCapWanM3: 20.0,
    pumpCapM3S: 48.0,
    wwtpMaxShockM3H: 6800,
  },
  {
    name: '吴中太湖新城排水片区',
    catchmentKm2: 7.4,
    runoffCoeff: 0.65,
    riverLevelM: 3.10,
    storageCapWanM3: 14.0,
    pumpCapM3S: 36.0,
    wwtpMaxShockM3H: 6000,
  },
]

function escHtml(s) {
  return String(s ?? '').replace(/[&<>"']/g, ch => ({
    '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
  }[ch]))
}

function fmtNum(v, digits = 2, suffix = '') {
  if (v == null || v === '' || Number.isNaN(Number(v))) return '--'
  return `${fmtN(v, digits)}${suffix}`
}

function safeNum(v, fallback = 0) {
  const n = Number(v)
  return Number.isFinite(n) ? n : fallback
}

function stTag(map, key) {
  const item = map[key]
  if (!item) return <Tag c="gray">--</Tag>
  return <Tag c={item[1]} dot>{item[0]}</Tag>
}

function targetTag(tt) {
  const meta = TARGET_TYPE[tt]
  if (!meta) return <Tag c="gray">{tt || '--'}</Tag>
  return <Tag c={meta.tag} icon={meta.icon}>{meta.label}</Tag>
}

function cmdStepIndex(status) {
  if (status === 'reviewed') return 4
  if (status === 'executed') return 2
  if (status === 'acked') return 1
  return 0
}

function errColor(pct) {
  const n = Number(pct)
  if (!Number.isFinite(n)) return '#64748b'
  if (n <= 5) return '#059669'
  if (n <= 12) return '#d97706'
  return '#dc2626'
}

function fillColor(pct) {
  const n = Number(pct)
  if (!Number.isFinite(n)) return '#64748b'
  if (n > 100) return '#dc2626'
  if (n >= 82) return '#d97706'
  return '#059669'
}

function parseJsonSafe(raw, fallback) {
  if (!raw || typeof raw !== 'string') return fallback
  try {
    const parsed = JSON.parse(raw)
    return Array.isArray(parsed) ? parsed : fallback
  } catch {
    return fallback
  }
}

function buildHydroOption(series, titlePrefix = '') {
  if (!Array.isArray(series) || series.length === 0) return null
  const labels = series.map(x => x.hourLabel)
  return {
    legend: {
      top: 0,
      left: 'center',
      itemWidth: 12,
      itemHeight: 8,
      textStyle: { color: '#475569', fontSize: 12 },
    },
    tooltip: {
      trigger: 'axis',
      axisPointer: { type: 'cross' },
      formatter: params => {
        if (!Array.isArray(params) || !params.length) return ''
        const idx = params[0].dataIndex
        const row = series[idx]
        if (!row) return ''
        const head = `<div style="font-weight:600;margin-bottom:4px">${escHtml(titlePrefix ? titlePrefix + ' · ' : '')}${escHtml(row.hourLabel)}</div>`
        const lines = [
          `降雨强度：<b>${fmtNum(row.rainIntensityMmH, 2)}</b> mm/h（步长 ${fmtNum(row.rainfallMm, 2)} mm）`,
          `洪峰入流：<b>${fmtNum(row.inflowM3S, 2)}</b> m³/s`,
          `泵站强排：<b>${fmtNum(row.pumpOutM3S, 2)}</b> m³/s（启泵 <b>${row.pumpsRunning ?? 0}</b> 台）`,
          `调蓄水位：<b>${fmtNum(row.storageLevelPct, 1)}</b>%（净溢流 ${fmtNum(row.overflowWanM3, 2)} 万m³）`,
          `外河水位：<b>${fmtNum(row.riverLevelM, 2)}</b> m · 污水厂负荷 <b>${fmtNum(row.wwtpLoadPct, 1)}</b>%`,
        ]
        return head + lines.join('<br/>')
      },
    },
    grid: { top: 44, left: 64, right: 58, bottom: 34 },
    xAxis: {
      type: 'category',
      data: labels,
      axisLabel: { color: '#64748b', fontSize: 11 },
    },
    yAxis: [
      {
        type: 'value',
        name: '雨强 / 流量',
        nameTextStyle: { color: '#64748b', fontSize: 11 },
        splitLine: { lineStyle: { color: '#eef2f6' } },
      },
      {
        type: 'value',
        name: '蓄满率(%) / 水位(m)',
        nameTextStyle: { color: '#64748b', fontSize: 11 },
        splitLine: { show: false },
      },
    ],
    series: [
      {
        name: '降雨强度(mm/h)',
        type: 'bar',
        yAxisIndex: 0,
        barMaxWidth: 18,
        data: series.map(x => safeNum(x.rainIntensityMmH)),
        itemStyle: { color: 'rgba(14, 165, 233, 0.45)', borderRadius: [3, 3, 0, 0] },
      },
      {
        name: '洪峰入流(m³/s)',
        type: 'line',
        yAxisIndex: 0,
        smooth: true,
        symbolSize: 6,
        data: series.map(x => safeNum(x.inflowM3S)),
        lineStyle: { color: '#1677ff', width: 2.4 },
        itemStyle: { color: '#1677ff' },
      },
      {
        name: '泵站强排(m³/s)',
        type: 'line',
        yAxisIndex: 0,
        smooth: true,
        symbolSize: 5,
        data: series.map(x => safeNum(x.pumpOutM3S)),
        lineStyle: { color: '#10b981', width: 2, type: 'dashed' },
        itemStyle: { color: '#10b981' },
      },
      {
        name: '调蓄水位(%)',
        type: 'line',
        yAxisIndex: 1,
        smooth: true,
        symbolSize: 5,
        data: series.map(x => safeNum(x.storageLevelPct)),
        lineStyle: { color: '#f59e0b', width: 2.2 },
        itemStyle: { color: '#f59e0b' },
      },
      {
        name: '外河水位(m)',
        type: 'line',
        yAxisIndex: 1,
        smooth: true,
        symbolSize: 5,
        data: series.map(x => safeNum(x.riverLevelM)),
        lineStyle: { color: '#8b5cf6', width: 2 },
        itemStyle: { color: '#8b5cf6' },
      },
    ],
  }
}

function buildCompareOption(compareList) {
  if (!Array.isArray(compareList) || compareList.length === 0) return null
  const rows = compareList.slice(0, 6).reverse()
  return {
    legend: {
      top: 0,
      left: 'center',
      itemWidth: 12,
      itemHeight: 8,
      textStyle: { color: '#475569', fontSize: 12 },
    },
    tooltip: { trigger: 'axis' },
    grid: { top: 44, left: 52, right: 54, bottom: 52 },
    xAxis: {
      type: 'category',
      data: rows.map(x => `${x.basinName.slice(0, 6)}\n${x.returnPeriodYr}Y`),
      axisLabel: { color: '#475569', fontSize: 11, interval: 0 },
    },
    yAxis: [
      {
        type: 'value',
        name: '溢流量(万m³)',
        nameTextStyle: { color: '#64748b', fontSize: 11 },
        splitLine: { lineStyle: { color: '#eef2f6' } },
      },
      {
        type: 'value',
        name: '削减率(%)',
        min: 0,
        max: 100,
        nameTextStyle: { color: '#64748b', fontSize: 11 },
        splitLine: { show: false },
      },
    ],
    series: [
      {
        name: '不调度溢流(万m³)',
        type: 'bar',
        barMaxWidth: 20,
        data: rows.map(x => safeNum(x.noDispatchOverflowWanM3)),
        itemStyle: { color: '#cbd5e1', borderRadius: [3, 3, 0, 0] },
      },
      {
        name: '联调预腾空溢流(万m³)',
        type: 'bar',
        barMaxWidth: 20,
        data: rows.map(x => safeNum(x.estOverflowWanM3)),
        itemStyle: { color: '#1677ff', borderRadius: [3, 3, 0, 0] },
      },
      {
        name: '溢流削减率(%)',
        type: 'line',
        yAxisIndex: 1,
        smooth: true,
        symbolSize: 7,
        data: rows.map(x => safeNum(x.overflowReducePct)),
        lineStyle: { color: '#10b981', width: 2.4 },
        itemStyle: { color: '#10b981' },
      },
    ],
  }
}

function printJointDispatchOrder(sim, detail) {
  if (!sim) return
  const cmds = Array.isArray(detail?.commands) ? detail.commands : []
  const actions = Array.isArray(detail?.actionPlan) ? detail.actionPlan : parseJsonSafe(sim.actionPlanJson, [])
  const rows = cmds.length > 0 ? cmds : actions.map((a, idx) => ({
    cmdCode: `预案-${idx + 1}`,
    targetType: a.targetType,
    targetName: a.targetName,
    plannedTime: a.plannedTime,
    instruction: a.instruction,
    predictedVal: a.predictedVal,
    measuredVal: null,
    errorPct: null,
    cmdStatus: 'planned',
    executorName: '待接令',
  }))

  const w = window.open('', '_blank', 'width=940,height=760')
  if (!w) {
    toast.err('浏览器拦截了打印窗口，请允许弹窗后重试')
    return
  }

  const stText = (SIM_ST[sim.simStatus] || [sim.simStatus])[0]
  const cmdRowsHtml = rows.map(r => {
    const tLabel = (TARGET_TYPE[r.targetType] || { label: r.targetType }).label
    const cSt = r.cmdStatus === 'planned' ? '预案拟定' : (CMD_ST[r.cmdStatus] || [r.cmdStatus])[0]
    const errText = r.cmdStatus === 'reviewed' && r.errorPct != null ? `${Number(r.errorPct).toFixed(2)}%` : '--'
    const measText = r.cmdStatus === 'reviewed' && r.measuredVal != null ? Number(r.measuredVal).toFixed(2) : '--'
    return `<tr>
      <td>${escHtml(r.cmdCode)}</td>
      <td>${escHtml(tLabel)}</td>
      <td>${escHtml(r.targetName)}</td>
      <td>${escHtml(r.plannedTime)}</td>
      <td>${escHtml(r.instruction)}</td>
      <td style="text-align:right">${fmtNum(r.predictedVal, 2)}</td>
      <td style="text-align:right">${escHtml(measText)}</td>
      <td style="text-align:right">${escHtml(errText)}</td>
      <td>${escHtml(r.executorName || '待签收')}<br/><small>${escHtml(cSt)}</small></td>
    </tr>`
  }).join('')

  const html = `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8">
  <title>厂网泵闸河一体化暴雨联合调度令 - ${escHtml(sim.simCode)}</title>
  <style>
    body{font-family:"PingFang SC","Microsoft YaHei",sans-serif;color:#0f172a;padding:28px 34px;line-height:1.55}
    .hdr{text-align:center;border-bottom:3px double #1e3a8a;padding-bottom:14px;margin-bottom:18px}
    .hdr h1{font-size:22px;margin:0 0 6px;color:#1e3a8a;letter-spacing:1px}
    .hdr .sub{font-size:13px;color:#475569}
    .meta{width:100%;border-collapse:collapse;margin-bottom:16px;font-size:13px}
    .meta th,.meta td{border:1px solid #cbd5e1;padding:8px 10px}
    .meta th{background:#f1f5f9;width:16%;text-align:left;color:#334155}
    .kpi{display:grid;grid-template-columns:repeat(4,1fr);gap:10px;margin-bottom:18px}
    .kpi div{border:1px solid #cbd5e1;background:#f8fafc;border-radius:6px;padding:10px;text-align:center}
    .kpi b{display:block;font-size:18px;color:#0f172a;margin-top:4px}
    .tbl{width:100%;border-collapse:collapse;font-size:12px;margin-bottom:20px}
    .tbl th,.tbl td{border:1px solid #cbd5e1;padding:7px 8px;vertical-align:top}
    .tbl th{background:#eff6ff;color:#1e3a8a}
    .sign{display:flex;justify-content:space-between;margin-top:34px;font-size:13px}
    .tip{font-size:12px;color:#64748b;margin-top:16px;border-top:1px dashed #cbd5e1;padding-top:10px}
    @media print{.noprint{display:none}}
  </style></head><body>
  <div class="hdr">
    <h1>厂-网-泵-闸-河一体化暴雨联合调度令</h1>
    <div class="sub">数字孪生“四预”指挥中心 · 令号：${escHtml(sim.simCode)} · 状态：${escHtml(stText)} · 签发日期：${escHtml(today())}</div>
  </div>
  <table class="meta">
    <tr><th>汇水片区</th><td>${escHtml(sim.basinName)}</td><th>所属厂站</th><td>${escHtml(sim.plantName || '--')}</td></tr>
    <tr><th>暴雨重现期</th><td>${escHtml(sim.returnPeriodYr)} 年一遇</td><th>降雨量 / 历时</th><td>${fmtNum(sim.rainfallMm, 1)} mm / ${fmtNum(sim.durationHours, 1)} h</td></tr>
    <tr><th>汇水面积 / 径流系数</th><td>${fmtNum(sim.catchmentKm2, 2)} km² / ${fmtNum(sim.runoffCoeff, 2)}</td><th>受纳河道起始水位</th><td>${fmtNum(sim.riverLevelM, 2)} m</td></tr>
    <tr><th>预腾空调蓄库容</th><td>${fmtNum(sim.storageCapWanM3, 2)} 万m³</td><th>泵站能力 / 厂抗冲击</th><td>${fmtNum(sim.pumpCapM3S, 1)} m³/s / ${fmtNum(sim.wwtpMaxShockM3H, 0)} m³/h</td></tr>
  </table>
  <div class="kpi">
    <div><span>总产流径流量</span><b>${fmtNum(sim.totalRunoffWanM3, 2)} 万m³</b></div>
    <div><span>推演洪峰入流</span><b>${fmtNum(sim.peakInflowM3S, 2)} m³/s</b></div>
    <div><span>联调溢流削减率</span><b style="color:#059669">${fmtNum(sim.overflowReducePct, 1)}%</b></div>
    <div><span>预计积水退水耗时</span><b>${fmtNum(sim.estDrainHours, 2)} h</b></div>
  </div>
  <table class="tbl">
    <thead><tr><th>指令号</th><th>调控对象</th><th>站点名称</th><th>计划时段</th><th>调度控制指令</th><th>预演目标</th><th>实测值</th><th>误差%</th><th>执行人/状态</th></tr></thead>
    <tbody>${cmdRowsHtml}</tbody>
  </table>
  <div class="sign">
    <div>编制/推演人：${escHtml(sim.creatorName || '--')}</div>
    <div>防汛总指挥签批：__________________</div>
    <div>复盘归档确认：__________________</div>
  </div>
  <div class="tip">注：各受令单位接令后须严格按照“签收 → 执行 → 实测复盘”闭环留痕，污水厂进水冲击负荷超 130% 时应立即启动初雨分流保护生化系统。</div>
  <div class="noprint" style="text-align:center;margin-top:20px"><button onclick="window.print()" style="padding:8px 22px;font-size:14px;cursor:pointer">打印调度令</button></div>
  </body></html>`
  w.document.open()
  w.document.write(html)
  w.document.close()
}

export default function DrainJointDispatchOps() {
  const { can } = useBiz() || { can: () => true }
  const canWrite = can('order.dispatch.edit') || can('order.dispatch.exec') || can('archive.household.edit') || can('safety.hazard.handle') || can('safety.hazard.accept')
  const plants = usePlants()
  const [get, set] = useQS()
  const rawTab = get('tab')
  const tab = VALID_TABS.includes(rawTab) ? rawTab : 'sims'
  const rawFocusId = Number(get('id'))
  const focusId = Number.isFinite(rawFocusId) && rawFocusId > 0 ? rawFocusId : 0
  const focusedRef = useRef('')
  const [act, busy] = useAct()

  // 全局厂站筛选与列表状态
  const [plantId, setPlantId] = useState('')
  const [simRpFilter, setSimRpFilter] = useState('')
  const [simStFilter, setSimStFilter] = useState('')
  const [simKw, setSimKw] = useState('')
  const [simPage, setSimPage] = useState(1)

  const [cmdTargetFilter, setCmdTargetFilter] = useState('')
  const [cmdStFilter, setCmdStFilter] = useState('')
  const [cmdKw, setCmdKw] = useState('')

  // 沙盘状态
  const [sandboxOpen, setSandboxOpen] = useState(true)
  const [sandboxForm, setSandboxForm] = useState({
    plantId: '',
    basinName: '姑苏古城厂网河片区',
    returnPeriodYr: 20,
    rainfallMm: 132,
    durationHours: 5,
    catchmentKm2: 8.6,
    runoffCoeff: 0.76,
    riverLevelM: 3.45,
    storageCapWanM3: 18.5,
    pumpCapM3S: 42.0,
    wwtpMaxShockM3H: 7200,
    creatorName: '',
  })
  const [sandboxResult, setSandboxResult] = useState(null)

  // 详情抽屉与指令推进弹窗
  const [detailSimId, setDetailSimId] = useState(null)
  const [advModal, setAdvModal] = useState(null) // { cmd, mode: 'ack'|'execute'|'review' }
  const [advForm, setAdvForm] = useState({ executorName: '', measuredVal: '', reviewNote: '' })

  // 总览数据
  const overviewSt = useLoad(() => biz.get('/t50-joint-dam/overview', { plantId }), [plantId])
  const stormOv = overviewSt.data?.storm || {}

  // 推演方案列表
  const simsSt = useLoad(
    () => biz.get('/t50-joint-dam/storm-sims', {
      plantId,
      returnPeriodYr: simRpFilter,
      simStatus: simStFilter,
      kw: simKw,
      page: simPage,
      size: 12,
    }),
    [plantId, simRpFilter, simStFilter, simKw, simPage]
  )
  const simRows = simsSt.data?.list || []
  const simTotal = simsSt.data?.total ?? 0

  // 为指令复盘 Tab 汇总所有方案的关联指令（通过加载详情列表）
  const cmdsBundleSt = useLoad(async () => {
    const res = await biz.get('/t50-joint-dam/storm-sims', { plantId, page: 1, size: 50 })
    const sims = res?.list || []
    const dispatched = sims.filter(s => (s.cmdCount ?? 0) > 0)
    const details = await Promise.all(dispatched.map(s => biz.get(`/t50-joint-dam/storm-sims/${s.id}/detail`)))
    const flat = []
    details.forEach(d => {
      const s = d?.simulation
      ;(d?.commands || []).forEach(c => {
        flat.push({
          ...c,
          basinName: s?.basinName || '--',
          returnPeriodYr: s?.returnPeriodYr ?? null,
        })
      })
    })
    return flat.sort((a, b) => Number(b.id) - Number(a.id))
  }, [plantId])

  const filteredCmds = useMemo(() => {
    const all = cmdsBundleSt.data || []
    const kw = cmdKw.trim().toLowerCase()
    return all.filter(r => {
      if (cmdTargetFilter && r.targetType !== cmdTargetFilter) return false
      if (cmdStFilter && r.cmdStatus !== cmdStFilter) return false
      if (kw) {
        const hay = `${r.cmdCode} ${r.simCode} ${r.targetName} ${r.basinName} ${r.executorName}`.toLowerCase()
        if (!hay.includes(kw)) return false
      }
      return true
    })
  }, [cmdsBundleSt.data, cmdTargetFilter, cmdStFilter, cmdKw])

  useEffect(() => {
    if (focusId <= 0) return
    const key = `${tab}:${focusId}`
    if (focusedRef.current === key) return
    if (tab === 'sims') {
      focusedRef.current = key
      setDetailSimId(focusId)
    } else if (tab === 'cmds') {
      const hit = (cmdsBundleSt.data || []).find(c => Number(c.id) === focusId)
      if (hit && hit.simId) {
        focusedRef.current = key
        setDetailSimId(hit.simId)
      }
    }
  }, [tab, focusId, cmdsBundleSt.data])

  // 详情抽屉加载
  const detailSt = useLoad(
    () => (detailSimId ? biz.get(`/t50-joint-dam/storm-sims/${detailSimId}/detail`) : Promise.resolve(null)),
    [detailSimId]
  )
  const detailSim = detailSt.data?.simulation || null
  const detailSeries = detailSt.data?.hourlySeries || []
  const detailActions = detailSt.data?.actionPlan || []
  const detailCmds = detailSt.data?.commands || []

  // 当前展示在顶部主过程线图上的数据（优先用沙盘最新结果，否则用总览推荐场次）
  const activeSeries = sandboxResult?.hourlySeries || stormOv.featuredSim?.hourlySeries || []
  const activeTitle = sandboxResult
    ? `${sandboxResult.basinName} · ${sandboxResult.returnPeriodYr}Y 沙盘实时预演`
    : stormOv.featuredSim
      ? `${stormOv.featuredSim.basinName} · ${stormOv.featuredSim.returnPeriodYr}Y (${stormOv.featuredSim.simCode})`
      : ''

  const hydroOption = useMemo(() => buildHydroOption(activeSeries, activeTitle), [activeSeries, activeTitle])
  const compareOption = useMemo(() => buildCompareOption(stormOv.simCompare || []), [stormOv.simCompare])
  const detailHydroOption = useMemo(
    () => buildHydroOption(detailSeries, detailSim ? `${detailSim.simCode}` : ''),
    [detailSeries, detailSim]
  )

  const refreshAll = () => {
    overviewSt.reload()
    simsSt.reload()
    cmdsBundleSt.reload()
    if (detailSimId) detailSt.reload()
  }

  // 切换沙盘重现期预设
  const applyReturnPeriod = preset => {
    setSandboxForm(prev => ({
      ...prev,
      returnPeriodYr: preset.yr,
      rainfallMm: preset.rainfallMm,
      durationHours: preset.durationHours,
      riverLevelM: preset.riverLevelM,
    }))
  }

  // 切换汇水片区工程参数模板
  const applyBasinPreset = name => {
    const hit = BASIN_PRESETS.find(b => b.name === name)
    if (!hit) {
      setSandboxForm(prev => ({ ...prev, basinName: name }))
      return
    }
    setSandboxForm(prev => ({
      ...prev,
      basinName: hit.name,
      catchmentKm2: hit.catchmentKm2,
      runoffCoeff: hit.runoffCoeff,
      riverLevelM: hit.riverLevelM,
      storageCapWanM3: hit.storageCapWanM3,
      pumpCapM3S: hit.pumpCapM3S,
      wwtpMaxShockM3H: hit.wwtpMaxShockM3H,
    }))
  }

  // 运行 dryRun 沙盘推演
  const runDrySimulate = async () => {
    const payload = {
      plantId: safeNum(sandboxForm.plantId || plantId, 0),
      basinName: sandboxForm.basinName,
      returnPeriodYr: Number(sandboxForm.returnPeriodYr),
      rainfallMm: Number(sandboxForm.rainfallMm),
      durationHours: Number(sandboxForm.durationHours),
      catchmentKm2: Number(sandboxForm.catchmentKm2),
      runoffCoeff: Number(sandboxForm.runoffCoeff),
      riverLevelM: Number(sandboxForm.riverLevelM),
      storageCapWanM3: Number(sandboxForm.storageCapWanM3),
      pumpCapM3S: Number(sandboxForm.pumpCapM3S),
      wwtpMaxShockM3H: Number(sandboxForm.wwtpMaxShockM3H),
      dryRun: true,
    }
    const r = await act(() => biz.post('/t50-joint-dam/storm-sims/simulate', payload), '水力推演完成，已实时刷新 12 小时过程线')
    if (r) setSandboxResult(r)
  }

  // 保存推演方案（可选并一键下发指令）
  const saveSimulation = async (autoDispatch = false) => {
    const payload = {
      plantId: safeNum(sandboxForm.plantId || plantId, 0),
      basinName: sandboxForm.basinName,
      returnPeriodYr: Number(sandboxForm.returnPeriodYr),
      rainfallMm: Number(sandboxForm.rainfallMm),
      durationHours: Number(sandboxForm.durationHours),
      catchmentKm2: Number(sandboxForm.catchmentKm2),
      runoffCoeff: Number(sandboxForm.runoffCoeff),
      riverLevelM: Number(sandboxForm.riverLevelM),
      storageCapWanM3: Number(sandboxForm.storageCapWanM3),
      pumpCapM3S: Number(sandboxForm.pumpCapM3S),
      wwtpMaxShockM3H: Number(sandboxForm.wwtpMaxShockM3H),
      creatorName: sandboxForm.creatorName,
      dryRun: false,
    }
    const msg = autoDispatch ? '方案已保存并一键下发协同调度指令' : '推演方案已保存至方案库'
    const res = await act(async () => {
      const saved = await biz.post('/t50-joint-dam/storm-sims/simulate', payload)
      if (autoDispatch && saved?.id) {
        await biz.post(`/t50-joint-dam/storm-sims/${saved.id}/dispatch`, {})
      }
      return saved
    }, msg)
    if (res) {
      setSandboxResult(res)
      refreshAll()
      if (res.id) setDetailSimId(res.id)
    }
  }

  // 对已有方案一键下发指令
  const dispatchExisting = async sim => {
    const r = await act(
      () => biz.post(`/t50-joint-dam/storm-sims/${sim.id}/dispatch`, {}),
      `已向 ${sim.basinName} 一键派发厂/网/泵/闸协同调度指令`
    )
    if (r) refreshAll()
  }

  // 打开指令推进弹窗
  const openCmdAdvance = (cmd, mode) => {
    setAdvForm({
      executorName: cmd.executorName || '',
      measuredVal: cmd.predictedVal != null ? String(cmd.predictedVal) : '',
      reviewNote: cmd.reviewNote || '',
    })
    setAdvModal({ cmd, mode })
  }

  // 提交指令推进
  const submitCmdAdvance = async () => {
    if (!advModal) return
    const { cmd, mode } = advModal
    const body = { action: mode }
    if (mode === 'ack') {
      body.executorName = advForm.executorName.trim()
    } else if (mode === 'review') {
      if (advForm.measuredVal.trim() === '' || Number.isNaN(Number(advForm.measuredVal))) {
        toast.err('复盘必须填写有效的实测结果数值')
        return
      }
      body.measuredVal = Number(advForm.measuredVal)
      body.reviewNote = advForm.reviewNote.trim()
    }
    const okMsg = mode === 'ack' ? '指令已签收接令' : mode === 'execute' ? '指令已登记执行完毕' : '复盘误差已由服务端精算归档'
    const r = await act(() => biz.post(`/t50-joint-dam/dispatch-cmds/${cmd.id}/advance`, body), okMsg)
    if (r) {
      setAdvModal(null)
      refreshAll()
    }
  }

  // 导出方案台账 CSV
  const handleExportSims = () => {
    if (!simRows.length) {
      toast.err('当前无推演方案可导出')
      return
    }
    exportCsv(
      `暴雨联合调度推演方案_${today()}.csv`,
      ['方案编号', '所属厂站', '汇水片区', '重现期(年)', '降雨量(mm)', '历时(h)', '总径流(万m³)', '洪峰入流(m³/s)', '调蓄蓄满率(%)', '净溢流(万m³)', '溢流削减率(%)', '污水厂冲击(%)', '退水耗时(h)', '状态', '编制人'],
      simRows.map(s => [
        s.simCode, s.plantName, s.basinName, s.returnPeriodYr, s.rainfallMm, s.durationHours,
        s.totalRunoffWanM3, s.peakInflowM3S, s.storageFillPct, s.estOverflowWanM3, s.overflowReducePct,
        s.wwtpShockLoadPct, s.estDrainHours, (SIM_ST[s.simStatus] || [s.simStatus])[0], s.creatorName,
      ])
    )
  }

  // KPI 辅助统计
  const highRiskCount = useMemo(
    () => (stormOv.simCompare || []).filter(x => safeNum(x.storageFillPct) > 100 || safeNum(x.estOverflowWanM3) > 0).length,
    [stormOv.simCompare]
  )
  const wwtpShockCount = useMemo(
    () => (stormOv.simCompare || []).filter(x => safeNum(x.wwtpShockLoadPct) > 130).length,
    [stormOv.simCompare]
  )

  const simColumns = [
    {
      k: 'simCode', t: '方案编号', w: 165,
      r: r => <div>
        <div style={{ fontWeight: 600, color: '#0f172a' }}>{r.simCode}</div>
        <div className="biz-muted" style={{ fontSize: 12 }}>{r.plantName || '--'}</div>
      </div>,
    },
    {
      k: 'basinName', t: '汇水片区 / 情景', w: 190,
      r: r => <div>
        <div>{r.basinName}</div>
        <div style={{ marginTop: 2 }}>
          <Tag c={r.returnPeriodYr >= 50 ? 'red' : r.returnPeriodYr >= 20 ? 'orange' : 'blue'}>{r.returnPeriodYr} 年一遇</Tag>
          <span className="biz-muted" style={{ fontSize: 12, marginLeft: 6 }}>{fmtNum(r.rainfallMm, 0)}mm / {fmtNum(r.durationHours, 0)}h</span>
        </div>
      </div>,
    },
    { k: 'totalRunoffWanM3', t: '总径流(万m³)', w: 112, num: true, r: r => fmtNum(r.totalRunoffWanM3, 2) },
    { k: 'peakInflowM3S', t: '洪峰(m³/s)', w: 100, num: true, r: r => fmtNum(r.peakInflowM3S, 2) },
    {
      k: 'storageFillPct', t: '调蓄蓄满率', w: 110, num: true,
      r: r => <span style={{ fontWeight: 600, color: fillColor(r.storageFillPct) }}>{fmtNum(r.storageFillPct, 1)}%</span>,
    },
    {
      k: 'overflowReducePct', t: '溢流削减率', w: 106, num: true,
      r: r => <span style={{ fontWeight: 600, color: '#059669' }}>{fmtNum(r.overflowReducePct, 1)}%</span>,
    },
    {
      k: 'wwtpShockLoadPct', t: '厂冲击负荷', w: 106, num: true,
      r: r => <span style={{ color: safeNum(r.wwtpShockLoadPct) > 130 ? '#dc2626' : '#334155', fontWeight: safeNum(r.wwtpShockLoadPct) > 130 ? 600 : 400 }}>
        {fmtNum(r.wwtpShockLoadPct, 1)}%
      </span>,
    },
    {
      k: 'cmdProgress', t: '指令闭环', w: 108, align: 'center',
      r: r => r.cmdCount > 0
        ? <span>{r.reviewedCmdCount}/{r.cmdCount}{r.reviewedCmdCount > 0 ? <small className="biz-muted" style={{ display: 'block' }}>误差 {fmtNum(r.avgErrorPct, 1)}%</small> : null}</span>
        : <span className="biz-muted">未下发</span>,
    },
    { k: 'simStatus', t: '状态', w: 115, align: 'center', r: r => stTag(SIM_ST, r.simStatus) },
    {
      k: 'op', t: '操作', w: 185, fixed: 'right',
      r: r => <div style={{ display: 'flex', gap: 6, flexWrap: 'nowrap' }}>
        <Btn sm kind="soft" icon="eye" onClick={e => { e.stopPropagation(); setDetailSimId(r.id) }}>过程线/复盘</Btn>
        {canWrite && r.simStatus === 'simulated' && (
          <Btn sm kind="pri" icon="send" loading={busy} onClick={e => { e.stopPropagation(); dispatchExisting(r) }}>下发</Btn>
        )}
      </div>,
    },
  ]

  const cmdColumns = [
    {
      k: 'cmdCode', t: '指令号 / 方案', w: 170,
      r: r => <div>
        <div style={{ fontWeight: 600 }}>{r.cmdCode}</div>
        <div className="biz-muted" style={{ fontSize: 12 }}>{r.simCode}</div>
      </div>,
    },
    { k: 'targetType', t: '调控对象', w: 118, r: r => targetTag(r.targetType) },
    {
      k: 'targetName', t: '站点与调度指令', w: 280,
      r: r => <div>
        <div style={{ fontWeight: 500 }}>{r.targetName} <span className="biz-muted" style={{ fontSize: 12 }}>({r.plannedTime})</span></div>
        <div className="biz-muted" style={{ fontSize: 12, marginTop: 2 }}>{r.instruction}</div>
      </div>,
    },
    { k: 'predictedVal', t: '预演目标', w: 92, num: true, r: r => fmtNum(r.predictedVal, 2) },
    {
      k: 'measuredVal', t: '实测结果', w: 92, num: true,
      r: r => r.cmdStatus === 'reviewed' ? fmtNum(r.measuredVal, 2) : <span className="biz-muted">--</span>,
    },
    {
      k: 'errorPct', t: '复盘误差', w: 92, num: true,
      r: r => r.cmdStatus === 'reviewed'
        ? <span style={{ fontWeight: 600, color: errColor(r.errorPct) }}>{fmtNum(r.errorPct, 2)}%</span>
        : <span className="biz-muted">--</span>,
    },
    { k: 'executorName', t: '责任执行人', w: 98, r: r => r.executorName || <span className="biz-muted">待接令</span> },
    { k: 'cmdStatus', t: '状态', w: 118, align: 'center', r: r => stTag(CMD_ST, r.cmdStatus) },
    {
      k: 'op', t: '闭环推进', w: 125, fixed: 'right',
      r: r => canWrite ? (
        r.cmdStatus === 'issued' ? <Btn sm kind="pri" icon="check" onClick={() => openCmdAdvance(r, 'ack')}>签收</Btn>
          : r.cmdStatus === 'acked' ? <Btn sm kind="ok" icon="play" onClick={() => openCmdAdvance(r, 'execute')}>执行</Btn>
            : r.cmdStatus === 'executed' ? <Btn sm kind="soft" icon="target" onClick={() => openCmdAdvance(r, 'review')}>复盘</Btn>
              : <Tag c="green">已归档</Tag>
      ) : <span className="biz-muted">只读</span>,
    },
  ]

  return <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
    {/* 顶部 6 项核心 KPI */}
    <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(6, minmax(0, 1fr))' }}>
      <Stat k="暴雨推演方案" v={stormOv.simCount ?? 0} unit="场" icon="cloudRain" tone="blue"
        sub={`已下发 ${stormOv.dispatchedSimCnt ?? 0} · 已复盘 ${stormOv.reviewedSimCnt ?? 0}`} />
      <Stat k="平均溢流削减率" v={fmtNum(stormOv.avgReducePct, 1)} unit="%" icon="trendDown" tone="green"
        color="#059669" sub="对比不调度基准情景" />
      <Stat k="协同调度指令" v={stormOv.cmdCount ?? 0} unit="条" icon="dispatch" tone="aqua"
        sub={`待闭环 ${stormOv.pendingCmdCnt ?? 0} · 已复盘 ${stormOv.reviewedCmdCnt ?? 0}`} />
      <Stat k="预演复盘平均误差" v={fmtNum(stormOv.avgCmdErrorPct, 2)} unit="%" icon="target" tone="purple"
        color={errColor(stormOv.avgCmdErrorPct)} sub="目标精度 ≤ 10%" />
      <Stat k="调蓄溢流警戒场次" v={highRiskCount} unit="场" icon="alert" tone={highRiskCount > 0 ? 'red' : 'green'}
        color={highRiskCount > 0 ? '#dc2626' : '#059669'} sub="蓄满率 > 100% 或净溢流" />
      <Stat k="污水厂冲击预警" v={wwtpShockCount} unit="场" icon="factory" tone={wwtpShockCount > 0 ? 'orange' : 'green'}
        color={wwtpShockCount > 0 ? '#d97706' : '#059669'} sub="负荷率 > 130% 需分流" />
    </div>

    {/* 顶部交互式暴雨情景水力联调预演沙盘 */}
    <Card
      icon="sliders"
      title="厂-网-泵-闸-河暴雨情景水力联调预演沙盘"
      sub="芝加哥雨型 12 步长产汇流演进 · 实时评估预腾空削减效益与污水厂冲击负荷"
      ext={<div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
        <Btn sm onClick={() => setSandboxOpen(v => !v)} icon={sandboxOpen ? 'chevUp' : 'chevDown'}>
          {sandboxOpen ? '收起沙盘' : '展开沙盘'}
        </Btn>
      </div>}
    >
      {sandboxOpen && <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
        {/* 重现期快速切换卡 */}
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 10 }}>
          {RP_PRESETS.map(p => {
            const active = Number(sandboxForm.returnPeriodYr) === p.yr
            return <div key={p.yr}
              onClick={() => applyReturnPeriod(p)}
              style={{
                border: active ? '2px solid #1677ff' : '1px solid #e2e8f0',
                background: active ? '#eff6ff' : '#f8fafc',
                borderRadius: 8, padding: '10px 12px', cursor: 'pointer', transition: 'all .15s',
              }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                <span style={{ fontWeight: 600, color: '#0f172a' }}>{p.label}</span>
                <Tag c={p.tone}>{p.rainfallMm} mm</Tag>
              </div>
              <div className="biz-muted" style={{ fontSize: 12, marginTop: 4 }}>{p.desc}</div>
            </div>
          })}
        </div>

        {/* 沙盘参数栅格 */}
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 12 }}>
          <Field label="所属厂站">
            <PlantSelect value={sandboxForm.plantId || plantId} onChange={v => setSandboxForm(x => ({ ...x, plantId: v }))} all="默认授权厂站" plants={plants} />
          </Field>
          <Field label="汇水片区（支持快速套用模板）">
            <Select
              value={sandboxForm.basinName}
              onChange={applyBasinPreset}
              options={BASIN_PRESETS.map(b => ({ v: b.name, n: b.name }))}
            />
          </Field>
          <Field label={`总降雨量：${sandboxForm.rainfallMm} mm`}>
            <Input type="number" step="2" min="10" max="500" value={sandboxForm.rainfallMm}
              onChange={v => setSandboxForm(x => ({ ...x, rainfallMm: v }))} />
          </Field>
          <Field label={`降雨历时：${sandboxForm.durationHours} h`}>
            <Input type="number" step="0.5" min="1" max="24" value={sandboxForm.durationHours}
              onChange={v => setSandboxForm(x => ({ ...x, durationHours: v }))} />
          </Field>
          <Field label="汇水面积 (km²)">
            <Input type="number" step="0.2" min="0.5" max="100" value={sandboxForm.catchmentKm2}
              onChange={v => setSandboxForm(x => ({ ...x, catchmentKm2: v }))} />
          </Field>
          <Field label="综合径流系数 (0.55~0.80)">
            <Input type="number" step="0.01" min="0.1" max="0.98" value={sandboxForm.runoffCoeff}
              onChange={v => setSandboxForm(x => ({ ...x, runoffCoeff: v }))} />
          </Field>
          <Field label="受纳河道起始水位 (m)">
            <Input type="number" step="0.05" min="1.5" max="8" value={sandboxForm.riverLevelM}
              onChange={v => setSandboxForm(x => ({ ...x, riverLevelM: v }))} />
          </Field>
          <Field label="调蓄池预腾空可用库容 (万m³)">
            <Input type="number" step="0.5" min="0" max="200" value={sandboxForm.storageCapWanM3}
              onChange={v => setSandboxForm(x => ({ ...x, storageCapWanM3: v }))} />
          </Field>
          <Field label="排涝泵站总抽排能力 (m³/s)">
            <Input type="number" step="2" min="0" max="300" value={sandboxForm.pumpCapM3S}
              onChange={v => setSandboxForm(x => ({ ...x, pumpCapM3S: v }))} />
          </Field>
          <Field label="下游污水厂抗冲击峰值 (m³/h)">
            <Input type="number" step="200" min="500" max="50000" value={sandboxForm.wwtpMaxShockM3H}
              onChange={v => setSandboxForm(x => ({ ...x, wwtpMaxShockM3H: v }))} />
          </Field>
          <Field label="方案编制人（可选）">
            <Input value={sandboxForm.creatorName} placeholder="默认取当前登录账号"
              onChange={v => setSandboxForm(x => ({ ...x, creatorName: v }))} />
          </Field>
          <div style={{ display: 'flex', alignItems: 'flex-end', gap: 8, flexWrap: 'wrap' }}>
            <Btn kind="pri" icon="play" loading={busy} disabled={!canWrite} onClick={runDrySimulate}>运行水力推演</Btn>
            <Btn kind="soft" icon="clipboard" loading={busy} disabled={!canWrite} onClick={() => saveSimulation(false)}>保存方案</Btn>
          </div>
        </div>

        {/* 沙盘推演精算结果横条 */}
        {sandboxResult && <div style={{
          background: sandboxResult.riskLevel === 'danger' ? '#fef2f2' : sandboxResult.riskLevel === 'warning' ? '#fffbeb' : '#ecfdf5',
          border: `1px solid ${sandboxResult.riskLevel === 'danger' ? '#fecaca' : sandboxResult.riskLevel === 'warning' ? '#fde68a' : '#a7f3d0'}`,
          borderRadius: 8, padding: '12px 16px',
        }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 10 }}>
            <div style={{ display: 'flex', gap: 18, flexWrap: 'wrap', fontSize: 13 }}>
              <span>总产流：<b>{fmtNum(sandboxResult.totalRunoffWanM3, 2)} 万m³</b></span>
              <span>洪峰入流：<b>{fmtNum(sandboxResult.peakInflowM3S, 2)} m³/s</b></span>
              <span>调蓄蓄满率：<b style={{ color: fillColor(sandboxResult.storageFillPct) }}>{fmtNum(sandboxResult.storageFillPct, 1)}%</b></span>
              <span>预计净溢流：<b>{fmtNum(sandboxResult.estOverflowWanM3, 2)} 万m³</b>（不调度 {fmtNum(sandboxResult.noDispatchOverflowWanM3, 2)}）</span>
              <span>溢流削减率：<b style={{ color: '#059669' }}>{fmtNum(sandboxResult.overflowReducePct, 1)}%</b></span>
              <span>污水厂冲击：<b>{fmtNum(sandboxResult.wwtpShockLoadPct, 1)}%</b></span>
              <span>退水耗时：<b>{fmtNum(sandboxResult.estDrainHours, 2)} h</b></span>
            </div>
            {canWrite && (
              <Btn kind="ok" icon="send" loading={busy} onClick={() => saveSimulation(true)}>
                保存方案并一键下发联调指令
              </Btn>
            )}
          </div>
          {Array.isArray(sandboxResult.warnings) && sandboxResult.warnings.length > 0 && (
            <div style={{ marginTop: 8, fontSize: 12, color: '#334155', display: 'flex', flexDirection: 'column', gap: 3 }}>
              {sandboxResult.warnings.map((w, i) => <div key={i}>• {w}</div>)}
            </div>
          )}
        </div>}
      </div>}
    </Card>

    {/* 双 ECharts 图表：12 小时双轴水文过程线 + 溢流削减对比 */}
    <div style={{ display: 'grid', gridTemplateColumns: 'minmax(0, 1.45fr) minmax(0, 1fr)', gap: 14 }}>
      <Card
        icon="activity"
        title="12 小时逐小时水文过程线（双轴耦合）"
        sub={activeTitle || '实时降雨强度 · 洪峰入流 · 泵站强排 · 调蓄水位 · 外河水位'}
      >
        <BizChart option={hydroOption} height={300} />
      </Card>
      <Card
        icon="chart"
        title="联调预腾空 vs 不调度溢流削减对比"
        sub="验证雨前腾空调蓄与节制闸预降的定量防涝削减效益"
      >
        <BizChart option={compareOption} height={300} />
      </Card>
    </div>

    {/* 2 Tab 业务台账 */}
    <Tabs
      value={tab}
      onChange={t => set({ tab: t })}
      items={[
        { k: 'sims', n: '暴雨联调推演方案库', c: simTotal, icon: 'cloudRain' },
        { k: 'cmds', n: '厂网泵闸协同调度指令复盘', c: stormOv.pendingCmdCnt || null, icon: 'dispatch' },
      ]}
    />

    {focusId > 0 && (
      <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', padding: '8px 14px' }}>
        <span><BizIcon n="pin" s={14} style={{ verticalAlign: -2, marginRight: 6 }} />正在定位待办单据 <b>#{focusId}</b></span>
        <Btn sm kind="soft" icon="x" onClick={() => set({ id: '' })}>清除定位</Btn>
      </div>
    )}

    {tab === 'sims' ? (
      <Card flush>
        <FilterBar
          right={<>
            <Btn icon="refresh" onClick={refreshAll}>刷新</Btn>
            <Btn icon="file" onClick={handleExportSims}>导出 CSV</Btn>
          </>}
        >
          <PlantSelect value={plantId} onChange={v => { setPlantId(v); setSimPage(1) }} plants={plants} />
          <Select value={simRpFilter} onChange={v => { setSimRpFilter(v); setSimPage(1) }} all="全部重现期"
            options={[1, 5, 20, 50].map(y => ({ v: String(y), n: `${y} 年一遇` }))} />
          <Select value={simStFilter} onChange={v => { setSimStFilter(v); setSimPage(1) }} all="全部状态"
            options={Object.entries(SIM_ST).map(([v, [n]]) => ({ v, n }))} />
          <Search value={simKw} onChange={v => { setSimKw(v); setSimPage(1) }} placeholder="方案号/汇水片区/编制人" />
        </FilterBar>
        <Table
          columns={simColumns}
          rows={simRows}
          selected={focusId > 0 ? focusId : detailSimId}
          loading={simsSt.loading}
          onRow={r => setDetailSimId(r.id)}
          empty="暂无符合条件的暴雨推演方案"
        />
        <div style={{ padding: '10px 14px' }}>
          <Pager page={simPage} size={12} total={simTotal} onChange={setSimPage} />
        </div>
      </Card>
    ) : (
      <Card flush>
        <FilterBar
          right={<Btn icon="refresh" onClick={refreshAll}>刷新</Btn>}
        >
          <PlantSelect value={plantId} onChange={setPlantId} plants={plants} />
          <Select value={cmdTargetFilter} onChange={setCmdTargetFilter} all="全部调控对象"
            options={Object.entries(TARGET_TYPE).map(([v, meta]) => ({ v, n: meta.label }))} />
          <Select value={cmdStFilter} onChange={setCmdStFilter} all="全部指令状态"
            options={Object.entries(CMD_ST).map(([v, [n]]) => ({ v, n }))} />
          <Search value={cmdKw} onChange={setCmdKw} placeholder="指令号/方案号/站点/执行人" />
        </FilterBar>
        <Table
          columns={cmdColumns}
          rows={filteredCmds}
          selected={focusId > 0 ? focusId : null}
          loading={cmdsBundleSt.loading}
          empty="暂无已下发的厂网泵闸协同调度指令"
        />
      </Card>
    )}

    {/* 联调方案与指令复盘详情 Drawer (width=840) */}
    {detailSimId && (
      <Drawer
        width={840}
        title={detailSim ? `暴雨联合调度推演与复盘 · ${detailSim.simCode}` : '加载方案详情…'}
        sub={detailSim ? `${detailSim.basinName} · ${detailSim.returnPeriodYr} 年一遇 · ${detailSim.plantName || ''}` : ''}
        onClose={() => setDetailSimId(null)}
        ext={detailSim && (
          <div style={{ display: 'flex', gap: 8 }}>
            <Btn sm icon="file" onClick={() => printJointDispatchOrder(detailSim, detailSt.data)}>
              打印联合调度令
            </Btn>
            {canWrite && detailSim.simStatus === 'simulated' && (
              <Btn sm kind="pri" icon="send" loading={busy} onClick={() => dispatchExisting(detailSim)}>
                一键下发指令
              </Btn>
            )}
          </div>
        )}
      >
        {detailSim ? (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
            {/* 关键水力指标卡 */}
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 10 }}>
              <div style={{ background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: 8, padding: 10 }}>
                <div className="biz-muted" style={{ fontSize: 12 }}>总产流径流量</div>
                <div style={{ fontSize: 18, fontWeight: 700, marginTop: 2 }}>{fmtNum(detailSim.totalRunoffWanM3, 2)} <small>万m³</small></div>
              </div>
              <div style={{ background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: 8, padding: 10 }}>
                <div className="biz-muted" style={{ fontSize: 12 }}>推演洪峰入流</div>
                <div style={{ fontSize: 18, fontWeight: 700, marginTop: 2 }}>{fmtNum(detailSim.peakInflowM3S, 2)} <small>m³/s</small></div>
              </div>
              <div style={{ background: '#ecfdf5', border: '1px solid #a7f3d0', borderRadius: 8, padding: 10 }}>
                <div className="biz-muted" style={{ fontSize: 12 }}>溢流削减率</div>
                <div style={{ fontSize: 18, fontWeight: 700, color: '#059669', marginTop: 2 }}>{fmtNum(detailSim.overflowReducePct, 1)}%</div>
              </div>
              <div style={{ background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: 8, padding: 10 }}>
                <div className="biz-muted" style={{ fontSize: 12 }}>预计退水耗时</div>
                <div style={{ fontSize: 18, fontWeight: 700, marginTop: 2 }}>{fmtNum(detailSim.estDrainHours, 2)} <small>h</small></div>
              </div>
            </div>

            <div style={{ fontSize: 13, color: '#334155', background: '#f8fafc', borderRadius: 6, padding: '8px 12px', display: 'flex', flexWrap: 'wrap', gap: 16 }}>
              <span>降雨量：<b>{fmtNum(detailSim.rainfallMm, 1)} mm</b></span>
              <span>历时：<b>{fmtNum(detailSim.durationHours, 1)} h</b></span>
              <span>汇水面积：<b>{fmtNum(detailSim.catchmentKm2, 2)} km²</b></span>
              <span>径流系数：<b>{fmtNum(detailSim.runoffCoeff, 2)}</b></span>
              <span>调蓄蓄满率：<b style={{ color: fillColor(detailSim.storageFillPct) }}>{fmtNum(detailSim.storageFillPct, 1)}%</b></span>
              <span>污水厂冲击：<b style={{ color: safeNum(detailSim.wwtpShockLoadPct) > 130 ? '#dc2626' : '#0f172a' }}>{fmtNum(detailSim.wwtpShockLoadPct, 1)}%</b></span>
              <span>状态：{stTag(SIM_ST, detailSim.simStatus)}</span>
            </div>

            {/* 抽屉内 12 步长水文过程线 */}
            <Card icon="activity" title="12 步长逐小时水文过程线" sub="含降雨强度、入流流量、泵站强排、调蓄水位与外河水位">
              <BizChart option={detailHydroOption} height={260} />
            </Card>

            {/* 关联厂/网/泵/闸协同调度指令子表 */}
            <Card
              icon="dispatch"
              title="厂 / 网 / 泵 / 闸协同调度指令与误差复盘"
              sub={detailCmds.length > 0 ? `共 ${detailCmds.length} 条指令，已完成复盘 ${detailSim.reviewedCmdCount} 条` : '当前为预案拟定清单，点击右上角「一键下发指令」生成执行子单'}
              flush
            >
              {detailCmds.length > 0 ? (
                <Table
                  rows={detailCmds}
                  columns={[
                    { k: 'cmdCode', t: '指令号', w: 145 },
                    { k: 'targetType', t: '对象', w: 105, r: r => targetTag(r.targetType) },
                    {
                      k: 'instruction', t: '调度指令', w: 230,
                      r: r => <div>
                        <div style={{ fontWeight: 500, fontSize: 12 }}>{r.targetName} · {r.plannedTime}</div>
                        <div className="biz-muted" style={{ fontSize: 12 }}>{r.instruction}</div>
                      </div>,
                    },
                    { k: 'predictedVal', t: '预演值', w: 72, num: true, r: r => fmtNum(r.predictedVal, 2) },
                    {
                      k: 'measuredVal', t: '实测/误差', w: 96, num: true,
                      r: r => r.cmdStatus === 'reviewed'
                        ? <div>
                            <div>{fmtNum(r.measuredVal, 2)}</div>
                            <div style={{ fontSize: 11, fontWeight: 600, color: errColor(r.errorPct) }}>误差 {fmtNum(r.errorPct, 2)}%</div>
                          </div>
                        : <span className="biz-muted">--</span>,
                    },
                    { k: 'cmdStatus', t: '状态', w: 102, align: 'center', r: r => stTag(CMD_ST, r.cmdStatus) },
                    {
                      k: 'op', t: '操作', w: 80, fixed: 'right',
                      r: r => canWrite ? (
                        r.cmdStatus === 'issued' ? <Btn sm kind="pri" onClick={() => openCmdAdvance(r, 'ack')}>签收</Btn>
                          : r.cmdStatus === 'acked' ? <Btn sm kind="ok" onClick={() => openCmdAdvance(r, 'execute')}>执行</Btn>
                            : r.cmdStatus === 'executed' ? <Btn sm kind="soft" onClick={() => openCmdAdvance(r, 'review')}>复盘</Btn>
                              : <span className="biz-muted">完成</span>
                      ) : <span className="biz-muted">只读</span>,
                    },
                  ]}
                />
              ) : (
                <Table
                  rows={detailActions.map((a, idx) => ({ ...a, id: idx + 1 }))}
                  columns={[
                    { k: 'targetType', t: '调控对象', w: 120, r: r => targetTag(r.targetType) },
                    { k: 'targetName', t: '站点名称', w: 180 },
                    { k: 'plannedTime', t: '计划时段', w: 120 },
                    { k: 'instruction', t: '预拟调度指令' },
                    { k: 'predictedVal', t: '目标值', w: 96, num: true, r: r => `${fmtNum(r.predictedVal, 2)} ${r.unit || ''}` },
                  ]}
                />
              )}
            </Card>

            {/* 12 步长逐时演算明细表 */}
            <Card icon="list" title="12 步长水文水力演算明细表" flush>
              <Table
                maxH={240}
                rowKey="step"
                rows={detailSeries}
                columns={[
                  { k: 'hourLabel', t: '时段', w: 72 },
                  { k: 'rainfallMm', t: '雨量(mm)', w: 84, num: true, r: r => fmtNum(r.rainfallMm, 2) },
                  { k: 'rainIntensityMmH', t: '雨强(mm/h)', w: 92, num: true, r: r => fmtNum(r.rainIntensityMmH, 2) },
                  { k: 'inflowM3S', t: '入流(m³/s)', w: 90, num: true, r: r => fmtNum(r.inflowM3S, 2) },
                  { k: 'pumpOutM3S', t: '强排(m³/s)', w: 90, num: true, r: r => fmtNum(r.pumpOutM3S, 2) },
                  { k: 'pumpsRunning', t: '启泵(台)', w: 76, num: true },
                  {
                    k: 'storageLevelPct', t: '蓄满率(%)', w: 88, num: true,
                    r: r => <span style={{ color: fillColor(r.storageLevelPct), fontWeight: 600 }}>{fmtNum(r.storageLevelPct, 1)}%</span>,
                  },
                  { k: 'overflowWanM3', t: '净溢流(万m³)', w: 96, num: true, r: r => fmtNum(r.overflowWanM3, 2) },
                  { k: 'riverLevelM', t: '外河(m)', w: 80, num: true, r: r => fmtNum(r.riverLevelM, 2) },
                  { k: 'wwtpLoadPct', t: '厂负荷(%)', w: 88, num: true, r: r => fmtNum(r.wwtpLoadPct, 1) },
                ]}
              />
            </Card>

            <AttachPanel bizType="storm_sim" bizId={detailSim.id} plantId={detailSim.plantId} canEdit={canWrite} title="佐证附件与影像留档" />
          </div>
        ) : <div className="biz-muted" style={{ padding: 24 }}>正在加载暴雨联调推演详情…</div>}
      </Drawer>
    )}

    {/* 协同调度指令闭环推进弹窗 */}
    {advModal && (
      <Modal
        width={520}
        title={advModal.mode === 'ack' ? '签收协同调度指令' : advModal.mode === 'execute' ? '确认调度指令执行完毕' : '录入实测值并复盘误差'}
        onClose={() => setAdvModal(null)}
        footer={<>
          <Btn onClick={() => setAdvModal(null)}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submitCmdAdvance}>
            {advModal.mode === 'ack' ? '确认签收' : advModal.mode === 'execute' ? '确认已执行' : '提交复盘精算'}
          </Btn>
        </>}
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
          <Steps items={CMD_STEPS} cur={cmdStepIndex(advModal.cmd.cmdStatus)} finished={advModal.cmd.cmdStatus === 'reviewed'} />
          <div style={{ background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: 6, padding: '10px 12px', fontSize: 13 }}>
            <div style={{ fontWeight: 600 }}>{advModal.cmd.cmdCode} · {advModal.cmd.targetName}</div>
            <div className="biz-muted" style={{ marginTop: 4 }}>{advModal.cmd.instruction}</div>
            <div style={{ marginTop: 6 }}>预演目标值：<b>{fmtNum(advModal.cmd.predictedVal, 2)}</b></div>
          </div>

          {advModal.mode === 'ack' && (
            <Field label="接令责任人" hint="留空默认当前登录账号">
              <Input value={advForm.executorName} onChange={v => setAdvForm(x => ({ ...x, executorName: v }))} placeholder="输入现场责任人姓名" />
            </Field>
          )}
          {advModal.mode === 'execute' && (
            <div style={{ fontSize: 13, color: '#334155' }}>
              请确认现场已完成上述调度控制动作（如启泵/预降闸门/预腾空液位/初雨分流），提交后将记录执行时间戳并流转至待复盘环节。
            </div>
          )}
          {advModal.mode === 'review' && (
            <>
              <Field label="实测结果数值" req hint="服务端自动按 |实测 - 预演| / |预演| × 100% 精算复盘误差">
                <Input type="number" step="0.01" value={advForm.measuredVal}
                  onChange={v => setAdvForm(x => ({ ...x, measuredVal: v }))} />
              </Field>
              <Field label="复盘分析说明">
                <Area rows={3} value={advForm.reviewNote}
                  onChange={v => setAdvForm(x => ({ ...x, reviewNote: v }))}
                  placeholder="记录实际水位/流量偏差原因与模型参数率定建议" />
              </Field>
            </>
          )}
        </div>
      </Modal>
    )}
  </div>
}
