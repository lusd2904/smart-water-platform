// T50-05 大坝与堤防工程安全监测（SL 725 / SL 601）与三类坝限运险情联控系统
import React, { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react'
import {
  biz, useLoad, useAct, useBiz, useQS, usePlants, BizIcon, Tabs, Table, Pager, Card, Stat, Tag, Btn,
  Field, Input, Area, Select, Modal, Drawer, FilterBar, Search, PlantSelect, Steps, BizChart, AttachPanel, Loading, toast, fmtN, today,
} from './kit'
import { exportCsv } from './ReportMonthly'

const SafetyGroup = lazy(() => import('./Safety'))

const VALID_TABS = ['points', 'readings', 'incidents', 'levee']

const DAM_GRADE = {
  grade1_safe: { label: '一类坝·安全', tag: 'green' },
  grade2_watch: { label: '二类坝·关注', tag: 'orange' },
  grade3_limit: { label: '三类坝·病险限运', tag: 'red' },
}

const SENSOR_TYPE = {
  piezometer: { label: '渗压计/扬压力', short: '渗压/扬压力', unit: 'kPa', icon: 'gauge' },
  displacement: { label: '表面垂直/水平位移', short: '表面位移', unit: 'mm', icon: 'activity' },
  seepage: { label: '坝基渗流量', short: '渗流量', unit: 'L/s', icon: 'drop' },
  crack: { label: '伸缩缝开合度', short: '伸缩缝', unit: 'mm', icon: 'layers' },
}

const SAFETY_ST = {
  normal: ['正常受控', 'green'],
  attention: ['关注异常', 'orange'],
  danger: ['险情警戒', 'red'],
}

const INC_TYPE = {
  uplift_high: '扬压力偏高',
  seepage_muddy: '浑水渗漏管涌',
  crest_settle: '坝顶沉降突变',
  flood_limit_exceed: '超汛限水位',
}

const INC_SEV = {
  general: ['一般', 'blue'],
  major: ['较大', 'orange'],
  critical: ['重大/特大', 'red'],
}

const INC_ST = {
  reported: ['已上报待限运', 'gray'],
  limiting: ['限运控险中', 'orange'],
  rescued: ['已抢险待销号', 'blue'],
  closed: ['已复核销号', 'green'],
}

const INC_STEPS = [
  { n: '险情上报', sub: '监测超限自动/人工立案' },
  { n: '三类坝限运', sub: '事务联动防汛抢险工单' },
  { n: '抢险处置', sub: '应急队伍到场消险' },
  { n: '异人复核', sub: '佐证齐全并闭环销号' },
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

function damGradeTag(grade) {
  const meta = DAM_GRADE[grade]
  if (!meta) return <Tag c="gray">--</Tag>
  return <Tag c={meta.tag} dot>{meta.label}</Tag>
}

function incStepIndex(status) {
  if (status === 'closed') return 4
  if (status === 'rescued') return 3
  if (status === 'limiting') return 1
  return 0
}

function safetyColor(st) {
  if (st === 'danger') return '#dc2626'
  if (st === 'attention') return '#d97706'
  return '#059669'
}

function corrLabel(r) {
  const abs = Math.abs(safeNum(r))
  if (abs >= 0.85) return { text: '高度相关', c: 'red' }
  if (abs >= 0.60) return { text: '中度相关', c: 'orange' }
  if (abs >= 0.30) return { text: '弱相关', c: 'blue' }
  return { text: '无显著相关', c: 'gray' }
}

function nowInputStr() {
  const d = new Date()
  const pad = n => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

function buildSensorDistOption(list) {
  if (!Array.isArray(list) || !list.length) return null
  return {
    legend: {
      top: 0,
      left: 'center',
      itemWidth: 12,
      itemHeight: 8,
      textStyle: { color: '#475569', fontSize: 12 },
    },
    tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    grid: { top: 44, left: 48, right: 24, bottom: 36 },
    xAxis: {
      type: 'category',
      data: list.map(x => (SENSOR_TYPE[x.sensorType] || { short: x.sensorType }).short),
      axisLabel: { color: '#475569', fontSize: 12 },
    },
    yAxis: {
      type: 'value',
      name: '测点数(个)',
      minInterval: 1,
      nameTextStyle: { color: '#64748b', fontSize: 11 },
      splitLine: { lineStyle: { color: '#eef2f6' } },
    },
    series: [
      {
        name: '正常受控',
        type: 'bar',
        stack: 'safety',
        barMaxWidth: 36,
        data: list.map(x => safeNum(x.normal)),
        itemStyle: { color: '#10b981' },
      },
      {
        name: '关注异常',
        type: 'bar',
        stack: 'safety',
        barMaxWidth: 36,
        data: list.map(x => safeNum(x.attention)),
        itemStyle: { color: '#f59e0b' },
      },
      {
        name: '险情警戒',
        type: 'bar',
        stack: 'safety',
        barMaxWidth: 36,
        data: list.map(x => safeNum(x.danger)),
        itemStyle: { color: '#ef4444', borderRadius: [4, 4, 0, 0] },
      },
    ],
  }
}

function buildCorrOption(series, pointMeta = null) {
  if (!Array.isArray(series) || !series.length) return null
  const first = series[0] || {}
  const normUp = safeNum(pointMeta ? pointMeta.normalUpper : first.normalUpper)
  const alertUp = safeNum(pointMeta ? pointMeta.alertUpper : first.alertUpper)
  const unit = (pointMeta ? pointMeta.unit : first.unit) || ''
  const maxMeas = Math.max(...series.map(x => safeNum(x.measuredValue)), alertUp > 0 ? alertUp * 1.1 : 10)
  const markLines = []
  if (normUp > 0) {
    markLines.push({
      yAxis: normUp,
      name: '正常上限',
      lineStyle: { color: '#f59e0b', type: 'dashed', width: 1.6 },
      label: { formatter: `关注 ${normUp}`, color: '#b45309', position: 'insideEndTop' },
    })
  }
  if (alertUp > 0) {
    markLines.push({
      yAxis: alertUp,
      name: '险情警戒',
      lineStyle: { color: '#ef4444', type: 'solid', width: 1.8 },
      label: { formatter: `警戒 ${alertUp}`, color: '#b91c1c', position: 'insideEndTop' },
    })
  }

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
    },
    grid: { top: 44, left: 56, right: 56, bottom: 38 },
    xAxis: {
      type: 'category',
      data: series.map(x => String(x.sampleTime || '').slice(5, 16)),
      axisLabel: { color: '#64748b', fontSize: 11 },
    },
    yAxis: [
      {
        type: 'value',
        name: `测值(${unit})`,
        max: Number(maxMeas.toFixed(1)),
        nameTextStyle: { color: '#64748b', fontSize: 11 },
        splitLine: { lineStyle: { color: '#eef2f6' } },
      },
      {
        type: 'value',
        name: '库水位(m)',
        scale: true,
        nameTextStyle: { color: '#64748b', fontSize: 11 },
        splitLine: { show: false },
      },
    ],
    series: [
      {
        name: `监测实测值(${unit})`,
        type: 'line',
        yAxisIndex: 0,
        smooth: true,
        symbolSize: 8,
        data: series.map(x => safeNum(x.measuredValue)),
        lineStyle: { color: '#1677ff', width: 2.5 },
        itemStyle: { color: '#1677ff' },
        markLine: markLines.length ? { symbol: 'none', silent: true, data: markLines } : undefined,
      },
      {
        name: '同期库/外河水位(m)',
        type: 'line',
        yAxisIndex: 1,
        smooth: true,
        symbolSize: 7,
        data: series.map(x => safeNum(x.reservoirLevelM)),
        lineStyle: { color: '#0ea5e9', width: 2, type: 'dashed' },
        itemStyle: { color: '#0ea5e9' },
      },
    ],
  }
}

function printDamReport(point, readings, corr, incidents) {
  if (!point) return
  const w = window.open('', '_blank', 'width=900,height=740')
  if (!w) {
    toast.err('浏览器拦截了打印窗口，请允许弹窗后重试')
    return
  }
  const sMeta = SENSOR_TYPE[point.sensorType] || { label: point.sensorType }
  const gMeta = DAM_GRADE[point.damGrade] || { label: point.damGrade }
  const stText = (SAFETY_ST[point.safetyStatus] || [point.safetyStatus])[0]

  const rdHtml = (readings || []).map(r => {
    const gr = (SAFETY_ST[r.readingGrade] || [r.readingGrade])[0]
    const overTag = r.overFloodLimit ? '（超汛限）' : ''
    return `<tr>
      <td>${escHtml(r.readingCode)}</td>
      <td>${escHtml(r.sampleTime)}</td>
      <td style="text-align:right">${fmtNum(r.reservoirLevelM, 2)} / ${fmtNum(r.floodLimitLevelM, 2)}${escHtml(overTag)}</td>
      <td style="text-align:right"><b>${fmtNum(r.measuredValue, 2)}</b> ${escHtml(point.unit)}</td>
      <td style="text-align:right">${fmtNum(r.deltaPrev, 2)}</td>
      <td style="text-align:right">${point.sensorType === 'piezometer' ? fmtNum(r.upliftCoeff, 4) : '--'}</td>
      <td>${escHtml(gr)}</td>
      <td>${escHtml(r.observerName || '--')}</td>
    </tr>`
  }).join('')

  const incHtml = (incidents || []).length
    ? incidents.map(inc => `<tr>
        <td>${escHtml(inc.incidentCode)}</td>
        <td>${escHtml(INC_TYPE[inc.incidentType] || inc.incidentType)}</td>
        <td>${escHtml((INC_SEV[inc.severity] || [inc.severity])[0])}</td>
        <td>${escHtml(inc.limitRunMeasure || '--')}</td>
        <td>${escHtml(inc.workOrderCode || '--')}</td>
        <td>${escHtml((INC_ST[inc.incidentStatus] || [inc.incidentStatus])[0])}</td>
      </tr>`).join('')
    : '<tr><td colspan="6" style="text-align:center;color:#64748b">当前测点无关联工程险情单</td></tr>'

  const html = `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8">
  <title>大坝工程安全监测评估简报 - ${escHtml(point.pointCode)}</title>
  <style>
    body{font-family:"PingFang SC","Microsoft YaHei",sans-serif;color:#0f172a;padding:28px 34px;line-height:1.55}
    .hdr{text-align:center;border-bottom:3px double #0f766e;padding-bottom:14px;margin-bottom:18px}
    .hdr h1{font-size:22px;margin:0 0 6px;color:#0f766e}
    .hdr .sub{font-size:13px;color:#475569}
    .meta{width:100%;border-collapse:collapse;margin-bottom:16px;font-size:13px}
    .meta th,.meta td{border:1px solid #cbd5e1;padding:8px 10px}
    .meta th{background:#f0fdfa;width:18%;text-align:left;color:#115e59}
    h3{font-size:14px;color:#0f172a;margin:16px 0 8px}
    .tbl{width:100%;border-collapse:collapse;font-size:12px;margin-bottom:14px}
    .tbl th,.tbl td{border:1px solid #cbd5e1;padding:7px 8px}
    .tbl th{background:#f8fafc;color:#334155}
    .sign{display:flex;justify-content:space-between;margin-top:34px;font-size:13px}
    @media print{.noprint{display:none}}
  </style></head><body>
  <div class="hdr">
    <h1>大坝 / 堤防工程安全监测评估简报</h1>
    <div class="sub">依据 SL 725 / SL 601 水利安全监测技术规范 · 测点：${escHtml(point.pointCode)} · 评估日期：${escHtml(today())}</div>
  </div>
  <table class="meta">
    <tr><th>工程名称</th><td>${escHtml(point.damName)}</td><th>大坝安全等级</th><td>${escHtml(gMeta.label)}</td></tr>
    <tr><th>测点桩号断面</th><td>${escHtml(point.sectionStake)}</td><th>监测传感器类型</th><td>${escHtml(sMeta.label)}</td></tr>
    <tr><th>正常 / 警戒上限</th><td>${fmtNum(point.normalUpper, 2)} / ${fmtNum(point.alertUpper, 2)} ${escHtml(point.unit)}</td><th>最新定级状态</th><td><b>${escHtml(stText)}</b>（${fmtNum(point.latestValue, 2)} ${escHtml(point.unit)}）</td></tr>
    <tr><th>库水位相关性 r</th><td>${fmtNum(corr, 4)}（${escHtml(corrLabel(corr).text)}）</td><th>最新观测时间</th><td>${escHtml(point.latestTime || '--')}</td></tr>
  </table>
  <h3>一、历次监测读数与库水位对照序列</h3>
  <table class="tbl">
    <thead><tr><th>读数编号</th><th>观测时间</th><th>库水位/汛限(m)</th><th>实测值</th><th>较上期Δ</th><th>扬压力系数</th><th>定级</th><th>观测人</th></tr></thead>
    <tbody>${rdHtml}</tbody>
  </table>
  <h3>二、关联工程险情与限运处置记录</h3>
  <table class="tbl">
    <thead><tr><th>险情单号</th><th>险情类型</th><th>等级</th><th>限运控险措施</th><th>联动工单号</th><th>状态</th></tr></thead>
    <tbody>${incHtml}</tbody>
  </table>
  <div class="sign">
    <div>监测技术负责人：__________________</div>
    <div>大坝安全管理员：__________________</div>
    <div>防汛审核签批：__________________</div>
  </div>
  <div class="noprint" style="text-align:center;margin-top:20px"><button onclick="window.print()" style="padding:8px 22px;font-size:14px;cursor:pointer">打印评估简报</button></div>
  </body></html>`
  w.document.open()
  w.document.write(html)
  w.document.close()
}

export default function HydroDamMonitorOps() {
  const { can } = useBiz() || { can: () => true }
  const canWrite = can('safety.levee.report') || can('safety.levee.handle') || can('safety.levee.close') || can('safety.hazard.handle') || can('safety.hazard.accept')
  const plants = usePlants()
  const [get, set] = useQS()
  const rawTab = get('tab')
  const tab = VALID_TABS.includes(rawTab) ? rawTab : (get('hazardId') ? 'levee' : 'points')
  const rawFocusId = Number(get('id'))
  const focusId = Number.isFinite(rawFocusId) && rawFocusId > 0 ? rawFocusId : 0
  const focusedRef = useRef('')
  const [act, busy] = useAct()

  // 全局筛选
  const [plantId, setPlantId] = useState('')
  const [ptGradeFilter, setPtGradeFilter] = useState('')
  const [ptSensorFilter, setPtSensorFilter] = useState('')
  const [ptSafetyFilter, setPtSafetyFilter] = useState('')
  const [ptKw, setPtKw] = useState('')
  const [ptPage, setPtPage] = useState(1)

  const [rdSensorFilter, setRdSensorFilter] = useState('')
  const [rdGradeFilter, setRdGradeFilter] = useState('')
  const [rdKw, setRdKw] = useState('')

  const [incStFilter, setIncStFilter] = useState('')
  const [incSevFilter, setIncSevFilter] = useState('')
  const [incTypeFilter, setIncTypeFilter] = useState('')
  const [incKw, setIncKw] = useState('')
  const [incPage, setIncPage] = useState(1)

  // 弹窗与抽屉状态
  const [detailPtId, setDetailPtId] = useState(null)
  const [newPtModal, setNewPtModal] = useState(false)
  const [newPtForm, setNewPtForm] = useState({
    plantId: '',
    pointCode: '',
    damName: '',
    damGrade: 'grade2_watch',
    sectionStake: '',
    sensorType: 'piezometer',
    unit: 'kPa',
    normalUpper: '45',
    alertUpper: '60',
    note: '',
  })

  // 抽屉内录入读数表单
  const [rdForm, setRdForm] = useState({
    sampleTime: nowInputStr(),
    reservoirLevelM: '3.45',
    floodLimitLevelM: '3.80',
    measuredValue: '',
    upliftCoeff: '',
    observerName: '',
    remark: '',
  })

  // 超警戒/超汛限触发险情确认弹窗
  const [triggerPrompt, setTriggerPrompt] = useState(null)

  // 新建险情单弹窗
  const [newIncModal, setNewIncModal] = useState(false)
  const [newIncForm, setNewIncForm] = useState({
    plantId: '',
    pointId: '',
    damName: '',
    pointCode: '',
    incidentType: 'uplift_high',
    severity: 'major',
    limitRunMeasure: '',
    rescueTeam: '',
    commanderName: '',
  })

  // 险情推进弹窗
  const [incAdvModal, setIncAdvModal] = useState(null) // { inc, mode: 'limit'|'rescue'|'close' }
  const [incAdvForm, setIncAdvForm] = useState({
    limitRunMeasure: '',
    commanderName: '',
    rescueTeam: '',
    closeEvidence: '',
    verifierName: '',
  })

  // 加载总览
  const overviewSt = useLoad(() => biz.get('/t50-joint-dam/overview', { plantId }), [plantId])
  const damOv = overviewSt.data?.dam || {}

  // 加载测点矩阵
  const ptsSt = useLoad(
    () => biz.get('/t50-joint-dam/dam-points', {
      plantId,
      damGrade: ptGradeFilter,
      sensorType: ptSensorFilter,
      safetyStatus: ptSafetyFilter,
      kw: ptKw,
      page: ptPage,
      size: 12,
    }),
    [plantId, ptGradeFilter, ptSensorFilter, ptSafetyFilter, ptKw, ptPage]
  )
  const ptRows = ptsSt.data?.list || []
  const ptTotal = ptsSt.data?.total ?? 0

  // 加载历次读数聚合视图（用于 Tab 2 库水位相关性台账）
  const readingsBundleSt = useLoad(async () => {
    const res = await biz.get('/t50-joint-dam/dam-points', { plantId, page: 1, size: 50 })
    const pts = res?.list || []
    const details = await Promise.all(pts.map(p => biz.get(`/t50-joint-dam/dam-points/${p.id}/detail`)))
    const flat = []
    details.forEach(d => {
      const pt = d?.point
      ;(d?.readings || []).forEach(r => {
        flat.push({
          ...r,
          damName: pt?.damName || r.damName || '--',
          damGrade: pt?.damGrade || '',
          sensorType: pt?.sensorType || r.sensorType || '',
          unit: pt?.unit || r.unit || '',
          normalUpper: pt?.normalUpper ?? 0,
          alertUpper: pt?.alertUpper ?? 0,
        })
      })
    })
    return flat.sort((a, b) => String(b.sampleTime).localeCompare(String(a.sampleTime)))
  }, [plantId])

  const filteredReadings = useMemo(() => {
    const all = readingsBundleSt.data || []
    const kw = rdKw.trim().toLowerCase()
    return all.filter(r => {
      if (rdSensorFilter && r.sensorType !== rdSensorFilter) return false
      if (rdGradeFilter && r.readingGrade !== rdGradeFilter) return false
      if (kw) {
        const hay = `${r.readingCode} ${r.pointCode} ${r.damName} ${r.observerName}`.toLowerCase()
        if (!hay.includes(kw)) return false
      }
      return true
    })
  }, [readingsBundleSt.data, rdSensorFilter, rdGradeFilter, rdKw])

  // 加载险情列表
  const incSt = useLoad(
    () => biz.get('/t50-joint-dam/dam-incidents', {
      plantId,
      incidentStatus: incStFilter,
      severity: incSevFilter,
      incidentType: incTypeFilter,
      kw: incKw,
      page: incPage,
      size: 12,
    }),
    [plantId, incStFilter, incSevFilter, incTypeFilter, incKw, incPage]
  )
  const incRows = incSt.data?.list || []
  const incTotal = incSt.data?.total ?? 0

  // 加载测点全景详情抽屉
  const detailSt = useLoad(
    () => (detailPtId ? biz.get(`/t50-joint-dam/dam-points/${detailPtId}/detail`) : Promise.resolve(null)),
    [detailPtId]
  )
  const detailPt = detailSt.data?.point || null
  const detailReadings = detailSt.data?.readings || []
  const detailCorr = detailSt.data?.correlation ?? 0
  const detailIncidents = detailSt.data?.incidents || []

  useEffect(() => {
    if (focusId <= 0) return
    const key = `${tab}:${focusId}`
    if (focusedRef.current === key) return
    if (tab === 'points') {
      focusedRef.current = key
      setDetailPtId(focusId)
    } else if (tab === 'incidents') {
      const hit = incRows.find(r => Number(r.id) === focusId)
      if (hit && hit.pointId) {
        focusedRef.current = key
        setDetailPtId(hit.pointId)
      }
    }
  }, [tab, focusId, incRows])

  const sensorDistOption = useMemo(() => buildSensorDistOption(damOv.sensorDist || []), [damOv.sensorDist])
  const ovCorrOption = useMemo(() => buildCorrOption(damOv.corrSeries || [], null), [damOv.corrSeries])
  const detailCorrOption = useMemo(
    () => buildCorrOption(detailReadings, detailPt),
    [detailReadings, detailPt]
  )

  const refreshAll = () => {
    overviewSt.reload()
    ptsSt.reload()
    readingsBundleSt.reload()
    incSt.reload()
    if (detailPtId) detailSt.reload()
  }

  // 新建监测测点提交
  const submitNewPoint = async () => {
    const nUp = Number(newPtForm.normalUpper)
    const aUp = Number(newPtForm.alertUpper)
    if (!newPtForm.damName.trim()) {
      toast.err('请填写水库大坝或骨干堤防名称')
      return
    }
    if (!Number.isFinite(nUp) || nUp <= 0 || !Number.isFinite(aUp) || aUp <= nUp) {
      toast.err('险情警戒上限必须严格大于正常特征值上限，且均大于 0')
      return
    }
    const payload = {
      plantId: safeNum(newPtForm.plantId || plantId, 0),
      pointCode: newPtForm.pointCode.trim(),
      damName: newPtForm.damName.trim(),
      damGrade: newPtForm.damGrade,
      sectionStake: newPtForm.sectionStake.trim(),
      sensorType: newPtForm.sensorType,
      unit: newPtForm.unit.trim() || (SENSOR_TYPE[newPtForm.sensorType]?.unit || ''),
      normalUpper: nUp,
      alertUpper: aUp,
      note: newPtForm.note.trim(),
    }
    const r = await act(() => biz.post('/t50-joint-dam/dam-points', payload), '监测测点建档成功')
    if (r) {
      setNewPtModal(false)
      setNewPtForm({
        plantId: '', pointCode: '', damName: '', damGrade: 'grade2_watch',
        sectionStake: '', sensorType: 'piezometer', unit: 'kPa',
        normalUpper: '45', alertUpper: '60', note: '',
      })
      refreshAll()
    }
  }

  // 抽屉内录入最新监测读数
  const submitReading = async () => {
    if (!detailPt) return
    if (rdForm.measuredValue.trim() === '' || Number.isNaN(Number(rdForm.measuredValue))) {
      toast.err('请填写有效的实测读数数值')
      return
    }
    const payload = {
      sampleTime: rdForm.sampleTime.trim() || nowInputStr(),
      reservoirLevelM: safeNum(rdForm.reservoirLevelM, 0),
      floodLimitLevelM: safeNum(rdForm.floodLimitLevelM, 0),
      measuredValue: Number(rdForm.measuredValue),
      observerName: rdForm.observerName.trim(),
      remark: rdForm.remark.trim(),
    }
    if (rdForm.upliftCoeff.trim() !== '' && !Number.isNaN(Number(rdForm.upliftCoeff))) {
      payload.upliftCoeff = Number(rdForm.upliftCoeff)
    }
    const r = await act(
      () => biz.post(`/t50-joint-dam/dam-points/${detailPt.id}/reading`, payload),
      '监测读数已录入并完成 SL 725 自动定级'
    )
    if (r) {
      setRdForm(prev => ({ ...prev, measuredValue: '', upliftCoeff: '', remark: '', sampleTime: nowInputStr() }))
      refreshAll()
      if (r.triggerIncident) {
        setTriggerPrompt({
          point: r.point || detailPt,
          reading: r.reading,
          reasons: r.triggerReasons || ['实测读数或库水位超过安全阈值'],
        })
      }
    }
  }

  // 从超限告警一键跳转立案工程险情单
  const openIncidentFromTrigger = () => {
    if (!triggerPrompt) return
    const pt = triggerPrompt.point
    const rd = triggerPrompt.reading
    const autoType = rd?.overFloodLimit ? 'flood_limit_exceed'
      : pt.sensorType === 'piezometer' ? 'uplift_high'
        : pt.sensorType === 'seepage' ? 'seepage_muddy'
          : 'crest_settle'
    setNewIncForm({
      plantId: String(pt.plantId || ''),
      pointId: String(pt.id || ''),
      damName: pt.damName || '',
      pointCode: pt.pointCode || '',
      incidentType: autoType,
      severity: rd?.readingGrade === 'danger' ? 'critical' : 'major',
      limitRunMeasure: pt.damGrade === 'grade3_limit'
        ? `严格按三类病险坝低水位限运方案执行，立即压降水位并加密巡测`
        : `加密观测频次至每 2 小时 1 次，做好背水坡压重与防汛预案准备`,
      rescueTeam: '',
      commanderName: '',
    })
    setTriggerPrompt(null)
    setNewIncModal(true)
  }

  // 提交新建险情单
  const submitNewIncident = async () => {
    if (!newIncForm.damName.trim()) {
      toast.err('请填写出险大坝或堤防名称')
      return
    }
    const payload = {
      plantId: safeNum(newIncForm.plantId || plantId, 0),
      pointId: safeNum(newIncForm.pointId, 0),
      damName: newIncForm.damName.trim(),
      pointCode: newIncForm.pointCode.trim(),
      incidentType: newIncForm.incidentType,
      severity: newIncForm.severity,
      limitRunMeasure: newIncForm.limitRunMeasure.trim(),
      rescueTeam: newIncForm.rescueTeam.trim(),
      commanderName: newIncForm.commanderName.trim(),
    }
    const r = await act(() => biz.post('/t50-joint-dam/dam-incidents', payload), '工程险情单已立案，请立即下达限运与抢险工单')
    if (r) {
      setNewIncModal(false)
      refreshAll()
      set({ tab: 'incidents' })
    }
  }

  // 打开险情流转推进弹窗
  const openIncAdvance = (inc, mode) => {
    setIncAdvForm({
      limitRunMeasure: inc.limitRunMeasure || '',
      commanderName: inc.commanderName || '',
      rescueTeam: inc.rescueTeam || '',
      closeEvidence: inc.closeEvidence || '',
      verifierName: '',
    })
    setIncAdvModal({ inc, mode })
  }

  // 提交险情推进
  const submitIncAdvance = async () => {
    if (!incAdvModal) return
    const { inc, mode } = incAdvModal
    const body = { action: mode }
    if (mode === 'limit') {
      if (!incAdvForm.limitRunMeasure.trim()) {
        toast.err('下达限运指令必须填写控制水位或泄洪压降措施')
        return
      }
      body.limitRunMeasure = incAdvForm.limitRunMeasure.trim()
      body.commanderName = incAdvForm.commanderName.trim()
    } else if (mode === 'rescue') {
      if (!incAdvForm.rescueTeam.trim()) {
        toast.err('请填写到场抢险队伍名称')
        return
      }
      body.rescueTeam = incAdvForm.rescueTeam.trim()
    } else if (mode === 'close') {
      if (!incAdvForm.closeEvidence.trim()) {
        toast.err('销号必须填写复测消险佐证材料与结论')
        return
      }
      if (!incAdvForm.verifierName.trim()) {
        toast.err('请填写复核销号人姓名')
        return
      }
      if (inc.commanderName && incAdvForm.verifierName.trim() === inc.commanderName.trim()) {
        toast.err('险情销号必须异人复核，复核人不得与抢险指挥人相同')
        return
      }
      body.closeEvidence = incAdvForm.closeEvidence.trim()
      body.verifierName = incAdvForm.verifierName.trim()
    }
    const okMsg = mode === 'limit'
      ? '三类坝/险情限运令已下达，并已事务联动生成防汛抢险工单'
      : mode === 'rescue'
        ? '已登记抢险队伍处置到位'
        : '险情已完成异人复核闭环销号，联动工单已置为完成'
    const r = await act(() => biz.post(`/t50-joint-dam/dam-incidents/${inc.id}/advance`, body), okMsg)
    if (r) {
      setIncAdvModal(null)
      refreshAll()
    }
  }

  // 导出监测测点 CSV
  const handleExportPoints = () => {
    if (!ptRows.length) {
      toast.err('当前无测点数据可导出')
      return
    }
    exportCsv(
      `大坝堤防安全监测测点矩阵_${today()}.csv`,
      ['测点编号', '所属厂站', '工程名称', '安全等级', '断面桩号', '传感器类型', '单位', '正常上限', '警戒上限', '最新测值', '最新时间', '定级状态'],
      ptRows.map(p => [
        p.pointCode, p.plantName, p.damName, (DAM_GRADE[p.damGrade]?.label || p.damGrade),
        p.sectionStake, (SENSOR_TYPE[p.sensorType]?.label || p.sensorType), p.unit,
        p.normalUpper, p.alertUpper, p.latestValue, p.latestTime, (SAFETY_ST[p.safetyStatus] || [p.safetyStatus])[0],
      ])
    )
  }

  // 导出读数 CSV
  const handleExportReadings = () => {
    if (!filteredReadings.length) {
      toast.err('当前无读数可导出')
      return
    }
    exportCsv(
      `大坝安全监测历次读数_${today()}.csv`,
      ['读数编号', '测点编号', '工程名称', '传感器类型', '观测时间', '库水位(m)', '汛限水位(m)', '超汛限', '实测值', '单位', '较上期Δ', '扬压力折减系数', '定级', '观测人'],
      filteredReadings.map(r => [
        r.readingCode, r.pointCode, r.damName, (SENSOR_TYPE[r.sensorType]?.short || r.sensorType),
        r.sampleTime, r.reservoirLevelM, r.floodLimitLevelM, r.overFloodLimit ? '是' : '否',
        r.measuredValue, r.unit, r.deltaPrev, r.upliftCoeff, (SAFETY_ST[r.readingGrade] || [r.readingGrade])[0], r.observerName,
      ])
    )
  }

  const pointColumns = [
    {
      k: 'pointCode', t: '测点编号', w: 138,
      r: r => <div>
        <div style={{ fontWeight: 600, color: '#0f172a' }}>{r.pointCode}</div>
        <div className="biz-muted" style={{ fontSize: 12 }}>{r.plantName || '--'}</div>
      </div>,
    },
    {
      k: 'damName', t: '大坝/堤防与断面', w: 230,
      r: r => <div>
        <div style={{ fontWeight: 500 }}>{r.damName}</div>
        <div className="biz-muted" style={{ fontSize: 12 }}>{r.sectionStake || '--'}</div>
      </div>,
    },
    { k: 'damGrade', t: '安全等级', w: 138, r: r => damGradeTag(r.damGrade) },
    {
      k: 'sensorType', t: '监测要素', w: 132,
      r: r => <Tag c="blue" icon={SENSOR_TYPE[r.sensorType]?.icon || 'gauge'}>
        {SENSOR_TYPE[r.sensorType]?.short || r.sensorType}
      </Tag>,
    },
    {
      k: 'threshold', t: '正常 / 警戒上限', w: 136, num: true,
      r: r => <span className="biz-muted">{fmtNum(r.normalUpper, 1)} / <b style={{ color: '#b91c1c' }}>{fmtNum(r.alertUpper, 1)}</b> {r.unit}</span>,
    },
    {
      k: 'latestValue', t: '最新实测值', w: 118, num: true,
      r: r => <span style={{ fontWeight: 700, color: safetyColor(r.safetyStatus) }}>
        {r.latestTime ? `${fmtNum(r.latestValue, 2)} ${r.unit}` : '--'}
      </span>,
    },
    { k: 'latestTime', t: '最新观测时间', w: 136, r: r => r.latestTime || <span className="biz-muted">待采集</span> },
    { k: 'safetyStatus', t: '定级状态', w: 106, align: 'center', r: r => stTag(SAFETY_ST, r.safetyStatus) },
    {
      k: 'op', t: '操作', w: 128, fixed: 'right',
      r: r => <Btn sm kind="soft" icon="eye" onClick={e => { e.stopPropagation(); setDetailPtId(r.id) }}>全景/录数</Btn>,
    },
  ]

  const readingColumns = [
    { k: 'readingCode', t: '读数编号', w: 165 },
    {
      k: 'pointCode', t: '测点 / 工程', w: 200,
      r: r => <div>
        <div style={{ fontWeight: 600 }}>{r.pointCode}</div>
        <div className="biz-muted" style={{ fontSize: 12 }}>{r.damName}</div>
      </div>,
    },
    { k: 'sensorType', t: '要素', w: 108, r: r => SENSOR_TYPE[r.sensorType]?.short || r.sensorType },
    { k: 'sampleTime', t: '观测时间', w: 140 },
    {
      k: 'reservoirLevelM', t: '库水位 / 汛限(m)', w: 148, num: true,
      r: r => <div>
        <span style={{ fontWeight: r.overFloodLimit ? 700 : 400, color: r.overFloodLimit ? '#dc2626' : '#0f172a' }}>
          {fmtNum(r.reservoirLevelM, 2)}
        </span>
        <span className="biz-muted"> / {fmtNum(r.floodLimitLevelM, 2)}</span>
        {r.overFloodLimit && <div style={{ fontSize: 11, color: '#dc2626', fontWeight: 600 }}>超汛限水位</div>}
      </div>,
    },
    {
      k: 'measuredValue', t: '实测值', w: 110, num: true,
      r: r => <span style={{ fontWeight: 700, color: safetyColor(r.readingGrade) }}>{fmtNum(r.measuredValue, 2)} {r.unit}</span>,
    },
    {
      k: 'deltaPrev', t: '较上期Δ', w: 92, num: true,
      r: r => <span style={{ color: safeNum(r.deltaPrev) > 0 ? '#d97706' : '#059669' }}>
        {safeNum(r.deltaPrev) > 0 ? '+' : ''}{fmtNum(r.deltaPrev, 2)}
      </span>,
    },
    {
      k: 'upliftCoeff', t: '扬压力系数', w: 96, num: true,
      r: r => r.sensorType === 'piezometer' ? fmtNum(r.upliftCoeff, 4) : <span className="biz-muted">--</span>,
    },
    { k: 'readingGrade', t: '定级', w: 102, align: 'center', r: r => stTag(SAFETY_ST, r.readingGrade) },
    { k: 'observerName', t: '观测人', w: 88 },
    {
      k: 'op', t: '钻取', w: 84, fixed: 'right',
      r: r => <Btn sm kind="soft" icon="eye" onClick={() => setDetailPtId(r.pointId)}>曲线</Btn>,
    },
  ]

  const incidentColumns = [
    {
      k: 'incidentCode', t: '险情单号 / 测点', w: 165,
      r: r => <div>
        <div style={{ fontWeight: 600 }}>{r.incidentCode}</div>
        <div className="biz-muted" style={{ fontSize: 12 }}>{r.pointCode || '--'} · {r.plantName || '--'}</div>
      </div>,
    },
    {
      k: 'damName', t: '出险工程 / 类型', w: 195,
      r: r => <div>
        <div style={{ fontWeight: 500 }}>{r.damName}</div>
        <div className="biz-muted" style={{ fontSize: 12 }}>{INC_TYPE[r.incidentType] || r.incidentType}</div>
      </div>,
    },
    { k: 'severity', t: '险情等级', w: 102, align: 'center', r: r => stTag(INC_SEV, r.severity) },
    {
      k: 'limitRunMeasure', t: '三类坝限运 / 压降措施', w: 260,
      r: r => <div style={{ fontSize: 12 }}>{r.limitRunMeasure || <span className="biz-muted">待下达限运控制指令</span>}</div>,
    },
    {
      k: 'workOrderCode', t: '联动防汛工单', w: 158,
      r: r => r.workOrderCode ? <Tag c="blue" icon="clipboard">{r.workOrderCode}</Tag> : <span className="biz-muted">未联动</span>,
    },
    {
      k: 'people', t: '指挥 / 队伍 / 复核', w: 170,
      r: r => <div style={{ fontSize: 12 }}>
        <div>指挥：<b>{r.commanderName || '--'}</b></div>
        <div className="biz-muted">队伍：{r.rescueTeam || '--'}</div>
        {r.verifierName && <div style={{ color: '#059669' }}>复核：{r.verifierName}</div>}
      </div>,
    },
    { k: 'incidentStatus', t: '状态', w: 124, align: 'center', r: r => stTag(INC_ST, r.incidentStatus) },
    {
      k: 'op', t: '联控推进', w: 132, fixed: 'right',
      r: r => canWrite ? (
        r.incidentStatus === 'reported' ? <Btn sm kind="pri" icon="shield" onClick={() => openIncAdvance(r, 'limit')}>下达限运令</Btn>
          : r.incidentStatus === 'limiting' ? <Btn sm kind="ok" icon="users" onClick={() => openIncAdvance(r, 'rescue')}>抢险到位</Btn>
            : r.incidentStatus === 'rescued' ? <Btn sm kind="soft" icon="checkSq" onClick={() => openIncAdvance(r, 'close')}>复核销号</Btn>
              : <Tag c="green">已闭环</Tag>
      ) : <span className="biz-muted">只读</span>,
    },
  ]

  return <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
    {/* 顶部 6 项核心 KPI */}
    <div className="biz-stats" style={{ gridTemplateColumns: 'repeat(6, minmax(0, 1fr))' }}>
      <Stat k="监测测点总数" v={damOv.pointCount ?? 0} unit="个" icon="pin" tone="blue"
        sub={`正常 ${damOv.normalCount ?? 0} · 关注 ${damOv.attentionCount ?? 0}`} />
      <Stat k="测点正常受控率" v={fmtNum(damOv.normalRatePct, 1)} unit="%" icon="shield" tone="green"
        color="#059669" sub="对齐 SL 725 / SL 601" />
      <Stat k="险情警戒测点" v={damOv.dangerCount ?? 0} unit="个" icon="alert" tone={(damOv.dangerCount ?? 0) > 0 ? 'red' : 'green'}
        color={(damOv.dangerCount ?? 0) > 0 ? '#dc2626' : '#059669'} sub="超警戒上限触发联控" />
      <Stat k="三类坝限运测点" v={damOv.grade3LimitCount ?? 0} unit="个" icon="flag" tone="orange"
        color="#d97706" sub="执行低水位限制运行" />
      <Stat k="超汛限观测读数" v={damOv.overFloodLimitCnt ?? 0} unit="次" icon="wave" tone={(damOv.overFloodLimitCnt ?? 0) > 0 ? 'red' : 'aqua'}
        color={(damOv.overFloodLimitCnt ?? 0) > 0 ? '#dc2626' : '#0891b2'} sub={`累计观测 ${damOv.readingCount ?? 0} 次`} />
      <Stat k="在办工程险情单" v={damOv.activeIncidentCnt ?? 0} unit="笔" icon="dispatch" tone={(damOv.activeIncidentCnt ?? 0) > 0 ? 'purple' : 'green'}
        sub={`其中重大 ${damOv.criticalIncCnt ?? 0} 笔`} />
    </div>

    {/* 双 ECharts 图表：传感器安全状态分布 + 代表性大坝测值-库水位相关性 */}
    <div style={{ display: 'grid', gridTemplateColumns: 'minmax(0, 1fr) minmax(0, 1.35fr)', gap: 14 }}>
      <Card
        icon="chart"
        title="各类监测测点安全定级分布"
        sub="渗压/扬压力 · 表面位移 · 坝基渗流量 · 伸缩缝开合度"
      >
        <BizChart option={sensorDistOption} height={280} />
      </Card>
      <Card
        icon="activity"
        title="代表性大坝监测值与库水位相关性趋势"
        sub="红黄特征值警戒线联动分析（点击任意测点可查看专属曲线）"
      >
        <BizChart option={ovCorrOption} height={280} />
      </Card>
    </div>

    {/* 3 Tab 切换 */}
    <Tabs
      value={tab}
      onChange={t => set({ tab: t })}
      items={[
        { k: 'points', n: '大坝/堤防安全监测测点矩阵', c: ptTotal, icon: 'pin' },
        { k: 'readings', n: '历次监测读数与库水位相关性', c: damOv.readingCount || null, icon: 'activity' },
        { k: 'incidents', n: '险情应急与三类坝限运联控', c: damOv.activeIncidentCnt || null, icon: 'shield' },
        { k: 'levee', n: '堤防险情台账', icon: 'alert' },
      ]}
    />

    {focusId > 0 && tab !== 'levee' && (
      <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', padding: '8px 14px' }}>
        <span><BizIcon n="pin" s={14} style={{ verticalAlign: -2, marginRight: 6 }} />正在定位待办单据 <b>#{focusId}</b></span>
        <Btn sm kind="soft" icon="x" onClick={() => set({ id: '' })}>清除定位</Btn>
      </div>
    )}

    {tab === 'points' && (
      <Card flush>
        <FilterBar
          right={<>
            <Btn icon="refresh" onClick={refreshAll}>刷新</Btn>
            <Btn icon="file" onClick={handleExportPoints}>导出 CSV</Btn>
            {canWrite && <Btn kind="pri" icon="plus" onClick={() => setNewPtModal(true)}>新建测点</Btn>}
          </>}
        >
          <PlantSelect bizType="hydro" value={plantId} onChange={v => { setPlantId(v); setPtPage(1) }} plants={plants} />
          <Select value={ptGradeFilter} onChange={v => { setPtGradeFilter(v); setPtPage(1) }} all="全部坝型等级"
            options={Object.entries(DAM_GRADE).map(([v, m]) => ({ v, n: m.label }))} />
          <Select value={ptSensorFilter} onChange={v => { setPtSensorFilter(v); setPtPage(1) }} all="全部传感器类型"
            options={Object.entries(SENSOR_TYPE).map(([v, m]) => ({ v, n: m.short }))} />
          <Select value={ptSafetyFilter} onChange={v => { setPtSafetyFilter(v); setPtPage(1) }} all="全部安全定级"
            options={Object.entries(SAFETY_ST).map(([v, [n]]) => ({ v, n }))} />
          <Search value={ptKw} onChange={v => { setPtKw(v); setPtPage(1) }} placeholder="测点号/工程名/断面桩号" />
        </FilterBar>
        <Table
          columns={pointColumns}
          rows={ptRows}
          selected={focusId > 0 ? focusId : detailPtId}
          loading={ptsSt.loading}
          onRow={r => setDetailPtId(r.id)}
          empty="暂无符合条件的大坝安全监测测点"
        />
        <div style={{ padding: '10px 14px' }}>
          <Pager page={ptPage} size={12} total={ptTotal} onChange={setPtPage} />
        </div>
      </Card>
    )}

    {tab === 'readings' && (
      <Card flush>
        <FilterBar
          right={<>
            <Btn icon="refresh" onClick={refreshAll}>刷新</Btn>
            <Btn icon="file" onClick={handleExportReadings}>导出 CSV</Btn>
          </>}
        >
          <PlantSelect bizType="hydro" value={plantId} onChange={setPlantId} plants={plants} />
          <Select value={rdSensorFilter} onChange={setRdSensorFilter} all="全部监测要素"
            options={Object.entries(SENSOR_TYPE).map(([v, m]) => ({ v, n: m.short }))} />
          <Select value={rdGradeFilter} onChange={setRdGradeFilter} all="全部读数定级"
            options={Object.entries(SAFETY_ST).map(([v, [n]]) => ({ v, n }))} />
          <Search value={rdKw} onChange={setRdKw} placeholder="读数号/测点号/工程名/观测人" />
        </FilterBar>
        <Table
          columns={readingColumns}
          rows={filteredReadings}
          loading={readingsBundleSt.loading}
          empty="暂无匹配的监测读数记录"
        />
      </Card>
    )}

    {tab === 'incidents' && (
      <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
        <Card title="险情应急与三类坝限运联控" sub="统一承接水库大坝与骨干堤防险情限运抢险闭环" icon="shield">
          <Steps items={INC_STEPS} cur={1} />
          <div className="biz-muted" style={{ fontSize: 12, marginTop: 8, textAlign: 'center' }}>
            硬门禁提示：「三类坝限运」阶段在数据库事务内自动生成防汛抢险工单；「异人复核销号」须填写复测佐证且复核人不得与抢险指挥人相同。
          </div>
        </Card>
        <Card flush>
          <FilterBar
            right={<>
              <Btn icon="refresh" onClick={refreshAll}>刷新</Btn>
              {canWrite && <Btn kind="pri" icon="plus" onClick={() => setNewIncModal(true)}>立案工程险情</Btn>}
            </>}
          >
            <PlantSelect bizType="hydro" value={plantId} onChange={v => { setPlantId(v); setIncPage(1) }} plants={plants} />
            <Select value={incStFilter} onChange={v => { setIncStFilter(v); setIncPage(1) }} all="全部处置状态"
              options={Object.entries(INC_ST).map(([v, [n]]) => ({ v, n }))} />
            <Select value={incSevFilter} onChange={v => { setIncSevFilter(v); setIncPage(1) }} all="全部严重等级"
              options={Object.entries(INC_SEV).map(([v, [n]]) => ({ v, n }))} />
            <Select value={incTypeFilter} onChange={v => { setIncTypeFilter(v); setIncPage(1) }} all="全部险情类型"
              options={Object.entries(INC_TYPE).map(([v, n]) => ({ v, n }))} />
            <Search value={incKw} onChange={v => { setIncKw(v); setIncPage(1) }} placeholder="险情单号/大坝/工单号" />
          </FilterBar>
          <Table
            columns={incidentColumns}
            rows={incRows}
            selected={focusId > 0 ? focusId : null}
            loading={incSt.loading}
            empty="暂无符合条件的大坝工程险情单"
          />
          <div style={{ padding: '10px 14px' }}>
            <Pager page={incPage} size={12} total={incTotal} onChange={setIncPage} />
          </div>
        </Card>
      </div>
    )}

    {tab === 'levee' && (
      <Suspense fallback={<Loading />}><SafetyGroup sub="levee" /></Suspense>
    )}

    {/* 测点监测全景 Drawer (width=820) */}
    {detailPtId && (
      <Drawer
        width={820}
        title={detailPt ? `大坝安全监测全景 · ${detailPt.pointCode}` : '加载测点全景…'}
        sub={detailPt ? `${detailPt.damName} · ${detailPt.sectionStake || ''}` : ''}
        onClose={() => setDetailPtId(null)}
        ext={detailPt && (
          <Btn sm icon="file" onClick={() => printDamReport(detailPt, detailReadings, detailCorr, detailIncidents)}>
            打印评估简报
          </Btn>
        )}
      >
        {detailPt ? (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 10 }}>
              <div style={{ background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: 8, padding: 10 }}>
                <div className="biz-muted" style={{ fontSize: 12 }}>最新测值 / 状态</div>
                <div style={{ fontSize: 17, fontWeight: 700, color: safetyColor(detailPt.safetyStatus), marginTop: 2 }}>
                  {detailPt.latestTime ? `${fmtNum(detailPt.latestValue, 2)} ${detailPt.unit}` : '--'}
                </div>
                <div style={{ marginTop: 4 }}>{stTag(SAFETY_ST, detailPt.safetyStatus)}</div>
              </div>
              <div style={{ background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: 8, padding: 10 }}>
                <div className="biz-muted" style={{ fontSize: 12 }}>SL 725 特征值上限</div>
                <div style={{ fontSize: 14, fontWeight: 600, marginTop: 4 }}>关注：{fmtNum(detailPt.normalUpper, 1)} {detailPt.unit}</div>
                <div style={{ fontSize: 14, fontWeight: 600, color: '#dc2626' }}>警戒：{fmtNum(detailPt.alertUpper, 1)} {detailPt.unit}</div>
              </div>
              <div style={{ background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: 8, padding: 10 }}>
                <div className="biz-muted" style={{ fontSize: 12 }}>与库水位相关性 r</div>
                <div style={{ fontSize: 18, fontWeight: 700, marginTop: 2 }}>{fmtNum(detailCorr, 4)}</div>
                <div style={{ marginTop: 2 }}><Tag c={corrLabel(detailCorr).c}>{corrLabel(detailCorr).text}</Tag></div>
              </div>
              <div style={{ background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: 8, padding: 10 }}>
                <div className="biz-muted" style={{ fontSize: 12 }}>大坝安全类别</div>
                <div style={{ marginTop: 6 }}>{damGradeTag(detailPt.damGrade)}</div>
                <div className="biz-muted" style={{ fontSize: 12, marginTop: 4 }}>{SENSOR_TYPE[detailPt.sensorType]?.short || detailPt.sensorType}</div>
              </div>
            </div>

            {/* 特征值红黄警戒线折线图 */}
            <Card icon="activity" title="SL 725 特征值红黄警戒线与库水位关联曲线" sub="虚线黄线=正常上限 · 实线红线=险情警戒上限">
              <BizChart option={detailCorrOption} height={260} />
            </Card>

            {/* 抽屉内直接录入最新监测读数 */}
            {canWrite && (
              <Card icon="plus" title="录入最新监测读数" sub="服务端自动计算 Δ 变化率、扬压力折减系数与安全定级，超限将即时提示立案险情">
                <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 10 }}>
                  <Field label="观测时间">
                    <Input value={rdForm.sampleTime} onChange={v => setRdForm(x => ({ ...x, sampleTime: v }))} placeholder="YYYY-MM-DD HH:mm" />
                  </Field>
                  <Field label={`实测值 (${detailPt.unit})`} req>
                    <Input type="number" step="0.01" value={rdForm.measuredValue}
                      onChange={v => setRdForm(x => ({ ...x, measuredValue: v }))} placeholder={`正常≤${detailPt.normalUpper}`} />
                  </Field>
                  <Field label="同期库/外河水位 (m)" req>
                    <Input type="number" step="0.01" value={rdForm.reservoirLevelM}
                      onChange={v => setRdForm(x => ({ ...x, reservoirLevelM: v }))} />
                  </Field>
                  <Field label="汛限水位 (m)">
                    <Input type="number" step="0.01" value={rdForm.floodLimitLevelM}
                      onChange={v => setRdForm(x => ({ ...x, floodLimitLevelM: v }))} />
                  </Field>
                  <Field label={detailPt.sensorType === 'piezometer' ? '扬压力折减系数（可选）' : '观测人姓名（可选）'}>
                    {detailPt.sensorType === 'piezometer'
                      ? <Input type="number" step="0.001" value={rdForm.upliftCoeff}
                          onChange={v => setRdForm(x => ({ ...x, upliftCoeff: v }))} placeholder="留空自动精算" />
                      : <Input value={rdForm.observerName}
                          onChange={v => setRdForm(x => ({ ...x, observerName: v }))} placeholder="默认当前登录账号" />}
                  </Field>
                  <Field label="备注说明">
                    <Input value={rdForm.remark} onChange={v => setRdForm(x => ({ ...x, remark: v }))} placeholder="天气/渗水清浊等" />
                  </Field>
                </div>
                <div style={{ display: 'flex', justifyContent: 'flex-end', marginTop: 10 }}>
                  <Btn kind="pri" icon="check" loading={busy} onClick={submitReading}>提交读数并自动定级</Btn>
                </div>
              </Card>
            )}

            {/* 历史读数子表 */}
            <Card icon="list" title={`历史监测读数序列（共 ${detailReadings.length} 条）`} flush>
              <Table
                maxH={240}
                rows={detailReadings}
                columns={[
                  { k: 'sampleTime', t: '观测时间', w: 140 },
                  {
                    k: 'measuredValue', t: `实测(${detailPt.unit})`, w: 96, num: true,
                    r: r => <b style={{ color: safetyColor(r.readingGrade) }}>{fmtNum(r.measuredValue, 2)}</b>,
                  },
                  { k: 'reservoirLevelM', t: '库水位(m)', w: 86, num: true, r: r => fmtNum(r.reservoirLevelM, 2) },
                  { k: 'floodLimitLevelM', t: '汛限(m)', w: 80, num: true, r: r => fmtNum(r.floodLimitLevelM, 2) },
                  { k: 'deltaPrev', t: '较上期Δ', w: 82, num: true, r: r => fmtNum(r.deltaPrev, 2) },
                  {
                    k: 'upliftCoeff', t: '扬压力系数', w: 88, num: true,
                    r: r => detailPt.sensorType === 'piezometer' ? fmtNum(r.upliftCoeff, 4) : '--',
                  },
                  { k: 'readingGrade', t: '定级', w: 96, align: 'center', r: r => stTag(SAFETY_ST, r.readingGrade) },
                  { k: 'observerName', t: '观测人', w: 76 },
                ]}
              />
            </Card>

            {/* 关联险情单 */}
            {detailIncidents.length > 0 && (
              <Card icon="alert" title="该测点关联工程险情单" flush>
                <Table
                  rows={detailIncidents}
                  columns={[
                    { k: 'incidentCode', t: '险情单号', w: 145 },
                    { k: 'incidentType', t: '类型', w: 112, r: r => INC_TYPE[r.incidentType] || r.incidentType },
                    { k: 'severity', t: '等级', w: 92, align: 'center', r: r => stTag(INC_SEV, r.severity) },
                    { k: 'workOrderCode', t: '联动工单', w: 145 },
                    { k: 'incidentStatus', t: '状态', w: 112, align: 'center', r: r => stTag(INC_ST, r.incidentStatus) },
                  ]}
                />
              </Card>
            )}

            <AttachPanel bizType="dam_point" bizId={detailPt.id} plantId={detailPt.plantId} canEdit={canWrite} title="佐证附件与影像留档" />
          </div>
        ) : <div className="biz-muted" style={{ padding: 24 }}>正在加载测点监测全景…</div>}
      </Drawer>
    )}

    {/* 超限/超汛限即时触发险情立案弹窗 */}
    {triggerPrompt && (
      <Modal
        width={500}
        title="触发大坝工程安全警戒告警"
        onClose={() => setTriggerPrompt(null)}
        footer={<>
          <Btn onClick={() => setTriggerPrompt(null)}>暂不立案</Btn>
          <Btn kind="danger" icon="shield" onClick={openIncidentFromTrigger}>一键生成工程险情单</Btn>
        </>}
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
          <div style={{ background: '#fef2f2', border: '1px solid #fecaca', borderRadius: 8, padding: 12, color: '#991b1b', fontSize: 13 }}>
            <div style={{ fontWeight: 700, marginBottom: 6 }}>
              测点 {triggerPrompt.point.pointCode}（{triggerPrompt.point.damName}）触发险情联控条件：
            </div>
            {(triggerPrompt.reasons || []).map((msg, idx) => <div key={idx}>• {msg}</div>)}
          </div>
          <div className="biz-muted" style={{ fontSize: 13 }}>
            建议立即生成工程险情处置单，下达限运控制水位指令并事务联动派发防汛抢险工单。
          </div>
        </div>
      </Modal>
    )}

    {/* 新建监测测点弹窗 */}
    {newPtModal && (
      <Modal
        width={600}
        title="新建大坝/堤防安全监测测点"
        onClose={() => setNewPtModal(false)}
        footer={<>
          <Btn onClick={() => setNewPtModal(false)}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submitNewPoint}>保存测点档案</Btn>
        </>}
      >
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(2, minmax(0, 1fr))', gap: 12 }}>
          <Field label="所属厂站">
            <PlantSelect bizType="hydro" value={newPtForm.plantId || plantId} onChange={v => setNewPtForm(x => ({ ...x, plantId: v }))} all="默认授权厂站" plants={plants} />
          </Field>
          <Field label="测点编号（留空自动生成）">
            <Input value={newPtForm.pointCode} onChange={v => setNewPtForm(x => ({ ...x, pointCode: v }))} placeholder="如 DAM-PZ-13" />
          </Field>
          <Field label="水库大坝/堤防名称" req>
            <Input value={newPtForm.damName} onChange={v => setNewPtForm(x => ({ ...x, damName: v }))} placeholder="如 太湖大堤吴中段" />
          </Field>
          <Field label="桩号与断面位置">
            <Input value={newPtForm.sectionStake} onChange={v => setNewPtForm(x => ({ ...x, sectionStake: v }))} placeholder="如 K1+260 下游坡脚" />
          </Field>
          <Field label="大坝安全等级" req>
            <Select value={newPtForm.damGrade} onChange={v => setNewPtForm(x => ({ ...x, damGrade: v }))}
              options={Object.entries(DAM_GRADE).map(([v, m]) => ({ v, n: m.label }))} />
          </Field>
          <Field label="传感器类型" req>
            <Select value={newPtForm.sensorType}
              onChange={v => setNewPtForm(x => ({ ...x, sensorType: v, unit: SENSOR_TYPE[v]?.unit || '' }))}
              options={Object.entries(SENSOR_TYPE).map(([v, m]) => ({ v, n: m.label }))} />
          </Field>
          <Field label="正常特征值上限" req>
            <Input type="number" step="0.1" value={newPtForm.normalUpper}
              onChange={v => setNewPtForm(x => ({ ...x, normalUpper: v }))} />
          </Field>
          <Field label="险情警戒上限（须 > 正常上限）" req>
            <Input type="number" step="0.1" value={newPtForm.alertUpper}
              onChange={v => setNewPtForm(x => ({ ...x, alertUpper: v }))} />
          </Field>
          <Field label="计量单位">
            <Input value={newPtForm.unit} onChange={v => setNewPtForm(x => ({ ...x, unit: v }))} />
          </Field>
          <Field label="备注说明" full>
            <Area rows={2} value={newPtForm.note} onChange={v => setNewPtForm(x => ({ ...x, note: v }))} placeholder="监测频次及工程背景说明" />
          </Field>
        </div>
      </Modal>
    )}

    {/* 立案大坝工程险情弹窗 */}
    {newIncModal && (
      <Modal
        width={600}
        title="立案大坝/堤防工程险情与限运单"
        onClose={() => setNewIncModal(false)}
        footer={<>
          <Btn onClick={() => setNewIncModal(false)}>取消</Btn>
          <Btn kind="danger" loading={busy} onClick={submitNewIncident}>确认立案</Btn>
        </>}
      >
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(2, minmax(0, 1fr))', gap: 12 }}>
          <Field label="所属厂站">
            <PlantSelect bizType="hydro" value={newIncForm.plantId || plantId} onChange={v => setNewIncForm(x => ({ ...x, plantId: v }))} all="默认授权厂站" plants={plants} />
          </Field>
          <Field label="关联测点编号">
            <Input value={newIncForm.pointCode} onChange={v => setNewIncForm(x => ({ ...x, pointCode: v }))} placeholder="如 DAM-PZ-01" />
          </Field>
          <Field label="出险大坝/堤防名称" req>
            <Input value={newIncForm.damName} onChange={v => setNewIncForm(x => ({ ...x, damName: v }))} placeholder="必填" />
          </Field>
          <Field label="抢险指挥人">
            <Input value={newIncForm.commanderName} onChange={v => setNewIncForm(x => ({ ...x, commanderName: v }))} placeholder="留空默认当前账号" />
          </Field>
          <Field label="险情类型" req>
            <Select value={newIncForm.incidentType} onChange={v => setNewIncForm(x => ({ ...x, incidentType: v }))}
              options={Object.entries(INC_TYPE).map(([v, n]) => ({ v, n }))} />
          </Field>
          <Field label="险情严重等级" req>
            <Select value={newIncForm.severity} onChange={v => setNewIncForm(x => ({ ...x, severity: v }))}
              options={Object.entries(INC_SEV).map(([v, [n]]) => ({ v, n }))} />
          </Field>
          <Field label="初步限运/控险措施" full>
            <Area rows={3} value={newIncForm.limitRunMeasure} onChange={v => setNewIncForm(x => ({ ...x, limitRunMeasure: v }))}
              placeholder="填写控制水位、泄洪压降及交通管制等措施" />
          </Field>
        </div>
      </Modal>
    )}

    {/* 险情多级联动推进弹窗 */}
    {incAdvModal && (
      <Modal
        width={560}
        title={
          incAdvModal.mode === 'limit' ? '下达限运令并事务联动防汛工单'
            : incAdvModal.mode === 'rescue' ? '登记应急抢险队伍处置到位'
              : '异人复核并闭环销号工程险情'
        }
        onClose={() => setIncAdvModal(null)}
        footer={<>
          <Btn onClick={() => setIncAdvModal(null)}>取消</Btn>
          <Btn kind={incAdvModal.mode === 'limit' ? 'danger' : 'pri'} loading={busy} onClick={submitIncAdvance}>
            {incAdvModal.mode === 'limit' ? '下达限运并派工单' : incAdvModal.mode === 'rescue' ? '确认抢险到位' : '确认复核销号'}
          </Btn>
        </>}
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
          <Steps items={INC_STEPS} cur={incStepIndex(incAdvModal.inc.incidentStatus)} finished={incAdvModal.inc.incidentStatus === 'closed'} />
          <div style={{ background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: 6, padding: '10px 12px', fontSize: 13 }}>
            <div style={{ fontWeight: 600 }}>{incAdvModal.inc.incidentCode} · {incAdvModal.inc.damName}</div>
            <div className="biz-muted" style={{ marginTop: 4 }}>
              {INC_TYPE[incAdvModal.inc.incidentType] || incAdvModal.inc.incidentType} · 指挥人：{incAdvModal.inc.commanderName || '--'}
              {incAdvModal.inc.workOrderCode ? ` · 工单：${incAdvModal.inc.workOrderCode}` : ''}
            </div>
          </div>

          {incAdvModal.mode === 'limit' && (
            <>
              <Field label="限运控制水位 / 泄洪压降措施" req>
                <Area rows={3} value={incAdvForm.limitRunMeasure}
                  onChange={v => setIncAdvForm(x => ({ ...x, limitRunMeasure: v }))}
                  placeholder="必填：提交后将在同一事务内自动创建防汛抢险 WorkOrder" />
              </Field>
              <Field label="抢险现场指挥人">
                <Input value={incAdvForm.commanderName}
                  onChange={v => setIncAdvForm(x => ({ ...x, commanderName: v }))}
                  placeholder="留空默认沿用原指挥人或当前账号" />
              </Field>
            </>
          )}

          {incAdvModal.mode === 'rescue' && (
            <Field label="到场应急抢险队伍" req>
              <Input value={incAdvForm.rescueTeam}
                onChange={v => setIncAdvForm(x => ({ ...x, rescueTeam: v }))}
                placeholder="如 苏州水利应急抢险一队" />
            </Field>
          )}

          {incAdvModal.mode === 'close' && (
            <>
              <div style={{ background: '#fffbeb', border: '1px solid #fde68a', borderRadius: 6, padding: '8px 12px', fontSize: 12, color: '#92400e' }}>
                硬门禁校验：复核销号人必须不同于抢险指挥人（当前指挥人：{incAdvModal.inc.commanderName || '--'}）。
              </div>
              <Field label="复测消险佐证与结论" req>
                <Area rows={3} value={incAdvForm.closeEvidence}
                  onChange={v => setIncAdvForm(x => ({ ...x, closeEvidence: v }))}
                  placeholder="填写连续观测回落数据、渗水清澈核验记录等佐证" />
              </Field>
              <Field label="异人复核销号人" req>
                <Input value={incAdvForm.verifierName}
                  onChange={v => setIncAdvForm(x => ({ ...x, verifierName: v }))}
                  placeholder="不得与指挥人同名" />
              </Field>
            </>
          )}
        </div>
      </Modal>
    )}
  </div>
}
