import React, { useMemo } from 'react'
import { HudChart, HudPanel } from '../../../components/hud'
import { display, positive, removalProfile } from './processModel'
import './pro.css'

const STAGES = ['进水负荷', '生物处理＊', '深度过滤＊', '出水 / 回用']
export default function ProductionBalance({ latest = {}, summary = {}, period, plantName }) {
  const profiles = useMemo(() => removalProfile(latest), [latest])
  const energy = positive(summary.power), pac = positive(summary.pac), carbon = positive(summary.carbon)
  const removal = useMemo(() => ({
    color: profiles.map(p => p.color), legend: { top: 0, left: 'center', textStyle: { color: '#abc4da' } },
    grid: { left: 50, right: 20, top: 38, bottom: 28 }, tooltip: { trigger: 'axis', valueFormatter: v => display(v) + '%' },
    xAxis: { type: 'category', data: STAGES, axisLabel: { interval: 0 } },
    yAxis: { type: 'value', name: '累计去除率 %', max: 100 },
    series: profiles.map(p => ({ name: p.name, type: 'bar', data: p.rates, barMaxWidth: 20, itemStyle: { borderRadius: [3, 3, 0, 0] } })),
  }), [profiles])
  const structure = useMemo(() => ({
    color: ['#38bdf8', '#2dd4bf', '#a78bfa', '#7894b0'],
    tooltip: { trigger: 'item', valueFormatter: v => display(v) },
    series: [
      { type: 'pie', name: '电耗工况推算 kWh', radius: ['40%', '65%'], center: ['26%', '48%'], label: { show: false },
        data: energy === null ? [] : [['曝气', .58], ['提升回流', .18], ['深度处理', .12], ['其他', .12]].map(([name, share]) => ({ name, value: energy * share })) },
      { type: 'pie', name: '药耗记录 kg', radius: ['40%', '65%'], center: ['76%', '48%'], label: { show: false },
        data: [{ name: 'PAC', value: pac, itemStyle: { color: '#fbbf24' } }, { name: '碳源', value: carbon, itemStyle: { color: '#fb923c' } }].filter(x => x.value !== null) },
    ],
  }), [energy, pac, carbon])
  return <section className="ww-pro-production" aria-label="污染物逐级去除与电药耗结构">
    <HudPanel title="污染物逐级去除率对比" icon="drop" ext={<span>{plantName} · 最新监测快照</span>}>
      <p className="ww-pro-note">进水负荷 → 生物处理 → 深度过滤 → 达标出水 / 回用；＊中间段按端点差值分配，标为工况推算。</p>
      {profiles.some(p => p.rates.some(v => v !== null)) ? <HudChart option={removal} /> : <div className="hud-empty">进出水浓度缺失或进水为 0，无法计算去除率</div>}
      <div className="ww-pro-endpoints">{profiles.map(p => <span key={p.code} style={{ borderColor: p.color }}>{p.name} {display(p.incoming)} → {display(p.outgoing)} mg/L</span>)}</div>
      <p className="ww-pro-note">去除率按浓度计算；出水高于进水时保留负值。是否达标以原出水限值监控为准，回用需另核标准。</p>
    </HudPanel>
    <HudPanel title="电耗 / 药耗占比结构" icon="zap" ext={<span>{period} · 累计量</span>}>
      <div className="ww-pro-structure-totals"><span>电耗 {display(energy, 0)} kWh</span><span>药耗 {pac === null || carbon === null ? '—' : display(pac + carbon, 0)} kg</span></div>
      {energy !== null || pac !== null || carbon !== null ? <HudChart option={structure} /> : <div className="hud-empty">所选周期暂无电药耗记录</div>}
      <div className="ww-pro-note">电耗分项：曝气 58% · 提升回流 18% · 深度处理 12% · 其他 12%（工况推算，待分表校核）。</div>
      <div className="ww-pro-note">药耗：PAC {display(pac, 0)} kg（{display(pac !== null && carbon !== null && pac + carbon > 0 ? pac / (pac + carbon) * 100 : null)}%）/ 碳源 {display(carbon, 0)} kg（{display(pac !== null && carbon !== null && pac + carbon > 0 ? carbon / (pac + carbon) * 100 : null)}%）；质量占比，缺失项不计为零。</div>
    </HudPanel>
  </section>
}
