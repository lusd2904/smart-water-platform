// 农村污水 T25 全景驾驶舱
// 覆盖缺口：R01 正常运行率(天数比)与 DB32 地方标准达标率；R02 离线时长与连续零电量疑似停机；
// R03 运维单位合同三率（正常运行率/出水达标率/巡检到位率）；R04 关键站视频叠加与弹窗；
// R05 单站 72h 进出水过程曲线与限值；R06 故障响应与修复时效。
import React, { Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { DataTable, fmt } from '../../components/ui'
import { HudStage, HudCols, HudPanel, HudKpis, HudKpi, HudKv, HudSeg, HudTag, HudAlertList, HudChart, Icon, CaliberPopover, CompactEmpty, deepLink } from '../../components/hud'
import { useApi } from '../../api'
import { ruralApi } from './api'
import RuralVideoPopup from './RuralVideoPopup'
import Map3D from '../../components/map3d/Map3D'
import { useMap3D } from '../../components/map3d/useMap3D'
import { addPointLayer, bindInteraction, setData, setVisible, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import { STORM_PRESETS, useStormSim } from '../../components/twin3d/stormSim'
import './rural.css'

const RuralStation3D = React.lazy(() => import('./rural3d/RuralStation3D'))

const SIZE = 8
const STATUS_NAME = { running: '运行', offline: '离线', fault: '故障' }
const STATUS_COLOR = { running: '#2ee6a6', offline: '#ffc53d', fault: '#ff4d4f' }
const DEV_TAG = { running: ['green', '运行'], stopped: ['gray', '停机'], standby: ['gray', '待机'], fault: ['red', '故障'], maintain: ['yellow', '检修'], offline: ['gray', '离线'] }
const devTag = s => { const [c, t] = DEV_TAG[s] || ['gray', s]; return <HudTag c={c}>{t}</HudTag> }
const pad2 = n => String(n).padStart(2, '0')
const dateLabel = t => {
  if (t == null) return '缺测'
  const date = new Date(t)
  return Number.isNaN(date.getTime()) ? '缺测' : date.toLocaleDateString('zh-CN')
}
const QUALITY_LABEL = { good: '正常', stale: '已过期', missing: '缺测' }
const SOURCE_LABEL = { measured: '实测', mqtt: '实测', estimated: '估算', simulated: '估算', seed: '种子', demo_feed: '种子', ext_seed: '种子', missing: '缺测', '推算': '估算' }
const SAMPLE_SOURCE_LABEL = { lab: '化验', seed: '演示', unknown: '来源不明' }
const metaTime = value => {
  if (value == null) return '缺测'
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? '缺测' : date.toLocaleString('zh-CN', { hour12: false })
}
const isMissingMetric = (value, meta) => value == null || meta?.source == null || meta?.source === 'missing' || meta?.quality === 'missing'
const metricValue = (value, meta) => {
  const qualityValue = meta?.quality === 'missing' ? null : value
  return isMissingMetric(qualityValue, meta) ? null : qualityValue
}
const metricText = (value, meta, digits = 1, unit = '') => isMissingMetric(value, meta) ? '缺测' : `${fmt(value, digits)}${unit}`
const sourceText = source => SOURCE_LABEL[source] || '缺测'
const sampleSourceText = source => SAMPLE_SOURCE_LABEL[source] || '来源不明'
const measuredFreshPoint = point => point?.measured === true && point?.isDemo !== true && point?.source != null && point.source !== 'missing' && point?.quality === 'good' && typeof point?.value === 'number' && Number.isFinite(point.value)
const stationHeartbeat = row => row?.iotLatest?.heartbeat
const stationEnergy = row => row?.iotLatest?.energy
const measuredCompliance = row => row?.compSource === 'measured' && (row?.compStatus === 'pass' || row?.compStatus === 'fail')

const STATION_FILTER_ITEMS = [
  { k: 'all', t: '全部' },
  { k: 'running', t: '在运行' },
  { k: 'fault', t: '停运故障' },
  { k: 'fail', t: '抽检超标' },
  { k: 'untested', t: '未测待补' },
]

function resolveStationState(row, site) {
  const heartbeat = stationHeartbeat(site)
  const heartbeatMeasured = measuredFreshPoint(heartbeat)
  const actualStatus = heartbeatMeasured ? (site?.st === 'fault' ? 'fault' : heartbeat.value >= 1 ? 'running' : 'offline') : null
  const displayStatus = actualStatus || site?.st || row?.status
  const compMeasured = measuredCompliance(site)
  const compFailed = compMeasured && site?.compStatus === 'fail'
  return { heartbeat, heartbeatMeasured, displayStatus, compMeasured, compFailed }
}

function geoToStationRows(geoRows) {
  return geoRows.map(g => ({ id: g.id, code: g.code, name: g.name, town: g.town, capacity: g.cap, status: g.st, process: '' }))
}

function downloadRuralCsv(filename, headers, rows) {
  const esc = v => {
    const text = v == null ? '--' : String(v)
    return /[",\r\n]/.test(text) ? `"${text.replace(/"/g, '""')}"` : text
  }
  const lines = [headers.map(esc).join(','), ...rows.map(r => r.map(esc).join(','))]
  const blob = new Blob(['\uFEFF' + lines.join('\r\n')], { type: 'text/csv;charset=utf-8;' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

function describeMeta(meta) {
  const missing = !meta || meta?.source == null || meta?.source === 'missing' || meta?.quality === 'missing'
  const quality = missing ? 'missing' : (meta?.quality || 'missing')
  const label = QUALITY_LABEL[quality] || '质量未知'
  const source = missing ? '缺测' : sourceText(meta?.source)
  const asOfValue = meta?.asOf ?? meta?.timestamp
  const timestamp = missing ? '缺测' : metaTime(asOfValue)
  const demo = !missing && meta?.isDemo === true
  const text = [source, demo ? '演示' : '', quality === 'stale' ? label : '', `asOf ${timestamp}`].filter(Boolean).join(' · ')
  return { quality, text }
}

function RuralMeta({ meta, compact = false }) {
  const { quality, text } = describeMeta(meta)
  return <span className={'rr-meta ' + quality + (compact ? ' compact' : '')} title={text}>
    {text}
  </span>
}

function VendorRateCell({ row, field, defaultTarget }) {
  const meta = row.metricMeta?.[field] || (field === 'runRate' ? row.runMeta : field === 'passRate' ? row.passMeta : row)
  const missingVal = isMissingMetric(row[field], meta)
  const targetKey = field === 'runRate' ? 'targetRunRate' : field === 'passRate' ? 'targetPassRate' : 'targetInspectRate'
  const target = row[targetKey] ?? defaultTarget
  const met = !missingVal && row[field] >= target
  const passDetail = field === 'passRate'
    ? `（${row.compliant == null ? '缺测' : fmt(row.compliant, 0)}/${row.testedStations == null ? '缺测' : fmt(row.testedStations, 0)} 站，未测 ${row.untestedCount == null ? '缺测' : fmt(row.untestedCount, 0)} 站）`
    : ''
  const tip = missingVal
    ? `缺测${passDetail} · ${describeMeta(meta).text}`
    : `${fmt(row[field], 1)}%${passDetail} · 合同标准 ≥${fmt(target, 0)}%（${met ? '达标' : '未达标'}）· ${describeMeta(meta).text}`
  return <span className={'rr-rate-val ' + (missingVal ? 'is-missing' : met ? 'is-ok' : 'is-bad')} title={tip}>
    {missingVal ? '缺测' : `${fmt(row[field], 1)}%`}
  </span>
}

function TownMetricCell({ row, field, digits = 1, unit = '' }) {
  const meta = row.metricMeta?.[field] || (field === 'runRate' ? row.runMeta : field === 'passRate' ? row.passMeta : row)
  const missingVal = isMissingMetric(row[field], meta)
  const passExtra = field === 'passRate'
    ? `（${row.compliant == null ? '缺测' : fmt(row.compliant, 0)}/${row.testedCount == null ? '缺测' : fmt(row.testedCount, 0)} 站，未测 ${row.untestedCount == null ? '缺测' : fmt(row.untestedCount, 0)} 站）`
    : ''
  const tip = `${missingVal ? '缺测' : `${fmt(row[field], digits)}${unit}`}${passExtra} · ${describeMeta(meta).text}`
  return <span className={'rr-town-val' + (missingVal ? ' is-missing' : '')} title={tip}>
    {missingVal ? '缺测' : `${fmt(row[field], digits)}${unit}`}
  </span>
}

function RuralPassMetric({ row }) {
  const meta = row.metricMeta?.passRate || row.passMeta || row
  const rateMissing = isMissingMetric(row.passRate, meta)
  const numerator = rateMissing || row.compliant == null ? '缺测' : fmt(row.compliant, 0)
  const denominator = row.testedCount == null ? '缺测' : fmt(row.testedCount, 0)
  const untested = row.untestedCount == null ? '缺测' : fmt(row.untestedCount, 0)
  return <span className="rr-metric rr-pass-metric" title={describeMeta(meta).text}>
    <span className="num">{rateMissing ? '缺测' : `${fmt(row.passRate, 1)}%`}</span>
    <small>{numerator}/{denominator} 站 · 未测 {untested} 站</small>
  </span>
}

const tsHH = t => { const d = new Date(t); return `${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${pad2(d.getHours())}:00` }

const pieOpt = data => ({
  animation: false,
  tooltip: { trigger: 'item', formatter: '{b}<br/>{c} 座（{d}%）' },
  legend: { orient: 'vertical', right: 8, top: 'middle', textStyle: { color: '#9cc9f0', fontSize: 12 }, itemWidth: 10, itemHeight: 8 },
  series: [{ type: 'pie', radius: ['48%', '72%'], center: ['30%', '52%'], label: { show: false }, itemStyle: { borderColor: '#021028', borderWidth: 2 }, data }],
})

function pointColor(p, mode) {
  if (mode === 'offline') {
    if (!p.heartbeatMeasured || !Number.isFinite(p.offlineH)) return '#8b9db2'
    if (p.offlineH > 24) return '#f87171'
    if (p.offlineH > 6) return '#fb923c'
    if (p.offlineH > 0) return '#fbbf24'
    return '#2ee6a6'
  }
  if (mode === 'power') {
    if (!p.energyMeasured || !Number.isFinite(p.dailyKwh)) return '#8b9db2'
    if (p.dailyKwh <= 0) return '#fbbf24'
    return '#2ee6a6'
  }
  if (!p.heartbeatMeasured) return '#8b9db2'
  return p.st === 'offline' ? STATUS_COLOR.offline : STATUS_COLOR.running
}

function pointRadius(p, mode) {
  if (mode === 'offline') return !p.heartbeatMeasured || !Number.isFinite(p.offlineH) ? 3.4 : p.offlineH > 24 ? 6.5 : p.offlineH > 0 ? 5 : 3.4
  if (mode === 'power') return !p.energyMeasured || !Number.isFinite(p.dailyKwh) ? 3.4 : p.dailyKwh <= 0 ? 5.8 : 3.5
  return p.heartbeatMeasured && p.st === 'offline' ? 5.5 : 3.5
}

export default function Rural() {
  const ov = useApi(() => ruralApi.overview(), [])
  const geo = useApi(() => ruralApi.geo(), [])
  const vendors = useApi(() => ruralApi.vendors(), [])
  const sla = useApi(() => ruralApi.faultsSla(), [])

  const [f, setF] = useState({ town: '', status: '' })
  const [kw, setKw] = useState('')
  const [quickFilter, setQuickFilter] = useState('all') // all | running | fault | fail | untested
  const [page, setPage] = useState(1)
  const [sel, setSel] = useState(null)
  const [pop, setPop] = useState(false)
  const [flySeq, setFlySeq] = useState(0)
  const [videoId, setVideoId] = useState(null)
  const [mapMode, setMapMode] = useState('status') // status | offline | power
  const [only, setOnly] = useState('') // '' | running | offline | fault | powerAnom | nonComp
  const [showCam, setShowCam] = useState(true)
  const [ltab1, setLtab1] = useState('status') // status | std | sla
  const [slaView, setSlaView] = useState('kind') // kind | vendor | trend
  const [slaTrend, setSlaTrend] = useState('all')
  const [ltab2, setLtab2] = useState('offline') // offline | power
  const [rtab, setRtab] = useState('vendor') // vendor | town
  const [stageMode, setStageMode] = useState('map') // map | 3d
  const [panelsFolded, setPanelsFolded] = useState(false)
  const [catalog, setCatalog] = useState(null)
  const [exporting, setExporting] = useState(false)
  const { state: stormState, hydraulics: stormHydraulics, setPreset: setStormPreset, togglePlay: toggleStormPlay } = useStormSim()
  const didAutoSelect = useRef(false)
  const catalogPromiseRef = useRef(null)
  const detailCacheRef = useRef(new Map())

  const list = useApi(() => ruralApi.stations({ town: f.town, status: f.status, page, size: SIZE }), [f.town, f.status, page])
  const geoRows = useMemo(() => (Array.isArray(geo.data) ? geo.data : []), [geo.data])
  const geoMap = useMemo(() => new Map(geoRows.map(point => [String(point.id), point])), [geoRows])
  const geoFor = useCallback(id => geoMap.get(String(id)), [geoMap])
  const selGeo = sel ? geoFor(sel.id) : null
  const set = (k, v) => { setF(x => ({ ...x, [k]: v })); setPage(1) }
  const pick = r => { setSel(r); setPop(true); setFlySeq(n => n + 1) }
  const open3D = station => { if (station) setSel(station); setStageMode('3d') }

  const ensureCatalog = useCallback(async () => {
    if (catalog) return catalog
    if (catalogPromiseRef.current) return catalogPromiseRef.current
    const task = (async () => {
      try {
        const PAGE_SIZE = 500
        const first = await ruralApi.stations({ page: 1, size: PAGE_SIZE })
        const firstList = Array.isArray(first?.list) ? first.list : []
        const total = Number.isFinite(first?.total) ? first.total : firstList.length
        if (total <= PAGE_SIZE || !firstList.length) {
          setCatalog(firstList)
          return firstList
        }
        const totalPgs = Math.ceil(total / PAGE_SIZE)
        const rest = await Promise.all(
          Array.from({ length: totalPgs - 1 }, (_, i) => ruralApi.stations({ page: i + 2, size: PAGE_SIZE }))
        )
        const full = [...firstList, ...rest.flatMap(res => (Array.isArray(res?.list) ? res.list : []))]
        setCatalog(full)
        return full
      } catch {
        return null
      } finally {
        catalogPromiseRef.current = null
      }
    })()
    catalogPromiseRef.current = task
    return task
  }, [catalog])

  const trimmedKw = kw.trim().toLowerCase()
  const isFiltered = trimmedKw !== '' || quickFilter !== 'all'

  useEffect(() => {
    if (isFiltered && !catalog) {
      ensureCatalog()
    }
  }, [isFiltered, catalog, ensureCatalog])

  const filterStations = useCallback(rows => rows.filter(row => {
    if (f.town && row.town !== f.town) return false
    const site = geoMap.get(String(row.id))
    const { displayStatus, compMeasured, compFailed } = resolveStationState(row, site)
    if (quickFilter === 'running' && displayStatus !== 'running') return false
    if (quickFilter === 'fault' && displayStatus !== 'fault' && displayStatus !== 'offline') return false
    if (quickFilter === 'fail' && !compFailed) return false
    if (quickFilter === 'untested' && compMeasured) return false
    if (trimmedKw) {
      const hay = [row.name, row.code, row.town, row.process].filter(Boolean).join(' ').toLowerCase()
      if (!hay.includes(trimmedKw)) return false
    }
    return true
  }), [f.town, quickFilter, trimmedKw, geoMap])

  const catalogSourceRows = useMemo(() => {
    if (catalog && catalog.length) {
      const byId = new Set(catalog.map(item => String(item.id)))
      const extra = geoToStationRows(geoRows.filter(g => !byId.has(String(g.id))))
      return extra.length ? [...catalog, ...extra] : catalog
    }
    return geoToStationRows(geoRows)
  }, [catalog, geoRows])

  const filteredStations = useMemo(
    () => (isFiltered ? filterStations(catalogSourceRows) : null),
    [isFiltered, filterStations, catalogSourceRows]
  )

  const displayTotal = isFiltered ? (filteredStations ? filteredStations.length : null) : list.data?.total
  const totalPages = Number.isFinite(displayTotal) ? Math.max(1, Math.ceil(displayTotal / SIZE)) : null

  const handleExportCsv = async () => {
    if (exporting) return
    setExporting(true)
    try {
      const loadedCatalog = await ensureCatalog()
      const baseRows = loadedCatalog && loadedCatalog.length
        ? loadedCatalog
        : (geoRows.length ? geoToStationRows(geoRows) : (list.data?.list || []))
      const targetRows = filterStations(baseRows)
      if (!targetRows.length) return

      const needDetailIds = []
      for (const row of targetRows) {
        const site = geoMap.get(String(row.id))
        if (!measuredCompliance(site)) continue
        const hasCod = measuredFreshPoint(site?.iotLatest?.cod)
        const hasNh3 = measuredFreshPoint(site?.iotLatest?.nh3)
        if ((!hasCod || !hasNh3) && !detailCacheRef.current.has(String(row.id))) {
          needDetailIds.push(row.id)
        }
      }
      const BATCH = 8
      for (let i = 0; i < needDetailIds.length; i += BATCH) {
        await Promise.all(
          needDetailIds.slice(i, i + BATCH).map(id =>
            ruralApi.detail(id)
              .then(d => { if (d) detailCacheRef.current.set(String(id), d) })
              .catch(() => {})
          )
        )
      }

      const headers = ['站点名', '站点编号', '镇村片区', '设计规模(m³/d)', '工艺类型', '运行状态', 'COD实测值(mg/L)', 'NH₃-N实测值(mg/L)', '达标判定']
      const csvRows = targetRows.map(row => {
        const site = geoMap.get(String(row.id))
        const detail = detailCacheRef.current.get(String(row.id))
        const compObj = detail?.compliance
        const { displayStatus, compMeasured } = resolveStationState(row, site)
        const cap = row.capacity ?? site?.cap
        const capText = typeof cap === 'number' && Number.isFinite(cap) ? fmt(cap, 0) : '--'
        const statusText = displayStatus === 'running' ? '在运行' : (STATUS_NAME[displayStatus] || '--')

        const codPoint = site?.iotLatest?.cod
        const nh3Point = site?.iotLatest?.nh3
        const codVal = measuredFreshPoint(codPoint) ? codPoint.value : metricValue(compObj?.cod, compObj)
        const nh3Val = measuredFreshPoint(nh3Point) ? nh3Point.value : metricValue(compObj?.nh3, compObj)
        const codText = codVal != null && Number.isFinite(codVal) ? fmt(codVal, 1) : '--'
        const nh3Text = nh3Val != null && Number.isFinite(nh3Val) ? fmt(nh3Val, 2) : '--'
        const passText = compMeasured ? (site.compStatus === 'pass' ? '达标' : '超标') : '--'

        return [
          row.name || site?.name || '--',
          row.code || site?.code || '--',
          row.town || site?.town || '--',
          capText,
          row.process || detail?.station?.process || '--',
          statusText,
          codText,
          nh3Text,
          passText,
        ]
      })

      const scopeLabel = [f.town || '全区', quickFilter !== 'all' ? (STATION_FILTER_ITEMS.find(x => x.k === quickFilter)?.t || '') : ''].filter(Boolean).join('_')
      downloadRuralCsv(`农污三率明细_${scopeLabel}_${new Date().toISOString().slice(0, 10)}.csv`, headers, csvRows)
    } finally {
      setExporting(false)
    }
  }

  // 加载站点列表后默认选中首站（优先运行或有实测数据的站点），但不弹出地图浮窗也不抢占全局视野
  useEffect(() => {
    if (didAutoSelect.current || sel) return
    const rows = list.data?.list
    if (!rows?.length) return
    if (geo.loading && !geo.error) return
    const geoMap = new Map(geoRows.map(point => [String(point.id), point]))
    const score = row => {
      const site = geoMap.get(String(row.id))
      const hb = stationHeartbeat(site)
      const energy = stationEnergy(site)
      const hasMeasured = measuredFreshPoint(hb) || measuredFreshPoint(energy) || measuredCompliance(site)
      const running = measuredFreshPoint(hb) ? hb.value >= 1 : row.status === 'running'
      return (hasMeasured ? 4 : 0) + (running ? 2 : 0) + (site?.hasCam ? 1 : 0)
    }
    const best = [...rows].sort((a, b) => score(b) - score(a))[0]
    if (best) {
      didAutoSelect.current = true
      setSel(best)
    }
  }, [list.data, geo.loading, geo.error, geoRows, sel])

  const stageStation = sel || list.data?.list?.[0]
  const stageGeo = geo.data?.find(point => point.id === stageStation?.id)
  const stationFor3D = stageStation ? {
    ...stageStation,
    dataMeta: stageGeo || null,
    dailyKwh: stageGeo?.dailyKwh,
    offlineHours: stageGeo?.offlineH,
    powerAnom: stageGeo?.powerAnom,
    zeroDays: stageGeo?.zeroDays,
  } : stageStation

  const k = ov.data?.kpi || {}
  const kMeta = ov.data?.kpiMeta || {}
  const overviewMeta = ov.data?.dataMeta
  const showKpi = key => metricValue(k[key], kMeta[key])
  const stO = useMemo(() => {
    const counts = ['runningCount', 'offlineCount', 'faultCount'].map(showKpi)
    return ov.data && counts.every(Number.isFinite) && pieOpt([
      { name: '运行', value: counts[0], itemStyle: { color: STATUS_COLOR.running } },
      { name: '离线', value: counts[1], itemStyle: { color: STATUS_COLOR.offline } },
      { name: '故障', value: counts[2], itemStyle: { color: STATUS_COLOR.fault } },
    ])
  }, [ov.data])

  const slaO = useMemo(() => {
    const isTrend = slaView === 'trend'
    const trendGroup = (sla.data?.byKind || []).find(row => 'kind:' + row.kind === slaTrend)
      || (sla.data?.byVendor || []).find(row => 'vendor:' + row.vendor === slaTrend)
    const rows = isTrend ? (trendGroup?.trend || sla.data?.trend || []) : (slaView === 'vendor' ? (sla.data?.byVendor || []) : (sla.data?.byKind || []))
    if (!rows.length) return null
    return {
      animation: false,
      grid: { left: isTrend ? 42 : 76, right: 18, top: 26, bottom: 26 },
      legend: { textStyle: { color: '#94b2d0', fontSize: 11 }, top: 0, right: 8, itemWidth: 10, itemHeight: 8 },
      tooltip: {
        trigger: 'axis', renderMode: 'richText', axisPointer: { type: isTrend ? 'line' : 'shadow' },
        formatter: params => {
          const row = rows[params[0]?.dataIndex]
          if (!row) return ''
          return [row.kind || row.vendor || row.period,
            'P50 ' + fmt(row.medianFixH, 1) + 'h · P90 ' + fmt(row.p90FixH, 1) + 'h',
            '已修复 ' + row.completed + ' · 未恢复并剔除 ' + row.openExcluded,
            (row.fixMeta?.source || row.source) + ' · ' + (QUALITY_LABEL[row.fixMeta?.quality] || QUALITY_LABEL[row.quality]) + ' · ' + metaTime(row.fixMeta?.timestamp || row.timestamp),
          ].join('\n')
        },
      },
      xAxis: isTrend
        ? { type: 'category', data: rows.map(x => x.period), axisLabel: { color: '#7f9bb8', fontSize: 10 } }
        : { type: 'value', name: '修复时长（小时）', nameTextStyle: { color: '#7f9bb8', fontSize: 10 }, axisLabel: { color: '#7f9bb8', fontSize: 10 } },
      yAxis: isTrend
        ? { type: 'value', name: '小时', axisLabel: { color: '#7f9bb8', fontSize: 10 } }
        : { type: 'category', data: rows.map(x => x.kind || x.vendor), inverse: true, axisLabel: { color: '#cbd5e1', fontSize: 10 } },
      series: isTrend ? [
        { name: '修复中位数 P50', type: 'line', data: rows.map(x => x.medianFixH), showSymbol: true, connectNulls: false, itemStyle: { color: '#38bdf8' } },
        { name: '修复 P90', type: 'line', data: rows.map(x => x.p90FixH), showSymbol: true, connectNulls: false, itemStyle: { color: '#fb923c' } },
      ] : [
        { name: '修复中位数 P50', type: 'bar', data: rows.map(x => x.medianFixH), barMaxWidth: 9, itemStyle: { color: '#38bdf8', borderRadius: [0, 3, 3, 0] } },
        { name: '修复 P90', type: 'bar', data: rows.map(x => x.p90FixH), barMaxWidth: 9, itemStyle: { color: '#fb923c', borderRadius: [0, 3, 3, 0] } },
      ],
    }
  }, [sla.data, slaView, slaTrend])

  const vCols = [
    { k: 'vendor', t: '运维单位', r: r => <span className="rr-vendor-name" title={`${r.vendor} · 覆盖 ${r.towns ?? '--'} 镇街 · ${r.stations ?? '--'} 站`}>{r.vendor}</span> },
    { k: 'runRate', t: '运行率', r: r => <VendorRateCell row={r} field="runRate" defaultTarget={95} /> },
    { k: 'passRate', t: '达标率', r: r => <VendorRateCell row={r} field="passRate" defaultTarget={92} /> },
    { k: 'inspectRate', t: '巡检率', r: r => <VendorRateCell row={r} field="inspectRate" defaultTarget={95} /> },
  ]
  const tCols = [
    { k: 'town', t: '镇街', r: r => <span className="rr-vendor-name" title={r.town}>{r.town}</span> },
    { k: 'total', t: '站', r: r => <span className="num">{r.total}</span> },
    { k: 'runRate', t: '运行率', r: r => <TownMetricCell row={r} field="runRate" unit="%" /> },
    { k: 'passRate', t: '达标率', r: r => <TownMetricCell row={r} field="passRate" unit="%" /> },
    { k: 'powerAnomaly', t: '0电异常', r: r => <TownMetricCell row={r} field="powerAnomaly" digits={0} /> },
  ]
  const vendorRows = Array.isArray(vendors.data?.list)
    ? [...vendors.data.list].sort((a, b) => String(a.vendor).localeCompare(String(b.vendor), 'zh-CN'))
    : []

  const anomList = (ltab2 === 'offline' ? (ov.data?.offlineTop || []) : (ov.data?.powerTop || []))
    .filter(row => row.source === 'measured' && row.isDemo !== true && row.quality === 'good')
  const anomItems = anomList.map((r, i) => ({
    id: r.id, r,
    lv: ltab2 === 'offline' && r.offlineHours > 24 ? 1 : 2,
    tag: <><span className={'rr-rank' + (i < 3 ? ' top' : '')}>{i + 1}</span>{ltab2 === 'offline'
      ? <HudTag c={r.offlineHours > 24 ? 'red' : 'yellow'}>{fmt(r.offlineHours, 1)}h</HudTag>
      : <HudTag c="ai">{fmt(r.zeroPowerDays, 0)}日0电</HudTag>}</>,
    title: `${r.name} · ${r.town}`,
    time: ltab2 === 'offline'
      ? (r.zeroPowerDays >= 2 ? '0电疑似 · 定位' : '心跳实测 · 定位')
      : `日电 ${metricText(r.dailyKwh, r, 1, ' kWh')}`,
  }))

  const stationRows = isFiltered
    ? (filteredStations ? filteredStations.slice((page - 1) * SIZE, page * SIZE) : null)
    : (list.data?.list || null)

  const left = <>
    <HudPanel className={'rr-panel-top' + (ltab1 === 'sla' ? ' is-sla' : '')} title="运行 · 标准 · 修复时效" icon="activity"
      ext={<HudSeg items={[{ k: 'status', t: '状态' }, { k: 'std', t: '地方标准' }, { k: 'sla', t: '修复时效' }]} value={ltab1} onChange={setLtab1} />}>
      {ltab1 === 'status' && (stO ? <HudChart option={stO} /> : <div className="hud-empty">{ov.error || (ov.data ? '运行统计缺测' : '加载运行统计…')}</div>)}
      {ltab1 === 'std' && <div className="rr-scroll">
        {(ov.data?.byStd || []).map(x => <div key={x.level} className="rr-std-row">
          <div><b>{x.level}</b> <span className="rr-hint">({x.total}座 · {x.rule})</span></div>
          <RuralPassMetric row={x} />
        </div>)}
        <div className="rr-hint">依据 DB32/3462-2020 江苏省农污排放标准按规模分档判定</div>
      </div>}
      {ltab1 === 'sla' && <>
        <div className="rr-sla-tools">
          <span title={sla.data?.caliber}>已修复 {fmt(sla.data?.kpi?.completed, 0)} 起 · 剔除未恢复 {fmt(metricValue(sla.data?.kpi?.openExcluded, sla.data?.kpiMeta?.openExcluded), 0)} 起</span>
          <CaliberPopover label="口径" title="修复时效统计口径" align="right" width={280}>
            <div className="rr-caliber-pop">
              <div className="rr-caliber-grid"><span><b>工单样本</b><RuralMeta meta={sla.data?.dataMeta} /></span></div>
              {sla.data?.caliber && <div className="rr-caliber-note">{sla.data.caliber}</div>}
            </div>
          </CaliberPopover>
          <HudSeg items={[{ k: 'kind', t: '按故障类型' }, { k: 'vendor', t: '按运维单位' }, { k: 'trend', t: '月趋势' }]} value={slaView} onChange={setSlaView} />
          {slaView === 'trend' && <select className="rr-sla-select" aria-label="选择月趋势分组" value={slaTrend} onChange={e => setSlaTrend(e.target.value)}>
            <option value="all">全体工单</option>
            {(sla.data?.byKind || []).map(row => <option key={'kind:' + row.kind} value={'kind:' + row.kind}>故障类型 · {row.kind}</option>)}
            {(sla.data?.byVendor || []).map(row => <option key={'vendor:' + row.vendor} value={'vendor:' + row.vendor}>运维单位 · {row.vendor}</option>)}
          </select>}
        </div>
        {slaO ? <HudChart option={slaO} style={{ minHeight: 140 }} /> : <div className="hud-empty">{sla.error || (sla.data ? '暂无已恢复工单时长样本' : '加载故障复盘…')}</div>}
      </>}
    </HudPanel>

    <HudPanel className="rr-panel-anom" title={ltab2 === 'offline' ? '连续离线 Top10（R02）' : '零电量疑似停机（R02）'} icon="zap"
      ext={<HudSeg items={[{ k: 'offline', t: '离线时长' }, { k: 'power', t: '零电量停机' }]} value={ltab2} onChange={setLtab2} />}>
      <div className="rr-scroll">
        <HudAlertList items={anomItems} empty={overviewMeta?.quality === 'missing' ? '统计缺测，无法判定站点异常' : ltab2 === 'offline' ? '暂无可确认的实测离线记录' : '暂无可确认的实测0电量记录'}
          onItem={a => {
            ruralApi.detail(a.id)
              .then(d => {
                if (d?.station) pick(d.station)
                else if (a.r?.lng != null && a.r?.lat != null) pick(a.r)
              })
              .catch(() => {
                if (a.r?.lng != null && a.r?.lat != null) pick(a.r)
              })
          }} />
      </div>
    </HudPanel>

    <HudPanel title={rtab === 'vendor' ? '运维单位三率考核（R03）' : '镇街运行与达标（R01）'} icon={rtab === 'vendor' ? 'users' : 'map'}
      ext={<>
        <CaliberPopover label="明细" title={rtab === 'vendor' ? '运维三率明细与溯源' : '镇街统计口径与溯源'} align="right" width={300}>
          <div className="rr-caliber-pop">
            {rtab === 'vendor' ? <>
              <div className="rr-caliber-vendor-list">
                {vendorRows.map(v => {
                  const num = v.compliant == null ? '缺测' : fmt(v.compliant, 0)
                  const den = v.testedStations == null ? '缺测' : fmt(v.testedStations, 0)
                  const unt = v.untestedCount == null ? '缺测' : fmt(v.untestedCount, 0)
                  return <div key={v.vendor} className="rr-caliber-vendor-row">
                    <b>{v.vendor}</b>
                    <span>达标 {num}/{den} 站 · 未测 {unt} 站 · 修复 {metricText(v.avgFixH, v.metricMeta?.avgFixH, 1, 'h')}</span>
                    <RuralMeta meta={v} compact />
                  </div>
                })}
              </div>
              {vendors.data?.caliber && <div className="rr-caliber-note">{vendors.data.caliber}</div>}
            </> : <>
              <div className="rr-caliber-grid"><span><b>总览口径</b><RuralMeta meta={overviewMeta} /></span></div>
              <div className="rr-caliber-note">点击镇街行可筛选右侧站点；运行率按近30日天数比统计，达标率仅计入已测站点。</div>
            </>}
          </div>
        </CaliberPopover>
        <HudSeg items={[{ k: 'vendor', t: '三率考核' }, { k: 'town', t: '镇街分布' }]} value={rtab} onChange={setRtab} />
      </>} flex={1}>
      <div className="rr-scroll">
        {rtab === 'vendor'
          ? <div className="rr-table-wrap rr-vendor-table"><DataTable columns={vCols} rows={vendorRows} rowKey="vendor" /></div>
          : <div className="rr-table-wrap rr-town-table"><DataTable columns={tCols} rows={ov.data?.towns} rowKey="town" selected={f.town} onRow={r => set('town', f.town === r.town ? '' : r.town)} /></div>}
      </div>
      <div className="rr-hint" style={{ flex: 'none', marginTop: 4 }}>
        {rtab === 'vendor'
          ? '合同标准：运行≥95% / 达标≥92% / 巡检≥95%（绿达标 · 红未达标）'
          : '点击镇街可筛选右侧站点；运行率按近30日天数比统计'}
      </div>
    </HudPanel>
  </>

  const right = <>
    <HudPanel
      title={`站点列表${f.town ? ' · ' + f.town : ''}`}
      icon="list"
      ext={<div style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
        <button
          type="button"
          className="hud-btn ghost sm"
          style={{ height: 22, padding: '0 8px', fontSize: 11 }}
          disabled={exporting || (!stationRows?.length && !geoRows.length)}
          onClick={handleExportCsv}
          title="导出当前筛选范围内的农污三率明细 CSV（UTF-8 BOM）"
        >
          <Icon n="file" s={12} />{exporting ? '导出中…' : '导出三率明细 CSV'}
        </button>
        {displayTotal != null && <span className="num">{fmt(displayTotal, 0)} 座</span>}
      </div>}
      flex={0.85}
    >
      <div className="rr-bar" style={{ flexDirection: 'column', alignItems: 'stretch', gap: 6, marginBottom: 6 }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
          <div style={{ position: 'relative', flex: 1, minWidth: 0, display: 'flex', alignItems: 'center' }}>
            <Icon n="search" s={13} c="var(--hud-t3)" style={{ position: 'absolute', left: 8, pointerEvents: 'none' }} />
            <input
              type="search"
              value={kw}
              onChange={e => { setKw(e.target.value); setPage(1) }}
              placeholder="搜索站名 / 编号 / 镇村 / 工艺…"
              aria-label="搜索农污站点关键字"
              style={{
                width: '100%',
                height: 26,
                padding: kw ? '0 24px 0 26px' : '0 8px 0 26px',
                borderRadius: 6,
                border: '1px solid rgba(148, 195, 240, 0.25)',
                background: 'rgba(5, 14, 29, 0.78)',
                color: 'var(--hud-t1)',
                fontSize: 11.5,
                outline: 'none',
              }}
            />
            {kw && (
              <button
                type="button"
                onClick={() => { setKw(''); setPage(1) }}
                aria-label="清空搜索关键字"
                style={{
                  position: 'absolute', right: 4, top: '50%', transform: 'translateY(-50%)',
                  border: 'none', background: 'transparent', color: 'var(--hud-t3)',
                  cursor: 'pointer', padding: 2, display: 'inline-flex', alignItems: 'center',
                }}
              >
                <Icon n="x" s={12} />
              </button>
            )}
          </div>
          {f.town && <button type="button" className="hud-btn ghost sm" style={{ height: 26, padding: '0 8px', fontSize: 11 }} onClick={() => set('town', '')}>清除 {f.town}<Icon n="x" s={12} /></button>}
        </div>
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 4 }} role="group" aria-label="站点状态与达标快筛">
          {STATION_FILTER_ITEMS.map(item => {
            const active = quickFilter === item.k
            return <button
              key={item.k}
              type="button"
              onClick={() => { setQuickFilter(item.k); setPage(1) }}
              style={{
                height: 22,
                padding: '0 8px',
                borderRadius: 999,
                border: active ? '1px solid rgba(56, 189, 248, 0.72)' : '1px solid rgba(148, 195, 240, 0.22)',
                background: active ? 'rgba(56, 189, 248, 0.24)' : 'rgba(5, 14, 29, 0.72)',
                color: active ? '#fff' : '#9dbad6',
                fontSize: 11,
                fontWeight: active ? 600 : 400,
                cursor: 'pointer',
                whiteSpace: 'nowrap',
                lineHeight: '20px',
              }}
            >
              {item.t}
            </button>
          })}
        </div>
      </div>
      <div className="rr-scroll">
        {!isFiltered && list.error ? <div className="hud-empty">{list.error}</div>
          : !stationRows ? <div className="hud-alerts">{[0, 1, 2, 3].map(i => <div key={i} className="hud-skel" style={{ height: 38 }} />)}</div>
          : !stationRows.length ? <div className="hud-empty">无符合条件的站点</div>
          : <div className="rr-station-list">{stationRows.map(r => {
            const site = geoFor(r.id)
            const { heartbeatMeasured, displayStatus, compMeasured, compFailed } = resolveStationState(r, site)
            const statusColor = displayStatus === 'fault' ? 'red' : displayStatus === 'offline' ? 'yellow' : heartbeatMeasured ? 'green' : 'gray'
            const statusText = STATUS_NAME[displayStatus] || '待测'
            const statusTip = heartbeatMeasured
              ? `物联网心跳实测：${statusText}`
              : `台账状态：${statusText}（${site?.isDemo === true ? '演示/未接实时心跳' : '实时心跳缺测'}）`

            const compColor = compMeasured ? (site.compStatus === 'pass' ? 'green' : 'orange') : 'gray'
            const compText = compMeasured ? (site.compStatus === 'pass' ? '达标' : '超标') : '待测'
            const compTip = compMeasured ? `出水${compText}（实测/化验）` : '暂无近期实测或化验抽检（待测）'
            const isSelected = sel?.id === r.id
            const isWarn = compFailed || displayStatus === 'offline' || displayStatus === 'fault'

            return <button
              key={r.id}
              type="button"
              className={'rr-station-row' + (isSelected ? ' is-selected' : '') + (isWarn ? ' is-warn' : '')}
              onClick={() => pick(r)}
              title={`${r.code || ''} · ${r.name} · ${r.town} · ${r.capacity == null ? '缺测' : `${fmt(r.capacity, 0)} m³/d`} · ${describeMeta(site).text}`}
            >
              <HudTag c={statusColor} title={statusTip}>{statusText}</HudTag>
              <span className="rr-station-main">
                <span className="rr-station-name">{r.name}</span>
                <span className="rr-station-sub">{r.town || '--'} · {r.capacity == null ? '缺测' : `${fmt(r.capacity, 0)} m³/d`}</span>
              </span>
              <HudTag c={compColor} title={compTip}>{compText}</HudTag>
            </button>
          })}</div>}
      </div>
      {(isFiltered ? filteredStations != null : list.data) && <div className="rr-pager"><span>共 <b className="num t-cyan">{displayTotal == null ? '缺测' : fmt(displayTotal, 0)}</b> 座</span>
        <button className="hud-btn ghost sm" disabled={page <= 1} onClick={() => setPage(page - 1)}><Icon n="chevLeft" s={13} /></button>
        <span className="num">{page} / {totalPages == null ? '缺测' : totalPages}</span>
        <button className="hud-btn ghost sm" disabled={totalPages == null || page >= totalPages} onClick={() => setPage(page + 1)}><Icon n="chevRight" s={13} /></button></div>}
    </HudPanel>

    <HudPanel title={sel ? sel.name : '站点详情与 72h 过程'} icon="leaf" flex={1.28}
      ext={sel && geo.data?.some(x => x.id === sel.id && x.hasCam) && <button className="hud-btn ghost sm" onClick={() => setVideoId(sel.id)} title="打开站点视频监控"><Icon n="video" s={13} />视频</button>}>
      {sel ? <RuralDetail id={sel.id} onOpenVideo={setVideoId} onOpen3D={open3D} /> : <div className="hud-empty">正在加载首站详情…</div>}
    </HudPanel>
  </>

  // 3D owns a real foreground stage. GIS HUDs and their charts must leave the render tree.
  if (stageMode === '3d') return <div className="rr-3d-stage" style={{ position: 'fixed', top: 122, left: 16, right: 16, bottom: 'calc(var(--hud-copilot-safe-h, 60px) + 8px)', zIndex: 32, overflow: 'hidden' }} role="region" aria-label="一体化农污站三维舞台">
    <Suspense fallback={<div className="loading">农污站三维透视舱加载中…</div>}><RuralStation3D station={stationFor3D} onClose={() => setStageMode('map')} /></Suspense>
  </div>
  const stageBg = <RuralGisBg geoData={geo.data} cameraMeta={ov.data?.videoMeta} selected={sel} flySeq={flySeq} mapMode={mapMode} only={only} showCam={showCam} onPick={pick} onCamera={setVideoId} />

  const fillRatio = Number.isFinite(stormHydraulics?.pipe?.fillRatio) ? stormHydraulics.pipe.fillRatio : 0.32
  const stormRunoff = Math.max(0, Math.min(1, (fillRatio - 0.32) / 0.73))
  const eqTankLevelPct = Math.round(54 + stormRunoff * 32)
  const inflowMult = stormHydraulics?.pipe?.flowSpeedMult ?? 1
  const wetlandLoadMult = 1 + stormRunoff * 1.45
  const wetlandResponse = fillRatio > 0.76 ? '合流冲击·湿地滞留缓冲' : stormRunoff > 0.15 ? '降雨汇流·湿地负荷提升' : '晴天稳态生态净化'
  const foldedClass = panelsFolded ? ' is-folded' : ''

  return <HudStage bg={stageBg}>
    <HudCols width={392} left={panelsFolded ? null : left} right={panelsFolded ? null : right} />
    <div className={'rr-mid' + foldedClass}>
      <HudKpis>
        <HudKpi k="站点总数" icon="leaf" v={showKpi('total') == null ? '缺测' : showKpi('total')} n={0} unit={showKpi('total') == null ? undefined : '座'} sub={`规模 ${metricText(k.capacity, kMeta.capacity, 0)} m³/d · ${metricText(k.households, kMeta.households, 0)} 户`} />
        <HudKpi kind="gauge" k="正常运行率(R01)" icon="activity" v={showKpi('normalRunRate') == null ? '缺测' : showKpi('normalRunRate')} pct={showKpi('normalRunRate')} n={1} unit={showKpi('normalRunRate') == null ? undefined : '%'} ringColor={kMeta.normalRunRate?.source === 'measured' && kMeta.normalRunRate?.isDemo !== true ? 'var(--hud-ok)' : '#94a3b8'}
          sub={`近30日天数口径 · 瞬时 ${metricText(k.instantRunRate, kMeta.instantRunRate, 1, '%')}`} />
        <HudKpi kind="gauge" k="出水达标率(R01)" icon="shield" v={showKpi('compliantRate') == null ? '缺测' : showKpi('compliantRate')} pct={showKpi('compliantRate')} n={1} unit={showKpi('compliantRate') == null ? undefined : '%'} ringColor={kMeta.compliantRate?.source === 'measured' && kMeta.compliantRate?.isDemo !== true ? 'var(--hud-primary)' : '#94a3b8'}
          sub={`DB32地方标准 · 达标 ${metricText(k.compliantCount, kMeta.compliantCount, 0)}/${metricText(k.testedCount, kMeta.testedCount, 0)} 站 · 未测 ${metricText(k.untestedCount, kMeta.untestedCount, 0)} 站`} />
        <HudKpi kind="dual" k="离线与电量异常(R02)" icon="zap" n={0} glow={kMeta.powerAnomalyCount?.source === 'measured' && kMeta.powerAnomalyCount?.isDemo !== true && k.powerAnomalyCount > 0 ? 'warn' : undefined} sv={[
          { k: `离线(>24h ${metricText(k.offlineOver24h, kMeta.offlineOver24h, 0)}座)`, v: showKpi('offlineCount') == null ? '缺测' : showKpi('offlineCount'), color: kMeta.offlineCount?.source === 'measured' && kMeta.offlineCount?.isDemo !== true && k.offlineCount > 0 ? 'var(--hud-warn)' : 'var(--hud-t3)' },
          { k: '0电量疑似停机', v: showKpi('powerAnomalyCount') == null ? '缺测' : showKpi('powerAnomalyCount'), color: kMeta.powerAnomalyCount?.source === 'measured' && kMeta.powerAnomalyCount?.isDemo !== true && k.powerAnomalyCount > 0 ? '#e879f9' : 'var(--hud-t3)' },
        ]} />
        <HudKpi k="平均修复时长(R06)" icon="clock" v={showKpi('avgFixH') == null ? '缺测' : showKpi('avgFixH')} n={1} unit={showKpi('avgFixH') == null ? undefined : 'h'} color={kMeta.avgFixH?.source === 'measured' && kMeta.avgFixH?.isDemo !== true && k.avgFixH > 24 ? 'var(--hud-orange)' : undefined}
          sub={`响应 ${metricText(k.avgRespH, kMeta.avgRespH, 1, 'h')} · 视频在线 ${metricText(k.cameraOnlineRate, kMeta.cameraOnlineRate, 0, '%')}`} />
      </HudKpis>

      <div className="rr-row">
        <div className="rr-float rr-mode-bar" style={{ maxWidth: '100%', flex: '1 1 auto' }}><div className="row">
          <button className={stageMode === 'map' ? 'hud-btn ai sm' : 'hud-btn ghost sm'} onClick={() => setStageMode('map')}>宏观 GIS</button>
          <button className={stageMode === '3d' ? 'hud-btn ai sm rr-3d-btn' : 'hud-btn ghost sm rr-3d-btn'} onClick={() => open3D(sel || list.data?.list?.[0])}>🏠 一体化农污站 3D 透视</button>
          <span className="t-muted">着色</span>
          <HudSeg items={[{ k: 'status', t: '运行状态' }, { k: 'offline', t: '离线时长(R02)' }, { k: 'power', t: '实测电量(R02)' }]} value={mapMode} onChange={setMapMode} />
          <label className="rr-chk"><input type="checkbox" checked={showCam} onChange={e => setShowCam(e.target.checked)} />视频点({metricText(k.cameraTotal, kMeta.cameraTotal, 0)})</label>
          <button type="button" className={panelsFolded ? 'hud-btn ai sm' : 'hud-btn ghost sm'} onClick={() => setPanelsFolded(v => !v)} title={panelsFolded ? '展开两侧悬浮面板' : '轻量化折叠侧栏以欣赏实景 3D'}>
            <Icon n="panelToggle" s={13} />{panelsFolded ? '展开侧栏' : '收起侧栏'}
          </button>
        </div></div>
        <div className="rr-float rr-filter-bar"><div className="row">
          <HudSeg items={[{ k: '', t: '全部' }, { k: 'offline', t: '实测离线' }, { k: 'powerAnom', t: '实测0电量' }, { k: 'nonComp', t: '已测超标' }]} value={only} onChange={setOnly} />
          <CaliberPopover
            label={overviewMeta?.isDemo === true ? '演示数据 · 口径' : '数据口径'}
            badge={overviewMeta?.quality === 'stale' ? '含过期台账' : undefined}
            tone={overviewMeta?.isDemo === true ? 'warn' : 'info'}
            align="right"
            width={380}
            title="农污驾驶舱数据来源与口径溯源"
          >
            <div className="rr-caliber-pop">
              {overviewMeta?.isDemo === true && (
                <div className="rr-caliber-demo">
                  <HudTag c="orange">演示数据</HudTag>
                  <span>台账、视频与识别事件含种子演示样本；物联网实测与化验抽检单独标记</span>
                </div>
              )}
              <div className="rr-caliber-grid">
                <span><b>总览统计</b><RuralMeta meta={overviewMeta} /></span>
                <span><b>视频通道</b><RuralMeta meta={ov.data?.videoMeta} /></span>
                <span><b>识别事件</b><RuralMeta meta={ov.data?.eventMeta} /></span>
                <span><b>正常运行率</b><RuralMeta meta={kMeta.normalRunRate} /></span>
                <span><b>出水达标率</b><RuralMeta meta={kMeta.compliantRate} /></span>
                <span><b>电量异常</b><RuralMeta meta={kMeta.powerAnomalyCount} /></span>
                <span><b>平均修复时长</b><RuralMeta meta={kMeta.avgFixH} /></span>
              </div>
              {ov.data?.caliber && <div className="rr-caliber-note">{ov.data.caliber}</div>}
            </div>
          </CaliberPopover>
        </div></div>
      </div>

      <div className="rr-float rr-storm-card" role="region" aria-label="本地暴雨工况推演同步卡">
        <div className="row" style={{ justifyContent: 'space-between', gap: 8 }}>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 5, fontWeight: 600, color: 'var(--hud-t1)', fontSize: 11.5 }}>
            <Icon n="cloudRain" s={13} c="var(--hud-primary)" />
            本地暴雨工况推演（不修改实测报警口径）
          </span>
          <div style={{ display: 'inline-flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
            <HudSeg items={STORM_PRESETS.map(p => ({ k: p.key, t: p.label }))} value={stormState.preset} onChange={setStormPreset} />
            <button type="button" className={stormState.playing ? 'hud-btn ai sm' : 'hud-btn ghost sm'} style={{ height: 24, padding: '0 8px', fontSize: 11 }} onClick={toggleStormPlay}>
              {stormState.playing ? '暂停' : '演进'}
            </button>
          </div>
        </div>
        <div className="row" style={{ justifyContent: 'space-between', fontSize: 11.5, color: 'var(--hud-t2)' }}>
          <span>降雨 <b className="num t-cyan">{Math.round(stormState.rainMmH)}</b> mm/h · 历时 <b className="num">{stormState.durationH.toFixed(1)}</b>h</span>
          <span>来水汇流 <b className="num">×{inflowMult.toFixed(2)}</b></span>
          <span>调节池汇流液位 <b className="num" style={{ color: eqTankLevelPct >= 78 ? 'var(--hud-orange)' : 'var(--hud-primary)' }}>{eqTankLevelPct}%</b></span>
          <span>湿地响应 <b style={{ color: fillRatio > 0.76 ? 'var(--hud-warn)' : 'var(--hud-ok)' }}>{wetlandResponse}</b>（负荷 <b className="num">×{wetlandLoadMult.toFixed(2)}</b>）</span>
        </div>
      </div>
    </div>

    <div className={'rr-bl rr-float' + foldedClass} aria-label="地图图例"><div className="row">
      {mapMode === 'status' && <>
        <span className="rr-lg"><i className="dot" style={{ background: STATUS_COLOR.running }} />运行（实测）</span>
        <span className="rr-lg"><i className="dot" style={{ background: STATUS_COLOR.offline }} />离线（实测）</span>
        <span className="rr-lg"><i className="dot" style={{ background: '#8b9db2' }} />缺测 / 演示</span>
      </>}
      {mapMode === 'offline' && <>
        <span className="rr-lg"><i className="dot" style={{ background: '#2ee6a6' }} />在线</span>
        <span className="rr-lg"><i className="dot" style={{ background: '#fbbf24' }} />≤6h</span>
        <span className="rr-lg"><i className="dot" style={{ background: '#fb923c' }} />6–24h</span>
        <span className="rr-lg"><i className="dot" style={{ background: '#f87171' }} />&gt;24h</span>
      </>}
      {mapMode === 'power' && <>
        <span className="rr-lg"><i className="dot" style={{ background: '#2ee6a6' }} />实测电量大于0</span>
        <span className="rr-lg"><i className="dot" style={{ background: '#fbbf24' }} />实测电量为0</span>
        <span className="rr-lg"><i className="dot" style={{ background: '#8b9db2' }} />缺测 / 演示</span>
      </>}
      {mapMode === 'offline' && <span className="rr-lg"><i className="dot" style={{ background: '#8b9db2' }} />缺测 / 演示</span>}
      <span className="rr-lg"><i className="dot" style={{ border: '2px solid #ff8a3d', background: 'transparent' }} />已测出水超标</span>
      {showCam && <span className="rr-lg"><i className="dot" style={{ background: '#38bdf8', border: '2px solid #a78bfa' }} />视频通道</span>}
    </div></div>

    {sel && pop && <div className={'hud-map-popup rr-pop' + foldedClass}>
      <div className="rr-pop-h"><span>{sel.name}</span>
        <span className="rr-x" onClick={() => setPop(false)} title="关闭"><Icon n="x" s={14} /></span></div>
      <div className="rr-bar" style={{ marginBottom: 0 }}>
        {measuredFreshPoint(stationHeartbeat(selGeo))
          ? <HudTag c={stationHeartbeat(selGeo).value >= 1 ? 'green' : 'yellow'}>{stationHeartbeat(selGeo).value >= 1 ? '运行 · 实测' : '离线 · 实测'}</HudTag>
          : <HudTag c="gray">{STATUS_NAME[selGeo?.st || sel.status] || '状态缺测'}</HudTag>}
        {measuredCompliance(selGeo)
          ? <HudTag c={selGeo.compStatus === 'pass' ? 'green' : 'orange'}>{selGeo.compStatus === 'pass' ? '出水达标' : '出水超标'}</HudTag>
          : <HudTag c="gray">待测</HudTag>}
        <span className="t-muted">{sel.town} · {sel.process}</span></div>
      <RuralMeta meta={selGeo} compact />
      <button className="hud-btn ai rr-3d-btn" onClick={() => open3D(sel)}>🏠 一体化农污站 3D 透视</button>
      <HudKv cols={3} items={[
        { k: '规模', v: sel.capacity, unit: 'm³/d', n: 0 },
        { k: '服务农户', v: sel.households, unit: '户', n: 0 },
        { k: '负荷率', v: sel.loadRate, unit: '%', n: 1 },
      ]} />
    </div>}

    {videoId && <RuralVideoPopup stationId={videoId} onClose={() => setVideoId(null)} />}
  </HudStage>
}

function RuralGisBg({ geoData, cameraMeta, selected, flySeq, mapMode, only, showCam, onPick, onCamera }) {
  const m = useMap3D({ zoom: 10 })
  const { map, ml, ready } = m
  const fitted = useRef(false)
  const lastFlySeq = useRef(0)
  const callbacks = useRef({ onPick, onCamera })
  callbacks.current = { onPick, onCamera }
  const landmarks = useRef(null)

  useEffect(() => {
    if (!ready || !map) return
    const city = applyCity3DStyle(map)
    return () => city.remove()
  }, [ready, map])

  useEffect(() => {
    if (!ready || !map || !ml) return
    const pt = id => addPointLayer(map, id, {
      data: EMPTY_FC, color: ['get', 'c'], radius: ['get', 'r'],
      strokeColor: ['get', 'sc'], strokeWidth: ['get', 'sw'], opacity: id === 'rural-ok' ? 0.68 : 0.95,
    })
    pt('rural-ok'); pt('rural-bad')
    addPointLayer(map, 'rural-cam', { data: EMPTY_FC, color: ['get', 'c'], radius: 6, strokeColor: '#a78bfa', strokeWidth: 2, opacity: 0.92 })
    addPointLayer(map, 'sel-ring', { data: EMPTY_FC, color: '#ffffff', radius: 14, strokeColor: '#ffffff', strokeWidth: 2, opacity: 0 })
    const offPts = bindInteraction(map, ml, ['rural-bad', 'rural-ok'], {
      tip: feat => {
        const p = feat.properties
        const state = p.heartbeatMeasured ? (p.st === 'offline' ? '离线 · 实测' : '运行 · 实测') : p.isDemo ? '状态演示' : '状态缺测'
        const compliance = p.compStatus === 'pass' ? '出水达标 · 实测' : p.compStatus === 'fail' ? '出水超标 · 实测' : '待测'
        const offline = p.heartbeatMeasured && Number.isFinite(p.offlineH) ? fmt(p.offlineH, 1) + 'h' : '缺测'
        const energy = p.energyMeasured && Number.isFinite(p.dailyKwh) ? fmt(p.dailyKwh, 1) + ' kWh' : '缺测'
        const asOf = p.source == null || p.source === 'missing' ? '缺测' : metaTime(p.asOf)
        const source = sourceText(p.source) + (p.isDemo ? ' · 演示' : '') + ' · asOf ' + asOf
        return '<b>' + escapeHtml(p.name) + '</b>' + (p.code ? ' · ' + escapeHtml(p.code) : '') + '<br/>'
          + escapeHtml(state) + ' · ' + escapeHtml(compliance) + ' · 标准 ' + escapeHtml(p.stdLevel || 'DB32') + '<br/>'
          + '离线 ' + escapeHtml(offline) + ' · 日电 ' + escapeHtml(energy) + '<br/>'
          + '<span style="opacity:.75">' + escapeHtml(source) + '</span>'
      },
      onClick: feat => { ruralApi.detail(feat.properties.id).then(d => { if (d?.station) callbacks.current.onPick(d.station) }).catch(() => {}) },
    })
    const offCam = bindInteraction(map, ml, ['rural-cam'], {
      tip: feat => {
        const p = feat.properties
        const cameraMissing = !cameraMeta || cameraMeta.source == null || cameraMeta.source === 'missing' || cameraMeta.quality === 'missing'
        const cameraMeasured = cameraMeta?.source === 'measured' && cameraMeta?.isDemo !== true && cameraMeta?.quality === 'good'
        const status = cameraMissing ? '缺测' : cameraMeta.isDemo === true ? '演示' : cameraMeasured ? (p.camOn === true ? '在线 · 实测' : '离线 · 实测') : '缺测'
        const pending = cameraMeasured && Number.isFinite(p.camPend) && p.camPend > 0
          ? ' · 待处理事件 ' + p.camPend + ' 条' : ''
        const asOf = p.source == null || p.source === 'missing' ? '缺测' : metaTime(p.asOf)
        const source = sourceText(p.source) + (p.isDemo ? ' · 演示' : '') + ' · asOf ' + asOf
        const cameraAsOf = cameraMissing || cameraMeta?.asOf == null ? '缺测' : metaTime(cameraMeta.asOf)
        const cameraSource = sourceText(cameraMeta?.source) + (cameraMeta?.isDemo === true ? ' · 演示' : '') + ' · asOf ' + cameraAsOf
        return '<b>[视频] ' + escapeHtml(p.name) + '</b><br/>通道：' + escapeHtml(status)
          + pending + '<br/><span style="opacity:.7">站点 ' + escapeHtml(source) + '<br/>视频 ' + escapeHtml(cameraSource) + ' · 点击查看</span>'
      },
      onClick: feat => callbacks.current.onCamera(feat.properties.id),
    })
    return () => { offPts(); offCam() }
  }, [ready, map, ml, cameraMeta])

  useEffect(() => {
    if (!ready || !map || !ml || !geoData) return
    const ranked = geoData.filter(x => {
      const heartbeat = stationHeartbeat(x)
      const measuredOffline = measuredFreshPoint(heartbeat) && heartbeat.value < 1 && Number.isFinite(x.offlineH)
      const measuredFail = x.compStatus === 'fail' && measuredCompliance(x)
      return x.lng != null && x.lat != null && (measuredOffline || measuredFail)
    }).sort((a, b) => {
      const rank = x => (x.compStatus === 'fail' && measuredCompliance(x) ? 4 : 0) + (Number.isFinite(x.offlineH) && measuredFreshPoint(stationHeartbeat(x)) ? x.offlineH : 0)
      return rank(b) - rank(a)
    })
      .slice(0, 36)
      .map(x => ({ id: x.id, name: x.name, lng: x.lng, lat: x.lat, kind: 'rural', state: 'alert' }))
    if (!landmarks.current) landmarks.current = addThreeLandmarkLayer(map, ml, 'rural-lm-3d', { items: ranked })
    else landmarks.current.update(ranked)
    return () => { landmarks.current?.remove(); landmarks.current = null }
  }, [ready, map, ml, geoData])

  useEffect(() => {
    if (!ready || !map || !geoData) return
    const rows = geoData.filter(x => {
      if (x.lng == null || x.lat == null) return false
      const heartbeat = stationHeartbeat(x)
      const energy = stationEnergy(x)
      if (only === 'powerAnom') return measuredFreshPoint(energy) && energy.value === 0
      if (only === 'nonComp') return x.compStatus === 'fail' && measuredCompliance(x)
      if (only === 'offline') return measuredFreshPoint(heartbeat) && heartbeat.value < 1
      return true
    })
    const toFeat = x => {
      const heartbeat = stationHeartbeat(x)
      const energy = stationEnergy(x)
      const heartbeatMeasured = measuredFreshPoint(heartbeat)
      const energyMeasured = measuredFreshPoint(energy)
      const compMeasured = measuredCompliance(x)
      const view = {
        st: heartbeatMeasured && heartbeat.value < 1 ? 'offline' : 'running',
        heartbeatMeasured, offlineH: heartbeatMeasured && Number.isFinite(x.offlineH) ? x.offlineH : null,
        energyMeasured, dailyKwh: energyMeasured ? energy.value : null,
      }
      const color = pointColor(view, mapMode)
      const compFailed = compMeasured && x.compStatus === 'fail'
      return pointFeature(x.lng, x.lat, {
        id: x.id, ...view, compStatus: compMeasured ? x.compStatus : 'untested', name: x.name || '', code: x.code || '', stdLevel: x.stdLevel || '',
        source: x.source || 'missing', isDemo: x.isDemo === true, asOf: x.asOf == null ? null : x.asOf,
        c: color, r: pointRadius(view, mapMode), sc: compFailed ? '#ff8a3d' : color, sw: compFailed ? 2 : 1,
      })
    }
    const isHi = x => (measuredFreshPoint(stationHeartbeat(x)) && stationHeartbeat(x).value < 1) || (x.compStatus === 'fail' && measuredCompliance(x))
    setData(map, 'rural-ok', fc(rows.filter(x => !isHi(x)).map(toFeat)))
    setData(map, 'rural-bad', fc(rows.filter(isHi).map(toFeat)))
    setData(map, 'rural-cam', fc(geoData.filter(x => x.hasCam && x.lng != null && x.lat != null).map(x => pointFeature(x.lng, x.lat, {
      id: x.id, name: x.name, camOn: x.camOn, camPend: x.camPend, source: x.source, isDemo: x.isDemo, asOf: x.asOf,
      c: cameraMeta?.source === 'measured' && cameraMeta?.isDemo !== true && cameraMeta?.quality === 'good' ? (x.camOn ? '#38bdf8' : '#64748b') : '#8b9db2',
    }))))
    setVisible(map, 'rural-cam', showCam)
    if (!fitted.current && geoData.length) {
      fitted.current = true
      m.fitPoints(geoData.filter(x => x.lng != null && x.lat != null).map(x => [x.lng, x.lat]), { pad: [220, 460, 80, 460] })
    }
  }, [ready, map, geoData, cameraMeta, mapMode, only, showCam, m.fitPoints])

  useEffect(() => {
    if (!ready || !map) return
    if (!selected || selected.lat == null || selected.lng == null) { setData(map, 'sel-ring', EMPTY_FC); return }
    setData(map, 'sel-ring', fc([pointFeature(selected.lng, selected.lat, {})]))
    if (flySeq > 0 && flySeq !== lastFlySeq.current) {
      lastFlySeq.current = flySeq
      m.flyTo([selected.lng, selected.lat], Math.max(map.getZoom(), 13))
    }
  }, [selected, flySeq, ready, map, m.flyTo])

  return <Map3D m={m} className="rr-safe-map" />
}

function RuralDetail({ id, onOpenVideo, onOpen3D }) {
  const navigate = useNavigate()
  const d = useApi(() => ruralApi.detail(id), [id])
  const ser = useApi(() => ruralApi.series(id), [id])
  const [tab, setTab] = useState('series')
  const [chartMode, setChartMode] = useState('wq') // wq | flow

  const st = d.data?.station
  const rs = d.data?.runStat
  const cam = d.data?.camera
  const sd = ser.data
  const compliance = d.data?.compliance
  const heartbeat = d.data?.iotLatest?.heartbeat
  const energy = d.data?.iotLatest?.energy
  const heartbeatMeasured = measuredFreshPoint(heartbeat)
  const energyMeasured = measuredFreshPoint(energy)
  const complianceKnown = compliance?.tested === true && compliance?.source === 'measured' && compliance?.isDemo !== true && compliance?.quality !== 'missing' && compliance?.compliant != null
  const runRateMeta = d.data?.runRateMeta

  const chartOpt = useMemo(() => {
    if (!sd?.series?.some(point => point.source != null && point.source !== 'missing' && point.quality !== 'missing' && [point.flow, point.cod, point.nh3, point.tp, point.kwh].some(Number.isFinite))) return null
    const lim = sd.limits || {}
    const rows = sd.series.map(point => ({ ...point, ...Object.fromEntries(['flow', 'cod', 'nh3', 'tp', 'kwh'].map(field => [field, metricValue(point[field], point)])) }))
    const processTooltip = params => {
      const row = rows[params[0]?.dataIndex]
      if (!row) return ''
      const asOf = row.source == null || row.source === 'missing' ? null : (row.asOf ?? row.timestamp)
      return [tsHH(row.ts), sourceText(row.source) + (row.isDemo === true ? ' · 演示' : '') + ' · ' + (QUALITY_LABEL[row.quality] || '缺测') + ' · asOf ' + (asOf == null ? '缺测' : metaTime(asOf)),
        ...params.map(item => item.seriesName + '：' + (item.value == null ? '缺测' : item.value)),
      ].join('\n')
    }
    if (chartMode === 'flow') {
      return {
        animation: false,
        grid: { left: 44, right: 44, top: 28, bottom: 22 },
        legend: { textStyle: { color: '#94b2d0', fontSize: 11 }, top: 0, left: 'center' },
        tooltip: { trigger: 'axis', renderMode: 'richText', formatter: processTooltip },
        xAxis: { type: 'category', data: rows.map(r => tsHH(r.ts)), axisLabel: { color: '#7f9bb8', fontSize: 10 } },
        yAxis: [
          { type: 'value', name: 'm³/h', nameTextStyle: { color: '#7f9bb8', fontSize: 11 }, axisLabel: { color: '#7f9bb8', fontSize: 11 } },
          { type: 'value', name: 'kWh', position: 'right', splitLine: { show: false }, nameTextStyle: { color: '#7f9bb8', fontSize: 11 }, axisLabel: { color: '#7f9bb8', fontSize: 11 } },
        ],
        series: [
          { name: '处理水量', type: 'line', smooth: false, connectNulls: false, showSymbol: false, data: rows.map(r => r.flow), itemStyle: { color: '#2dd4bf' }, areaStyle: { color: 'rgba(45,212,191,0.18)' } },
          { name: '小时电耗', type: 'bar', yAxisIndex: 1, barMaxWidth: 6, data: rows.map(r => r.kwh), itemStyle: { color: '#38bdf8' } },
        ],
      }
    }
    return {
      animation: false,
      grid: { left: 42, right: 44, top: 28, bottom: 22 },
      legend: { textStyle: { color: '#94b2d0', fontSize: 11 }, top: 0, left: 'center' },
      tooltip: { trigger: 'axis', renderMode: 'richText', formatter: processTooltip },
      xAxis: { type: 'category', data: rows.map(r => tsHH(r.ts)), axisLabel: { color: '#7f9bb8', fontSize: 10 } },
      yAxis: [
        { type: 'value', name: 'COD mg/L', nameTextStyle: { color: '#7f9bb8', fontSize: 11 }, axisLabel: { color: '#7f9bb8', fontSize: 11 } },
        { type: 'value', name: '氨氮/TP', position: 'right', splitLine: { show: false }, nameTextStyle: { color: '#7f9bb8', fontSize: 11 }, axisLabel: { color: '#7f9bb8', fontSize: 11 } },
      ],
      series: [
        { name: '出水COD', type: 'line', smooth: false, connectNulls: false, showSymbol: false, data: rows.map(r => r.cod), itemStyle: { color: '#38bdf8' },
          markLine: lim.cod ? { silent: true, symbol: 'none', lineStyle: { color: '#f87171', type: 'dashed' }, label: { color: '#f87171', formatter: `COD≤${lim.cod}`, fontSize: 10 }, data: [{ yAxis: lim.cod }] } : undefined },
        { name: '氨氮', type: 'line', smooth: false, connectNulls: false, showSymbol: false, yAxisIndex: 1, data: rows.map(r => r.nh3), itemStyle: { color: '#fbbf24' } },
        { name: '总磷', type: 'line', smooth: false, connectNulls: false, showSymbol: false, yAxisIndex: 1, data: rows.map(r => r.tp), itemStyle: { color: '#a78bfa' } },
      ],
    }
  }, [sd, chartMode])

  if (d.error) return <div className="hud-empty">{d.error}</div>
  if (!st) return <div className="hud-skel" style={{ flex: 1, minHeight: 120 }} />
  const hh = (a, b) => b ? ((new Date(b) - new Date(a)) / 36e5).toFixed(1) + 'h' : '--'

  const items = tab === 'dev' ? (d.data.devices || []).map(x => ({
    id: x.id, lv: x.status === 'fault' ? 1 : x.health < 75 ? 2 : 4, tag: devTag(x.status),
    title: `${x.name} · ${x.category} · ${x.powerKw ?? x.powerKW} kW`, time: `健康 ${fmt(x.health, 1)}`,
  })) : tab === 'sample' ? (d.data.samples || []).map(x => ({
    id: x.id, lv: x.source === 'lab' ? (x.pass ? 4 : 1) : 2,
    tag: x.source === 'lab' ? (x.pass ? <HudTag c="green">合格</HudTag> : <HudTag c="red">超标</HudTag>) : <HudTag c="gray">{sampleSourceText(x.source)}</HudTag>,
    title: `${sampleSourceText(x.source)} · ${dateLabel(x.sampledAt)} · COD ${x.cod} · 氨氮 ${x.nh3} · TP ${x.tp}`,
    time: `${x.agency || '来源不明'} · asOf ${metaTime(x.asOf ?? x.sampledAt)}`,
  })) : (d.data.faults || []).map(x => ({
    id: x.id, lv: x.fixedAt ? 4 : 1, tag: x.fixedAt ? <HudTag c="green">已修复</HudTag> : <HudTag c="red">处理中</HudTag>,
    title: `${dateLabel(x.reportedAt)} · ${x.kind}`, time: `响应 ${hh(x.reportedAt, x.respondedAt)} · 修复 ${hh(x.reportedAt, x.fixedAt)}`,
  }))

  const detailStatus = heartbeatMeasured
    ? (st.status === 'fault' ? 'fault' : heartbeat.value >= 1 ? 'running' : 'offline')
    : st.status
  const detailStatusColor = detailStatus === 'fault' ? 'red' : detailStatus === 'offline' ? 'yellow' : heartbeatMeasured ? 'green' : 'gray'
  const detailStatusLabel = heartbeatMeasured
    ? (detailStatus === 'fault' ? '故障 · 实测' : detailStatus === 'offline' ? '离线 · 实测' : '运行 · 实测')
    : (STATUS_NAME[detailStatus] || '缺测')

  const wqItems = [
    { key: 'cod', label: '出水COD', limit: compliance?.codLimit ?? sd?.limits?.cod, digits: 1 },
    { key: 'nh3', label: '氨氮', limit: compliance?.nh3Limit ?? sd?.limits?.nh3, digits: 2 },
    { key: 'tp', label: '总磷', limit: compliance?.tpLimit ?? sd?.limits?.tp, digits: 2 },
  ]
  const isFaultOrOffline = detailStatus === 'fault' || detailStatus === 'offline'
  const isSampleAnomaly = !complianceKnown || compliance?.compliant === false
  const ruralSampleHref = deepLink('/biz/report/rural', { stationId: st.id }, '/drainage/rural')
  const ruralFaultHref = deepLink('/biz/report/fault', { stationId: st.id }, '/drainage/rural')

  return <>
    <div className="rr-bar">
      <HudTag c={detailStatusColor}>{detailStatusLabel}</HudTag>
      {complianceKnown ? <HudTag c={compliance.compliant ? 'green' : 'orange'}>{compliance.compliant ? '出水达标' : '出水超标'}</HudTag> : <HudTag c="gray">待测</HudTag>}
      {rs?.stdLevel && <HudTag c="cyan">{rs.stdLevel}</HudTag>}
      <span className="rr-sp" />
      <CaliberPopover label="溯源" title={`${st.name} · 测点数据溯源`} align="right" width={296}>
        <div className="rr-caliber-pop">
          <div className="rr-caliber-grid">
            <span><b>站点台账</b><RuralMeta meta={d.data.dataMeta} /></span>
            <span><b>30日运行率</b><RuralMeta meta={runRateMeta} /></span>
            <span><b>出水判定</b><RuralMeta meta={compliance} /></span>
            <span><b>心跳测点</b><RuralMeta meta={heartbeat} /></span>
            <span><b>电量测点</b><RuralMeta meta={energy} /></span>
            <span><b>72h过程</b><RuralMeta meta={sd?.dataMeta} /></span>
          </div>
          {sd?.caliber && <div className="rr-caliber-note">{sd.caliber}</div>}
        </div>
      </CaliberPopover>
      <button className="hud-btn ai sm rr-3d-btn" onClick={() => onOpen3D(st)}>🏠 3D 透视</button>
      {cam && <button className="hud-btn ai sm" onClick={() => onOpenVideo(st.id)}>
        <Icon n="video" s={12} />{cam.online ? '视频' : '视频离线'}{d.data.videoPending > 0 ? `(${d.data.videoPending})` : ''}
      </button>}
    </div>
    <div style={{ flex: 'none' }}><HudKv cols={3} items={[
      { k: '镇街 / 运维', v: `${st.town || '--'} · ${d.data.vendor || '--'}` },
      { k: '工艺模式', v: st.process || '--' },
      { k: '设计规模', v: st.capacity, unit: 'm³/d', n: 0 },
      { k: '30日运行率', v: metricText(d.data.normalRunPct, runRateMeta, 1, '%') },
      { k: '连续离线', v: heartbeatMeasured ? metricText(rs?.offlineHours, heartbeat, 1, 'h') : '缺测' },
      { k: '日电耗', v: energyMeasured ? metricText(energy.value, energy, 1, ' kWh') : '缺测' },
    ]} /></div>
    <div className="rr-wq-strip" aria-label="出水指标与限值">
      {wqItems.map(({ key, label, limit, digits }) => {
        const val = metricValue(compliance?.[key], compliance)
        const over = val != null && limit != null && val > limit
        const cls = val == null ? 'is-missing' : over ? 'is-bad' : 'is-ok'
        return <div key={key} className="rr-wq-item" title={describeMeta(compliance).text}>
          <span className="k">{label}</span>
          <span className={'v num ' + cls}>{val == null ? '缺测' : `${fmt(val, digits)} mg/L`}</span>
          {limit != null && <span className="lim">≤{limit}</span>}
        </div>
      })}
    </div>

    <div className="rr-bar" style={{ margin: '6px 0 5px' }}>
      <HudSeg items={[
        { k: 'series', t: '72h过程(R05)' },
        { k: 'dev', t: `设备 ${(d.data.devices || []).length}` },
        { k: 'sample', t: `抽检 ${(d.data.samples || []).length}` },
        { k: 'fault', t: `故障 ${(d.data.faults || []).length}` },
      ]} value={tab} onChange={setTab} />
      {tab === 'series' && <>
        <span className="rr-sp" />
        <HudSeg items={[{ k: 'wq', t: '水质' }, { k: 'flow', t: '水量电量' }]} value={chartMode} onChange={setChartMode} />
      </>}
    </div>

    {tab === 'series'
      ? (chartOpt ? <>
        <div style={{ flex: 1, minHeight: 150 }}><HudChart option={chartOpt} /></div>
        {sd?.limits && <div className="rr-hint" style={{ marginTop: 2, flex: 'none' }}>
          执行标准 {sd.limits.stdLevel}：COD≤{sd.limits.cod} · 氨氮≤{sd.limits.nh3} · 总磷≤{sd.limits.tp} mg/L
        </div>}
      </> : <div style={{ flex: 1, display: 'flex', alignItems: 'center', minHeight: 120 }}>
        <CompactEmpty title={ser.error || '72h 曲线暂无可用测点'} hint="物联网或化验测点接入后自动绘制" />
      </div>)
      : <div className="rr-scroll"><HudAlertList items={items} empty="暂无记录" /></div>}

    <div className="rr-bar" style={{ margin: '6px 0 0', gap: 8 }}>
      <a
        href={ruralSampleHref}
        className={isSampleAnomaly ? 'hud-btn ai sm' : 'hud-btn ghost sm'}
        style={{ textDecoration: 'none', height: 26, padding: '0 10px', fontSize: 11.5 }}
        onClick={e => { e.preventDefault(); e.stopPropagation(); navigate(ruralSampleHref) }}
      >
        <Icon n="flask" s={12} />去农污抽检<Icon n="arrowRight" s={12} />
      </a>
      <a
        href={ruralFaultHref}
        className={isFaultOrOffline ? 'hud-btn danger sm' : 'hud-btn ghost sm'}
        style={{ textDecoration: 'none', height: 26, padding: '0 10px', fontSize: 11.5 }}
        onClick={e => { e.preventDefault(); e.stopPropagation(); navigate(ruralFaultHref) }}
      >
        <Icon n="wrench" s={12} />登记故障工单<Icon n="arrowRight" s={12} />
      </a>
    </div>
  </>
}
