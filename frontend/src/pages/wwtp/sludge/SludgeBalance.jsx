import React, { useMemo, useState } from 'react'
import { HudChart, HudPanel, HudSeg } from '../../../components/hud'
import { display, sludgeBalance } from '../pro/processModel'
import '../pro/pro.css'

export default function SludgeBalance({ summary, period }) {
  const [scenario, setScenario] = useState('digestion')
  const b = useMemo(() => sludgeBalance(summary, scenario === 'digestion'), [summary, scenario])
  const energy = useMemo(() => {
    if (!b) return null
    const totalOut = (b.electricity || 0) + (b.heat || 0) + (b.losses || 0)
    const peakKwh = Math.max(b.fuel || 0, totalOut)
    const useMwh = peakKwh >= 10000
    return {
      animation: false,
      grid: { left: 68, right: 36, top: 8, bottom: 28 },
      tooltip: {
        trigger: 'axis',
        valueFormatter: v => useMwh ? `${display(v, 0)} kWh（${display(v / 1000, 1)} MWh）` : `${display(v, 0)} kWh`,
      },
      legend: { show: false },
      xAxis: {
        type: 'value',
        name: useMwh ? 'MWh' : 'kWh',
        nameLocation: 'middle',
        nameGap: 20,
        splitNumber: 4,
        axisLabel: {
          color: '#7f9bb8',
          hideOverlap: true,
          formatter: v => useMwh
            ? (v === 0 ? '0' : (v / 1000).toLocaleString('zh-CN', { maximumFractionDigits: 1 }))
            : Number(v).toLocaleString('zh-CN', { maximumFractionDigits: 1 }),
        },
      },
      yAxis: { type: 'category', data: ['沼气能量', '热电产出'] },
      series: [
        { name: '沼气低位热值', type: 'bar', stack: 'e', data: [b.fuel, 0], itemStyle: { color: '#a78bfa' } },
        { name: '绿电', type: 'bar', stack: 'e', data: [0, b.electricity], itemStyle: { color: '#34d399' } },
        { name: '可回收热', type: 'bar', stack: 'e', data: [0, b.heat], itemStyle: { color: '#fb923c' } },
        { name: '转换损失', type: 'bar', stack: 'e', data: [0, b.losses], itemStyle: { color: '#64748b' } },
      ],
    }
  }, [b])

  return <HudPanel className="ww-pro-sludge" title="污泥物料与能量流平衡" icon="zap" style={{ gridColumn: '1/-1' }}
    ext={<><span>{period} · 全部可见厂站</span><HudSeg value={scenario} onChange={setScenario} items={[{ k: 'digestion', t: '厌氧消化情景' }, { k: 'haul', t: '仅脱水外运' }]} /></>}>
    {!b ? <div className="hud-empty">暂无污泥量记录，无法建立物料平衡</div> : <div className="ww-pro-sludge-grid">
      <div>
        <div className="ww-pro-flowcards">
          <article><small>湿泥 · 含水率 96%＊</small><b>{display(b.wet)} t</b><span>干固体 {display(b.ds)} t DS</span></article><i>→</i>
          <article><small>脱水泥饼 · 含水率 80%＊</small><b>{display(b.cake)} t</b><span>绝干泥 {display(b.ds)} t DS</span></article><i>→</i>
          <article><small>{scenario === 'digestion' ? '厌氧消化 · 情景核算' : '外运处置'}</small><b>{scenario === 'digestion' ? display(b.biogas, 0) + ' Nm³' : display(b.cake) + ' t'}</b><span>{scenario === 'digestion' ? '沼气 → 热电联产' : '泥饼联单核验'}</span></article>
        </div>
        <div className="ww-pro-ledger"><span>脱水液回流 <b>{display(b.filtrate)} t</b></span><span>消化降解 <b>{display(b.destroyed)} t DS</b></span><span>残余外运泥饼＊ <b>{display(b.residualCake)} t</b></span></div>
        <p className="ww-pro-note">物料闭合：湿泥 = 脱水液 + 泥饼；泥饼 DS = 降解 DS + 残余 DS。消化分支按 DS 核算，沼气以 Nm³ 单独计量。</p>
        <p className="ww-pro-note">＊工况推算：期间污泥量按 80% 含水泥饼折算；湿泥 96%、VS/DS 70%、VS 降解 50%。常规消化在最终脱水之前，此处连线表达核算关系；情景不代表厂站已建消化系统。</p>
      </div>
      <div className="ww-pro-energy">
        <div className="ww-pro-energy-kpis"><span>热电联产绿电＊<b>{display(b.electricity, 0)} kWh</b></span><span>回收热量＊<b>{display(b.heat, 0)} kWh</b></span><span>电力自给率＊<b>{display(b.selfSupply)}%</b></span></div>
        <HudChart option={energy} />
        <p className="ww-pro-note">绿电 35% / 余热 45% / 损失 20%；产气 0.8 Nm³/kg 降解 VS，甲烷 60%，热值 9.94 kWh/Nm³。</p>
        <p className="ww-pro-note">自给率 = min(推算绿电 + 光伏记录, 厂用电) / 厂用电；光伏 {display(b.pv, 0)} kWh，厂用电 {display(b.power, 0)} kWh。缺测不计为零，均为期间累计。</p>
      </div>
    </div>}
  </HudPanel>
}
