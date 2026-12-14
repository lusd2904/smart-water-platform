import React, { useState } from 'react'
import { useApi } from '../../api'
import { fmt } from '../../components/ui'
import { HudKv, HudPanel, HudSeg, HudTag } from '../../components/hud'
import { Detail, Grid, Plot, Readout, useP5 } from '../wwtp/shared/P5Kit'
import { byPlantMap, COST_ITEMS, fullCost, RANGES } from './common'
import { ck } from './api'

const sum = (rows, key, scale = 1) => {
  const values = rows.map(r => r[key]).filter(Number.isFinite)
  return values.length ? values.reduce((a, b) => a + b, 0) / scale : null
}
const tabs = [{ k: 'usage', t: '分项电药' }, { k: 'cost', t: '全成本与按效结算' }, { k: 'carbon', t: '减污降碳' }]

export function Insights({ preset, carbon = false }) {
  return <Detail label={carbon ? '减污降碳' : '分项电药与全成本'} title={`厂站经营对标 · ${RANGES.find(x => x.v === preset)?.n}`} width={1080}>
    <Portfolio preset={preset} initial={carbon ? 'carbon' : 'usage'} />
  </Detail>
}
function Portfolio({ preset, initial }) {
  const [tab, setTab] = useState(initial)
  const state = useP5('cockpit/resources', undefined, preset)
  return <>
    <div><HudSeg items={tabs} value={tab} onChange={setTab} /></div>
    <Readout state={state}>{rows => tab === 'carbon' ? <Carbon rows={rows} /> : tab === 'cost' ? <Cost rows={rows} preset={preset} /> : <Usage rows={rows} />}</Readout>
  </>
}
function Usage({ rows }) {
  const labels = rows.map(r => r.name)
  const series = (key, names) => names.map((n, i) => [n, rows.map(r => r[key]?.[i] ?? null)])
  const exceptions = rows.filter(r => r.exception)
  return <>
    <div className="p5a-line">异常厂 {exceptions.length} 座 {exceptions.map(r => <HudTag key={r.plantId} c="amber">{r.name} · {r.exception}</HudTag>)}</div>
    <Plot title="单元用电 · kWh" labels={labels} series={series('electric', ['鼓风', '提升', '脱水', '加药', '其他'])} />
    <Plot title="吨水药耗 · g/m³" labels={labels} series={series('drugs', ['PAC', '碳源', 'PAM', '次氯酸钠'])} />
    <div className="p5a-note">分项电表缺失时按总表分摊，PAM、次氯酸钠缺失时按工况估算。异常筛选：分表合计超总表、吨水用电 &gt; 0.33 kWh/m³ 或四项药耗合计 &gt; 43 g/m³。<br />估算补项：{rows.filter(r => r.estimatedPower || r.estimatedDrugs).map(r => r.name).join('、') || '无'}。</div>
  </>
}
export function useSettlement(preset, enabled = true) {
  const { data, error } = useP5('cockpit/settlement', enabled ? undefined : null, preset)
  const plants = data?.rows || []
  const billable = plants.filter(r => r.diff != null)
  const amount = key => billable.length ? sum(billable, key, 10000) : null
  return {
    plants, error, ready: !!data,
    base: amount('baseRevenue'), effect: amount('effectRevenue'), diff: amount('diff'),
    over: sum(plants, 'overDays'),
    formula: `差额 = 按效金额 − 处理量 × 1.20 元/m³；按四项有效日达标比例折算水量。可测算 ${billable.length}/${plants.length} 厂，缺项不计。演示口径，非考核。`,
  }
}
function Cost({ rows, preset }) {
  const { data, error } = useApi(() => ck.cost(preset), [preset])
  const settlement = useSettlement(preset)
  if (!data) return <div className="p5a-note">{error || '正在读取维保与合同…'}</div>
  const maintenance = byPlantMap(data.byPlant)
  const costs = rows.map(r => ({ name: r.name, ...fullCost(r, maintenance[r.plantId]) }))
  return <>
    <HudPanel title="吨水全成本 · 元/m³" icon="money">
      <Grid heads={['厂站', '电费', '药剂', '污泥', '人工', '维修', '合计']} rows={costs.map(c => [c.name,
        ...COST_ITEMS.map(({ k }) => c.inflow ? fmt(c[k] / c.inflow, 3) : '—'), <b>{fmt(c.ton, 3)}</b>])} />
      <div className="p5a-note">沿用经营口径：药费计 PAC 与碳源；人工取巡检、保养费用，维修含大修。无处理水量不折算。</div>
    </HudPanel>
    <HudPanel title="按效结算差额 · 元" icon="report">
      <Grid heads={['厂站', '计费模式', '基准水费', '按效金额', '差额', '绩效系数', '超标天数']} rows={settlement.plants.map(s => [s.plantName, s.mode || '未配置', fmt(s.baseRevenue, 1), fmt(s.effectRevenue, 1),
        <span className={s.diff < 0 ? 'p5a-alert' : undefined}>{fmt(s.diff, 1)}</span>, s.assessFactor, s.overDays])} />
      <div className="p5a-note">{settlement.error || (settlement.ready ? settlement.formula : '正在核算…')}</div>
    </HudPanel>
  </>
}
function Carbon({ rows }) {
  const sorted = [...rows].sort((a, b) => (b.intensity ?? -1) - (a.intensity ?? -1))
  return <>
    <HudPanel title="集团碳与绿电" icon="leaf"><HudKv cols={4} items={[
      { k: '电耗间接碳排', v: sum(rows, 'grossKg', 1000), n: 2, unit: 'tCO₂e' },
      { k: '沼气发电替代', v: sum(rows, 'gen'), n: 0, unit: 'kWh' },
      { k: '光伏发电', v: sum(rows, 'pv_gen'), n: 0, unit: 'kWh' },
      { k: '抵扣后碳排', v: sum(rows, 'netKg', 1000), n: 2, unit: 'tCO₂e' },
    ]} /></HudPanel>
    <Plot title="吨水碳排放排行 · kgCO₂e/m³" labels={sorted.map(r => r.name)} series={[[ '抵扣后吨水碳排', sorted.map(r => r.intensity ?? null) ]]} />
    <Grid heads={['厂站', '间接排放 kg', '光伏 kWh', '沼气替代 kg', '净排放 kg', '吨水 kg/m³']} rows={sorted.map(r => [r.name, fmt(r.grossKg, 1), fmt(r.pv_gen, 1), fmt(r.avoidedKg, 1), fmt(r.netKg, 1), fmt(r.intensity, 3)])} />
    <div className="p5a-note">用电按 0.5703 kgCO₂e/kWh 折算，假定光伏与沼气发电全部自用，单厂抵扣不超过用电量。缺失光伏不计抵扣，未计过程排放。</div>
  </>
}
export function CarbonBrief() {
  const { data, error } = useP5('cockpit/resources', undefined, 'yesterday')
  const rows = data?.rows
  return <div className="p5a-brief">{rows?.length ? <>
    昨日间接碳排 <b>{fmt(sum(rows, 'grossKg', 1000), 1)}</b> tCO₂e<br />
    光伏 / 沼气 <b>{fmt(sum(rows, 'pv_gen', 1000), 1)} / {fmt(sum(rows, 'gen', 1000), 1)}</b> MWh<br />{data.caliber}
  </> : error || (rows ? '暂无碳排数据' : '碳排读取中…')}</div>
}

export function ProjectDelivery({ list }) {
  return <Detail label="里程碑与数字化移交" disabled={!list.length} width={1060}><Delivery list={list} /></Detail>
}
function Delivery({ list }) {
  const [selected, select] = useState(null)
  const state = useP5('cockpit/projects')
  const ids = new Set(list.map(p => p.id))
  return <Readout state={state} note="按计划工期和实际进度推演，点击项目名查看节点。">{all => {
    const rows = all.filter(r => ids.has(r.id)), cur = rows.find(r => r.id === selected) || rows[0]
    return <>
      {cur && <HudPanel title={`${cur.name} · 节点计划`} icon="flag">
        <Grid heads={cur.milestones.map(m => m.label)} rows={[cur.milestones.map(m => m.due), cur.milestones.map(m => <HudTag c={m.status === '滞后' ? 'amber' : 'cyan'}>{m.status}</HudTag>)]} />
      </HudPanel>}
      <Grid heads={['项目', '里程碑完成率', '滞后天数', '图纸', '点表', '三维模型', '设备台账']} rows={rows.map(r => [
        <button className="p5a-action" style={{ whiteSpace: 'normal' }} onClick={() => select(r.id)}>{r.name}</button>, `${r.rate}%`, <span className={r.lag ? 'p5a-alert' : undefined}>{r.lag}</span>, ...r.files,
      ])} />
      <div className="p5a-note">完成率按五个里程碑等权计；滞后天数按最早未完成的到期节点计算，竣工后按实际与计划完工日比较。</div>
    </>
  }}</Readout>
}
