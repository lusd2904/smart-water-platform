// 管网一张图辅助面板与弹窗组件（N01-N08、X35、X38、X39）
import React, { useMemo } from 'react'
import { fmt } from '../../../components/ui'
import { HudKv, HudTag, HudAlertList, HudChart, HudRankBar, HudDeepLink, Icon } from '../../../components/hud'
import { CaliberNote, KIND_NET } from '../common'
import { MANHOLE_STATUS } from '../geo3d'

export const RISK_FILTER_OPTS = [
  ['all', '全部'],
  ['high', '高风险'],
  ['defect', '病害隐患'],
  ['normal', '低中风险'],
]

export const isHighRiskOrDefectSeg = seg => {
  if (!seg) return false
  const risk = Number(seg.risk)
  const cctv = Number(seg.cctvGrade)
  const silt = Number(seg.siltRatio)
  return (Number.isFinite(risk) && risk >= 70)
    || (Number.isFinite(cctv) && cctv >= 3)
    || (Number.isFinite(silt) && silt >= 20)
    || Boolean(seg.defect)
    || Boolean(seg.typeLabel)
    || seg.riGrade === 'III'
    || seg.riGrade === 'IV'
}

export const segRiskGrade = seg => {
  const risk = Number(seg?.risk)
  const cctv = Number(seg?.cctvGrade)
  const silt = Number(seg?.siltRatio)
  if ((Number.isFinite(risk) && risk >= 85) || (Number.isFinite(cctv) && cctv >= 4) || seg?.riGrade === 'IV') {
    return { key: 'high', label: '高风险', tag: 'red' }
  }
  if ((Number.isFinite(risk) && risk >= 70) || (Number.isFinite(cctv) && cctv >= 3) || (Number.isFinite(silt) && silt >= 20) || Boolean(seg?.defect) || Boolean(seg?.typeLabel) || seg?.riGrade === 'III') {
    return { key: 'defect', label: '病害隐患', tag: 'orange' }
  }
  if (Number.isFinite(risk) && risk >= 40) return { key: 'medium', label: '中风险', tag: 'yellow' }
  if (Number.isFinite(risk)) return { key: 'low', label: '低风险', tag: 'green' }
  return { key: 'unknown', label: '--', tag: 'gray' }
}

export const matchesSegRiskFilter = (seg, filterKey) => {
  if (filterKey === 'all') return true
  if (filterKey === 'high') return segRiskGrade(seg).key === 'high'
  if (filterKey === 'defect') return isHighRiskOrDefectSeg(seg)
  if (filterKey === 'normal') return !isHighRiskOrDefectSeg(seg)
  return true
}

export const matchesSegQuery = (seg, query, zoneMap) => {
  const q = String(query || '').trim().toLowerCase()
  if (!q) return true
  const zone = zoneMap?.get(String(seg.zoneId))
  const zoneName = zone?.zone || zone?.name || ''
  const kindName = KIND_NET[seg.kind] || seg.kind || ''
  const dia = Number(seg.diameter)
  const haystack = [
    seg.code, seg.road, seg.name, seg.material, seg.defect, seg.kind, kindName,
    zoneName, Number.isFinite(dia) && dia > 0 ? `dn${dia} ${dia}` : '',
  ].filter(Boolean).join(' ').toLowerCase()
  const tokens = q.split(/\s+/).filter(Boolean)
  return tokens.every(tok => {
    const geMatch = tok.match(/^(?:dn)?(?:>=|≥)(\d+)$/)
    if (geMatch) return Number.isFinite(dia) && dia >= Number(geMatch[1])
    const leMatch = tok.match(/^(?:dn)?(?:<=|≤)(\d+)$/)
    if (leMatch) return Number.isFinite(dia) && dia <= Number(leMatch[1])
    return haystack.includes(tok)
  })
}

export function buildPipeWorkParams(seg = {}, extra = {}) {
  const grade = segRiskGrade(seg)
  const pipeName = [seg.code, seg.road, seg.diameter ? `DN${seg.diameter}` : ''].filter(Boolean).join(' · ')
  const defectDesc = extra.defect || seg.defect || seg.typeLabel
    || (Number(seg.cctvGrade) >= 3 ? `CCTV ${seg.cctvGrade}级` : '')
    || (Number(seg.siltRatio) >= 20 ? `淤积 ${fmt(seg.siltRatio, 0)}%` : '')
  return {
    tab: 'todo',
    sector: 'drainage',
    plantId: seg.plantId,
    segmentId: seg.id || seg.segmentId,
    pipeCode: seg.code,
    pipeName: pipeName || undefined,
    road: seg.road,
    diameter: seg.diameter,
    risk: seg.risk != null && Number.isFinite(Number(seg.risk)) ? Math.round(Number(seg.risk)) : undefined,
    riskLevel: grade.label !== '--' ? grade.label : undefined,
    defect: defectDesc || undefined,
    kw: seg.code || seg.road,
    ...extra,
  }
}

export function PipeWorkLink({ seg, extra, label = '派单/查单' }) {
  return <HudDeepLink inline to="/biz/work" params={buildPipeWorkParams(seg, extra)} style={{ fontSize: 11 }}>{label}</HudDeepLink>
}

export const csvCell = value => {
  if (value == null || value === '' || (typeof value === 'number' && !Number.isFinite(value))) return '--'
  const text = String(value)
  return /[",\r\n]/.test(text) ? `"${text.replace(/"/g, '""')}"` : text
}

const csvNum = (value, digits = 2, { positiveOnly = false } = {}) => {
  if (value == null || typeof value === 'boolean' || value === '') return '--'
  const n = Number(value)
  if (!Number.isFinite(n) || (positiveOnly && n <= 0)) return '--'
  return digits === 0 ? String(Math.round(n)) : n.toFixed(digits)
}

const pickFiniteNum = (obj, keys) => {
  if (!obj) return null
  for (const k of keys) {
    const v = obj[k]
    if (v != null && typeof v !== 'boolean' && v !== '' && Number.isFinite(Number(v))) return Number(v)
  }
  return null
}

export function exportNetworkInventoryCsv({ segments = [], manholes = [], allManholes = [], zoneMap = new Map(), sensorList = [] }) {
  const manholeById = new Map()
  for (const m of [...allManholes, ...manholes]) {
    if (m?.id != null && !manholeById.has(String(m.id))) manholeById.set(String(m.id), m)
  }
  const sensorBySegId = new Map()
  const sensorByMhId = new Map()
  for (const s of sensorList) {
    if (s?.segmentId != null && !sensorBySegId.has(String(s.segmentId))) sensorBySegId.set(String(s.segmentId), s)
    if (s?.manholeId != null && !sensorByMhId.has(String(s.manholeId))) sensorByMhId.set(String(s.manholeId), s)
  }

  const headers = ['类型', '管段/检查井编号', '所属片区', '管网分类', '道路/位置', '管径(mm)', '管长(m)', '材质', '埋深(m)', '高程(m)', '水位(m)', '充满度(%)', '风险评分', '风险等级', '健康状态']
  const rows = []

  for (const s of segments) {
    const zone = zoneMap.get(String(s.zoneId))
    const zoneName = zone?.zone || zone?.name || (s.zoneId ? `片区#${s.zoneId}` : '--')
    const upMh = s.upId != null ? manholeById.get(String(s.upId)) : null
    const downMh = s.downId != null ? manholeById.get(String(s.downId)) : null
    const depths = [s.depthM, s.depth, upMh?.depth, downMh?.depth].map(Number).filter(v => Number.isFinite(v) && v > 0)
    const depthVal = depths.length ? depths.reduce((a, b) => a + b, 0) / depths.length : null
    const elevs = [s.groundElevation, s.groundEl, upMh?.groundEl, downMh?.groundEl].map(Number).filter(v => Number.isFinite(v))
    const elevVal = elevs.length ? elevs.reduce((a, b) => a + b, 0) / elevs.length : null
    const sensor = s.id != null ? sensorBySegId.get(String(s.id)) : null
    const waterVal = pickFiniteNum(s, ['waterLevel', 'waterEl']) ?? pickFiniteNum(sensor?.metrics, ['waterLevelM', 'waterEl', 'levelM', 'level'])
    const fullnessVal = pickFiniteNum(s, ['fullnessPct'])
      ?? pickFiniteNum(sensor?.metrics, ['fullnessPct'])
      ?? (pickFiniteNum(sensor?.metrics, ['fullness']) != null ? pickFiniteNum(sensor?.metrics, ['fullness']) * 100 : null)
    const grade = segRiskGrade(s)
    const healthParts = []
    if (Number(s.cctvGrade) > 0) healthParts.push(`CCTV ${s.cctvGrade}级`)
    if (s.defect) healthParts.push(s.defect)
    if (Number(s.siltRatio) > 0) healthParts.push(`淤积${Math.round(Number(s.siltRatio))}%`)
    if (zone?.grade) healthParts.push(`片区${zone.grade}级`)
    if (!healthParts.length && Number.isFinite(Number(s.risk))) {
      healthParts.push(Number(s.risk) >= 70 ? '隐患待查' : '运行正常')
    }
    rows.push([
      '管段',
      s.code || '--',
      zoneName,
      KIND_NET[s.kind] ? `${KIND_NET[s.kind]}管` : (s.kind || '--'),
      s.road || '--',
      csvNum(s.diameter, 0, { positiveOnly: true }),
      csvNum(s.length, 1, { positiveOnly: true }),
      s.material || '--',
      csvNum(depthVal, 2, { positiveOnly: true }),
      csvNum(elevVal, 2),
      csvNum(waterVal, 2),
      csvNum(fullnessVal, 0),
      csvNum(s.risk, 0),
      grade.label,
      healthParts.length ? healthParts.join(' / ') : '--',
    ])
  }

  for (const m of manholes) {
    const zone = zoneMap.get(String(m.zoneId))
    const zoneName = zone?.zone || zone?.name || (m.zoneId ? `片区#${m.zoneId}` : '--')
    const sensor = m.id != null ? sensorByMhId.get(String(m.id)) : null
    const waterVal = pickFiniteNum(m, ['waterLevel', 'waterEl']) ?? pickFiniteNum(sensor?.metrics, ['waterLevelM', 'waterEl', 'levelM', 'level'])
    const fullnessVal = pickFiniteNum(m, ['fullnessPct'])
      ?? pickFiniteNum(sensor?.metrics, ['fullnessPct'])
      ?? (pickFiniteNum(sensor?.metrics, ['fullness']) != null ? pickFiniteNum(sensor?.metrics, ['fullness']) * 100 : null)
    const mhRisk = m.status === 'missing_cover' || m.status === 'damaged' ? '高风险' : m.status === 'silted' ? '病害隐患' : m.status === 'normal' ? '低风险' : '--'
    const mhStatusText = MANHOLE_STATUS[m.status] || m.status || '--'
    const healthText = zone?.grade && mhStatusText !== '--' ? `${mhStatusText} / 片区${zone.grade}级` : mhStatusText
    rows.push([
      '检查井',
      m.code || '--',
      zoneName,
      KIND_NET[m.kind] ? `${KIND_NET[m.kind]}井` : (m.kind || '--'),
      m.road || '--',
      '--',
      '--',
      m.material || '--',
      csvNum(m.depth, 2, { positiveOnly: true }),
      csvNum(m.groundEl, 2),
      csvNum(waterVal, 2),
      csvNum(fullnessVal, 0),
      '--',
      mhRisk,
      healthText,
    ])
  }

  const lines = [headers.map(csvCell).join(','), ...rows.map(r => r.map(csvCell).join(','))]
  const blob = new Blob(['\uFEFF' + lines.join('\r\n')], { type: 'text/csv;charset=utf-8;' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  const day = new Date().toISOString().slice(0, 10)
  link.href = url
  link.download = `排水管网及检查井清单_${day}.csv`
  document.body.appendChild(link)
  link.click()
  link.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
  return { segmentCount: segments.length, manholeCount: manholes.length, totalCount: rows.length }
}

const RI_TAG = { IV: 'red', III: 'orange', II: 'yellow', I: 'green' }
const CC_TAG = { 待整改: 'red', 整改中: 'orange', 已销号: 'green' }
const RANK_COLORS = ['#38bdf8', '#2ee6a6', '#fbbf24', '#fb923c', '#f87171']
const chartBase = { animation: false, grid: { left: 42, right: 14, top: 18, bottom: 30, containLabel: true }, tooltip: { trigger: 'axis' } }
const gradeOrder = ['A', 'B', 'C', 'D']
const diameterBands = [
  { label: 'DN300–400', min: 300, max: 400 }, { label: 'DN500–800', min: 500, max: 800 },
  { label: 'DN900–1200', min: 900, max: 1200 }, { label: 'DN1400–1800', min: 1400, max: 1800 },
  { label: 'DN2000–2400', min: 2000, max: 2400 },
]
const axisLabel = { color: '#8ba4be', fontSize: 9, hideOverlap: true }

export function NetHealthChart({ health }) {
  const zones = health?.zones || []
  if (!zones.length) return null
  const counts = gradeOrder.map(grade => zones.filter(zone => zone.grade === grade).length)
  const option = { ...chartBase, grid: { ...chartBase.grid, left: 30, right: 10, top: 12, bottom: 22 },
    xAxis: { type: 'category', data: gradeOrder, axisLabel, axisLine: { lineStyle: { color: '#52677f' } } },
    yAxis: { type: 'value', minInterval: 1, axisLabel, splitLine: { lineStyle: { color: 'rgba(148,195,240,.12)' } } },
    series: [{ name: '片区数', type: 'bar', barMaxWidth: 24, data: counts.map((value, i) => ({ value, itemStyle: { color: ['#2ee6a6', '#38bdf8', '#fbbf24', '#f87171'][i] } })) }] }
  return <div style={{ height: 94, flex: 'none', marginBottom: 6 }}><HudChart option={option} /></div>
}

// 左上：CCTV RI/MI(N05) / 结构诊断(N01+X35) / 管网压力(X38)
export function NetTopDetail({ tab, analysis, diagnose, onFocusSeg, onFocusPoint }) {
  if (tab === 'cctv') {
    const cc = analysis?.cctv
    if (!cc) return <div className="hud-skel" style={{ height: 150 }} />
    return <div className="drh-scroll" style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
      <HudKv cols={4} items={[
        { k: '缺陷段', v: cc.defectTotal, unit: '段', n: 0 },
        { k: '结构性', v: cc.categories?.['结构性'] || 0, unit: '段', n: 0, color: 'var(--hud-orange)' },
        { k: '功能性', v: cc.categories?.['功能性'] || 0, unit: '段', n: 0, color: 'var(--hud-primary)' },
        { k: 'RI IV级', v: cc.riGrades?.IV || 0, unit: '段', n: 0, color: 'var(--hud-danger)' },
      ]} />
      <div className="drh-bar" style={{ marginBottom: 2 }}>
        {['IV', 'III', 'II', 'I'].map(g => <HudTag key={g} c={RI_TAG[g]}>RI {g}: {cc.riGrades?.[g] || 0}</HudTag>)}
      </div>
      <div className="drh-bar" style={{ marginBottom: 2 }}>
        {['IV', 'III', 'II', 'I'].map(g => <HudTag key={g} c={RI_TAG[g]}>MI {g}: {cc.miGrades?.[g] || 0}</HudTag>)}
      </div>
      <HudAlertList items={(cc.topItems || []).slice(0, 12).map(s => ({
        id: s.id, s, lv: s.riGrade === 'IV' ? 1 : s.riGrade === 'III' ? 2 : 3,
        tag: <HudTag c={RI_TAG[s.riGrade] || 'gray'}>RI {s.ri}</HudTag>,
        title: `${s.code} · ${s.road} · ${s.defectCode || ''}${s.defect || ''} · MI ${s.mi}(${s.miGrade})`,
        time: `DN${s.diameter}`,
      }))} onItem={a => onFocusSeg?.(a.s)} act={a => isHighRiskOrDefectSeg(a.s) ? <PipeWorkLink seg={a.s} label="派单" /> : null} empty="暂无缺陷管段" />
    </div>
  }
  if (tab === 'diag') {
    if (!diagnose) return <div className="hud-skel" style={{ height: 150 }} />
    return <div className="drh-scroll" style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
      <div className="drh-bar" style={{ marginBottom: 2 }}>
        {(diagnose.byType || []).map(x => <HudTag key={x.type} c={x.count > 0 ? 'orange' : 'gray'} style={{ fontVariantNumeric: 'tabular-nums' }}>{x.label} {x.count}</HudTag>)}
      </div>
      <HudAlertList items={(diagnose.items || []).slice(0, 20).map((it, idx) => ({
        id: `${it.segmentId}-${it.type}-${idx}`, it, lv: it.type === 'flow_anomaly' || it.type === 'reverse_slope' ? 1 : 2,
        tag: <HudTag c={it.type === 'loop_ring' ? 'cyan' : 'orange'}>{it.typeLabel}</HudTag>,
        title: `${it.code} · ${it.road} · ${it.detail}`,
        time: `DN${it.diameter}`,
      }))} onItem={a => onFocusSeg?.(a.it)} act={a => <PipeWorkLink seg={a.it} extra={{ defect: `${a.it.typeLabel}${a.it.detail ? '：' + a.it.detail : ''}` }} label="派单" />} empty="暂无结构诊断异常" />
    </div>
  }
  if (tab === 'press') {
    const pr = diagnose?.pressure
    if (!pr) return <div className="hud-skel" style={{ height: 150 }} />
    return <div className="drh-scroll" style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
      <HudKv cols={3} items={[
        { k: '压力/倒虹节点', v: pr.total, unit: '处', n: 0 },
        { k: '超压告警', v: pr.alarmCount, unit: '处', n: 0, color: pr.alarmCount ? 'var(--hud-danger)' : 'var(--hud-ok)' },
        { k: '标准', v: 'X38' },
      ]} />
      <HudAlertList items={(pr.items || []).map(p => ({
        id: p.id, p, lv: p.alarm ? 1 : 4,
        tag: <HudTag c={p.alarm ? 'red' : 'cyan'}>{p.subKind}</HudTag>,
        title: `${p.name} · 压力 ${fmt(p.metrics?.pressureMpa, 2)}/${fmt(p.metrics?.limitMpa, 2)} MPa · 流速 ${fmt(p.metrics?.flowVelMs, 2)} m/s`,
        time: p.alarm ? '超限' : '正常',
      }))} onItem={a => onFocusPoint?.(a.p.lng, a.p.lat)} empty="暂无压力管段监测" />
    </div>
  }
  return null
}

// 左下：充满度(N01) / 晴雨比入渗(N02) / 混错接(N03) / 淤积(N04)
export function NetBottomAnalysis({ tab, analysis, onFocusZone, onFocusPoint, onFocusSeg }) {
  if (!analysis) return <div className="hud-skel" style={{ height: 140 }} />
  if (tab === 'full') {
    const f = analysis.fullness
    const zones = f?.zones || []
    const highZones = zones.filter(z => z.high || Number(z.fullness) >= 0.8)
    return <>
      <HudKv cols={3} items={[
        { k: '平均充满度', v: (f?.avg || 0) * 100, unit: '%', n: 0 },
        { k: '超0.8片区', v: f?.over80Zones ?? highZones.length, unit: '个', n: 0, color: 'var(--hud-danger)' },
        { k: '口径', v: '水深/管径' },
      ]} />
      {diameterBands.some(b => zones.some(z => Number(z.diameter) >= b.min && Number(z.diameter) <= b.max)) && <div style={{ height: 102, flex: 'none', marginTop: 4 }}><HudChart option={{ ...chartBase, grid: { left: 56, right: 14, top: 12, bottom: 30, containLabel: true }, xAxis: { type: 'category', data: diameterBands.map(b => b.label), axisLabel: { ...axisLabel, rotate: 15 } }, yAxis: { type: 'value', min: 0, max: 1, axisLabel: { ...axisLabel, formatter: v => `${Math.round(v * 100)}%` }, splitLine: { lineStyle: { color: 'rgba(148,195,240,.12)' } } }, tooltip: { trigger: 'axis', valueFormatter: v => `${Math.round(v * 100)}%` }, series: [{ name: '平均充满度', type: 'bar', barMaxWidth: 22, data: diameterBands.map((b, i) => { const group = zones.filter(z => Number(z.diameter) >= b.min && Number(z.diameter) <= b.max); return { value: group.length ? group.reduce((sum, z) => sum + Number(z.fullness || 0), 0) / group.length : 0, itemStyle: { color: RANK_COLORS[i] } } }) }] }} /></div>}
      <div className="drh-scroll" style={{ marginTop: 6 }}>
        <HudRankBar items={(f?.zones || []).map(z => ({ id: z.zoneId, name: z.zone, v: +(z.fullness * 100).toFixed(0), c: z.high ? 'danger' : 'ok', z }))}
          unit="%" n={0} limit={10} onItem={x => onFocusZone?.(x.z)} empty="暂无充满度数据" />
      </div>
    </>
  }
  if (tab === 'infil') {
    const inf = analysis.infiltration
    return <>
      <HudKv cols={3} items={[
        { k: '估算外水入渗', v: inf?.totalInfilM3d, unit: 'm³/d', n: 0, color: 'var(--hud-warn)' },
        { k: '高入渗片区', v: (inf?.zones || []).filter(z => z.highInfil).length, unit: '个', n: 0, color: 'var(--hud-danger)' },
        { k: '判据', v: '晴雨比≥1.5' },
      ]} />
      <div className="drh-scroll" style={{ marginTop: 6 }}>
        <HudAlertList items={(inf?.zones || []).map(z => ({
          id: z.zoneId, z, lv: z.highInfil ? 1 : 3,
          tag: <HudTag c={z.highInfil ? 'red' : 'green'}>晴雨比 {z.dryWetRatio}</HudTag>,
          title: `${z.zone} · 外水占 ${z.foreignPct}% · 入渗 ${fmt(z.infiltrationM3d, 0)} m³/d`,
          time: `旱 ${fmt(z.dryFlowM3d, 0)}`,
        }))} onItem={a => onFocusZone?.(a.z)} empty="暂无入流入渗数据" />
      </div>
    </>
  }
  if (tab === 'cc') {
    const cc = analysis.crossConnect
    const statusCounts = [cc?.pending || 0, cc?.fixing || 0, cc?.closed || 0]
    return <>
      <HudKv cols={4} items={[
        { k: '总点数', v: cc?.total, unit: '处', n: 0 },
        { k: '已销号', v: cc?.closed, unit: '处', n: 0, color: 'var(--hud-ok)' },
        { k: '待/整改', v: (cc?.pending || 0) + (cc?.fixing || 0), unit: '处', n: 0, color: 'var(--hud-warn)' },
        { k: '销号率', v: cc?.closeRate, unit: '%', n: 1, color: 'var(--hud-primary)' },
      ]} />
      {statusCounts.some(Boolean) && <div style={{ height: 92, flex: 'none', marginTop: 4 }}><HudChart option={{ animation: false, grid: { left: 48, right: 14, top: 8, bottom: 25, containLabel: true }, tooltip: { trigger: 'axis' }, xAxis: { type: 'category', data: ['待整改', '整改中', '已销号'], axisLabel }, yAxis: { type: 'value', minInterval: 1, axisLabel, splitLine: { lineStyle: { color: 'rgba(148,195,240,.12)' } } }, series: [{ name: '混错接点', type: 'bar', barMaxWidth: 24, data: statusCounts.map((value, i) => ({ value, itemStyle: { color: ['#f87171', '#fb923c', '#2ee6a6'][i] } })) }] }} /></div>}
      <div className="drh-scroll" style={{ marginTop: 6 }}>
        <HudAlertList items={(cc?.items || []).slice(0, 20).map(x => ({
          id: x.id, x, lv: x.status === '待整改' ? 1 : x.status === '整改中' ? 2 : 4,
          tag: <HudTag c={CC_TAG[x.status] || 'gray'}>{x.status}</HudTag>,
          title: `${x.code} · ${x.road} · ${x.kind}（${x.trigger}）`,
        }))} onItem={a => onFocusPoint?.(a.x.lng, a.x.lat)} act={a => a.x.status !== '已销号' ? <HudDeepLink inline to="/biz/work" params={{
          tab: 'todo', sector: 'drainage', plantId: a.x.plantId, pipeCode: a.x.code,
          pipeName: [a.x.code, a.x.road].filter(Boolean).join(' · '), road: a.x.road,
          riskLevel: a.x.status === '待整改' ? '高风险' : '病害隐患',
          defect: `${a.x.kind || '混错接'}${a.x.trigger ? '（' + a.x.trigger + '）' : ''}`, kw: a.x.code,
        }} style={{ fontSize: 11 }}>派单</HudDeepLink> : null} empty="暂无混错接记录" />
      </div>
    </>
  }
  if (tab === 'silt') {
    const si = analysis.siltation
    const siltItems = si?.items || []
    const bands = diameterBands.map((b, i) => { const group = siltItems.filter(s => Number(s.diameter) >= b.min && Number(s.diameter) <= b.max); return { value: group.length ? group.reduce((sum, s) => sum + Number(s.siltRatio || 0), 0) / group.length : 0, itemStyle: { color: RANK_COLORS[i] } } })
    return <>
      <div className="drh-hint" style={{ marginBottom: 4 }}>低流速(&lt;0.6m/s) + 高淤积占比(≥20%) 清疏优先清单（N04）</div>
      {siltItems.some(s => Number(s.diameter) > 0) && <div style={{ height: 102, flex: 'none', marginBottom: 4 }}><HudChart option={{ ...chartBase, grid: { left: 44, right: 12, top: 12, bottom: 30, containLabel: true }, xAxis: { type: 'category', data: diameterBands.map(b => b.label), axisLabel: { ...axisLabel, rotate: 15 } }, yAxis: { type: 'value', axisLabel: { ...axisLabel, formatter: v => `${v}%` }, splitLine: { lineStyle: { color: 'rgba(148,195,240,.12)' } } }, tooltip: { trigger: 'axis', valueFormatter: v => `${fmt(v, 0)}%` }, series: [{ name: '平均淤积率', type: 'bar', barMaxWidth: 22, data: bands }] }} /></div>}
      <div className="drh-scroll">
        <HudAlertList items={siltItems.map(s => ({
          id: s.id, s, lv: s.siltRatio >= 35 ? 1 : 2,
          tag: <HudTag c={s.siltRatio >= 35 ? 'red' : 'orange'} style={{ fontVariantNumeric: 'tabular-nums' }}>淤积 {fmt(s.siltRatio, 0)}%</HudTag>,
          title: `${s.code} · ${s.road} · ${KIND_NET[s.kind] || s.kind} DN${s.diameter} · 淤厚 ${fmt(s.siltMm, 0)}mm`,
          time: `${s.flowVelMs}m/s`,
        }))} onItem={a => onFocusSeg?.(a.s)} act={a => <PipeWorkLink seg={a.s} extra={{ defect: `淤积 ${fmt(a.s.siltRatio, 0)}%` }} label="派单" />} empty="暂无高淤积管段" />
      </div>
    </>
  }
  return null
}

// 右上：井盖、管网气体(N06)、水质节点(N07) 列表
export function NetSensorPanel({ sensors, sensorKind, setSensorKind, onSelectSensor, onFocusPoint }) {
  if (!sensors) return <div className="hud-skel" style={{ height: 140 }} />
  const sum = sensors.summary || {}
  const list = (sensors.items || []).filter(x => sensorKind === 'all' || x.kind === sensorKind)
  const kindName = { cover: '井盖', gas: '气体', quality: '水质', pressure: '压力' }
  return <>
    <div className="dr2-tabs">
      {[['all', '全部'], ['cover', `井盖 ${sum.cover?.alarm || 0}/${sum.cover?.total || 0}`],
        ['gas', `气体 ${sum.gas?.alarm || 0}/${sum.gas?.total || 0}`], ['quality', `水质 ${sum.quality?.alarm || 0}/${sum.quality?.total || 0}`]].map(([k, t]) =>
        <span key={k} className={'dr2-tab num' + (sensorKind === k ? ' on' : '')} onClick={() => setSensorKind(k)}>{t}</span>)}
    </div>
    {sensorKind === 'gas' && <CaliberNote text={sensors.gasThresholdNote} style={{ marginBottom: 6 }} />}
    <div className="drh-scroll">
      <HudAlertList items={list.slice(0, 24).map(s => {
        const m = s.metrics || {}
        let desc = s.alarmReason || s.subKind
        if (!s.alarm) {
          if (s.kind === 'cover') desc = `倾角 ${m.tiltDeg ?? 0}° · 电池 ${m.batteryV ?? '--'}V`
          if (s.kind === 'gas') desc = `H2S ${m.h2s ?? 0}ppm · CH4 ${m.ch4 ?? 0}%LEL · CO ${m.co ?? 0}ppm · O2 ${m.o2 ?? 20}% · TVOC ${m.tvoc ?? 0}`
          if (s.kind === 'quality') desc = `COD ${m.cod ?? 0} · NH3 ${m.nh3 ?? 0} · 电导 ${m.conductivity ?? 0} · pH ${m.ph ?? 7}`
          if (s.kind === 'pressure') desc = `压力 ${m.pressureMpa ?? 0} MPa（限 ${m.limitMpa ?? '--'}）`
        }
        return {
          id: s.id, s, lv: s.alarm ? 1 : 4,
          tag: <HudTag c={s.alarm ? 'red' : 'cyan'}>{kindName[s.kind] || s.kind}</HudTag>,
          title: `${s.name} · ${desc}`,
          time: s.alarm ? '告警' : s.online ? '在线' : '离线',
        }
      })} onItem={a => { onFocusPoint?.(a.s.lng, a.s.lat); onSelectSensor?.(a.s) }} act={a => a.s.alarm ? <HudDeepLink inline to="/biz/work" params={{
        tab: 'alarm', sector: 'drainage', plantId: a.s.plantId, segmentId: a.s.segmentId,
        pipeCode: a.s.code, pipeName: a.s.name, road: a.s.road, riskLevel: '高风险',
        defect: a.s.alarmReason || a.s.subKind, kw: a.s.name,
      }} style={{ fontSize: 11 }}>处置</HudDeepLink> : null} empty="暂无管网感知节点" />
    </div>
  </>
}

// 地图弹窗：管网水质节点 24h 曲线 + 10项全指标 + X39 指纹匹配
export function QualityNodePopup({ sensor, onClose }) {
  const opt = useMemo(() => {
    const ser = sensor?.metrics?.series
    if (!ser?.length) return null
    return {
      animation: false,
      grid: { left: 48, right: 48, top: 30, bottom: 36, containLabel: true }, tooltip: { trigger: 'axis' },
      legend: { top: 0, left: 'center', itemWidth: 10, itemHeight: 7, textStyle: { fontSize: 10 } },
      xAxis: { type: 'category', data: ser.map(x => x.ts), axisLabel: { fontSize: 9 } },
      yAxis: [{ type: 'value', name: 'mg/L' }, { type: 'value', name: 'μS/cm', splitLine: { show: false } }],
      series: [
        { name: 'COD', type: 'line', showSymbol: false, data: ser.map(x => x.cod), lineStyle: { color: '#3ff2ff' } },
        { name: '氨氮', type: 'line', showSymbol: false, data: ser.map(x => x.nh3), lineStyle: { color: '#2ee6a6' } },
        { name: '电导率', type: 'line', yAxisIndex: 1, showSymbol: false, data: ser.map(x => x.cond), lineStyle: { color: '#ffc53d' } },
      ],
    }
  }, [sensor])
  if (!sensor) return null
  const m = sensor.metrics || {}
  return <div className="hud-map-popup drh-pop" style={{ width: 400 }}>
    <div className="drh-pop-h">
      <span>{sensor.name} <span className="t-muted" style={{ fontSize: 11 }}>{sensor.code}</span></span>
      <span className="drh-x" onClick={onClose} title="关闭"><Icon n="x" s={14} /></span>
    </div>
    {sensor.kind === 'quality' ? <>
      <HudKv cols={4} items={[
        { k: 'COD', v: m.cod, unit: 'mg/L', n: 0 }, { k: '氨氮', v: m.nh3, unit: 'mg/L', n: 1 },
        { k: '电导率', v: m.conductivity, unit: 'μS', n: 0 }, { k: 'pH', v: m.ph, n: 1 },
        { k: 'DO', v: m.do, unit: 'mg/L', n: 1 }, { k: '浊度', v: m.turbidity, unit: 'NTU', n: 0 },
        { k: 'ORP', v: m.orp, unit: 'mV', n: 0 }, { k: 'TP/TN', v: `${m.tp ?? '--'}/${m.tn ?? '--'}` },
      ]} />
      {opt && <HudChart option={opt} height={135} />}
      {sensor.fingerprintTop?.length > 0 && <div style={{ fontSize: 11, color: 'var(--hud-t2)' }}>
        <b>指纹匹配（X39）：</b>
        {sensor.fingerprintTop.map(fp => <HudTag key={fp.code} c={fp.similarity >= 80 ? 'orange' : 'cyan'} style={{ marginLeft: 4 }}>
          {fp.industry}·{fp.name} {fmt(fp.similarity, 0)}%
        </HudTag>)}
      </div>}
    </> : <div className="drh-hint" style={{ color: 'var(--hud-t1)' }}>{sensor.alarmReason || JSON.stringify(m)}</div>}
  </div>
}
