// 农村污水 T25 全景驾驶舱
// 覆盖缺口：R01 正常运行率(天数比)与 DB32 地方标准达标率；R02 离线时长与连续零电量疑似停机；
// R03 运维单位合同三率（正常运行率/出水达标率/巡检到位率）；R04 关键站视频叠加与弹窗；
// R05 单站 72h 进出水过程曲线与限值；R06 故障响应与修复时效。
import React, { Suspense, useEffect, useMemo, useRef, useState } from 'react'
import { DataTable, fmt } from '../../components/ui'
import { HudStage, HudCols, HudPanel, HudKpis, HudKpi, HudKv, HudSeg, HudTag, HudBar, HudAlertList, HudChart, HudDeepLink, Icon } from '../../components/hud'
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
const rTag = s => <HudTag c={{ running: 'green', offline: 'yellow', fault: 'red' }[s] || 'gray'}>{STATUS_NAME[s] || s}</HudTag>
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

function RuralMeta({ meta, compact = false }) {
  const missing = !meta || meta?.source == null || meta?.source === 'missing' || meta?.quality === 'missing'
  const quality = missing ? 'missing' : (meta?.quality || 'missing')
  const label = QUALITY_LABEL[quality] || '质量未知'
  const source = missing ? '缺测' : sourceText(meta?.source)
  const asOfValue = meta?.asOf ?? meta?.timestamp
  const timestamp = missing ? '缺测' : metaTime(asOfValue)
  const demo = !missing && meta?.isDemo === true
  const text = [source, demo ? '演示' : '', quality === 'stale' ? label : '', `asOf ${timestamp}`].filter(Boolean).join(' · ')
  return <span className={'rr-meta ' + quality + (compact ? ' compact' : '')} title={text}>
    {text}
  </span>
}
function RuralMetric({ row, field, unit = '' }) {
  const meta = row.metricMeta?.[field] || (field === 'runRate' ? row.runMeta : field === 'avgFixH' ? row.fixMeta : field === 'passRate' ? row.passMeta : row)
  const missing = isMissingMetric(row[field], meta)
  return <span className="rr-metric"><span className="num">{metricText(row[field], meta, 1, missing ? '' : unit)}</span><RuralMeta meta={meta} compact /></span>
}
function RuralPassMetric({ row }) {
  const meta = row.metricMeta?.passRate || row.passMeta || row
  const rateMissing = isMissingMetric(row.passRate, meta)
  const numerator = rateMissing || row.compliant == null ? '缺测' : fmt(row.compliant, 0)
  const denominator = row.testedCount == null ? '缺测' : fmt(row.testedCount, 0)
  const untested = row.untestedCount == null ? '缺测' : fmt(row.untestedCount, 0)
  return <span className="rr-metric rr-pass-metric">
    <span className="num">{rateMissing ? '缺测' : `${fmt(row.passRate, 1)}%`}</span>
    <small>{numerator}/{denominator} 站</small>
    <small>未测 {untested} 站</small>
    <RuralMeta meta={meta} compact />
  </span>
}
function RuralVendorPassMetric({ row }) {
  const meta = row.metricMeta?.passRate || row
  const rateMissing = isMissingMetric(row.passRate, meta)
  const numerator = row.compliant == null ? '缺测' : fmt(row.compliant, 0)
  const tested = row.testedStations == null ? '缺测' : fmt(row.testedStations, 0)
  const untested = row.untestedCount == null ? '缺测' : fmt(row.untestedCount, 0)
  return <span className="rr-metric rr-pass-metric">
    <span className="num">{rateMissing ? '缺测' : `${fmt(row.passRate, 1)}%`}</span>
    <small>{numerator}/{tested} 站</small>
    <small>未测 {untested} 站</small>
    <RuralMeta meta={meta} compact />
  </span>
}
const tsHH = t => { const d = new Date(t); return `${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${pad2(d.getHours())}:00` }

const pieOpt = data => ({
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
  const [page, setPage] = useState(1)
  const [sel, setSel] = useState(null)
  const [pop, setPop] = useState(false)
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
  const { state: stormState, hydraulics: stormHydraulics, setPreset: setStormPreset, togglePlay: toggleStormPlay } = useStormSim()

  const list = useApi(() => ruralApi.stations({ town: f.town, status: f.status, page, size: SIZE }), [f.town, f.status, page])
  const geoRows = Array.isArray(geo.data) ? geo.data : []
  const geoFor = id => geoRows.find(point => String(point.id) === String(id))
  const selGeo = sel ? geoFor(sel.id) : null
  const totalPages = Number.isFinite(list.data?.total) ? Math.max(1, Math.ceil(list.data.total / SIZE)) : null
  const set = (k, v) => { setF(x => ({ ...x, [k]: v })); setPage(1) }
  const pick = r => { setSel(r); setPop(true) }
  const open3D = station => { if (station) setSel(station); setStageMode('3d') }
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
    { k: 'vendor', t: '运维单位' },
    { k: 'runRate', t: '运行率', r: r => <RuralMetric row={r} field="runRate" unit="%" /> },
    { k: 'passRate', t: '达标率', r: r => <RuralVendorPassMetric row={r} /> },
    { k: 'inspectRate', t: '巡检率', r: r => <RuralMetric row={r} field="inspectRate" unit="%" /> },
    { k: 'avgFixH', t: '修复', r: r => <RuralMetric row={r} field="avgFixH" unit="h" /> },
    { k: 'allMet', t: '合同', r: r => r.source === 'missing' || r.allMet == null ? <HudTag c="gray">缺测</HudTag> : r.isDemo === true ? <HudTag c="gray">演示</HudTag> : r.allMet ? <HudTag c="green">达标</HudTag> : <HudTag c="orange">待提升</HudTag> },
  ]
  const tCols = [
    { k: 'town', t: '镇街' },
    { k: 'total', t: '站', r: r => <span className="num">{r.total}</span> },
    { k: 'runRate', t: '运行率', r: r => <RuralMetric row={r} field="runRate" unit="%" /> },
    { k: 'passRate', t: '达标率', r: r => <RuralPassMetric row={r} /> },
    { k: 'powerAnomaly', t: '电量异常', r: r => <RuralMetric row={r} field="powerAnomaly" /> },
    { k: 'avgFixH', t: '修复', r: r => <RuralMetric row={r} field="avgFixH" unit="h" /> },
  ]
  const vendorRows = Array.isArray(vendors.data?.list)
    ? [...vendors.data.list].sort((a, b) => String(a.vendor).localeCompare(String(b.vendor), 'zh-CN'))
    : []

  const anomList = (ltab2 === 'offline' ? (ov.data?.offlineTop || []) : (ov.data?.powerTop || []))
    .filter(row => row.source === 'measured' && row.isDemo !== true && row.quality === 'good')
  const anomItems = anomList.map(r => ({
    id: r.id, r,
    lv: ltab2 === 'offline' && r.offlineHours > 24 ? 1 : 2,
    tag: <>{ltab2 === 'offline' ? <HudTag c={r.offlineHours > 24 ? 'red' : 'yellow'}>{fmt(r.offlineHours, 1)}h</HudTag> : <HudTag c="ai">{fmt(r.zeroPowerDays, 0)}日0电</HudTag>}<RuralMeta meta={r} /></>,
    title: `${r.name} · ${r.town}`,
    time: ltab2 === 'offline' ? '心跳实测' : `日电 ${metricText(r.dailyKwh, r, 1, ' kWh')}`,
  }))

  const listItems = list.data ? list.data.list.map(r => {
    const site = geoFor(r.id)
    const heartbeat = stationHeartbeat(site)
    const heartbeatMeasured = measuredFreshPoint(heartbeat)
    const actualStatus = heartbeatMeasured ? (heartbeat.value >= 1 ? 'running' : 'offline') : null
    const compFailed = site?.compStatus === 'fail' && measuredCompliance(site)
    const statusTag = heartbeatMeasured
      ? <HudTag c={actualStatus === 'offline' ? 'yellow' : 'green'}>{actualStatus === 'offline' ? '离线 · 实测' : '运行 · 实测'}</HudTag>
      : <HudTag c="gray">{site?.isDemo === true ? '状态演示' : '状态缺测'}</HudTag>
    const complianceTag = measuredCompliance(site)
      ? <HudTag c={site.compStatus === 'pass' ? 'green' : 'orange'}>{site.compStatus === 'pass' ? '出水达标' : '出水超标'}</HudTag>
      : <HudTag c="gray">达标缺测</HudTag>
    return {
      id: r.id, r, lv: compFailed || actualStatus === 'offline' ? 2 : 4,
      tag: <>{statusTag}{complianceTag}</>,
      title: `${r.code} · ${r.name} · ${r.town} · ${r.capacity} m³/d`,
      time: <RuralMeta meta={site} />,
    }
  }) : null

  const left = <>
    <HudPanel title="运行 · 标准 · 修复时效" icon="activity" style={{ flex: 'none', height: ltab1 === 'sla' ? 300 : 218 }}
      ext={<HudSeg items={[{ k: 'status', t: '状态' }, { k: 'std', t: '地方标准' }, { k: 'sla', t: '修复时效' }]} value={ltab1} onChange={setLtab1} />}>
      {ltab1 === 'status' && (stO ? <><RuralMeta meta={overviewMeta} /><HudChart option={stO} /></> : <div className="hud-empty">{ov.error || (ov.data ? '运行统计缺测' : '加载运行统计…')}</div>)}
      {ltab1 === 'std' && <div className="rr-scroll">
        {(ov.data?.byStd || []).map(x => <div key={x.level} className="rr-std-row">
          <div><b>{x.level}</b> <span className="rr-hint">({x.total}座 · {x.rule})</span></div>
          <RuralPassMetric row={x} />
        </div>)}
        <div className="rr-hint">依据 DB32/3462-2020 江苏省农污排放标准按规模分档判定</div>
      </div>}
      {ltab1 === 'sla' && <>
        <div className="rr-sla-tools">
          <span title={sla.data?.caliber}>已修复 {fmt(sla.data?.kpi?.completed, 0)} 起 · 未恢复并剔除 {fmt(metricValue(sla.data?.kpi?.openExcluded, sla.data?.kpiMeta?.openExcluded), 0)} 起</span>
          <RuralMeta meta={sla.data?.dataMeta} compact />
          <HudSeg items={[{ k: 'kind', t: '按故障类型' }, { k: 'vendor', t: '按运维单位' }, { k: 'trend', t: '月趋势' }]} value={slaView} onChange={setSlaView} />
          {slaView === 'trend' && <select className="rr-sla-select" aria-label="选择月趋势分组" value={slaTrend} onChange={e => setSlaTrend(e.target.value)}>
            <option value="all">全体工单</option>
            {(sla.data?.byKind || []).map(row => <option key={'kind:' + row.kind} value={'kind:' + row.kind}>故障类型 · {row.kind}</option>)}
            {(sla.data?.byVendor || []).map(row => <option key={'vendor:' + row.vendor} value={'vendor:' + row.vendor}>运维单位 · {row.vendor}</option>)}
          </select>}
        </div>
        {slaO ? <HudChart option={slaO} /> : <div className="hud-empty">{sla.error || (sla.data ? '暂无已恢复工单时长样本' : '加载故障复盘…')}</div>}
      </>}
    </HudPanel>

    <HudPanel title={ltab2 === 'offline' ? '连续离线 Top10（R02）' : '零电量疑似停机（R02）'} icon="zap" style={{ flex: 'none', height: 210 }}
      ext={<HudSeg items={[{ k: 'offline', t: '离线时长' }, { k: 'power', t: '零电量停机' }]} value={ltab2} onChange={setLtab2} />}>
      <div className="rr-scroll">
        <HudAlertList items={anomItems} empty={overviewMeta?.quality === 'missing' ? '统计缺测，无法判定站点异常' : overviewMeta?.quality === 'stale' ? '统计已过期，暂无可确认的当前异常' : ltab2 === 'offline' ? '暂无可确认的实测离线记录' : '暂无可确认的实测0电量记录'}
          onItem={a => ruralApi.detail(a.id).then(d => { if (d?.station) pick(d.station) }).catch(() => {})} />
      </div>
    </HudPanel>

    <HudPanel title={rtab === 'vendor' ? '运维单位三率考核（R03）' : '镇街运行与达标（R01）'} icon={rtab === 'vendor' ? 'users' : 'map'}
      ext={<HudSeg items={[{ k: 'vendor', t: '三率考核' }, { k: 'town', t: '镇街分布' }]} value={rtab} onChange={setRtab} />} flex={1}>
      <div className="rr-scroll">
        {rtab === 'vendor'
          ? <DataTable columns={vCols} rows={vendorRows} rowKey="vendor" />
          : <DataTable columns={tCols} rows={ov.data?.towns} rowKey="town" selected={f.town} onRow={r => set('town', f.town === r.town ? '' : r.town)} />}
      </div>
      <div className="rr-hint" style={{ flex: 'none', marginTop: 4 }}>
        {rtab === 'vendor'
          ? '三率按外委合同（运行≥95%/达标≥92%/巡检≥95%）对比；正式考核见业务系统'
          : '点击镇街可筛选右侧站点；运行率按近30日天数比统计'}
      </div>
    </HudPanel>
  </>

  const right = <>
    <HudPanel title={`站点列表${f.town ? ' · ' + f.town : ''}`} icon="list" ext={list.data && <span className="num">{fmt(list.data.total, 0)} 座</span>} flex={0.9}>
      <div className="rr-bar">
        <HudSeg items={[{ k: '', t: '全部' }, { k: 'running', t: '运行' }, { k: 'offline', t: '离线' }, { k: 'fault', t: '故障' }]}
          value={f.status} onChange={v => set('status', v)} />
        {f.town && <button className="hud-btn ghost sm" onClick={() => set('town', '')}>清除 {f.town}<Icon n="x" s={12} /></button>}
      </div>
      <div className="rr-scroll">
        {list.error ? <div className="hud-empty">{list.error}</div>
          : <HudAlertList items={listItems} onItem={a => pick(a.r)} empty="无符合条件的站点" />}
      </div>
      {list.data && <div className="rr-pager"><span>共 <b className="num t-cyan">{list.data.total == null ? '缺测' : fmt(list.data.total, 0)}</b> 座</span>
        <button className="hud-btn ghost sm" disabled={page <= 1} onClick={() => setPage(page - 1)}><Icon n="chevLeft" s={13} /></button>
        <span className="num">{page} / {totalPages == null ? '缺测' : totalPages}</span>
        <button className="hud-btn ghost sm" disabled={totalPages == null || page >= totalPages} onClick={() => setPage(page + 1)}><Icon n="chevRight" s={13} /></button></div>}
    </HudPanel>

    <HudPanel title={sel ? sel.name : '站点详情与 72h 过程'} icon="leaf" flex={sel ? 1.35 : undefined} style={sel ? undefined : { flex: 'none', height: 96 }}
      ext={sel && geo.data?.some(x => x.id === sel.id && x.hasCam) && <button className="hud-btn ghost sm" onClick={() => setVideoId(sel.id)} title="打开站点视频监控"><Icon n="video" s={13} />视频</button>}>
      {sel ? <RuralDetail id={sel.id} onOpenVideo={setVideoId} onOpen3D={open3D} /> : <div className="hud-empty">请在地图或列表中选择农污站点</div>}
    </HudPanel>
  </>

  // 3D owns a real foreground stage. GIS HUDs and their charts must leave the render tree.
  if (stageMode === '3d') return <div className="rr-3d-stage" style={{ position: 'fixed', inset: '122px 16px 68px', zIndex: 32, overflow: 'hidden' }} role="region" aria-label="一体化农污站三维舞台">
    <Suspense fallback={<div className="loading">农污站三维透视舱加载中…</div>}><RuralStation3D station={stationFor3D} onClose={() => setStageMode('map')} /></Suspense>
  </div>
  const stageBg = <RuralGisBg geoData={geo.data} cameraMeta={ov.data?.videoMeta} selected={sel} mapMode={mapMode} only={only} showCam={showCam} onPick={pick} onCamera={setVideoId} />

  const fillRatio = Number.isFinite(stormHydraulics?.pipe?.fillRatio) ? stormHydraulics.pipe.fillRatio : 0.32
  const stormRunoff = Math.max(0, Math.min(1, (fillRatio - 0.32) / 0.73))
  const eqTankLevelPct = Math.round(54 + stormRunoff * 32)
  const inflowMult = stormHydraulics?.pipe?.flowSpeedMult ?? 1
  const wetlandLoadMult = 1 + stormRunoff * 1.45
  const wetlandResponse = fillRatio > 0.76 ? '合流冲击·湿地滞留缓冲' : stormRunoff > 0.15 ? '降雨汇流·湿地负荷提升' : '晴天稳态生态净化'
  const midStyle = panelsFolded ? { left: 20, right: 20, maxWidth: 1180, margin: '0 auto' } : { left: 428, right: 428 }
  const blStyle = panelsFolded
    ? { left: 20, maxWidth: sel && pop ? 'calc(100% - 356px)' : 'calc(100% - 40px)' }
    : { left: 428, maxWidth: sel && pop ? 'calc(100% - 1168px)' : 'calc(100% - 856px)' }
  const popStyle = { right: panelsFolded ? 20 : 428, maxHeight: 'calc(100% - 370px)' }

  return <HudStage bg={stageBg}>
    <HudCols width={392} left={panelsFolded ? null : left} right={panelsFolded ? null : right} />
    <div className="rr-mid" style={midStyle}>
      <div className="rr-demo-banner" role="status" aria-label="数据来源">
        {overviewMeta?.isDemo === true && <HudTag c="orange">演示数据</HudTag>}
        <span>统计 <RuralMeta meta={overviewMeta} /></span>
        <span>视频 <RuralMeta meta={ov.data?.videoMeta} /></span>
        <span>事件 <RuralMeta meta={ov.data?.eventMeta} /></span>
      </div>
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
      <div className="rr-kpi-meta" aria-label="指标数据质量">
        <span>运行率 <RuralMeta meta={kMeta.normalRunRate} compact /></span>
        <span>达标率 <RuralMeta meta={kMeta.compliantRate} compact /></span>
        <span>电量异常 <RuralMeta meta={kMeta.powerAnomalyCount} compact /></span>
        <span>修复时长 <RuralMeta meta={kMeta.avgFixH} compact /></span>
      </div>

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
        <div className="rr-float"><div className="row">
          <HudSeg items={[{ k: '', t: '全部' }, { k: 'offline', t: '实测离线' }, { k: 'powerAnom', t: '实测0电量' }, { k: 'nonComp', t: '已测超标' }]} value={only} onChange={setOnly} />
        </div></div>
      </div>

      <div className="rr-float" role="region" aria-label="本地暴雨工况推演同步卡" style={{ padding: '6px 10px', gap: 5 }}>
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

    <div className="rr-bl rr-float" style={blStyle} aria-label="地图图例"><div className="row">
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

    {sel && pop && <div className="hud-map-popup rr-pop" style={popStyle}>
      <div className="rr-pop-h"><span>{sel.name}</span>
        <span className="rr-x" onClick={() => setPop(false)} title="关闭"><Icon n="x" s={14} /></span></div>
      <div className="rr-bar" style={{ marginBottom: 0 }}>
        {measuredFreshPoint(stationHeartbeat(selGeo))
          ? <HudTag c={stationHeartbeat(selGeo).value >= 1 ? 'green' : 'yellow'}>{stationHeartbeat(selGeo).value >= 1 ? '运行 · 实测' : '离线 · 实测'}</HudTag>
          : <HudTag c="gray">状态缺测</HudTag>}
        {measuredCompliance(selGeo)
          ? <HudTag c={selGeo.compStatus === 'pass' ? 'green' : 'orange'}>{selGeo.compStatus === 'pass' ? '出水达标' : '出水超标'}</HudTag>
          : <HudTag c="gray">达标缺测</HudTag>}
        <span className="t-muted">{sel.town} · {sel.process}</span></div>
      <RuralMeta meta={selGeo} />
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

function RuralGisBg({ geoData, cameraMeta, selected, mapMode, only, showCam, onPick, onCamera }) {
  const m = useMap3D({ zoom: 10 })
  const { map, ml, ready } = m
  const fitted = useRef(false)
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
        const compliance = p.compStatus === 'pass' ? '出水达标 · 实测' : p.compStatus === 'fail' ? '出水超标 · 实测' : '达标缺测'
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
    m.flyTo([selected.lng, selected.lat], Math.max(map.getZoom(), 13))
  }, [selected, ready, map, m.flyTo])

  return <Map3D m={m} className="rr-safe-map" />
}

function RuralDetail({ id, onOpenVideo, onOpen3D }) {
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
        grid: { left: 44, right: 44, top: 30, bottom: 24 },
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
      grid: { left: 42, right: 44, top: 30, bottom: 24 },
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

  return <>
    <div className="rr-bar">
      {heartbeatMeasured
        ? <HudTag c={heartbeat.value >= 1 ? 'green' : 'yellow'}>{heartbeat.value >= 1 ? '运行 · 实测' : '离线 · 实测'}</HudTag>
        : <HudTag c="gray">{d.data.dataMeta?.isDemo === true ? '状态演示' : '状态缺测'}</HudTag>}
      {complianceKnown ? <HudTag c={compliance.compliant ? 'green' : 'orange'}>{compliance.compliant ? '出水达标' : '出水超标'}</HudTag> : <HudTag c="gray">达标缺测 · 未测站</HudTag>}
      {rs?.stdLevel && <HudTag c="cyan">{rs.stdLevel}</HudTag>}
      {rs?.powerAnomaly && <HudTag c="gray">0电量台账 · 演示</HudTag>}
      <span className="rr-sp" />
      <button className="hud-btn ai sm rr-3d-btn" onClick={() => onOpen3D(st)}>🏠 一体化农污站 3D 透视</button>
      {cam && <button className="hud-btn ai sm" onClick={() => onOpenVideo(st.id)}>
        <Icon n="video" s={12} />{cam.online ? '实时视频' : '视频离线'}{d.data.videoPending > 0 ? `(${d.data.videoPending})` : ''}
      </button>}
    </div>
    <div style={{ flex: 'none' }}><HudKv cols={3} items={[
      { k: '镇街 / 运维', v: `${st.town}` },
      { k: '30日运行率', v: metricText(d.data.normalRunPct, runRateMeta, 1, '%') },
      { k: '连续离线（实测）', v: heartbeatMeasured ? metricText(rs?.offlineHours, heartbeat, 1, 'h') : '缺测' },
      { k: '电量（实测）', v: energyMeasured ? metricText(energy.value, energy, 1, 'kWh') : '缺测' },
      { k: '设计规模', v: st.capacity, unit: 'm³/d', n: 0 },
      { k: '工艺', v: st.process },
    ]} /></div>
    <div className="rr-station-meta" aria-label="站点数据来源">
      <span>站点 <RuralMeta meta={d.data.dataMeta} /></span>
      <span>运行率 <RuralMeta meta={runRateMeta} /></span>
      <span>出水判定 <RuralMeta meta={compliance} /></span>
      <span>心跳 <RuralMeta meta={heartbeat} /></span>
      <span>电量 <RuralMeta meta={energy} /></span>
    </div>
    <div className="rr-compliance-values" aria-label="出水最新值">
      {['cod', 'nh3', 'tp'].map(field => {
        const point = compliance
        const labels = { cod: 'COD', nh3: '氨氮', tp: '总磷' }
        return <span key={field}><b>{labels[field]}</b> {metricText(point?.[field], point, 2, ' mg/L')} <RuralMeta meta={point} compact /></span>
      })}
    </div>

    <div className="rr-bar" style={{ margin: '8px 0 6px' }}>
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
        <div className="rr-series-meta"><RuralMeta meta={sd?.dataMeta} /> <span>{sd?.caliber}</span></div>
        <div style={{ flex: 1, minHeight: 0 }}><HudChart option={chartOpt} /></div>
        {sd?.limits && <div className="rr-hint" style={{ marginTop: 2 }}>
          执行标准 {sd.limits.stdLevel}：COD≤{sd.limits.cod} · 氨氮≤{sd.limits.nh3} · 总磷≤{sd.limits.tp} mg/L
        </div>}
      </> : <div className="hud-empty">{ser.error || (sd ? <>72h 曲线无可用测点 <RuralMeta meta={sd.dataMeta} /></> : '加载 72h 过程曲线…')}</div>)
      : <div className="rr-scroll"><HudAlertList items={items} empty="暂无记录" /></div>}

    <div className="rr-bar" style={{ margin: '6px 0 0', gap: 14 }}>
      <HudDeepLink to="/biz/report/rural" params={{ id: st.id }} inline>农污抽检登记</HudDeepLink>
      <HudDeepLink to="/biz/report/fault" params={{ id: st.id }} inline>故障登记</HudDeepLink>
    </div>
  </>
}
