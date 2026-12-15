import React, { useMemo, useState } from 'react'
import { http, useApi } from '../../../api'
import { useApp } from '../../../ctx'
import { HudChart, HudDeepLink } from '../../../components/hud'
import { fmt } from '../../../components/ui'
import { PRICE, TARIFF } from '../common'
import { costBreakdown, number, sumKnown } from './models'
import './pro.css'

const show = (value, digits = 2) => value == null ? '—' : fmt(value, digits)
export default function BusinessAnalysis({ total, preset, loading, error }) {
  const { ver } = useApp()
  const [depreciation, setDepreciation] = useState('0.12')
  const [salesPrice, setSalesPrice] = useState(String(TARIFF))
  const [reusePrice, setReusePrice] = useState('0.90')
  const supply = useApi(() => http.get('/supply/overview'), [ver])
  const leak = useApi(() => http.get('/supply/t25/leak/cjj92'), [ver])
  const resources = useApi(() => http.get('/p5/cockpit/resources', { params: { preset } }), [ver, preset])
  const production = useApi(() => http.get('/p5/wwtp/production'), [ver])
  const model = useMemo(() => !loading && !error && number(depreciation) <= 5 ? costBreakdown(total, number(depreciation)) : null, [total, depreciation, loading, error])
  const option = useMemo(() => {
    if (!model) return null
    const parts = model.parts
    return {
      grid: { left: 48, right: 22, top: 42, bottom: 32 },
      tooltip: { trigger: 'axis', confine: true, axisPointer: { type: 'shadow' }, formatter: params => {
        const index = params[0]?.dataIndex
        const part = parts[index]
        return (part?.name || '吨水全成本') + '：' + show(part ? part.value : model.ton, 3) + ' 元/m³' + (part ? '<br/>累计：' + show(part.base + part.value, 3) : '')
      } },
      xAxis: { type: 'category', data: parts.map(x => x.name).concat('全成本'), axisLabel: { color: '#a8d6f5', fontSize: 11 } },
      yAxis: { type: 'value', name: '元/m³', nameTextStyle: { color: '#7fb0dd' }, splitNumber: 4 },
      series: [
        { name: '累计底座', type: 'bar', stack: 'total', silent: true, tooltip: { show: false }, itemStyle: { color: 'transparent' }, emphasis: { disabled: true }, data: parts.map(x => x.base).concat(0) },
        { name: '成本增量', type: 'bar', stack: 'total', barMaxWidth: 42, data: parts.map(x => ({ value: x.value, itemStyle: { color: x.color } })).concat({ value: model.ton, itemStyle: { color: '#3ff2ff' } }), label: { show: true, position: 'top', color: '#d8f2ff', formatter: p => show(p.value, 3) } },
      ],
    }
  }, [model])
  const price = number(salesPrice), reuseUnitPrice = number(reusePrice)
  const kpi = supply.loading ? null : supply.data?.kpi
  const flowRows = supply.loading ? [] : supply.data?.trend || []
  const scopedFlow = useMemo(() => {
    if (preset === 'yesterday') return number(kpi?.supplyY) == null || number(kpi?.salesY) == null ? null : { supply: number(kpi.supplyY), sales: number(kpi.salesY) }
    const now = new Date(), month = String(now.getMonth() + 1).padStart(2, '0'), prior = new Date(now.getFullYear(), now.getMonth() - 1, 1), priorMonth = String(prior.getMonth() + 1).padStart(2, '0')
    let days = flowRows
    if (preset === 'last_7d') days = flowRows.slice(-7)
    if (preset === 'this_month') days = flowRows.filter(r => String(r.date || '').startsWith(month + '-'))
    if (preset === 'last_month') days = flowRows.filter(r => String(r.date || '').startsWith(priorMonth + '-'))
    if (!days.length) return null
    return { supply: sumKnown(days.map(r => r.supply)), sales: sumKnown(days.map(r => r.sales)) }
  }, [preset, kpi, flowRows])
  const supplied = number(scopedFlow?.supply), sold = number(scopedFlow?.sales)
  const gap = supplied != null && sold != null ? Math.max(0, (supplied - sold) * 1e4) : null
  const cjj = leak.loading ? null : leak.data?.summary
  const realLossM3d = number(cjj?.realLossM3d), apparentM3d = number(cjj?.apparentLossM3d)
  const days = preset === 'yesterday' ? 1 : preset === 'last_7d' ? 7 : preset === 'last_30d' ? 30 : preset === 'last_month' ? new Date(new Date().getFullYear(), new Date().getMonth(), 0).getDate() : Math.max(new Date().getDate() - 1, 1)
  const realLoss = realLossM3d == null ? null : realLossM3d * days
  const apparent = apparentM3d == null ? null : apparentM3d * days
  const lossRows = [
    ['产销差 · ' + preset, gap, preset === 'yesterday' ? '昨日供水减计费售水' : '供水接口可用日汇总×10,000 m³'],
    ['真实漏失 · ' + preset, realLoss, 'CJJ昨日真实漏失×测算天数，情景外推'],
    ['表观漏失 · ' + preset, apparent, 'CJJ昨日表观漏失×测算天数，情景外推'],
  ]
  const resourceRows = resources.loading ? [] : resources.data?.rows || []
  const hasGreen = resourceRows.length > 0 && resourceRows.some(r => number(r.power) != null)
  const greenKwh = hasGreen ? sumKnown(resourceRows.map(r => number(r.power) == null ? null : Math.min(Math.max(0, r.power), Math.max(0, (number(r.pv_gen) || 0) + (number(r.gen) || 0))))) : null
  const netKg = resourceRows.some(r => number(r.netKg) != null) ? sumKnown(resourceRows.map(r => r.netKg)) : null
  const reuseRows = production.loading ? [] : production.data?.rows || []
  const reuseVolume = reuseRows.length && reuseRows.some(r => number(r.reuse) != null) ? sumKnown(reuseRows.map(r => r.reuse)) : null
  return <div className="pro-business-decision">
    <div className="pro-business-chart">
      <div className="pro-toolbar"><b>吨水全成本 · 六项瀑布拆解</b><label className="pro-input">折旧测算 <input aria-label="吨水折旧测算单价" type="number" min="0" max="5" step="0.01" value={depreciation} onChange={e => setDepreciation(e.target.value)} /> 元/m³</label></div>
      <div className="pro-cost-total"><strong>{show(model?.ton, 3)}</strong><span>元/m³ · 全成本测算</span><small>经营口径 {show(model?.operatingTon, 3)} + 折旧 {show(model?.depreciation, 3)}</small></div>
      {option ? <HudChart option={option} style={{ minHeight: 180 }} /> : <div className="hud-empty">{error || (loading ? '正在读取费用…' : '缺少有效水量或折旧单价')}</div>}
      <div className="pro-note">电药泥按运行量×配置单价，人工为运维保养费，维修单列；折旧按输入单价推算，非财务实绩。瀑布总柱等于六项累计，不计入下方创收潜力。</div>
    </div>
    <div className="pro-financial-loss">
      <div className="pro-toolbar"><b>产销差与漏失 · 经济损益表</b><HudDeepLink inline to="/supply/leak">漏损钻取</HudDeepLink></div>
      <label className="pro-input">售水测算单价 <input aria-label="售水测算单价" type="number" min="0" max="50" step="0.1" value={salesPrice} onChange={e => setSalesPrice(e.target.value)} /> 元/m³</label>
      <table className="pro-financial-table"><thead><tr><th>项目 / 水量口径</th><th>期间水量 m³</th><th>理论万元</th></tr></thead><tbody>{lossRows.map(([label, volume, basis]) => <tr key={label}><td>{label}<small>{basis}</small></td><td>{show(volume, 0)}</td><td className="pro-loss">{show(volume != null && price != null && price >= 0 ? volume * price / 1e4 : null)}</td></tr>)}</tbody></table>
      <div className="pro-note">金额=水量×测算售价；未扣回收成本与供水能力约束。产销差包含合法免费用水、表观及真实漏失；三行口径与期间不同，不能相加。</div>
      <div className="pro-source-note">{supply.error || leak.error || leak.data?.dataMeta?.note || '供售水：供水接口日序列；物理/表观漏失：按昨日 CJJ 92 结构外推，统计年 ' + (leak.data?.statYear || '—')}</div>
      <div className="pro-drills"><HudDeepLink inline to="/biz/order/leak">漏损工单</HudDeepLink><HudDeepLink inline to="/biz/assess/contracts">经营合同</HudDeepLink></div>
    </div>
    <div className="pro-business-green">
      <div className="pro-analysis-card"><b>绿电替代价值 · 本期估算</b><strong className="pro-green-value">{show(greenKwh == null ? null : greenKwh * PRICE.power / 1e4)}<em>万元</em></strong><span>替代电量 {show(greenKwh, 0)} kWh · 净间接碳排 {show(netKg == null ? null : netKg / 1000)} tCO₂e</span><small>光伏+沼气按全自用计，抵扣不超总用电；电价 {PRICE.power} 元/kWh。来源：{resources.error || resources.data?.caliber || '资源碳排数据'}</small></div>
      <div className="pro-analysis-card"><div className="pro-toolbar"><b>再生水创收潜力 · 近24h推算</b><HudDeepLink inline to="/wwtp/production">回用钻取</HudDeepLink></div><strong className="pro-green-value">{show(reuseVolume != null && reuseUnitPrice != null && reuseUnitPrice >= 0 ? reuseVolume * reuseUnitPrice / 1e4 : null)}<em>万元</em></strong><label className="pro-input">回用 {show(reuseVolume, 0)} m³ × <input aria-label="再生水测算单价" type="number" min="0" max="20" step="0.1" value={reusePrice} onChange={e => setReusePrice(e.target.value)} /> 元/m³</label><small>{production.error || '沿用生产接口进水×2.8%推算回用量；售价为情景假设，待计量及销售合同核实。'}</small></div>
    </div>
  </div>
}
