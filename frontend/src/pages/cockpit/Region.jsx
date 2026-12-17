import React, { useEffect, useMemo, useRef, useState } from 'react'
import { useLocation } from 'react-router-dom'
import { http, useApi } from '../../api'
import { useApp } from '../../ctx'
import { fmt, DataTable } from '../../components/ui'
import { Icon, HudKpis, HudKpi, HudPanel, HudSeg, HudKv, HudTag, HudDeepLink, CaliberPopover } from '../../components/hud'
import { ck } from './api'
import { CtxBar, Load } from './widgets'
import WaterBalance from './pro/WaterBalance'
import PlantDrill from './pro/PlantDrill'
import PlantMap from './PlantMap'
import { balanceFallback } from './pro/models'
import { loadBalance } from './pro/loadBalance'
import './cockpit.css'

// 区域公司驾驶舱（G03、X31）。数据来自 GET /cockpit/region，按登录组织的 PlantIDs 过滤。
const DEV_C = { 滞后预警: 'red', 轻度滞后: 'orange', 超额完成: 'green', 正常: 'cyan', 超耗偏高: 'red', 轻度偏高: 'orange', 优于计划: 'green' }
const CSV_MISSING = '--'
const FILTER_ITEMS = [
  ['all', '全部'],
  ['alert', '告警/异常'],
  ['ok', '达标'],
]
const REGION_FILTER_ITEMS = [
  ['all', '全区'],
  ['alert', '告警区'],
  ['ok', '达标区'],
]
const NUM_CELL_STYLE = { fontVariantNumeric: 'tabular-nums', display: 'inline-block', width: '100%', textAlign: 'right', whiteSpace: 'nowrap' }
const ACT_ROW_STYLE = { display: 'inline-flex', alignItems: 'center', gap: 8, whiteSpace: 'nowrap' }
const EXT_ROW_STYLE = { display: 'inline-flex', alignItems: 'center', gap: 8, flexWrap: 'nowrap' }

const finiteNum = value => {
  if (value == null || typeof value === 'boolean' || value === '') return null
  const num = Number(value)
  return Number.isFinite(num) ? num : null
}
const posNum = value => {
  const num = finiteNum(value)
  return num != null && num > 0
}
const health = (value, kind) => {
  const v = finiteNum(value)
  if (v == null) return 'gray'
  if (kind === 'load') return v >= 75 && v <= 95 ? 'green' : v < 60 || v > 100 ? 'red' : 'orange'
  if (kind === 'energy') return v <= .35 ? 'green' : v <= .5 ? 'orange' : 'red'
  if (kind === 'comp') return v >= 98 ? 'green' : v >= 95 ? 'orange' : 'red'
  return v >= 80 ? 'green' : v >= 60 ? 'orange' : 'red'
}
const toneColor = tone => tone === 'green' ? 'var(--hud-ok)' : tone === 'orange' ? 'var(--hud-warn)' : tone === 'red' ? 'var(--hud-danger)' : 'var(--hud-muted)'
const numHeader = label => <span style={NUM_CELL_STYLE}>{label}</span>
const numCell = (value, digits, suffix = '', color) => {
  const v = finiteNum(value)
  const text = v == null ? '—' : `${fmt(v, digits)}${suffix}`
  return <span className="ck-num" style={{ ...NUM_CELL_STYLE, color: v == null ? 'var(--hud-muted)' : color }}>{text}</span>
}
const metricCell = (value, kind, digits, suffix = '') => numCell(value, digits, suffix, toneColor(health(value, kind)))

const csvCell = value => {
  const text = value == null || String(value).trim() === '' ? CSV_MISSING : String(value)
  return /[",\r\n]/.test(text) ? `"${text.replace(/"/g, '""')}"` : text
}
const csvNum = (value, digits) => {
  const num = finiteNum(value)
  return num == null ? CSV_MISSING : num.toFixed(digits)
}
const csvBool = value => value == null ? CSV_MISSING : value ? '是' : '否'
const safeFilePart = text => String(text || 'region').replace(/[\\/:*?"<>|\s]+/g, '_').replace(/^_+|_+$/g, '') || 'region'
const downloadCsv = (filename, headers, rows) => {
  const lines = [headers.map(csvCell).join(','), ...rows.map(row => row.map(csvCell).join(','))]
  const blob = new Blob(['\uFEFF' + lines.join('\r\n')], { type: 'text/csv;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  try {
    const link = document.createElement('a')
    link.href = url
    link.download = filename
    document.body.appendChild(link)
    link.click()
    link.remove()
  } finally {
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  }
}

const evaluatePlant = p => {
  const reasons = []
  const instantOver = finiteNum(p?.instantOver)
  const openLv1Alarms = finiteNum(p?.openLv1Alarms)
  const overdueWo = finiteNum(p?.overdueWorkOrders)
  const dailyComp = finiteNum(p?.dailyCompRate)
  if (instantOver != null && instantOver > 0) reasons.push(`瞬时超限${Math.round(instantOver)}次`)
  if (openLv1Alarms != null && openLv1Alarms > 0) reasons.push(`一级预警${Math.round(openLv1Alarms)}条`)
  if (overdueWo != null && overdueWo > 0) reasons.push(`超期工单${Math.round(overdueWo)}件`)
  if (p?.onePlantPolicy === true) reasons.push('一厂一策(BOD<100)')
  if (dailyComp != null && dailyComp < 95) reasons.push(`日均达标率偏低(${dailyComp.toFixed(1)}%)`)
  if (health(p?.loadRate, 'load') === 'red') reasons.push(`负荷异常(${finiteNum(p?.loadRate)?.toFixed(1)}%)`)
  if (health(p?.kwhT, 'energy') === 'red') reasons.push(`电耗偏高(${finiteNum(p?.kwhT)?.toFixed(3)})`)
  if (health(p?.collectionRate, 'collection') === 'red') reasons.push(`收集率偏低(${finiteNum(p?.collectionRate)?.toFixed(1)}%)`)
  const hasCoreMetric = [p?.loadRate, p?.kwhT, p?.collectionRate, p?.dailyCompRate].some(v => finiteNum(v) != null)
  if (reasons.length) {
    const urgent = (instantOver != null && instantOver > 0) || (openLv1Alarms != null && openLv1Alarms > 0) || (dailyComp != null && dailyComp < 95)
    const label = instantOver > 0 ? '瞬时超限' : openLv1Alarms > 0 ? '一级预警' : overdueWo > 0 ? '超期工单' : p?.onePlantPolicy ? '一厂一策' : '指标异常'
    return { status: 'alert', tone: urgent ? 'red' : 'orange', label, detail: reasons.join(' / ') }
  }
  if (!hasCoreMetric) return { status: 'missing', tone: 'gray', label: '缺测', detail: '关键运行指标缺测' }
  return { status: 'ok', tone: 'green', label: '达标', detail: '运行指标达标且无告警' }
}

const evaluateRegion = r => {
  const reasons = []
  const instantOver = finiteNum(r?.instantOver)
  const openLv1Alarms = finiteNum(r?.openLv1Alarms)
  const overdueWo = finiteNum(r?.overdueWorkOrders)
  const onePlantCount = finiteNum(r?.onePlantCount)
  const dailyComp = finiteNum(r?.dailyCompRate)
  const planExec = finiteNum(r?.planExecRate)
  if (instantOver != null && instantOver > 0) reasons.push(`瞬时超限${Math.round(instantOver)}次`)
  if (openLv1Alarms != null && openLv1Alarms > 0) reasons.push(`一级预警${Math.round(openLv1Alarms)}条`)
  if (overdueWo != null && overdueWo > 0) reasons.push(`超期工单${Math.round(overdueWo)}件`)
  if (onePlantCount != null && onePlantCount > 0) reasons.push(`一厂一策${Math.round(onePlantCount)}座`)
  if (dailyComp != null && dailyComp < 98) reasons.push(`达标率${dailyComp.toFixed(1)}%`)
  if (planExec != null && planExec < 92) reasons.push(`月计划执行${planExec.toFixed(1)}%`)
  if (reasons.length) {
    const urgent = (instantOver != null && instantOver > 0) || (openLv1Alarms != null && openLv1Alarms > 0) || (dailyComp != null && dailyComp < 95)
    return { status: 'alert', tone: urgent ? 'red' : 'orange', label: urgent ? '告警' : '关注', detail: reasons.join(' / ') }
  }
  const hasCoreMetric = [r?.capacity, r?.collectionRate, r?.dailyCompRate, r?.planExecRate].some(v => finiteNum(v) != null)
  if (!hasCoreMetric) return { status: 'missing', tone: 'gray', label: '缺测', detail: '区域指标缺测' }
  return { status: 'ok', tone: 'green', label: '达标', detail: '区域综合运行达标' }
}

export default function Region() {
  const { ver } = useApp()
  const { search } = useLocation()
  const queryRegion = Number(new URLSearchParams(search).get('regionId')) || null
  const [selection, setSelection] = useState({ ver, id: queryRegion })
  const [regionFilter, setRegionFilter] = useState('all')
  const [plantFilter, setPlantFilter] = useState('all')
  const [exporting, setExporting] = useState(false)
  const [exportNote, setExportNote] = useState('')
  const noteTimerRef = useRef(null)
  const rid = selection.ver === ver ? selection.id : null
  const setRid = id => setSelection({ ver, id })
  const st = useApi(() => ck.region(rid), [ver, rid])
  const d = st.loading ? null : st.data
  const regions = d?.regions || []
  const sum = d?.selectedSummary || {}
  const plants = d?.plants || []

  useEffect(() => () => { if (noteTimerRef.current) clearTimeout(noteTimerRef.current) }, [])
  const flashNote = message => {
    setExportNote(message)
    if (noteTimerRef.current) clearTimeout(noteTimerRef.current)
    noteTimerRef.current = setTimeout(() => setExportNote(''), 3600)
  }

  const regionStates = useMemo(() => new Map(regions.map(r => [r.regionId, evaluateRegion(r)])), [regions])
  const regionCounts = useMemo(() => {
    let alert = 0, ok = 0
    for (const r of regions) {
      const state = regionStates.get(r.regionId)
      if (state?.status === 'alert') alert++
      else if (state?.status === 'ok') ok++
    }
    return { all: regions.length, alert, ok }
  }, [regions, regionStates])
  const filteredRegions = useMemo(() => regions.filter(r => {
    if (regionFilter === 'all') return true
    return regionStates.get(r.regionId)?.status === regionFilter
  }), [regions, regionFilter, regionStates])
  const alertRegions = useMemo(() => regions.filter(r => regionStates.get(r.regionId)?.status === 'alert'), [regions, regionStates])

  const handleRegionFilter = next => {
    setRegionFilter(next)
    if (next === 'all') return
    const matched = regions.filter(r => regionStates.get(r.regionId)?.status === next)
    if (matched.length && !matched.some(r => r.regionId === sum.regionId)) setRid(matched[0].regionId)
  }

  const plantStates = useMemo(() => new Map(plants.map(p => [p.plantId, evaluatePlant(p)])), [plants])
  const plantCounts = useMemo(() => {
    let alert = 0, ok = 0
    for (const p of plants) {
      const state = plantStates.get(p.plantId)
      if (state?.status === 'alert') alert++
      else if (state?.status === 'ok') ok++
    }
    return { all: plants.length, alert, ok }
  }, [plants, plantStates])
  const filteredPlants = useMemo(() => plants.filter(p => {
    if (plantFilter === 'all') return true
    return plantStates.get(p.plantId)?.status === plantFilter
  }), [plants, plantFilter, plantStates])

  const mapItems = useMemo(() => filteredPlants.filter(p => p.lng && p.lat).map(p => ({
    id: p.plantId, name: p.shortName, lat: p.lat, lng: p.lng,
    size: Math.min(1, (finiteNum(p.capacity) || 1) / 20),
    color: p.onePlantPolicy ? '#ffc53d' : posNum(p.instantOver) ? '#ff4d4f' : '#3ff2ff',
    label: p.shortName,
    popup: `<b>${p.name}</b><br/>规模 ${fmt(p.capacity, 1)} 万m³/d<br/>负荷 ${fmt(p.loadRate, 1)}%<br/>收集率 ${fmt(p.collectionRate, 1)}%<br/>达标率 ${fmt(p.dailyCompRate, 1)}%`,
  })), [filteredPlants])

  const exportRegionLedgerCsv = async () => {
    if (exporting) return
    if (!regions.length && !plants.length) { flashNote('暂无可导出的区域经营数据'); return }
    setExporting(true)
    try {
      const settled = await Promise.allSettled(regions.map(r => loadBalance((path, config) => http.get(path, config), r.regionId)))
      const balanceByRegion = new Map()
      regions.forEach((r, idx) => {
        const res = settled[idx]
        if (res?.status !== 'fulfilled') { balanceByRegion.set(r.regionId, null); return }
        const val = res.value
        const bal = val.state === 'fallback'
          ? balanceFallback(r, r.regionId === sum.regionId ? plants : [], val.supply)
          : val.balance || null
        balanceByRegion.set(r.regionId, bal)
      })
      const headers = [
        '层级', '区域名称', '厂站/对象名称', '工艺/口径周期', '厂站数(座)', '设计规模(万m³/d)',
        '总供水量(万m³/d)', '合法用水量(万m³/d)', '产销差量(万m³/d)', '产销差率NRW(%)',
        '昨日污水处理量(万m³/d)', '本月累计处理量(万m³)', '负荷率(%)', '集中收集率(%)',
        '再生水回用率(%)', '吨水电耗(kWh/m³)', '吨水药耗(g/m³)', '月计划执行率(%)',
        '许可日均达标率(%)', '瞬时超限(次)', '一厂一策', '一级预警(条)', '超期工单(件)', '告警状态',
      ]
      const rows = []
      for (const r of regions) {
        const b = balanceByRegion.get(r.regionId)
        const state = regionStates.get(r.regionId)
        const treatmentVol = b?.treatment ?? r.inflowYesterday
        const collPct = b?.collectionRate ?? r.collectionRate
        const scopeLabel = b ? [b.period, b.unit].filter(Boolean).join(' · ') : '区域汇总口径'
        rows.push([
          '区域汇总', r.name, `${r.name}汇总`, scopeLabel,
          csvNum(r.plantCount, 0), csvNum(r.capacity, 1),
          csvNum(b?.supply, 2), csvNum(b?.legal, 2), csvNum(b?.gap, 2), csvNum(b?.nrwRate, 2),
          csvNum(treatmentVol, 2), csvNum(r.inflowMonth, 1), csvNum(r.loadRate, 1), csvNum(collPct, 1),
          csvNum(b?.reuseRate, 2), csvNum(r.kwhT, 3), csvNum(r.drugT, 1), csvNum(r.planExecRate, 1),
          csvNum(r.dailyCompRate, 2), csvNum(r.instantOver, 0), csvNum(r.onePlantCount, 0),
          csvNum(r.openLv1Alarms, 0), csvNum(r.overdueWorkOrders, 0),
          state ? `${state.label}(${state.detail})` : CSV_MISSING,
        ])
      }
      for (const p of filteredPlants) {
        const state = plantStates.get(p.plantId)
        rows.push([
          '厂站明细', sum.name, p.name || p.shortName, p.processName || p.processCode,
          1, csvNum(p.capacity, 1),
          CSV_MISSING, CSV_MISSING, CSV_MISSING, CSV_MISSING,
          csvNum(p.inflowYesterday, 2), csvNum(p.inflowMonth, 1), csvNum(p.loadRate, 1), csvNum(p.collectionRate, 1),
          CSV_MISSING, csvNum(p.kwhT, 3), csvNum(p.drugT, 1), csvNum(p.planExecRate, 1),
          csvNum(p.dailyCompRate, 2), csvNum(p.instantOver, 0), csvBool(p.onePlantPolicy),
          csvNum(p.openLv1Alarms, 0), csvNum(p.overdueWorkOrders, 0),
          state ? `${state.label}(${state.detail})` : CSV_MISSING,
        ])
      }
      const day = new Date().toISOString().slice(0, 10)
      downloadCsv(`region_water_balance_ledger_${safeFilePart(sum.name)}_${day}.csv`, headers, rows)
      flashNote(`已导出 ${regions.length} 区 + ${filteredPlants.length} 厂站台账 CSV`)
    } finally {
      setExporting(false)
    }
  }

  const exportPlantsCsv = () => {
    if (!filteredPlants.length) { flashNote('当前筛选条件下暂无可导出的厂站'); return }
    const headers = [
      '所属区域', '厂站名称', '工艺', '设计规模(万m³/d)', '昨日污水处理量(万m³/d)', '本月累计处理量(万m³)',
      '负荷率(%)', '吨水电耗(kWh/m³)', '吨水药耗(g/m³)', '集中收集率(%)', '进水BOD5均值(mg/L)',
      '月计划执行率(%)', '许可日均达标率(%)', '瞬时超限(次)', '一厂一策', '一级预警(条)', '超期工单(件)', '告警状态',
    ]
    const rows = filteredPlants.map(p => {
      const state = plantStates.get(p.plantId)
      return [
        sum.name, p.name || p.shortName, p.processName || p.processCode,
        csvNum(p.capacity, 1), csvNum(p.inflowYesterday, 2), csvNum(p.inflowMonth, 1),
        csvNum(p.loadRate, 1), csvNum(p.kwhT, 3), csvNum(p.drugT, 1), csvNum(p.collectionRate, 1),
        csvNum(p.bodInAvg, 1), csvNum(p.planExecRate, 1), csvNum(p.dailyCompRate, 2),
        csvNum(p.instantOver, 0), csvBool(p.onePlantPolicy), csvNum(p.openLv1Alarms, 0),
        csvNum(p.overdueWorkOrders, 0), state ? `${state.label}(${state.detail})` : CSV_MISSING,
      ]
    })
    const day = new Date().toISOString().slice(0, 10)
    const suffix = plantFilter === 'all' ? '' : `_${plantFilter}`
    downloadCsv(`region_plants_${safeFilePart(sum.name)}${suffix}_${day}.csv`, headers, rows)
    flashNote(`已导出 ${rows.length} 座厂站明细 CSV`)
  }

  const renderPlantActions = p => {
    const hasOverdue = posNum(p.overdueWorkOrders)
    const hasAlarm = posNum(p.instantOver) || posNum(p.openLv1Alarms)
    return <span style={ACT_ROW_STYLE}>
      <PlantDrill plantId={p.plantId}>孪生</PlantDrill>
      {hasOverdue
        ? <HudDeepLink inline to="/biz/order/workorders" params={{ plantId: p.plantId, overdue: 1 }}>超期工单</HudDeepLink>
        : hasAlarm
          ? <HudDeepLink inline to="/biz/work/alarms" params={{ plantId: p.plantId, status: 'open' }}>告警处置</HudDeepLink>
          : null}
      <HudDeepLink inline to="/biz/assess/score" params={{ plantId: p.plantId, regionId: sum.regionId }}>绩效</HudDeepLink>
    </span>
  }

  const regionSegItems = (filteredRegions.length ? filteredRegions : regions).map(r => {
    const state = regionStates.get(r.regionId)
    const dotColor = state?.status === 'alert' ? (state.tone === 'red' ? 'var(--hud-danger)' : 'var(--hud-warn)') : null
    return {
      k: String(r.regionId),
      t: <span title={state?.detail || r.name} style={{ display: 'inline-flex', alignItems: 'center', gap: 5 }}>
        {dotColor && <i style={{ width: 6, height: 6, borderRadius: '50%', background: dotColor, display: 'inline-block', flexShrink: 0 }} />}
        <span>{r.name}</span>
      </span>,
    }
  })

  return <div className="ck-e ck-region">
    <CtxBar icon={<Icon n="map" s={15} />} title="区域公司" note={<span style={EXT_ROW_STYLE}>
      {exportNote && <span style={{ color: 'var(--hud-ok)', fontSize: 12 }}>{exportNote}</span>}
      <button type="button" className="hud-btn ghost sm" style={{ height: 26, padding: '0 10px' }} disabled={exporting || st.loading} onClick={exportRegionLedgerCsv} title="导出五区经营汇总、水量平衡与厂站明细（UTF-8 BOM CSV，缺测输出 --）">
        <Icon n="file" s={13} />{exporting ? '导出中…' : '导出五区台账'}
      </button>
      <CaliberPopover label="口径" title="区域指标口径" width={400} direction="down">
        <p>负荷率按小时进水量与设计规模折算；吨水电耗按厂站电耗/处理水量；收集率按污水收集量/合法用水量。</p>
        <p>水量平衡效率指标缺测显示“—”，分母为 0 时不计算；导出 CSV 为 UTF-8 BOM 格式，缺测统一输出“--”，绝不补 0 造数。</p>
      </CaliberPopover>
    </span>}>
      <HudSeg items={REGION_FILTER_ITEMS.map(([k, label]) => ({ k, t: `${label} ${regionCounts[k]}` }))} value={regionFilter} onChange={handleRegionFilter} />
      <HudSeg items={regionSegItems} value={sum.regionId != null ? String(sum.regionId) : ''} onChange={k => setRid(+k)} />
      {regionFilter !== 'all' && !filteredRegions.length && <span style={{ color: 'var(--hud-warn)', fontSize: 12 }}>无匹配区域</span>}
    </CtxBar>
    <HudKpis>
      <HudKpi kind="dual" k="厂站 / 规模" icon="factory" sv={[{ k: '厂站', v: sum.plantCount, unit: '座', n: 0 }, { k: '规模', v: sum.capacity, unit: '万m³/d', n: 1 }]} />
      <HudKpi k="集中收集率" icon="drop" v={sum.collectionRate} n={1} unit="%" sub="口径：生活污水收集量/产生量" />
      <HudKpi k="月计划执行" icon="target" v={sum.planExecRate} n={1} unit="%" sub="本月累计水量 / 按已过天数折算的计划" />
      <HudKpi k="许可日均达标" icon="shield" v={sum.dailyCompRate} n={1} unit="%" sub={`瞬时超限 ${fmt(sum.instantOver, 0)} 次`} onClick={() => setPlantFilter(v => v === 'alert' ? 'all' : 'alert')} title="点击快捷筛选告警/异常厂站" />
      <HudKpi kind="dual" k="一厂一策 / 超期工单" icon="alert" onClick={() => setPlantFilter(v => v === 'alert' ? 'all' : 'alert')} title="点击快捷筛选告警/异常厂站"
        sv={[{ k: 'BOD<100', v: sum.onePlantCount, unit: '座', n: 0, color: sum.onePlantCount ? 'var(--hud-warn)' : undefined },
          { k: '超期工单', v: sum.overdueWorkOrders, unit: '件', n: 0, color: sum.overdueWorkOrders ? 'var(--hud-danger)' : undefined }]} />
    </HudKpis>
    <WaterBalance regionId={sum.regionId} summary={sum} plants={plants} />
    <div className="ck-row" style={{ flex: '1.4 1 0', gridTemplateColumns: 'minmax(0,1.1fr) minmax(0,1fr)' }}>
      <HudPanel title="区域厂站分布" icon="pin" ext={<span style={EXT_ROW_STYLE}>
        <span className="ck-num" style={{ fontSize: 12, color: 'var(--hud-t3)' }}>展示 {filteredPlants.length}/{plants.length} 座</span>
        <HudDeepLink inline to="/supply/leak" params={{ regionId: sum.regionId }}>产销差漏损</HudDeepLink>
      </span>} bodyStyle={{ padding: 0, position: 'relative' }}>
        <PlantMap items={mapItems} showStorm={false} />
        <div className="ck-note" style={{ position: 'absolute', left: 12, bottom: 10, right: 12 }}>黄点为一厂一策（进水 BOD5 &lt; 100 mg/L），红点为今日存在瞬时超限。来源：/cockpit/region。</div>
      </HudPanel>
      <HudPanel title="计划偏差" icon="target" ext={<span style={EXT_ROW_STYLE}>
        <HudDeepLink inline to="/cockpit/business" params={{ regionId: sum.regionId }}>经营分析</HudDeepLink>
        <HudDeepLink inline to="/cockpit/benchmark" params={{ regionId: sum.regionId }}>对标考核</HudDeepLink>
      </span>} bodyStyle={{ display: 'flex', flexDirection: 'column' }}>
        <Load st={st} data={d && (d.planDeviations || [])} empty="当前区域无计划">
          <div className="ck-scroll"><DataTable rows={d?.planDeviations || []} rowKey="key" columns={[
            { k: 'name', t: '指标' },
            { k: 'planValue', t: numHeader('计划'), r: x => numCell(x.planValue, 2, x.unit ? ` ${x.unit}` : '') },
            { k: 'actualValue', t: numHeader('实际'), r: x => numCell(x.actualValue, 2) },
            { k: 'diffPct', t: numHeader('偏差'), r: x => numCell(x.diffPct, 1, '%') },
            { k: 'status', t: '状态', r: x => <HudTag c={DEV_C[x.status] || 'gray'}>{x.status}</HudTag> },
          ]} /></div>
        </Load>
      </HudPanel>
    </div>
    <div className="ck-row" style={{ flex: '1 1 0', minHeight: 128, gridTemplateColumns: 'minmax(0,1.35fr) minmax(0,0.95fr)' }}>
      <HudPanel title="厂站明细" icon="list" ext={<span style={EXT_ROW_STYLE}>
        <HudSeg items={FILTER_ITEMS.map(([k, label]) => ({ k, t: `${label} ${plantCounts[k]}` }))} value={plantFilter} onChange={setPlantFilter} />
        <button type="button" className="hud-btn ghost sm" style={{ height: 24, padding: '0 8px', fontSize: 11 }} disabled={!filteredPlants.length} onClick={exportPlantsCsv} title="导出当前筛选厂站明细 CSV（UTF-8 BOM，缺测输出 --）">
          <Icon n="file" s={12} />导出 CSV
        </button>
      </span>} bodyStyle={{ display: 'flex', flexDirection: 'column', minHeight: 0 }}>
        {!st.loading && plants.length > 0 && !filteredPlants.length ? <div className="hud-empty" style={{ flex: 1, display: 'flex', flexDirection: 'column', alignItems: 'center', justifyContent: 'center', gap: 8 }}>
          <span>当前区域在「{FILTER_ITEMS.find(([k]) => k === plantFilter)?.[1]}」条件下无厂站</span>
          <span style={ACT_ROW_STYLE}>
            <button type="button" className="hud-btn ghost sm" onClick={() => setPlantFilter('all')}>查看全部厂站</button>
            {plantFilter === 'alert' && alertRegions.filter(r => r.regionId !== sum.regionId).slice(0, 2).map(r => (
              <button key={r.regionId} type="button" className="hud-btn ghost sm" onClick={() => setRid(r.regionId)}>切至{r.name}</button>
            ))}
          </span>
        </div> : <div className="ck-scroll" style={{ minHeight: 0, overflow: 'auto' }}><DataTable rows={filteredPlants} rowKey="plantId" columns={[
          { k: 'shortName', t: '厂站', r: p => <PlantDrill plantId={p.plantId}>{p.shortName}</PlantDrill> },
          { k: 'processName', t: '工艺', r: p => p.processName || '—' },
          { k: 'capacity', t: numHeader('规模'), r: p => numCell(p.capacity, 1) },
          { k: 'loadRate', t: numHeader('负荷%'), r: p => metricCell(p.loadRate, 'load', 1) },
          { k: 'kwhT', t: numHeader('吨水电耗'), r: p => metricCell(p.kwhT, 'energy', 3) },
          { k: 'collectionRate', t: numHeader('收集率%'), r: p => metricCell(p.collectionRate, 'collection', 1) },
          { k: 'dailyCompRate', t: numHeader('达标率%'), r: p => metricCell(p.dailyCompRate, 'comp', 1) },
          { k: 'status', t: '状态', r: p => {
            const state = plantStates.get(p.plantId) || evaluatePlant(p)
            return <HudTag c={state.tone} title={state.detail}>{state.label}</HudTag>
          } },
          { k: 'overdueWorkOrders', t: numHeader('超期工单'), r: p => numCell(p.overdueWorkOrders, 0, '', posNum(p.overdueWorkOrders) ? 'var(--hud-danger)' : undefined) },
          { k: 'action', t: '运维联动', r: renderPlantActions },
        ]} /></div>}
      </HudPanel>
      <HudPanel title="共性问题" icon="alert" ext={<span style={EXT_ROW_STYLE}>
        <HudDeepLink inline to="/biz/work/alarms" params={{ regionId: sum.regionId, status: 'open' }}>预警处置</HudDeepLink>
        <HudDeepLink inline to="/biz/order/workorders" params={{ regionId: sum.regionId, overdue: posNum(sum.overdueWorkOrders) ? 1 : undefined }}>工单台账</HudDeepLink>
      </span>} bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 6, minHeight: 0, overflow: 'hidden' }}>
        <Load st={st} data={d && (d.commonIssues || [])} empty="当前区域未归纳出共性问题">
          <div style={{ minHeight: 0, overflowY: 'auto', paddingRight: 4 }}>{(d?.commonIssues || []).map(x => <div key={x.code} className="ck-note" style={{ borderBottom: '1px solid rgba(148,195,240,.12)', paddingBottom: 5, marginBottom: 5 }}>
            <b style={{ color: '#e2e8f0' }}>{x.title}</b> <HudTag c={x.severity === '高' ? 'red' : 'orange'}>{x.severity}</HudTag>
            <div>{x.metricSummary}</div>
            <div>{x.suggestion}</div>
          </div>)}</div>
        </Load>
        {sum.regionId != null && <HudKv cols={2} items={[
          { k: '吨水电耗', v: sum.kwhT, unit: 'kWh/m³', n: 3 },
          { k: '吨水药耗', v: sum.drugT, unit: 'g/m³', n: 1 },
        ]} />}
      </HudPanel>
    </div>
  </div>
}
