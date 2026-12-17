import React, { useEffect, useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { fmt, DataTable } from '../../../components/ui'
import { HudPanel, HudChart, HudKv, HudTag, HudKpis, HudKpi } from '../../../components/hud'
import { wapi } from '../shared/wapi'
import { Loading } from '../shared/hud'

// 工艺吨水电耗行业对标基准（kWh/m³）：按工艺类型对标；AAO 按设计规模分大厂（≥10 万m³/d）/ 小厂。
export const ENERGY_BENCH = [
  { key: 'AGS', label: 'AGS', value: 0.212 },
  { key: 'AAO_L', label: 'AAO大厂', value: 0.249 },
  { key: 'MBBR', label: 'MBBR', value: 0.252 },
  { key: 'AAO_S', label: 'AAO小厂', value: 0.297 },
  { key: 'MBR', label: 'MBR', value: 0.315 },
]
export const BENCH_TEXT = ENERGY_BENCH.map(b => `${b.label} ${b.value.toFixed(3)}`).join(' / ') + ' kWh/m³'
export function energyBenchmark(plant) {
  const p = String(plant?.process || '').toUpperCase()
  const cap = Number(plant?.capacity)
  const key = /AGS|颗粒/.test(p) ? 'AGS' : /MBBR/.test(p) ? 'MBBR' : /MBR|膜/.test(p) ? 'MBR'
    : /AAO|A2O|A\/A\/O|氧化沟/.test(p) ? (cap >= 10 ? 'AAO_L' : 'AAO_S') : null
  return ENERGY_BENCH.find(b => b.key === key) || null
}
// 实测相对基准的偏差 %（实测或基准无效时返回 null，绝不补零）
export const benchDeviation = (measured, base) => {
  const m = measured == null || measured === '' ? NaN : Number(measured)
  return Number.isFinite(m) && base > 0 ? (m - base) / base * 100 : null
}
const signed = v => v == null ? '--' : (v > 0 ? '+' : '') + v.toFixed(1) + '%'

// 生产运行扩展：W01 矩阵、W02/X34 模板、W07 水量、W11 电量、W06 排泥、X33 SVI、A02 预测、A03 问数目录。
export default function T25Block({ pid, predict, plant }) {
  const go = useNavigate()
  const [d, setD] = useState(null)
  const [pred, setPred] = useState(null)
  const [ask, setAsk] = useState(null)
  const [tpl, setTpl] = useState('')

  useEffect(() => {
    if (!pid) return
    setD(null); setPred(null)
    wapi.productionDetail(pid).then(x => { setD(x); setTpl(x?.processPanel?.activeTemplate || '') }).catch(() => setD(false))
    wapi.predictExt(pid).then(setPred).catch(() => setPred(false))
  }, [pid])
  useEffect(() => { wapi.askCatalog().then(setAsk).catch(() => setAsk(false)) }, [pid])

  const active = (d?.processPanel?.templates || []).find(t => t.key === (tpl || d?.processPanel?.activeTemplate))
  const wb = d?.waterBalance
  const matrixRows = (d?.matrix || []).flatMap(g => (g.items || []).map(x => ({ ...x, stage: g.stage })))
  const sourceName = s => s === 'demo' ? '演示' : s === 'estimated' ? '未计量（估算）' : s === 'iot_live' ? '实测' : s === 'metric_points' ? '实测' : (s || '缺测')
  const en = d?.energySplit
  const svi = d?.svi
  // 复用已注册的柱图；水量分配不依赖首屏未加载的桑基图模块。
  const axisLabel = { hideOverlap: true, color: '#9ec1df' }
  const grid = { containLabel: true, left: 10, right: 14, top: 36, bottom: 8 }
  const balance = wb && {
    animation: false, grid, tooltip: { trigger: 'axis', confine: true },
    xAxis: { type: 'category', data: ['出水', '回用', '自用', '污泥带走', '闭合差'], axisLabel: { ...axisLabel, interval: 0 } },
    yAxis: { type: 'value', name: 'm³', nameTextStyle: { color: '#7f9bb8', fontSize: 11 }, splitNumber: 3, axisLabel },
    series: [{ type: 'bar', name: '水量 m³', data: [wb.effluent, wb.reuse, wb.selfUse, wb.sludgeLoss, wb.residualM3], barMaxWidth: 32, itemStyle: { borderRadius: [3, 3, 0, 0] } }],
  }
  // 实测吨水电耗 = 分时总表（峰+平+谷）电量 / 厂内水量平衡进水量；任一缺测则不计算
  const tou = en?.measured?.tou
  const touTotal = tou && [tou.peakKwh, tou.flatKwh, tou.valleyKwh].every(v => v != null) ? tou.peakKwh + tou.flatKwh + tou.valleyKwh : null
  const kwhPerM3 = touTotal != null && wb?.inflow > 0 ? touTotal / wb.inflow : null
  const bench = energyBenchmark(plant)
  const benchDev = bench ? benchDeviation(kwhPerM3, bench.value) : null
  const sviOpt = useMemo(() => {
    const s = svi?.series
    if (!s?.t?.length) return null
    return {
      animation: false, grid: { ...grid, top: 40 }, tooltip: { trigger: 'axis', confine: true }, legend: { top: 0, left: 'center', textStyle: { color: '#9cc9f0', fontSize: 11 } },
      xAxis: { type: 'category', data: s.t, axisLabel },
      yAxis: { type: 'value', name: 'mL/g', nameTextStyle: { color: '#7f9bb8', fontSize: 11 }, splitNumber: 3, axisLabel },
      series: [
        { name: 'SVI', type: 'line', smooth: true, symbol: 'none', data: s.svi, lineStyle: { color: '#38bdf8' } },
        { name: '阈值150', type: 'line', symbol: 'none', data: s.t.map(() => 150), lineStyle: { color: '#f87171', type: 'dashed' } },
      ],
    }
  }, [svi])
  const enOpt = useMemo(() => {
    if (!en?.measured) return null
    const parts = [
      ...(en.measured.items || []).map(x => [x.name + ' · 实测', x.kwh, null, 'measured']),
      ...(en.estimated.items || []).map(x => [x.name + ' · 估算', x.kwh, null, 'estimated']),
      ['峰段 · 实测', null, en.measured.tou?.peakKwh, 'measured'], ['平段 · 实测', null, en.measured.tou?.flatKwh, 'measured'], ['谷段 · 实测', null, en.measured.tou?.valleyKwh, 'measured'],
    ]
    return {
      animation: false, grid: { ...grid, top: 46 }, tooltip: { trigger: 'axis', confine: true },
      legend: { top: 0, left: 'center', type: 'scroll', itemWidth: 10, itemHeight: 7, textStyle: { fontSize: 11, color: '#a5cbe8' } },
      xAxis: { type: 'category', data: ['分单元 kWh', '分时段 kWh'], axisLabel: { ...axisLabel, interval: 0 } },
      yAxis: { type: 'value', name: 'kWh', nameTextStyle: { color: '#7f9bb8', fontSize: 11 }, splitNumber: 3, axisLabel },
      series: parts.map(([name, unit, tou, quality]) => ({ name, type: 'bar', stack: quality, barMaxWidth: 70, data: [unit, tou] })),
    }
  }, [en])

  if (d === null) return <div style={{ gridColumn: '1 / -1' }}><Loading text="加载工艺态势…" /></div>
  if (!d) return <div className="p5a-note">工艺态势暂不可用</div>
  const p0 = (ask?.items || []).filter(x => x.p0).slice(0, 8)

  return <>
    <div className="ck-note" style={{ gridColumn: '1 / -1' }}>
      演示口径，非考核 · 水量闭合差 = 进水 − 出水 − 回用 − 自用 − 污泥带走；
      峰谷电价{en?.tou?.note || ''}；SVI {svi?.caliberNote || ''}。驾驶舱只看态势，录入与审批在业务系统。
    </div>
    <HudKpis style={{ gridColumn: '1 / -1' }}>
      <HudKpi k="测点矩阵" icon="grid" v={matrixRows.length} n={0} unit="点" sub="实测 / 离线 / 演示分开标识" />
      <HudKpi k="水量闭合差" icon="drop" v={wb?.residualPct} n={2} unit="%" sub={`${fmt(wb?.residualM3, 0)} m³`} />
      <HudKpi k="鼓风电量占比" icon="zap" v={en?.blowerRatio} n={1} unit="%" sub={en?.blowerSource} />
      <HudKpi k="SVI" icon="flask" v={svi?.svi} n={1} unit="mL/g" glow={svi?.alarm ? 'warn' : null} sub="演示口径，非考核 · 阈值 150" />
    </HudKpis>
    {!predict && <>
    <HudPanel title="全工艺测点矩阵" icon="grid" style={{ gridColumn: '1 / 3' }} bodyStyle={{ display: 'flex', flexDirection: 'column' }}>
      <div className="ww-scroll"><DataTable rows={matrixRows} rowKey="code" columns={[
        { k: 'stage', t: '工段', w: 72 },
        { k: 'name', t: '测点' },
        { k: 'value', t: '当前值', r: x => <span className="num">{fmt(x.value, 2)} {x.unit}</span> },
        { k: 'status', t: '状态', w: 76, r: x => <HudTag c={x.source === 'demo' ? 'amber' : x.status === 'offline' ? 'red' : x.status === 'warn' ? 'amber' : 'green'}>{x.source === 'demo' ? '演示' : x.status === 'offline' ? '离线' : '实测'}</HudTag> },
        { k: 'source', t: '来源', w: 110, r: x => <span>{sourceName(x.source)}{x.source === 'iot_live' ? (x.q === 0 ? ' · 质控良' : ` · 质控码 ${x.q}`) : ''}</span> },
      ]} /></div>
    </HudPanel>
    <HudPanel title="工艺模板" icon="layers" ext={<select value={tpl} onChange={e => setTpl(e.target.value)} style={{ background: 'transparent', color: '#dbeafe', border: '1px solid rgba(148,195,240,.3)' }}>
      {(d.processPanel?.templates || []).map(t => <option key={t.key} value={t.key}>{t.name}</option>)}
    </select>}>
      <div className="ck-note">{active?.desc}</div>
      {(active?.sensors || []).map(s => <div key={s.code} className="ck-f"><span>{s.name} · {s.source === 'demo' ? '演示' : s.status === 'offline' ? '离线' : '实测'}{s.source === 'iot_live' ? (s.q === 0 ? ' · 质控良' : ` · 质控码 ${s.q}`) : ''}</span><b>{fmt(s.value, 2)} {s.unit}</b></div>)}
      <div className="ck-note">已适配氧化沟、气浮、转盘滤池等工艺模板，当前默认工艺：{active?.name || d.processPanel?.activeTemplate || '--'}。</div>
    </HudPanel>
    <HudPanel title="厂内水量平衡" icon="drop" bodyStyle={{ display: 'flex', flexDirection: 'column' }}>
      <HudKv cols={3} items={[
        { k: '进水', v: wb?.inflow, unit: 'm³', n: 0 },
        { k: '出水', v: wb?.effluent, unit: 'm³', n: 0 },
        { k: '回用', v: wb?.reuse, unit: 'm³', n: 0 },
        { k: '自用', v: wb?.selfUse, unit: 'm³', n: 0 },
        { k: '污泥带走', v: wb?.sludgeLoss, unit: 'm³', n: 0 },
        { k: '闭合差', v: wb?.residualM3, unit: 'm³', n: 0 },
      ]} />
      <div className="ck-note">计量来源：{Object.entries(wb?.sources || {}).map(([k, v]) => `${({ inflow: '进水', effluent: '出水', reuse: '回用', selfUse: '自用', sludgeLoss: '污泥带走' })[k]} ${sourceName(v)}`).join('；')}。闭合差 {fmt(wb?.residualM3, 0)} m³（{fmt(wb?.residualPct, 2)}%）。</div>
      {balance && <HudChart option={balance} />}
      <div className="ck-note">{wb?.formula}</div>
    </HudPanel>
    <HudPanel title="分单元与峰谷电量" icon="zap">
      {enOpt && <HudChart option={enOpt} />}
      <div className="ck-note" title={BENCH_TEXT} style={{ color: benchDev == null ? undefined : benchDev > 10 ? '#fbbf24' : '#34d399' }}>工艺电耗对标：{bench ? `${bench.label} 基准 ${bench.value.toFixed(3)} kWh/m³` : '当前工艺暂无行业基准'} · 实测吨水电耗 {kwhPerM3 == null ? '--' : kwhPerM3.toFixed(3)} kWh/m³ · 偏差 {signed(benchDev)}（行业基准：{BENCH_TEXT}）。</div>
      <div className="ck-note">峰 / 平 / 谷电量（实测总表）{fmt(en?.measured?.tou?.peakKwh, 0)} / {fmt(en?.measured?.tou?.flatKwh, 0)} / {fmt(en?.measured?.tou?.valleyKwh, 0)} kWh · 谷段占比 {fmt(en?.tou?.valleyPct, 1)}% · 覆盖率 {fmt(en?.quality?.measuredCoveragePct, 0)}%。</div>
      <div className="ck-note">时段口径：{en?.tou?.note} 电费按实测总表读数计算，费率为演示值。分项实测 {en?.measured?.items?.length || 0} 项；缺表/残差估算 {en?.estimated?.items?.map(x => `${x.name} ${fmt(x.kwh, 1)} kWh（估算）`).join('；') || '无'}。分时总表缺测时不补造峰平谷值。</div>
    </HudPanel>
    <HudPanel title="SV30 / SVI 与排泥回路" icon="activity">
      {sviOpt ? <HudChart option={sviOpt} /> : <div className="hud-empty">暂无 MLSS 序列</div>}
      <div className="ck-note">排泥建议 {fmt(d.sludgeLoop?.suggestWaste, 0)} m³/d（当前 {fmt(d.sludgeLoop?.currentWaste, 0)}）。{d.sludgeLoop?.note}</div>
      {d.flow2d?.nodes?.length > 0 && <div className="ck-note">二维流程：{d.flow2d.nodes.map(n => n.name).join(' → ')}</div>}
    </HudPanel>
    </>}
    {predict && <div className="p5a-predict">
    <HudPanel title="出水预测与溢流风险" icon="bot" style={{ gridColumn: '1 / 3' }} bodyStyle={{ display: 'flex', flexDirection: 'column' }}>
      <div className="ck-note">{pred?.caliberNote || '演示口径，非考核'}</div>
      <div className="ww-scroll"><DataTable rows={pred?.effluent || []} rowKey="code" columns={[
        { k: 'name', t: '指标' },
        { k: 'limit', t: '瞬时限值', r: x => <span className="num">{x.limit}</span> },
        { k: 'mae', t: '回测 MAE', r: x => <span className="num">{fmt(x.mae, 3)}</span> },
        { k: 'hitRate', t: '达标命中%', r: x => <span className="num">{fmt(x.hitRate, 1)}</span> },
        { k: 'leadHours', t: '提前量 h', r: x => <span className="num">{x.leadAt ? `${x.leadHours}（${x.leadAt}）` : x.leadHours}</span> },
      ]} /></div>
      <div className="ck-note">溢流风险 {pred?.overflowRisks?.length || 0} 处
        {(pred?.overflowRisks || []).slice(0, 3).map(o => ` · ${o.code} ${o.reason}`)}
        。设备剩余寿命仅供参考，取健康度最低的 {pred?.equipmentRul?.length || 0} 台，首台 {pred?.equipmentRul?.[0]?.name || '--'} 约 {fmt(pred?.equipmentRul?.[0]?.remainYears, 1)} 年。
      </div>
    </HudPanel>
    <HudPanel title="可问指标" icon="bot">
      <div className="ck-note">{ask?.note}</div>
      {p0.map(x => <div key={x.code} className="ck-f"><span>{x.name}</span><b>{x.askExample}</b></div>)}
      <button className="hud-btn sm" style={{ marginTop: 8 }} onClick={() => go('/ai/ask')}>去问数</button>
      <div className="ck-note">示例问题使用指标全名，才能被现有问数规则命中。</div>
    </HudPanel>
    </div>}
  </>
}
