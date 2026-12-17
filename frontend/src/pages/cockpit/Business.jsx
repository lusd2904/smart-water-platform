import { Insights, useSettlement } from './P5Insights'
import React, { useMemo, useState } from 'react'
import { api, useApi } from '../../api'
import { useApp } from '../../ctx'
import { fmt, DataTable } from '../../components/ui'
import { Icon, HudKpis, HudKpi, HudPanel, HudChart, HudSeg, HudBar, HudKv } from '../../components/hud'
import { PRICE_TEXT, RANGES, TARIFF, COST_ITEMS, fullCost, budgetOf, byPlantMap, todayStr } from './common'
import { ck } from './api'
import { Load, CtxBar } from './widgets'
import BusinessAnalysis from './pro/BusinessAnalysis'
import './cockpit.css'

// 经营管理（E 范式；详细设计 2.4）
// 运营成本（不含折旧）= (电费 + 药剂 + 污泥处置 + 人工 + 维修) / 处理水量
//   电/药/泥：/metrics/query 运行量 × common.js 单价；人工、维修：/cockpit/cost 汇总 maint_records.cost（按厂、按月）
// 水费收入 = 处理量 × TARIFF（common.js）；预算执行率 = 实际 / 预算（BUDGET 单价 × 设计规模 × 区间天数）
const METRICS = ['inflow', 'power', 'pac', 'carbon', 'sludge']
const w = v => v / 1e4 // 元 → 万元
const rateC = r => r == null ? undefined : r > 105 ? '#f87171' : r > 100 ? '#fbbf24' : '#34d399'
const rateCls = r => r == null ? '' : r > 105 ? 'danger' : r > 100 ? 'warn' : 'ok'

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

export default function Business() {
  const { ver } = useApp()
  const [preset, setPreset] = useState('this_month')
  const [pane, setPane] = useState('decision')
  const settlement = useSettlement(preset, pane === 'settle')
  const biz = useApi(() => ck.businessDetail({ preset }), [ver, preset]).data
  const totSt = useApi(() => api.metricQuery({ metrics: METRICS, timeRange: { preset } }), [ver, preset])
  const bpSt = useApi(() => api.metricQuery({ metrics: METRICS, groupBy: 'plant', timeRange: { preset } }), [ver, preset])
  const costSt = useApi(() => ck.cost(preset), [ver, preset])
  const trendSt = useApi(() => api.metricQuery({ metrics: METRICS, groupBy: 'time', granularity: 'day', timeRange: { preset: 'last_30d' } }), [ver])
  const plants = useApi(() => api.plants(), [ver]).data
  const mc = costSt.data, tot = totSt.data, bp = bpSt.data, trend = trendSt.data
  const ready = tot && bp && mc && plants

  // 分厂经营
  const rows = useMemo(() => {
    if (!ready) return null
    const m = byPlantMap(bp.rows), mt = byPlantMap(mc.byPlant)
    return plants.map(p => {
      const c = fullCost(m[p.id], mt[p.id]), b = budgetOf(p.capacity, mc.days), bt = Object.values(b).reduce((s, v) => s + v, 0)
      return { id: p.id, name: p.shortName, capacity: p.capacity, ...c, budget: b, budgetTotal: bt, exec: bt ? c.total / bt * 100 : null }
    }).filter(r => r.inflow > 0).sort((a, b) => a.ton - b.ton)
  }, [ready, bp, mc, plants])

  // 集团汇总
  const g = useMemo(() => {
    if (!ready) return null
    const mt = mc.byPlant.reduce((s, x) => ({ upkeep: s.upkeep + x.upkeep, repair: s.repair + x.repair }), { upkeep: 0, repair: 0 })
    const c = fullCost(tot.rows?.[0], mt), cap = plants.reduce((s, p) => s + p.capacity, 0), b = budgetOf(cap, mc.days)
    const bt = Object.values(b).reduce((s, v) => s + v, 0)
    return { ...c, budget: b, budgetTotal: bt, exec: bt ? c.total / bt * 100 : null }
  }, [ready, tot, mc, plants])

  const trendOpt = useMemo(() => {
    if (!trend) return null
    const rs = (trend.rows || []).filter(r => r.dim !== todayStr()), cs = rs.map(r => fullCost(r))
    return {
      grid: { left: 56, right: 56, top: 40, bottom: 26 }, legend: { top: 0, left: 'center', textStyle: { color: '#9cc9f0' } },
      xAxis: { type: 'category', data: rs.map(r => r.dim.slice(5)) },
      yAxis: [{ type: 'value', name: '万元', nameTextStyle: { color: '#7fb0dd' } }, { type: 'value', name: '元/m³', nameTextStyle: { color: '#7fb0dd' }, splitLine: { show: false } }],
      series: [
        ...COST_ITEMS.slice(0, 3).map(it => ({ name: it.n, type: 'bar', stack: 'c', barWidth: '55%', itemStyle: { color: it.c }, data: cs.map(x => +w(x[it.k]).toFixed(2)) })),
        { name: '水费收入(估算)', type: 'line', smooth: true, symbol: 'none', lineStyle: { color: '#3ff2ff', width: 2 }, itemStyle: { color: '#3ff2ff' }, data: cs.map(x => +w(x.revenue).toFixed(2)) },
        { name: '吨水直接成本', type: 'line', yAxisIndex: 1, smooth: true, symbol: 'none', lineStyle: { color: '#ffc53d', width: 2, type: 'dashed' }, itemStyle: { color: '#ffc53d' }, data: cs.map(x => +(x.ton || 0).toFixed(3)) },
      ],
    }
  }, [trend])

  const monthOpt = useMemo(() => mc && {
    grid: { left: 50, right: 16, top: 34, bottom: 24 }, legend: { top: 0, right: 6, textStyle: { color: '#9cc9f0', fontSize: 12 } },
    tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' }, valueFormatter: v => v + ' 万元' },
    xAxis: { type: 'category', data: mc.monthly.map(m => m.month.slice(2)) }, yAxis: { type: 'value', name: '万元', nameTextStyle: { color: '#7fb0dd' } },
    series: [
      { name: '日常维修', type: 'bar', stack: 'm', barWidth: 16, itemStyle: { color: '#ff8a3d' }, data: mc.monthly.map(m => +w(m.repair - m.overhaul).toFixed(1)) },
      { name: '大修', type: 'bar', stack: 'm', itemStyle: { color: '#ff4d4f' }, data: mc.monthly.map(m => +w(m.overhaul).toFixed(1)) },
      { name: '人工(运维保养)', type: 'bar', stack: 'm', itemStyle: { color: '#ffc53d' }, data: mc.monthly.map(m => +w(m.upkeep).toFixed(1)) },
    ],
  }, [mc])

  const pieOpt = useMemo(() => g && {
    tooltip: { trigger: 'item', formatter: '{b}: {c} 万元 ({d}%)' },
    legend: { orient: 'horizontal', left: 'center', bottom: 4, width: '100%', textStyle: { color: '#9cc9f0', fontSize: 11 }, itemWidth: 8, itemHeight: 8, itemGap: 8,
      formatter: n => { const it = COST_ITEMS.find(i => i.n === n); return `${n}  ${fmt(w(g[it.k]), 1)}万  ${fmt(g[it.k] / g.total * 100, 1)}%` } },
    // 圆环大小协调并上移，为底部换行图例留出独立空间。
    series: [{ type: 'pie', radius: ['36%', '56%'], center: ['50%', '35%'], label: { show: false },
      itemStyle: { borderColor: '#021028', borderWidth: 2 },
      data: COST_ITEMS.map(it => ({ name: it.n, value: +w(g[it.k]).toFixed(1), itemStyle: { color: it.c } })) }],
  }, [g])

  const budgetOpt = useMemo(() => g && {
    grid: { left: 96, right: 60, top: 26, bottom: 10 }, legend: { top: 0, right: 6, textStyle: { color: '#9cc9f0', fontSize: 11 }, itemWidth: 10, itemHeight: 6 },
    tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' }, valueFormatter: v => v + ' 万元' },
    xAxis: { type: 'value', show: false }, yAxis: { type: 'category', inverse: true, data: COST_ITEMS.map(i => i.n), axisTick: { show: false }, axisLabel: { color: '#cfe8ff', fontSize: 12 } },
    series: [
      { name: '预算', type: 'bar', barWidth: 12, barGap: '-100%', itemStyle: { color: 'rgba(47,180,255,.2)', borderColor: 'rgba(47,180,255,.6)' }, data: COST_ITEMS.map(i => +w(g.budget[i.k]).toFixed(1)) },
      { name: '实际', type: 'bar', barWidth: 12, data: COST_ITEMS.map(i => { const r = g[i.k] / g.budget[i.k] * 100; return { value: +w(g[i.k]).toFixed(1), itemStyle: { color: rateC(r) } } }),
        label: { show: true, position: 'right', color: '#fff', fontSize: 11, formatter: p => fmt(g[COST_ITEMS[p.dataIndex].k] / g.budget[COST_ITEMS[p.dataIndex].k] * 100, 1) + '%' } },
    ],
  }, [g])

  const cols = [
    { k: 'name', t: '厂站' },
    { k: 'inflow', t: '水量(万m³)', r: r => <span className="ck-num">{fmt(r.inflow / 1e4, 1)}</span> },
    { k: 'revenue', t: '收入(万元)', r: r => <span className="ck-num">{fmt(w(r.revenue), 1)}</span> },
    { k: 'direct', t: '电药泥(万元)', r: r => <span className="ck-num">{fmt(w(r.power + r.drug + r.sludge), 1)}</span> },
    { k: 'mt', t: '人工维修(万元)', r: r => <span className="ck-num">{fmt(w(r.labor + r.repair), 1)}</span> },
    { k: 'total', t: '总成本(万元)', r: r => <span className="ck-num">{fmt(w(r.total), 1)}</span> },
    { k: 'ton', t: '吨水成本', r: r => <span className="ck-num" style={{ color: 'var(--hud-primary)' }}>{fmt(r.ton, 3)}</span> },
    { k: 'margin', t: '毛利率', r: r => <span className="ck-num" style={{ color: r.margin < 0 ? 'var(--hud-danger)' : 'var(--hud-ok)' }}>{fmt(r.margin, 1)}%</span> },
    { k: 'exec', t: '预算执行', w: 150, r: r => <div style={{ minWidth: 120 }}><HudBar v={r.exec} max={120} unit="%" n={1} c={rateCls(r.exec)} /></div> },
  ]
  const rn = RANGES.find(r => r.v === preset)?.n
  const err = totSt.error || bpSt.error || costSt.error
  const errBox = <div className="hud-empty" style={{ color: 'var(--hud-danger)' }}>加载失败：{err}</div>
  const skel = <div className="hud-skel" style={{ flex: 1 }} />
  const records = mc?.byPlant?.reduce((s, x) => s + x.records, 0)
  const chartBody = { display: 'flex', flexDirection: 'column', overflow: 'hidden' }
  const exportProfitCsv = () => {
    if (!rows?.length) return
    const rawMap = byPlantMap(bp?.rows)
    const rawTot = tot?.rows?.[0]
    const toRow = (name, c, raw) => {
      const drugKg = raw?.pac != null || raw?.carbon != null ? ((raw?.pac || 0) + (raw?.carbon || 0)).toFixed(1) : ''
      return [
        name,
        rn || preset,
        c.inflow != null ? (c.inflow / 1e4).toFixed(2) : '',
        raw?.power != null ? Number(raw.power).toFixed(1) : '',
        drugKg,
        w(c.power).toFixed(2),
        w(c.drug).toFixed(2),
        w(c.sludge).toFixed(2),
        w(c.labor + c.repair).toFixed(2),
        w(c.total).toFixed(2),
        w(c.revenue).toFixed(2),
        w(c.profit).toFixed(2),
        c.margin != null ? c.margin.toFixed(1) : '',
        c.ton != null ? c.ton.toFixed(3) : '',
        c.exec != null ? c.exec.toFixed(1) : '',
      ]
    }
    const dataRows = rows.map(r => toRow(r.name, r, rawMap[r.id]))
    if (g) dataRows.push(toRow('集团汇总', g, rawTot))
    downloadCsv(
      `集团经营损益明细_${rn || preset}_${todayStr()}.csv`,
      ['厂站', '统计范围', '水量(万m³)', '电耗(kWh)', '药耗(kg)', '电费(万元)', '药剂费(万元)', '污泥处置费(万元)', '人工维修费(万元)', '运行成本(万元)', '水费收入估算(万元)', '毛利(万元)', '毛利率(%)', '吨水成本(元/m³)', '预算执行率(%)'],
      dataRows
    )
  }

  return <div className="ck-e">
    <CtxBar icon={<Icon n="money" s={15} />} title="经营管理" note={PRICE_TEXT}>
      <span>统计范围</span><HudSeg items={RANGES.map(r => ({ k: r.v, t: r.n }))} value={preset} onChange={setPreset} />
      <HudSeg items={[{ k: 'decision', t: '全成本决策' }, { k: 'cost', t: '费用分析' }, { k: 'settle', t: '结算与故障' }]} value={pane} onChange={setPane} />
      <Insights preset={preset} /><Insights preset={preset} carbon />
      <button type="button" className="hud-btn sm ghost" onClick={exportProfitCsv} disabled={!rows?.length}>
        <Icon n="file" s={13} />导出损益 CSV
      </button>
    </CtxBar>
    <HudKpis>
      <HudKpi k="处理水量" icon="drop" v={g ? g.inflow / 1e4 : null} n={1} unit="万m³" sub={rn} />
      <HudKpi k="水费收入（估算）" icon="money" v={g ? w(g.revenue) : null} n={1} unit="万元" sub={`结算单价 ${TARIFF} 元/m³`} />
      <HudKpi k="运营成本（不含折旧）" icon="file" v={g ? w(g.total) : null} n={1} unit="万元" color="var(--hud-warn)" sub={g ? `人工维修 ${fmt(w(g.labor + g.repair), 1)} 万元` : ''} />
      <HudKpi k="吨水运营成本" icon="gauge" v={g?.ton} n={3} unit="元/m³" color="var(--hud-primary)"
        sub={g ? `直接 ${fmt((g.power + g.drug + g.sludge) / g.inflow, 3)} · 人工维修 ${fmt((g.labor + g.repair) / g.inflow, 3)}` : ''} />
      <HudKpi kind="dual" k="毛利 / 毛利率" icon="trendUp" glow={g ? (g.profit < 0 ? 'danger' : 'ok') : null}
        sv={[{ k: '收入 − 总成本', v: g ? w(g.profit) : null, unit: '万元', n: 1, color: g?.profit < 0 ? 'var(--hud-danger)' : 'var(--hud-ok)' },
          { k: '毛利率', v: g?.margin, unit: '%', n: 1, color: g?.margin < 0 ? 'var(--hud-danger)' : 'var(--hud-ok)' }]} />
    </HudKpis>
    {pane === 'decision' && <HudPanel title="吨水全成本 / 漏失损益 / 绿色创收" icon="chart" flex={1} bodyStyle={{ display: 'flex', minHeight: 0, overflow: 'hidden' }}>
      <BusinessAnalysis total={g} preset={preset} loading={totSt.loading || costSt.loading} error={err} />
    </HudPanel>}
    {pane === 'settle' && <div className="ck-row" style={{ flex: 1, gridTemplateColumns: 'minmax(0,1fr) minmax(0,1fr) minmax(0,1fr)' }}>
      <HudPanel title="按效结算差额" icon="money" bodyStyle={{ display: 'flex', flexDirection: 'column' }}>
        <HudKv cols={2} items={[
          { k: '基准水费', v: settlement.base, unit: '万元', n: 1 },
          { k: '按效金额', v: settlement.effect, unit: '万元', n: 1 },
          { k: '差额', v: settlement.diff, unit: '万元', n: 1 },
          { k: '超标天数', v: settlement.over, n: 0 },
        ]} />
        <div className="ck-note">{settlement.error || (settlement.ready ? settlement.formula : '正在核算…')}</div>
        <div className="ck-scroll"><DataTable rows={settlement.plants} rowKey="plantId" columns={[
          { k: 'plantName', t: '厂站' },
          { k: 'diff', t: '差额（万元）', r: r => <span className="ck-num">{r.diff == null ? '—' : fmt(r.diff / 1e4, 2)}</span> },
          { k: 'assessGrade', t: '考核' },
        ]} /></div>
      </HudPanel>
      <HudPanel title="外委合同" icon="file" bodyStyle={{ display: 'flex', flexDirection: 'column' }}>
        <HudKv cols={2} items={[
          { k: '在执行', v: biz?.contracts?.summary?.active, n: 0 },
          { k: '即将到期', v: biz?.contracts?.summary?.expiring, n: 0 },
          { k: '已到期', v: biz?.contracts?.summary?.expired, n: 0 },
          { k: '合同额', v: (biz?.contracts?.summary?.amount || 0) / 1e4, unit: '万元', n: 1 },
        ]} />
        <div className="ck-scroll"><DataTable rows={biz?.contracts?.list || []} rowKey="id" columns={[
          { k: 'name', t: '合同' },
          { k: 'plantName', t: '厂站' },
          { k: 'status', t: '状态' },
        ]} /></div>
      </HudPanel>
      <HudPanel title="设备故障率" icon="cpu" bodyStyle={{ display: 'flex', flexDirection: 'column' }}>
        <HudKv cols={2} items={[
          { k: '完好率', v: biz?.equipFault?.summary?.intactRate, unit: '%', n: 1 },
          { k: '故障率', v: biz?.equipFault?.summary?.faultRate, unit: '%', n: 1 },
          { k: '故障台数', v: biz?.equipFault?.summary?.fault, n: 0 },
          { k: '单次维修费', v: biz?.equipFault?.summary?.costPerFault, unit: '元', n: 0 },
        ]} />
        <div className="ck-note">{biz?.equipFault?.caliber?.faultRateFormula}。{biz?.equipFault?.caliber?.intactRateFormula}</div>
        <div className="ck-scroll"><DataTable rows={biz?.equipFault?.plants || []} rowKey="plantId" columns={[
          { k: 'plantName', t: '厂站' },
          { k: 'faultRate', t: '故障率%', r: r => <span className="ck-num">{fmt(r.faultRate, 1)}</span> },
          { k: 'intactRate', t: '完好率%', r: r => <span className="ck-num">{fmt(r.intactRate, 1)}</span> },
        ]} /></div>
      </HudPanel>
    </div>}
    {pane === 'cost' && <><div className="ck-row" style={{ flex: 1, gridTemplateColumns: 'minmax(0,1fr) 640px' }}>
      <HudPanel title="近30天直接成本与水费收入（日）" icon="chart" bodyStyle={chartBody}>
        <Load st={trendSt} data={trend && trendOpt}><HudChart option={trendOpt} /></Load>
      </HudPanel>
      <HudPanel title="近12个月人工与维修费用" icon="wrench" ext={<span>来源：维保记录 maint_records.cost</span>} bodyStyle={chartBody}>
        <Load st={costSt} data={mc && monthOpt}><HudChart option={monthOpt} /></Load>
      </HudPanel>
    </div>
    <div className="ck-row" style={{ flex: 1, gridTemplateColumns: 'minmax(280px,.9fr) minmax(360px,1.1fr) minmax(0,1.8fr)' }}>
      <HudPanel title="成本构成" icon="chart" bodyStyle={chartBody}>{err ? errBox : pieOpt ? <HudChart option={pieOpt} /> : skel}</HudPanel>
      <HudPanel title="预算执行" icon="target" ext={<span>预算单价见 common.js</span>} bodyStyle={{ ...chartBody, gap: 8 }}>
        {err ? errBox : !budgetOpt ? skel : <>
          <HudKv cols={3} items={[
            { k: '预算执行率', v: g.exec, unit: '%', n: 1, color: rateC(g.exec) },
            { k: '区间预算', v: w(g.budgetTotal), unit: '万元', n: 1 },
            { k: '维保记录', v: records, unit: '条', n: 0 },
          ]} />
          <HudChart option={budgetOpt} />
        </>}
      </HudPanel>
      <HudPanel title="各厂运营成本对比（不含折旧）" icon="list">
        {err ? errBox : <DataTable columns={cols} rows={rows} />}
      </HudPanel>
    </div></>}
  </div>
}
