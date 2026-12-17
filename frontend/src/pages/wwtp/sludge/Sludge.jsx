import { PlantDetail } from '../shared/P5Plant'
import React, { useEffect, useMemo, useState } from 'react'
import { api, http } from '../../../api'
import { DataTable, fmt } from '../../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudChart, HudSeg, HudDropdown, Icon } from '../../../components/hud'
import { toSeries, LEG } from '../shared/common'
import { shortDim } from '../shared/wapi'
import { HudRange, WwTop, WwCap, Loading, Empty } from '../shared/hud'
import '../shared/wwtp.css'
import SludgeBalance from './SludgeBalance'
import { sludgeBalance } from '../pro/processModel'

const RANGES = [{ k: '7d', t: '近7天', preset: 'last_7d' }, { k: '30d', t: '近30天', preset: 'last_30d' }, { k: 'tm', t: '本月', preset: 'this_month' }]
const EF = 0.5703 // 全国电网平均排放因子 tCO2/MWh（生态环境部 2022 年度），用于电耗间接碳排估算
const M = ['inflow', 'sludge', 'power', 'carbon', 'pac', 'pv_gen']
const NUM_STYLE = { fontVariantNumeric: 'tabular-nums' }
const nz = v => v === null || v === undefined || v === '' || !Number.isFinite(Number(v)) ? null : Number(v)
const divN = (v, k = 1) => { const x = nz(v); return x == null ? null : x / k }
// 光伏：自发自用率 = 光伏发电量 / 用电量（%），光伏减排 = 光伏发电量 / 1000 × EF（tCO₂e）
const pvOf = r => r && nz(r.pv_gen) != null ? { pvr: nz(r.power) ? nz(r.pv_gen) / nz(r.power) * 100 : null, pvco2: nz(r.pv_gen) / 1000 * EF } : {}
// 吨水指标：泥量 t/万m³，电耗 kWh/m³，药耗 g/m³
const per = r => {
  const inf = nz(r?.inflow)
  if (!r || !inf) return pvOf(r)
  const sl = nz(r.sludge), pw = nz(r.power), cb = nz(r.carbon), pc = nz(r.pac)
  return {
    sl: sl != null ? sl / (inf / 1e4) : null,
    kwh: pw != null ? pw / inf : null,
    c: cb != null ? cb * 1000 / inf : null,
    p: pc != null ? pc * 1000 / inf : null,
    ...pvOf(r),
  }
}
const CMP = [
  ['kwh', '吨水电耗', 'kWh/m³', 3], ['c', '吨水碳源', 'g/m³', 1], ['p', '吨水PAC', 'g/m³', 1], ['sl', '吨水泥量', 't/万m³', 2], ['sludge', '污泥产量', 't', 1], ['pvr', '自发自用率', '%', 1],
]
const sumRows = list => {
  if (!list.length) return {}
  const out = {}
  for (const k of M) {
    let acc = 0, has = false
    for (const r of list) {
      const v = nz(r[k])
      if (v != null) { acc += v; has = true }
    }
    out[k] = has ? acc : null
  }
  return out
}
const csvCell = v => {
  if (v == null || v === '') return '--'
  const s = String(v)
  return /[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
}
const csvNum = (v, n = 1) => {
  const x = nz(v)
  return x == null ? '--' : x.toFixed(n)
}
function downloadCsv(filename, rows) {
  const text = '\uFEFF' + rows.map(r => r.map(csvCell).join(',')).join('\r\n')
  const url = URL.createObjectURL(new Blob([text], { type: 'text/csv;charset=utf-8;' }))
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

// 污泥能源 /wwtp/sludge（E 范式）：顶部范围条 + 5 张 KPI + 2 行 × 3 列卡片（3 趋势图 + 按厂对比 + 指标表）
export default function Sludge() {
  const [rk, setRk] = useState('30d')
  const [ck, setCk] = useState('kwh')
  const [plantFilter, setPlantFilter] = useState('all')
  const [routeFilter, setRouteFilter] = useState('all')
  const [d, setD] = useState(null)
  const [p5Rows, setP5Rows] = useState([])
  const [filteredT, setFilteredT] = useState(null)
  const [plants, setPlants] = useState([])
  const r = RANGES.find(x => x.k === rk)
  useEffect(() => { api.plants().then(setPlants).catch(() => {}) }, [])
  useEffect(() => {
    let active = true
    setD(null)
    setP5Rows([])
    const tr = { preset: r.preset }
    Promise.all([
      api.metricQuery({ metrics: M, groupBy: 'time', granularity: 'day', timeRange: tr }),
      api.metricQuery({ metrics: M, groupBy: 'plant', timeRange: tr }),
      api.metricQuery({ metrics: M, groupBy: 'none', timeRange: tr }),
      http.get('/p5/wwtp/sludge', { params: { preset: r.preset } }).catch(() => ({ rows: [] })),
    ]).then(([t, p, s, p5]) => {
      if (!active) return
      setD({ t: toSeries(t), p: p.rows || [], s: s.rows?.[0] || {} })
      setP5Rows(p5?.rows || [])
    }).catch(() => { if (active) setD({ t: toSeries(null), p: [], s: {} }) })
    return () => { active = false }
  }, [rk])

  const p5Map = useMemo(() => new Map(p5Rows.map(x => [String(x.plantId), x])), [p5Rows])
  const rowsAll = useMemo(() => (d?.p || []).map(x => {
    const pl = plants.find(p => p.id === x.plantId)
    const p5 = p5Map.get(String(x.plantId))
    const route = pl?.sludgeRoute || p5?.sludgeRoute || ''
    return {
      ...x,
      ...per(x),
      route,
      moisture: nz(p5?.moisture),
      yieldKg: nz(p5?.yield),
      dry: nz(p5?.dry),
      gas: nz(p5?.gas),
      gen: nz(p5?.gen),
      closed: nz(p5?.closed),
      bal: sludgeBalance(x, true),
    }
  }), [d, plants, p5Map])

  const plantOptions = useMemo(() => [
    { k: 'all', t: '全部厂站' },
    ...rowsAll.map(x => ({ k: String(x.plantId), t: x.dim })),
  ], [rowsAll])
  const routeOptions = useMemo(() => {
    const set = new Set()
    rowsAll.forEach(x => set.add(x.route || '未配置'))
    return [{ k: 'all', t: '全部处置路径' }, ...Array.from(set).map(rt => ({ k: rt, t: rt }))]
  }, [rowsAll])

  const isFiltered = plantFilter !== 'all' || routeFilter !== 'all'
  const rows = useMemo(() => rowsAll.filter(x => {
    const matchPlant = plantFilter === 'all' || String(x.plantId) === String(plantFilter)
    const matchRoute = routeFilter === 'all' || (x.route || '未配置') === routeFilter
    return matchPlant && matchRoute
  }), [rowsAll, plantFilter, routeFilter])

  const filteredPlantIds = useMemo(() => rows.map(x => Number(x.plantId)).filter(id => Number.isFinite(id) && id > 0), [rows])
  const filterIdsKey = filteredPlantIds.join(',')

  useEffect(() => {
    if (!d || !isFiltered) { setFilteredT(null); return }
    if (!filteredPlantIds.length) { setFilteredT(toSeries(null)); return }
    let active = true
    setFilteredT(null)
    api.metricQuery({ metrics: M, groupBy: 'time', granularity: 'day', timeRange: { preset: r.preset }, plantIds: filteredPlantIds })
      .then(t => { if (active) setFilteredT(toSeries(t)) })
      .catch(() => { if (active) setFilteredT(toSeries(null)) })
    return () => { active = false }
  }, [d, isFiltered, rk, filterIdsKey])

  const trendSeries = isFiltered ? filteredT : d?.t
  const opts = useMemo(() => {
    if (!trendSeries) return {}
    const t = trendSeries, x = { type: 'category', data: t.dims.map(shortDim), axisLabel: { color: '#7f9bb8', hideOverlap: true } }
    const pr = t.rows.map(per)
    const g = { animation: false, grid: { left: 54, right: 54, top: 40, bottom: 26 }, legend: { ...LEG, top: 0, left: 'center' }, tooltip: { trigger: 'axis' }, xAxis: x }
    const grad = (a, b) => ({ type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: a }, { offset: 1, color: b }] })
    return {
      sludge: { ...g, yAxis: [{ type: 'value', name: 't' }, { type: 'value', name: 't/万m³', splitLine: { show: false } }],
        series: [{ name: '污泥产量', type: 'bar', barMaxWidth: 14, data: t.col('sludge'), itemStyle: { borderRadius: [3, 3, 0, 0], color: grad('#fb923c', 'rgba(251,146,60,.15)') } },
          { name: '吨水泥量', type: 'line', smooth: true, symbol: 'none', yAxisIndex: 1, data: pr.map(v => v.sl && +v.sl.toFixed(3)), lineStyle: { color: '#38bdf8' }, itemStyle: { color: '#38bdf8' } }] },
      power: { ...g, yAxis: [{ type: 'value', name: 'MWh' }, { type: 'value', name: 'kWh/m³', splitLine: { show: false }, min: v => +(v.min * .95).toFixed(2) }],
        series: [{ name: '用电量', type: 'bar', barMaxWidth: 14, data: t.col('power').map(v => v == null ? null : +(v / 1000).toFixed(1)), itemStyle: { borderRadius: [3, 3, 0, 0], color: grad('#38bdf8', 'rgba(56,189,248,.15)') } },
          { name: '光伏发电', type: 'line', smooth: true, symbol: 'circle', symbolSize: 4, data: t.col('pv_gen').map(v => v == null ? null : +(v / 1000).toFixed(2)), lineStyle: { color: '#34d399' }, itemStyle: { color: '#34d399' }, areaStyle: { color: grad('rgba(52,211,153,.35)', 'rgba(52,211,153,0)') } },
          { name: '吨水电耗', type: 'line', smooth: true, symbol: 'none', yAxisIndex: 1, data: pr.map(v => v.kwh && +v.kwh.toFixed(3)), lineStyle: { color: '#fbbf24' }, itemStyle: { color: '#fbbf24' } }] },
      chem: { ...g, yAxis: [{ type: 'value', name: 't' }, { type: 'value', name: 'g/m³', splitLine: { show: false } }],
        series: [{ name: '碳源', type: 'bar', stack: 'c', barMaxWidth: 14, data: t.col('carbon').map(v => v && +(v / 1000).toFixed(2)), itemStyle: { color: '#fb923c' } },
          { name: 'PAC', type: 'bar', stack: 'c', barMaxWidth: 14, data: t.col('pac').map(v => v && +(v / 1000).toFixed(2)), itemStyle: { color: '#a78bfa' } },
          { name: '吨水药耗', type: 'line', smooth: true, symbol: 'none', yAxisIndex: 1, data: pr.map(v => v.c != null ? +(v.c + v.p).toFixed(1) : null), lineStyle: { color: '#34d399' }, itemStyle: { color: '#34d399' } }] },
    }
  }, [trendSeries])

  const cmpOpt = useMemo(() => {
    if (!rows.length) return null
    const [k, n, u, dg] = CMP.find(c => c[0] === ck)
    const sorted = [...rows].sort((a, b) => (b[k] || 0) - (a[k] || 0))
    return {
      animation: false,
      grid: { left: 16, right: 64, top: 28, bottom: 10, containLabel: true }, legend: { show: false },
      tooltip: { trigger: 'axis', valueFormatter: v => `${fmt(v, dg)} ${u}` },
      xAxis: { type: 'value', splitNumber: 4, max: v => v.max > 0 ? +(v.max * 1.12).toPrecision(3) : undefined },
      yAxis: { type: 'category', inverse: true, data: sorted.map(x => x.dim), axisLabel: { color: '#cbd5e1', margin: 10 } },
      series: [{ name: n, type: 'bar', barMaxWidth: 16, data: sorted.map(x => x[k] == null ? null : +x[k].toFixed(dg)),
        label: { show: true, position: 'right', distance: 6, color: '#cbd5e1', fontFamily: 'var(--font-num)', formatter: p => p.value == null ? '' : fmt(p.value, dg) },
        itemStyle: { borderRadius: [0, 3, 3, 0], color: { type: 'linear', x: 0, y: 0, x2: 1, y2: 0, colorStops: [{ offset: 0, color: 'rgba(56,189,248,.25)' }, { offset: 1, color: '#38bdf8' }] } },
        markLine: sorted.length > 1 ? { silent: true, symbol: 'none', data: [{ type: 'average', name: '均值' }], lineStyle: { color: '#fbbf24', type: 'dashed' }, label: { color: '#fbbf24', position: 'end', distance: 4, formatter: p => `均值 ${fmt(p.value, dg)} ${u}` } } : undefined }],
    }
  }, [rows, ck])

  const s = useMemo(() => (isFiltered ? sumRows(rows) : (d?.s || {})), [isFiltered, rows, d])
  const ps = per(s)
  const noTrend = trendSeries && !trendSeries.dims.length
  const trend = key => !trendSeries ? <div className="hud-skel" style={{ flex: 1 }} /> : noTrend ? <Empty text="所选周期暂无数据" /> : <HudChart key={key + rk + filterIdsKey} option={opts[key]} />

  const exportCsv = () => {
    if (!d) return
    const header = [
      '统计周期', '厂站', '污泥处置路径', '处理水量(万m³)', '脱水泥饼产量(t)', '吨水泥量(t/万m³)',
      '干泥产泥率(kgDS/m³)', '折算干固体量(tDS)', '实测含水率(%)', '核算湿泥含水率(%)', '核算泥饼含水率(%)',
      '污泥减量化-消化降解(tDS)', '污泥减量化率(%)', '残余外运泥饼(t)', '脱水液回流(t)',
      '实测沼气产量(Nm³)', '推算沼气产量(Nm³)', '实测沼气发电量(kWh)', '推算热电联产绿电(kWh)',
      '沼气低位热值输入(kWh)', '可回收热量(kWh)', '热量转换损失(kWh)', '电力自给率(%)',
      '厂用电量(万kWh)', '吨水电耗(kWh/m³)', '光伏发电量(万kWh)', '自发自用率(%)',
      '电耗间接碳排(tCO₂e)', '光伏减排(tCO₂e)', '联单闭环率(%)',
    ]
    const csvRows = [header]
    for (const x of rows) {
      const b = x.bal
      const redPct = b && b.ds > 0 && b.destroyed != null ? b.destroyed / b.ds * 100 : null
      csvRows.push([
        r.t, x.dim, x.route || '--',
        csvNum(divN(x.inflow, 1e4), 1), csvNum(x.sludge, 1), csvNum(x.sl, 2),
        csvNum(x.yieldKg, 3), csvNum(b?.ds, 2), csvNum(x.moisture, 1),
        b ? '96.0' : '--', b ? '80.0' : '--',
        csvNum(b?.destroyed, 2), csvNum(redPct, 1), csvNum(b?.residualCake, 1), csvNum(b?.filtrate, 1),
        csvNum(x.gas, 0), csvNum(b?.biogas, 0), csvNum(x.gen, 0), csvNum(b?.electricity, 0),
        csvNum(b?.fuel, 0), csvNum(b?.heat, 0), csvNum(b?.losses, 0), csvNum(b?.selfSupply, 1),
        csvNum(divN(x.power, 1e4), 1), csvNum(x.kwh, 3), csvNum(divN(x.pv_gen, 1e4), 1), csvNum(x.pvr, 1),
        csvNum(nz(x.power) != null ? nz(x.power) / 1000 * EF : null, 0), csvNum(x.pvco2, 0), csvNum(x.closed, 1),
      ])
    }
    const sb = sludgeBalance(s, true)
    const sRedPct = sb && sb.ds > 0 && sb.destroyed != null ? sb.destroyed / sb.ds * 100 : null
    csvRows.push([
      r.t, isFiltered ? '当前筛选汇总' : '全部厂站汇总', routeFilter === 'all' ? '全部路径' : routeFilter,
      csvNum(divN(s.inflow, 1e4), 1), csvNum(s.sludge, 1), csvNum(ps.sl, 2),
      '--', csvNum(sb?.ds, 2), '--',
      sb ? '96.0' : '--', sb ? '80.0' : '--',
      csvNum(sb?.destroyed, 2), csvNum(sRedPct, 1), csvNum(sb?.residualCake, 1), csvNum(sb?.filtrate, 1),
      '--', csvNum(sb?.biogas, 0), '--', csvNum(sb?.electricity, 0),
      csvNum(sb?.fuel, 0), csvNum(sb?.heat, 0), csvNum(sb?.losses, 0), csvNum(sb?.selfSupply, 1),
      csvNum(divN(s.power, 1e4), 1), csvNum(ps.kwh, 3), csvNum(divN(s.pv_gen, 1e4), 1), csvNum(ps.pvr, 1),
      csvNum(nz(s.power) != null ? nz(s.power) / 1000 * EF : null, 0), csvNum(ps.pvco2, 0), '--',
    ])
    const dateTag = new Date().toISOString().slice(0, 10)
    downloadCsv(`污泥能源与热量平衡_${r.t}_${dateTag}.csv`, csvRows)
  }

  return <div className="ww-e ww-pro-page" style={{ gap: 12, gridTemplateColumns: 'repeat(3,minmax(0,1fr))', gridTemplateRows: '40px minmax(96px,auto) minmax(0,1.08fr) minmax(0,1fr) minmax(0,1fr)' }}>
    <WwTop style={{ gridColumn: '1/-1' }} left={<>
      <WwCap k="统计范围" v={d ? rows.length : '--'} unit="座污水厂" />
      <WwCap k="处理水量" v={nz(s.inflow) != null ? fmt(nz(s.inflow) / 1e4, 1) : null} unit="万m³" />
      <HudDropdown icon="factory" value={plantFilter} items={plantOptions} onChange={k => setPlantFilter(k)} menuWidth={220} title="按厂站快筛" />
      <HudDropdown icon="route" value={routeFilter} items={routeOptions} onChange={k => setRouteFilter(k)} menuWidth={240} title="按污泥处置路径快筛" />
      {isFiltered && <button className="hud-pill" onClick={() => { setPlantFilter('all'); setRouteFilter('all') }} title="清除筛选"><Icon n="x" s={14} />重置</button>}
      <span className="t-muted" style={{ fontSize: 12, whiteSpace: 'nowrap' }}>吨水指标 = 期间累计量 / 期间处理水量 · 碳排因子 <span className="num" style={NUM_STYLE}>{EF}</span> tCO₂/MWh</span>
    </>} right={<><PlantDetail kind="sludge" pid={plantFilter !== 'all' ? Number(plantFilter) : undefined} preset={r.preset} /><button className="hud-pill" onClick={exportCsv} disabled={!d} title="导出污泥减量化/产泥率、含水率、沼气发电与热量平衡 CSV"><Icon n="file" s={15} />导出 CSV</button><HudRange value={rk} onChange={setRk} ranges={RANGES} /></>} />

    <HudKpis style={{ gridColumn: '1/-1' }}>
      <HudKpi k="污泥产量" icon="box" v={nz(s.sludge)} n={1} unit="t" color="var(--hud-orange)"
        sub={<>吨水泥量 <b className="num" style={NUM_STYLE}>{ps.sl != null ? fmt(ps.sl, 2) : '--'}</b> t/万m³</>} />
      <HudKpi k="电耗" icon="zap" kind="dual" sv={[
        { k: '用电量', v: divN(s.power, 1e4), n: 1, unit: '万kWh' },
        { k: '吨水电耗', v: nz(ps.kwh), n: 3, unit: 'kWh/m³', color: 'var(--hud-primary)' },
      ]} />
      <HudKpi k="药耗（吨水）" icon="flask" kind="dual" sv={[
        { k: `碳源 · 共 ${nz(s.carbon) != null ? fmt(nz(s.carbon) / 1000, 1) : '--'} t`, v: nz(ps.c), n: 1, unit: 'g/m³' },
        { k: `PAC · 共 ${nz(s.pac) != null ? fmt(nz(s.pac) / 1000, 1) : '--'} t`, v: nz(ps.p), n: 1, unit: 'g/m³' },
      ]} />
      <HudKpi k="碳排 / 光伏减排" icon="leaf" kind="dual" sv={[
        { k: '电耗间接碳排', v: nz(s.power) != null ? nz(s.power) / 1000 * EF : null, n: 0, unit: 'tCO₂e', color: 'var(--hud-orange)' },
        { k: '光伏减排', v: nz(ps.pvco2), n: 0, unit: 'tCO₂e', color: 'var(--hud-ok)' },
      ]} />
      <HudKpi k="光伏自发自用率" icon="zap" kind="gauge" v={nz(ps.pvr)} pct={Math.min(ps.pvr || 0, 100)} n={1} unit="%" ringColor="var(--hud-ok)" color="var(--hud-ok)"
        sub={<>发电 <span className="num" style={NUM_STYLE}>{nz(s.pv_gen) != null ? fmt(nz(s.pv_gen) / 1e4, 1) : '--'}</span> 万kWh</>} />
    </HudKpis>
    <SludgeBalance summary={s} period={r.t} />

    <HudPanel title={`污泥产量趋势 · ${r.t}`} icon="box">{trend('sludge')}</HudPanel>
    <HudPanel title={`电耗 / 光伏趋势 · ${r.t}`} icon="zap">{trend('power')}</HudPanel>
    <HudPanel title={`碳源 / PAC 药耗趋势 · ${r.t}`} icon="flask">{trend('chem')}</HudPanel>
    <HudPanel title="按厂对比" icon="chart" ext={<HudSeg items={CMP.map(([k, n]) => ({ k, t: n }))} value={ck} onChange={setCk} />}>
      {!d ? <div className="hud-skel" style={{ flex: 1 }} /> : cmpOpt ? <HudChart key={ck + rk + filterIdsKey} option={cmpOpt} /> : <Empty text="暂无厂站数据" />}
    </HudPanel>
    <HudPanel title="各厂污泥能源指标" icon="list" style={{ gridColumn: '2/4' }} bodyStyle={{ display: 'flex', flexDirection: 'column', padding: '6px 10px' }}>
      {!d ? <Loading /> : !rows.length ? <Empty text="暂无匹配厂站数据" /> : <div className="ww-scroll"><DataTable rows={rows} rowKey="plantId" columns={[
        { k: 'dim', t: '厂站', r: x => <span style={{ color: '#f1f5f9' }}>{x.dim}</span> },
        { k: 'inflow', t: '水量 万m³', r: x => <span className="num" style={NUM_STYLE}>{fmt(divN(x.inflow, 1e4), 1)}</span> },
        { k: 'sludge', t: '污泥 t', r: x => <span className="num" style={{ ...NUM_STYLE, color: 'var(--hud-orange)' }}>{fmt(x.sludge, 1)}</span> },
        { k: 'sl', t: '泥量 t/万m³', r: x => <span className="num" style={NUM_STYLE}>{fmt(x.sl, 2)}</span> },
        { k: 'moisture', t: '含水率 %', r: x => <span className="num" style={NUM_STYLE}>{fmt(x.moisture, 1)}</span> },
        { k: 'yieldKg', t: '产泥率 kg/m³', r: x => <span className="num" style={NUM_STYLE}>{fmt(x.yieldKg, 3)}</span> },
        { k: 'power', t: '电耗 万kWh', r: x => <span className="num" style={NUM_STYLE}>{fmt(divN(x.power, 1e4), 1)}</span> },
        { k: 'kwh', t: 'kWh/m³', r: x => <b className="num" style={{ ...NUM_STYLE, color: 'var(--hud-primary)' }}>{fmt(x.kwh, 3)}</b> },
        { k: 'c', t: '碳源 g/m³', r: x => <span className="num" style={NUM_STYLE}>{fmt(x.c, 1)}</span> },
        { k: 'p', t: 'PAC g/m³', r: x => <span className="num" style={NUM_STYLE}>{fmt(x.p, 1)}</span> },
        { k: 'co2', t: '碳排 tCO₂e', r: x => <span className="num" style={{ ...NUM_STYLE, color: 'var(--hud-orange)' }}>{fmt(nz(x.power) != null ? nz(x.power) / 1000 * EF : null, 0)}</span> },
        { k: 'pv_gen', t: '光伏 万kWh', r: x => <span className="num" style={{ ...NUM_STYLE, color: 'var(--hud-ok)' }}>{fmt(divN(x.pv_gen, 1e4), 1)}</span> },
        { k: 'pvr', t: '自用率 %', r: x => <b className="num" style={{ ...NUM_STYLE, color: 'var(--hud-ok)' }}>{fmt(x.pvr, 1)}</b> },
        { k: 'pvco2', t: '减排 tCO₂e', r: x => <span className="num" style={{ ...NUM_STYLE, color: 'var(--hud-ok)' }}>{fmt(x.pvco2, 0)}</span> },
        { k: 'route', t: '污泥处置路线', r: x => <span className="t-muted">{x.route || '--'}</span> },
      ]} /></div>}
    </HudPanel>
  </div>
}
