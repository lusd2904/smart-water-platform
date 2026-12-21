import React, { useMemo, useState } from 'react'
import { api, http, useApi } from '../../api'
import { useApp } from '../../ctx'
import { fmt } from '../../components/ui'
import {
  HudStage, HudCols, HudKpis, HudKpi, HudPanel, HudChart, HudKv,
  HudSeg, HudRankBar, HudAlertList, HudTag, CaliberPopover, CompactEmpty,
} from '../../components/hud'
import PlantMap from './PlantMap'
import { ck } from './api'
import { fetchIotOnline, iotPick } from '../../lib/iotOnline'
import { LIMITS_KEYS, byPlantMap } from './common'
import { mdhm } from './widgets'
import './cockpit.css'

// 集团综合调度驾驶舱（A 范式：全屏 GIS + 两侧浮层，纯态势展示与屏内空间联动）
const KPI_H = 96, GAP = 14, COL_W = 410
const C = { ok: '#3ff2ff', warn: '#ffc53d', bad: '#ff4d4f' }
const PLANT_LEGEND = [['#3ff2ff', '常态'], ['#ffc53d', '关注'], ['#ff4d4f', '告警']]
const INDUSTRY_KWH_BENCH = 0.33

const num = v => (v == null || v === '' || typeof v === 'boolean' || !Number.isFinite(Number(v))) ? null : Number(v)
const firstNum = (...values) => values.map(num).find(v => v != null) ?? null
const sumNums = values => {
  const valid = values.map(num).filter(v => v != null)
  return valid.length ? valid.reduce((a, b) => a + b, 0) : null
}
const toWanM3 = (value, unit) => {
  const v = num(value)
  if (v == null) return null
  if (unit === '万m³/d' || unit === '万m³') return v
  return v / 1e4
}
const pctTag = (v, d = 1) => (v == null ? '缺测' : `${fmt(v, d)}%`)

function OverviewBottomDock({ focusPlantName, onResetFocus, focusAlarmPlantId, isAlarmFocused, onToggleAlarmFocus }) {
  const [legendOpen, setLegendOpen] = useState(false)
  return (
    <div className="ck-ov-dock">
      <div className="ck-ov-dock-row">
        {focusPlantName && (
          <button
            type="button"
            className="ck-ov-pill on"
            onClick={onResetFocus}
            title="退出当前厂站聚焦，恢复全集团视野"
          >
            已聚焦 · {focusPlantName} · 全景复位
          </button>
        )}
        {focusAlarmPlantId != null && (
          <button
            type="button"
            className={'ck-ov-pill' + (isAlarmFocused ? ' on' : '')}
            aria-pressed={isAlarmFocused}
            onClick={onToggleAlarmFocus}
            title="在地图中定位当前重点预警厂站"
          >
            {isAlarmFocused ? '取消预警聚焦' : '定位预警厂站'}
          </button>
        )}
        <div className="ck-ov-legend" data-testid="map-legend">
          <button
            type="button"
            className={'ck-ov-pill' + (legendOpen ? ' on' : '')}
            aria-expanded={legendOpen}
            onClick={() => setLegendOpen(open => !open)}
          >
            {legendOpen ? '收起图例' : '图例'}
          </button>
          {legendOpen && (
            <div className="ck-ov-legend-pop ck-legend" role="list">
              {PLANT_LEGEND.map(([color, label]) => (
                <span key={label}><i style={{ background: color }} />{label}</span>
              ))}
              <span className="mu">圆点大小约等于规模</span>
            </div>
          )}
        </div>
      </div>
    </div>
  )
}

export default function Overview() {
  const { ver, org } = useApp()
  const dash = useApi(() => api.groupDashboard(), [ver]).data
  const net = useApi(() => api.netStats(), [ver]).data
  const dev = useApi(() => api.deviceStats(), [ver]).data
  const alarms = useApi(() => api.alarms({ status: 'open' }), [ver]).data
  const defs = useApi(() => api.metricDefs(), []).data
  const ext = useApi(() => ck.overviewExt(), [ver]).data
  const iotRaw = useApi(() => fetchIotOnline(), [ver]).data
  const iotM = iotPick(iotRaw)

  // 原水-供水保供、水量平衡、排水防汛与河库联调（只读接口，异常独立降级为 null）
  const supOvSt = useApi(() => http.get('/supply/overview').catch(() => null), [ver])
  const supT25St = useApi(() => http.get('/supply/t25/overview').catch(() => null), [ver])
  const supQualSt = useApi(() => http.get('/supply/quality/overview').catch(() => null), [ver])
  const wbSt = useApi(() => http.get('/t27/domain/water-balance').catch(() => null), [ver])
  const floodWlSt = useApi(() => http.get('/drainage/flood/waterlog').catch(() => null), [ver])
  const drDispSt = useApi(() => http.get('/drainage/dispatch/overview').catch(() => null), [ver])
  const hydResSt = useApi(() => http.get('/hydro/reservoir/overview').catch(() => null), [ver])
  const hydFloodSt = useApi(() => http.get('/hydro/flood/overview').catch(() => null), [ver])
  const carbonSt = useApi(() => http.get('/p5/cockpit/resources', { params: { preset: 'yesterday' } }).catch(() => null), [ver])
  const governanceSt = useApi(() => http.get('/cockpit/panorama/governance').catch(() => null), [ver])
  const governance = governanceSt.data

  const supOv = supOvSt.data
  const supT25 = supT25St.data
  const supQual = supQualSt.data
  const wb = wbSt.data
  const floodWl = floodWlSt.data
  const drDisp = drDispSt.data
  const hydRes = hydResSt.data
  const hydFlood = hydFloodSt.data
  const carbonRows = carbonSt.data?.rows

  const [rankBy, setRankBy] = useState('kwh_t')
  const [focusPlant, setFocusPlant] = useState(null)

  const toggleFocusPlant = plantId => {
    if (plantId == null) return
    setFocusPlant(prev => (prev != null && String(prev) === String(plantId) ? null : plantId))
  }

  const limits = useMemo(() => Object.fromEntries((defs || []).map(d => [d.code, d.limit])), [defs])
  const plants = dash?.plants || []
  const bp = byPlantMap(dash?.byPlant?.rows)
  const yd = dash?.yesterday?.rows?.[0] || {}

  // ---------- 1. 污水收集与减排口径 ----------
  const ydInflow = num(yd.inflow)
  const ydInflowWan = ydInflow != null ? ydInflow / 1e4 : null
  const ydPowerWan = num(yd.power) != null ? num(yd.power) / 1e4 : null
  const ydKwhT = num(yd.kwh_t)
  const pacV = num(yd.pac), carbonV = num(yd.carbon)
  const drugKg = pacV == null && carbonV == null ? null : (pacV ?? 0) + (carbonV ?? 0)
  const loadPct = dash?.capacity > 0 && ydInflow != null ? ydInflow / (dash.capacity * 1e4) * 100 : null

  // 四项出水综合达标率 + 分项达标统计 + 达标排放负荷
  const effluentStats = useMemo(() => {
    if (!dash || !defs) {
      return { compRate: null, compliantLoadWan: null, compliantLoadPct: null, byKey: [] }
    }
    let okSlots = 0, totalSlots = 0
    let measuredInflow = 0, compliantInflow = 0
    const acc = Object.fromEntries(LIMITS_KEYS.map(({ k, n }) => [k, { k, n, ok: 0, total: 0, sum: 0 }]))

    plants.forEach(p => {
      const r = bp[p.id] || {}
      let plantMeasured = 0, plantOk = true
      LIMITS_KEYS.forEach(({ k }) => {
        const v = num(r[k]), lim = num(limits[k])
        if (v != null && lim != null && lim > 0) {
          totalSlots++
          plantMeasured++
          acc[k].total++
          acc[k].sum += v
          if (v <= lim) {
            okSlots++
            acc[k].ok++
          } else {
            plantOk = false
          }
        }
      })
      const pInflow = num(r.inflow)
      if (plantMeasured > 0 && pInflow != null && pInflow >= 0) {
        measuredInflow += pInflow
        if (plantOk) compliantInflow += pInflow
      }
    })

    const byKey = LIMITS_KEYS.map(({ k, n }) => {
      const item = acc[k]
      return {
        k, n,
        rate: item.total ? item.ok / item.total * 100 : null,
        avg: item.total ? item.sum / item.total : null,
        limit: num(limits[k]),
        total: item.total,
      }
    })

    return {
      compRate: totalSlots ? okSlots / totalSlots * 100 : null,
      compliantLoadWan: measuredInflow > 0 ? compliantInflow / 1e4 : null,
      compliantLoadPct: measuredInflow > 0 ? compliantInflow / measuredInflow * 100 : null,
      byKey,
    }
  }, [dash, defs, plants, bp, limits])

  const comp = effluentStats.compRate
  const glowComp = comp == null ? null : comp >= 99 ? 'ok' : comp >= 95 ? 'warn' : 'danger'

  // 提质增效、许可日均达标与水厂进水 BOD5（严禁无分母时输出 0%）
  const efficiencySummary = ext?.efficiency?.summary || {}
  const efficiencyPlants = ext?.efficiency?.plants || []
  const complianceSummary = ext?.complianceToday?.summary || {}
  const compliancePlants = ext?.complianceToday?.plants || []
  const measuredDays30d = compliancePlants.reduce((s, p) => s + (num(p.measuredDays30d) ?? 0), 0)
  const permitDailyRate = measuredDays30d > 0 ? firstNum(complianceSummary.dailyRate30d) : null
  const collectionRate = efficiencyPlants.length > 0 && num(efficiencySummary.collectionRate) > 0
    ? num(efficiencySummary.collectionRate) : null
  const foreignWaterPct = efficiencyPlants.length > 0 ? num(efficiencySummary.avgForeignWaterPct) : null
  const bod5 = useMemo(() => {
    const valid = efficiencyPlants.filter(p => num(p.bodInAvg) != null && num(p.bodInAvg) > 0)
    if (!valid.length) return null
    const weighted = valid.reduce((s, p) => s + Number(p.bodInAvg) * (num(p.capacity) || 1), 0)
    const denom = valid.reduce((s, p) => s + (num(p.capacity) || 1), 0)
    return denom > 0 ? weighted / denom : null
  }, [efficiencyPlants])

  const tailwaterWan = toWanM3(wb?.balance?.tailwater?.value, wb?.balance?.tailwater?.unit)
  const reuseWan = toWanM3(wb?.balance?.reuse?.value, wb?.balance?.reuse?.unit)
  const grossCarbonT = useMemo(() => {
    if (!carbonRows?.length) return null
    const s = sumNums(carbonRows.map(r => r.grossKg))
    return s != null ? s / 1000 : null
  }, [carbonRows])
  const greenGenMwh = useMemo(() => {
    if (!carbonRows?.length) return null
    const pv = sumNums(carbonRows.map(r => r.pv_gen)) ?? 0
    const bio = sumNums(carbonRows.map(r => r.gen)) ?? 0
    const hasAny = carbonRows.some(r => num(r.pv_gen) != null || num(r.gen) != null)
    return hasAny ? (pv + bio) / 1000 : null
  }, [carbonRows])

  // ---------- 2. 原水-供水保供口径（CJJ 92 RBL 缺测绝不回填 NRW）----------
  const supplyKpi = supOv?.kpi || {}
  const supplyTotalWan = num(supplyKpi.supplyY)
  const salesTotalWan = num(supplyKpi.salesY)
  const nrwPct = num(supplyKpi.nrw)
  const rblPct = num(supT25?.cjj92?.rblPct)
  const cjjGrade = supT25?.cjj92?.grade && supT25.cjj92.grade !== '--' ? supT25.cjj92.grade : null
  const supplyLoadPct = num(supplyKpi.loadRate)
  const pressRate = num(supplyKpi.pressRate)

  const supQualKpi = supQual?.kpi || {}
  const supQualKinds = supQual?.byKind || []
  const kindRate = kind => {
    const item = supQualKinds.find(x => x.kind === kind)
    return item && item.n > 0 ? num(item.rate) : null
  }
  const factoryQualRate = kindRate('factory')
  const networkQualRate = kindRate('network')
  const tapQualRate = kindRate('tap')
  const clRate = (num(supQualKpi.known) ?? 0) > 0 ? num(supQualKpi.clRate) : null
  const turbRate = (num(supQualKpi.known) ?? 0) > 0 ? num(supQualKpi.turbRate) : null
  const qualAllRate = (num(supQualKpi.known) ?? 0) > 0
    ? firstNum(supQualKpi.rate, supplyKpi.qualityRate)
    : ((num(supplyKpi.qualityKnown) ?? 0) > 0 ? num(supplyKpi.qualityRate) : null)

  // ---------- 3. 泵站防汛与河库联调口径 ----------
  const floodSummary = floodWl?.summary || {}
  const floodAssessment = floodSummary.assessment || {}
  const hasMeasuredFlood = floodAssessment.source === 'measured' && (num(floodAssessment.eligiblePoints) ?? 0) > 0
  const floodMeasuredRisk = hasMeasuredFlood
    ? (num(floodAssessment.red) ?? 0) + (num(floodAssessment.yellow) ?? 0)
    : null
  const rain24Mm = hydFlood?.h24?.quality && hydFlood.h24.quality !== 'missing' ? num(hydFlood?.h24?.mm) : null
  const rain24Class = rain24Mm != null ? hydFlood?.h24?.class : null

  const minPumpMargin = useMemo(() => {
    const rows = (drDisp?.levelTop || []).filter(x => num(x.margin) != null && x.quality !== 'missing')
    if (!rows.length) return null
    return rows.reduce((best, cur) => (Number(cur.margin) < Number(best.margin) ? cur : best), rows[0])
  }, [drDisp])

  const hydKpi = hydRes?.kpi || {}
  const hydStorageRate = hydRes?.quality && hydRes.quality !== 'missing' ? num(hydKpi.rate) : null
  const hydOverLimit = hydRes?.quality && hydRes.quality !== 'missing' ? num(hydKpi.overLimit) : null
  const hydUnitsOn = hydRes?.quality && hydRes.quality !== 'missing' ? num(hydKpi.unitsOn) : null
  const hydUnitsTotal = hydRes?.quality && hydRes.quality !== 'missing' ? num(hydKpi.units) : null
  const hydUnitsText = hydUnitsTotal != null && hydUnitsTotal > 0 ? `${fmt(hydUnitsOn ?? 0, 0)}/${fmt(hydUnitsTotal, 0)}` : null
  const minResMargin = useMemo(() => {
    const rows = (hydRes?.reservoirs || []).filter(r => num(r.gap) != null)
    if (!rows.length) return null
    const tightest = rows.reduce((best, cur) => (Number(cur.gap) > Number(best.gap) ? cur : best), rows[0])
    return { name: tightest.name, margin: -Number(tightest.gap), state: tightest.state }
  }, [hydRes])
  const storageAvailRate = drDisp?.storage?.quality && drDisp.storage.quality !== 'missing'
    ? num(drDisp?.storage?.availRate) : null

  // ---------- 4. 趋势 / 设备 / 排行 / 预警 ----------
  const trendRows = useMemo(() => {
    const today = new Date(), p2 = n => String(n).padStart(2, '0')
    const td = `${today.getFullYear()}-${p2(today.getMonth() + 1)}-${p2(today.getDate())}`
    return (dash?.trend?.rows || []).filter(r => r.dim !== td)
  }, [dash])
  const trendOpt = useMemo(() => ({
    grid: { left: 42, right: 42, top: 32, bottom: 20 },
    legend: { top: 0, left: 'center', itemWidth: 12, itemHeight: 8 },
    tooltip: { trigger: 'axis' },
    xAxis: { type: 'category', data: trendRows.map(r => r.dim.slice(5)), axisLabel: { fontSize: 11 } },
    yAxis: [{ type: 'value', name: '万m³' }, { type: 'value', name: '万kWh', splitLine: { show: false } }],
    series: [
      {
        name: '处理水量', type: 'bar', barWidth: '55%',
        data: trendRows.map(r => num(r.inflow) != null ? +(Number(r.inflow) / 1e4).toFixed(2) : null),
        itemStyle: { color: { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: '#38bdf8' }, { offset: 1, color: 'rgba(56,189,248,.12)' }] } },
      },
      {
        name: '用电量', type: 'line', yAxisIndex: 1, smooth: true, symbol: 'none',
        data: trendRows.map(r => num(r.power) != null ? +(Number(r.power) / 1e4).toFixed(2) : null),
        lineStyle: { color: '#fbbf24', width: 2 }, itemStyle: { color: '#fbbf24' }, areaStyle: { color: 'rgba(251,191,36,.08)' },
      },
    ],
  }), [trendRows])

  const RANK = {
    kwh_t: { n: '电耗', u: 'kWh/m³', asc: true, f: p => bp[p.id]?.kwh_t, d: 3 },
    inflow: { n: '水量', u: '万m³', f: p => (num(bp[p.id]?.inflow) != null ? Number(bp[p.id].inflow) / 1e4 : null), d: 2 },
    load: { n: '负荷', u: '%', f: p => (num(bp[p.id]?.inflow) != null && p.capacity > 0 ? Number(bp[p.id].inflow) / (p.capacity * 1e4) * 100 : null), d: 1 },
  }
  const rank = useMemo(() => {
    if (!dash) return { items: null }
    const R = RANK[rankBy]
    const list = plants.map(p => ({ id: p.id, name: p.shortName, v: R.f(p) }))
      .filter(x => x.v != null && Number.isFinite(x.v))
      .sort((a, b) => (R.asc ? a.v - b.v : b.v - a.v))
    const avg = list.length ? list.reduce((s, x) => s + x.v, 0) / list.length : null
    return {
      items: list.map(x => ({
        ...x,
        v: +x.v.toFixed(R.d),
        c: rankBy === 'kwh_t' ? (x.v > INDUSTRY_KWH_BENCH ? 'warn' : x.v <= 0.27 ? 'ok' : undefined) : undefined,
      })),
      avg,
      R,
    }
  }, [dash, rankBy, plants, bp])

  const openBy = useMemo(() => {
    const n = {}, lv1 = {}
    ;(alarms?.list || []).forEach(a => {
      if (a.plantId != null) {
        n[a.plantId] = (n[a.plantId] || 0) + 1
        if (a.level === 1) lv1[a.plantId] = 1
      }
    })
    return { n, lv1 }
  }, [alarms])

  const focusAlarmPlantId = useMemo(() => {
    const list = alarms?.list || []
    const firstLv1 = list.find(a => a.level === 1 && a.plantId != null)
    if (firstLv1) return firstLv1.plantId
    const firstAny = list.find(a => a.plantId != null)
    if (firstAny) return firstAny.plantId
    return plants.find(p => openBy.n[p.id] > 0)?.id ?? null
  }, [alarms, plants, openBy])

  const focusedPlantName = useMemo(() => {
    if (focusPlant == null) return null
    const found = plants.find(p => String(p.id) === String(focusPlant))
    return found?.shortName || found?.name || null
  }, [plants, focusPlant])

  const mapItems = useMemo(() => {
    if (!dash) return null
    const orgById = Object.fromEntries((dash.plantOrgs || []).map(o => [o.id, o]))
    const maxCap = Math.max(...plants.map(p => p.capacity), 1)
    return plants.map(p => {
      const o = orgById[p.orgId] || {}, r = bp[p.id] || {}
      const bad = LIMITS_KEYS.some(({ k }) => limits[k] && num(r[k]) != null && Number(r[k]) > limits[k])
      const color = bad ? C.bad : openBy.lv1[p.id] ? C.warn : C.ok
      const st = bad ? '昨日出水超限' : openBy.lv1[p.id] ? '存在一级预警' : '运行正常'
      const infVal = num(r.inflow)
      const loadVal = infVal != null && p.capacity > 0 ? infVal / (p.capacity * 1e4) * 100 : null
      return {
        id: p.id, name: p.name, lat: o.lat, lng: o.lng, size: p.capacity / maxCap, color, label: p.shortName,
        popup: `<h4>${p.name}</h4>
          <div class="r"><span>运行状态</span><b style="color:${color}">${st}</b></div>
          <div class="r"><span>设计规模</span><b>${p.capacity} 万m³/d${p.district ? ' · ' + p.district : ''}</b></div>
          <div class="r"><span>昨日处理水量（负荷）</span><b>${infVal != null ? fmt(infVal / 1e4, 2) + ' 万m³' : '--'}（${fmt(loadVal, 1)}%）</b></div>
          <div class="r"><span>吨水电耗</span><b>${fmt(r.kwh_t, 3)} kWh/m³</b></div>
          <div class="r"><span>出水 COD / 氨氮</span><b>${fmt(r.cod_out, 1)} / ${fmt(r.nh3_out, 2)} mg/L</b></div>
          <div class="r"><span>出水 TN / TP</span><b>${fmt(r.tn_out, 1)} / ${fmt(r.tp_out, 2)} mg/L</b></div>
          <div class="r"><span>未关闭预警</span><b>${alarms ? (openBy.n[p.id] ?? 0) + ' 条' : '--'}</b></div>`,
      }
    })
  }, [dash, openBy, defs, alarms, plants, bp, limits])

  // 管网 / 设备统计
  const sum = (arr, f = x => x.n) => (arr || []).reduce((s, x) => s + (num(f(x)) ?? 0), 0)
  const segLen = net?.segments?.length ? sum(net.segments, x => x.len) : null
  const devHasData = Boolean(dev?.byStatus?.length)
  const devTotal = devHasData ? sum(dev.byStatus) : null
  const devRun = devHasData ? sum(dev.byStatus.filter(s => s.status === 'running')) : null
  const devFault = devHasData ? sum(dev.byStatus.filter(s => s.status === 'fault')) : null
  const devHealthRate = devTotal ? (devTotal - (devFault ?? 0)) / devTotal * 100 : null

  const iotOnlineText = iotM?.online === 0 && num(net?.monitorOnline) > 0
    ? `${fmt(net.monitorOnline, 0)}/${fmt(net.monitorPoints, 0)}`
    : iotM ? `${fmt(iotM.online, 0)}/${fmt(iotM.devices, 0)} (${fmt(iotM.rate, 1)}%)`
      : net ? `${fmt(net.monitorOnline, 0)}/${fmt(net.monitorPoints, 0)}` : '--'

  const alarmSla = ext?.alarmSla || {}
  const alarmLv = alarmSla.openByLevel || {}
  const alarmItems = alarms ? (alarms.list || []).slice(0, 12).map(a => ({
    id: a.id, lv: a.level, src: a.source, title: `${a.plantName || ''} · ${a.title}`, time: mdhm(a.createdAt),
    onClick: a.plantId != null ? () => toggleFocusPlant(a.plantId) : undefined,
  })) : null

  const left = <>
    <HudPanel
      title="原水-供水保供"
      icon="drop"
      flex={1}
      bodyStyle={{ display: 'flex', flexDirection: 'column', justifyContent: 'space-between', gap: 6, overflow: 'auto' }}
      ext={<CaliberPopover label="口径" title="原水与供水保障口径" width={340}>
        <p><b>水量与产销差：</b>取自供水日计量台账；缺测时保持「--」，不补零。</p>
        <p><b>CJJ 92 修正漏损率 RBL：</b>仅在具备同日计量与修正项时评定，缺测时不以产销差 NRW 回填。</p>
        <p><b>余氯与浊度：</b>仅统计有效在线实测测点，缺测点位不计入合格率分母。</p>
      </CaliberPopover>}
    >
      {supOvSt.loading && supQualSt.loading ? <div className="hud-skel" style={{ height: 120 }} /> : <>
        <HudKv cols={3} items={[
          { k: '昨日供水总量', v: supplyTotalWan, unit: '万m³', n: 2, color: supplyTotalWan != null ? 'var(--hud-primary)' : undefined },
          { k: '综合产销差 NRW', v: nrwPct, unit: '%', n: 2, color: nrwPct == null ? undefined : nrwPct > 12 ? 'var(--hud-danger)' : nrwPct > 10 ? 'var(--hud-warn)' : 'var(--hud-ok)' },
          { k: '修正漏损 RBL', v: rblPct, unit: '%', n: 2, color: rblPct == null ? undefined : rblPct <= 9 ? 'var(--hud-ok)' : 'var(--hud-warn)' },
          { k: '余氯达标率', v: clRate, unit: '%', n: 1, color: clRate == null ? undefined : clRate >= 99 ? 'var(--hud-ok)' : 'var(--hud-warn)' },
          { k: '浊度达标率', v: turbRate, unit: '%', n: 1, color: turbRate == null ? undefined : turbRate >= 99 ? 'var(--hud-ok)' : 'var(--hud-warn)' },
          { k: '水质综合达标', v: qualAllRate, unit: '%', n: 1, color: qualAllRate == null ? undefined : qualAllRate >= 99 ? 'var(--hud-ok)' : 'var(--hud-warn)' },
        ]} />
        <div className="ck-ov-strip">
          <span>出厂水 <b>{pctTag(factoryQualRate)}</b></span>
          <span>管网水 <b>{pctTag(networkQualRate)}</b></span>
          <span>末梢水 <b>{pctTag(tapQualRate)}</b></span>
          <span>压力 <b>{pctTag(pressRate)}</b></span>
          <HudTag c={rblPct == null ? 'gray' : rblPct <= 9 ? 'green' : 'orange'}>
            {rblPct != null ? `RBL ${cjjGrade || '已核'}` : 'RBL 缺测'}
          </HudTag>
        </div>
        <div className="ck-ov-foot-meta">
          <span>水厂 {supplyKpi.plants ?? '--'} 座 · 水源 {supplyKpi.sources ?? '--'} 处</span>
          <span>售水 {salesTotalWan != null ? `${fmt(salesTotalWan, 2)} 万m³` : '--'} · 负荷 {supplyLoadPct != null ? `${fmt(supplyLoadPct, 1)}%` : '--'}</span>
        </div>
      </>}
    </HudPanel>

    <HudPanel
      title="污水收集与减排"
      icon="flask"
      flex={1.15}
      bodyStyle={{ display: 'flex', flexDirection: 'column', justifyContent: 'space-between', gap: 6, overflow: 'auto' }}
      ext={<CaliberPopover label="口径" title="污水收集、平衡与减排口径" width={360}>
        <p><b>进/出水量平衡：</b>进水取昨日污水厂累计进水；尾水与再生回用取水量平衡接口，缺项留空。</p>
        <p><b>达标排放负荷：</b>仅汇总昨日 COD、氨氮、TN、TP 已测指标全达标厂站的进水规模。</p>
        <p><b>吨水电耗对标：</b>对照行业参考基准 {INDUSTRY_KWH_BENCH} kWh/m³。</p>
      </CaliberPopover>}
    >
      {!dash ? <div className="hud-skel" style={{ height: 120 }} /> : <>
        <HudKv cols={4} items={[
          { k: '昨日进水', v: ydInflowWan, unit: '万m³', n: 2 },
          { k: '尾水排江', v: tailwaterWan, unit: '万m³', n: 2 },
          { k: '达标排放负荷', v: effluentStats.compliantLoadWan, unit: '万m³', n: 2, color: effluentStats.compliantLoadWan != null ? 'var(--hud-ok)' : undefined },
          { k: '吨水电耗', v: ydKwhT, unit: 'kWh/m³', n: 3, color: ydKwhT == null ? undefined : ydKwhT <= INDUSTRY_KWH_BENCH ? 'var(--hud-ok)' : 'var(--hud-warn)' },
        ]} />
        <div className="ck-ov-subgrid">
          {effluentStats.byKey.map(item => (
            <div className="ck-ov-chip" key={item.k}>
              <span>{item.n}</span>
              <b className="ck-num" style={{ color: item.rate == null ? 'var(--hud-t3)' : item.rate >= 99 ? 'var(--hud-ok)' : item.rate >= 95 ? 'var(--hud-warn)' : 'var(--hud-danger)' }}>
                {item.rate != null ? `${fmt(item.rate, 0)}%` : '缺测'}
              </b>
              <small className="ck-num">{item.avg != null ? `${fmt(item.avg, item.k === 'tp_out' || item.k === 'nh3_out' ? 2 : 1)}/${item.limit}` : '--'}</small>
            </div>
          ))}
        </div>
        <div className="ck-ov-strip">
          <span>集中收集 <b>{pctTag(collectionRate)}</b></span>
          <span>外水 <b>{pctTag(foreignWaterPct)}</b></span>
          <span>BOD₅ <b>{bod5 != null ? `${fmt(bod5, 1)}` : '--'}</b></span>
          <HudTag c={ydKwhT == null ? 'gray' : ydKwhT <= INDUSTRY_KWH_BENCH ? 'green' : 'orange'}>
            {ydKwhT == null ? '电耗缺测' : ydKwhT <= INDUSTRY_KWH_BENCH ? `≤基准 ${INDUSTRY_KWH_BENCH}` : `>基准 ${INDUSTRY_KWH_BENCH}`}
          </HudTag>
        </div>
        <div className="ck-ov-foot-meta">
          <span>药耗 {drugKg != null ? `${fmt(drugKg / 1e3, 1)} t` : '--'} · 达标占比 {effluentStats.compliantLoadPct != null ? `${fmt(effluentStats.compliantLoadPct, 1)}%` : '--'} · 回用 {reuseWan != null ? `${fmt(reuseWan, 2)} 万m³` : '--'}</span>
          <span>碳排 {grossCarbonT != null ? `${fmt(grossCarbonT, 1)} t` : '--'} · 绿电 {greenGenMwh != null ? `${fmt(greenGenMwh, 1)} MWh` : '--'}</span>
        </div>
      </>}
    </HudPanel>

    <HudPanel
      title="近30天量耗趋势"
      icon="chart"
      flex={0.95}
      ext={<span className="ck-panel-sub">水量与用电</span>}
      bodyStyle={{ display: 'flex', flexDirection: 'column', overflow: 'hidden', padding: '6px 10px' }}
    >
      {!dash ? <div className="hud-skel" style={{ flex: 1 }} /> : !trendRows.length
        ? <CompactEmpty title="暂无趋势数据" hint="日累计水量与用电归档后展示" />
        : <HudChart option={trendOpt} />}
    </HudPanel>
  </>

  const right = <>
    <HudPanel
      title="泵站防汛与河库联调"
      icon="cloudRain"
      flex={1.08}
      bodyStyle={{ display: 'flex', flexDirection: 'column', justifyContent: 'space-between', gap: 6, overflow: 'auto' }}
      ext={<CaliberPopover label="口径" title="防汛积水、泵站与河库联调口径" width={360}>
        <p><b>积水风险：</b>仅统计新鲜在线物联网实测点位；传感未接入或陈旧时不以台账演示数据冒充实时告警。</p>
        <p><b>水位裕度：</b>泵站前池裕度 = 警戒液位 − 实测液位；水库汛限裕度 = 汛限水位 − 当前水位（负值表示超限）。</p>
      </CaliberPopover>}
    >
      {hydResSt.loading && floodWlSt.loading && !dev ? <div className="hud-skel" style={{ height: 120 }} /> : <>
        <HudKv cols={3} items={[
          {
            k: '实时积水超阈',
            v: floodMeasuredRisk,
            unit: floodMeasuredRisk != null ? '处' : '',
            n: 0,
            color: floodMeasuredRisk == null ? undefined : floodMeasuredRisk > 0 ? 'var(--hud-danger)' : 'var(--hud-ok)',
          },
          {
            k: '泵闸在运机组',
            v: hydUnitsText,
            unit: hydUnitsText ? '台' : '',
          },
          {
            k: '设备完好率',
            v: devHealthRate,
            unit: '%',
            n: 1,
            color: devHealthRate == null ? undefined : devHealthRate >= 95 ? 'var(--hud-ok)' : 'var(--hud-warn)',
          },
          {
            k: '前池最小裕度',
            v: minPumpMargin ? Number(minPumpMargin.margin) : null,
            unit: 'm',
            n: 2,
            color: !minPumpMargin ? undefined : Number(minPumpMargin.margin) < 0 ? 'var(--hud-danger)' : Number(minPumpMargin.margin) < 0.5 ? 'var(--hud-warn)' : 'var(--hud-ok)',
          },
          {
            k: '汛限最小裕度',
            v: minResMargin ? minResMargin.margin : null,
            unit: 'm',
            n: 2,
            color: !minResMargin ? undefined : minResMargin.margin < 0 ? 'var(--hud-danger)' : minResMargin.margin < 0.3 ? 'var(--hud-warn)' : 'var(--hud-ok)',
          },
          {
            k: '24h 最大降雨',
            v: rain24Mm,
            unit: 'mm',
            n: 1,
          },
        ]} />
        <div className="ck-ov-strip">
          <span>积水实测 <b>{hasMeasuredFlood ? `红${floodAssessment.red ?? 0}/黄${floodAssessment.yellow ?? 0}` : '缺测'}</b></span>
          <span>水库蓄水 <b>{hydStorageRate != null ? `${fmt(hydStorageRate, 1)}%` : '--'}</b></span>
          <span>超汛限 <b>{hydOverLimit != null ? `${fmt(hydOverLimit, 0)} 座` : '--'}</b></span>
          <span>调蓄可用 <b>{storageAvailRate != null ? `${fmt(storageAvailRate, 1)}%` : '缺测'}</b></span>
        </div>
        <div className="ck-ov-foot-meta">
          <span>{minPumpMargin ? `前池：${minPumpMargin.name}` : '前池：缺测'} · {minResMargin ? `水库：${minResMargin.name}` : '水库：--'}{rain24Class ? ` · 雨量${rain24Class}` : ''}</span>
          <span>管网 {segLen != null ? `${fmt(segLen, 0)} km` : '--'} · 在线 {iotOnlineText}</span>
        </div>
      </>}
    </HudPanel>

    <HudPanel
      className="ck-rank-panel"
      title="各厂对标排行（昨日）"
      icon="target"
      flex={1.02}
      ext={<HudSeg items={Object.entries(RANK).map(([k, r]) => ({ k, t: r.n }))} value={rankBy} onChange={setRankBy} />}
    >
      {rank.R && (
        <div className="ck-rank-meta">
          <span>{rank.R.asc ? '越低越优' : '越高越优'} · {rank.R.u}{rankBy === 'kwh_t' ? ` · 基准 ≤${INDUSTRY_KWH_BENCH}` : ''}</span>
          {rank.avg != null && <span>均值 <b className="ck-num">{fmt(rank.avg, rank.R.d)}</b></span>}
        </div>
      )}
      <HudRankBar
        items={rank.items}
        unit={rank.R?.u === '%' ? '%' : ''}
        n={rank.R?.d ?? 1}
        avg={rank.avg ?? undefined}
        limit={plants.length || 8}
        onItem={x => toggleFocusPlant(x.id)}
      />
    </HudPanel>

    <HudPanel
      className="ck-alert-panel"
      title="实时预警分布"
      icon="alert"
      flex={1.05}
      bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 6 }}
      ext={<span>未关闭 <b className="ck-num" style={{ color: dash?.openAlarms > 0 ? 'var(--hud-warn)' : undefined }}>{fmt(alarms?.total ?? dash?.openAlarms, 0)}</b> 条</span>}
    >
      <div className="ck-ov-alarm-dist">
        <span className="lv1">一级 <b>{fmt(alarmLv.l1, 0)}</b></span>
        <span className="lv2">二级 <b>{fmt(alarmLv.l2, 0)}</b></span>
        <span className="lv3">三级 <b>{fmt(alarmLv.l3, 0)}</b></span>
        <span className="ovd">超时 <b>{fmt(alarmSla.overdueCount, 0)}</b></span>
        <span className="ai">AI <b>{fmt(dash?.aiAlarms, 0)}</b></span>
      </div>
      <HudAlertList
        items={alarmItems}
        empty="暂无未关闭预警"
        act={a => a.src === 'ai' ? <HudTag c="ai">AI</HudTag> : a.src === 'video' ? <HudTag c="orange">视频</HudTag> : null}
      />
    </HudPanel>
  </>

  return <HudStage bg={<div className="ck-stage-map" style={{ position: 'absolute', inset: 0 }}>
    <PlantMap items={mapItems} focusId={focusPlant} showStorm={false} fitPad={{ paddingTopLeft: [500, 260], paddingBottomRight: [500, 120] }} />
    <div className="ck-map-grid" aria-hidden="true" />
    <div className="ck-map-orbit" aria-hidden="true" />
  </div>}>
    <div className="ck-overview-shell">
      <div className="ck-ov-kpis">
        <HudKpis>
          <HudKpi
            kind="dual"
            k="接入厂站 / 设计规模"
            icon="factory"
            title={org?.name}
            sv={[
              { k: '污水厂', v: dash?.plantCount, unit: '座', n: 0 },
              { k: '日规模', v: dash?.capacity, unit: '万m³/d', n: 1 },
            ]}
          />
          <HudKpi
            kind="gauge"
            k="昨日污水处理量"
            icon="drop"
            v={ydInflowWan}
            n={2}
            unit="万m³"
            pct={loadPct}
            sub={`负荷 ${loadPct != null ? fmt(loadPct, 1) + '%' : '--'} · 供水 ${supplyTotalWan != null ? fmt(supplyTotalWan, 1) + ' 万m³' : '缺测'}`}
          />
          <HudKpi
            k="综合吨水电耗"
            icon="zap"
            v={ydKwhT}
            n={3}
            unit="kWh/m³"
            sub={`用电 ${ydPowerWan != null ? fmt(ydPowerWan, 2) + ' 万kWh' : '缺测'} · 数据质量 ${governance?.warehouse?.qualityScore == null ? '--' : fmt(governance.warehouse.qualityScore, 1) + '分'} · 数据日 ${governance?.warehouse?.statDay ?? '--'} · 绿电占比 ${governance?.greenSharePct == null ? '--' : fmt(governance.greenSharePct, 1) + '%'} · 基准 ≤${INDUSTRY_KWH_BENCH}`}
          />
          <HudKpi
            k="出水四项达标率"
            icon="shield"
            v={comp}
            n={1}
            unit="%"
            glow={glowComp}
            sub={`COD/氨氮/TN/TP · 监管上报 ${governance?.reports?.submittedRatePct == null ? '--' : fmt(governance.reports.submittedRatePct, 1) + '%'} · ESG ${governance?.esg?.latest?.rating ?? '--'} / ${governance?.esg?.latest?.score == null ? '--' : fmt(governance.esg.latest.score, 1)}`}
          />
          <HudKpi
            kind="dual"
            k="运行预警 / AI 研判"
            icon="alert"
            glow={dash?.openAlarms > 0 ? 'warn' : null}
            onClick={focusAlarmPlantId != null ? () => toggleFocusPlant(focusAlarmPlantId) : undefined}
            title={focusAlarmPlantId != null ? (String(focusPlant) === String(focusAlarmPlantId) ? '点击取消聚焦，返回全景' : '点击聚焦预警厂站') : '当前暂无未关闭预警厂站'}
            sv={[
              { k: '未关闭预警', v: dash?.openAlarms, unit: '条', n: 0, color: dash?.openAlarms > 0 ? 'var(--hud-warn)' : undefined },
              { k: 'AI 预警', v: dash?.aiAlarms, unit: '条', n: 0, color: 'var(--hud-ai)' },
            ]}
          />
        </HudKpis>
      </div>

      <div className="ck-overview-columns" style={{ position: 'absolute', inset: 0, pointerEvents: 'none' }}>
        <HudCols top={KPI_H + GAP} bottom="calc(var(--hud-copilot-safe-h, 60px) + 22px)" width={COL_W} left={left} right={right} />
      </div>

      <OverviewBottomDock
        focusPlantName={focusedPlantName}
        onResetFocus={() => setFocusPlant(null)}
        focusAlarmPlantId={focusAlarmPlantId}
        isAlarmFocused={focusAlarmPlantId != null && String(focusPlant) === String(focusAlarmPlantId)}
        onToggleAlarmFocus={() => toggleFocusPlant(focusAlarmPlantId)}
      />
    </div>
  </HudStage>
}
