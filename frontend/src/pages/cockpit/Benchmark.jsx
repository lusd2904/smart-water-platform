import { Insights } from './P5Insights'
import React, { useEffect, useMemo, useState } from 'react'
import { api, http, useApi } from '../../api'
import { useApp } from '../../ctx'
import { fmt, DataTable } from '../../components/ui'
import { Icon, HudKpis, HudKpi, HudPanel, HudChart, HudSeg, HudBar, HudKv, HudDeepLink, HudTag } from '../../components/hud'
import { ck } from './api'
import { RANGES, rangeDays, LIMITS_KEYS, byPlantMap, todayStr } from './common'
import { CtxBar } from './widgets'
import BenchmarkRadar from './pro/BenchmarkRadar'
import './cockpit.css'

const PROCESS_BENCH = {
  AGS: { kwh: 0.22, drug: 32 },
  '改良AAO': { kwh: 0.27, drug: 38 },
  'AAO+MBR': { kwh: 0.33, drug: 43 },
  MBBR: { kwh: 0.29, drug: 40 },
}
const INDUSTRY_REF = { kwh: 0.33, drug: 43 }

const processOf = r => {
  const raw = String(r.process || '').toUpperCase()
  if (raw.includes('AGS')) return 'AGS'
  if (raw.includes('MBBR') || raw.includes('IFAS')) return 'MBBR'
  if (raw.includes('MBR')) return 'AAO+MBR'
  if (raw.includes('AAO') || raw.includes('OXDITCH')) return '改良AAO'
  return '其他工艺'
}

function downloadCsv(filename, headers, bodyRows) {
  const esc = v => {
    const s = v == null ? '' : String(v)
    return /[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
  }
  const lines = [headers.map(esc).join(','), ...bodyRows.map(r => r.map(esc).join(','))]
  const url = URL.createObjectURL(new Blob(['\uFEFF' + lines.join('\r\n')], { type: 'text/csv;charset=utf-8' }))
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

// 对标考核（E 范式：上下文条 + KPI + 2 行面板）：各厂吨水电耗、吨水药耗、出水四项均值/限值占比、负荷率（/metrics/query groupBy=plant）
// 综合得分（演示口径）：电耗 30 + 药耗 20 + 出水水质 40 + 负荷率 10
function score(r, best) {
  const e = r.kwh_t ? 30 * Math.min(best.kwh_t / r.kwh_t, 1) : 0
  const d = r.drug_t ? 20 * Math.min(best.drug_t / r.drug_t, 1) : 0
  const ratios = LIMITS_KEYS.map(({ k }) => r['r_' + k]).filter(x => x != null)
  const q = ratios.length ? 40 * Math.max(0, 1 - ratios.reduce((s, x) => s + x, 0) / ratios.length) / Math.max(1e-6, 1 - best.qr) : 0
  const l = r.load != null ? 10 * Math.max(0, 1 - Math.abs(r.load - 85) / 85) : 0 // 负荷率 85% 附近最优
  return Math.min(100, e + d + Math.min(q, 40) + l)
}

// 出水占限值比：<80% 绿，80–100% 黄，≥100% 红（与原 ratioColor 口径一致）
const ratioCls = r => r == null ? '' : r >= 1 ? 'danger' : r >= .8 ? 'warn' : 'ok'
const Pct = ({ v, c }) => <div style={{ minWidth: 120 }}><HudBar v={v == null ? null : v * 100} max={100} unit="%" n={1} c={c} /></div>

export default function Benchmark() {
  const { ver, flat } = useApp()
  const [preset, setPreset] = useState('last_30d')
  const [sel, setSel] = useState(null)
  const [metric, setMetric] = useState('kwh_t')
  const [pane, setPane] = useState('run')
  const [processFilter, setProcessFilter] = useState('全部')
  const [groupBy, setGroupBy] = useState('process')
  const extSt = useApi(() => ck.benchmarkExt({ preset, groupBy, metric: 'inflow' }), [ver, preset, groupBy])
  const costSt = useApi(() => ck.cost(preset), [ver, preset])
  const supplySt = useApi(() => http.get('/supply/overview'), [ver])
  const resourcesSt = useApi(() => http.get('/p5/cockpit/resources', { params: { preset } }), [ver, preset])
  const regionsSt = useApi(() => ck.region(), [ver])
  const bx = extSt.data
  const plants = useApi(() => api.plants(), [ver]).data
  const defs = useApi(() => api.metricDefs(), []).data
  const q1 = useApi(() => api.metricQuery({ metrics: ['inflow', 'power', 'pac', 'carbon', 'sludge'], groupBy: 'plant', timeRange: { preset } }), [ver, preset]).data
  const q2 = useApi(() => api.metricQuery({ metrics: LIMITS_KEYS.map(x => x.k), groupBy: 'plant', timeRange: { preset } }), [ver, preset]).data
  const limits = useMemo(() => Object.fromEntries((defs || []).map(d => [d.code, d.limit])), [defs])

  const rows = useMemo(() => {
    if (!plants || !q1 || !q2 || !defs) return null
    const a = byPlantMap(q1.rows), b = byPlantMap(q2.rows), days = rangeDays(preset)
    const list = plants.map(p => {
      const r = { ...a[p.id], ...b[p.id], id: p.id, name: p.shortName, full: p.name, capacity: p.capacity, process: p.process }
      if (r.inflow > 0) {
        r.kwh_t = r.power / r.inflow
        r.drug_t = ((r.pac || 0) + (r.carbon || 0)) / r.inflow * 1000 // g/m³
        r.sludge_t = (r.sludge || 0) / r.inflow * 1e4 // t/万m³
        r.load = r.inflow / days / (p.capacity * 1e4) * 100
      }
      LIMITS_KEYS.forEach(({ k }) => { if (r[k] != null && limits[k]) r['r_' + k] = r[k] / limits[k] })
      return r
    }).filter(r => r.inflow > 0)
    const best = {
      kwh_t: Math.min(...list.map(r => r.kwh_t)), drug_t: Math.min(...list.map(r => r.drug_t)),
      qr: Math.min(...list.map(r => { const xs = LIMITS_KEYS.map(({ k }) => r['r_' + k]).filter(x => x != null); return xs.reduce((s, x) => s + x, 0) / xs.length })),
    }
    list.forEach(r => { r.score = score(r, best) })
    list.sort((x, y) => y.score - x.score).forEach((r, i) => { r.rank = i + 1 })
    return list
  }, [plants, q1, q2, defs, preset])

  useEffect(() => { if (rows?.length && !rows.find(r => r.id === sel)) setSel(rows[0].id) }, [rows])
  const cur = rows?.find(r => r.id === sel)
  const processOptions = ['全部', '改良AAO', 'AAO+MBR', 'AGS', 'MBBR']
  const visibleRows = processFilter === '全部' ? rows : rows?.filter(r => processOf(r) === processFilter)
  const bxMap = useMemo(() => byPlantMap(bx?.plants), [bx])
  const avg = useMemo(() => {
    if (!rows?.length) return null
    const keys = ['kwh_t', 'drug_t', 'load', 'sludge_t', ...LIMITS_KEYS.map(x => 'r_' + x.k)], o = {}
    keys.forEach(k => { const xs = rows.map(r => r[k]).filter(x => x != null); o[k] = xs.reduce((s, x) => s + x, 0) / xs.length })
    return o
  }, [rows])

  const tr = useApi(() => sel ? api.metricQuery({ metrics: ['inflow', 'power', 'pac', 'carbon'], plantIds: [sel], groupBy: 'time', granularity: 'day', timeRange: { preset: 'last_30d' } }) : Promise.resolve(null), [ver, sel]).data
  const trendOpt = useMemo(() => {
    if (!tr) return null
    const rs = tr.rows.filter(r => r.inflow > 0 && r.dim !== todayStr()) // 去掉当日不完整
    return {
      grid: { left: 50, right: 50, top: 36, bottom: 26 }, legend: { top: 0, left: 'center', textStyle: { color: '#9cc9f0' } },
      xAxis: { type: 'category', data: rs.map(r => r.dim.slice(5)) },
      yAxis: [{ type: 'value', name: 'kWh/m³', scale: true, nameTextStyle: { color: '#7fb0dd' } }, { type: 'value', name: 'g/m³', scale: true, splitLine: { show: false }, nameTextStyle: { color: '#7fb0dd' } }],
      series: [
        { name: '吨水电耗', type: 'line', smooth: true, symbol: 'none', data: rs.map(r => +(r.power / r.inflow).toFixed(3)), lineStyle: { color: '#3ff2ff', width: 2 }, itemStyle: { color: '#3ff2ff' }, areaStyle: { color: 'rgba(63,242,255,.12)' } },
        { name: '吨水药耗', type: 'line', yAxisIndex: 1, smooth: true, symbol: 'none', data: rs.map(r => +(((r.pac || 0) + (r.carbon || 0)) / r.inflow * 1000).toFixed(1)), lineStyle: { color: '#2ee6a6', width: 2 }, itemStyle: { color: '#2ee6a6' } },
      ],
    }
  }, [tr])

  const M = { kwh_t: ['吨水电耗', 'kWh/m³', 3], drug_t: ['吨水药耗', 'g/m³', 1], load: ['负荷率', '%', 1], sludge_t: ['万吨水产泥', 't/万m³', 2] }
  const barOpt = useMemo(() => {
    if (!rows?.length || !avg) return null
    const [n, u, d] = M[metric], list = [...rows].sort((a, b) => (a[metric] || 0) - (b[metric] || 0))
    const refVal = metric === 'kwh_t'
      ? (PROCESS_BENCH[processFilter]?.kwh ?? INDUSTRY_REF.kwh)
      : metric === 'drug_t'
        ? (PROCESS_BENCH[processFilter]?.drug ?? INDUSTRY_REF.drug)
        : null
    const markData = [{ yAxis: +avg[metric].toFixed(d), lineStyle: { color: '#ffc53d', type: 'dashed' }, label: { formatter: '均值 {c}', color: '#ffc53d' } }]
    if (refVal != null) {
      markData.push({ yAxis: refVal, lineStyle: { color: '#3ff2ff', type: 'dotted' }, label: { formatter: '行业均值 {c}', color: '#3ff2ff', position: 'insideEndTop' } })
    }
    return {
      grid: { left: 50, right: 64, top: 30, bottom: 26 }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      xAxis: { type: 'category', data: list.map(r => r.name) }, yAxis: { type: 'value', name: u, nameTextStyle: { color: '#7fb0dd' } },
      series: [{ name: n, type: 'bar', barWidth: 22, data: list.map(r => ({ value: +(r[metric] || 0).toFixed(d),
        itemStyle: { color: r.id === sel ? '#3ff2ff' : { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: '#2fb4ff' }, { offset: 1, color: 'rgba(47,180,255,.15)' }] } } })),
        label: { show: true, position: 'top', color: '#cfe8ff', fontSize: 11 },
        markLine: { symbol: 'none', data: markData } }],
    }
  }, [rows, metric, sel, processFilter])

  const cols = [
    { k: 'rank', t: '排名', w: 50, r: r => <span className={'ck-rank' + (r.rank <= 3 ? ' top' : '')}>{r.rank}</span> },
    { k: 'name', t: '厂站', r: r => <span title={r.full}>{r.name}</span> },
    { k: 'capacity', t: '规模(万m³/d)', r: r => <span className="ck-num">{r.capacity}</span> },
    { k: 'process', t: '工艺路线', r: r => {
      const ref = PROCESS_BENCH[processOf(r)]
      return <span title={ref ? `${processOf(r)} 行业均值参考：电耗 ≤${ref.kwh} kWh/m³ · 药耗 ≤${ref.drug} g/m³` : undefined}>
        {r.process}{ref && <small style={{ color: 'var(--hud-t3)', marginLeft: 4 }}>≤{ref.kwh}</small>}
      </span>
    } },
    { k: 'inflow', t: '处理水量(万m³)', r: r => <span className="ck-num">{fmt(r.inflow / 1e4, 2)}</span> },
    { k: 'load', t: '负荷率', w: 150, r: r => <Pct v={r.load / 100} c={r.load > 100 ? 'danger' : r.load < 60 ? 'warn' : 'ok'} /> },
    { k: 'kwh_t', t: '吨水电耗', r: r => <span className="ck-num" style={{ color: r.kwh_t > avg.kwh_t * 1.05 ? 'var(--hud-orange)' : undefined }}>{fmt(r.kwh_t, 3)}</span> },
    { k: 'drug_t', t: '吨水药耗(g/m³)', r: r => <span className="ck-num" style={{ color: r.drug_t > avg.drug_t * 1.1 ? 'var(--hud-orange)' : undefined }}>{fmt(r.drug_t, 1)}</span> },
    ...LIMITS_KEYS.map(({ k, n }) => ({ k: 'r_' + k, t: `${n}/限值`, w: 150, r: r => <span title={`均值 ${fmt(r[k], 3)} / 限值 ${limits[k]}`}><Pct v={r['r_' + k]} c={ratioCls(r['r_' + k])} /></span> })),
    { k: 'score', t: '综合得分', r: r => <span className="ck-rank" style={{ color: 'var(--hud-primary)' }}>{fmt(r.score, 1)}</span> },
  ]
  const top1 = rows?.[0]
  const exportBenchmarkCsv = () => {
    const list = visibleRows?.length ? visibleRows : rows
    if (!list?.length) return
    const rn = RANGES.find(r => r.v === preset)?.n || preset
    downloadCsv(
      `厂站对标考核_${rn}_${todayStr()}.csv`,
      ['排名', '厂站', '统计范围', '工艺路线', '归类工艺', '规模(万m³/d)', '综合评分', '吨水电耗(kWh/m³)', '同工艺电耗行业均值(kWh/m³)', '吨水药耗(g/m³)', '同工艺药耗行业均值(g/m³)', '负荷率(%)', '出水达标率(%)', ...LIMITS_KEYS.map(x => `${x.n}/限值(%)`)],
      list.map(r => {
        const procKey = processOf(r)
        const ref = PROCESS_BENCH[procKey] || INDUSTRY_REF
        const compRate = bxMap[r.id]?.dailyCompRate
        return [
          r.rank ?? '',
          r.full || r.name,
          rn,
          r.process || procKey,
          procKey,
          r.capacity ?? '',
          r.score != null ? r.score.toFixed(1) : '',
          r.kwh_t != null ? r.kwh_t.toFixed(3) : '',
          ref.kwh.toFixed(2),
          r.drug_t != null ? r.drug_t.toFixed(1) : '',
          String(ref.drug),
          r.load != null ? r.load.toFixed(1) : '',
          compRate != null ? Number(compRate).toFixed(1) : '',
          ...LIMITS_KEYS.map(({ k }) => r['r_' + k] != null ? (r['r_' + k] * 100).toFixed(1) : ''),
        ]
      })
    )
  }

  return <div className="ck-e">
    <CtxBar icon={<Icon n="target" s={15} />} title="厂站对标考核" note={bx?.caliber?.demoScoreNote || '综合得分是演示口径，非考核'}>
      <span>统计范围</span><HudSeg items={RANGES.map(r => ({ k: r.v, t: r.n }))} value={preset} onChange={setPreset} />
      <HudSeg items={[{ k: 'run', t: '运行对标' }, { k: 'group', t: '规模工艺' }, { k: 'yoy', t: '同环比' }, { k: 'assess', t: '正式考核' }]} value={pane} onChange={setPane} />
      <Insights preset={preset} />
      <button type="button" className="hud-btn sm ghost" onClick={exportBenchmarkCsv} disabled={!rows?.length}>
        <Icon n="file" s={13} />导出对标 CSV
      </button>
    </CtxBar>
    <HudKpis>
      <HudKpi k="参评厂站" icon="factory" v={rows ? rows.length : null} n={0} unit="座" sub="统计期内有处理水量" />
      <HudKpi k="吨水电耗均值" icon="zap" v={avg?.kwh_t} n={3} unit="kWh/m³" sub={`各厂算术平均 · 行业均值 ≤${INDUSTRY_REF.kwh}`} />
      <HudKpi k="吨水药耗均值" icon="flask" v={avg?.drug_t} n={1} unit="g/m³" sub={`(除磷剂+碳源)/水量 · 行业均值 ≤${INDUSTRY_REF.drug}`} />
      <HudKpi kind="gauge" k="平均负荷率" icon="gauge" v={avg?.load} n={1} unit="%" pct={avg?.load} sub="日均处理水量/设计规模" />
      <HudKpi k="综合第一" icon="flag" v={top1?.name} sub={top1 ? `演示口径，非考核 ${fmt(top1.score, 1)}` : ''} glow={top1 ? 'ok' : null} />
    </HudKpis>
    {pane !== 'run' && <div className="ck-row" style={{ flex: 1, gridTemplateColumns: pane === 'group' ? '280px minmax(0,1fr)' : 'minmax(0,1fr)' }}>
      {pane === 'group' && <>
        <HudPanel title="分组" icon="layers" ext={<HudSeg items={[{ k: 'process', t: '工艺' }, { k: 'scale', t: '规模' }]} value={groupBy} onChange={setGroupBy} />}>
          {(bx?.groups || []).map(g => <div key={g.groupKey} className="ck-f"><span>{g.groupKey}</span><b>{g.count} 座 · 电耗 {fmt(g.avgKwhT, 3)}</b></div>)}
          <div className="ck-note">{bx?.caliber?.loadBasis}</div>
        </HudPanel>
        <HudPanel title="组内厂站" icon="list" bodyStyle={{ display: 'flex', flexDirection: 'column' }}>
          <div className="ck-scroll"><DataTable rows={bx?.plants || []} rowKey="plantId" columns={[
            { k: 'groupRank', t: '组内', w: 48 },
            { k: 'name', t: '厂站' },
            { k: 'groupKey', t: '分组' },
            { k: 'capacity', t: '规模', r: r => <span className="ck-num">{r.capacity}</span> },
            { k: 'kwhT', t: '吨水电耗', r: r => <span className="ck-num">{fmt(r.kwhT, 3)}</span> },
            { k: 'drugT', t: '吨水药耗', r: r => <span className="ck-num">{fmt(r.drugT, 1)}</span> },
            { k: 'dailyCompRate', t: '日均达标%', r: r => <span className="ck-num">{fmt(r.dailyCompRate, 1)}</span> },
            { k: 'kwhPerKgCod', t: 'kWh/kgCOD', r: r => <span className="ck-num">{fmt(r.kwhPerKgCod, 2)}</span> },
          ]} /></div>
        </HudPanel>
      </>}
      {pane === 'yoy' && <HudPanel title="水量同环比" icon="trendUp" bodyStyle={{ display: 'flex', flexDirection: 'column' }}>
        <HudKv cols={3} items={[
          { k: '本年累计', v: bx?.yoyMom?.ytdCurrent, n: 0, unit: bx?.yoyMom?.unit },
          { k: '去年同期', v: bx?.yoyMom?.ytdLastYear, n: 0 },
          { k: '累计同比', v: bx?.yoyMom?.ytdYoyPct, n: 1, unit: '%' },
        ]} />
        <HudChart option={{
          grid: { left: 48, right: 16, top: 28, bottom: 24 }, tooltip: { trigger: 'axis' }, legend: { top: 0 },
          xAxis: { type: 'category', data: (bx?.yoyMom?.series || []).map(x => x.month) },
          yAxis: { type: 'value' },
          series: [
            { name: '本期', type: 'bar', data: (bx?.yoyMom?.series || []).map(x => x.current) },
            { name: '去年', type: 'line', data: (bx?.yoyMom?.series || []).map(x => x.lastYear) },
          ],
        }} />
        <div className="ck-note">{bx?.yoyMom?.note}</div>
      </HudPanel>}
      {pane === 'assess' && <HudPanel title="正式绩效考核" icon="flag" bodyStyle={{ display: 'flex', flexDirection: 'column' }}>
        <div className="ck-note">{bx?.caliber?.assessSource}。{bx?.caliber?.rateBasis}</div>
        <div className="ck-scroll"><DataTable rows={bx?.assessRanking || []} rowKey="plantId" columns={[
          { k: 'rank', t: '名次', w: 48 },
          { k: 'plantName', t: '厂站' },
          { k: 'month', t: '月份' },
          { k: 'total', t: '得分', r: r => <span className="ck-num">{fmt(r.total, 1)} / {fmt(r.fullScore, 0)}</span> },
          { k: 'grade', t: '等级' },
          { k: 'vendor', t: '运营方' },
        ]} /></div>
      </HudPanel>}
    </div>}
    {pane === 'run' && <><div className="ck-row" style={{ flex: 1, gridTemplateColumns: 'minmax(0,1fr)' }}>
      <HudPanel title="厂站对标考核表" icon="list" ext={<span>演示口径，非考核：综合得分 = 电耗30 + 药耗20 + 出水水质40 + 负荷率10</span>}
        bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
        <div className="pro-benchmark-filter" role="group" aria-label="按工艺筛选厂站">{processOptions.map(p => <button type="button" key={p} className={processFilter === p ? 'active' : ''} aria-pressed={processFilter === p} onClick={() => setProcessFilter(p)}>{p}</button>)}</div>
        <div className="pro-benchmark-guidance" style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
          <HudTag c="cyan">工艺行业均值参考</HudTag>
          <span>
            {processFilter !== '全部' && PROCESS_BENCH[processFilter]
              ? `${processFilter} 行业参考：电耗 ≤${PROCESS_BENCH[processFilter].kwh} kWh/m³ · 药耗 ≤${PROCESS_BENCH[processFilter].drug} g/m³（全行业均值电耗 ≤${INDUSTRY_REF.kwh} kWh/m³ · 药耗 ≤${INDUSTRY_REF.drug} g/m³）`
              : `AGS ≤0.22 · 改良AAO ≤0.27 · MBBR ≤0.29 · AAO+MBR ≤0.33 kWh/m³ · 全行业均值电耗 ≤${INDUSTRY_REF.kwh} kWh/m³ · 药耗 ≤${INDUSTRY_REF.drug} g/m³`}
          </span>
        </div>
        <div className="ck-scroll"><DataTable columns={cols} rows={visibleRows} onRow={r => setSel(r.id)} selected={sel} /></div>
        <div className="ck-note" style={{ flex: 'none' }}>口径：吨水电耗=用电量/处理水量；吨水药耗=(除磷剂+碳源)/处理水量；负荷率=日均处理水量/设计规模；出水指标为统计期均值与排放限值之比（&lt;80% 绿，80–100% 黄，≥100% 红）。</div>
      </HudPanel>
    </div>
    <div className="ck-row" style={{ flex: 1.25, gridTemplateColumns: '520px minmax(0,1fr) minmax(0,1fr)' }}>
      <HudPanel title="四维水务经营对标雷达" icon="target" bodyStyle={{ display: 'flex', flexDirection: 'column', overflow: 'hidden' }}
        ext={cur && <><span>综合得分 <b className="ck-num" style={{ color: 'var(--hud-primary)' }}>{fmt(cur.score, 1)}</b> · 第 {cur.rank} 名</span><HudDeepLink inline to="/biz/assess/score" params={{ plantId: cur.id }}>考核明细</HudDeepLink></>}>
        {rows && !rows.length ? <div className="hud-empty">统计期内暂无数据</div> : rows ? <BenchmarkRadar rows={rows} currentId={sel} onSelect={setSel} costData={costSt.loading ? null : costSt.data} resources={resourcesSt.loading ? null : resourcesSt.data} regionData={regionsSt.loading ? null : regionsSt.data} supply={supplySt.loading ? null : supplySt.data} plants={plants} flat={flat} ext={extSt.loading ? null : bx} /> : <div className="hud-skel" style={{ flex: 1 }} />}
      </HudPanel>
      <HudPanel title="单项指标对比" icon="chart" bodyStyle={{ display: 'flex', flexDirection: 'column', overflow: 'hidden' }}
        ext={<HudSeg items={Object.entries(M).map(([k, m]) => ({ k, t: m[0] }))} value={metric} onChange={setMetric} />}>
        {rows && !rows.length ? <div className="hud-empty">统计期内暂无数据</div> : barOpt ? <HudChart option={barOpt} /> : <div className="hud-skel" style={{ flex: 1 }} />}
      </HudPanel>
      <HudPanel title={`吨水电耗 / 药耗日趋势 · ${cur?.name || ''}`} icon="trendUp" ext={<span>近30天</span>} bodyStyle={{ display: 'flex', flexDirection: 'column', overflow: 'hidden' }}>
        {rows && !rows.length ? <div className="hud-empty">统计期内暂无数据</div> : trendOpt ? <HudChart option={trendOpt} /> : <div className="hud-skel" style={{ flex: 1 }} />}
      </HudPanel>
    </div></>}
  </div>
}
