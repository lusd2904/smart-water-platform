// 底栏：水量平衡桑基、COD / 氨氮通量沿程、72 h 进厂水量。桑基在本页登记，不改公共 Chart 注册表文件。
import React, { useMemo, useState } from 'react'
import * as echarts from 'echarts/core'
import { SankeyChart } from 'echarts/charts'
import { fmt } from '../../../components/ui'
import { HudPanel, HudChart, HudTag, CaliberPopover, CompactEmpty } from '../../../components/hud'
import { INFLOW_TOTAL, inflowLines, inflowPlantNames, isDemoNote } from './normalize'
import { NoteLine } from './bits'
import './dispatch.css'

// 公共 Chart 注册表未含桑基图，本页自行注册（不改 ui-chart.jsx）。
echarts.use([SankeyChart])

const TIP = {
  backgroundColor: 'rgba(10,24,46,.92)',
  borderColor: 'rgba(56,189,248,.42)',
  borderWidth: 1,
  textStyle: { color: '#e2e8f0', fontSize: 12 },
}

function trimFixed(n, d) {
  return Number(n).toFixed(d).replace(/\.?0+$/, '')
}

function wanTick(v) {
  const n = Number(v)
  if (!Number.isFinite(n)) return ''
  const sign = n < 0 ? '-' : ''
  const a = Math.abs(n)
  if (a >= 10000) {
    const w = a / 10000
    const d = w >= 100 ? 0 : w >= 10 ? 1 : 2
    return `${sign}${trimFixed(w, d)}万`
  }
  if (a >= 100) return sign + String(Math.round(a))
  return sign + trimFixed(Math.round(a * 10) / 10, 1)
}

const TICK_LABEL = { color: '#b7cde3', fontSize: 11, margin: 4, formatter: wanTick }
const qualityText = q => ({ measured: '实测', estimated: '推算', missing: '缺测', stale: '过期', partial: '部分覆盖' }[q] || q || '缺测')
const measureText = k => ({ zoneIn: '片区入流', lift: '泵站提升', gravity: '重力直入', plantIn: '进厂', plantOut: '出厂', storage: '调蓄', cso: '溢流', river: '排河' }[k] || k)

function sankeyStage(n) {
  if (n.stage) return n.stage
  const name = n.name || ''
  if (/片区/.test(name)) return 'zone'
  if (/提升/.test(name)) return 'lift'
  if (/进厂/.test(name)) return 'plant'
  if (/调蓄/.test(name)) return 'storage'
  if (/溢流/.test(name)) return 'cso'
  if (/出厂/.test(name)) return 'out'
  if (/排河/.test(name)) return 'river'
  return ''
}

function sankeyShort(name, stage) {
  if (stage === 'river') return name
  const hash = (name.match(/#\d+$/) || [''])[0]
  const core = name.replace(/#\d+$/, '')
    .replace(/(片区|提升泵站|进厂|调蓄|溢流\(CSO\)|出厂)$/, '')
    .replace(/厂$/, '')
  if (stage === 'zone') return core + hash
  if (stage === 'plant') return `${core}进${hash}`
  if (stage === 'out') return `${core}出${hash}`
  if (stage === 'lift') return `${core}提${hash}`
  if (stage === 'storage') return `${core}蓄${hash}`
  if (stage === 'cso') return `${core}溢${hash}`
  return (core + hash) || name
}

function sankeyOption(sk) {
  const links = (sk?.links || []).filter(l => l.value > 0)
  if (!sk?.nodes?.length || !links.length) return null
  const used = new Set()
  links.forEach(l => { used.add(l.source); used.add(l.target) })
  const raw = sk.nodes.filter(n => used.has(n.name)).map(n => ({ ...n, stage: sankeyStage(n) }))
  if (!raw.length) return null
  const crowded = raw.length > 14
  const fontSize = raw.length > 28 ? 9 : crowded ? 10 : 11
  const nodes = raw.map(n => {
    const edge = n.stage === 'zone' || n.stage === 'river'
    const position = n.stage === 'zone' ? 'left' : 'right'
    return {
      name: n.name,
      stage: n.stage,
      est: n.est,
      bal: n.value,
      source: n.source,
      quality: n.quality,
      coverage: n.coverage,
      label: {
        show: !crowded || edge,
        position,
        distance: 2,
        color: '#cfe8ff',
        fontSize,
        formatter: () => sankeyShort(n.name, n.stage),
      },
    }
  })
  return {
    animation: false,
    tooltip: {
      ...TIP,
      trigger: 'item',
      formatter(p) {
        if (p.dataType === 'edge') {
          const v = p.data?.value
          return `${p.data?.source} → ${p.data?.target}<br/>${v == null ? '暂无' : `${fmt(v, 2)} 万m³`}${p.data?.origin ? `<br/>来源 ${p.data.origin}` : ''}`
        }
        const quality = qualityText(p.data?.quality)
        const v = p.data?.bal
        const value = v == null ? '' : '<br/>' + fmt(v, 2) + ' 万m³'
        const source = p.data?.source ? '<br/>来源 ' + p.data.source : ''
        const coverage = p.data?.coverage?.expected ? '<br/>时间覆盖 ' + p.data.coverage.samples + '/' + p.data.coverage.expected + '（' + fmt(p.data.coverage.percent, 0) + '%）' : ''
        return p.name + ' · ' + quality + value + source + coverage
      },
    },
    legend: { show: false },
    series: [{
      type: 'sankey',
      data: nodes,
      links,
      nodeWidth: 8,
      nodeGap: crowded ? 4 : 8,
      left: 48,
      right: 36,
      top: 4,
      bottom: 4,
      nodeAlign: 'justify',
      lineStyle: { color: 'gradient', opacity: 0.4 },
      itemStyle: { borderWidth: 0 },
      label: { color: '#cfe8ff', fontSize },
      labelLayout: { hideOverlap: true },
      emphasis: { focus: 'adjacency', label: { show: true, color: '#fff', fontSize } },
    }],
  }
}

function profileOption(cod, nh3) {
  const names = []
  const add = n => { if (n && !names.includes(n)) names.push(n) }
  ;(cod || []).forEach(x => add(x.name))
  ;(nh3 || []).forEach(x => add(x.name))
  if (!names.length) return null
  const point = (arr, n) => {
    const item = arr.find(x => x.name === n)
    return { value: item?.flux ?? null, quality: item?.quality || 'missing', source: item?.source || '', coverage: item?.coverage?.percent ?? null }
  }
  const codData = names.map(n => point(cod || [], n))
  const nh3Data = names.map(n => point(nh3 || [], n))
  return {
    animation: false,
    grid: { left: 34, right: 34, top: 30, bottom: names.length > 5 ? 30 : 18, containLabel: true },
    tooltip: { ...TIP, trigger: 'axis', formatter(params) {
      const list = Array.isArray(params) ? params : [params]
      const rows = list.map(p => {
        const d = p.data || {}
        const value = d.value == null ? '缺测' : `${fmt(d.value, 1)} kg`
        const quality = qualityText(d.quality)
        const coverage = d.coverage == null ? '' : ` · 覆盖 ${fmt(d.coverage, 0)}%`
        return `${p.marker || ''}${p.seriesName}：${value} · ${quality}${coverage}${d.source ? `<br/>来源 ${d.source}` : ''}`
      })
      return [list[0]?.axisValueLabel || '', ...rows].filter(Boolean).join('<br/>')
    } },
    legend: { top: 0, right: 0, itemWidth: 10, itemHeight: 6, textStyle: { fontSize: 11, color: '#b7cde3' } },
    xAxis: { type: 'category', data: names, axisLabel: { fontSize: 11, color: '#b7cde3', interval: 0, rotate: names.length > 5 ? 28 : 0 } },
    yAxis: [
      { type: 'value', splitNumber: 4, axisLabel: TICK_LABEL },
      { type: 'value', splitNumber: 4, splitLine: { show: false }, axisLabel: TICK_LABEL },
    ],
    series: [
      { name: 'COD', type: 'line', smooth: true, showSymbol: true, symbolSize: 5, data: codData },
      { name: '氨氮', type: 'line', yAxisIndex: 1, smooth: true, showSymbol: true, symbolSize: 5, data: nh3Data },
    ],
  }
}

function inflowTip(params) {
  const list = Array.isArray(params) ? params : [params]
  const rows = list.map(p => {
    const data = p.data && typeof p.data === 'object' && !Array.isArray(p.data) ? p.data : null
    const y = data ? data.value : p.value
    const outside = data ? data.value == null && !data.miss : y == null
    return { p, y, miss: data ? !!data.miss : y == null || y === '-', outside }
  }).filter(x => !x.outside)
  if (!rows.length) return ''
  const head = rows[0].p.axisValueLabel || list[0].axisValueLabel || ''
  const body = rows.map(({ p, y, miss }) => {
    const demo = String(p.seriesName || '').startsWith('外推') ? '（演示口径，非考核）' : ''
    const text = miss || y == null || y === '-' ? '缺测' : `${fmt(y, 1)} m³/h`
    return `${p.marker || ''}${p.seriesName}${demo}：${text}`
  })
  return [head, ...body].join('<br/>')
}

function hourLabel(t) {
  const d = new Date(t)
  const p = n => String(n).padStart(2, '0')
  return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:00`
}

function hourCats(actual, forecast) {
  const ts = [...actual, ...forecast].map(([t]) => t)
  if (!ts.length) return []
  const min = Math.min(...ts)
  const max = Math.max(...ts)
  const cats = []
  for (let t = min; t <= max; t += 60 * 60 * 1000) cats.push(t)
  return cats
}

function packHours(series, cats) {
  const m = new Map(series)
  const ts = series.map(([t]) => t)
  const min = ts.length ? Math.min(...ts) : null
  const max = ts.length ? Math.max(...ts) : null
  return cats.map(t => {
    const inside = min != null && t >= min && t <= max
    const v = m.has(t) ? m.get(t) : null
    return { value: v, miss: inside && v == null }
  })
}

function inflowOption(rows, plant) {
  const { actual, forecast } = inflowLines(rows, plant)
  const cats = hourCats(actual, forecast)
  if (!cats.length) return null
  const actualData = packHours(actual, cats)
  const forecastData = packHours(forecast, cats)
  const has = xs => xs.some(x => x.value != null)
  const series = []
  if (has(actualData)) {
    series.push({
      name: '实测', type: 'line', showSymbol: true, symbol: 'circle', symbolSize: 4,
      connectNulls: false, smooth: false, data: actualData,
      itemStyle: { color: '#3ff2ff' }, lineStyle: { width: 1.5, color: '#3ff2ff' },
    })
  }
  if (has(forecastData)) {
    series.push({
      name: '外推', type: 'line', showSymbol: false, connectNulls: false, smooth: false, data: forecastData,
      itemStyle: { color: '#ffb547' }, lineStyle: { type: 'dashed', width: 1.5, color: '#ffb547' },
    })
  }
  if (!series.length) return null
  return {
    animation: false,
    grid: { left: 8, right: 10, top: 24, bottom: 2, containLabel: true },
    tooltip: { ...TIP, trigger: 'axis', confine: true, formatter: inflowTip },
    legend: { top: 0, right: 0, itemWidth: 14, itemHeight: 6, textStyle: { fontSize: 11, color: '#b7cde3' } },
    xAxis: { type: 'category', data: cats.map(hourLabel), axisLabel: { fontSize: 11, color: '#b7cde3', hideOverlap: true, alignMinLabel: 'left', alignMaxLabel: 'right' } },
    yAxis: { type: 'value', name: 'm³/h', nameGap: 6, nameTextStyle: { fontSize: 10, color: '#7f9bb8', align: 'left' }, splitNumber: 4, axisLabel: TICK_LABEL },
    series,
  }
}

export default function BottomBar({ bal, inflowFallback }) {
  const d = bal.data
  const note = d?.note || ''
  const demo = isDemoNote(note) || d?.quality === 'mixed' || d?.quality === 'estimated'
  const sankey = useMemo(() => sankeyOption(d?.sankey), [d])
  const profile = useMemo(() => profileOption(d?.cod, d?.nh3), [d])
  const rows = d?.inflow72?.length ? d.inflow72 : (inflowFallback || [])
  const plants = useMemo(() => inflowPlantNames(rows), [rows])
  const [plant, setPlant] = useState(INFLOW_TOTAL)
  const current = plant === INFLOW_TOTAL || plants.includes(plant) ? plant : INFLOW_TOTAL
  const inflow = useMemo(() => inflowOption(rows, current), [rows, current])
  const inflowNote = d?.inflowNote || ''
  const closure = d?.closure
  const cobj = d?.closureObj
  const closureTip = [cobj?.note, cobj?.source, cobj?.coverage?.percent == null ? '' : `时间覆盖 ${fmt(cobj.coverage.percent, 0)}%`, closure == null ? '' : `闭合差 ${fmt(closure, 2)} 万m³`, cobj?.diffRate != null ? `${fmt(cobj.diffRate, 1)}%` : ''].filter(Boolean).join('；')
  const closureText = closure == null ? '闭合差 暂无' : `闭合差 ${fmt(closure, 2)}万${cobj?.diffRate != null ? ` ${fmt(cobj.diffRate, 1)}%` : ''}`
  const hasBalCaliber = Boolean(note || d?.plants?.length || d?.profile?.length || closureTip)
  return <div className="drh-bot">
    <HudPanel className="drh-panel-fit" title="水量平衡" icon="wave" ext={
      <span className="drh-bot-ext">
        <span className="drh-bot-closure" title={closureTip}>{closureText}</span>
        {hasBalCaliber && <CaliberPopover label="口径" title="水量平衡口径与逐厂时间覆盖率" width={420} direction="up" align="left">
          {closureTip && <div className="drh-caliber-pop-block"><b>闭合差说明</b><p>{closureTip}</p></div>}
          <NoteLine note={note} compact />
          {!!d?.plants?.length && <div className="drh-caliber-pop-block">
            <b>逐厂来源与时间覆盖率</b>
            <div className="drh-caliber-list">
              {d.plants.map(p => <div key={p.id}><b>{p.name}</b>：{p.measures.map(m => <span key={m.key}>{measureText(m.key)} {qualityText(m.quality)} {m.coverage?.percent == null ? '—' : `${m.coverage.percent}%`} · {m.source}；</span>)}</div>)}
            </div>
          </div>}
          {d?.profile?.length > 0 && <div className="drh-caliber-pop-block">
            <b>断面流量与水质口径</b>
            <div className="drh-caliber-list">
              {d.profile.map((p, idx) => <div key={p.label || idx}>{p.label}：流量{p.volumeQuality === 'missing' ? '缺测' : `${p.coverage?.percent ?? '—'}% 覆盖 ${p.volumeSource || ''}`}；COD {p.codQuality || '缺测'} {p.codSource || ''}；氨氮 {p.nh3Quality || '缺测'} {p.nh3Source || ''}</div>)}
            </div>
          </div>}
        </CaliberPopover>}
      </span>
    }>
      {bal.loading ? <div className="hud-skel" style={{ flex: 1 }} />
        : bal.error ? <div className="hud-empty">{bal.error}</div>
          : sankey ? <HudChart option={sankey} /> : <CompactEmpty title="暂无水量平衡数据" hint="厂站进出水数据接入后自动绘制" />}
    </HudPanel>
    <HudPanel className="drh-panel-fit" title="COD / 氨氮通量" icon="flask" ext={demo ? <HudTag c="yellow">推算 / 部分实测</HudTag> : null}>
      {bal.loading ? <div className="hud-skel" style={{ flex: 1 }} />
        : profile ? <HudChart option={profile} /> : <CompactEmpty title="暂无沿程通量数据" hint="在线水质与同步流量接入后展示" />}
    </HudPanel>
    <HudPanel className="drh-panel-fit" title="72 h 进厂水量" icon="trendUp" ext={
      <span className="drh-bot-ext">
        {inflowNote && <CaliberPopover label="口径" title="72h 进厂水量口径说明" width={340} direction="up" align="right">
          <NoteLine note={inflowNote} />
        </CaliberPopover>}
        <select className="drh-ipt" style={{ width: 108, height: 24, padding: '0 6px', colorScheme: 'dark' }}
          value={current} onChange={e => setPlant(e.target.value)} aria-label="选择厂" title="选择厂，默认合计">
          <option value={INFLOW_TOTAL}>{INFLOW_TOTAL}</option>
          {plants.map(n => <option key={n} value={n}>{n}</option>)}
        </select>
      </span>
    }>
      {bal.loading && !rows.length ? <div className="hud-skel" style={{ flex: 1 }} />
        : inflow ? <HudChart option={inflow} /> : <CompactEmpty title="暂无进厂水量" hint="进厂流量测点接入后展示" />}
    </HudPanel>
  </div>
}
