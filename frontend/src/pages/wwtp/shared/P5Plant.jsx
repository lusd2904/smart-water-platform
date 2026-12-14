import React, { useState } from 'react'
import { HudDeepLink, HudKv, HudPanel, HudTag } from '../../../components/hud'
import { fmt } from '../../../components/ui'
import { Detail, Grid, Plot, Readout, useP5 } from './P5Kit'

// 未指定 pid 的污泥、设备页按全部可见厂站展示，单厂页面等待选择完成。
export function PlantDetail({ kind, pid, preset }) {
  const [label, View] = views[kind]
  return <Detail label={label} disabled={pid === null} width={1040}>
    <PlantData key={`${kind}/${pid}/${preset}`} {...{ View, kind, pid, preset }} />
  </Detail>
}
function PlantData({ View, kind, pid, preset }) {
  const refresh = ['safety', 'equipment'].includes(kind) ? 30000 : 0
  const state = useP5(`wwtp/${kind}`, pid, preset, refresh)
  return <Readout state={state} note={[pid && state.data?.rows[0]?.name, refresh && '每 30 秒刷新'].filter(Boolean).join(' · ')}>
    {rows => <View rows={rows} plant={rows[0]} />}
  </Readout>
}

function Equipment({ rows }) {
  const assets = rows.flatMap(r => (r.assets || []).map(a => ({ ...a, name: r.name }))).sort((a, b) => a.days - b.days)
  return <>
    <HudPanel title="高低压配电 · 进线与低压总母线" icon="zap">
      <Grid heads={['厂站', '高压 kV', '高压 A', '低压 V', '低压 A', '有功 kW', '功率因数']} rows={rows.map(r => [r.name, r.hv, r.highA, r.lv, r.lowA, r.kw, r.pf])} />
    </HudPanel>
    <HudPanel title="特种设备检定" icon="shield" ext={<HudTag c="amber">过期 {assets.filter(a => a.days < 0).length} · 30 天内 {assets.filter(a => a.days >= 0 && a.days <= 30).length}</HudTag>}>
      <Grid heads={['厂站', '设备', '检定到期日', '状态']} rows={assets.map(a => [a.name, a.asset, a.due,
        <HudTag c={a.days < 0 ? 'red' : a.days <= 30 ? 'amber' : 'green'}>{a.days < 0 ? `逾期 ${-a.days} 天` : `剩余 ${a.days} 天`}</HudTag>])} />
    </HudPanel>
  </>
}
function Sludge({ rows }) {
  const [id, setId] = useState(null)
  const plant = rows.find(p => p.plantId === id) || rows[0]
  return <>
    <HudPanel title="污泥产率与工控核对 · 选择厂站追踪联单" icon="box">
      <Grid heads={['厂站', '产泥 t', '工控 t', '差额 t', '含水率 %', 'kg干泥/m³', '闭环率 %']} rows={rows.map(p => [
        <button className="p5a-action" onClick={() => setId(p.plantId)}>{p.name}</button>, fmt(p.sludge, 2), fmt(p.scada, 2), fmt(p.delta, 2), p.moisture, fmt(p.yield, 3), fmt(p.closed)])} />
    </HudPanel>
    <HudPanel title={`${plant.name} · 电子联单转运追踪`} icon="clipboard" ext={`干泥 ${fmt(plant.dry, 2)} t`}>
      <Grid heads={['联单批次', '发运', '处置去向', '湿重 t', '轨迹']} rows={plant.trips.map(t => [t.code, t.time, t.destination, fmt(t.weight, 3), t.state])} />
      <div className="p5a-note">期间湿泥合并为三批模拟转运，签收批次 / 发运批次为闭环率；差额 = 产泥量 − 工控秤累计量。</div>
    </HudPanel>
    <HudPanel title="厌氧消化与吨水碳排 · 扣除光伏及沼气替代" icon="leaf">
      <Grid heads={['厂站', '消化工艺', '产气 m³', '发电 kWh', 'kgCO₂e/m³']} rows={rows.map(p => [p.name, p.digestion ? '厌氧消化' : '无厌氧消化', p.digestion ? fmt(p.gas) : '—', p.digestion ? fmt(p.gen) : '—', fmt(p.intensity, 3)])} />
    </HudPanel>
  </>
}
function Safety({ plant: p }) {
  const current = p.points.at(-1), tickets = p.tickets || []
  return <>
    <div className="p5a-line">厂界 H₂S <b>{current.h2s}</b> NH₃ <b>{current.nh3}</b> mg/m³　除臭风机 <HudTag c="green">{p.fan}</HudTag></div>
    <Plot title="厂界除臭监测 · 近 60 分钟 · mg/m³" line labels={p.points.map(x => x.time)} series={[['H₂S', p.points.map(x => x.h2s)], ['NH₃', p.points.map(x => x.nh3)]]} />
    <HudPanel title="有限空间作业票 · 人员定位与电子围栏" icon="shield" ext={<HudDeepLink inline to="/biz/safety/permits" params={{ plantId: p.plantId }}>去业务系统开票</HudDeepLink>}>
      <div className="p5a-line"><HudTag c="amber">60 天内证书临期 {p.expiring}</HudTag><HudTag c="red">越界告警 {tickets.filter(t => t.fence === '越界告警').length}</HudTag></div>
      <Grid heads={['作业票', '状态', '许可区域', '申请人 / 监护人', '人员位置', '围栏']} rows={tickets.map(t => [t.code, t.status, t.place, `${t.worker} / ${t.guardian}`, t.zone, <HudTag c={t.fence === '越界告警' ? 'red' : 'cyan'}>{t.fence}</HudTag>])} />
    </HudPanel>
    <HudPanel title="作业区域实时气体 · 模拟值不得作为准入依据" icon="wind">
      <Grid heads={['作业票', 'O₂ %', 'H₂S ppm', 'CH₄ %LEL', 'CO ppm']} rows={tickets.map(t => [t.code, t.o2, t.h2s, t.ch4, t.co])} />
    </HudPanel>
  </>
}
function Flow({ plant }) {
  const steps = ['进水提升', '格栅沉砂', plant.process, '深度处理', '消毒出水', '再生水回用']
  return <svg className="p5a-flow" viewBox="0 0 960 168" role="img" aria-label={steps.join(' → ') + '，污泥支线至脱水外运'}>
    <path d="M60 41H902 M393 67V126H561" stroke="#42c5cf" strokeWidth="2" strokeDasharray="6 4" fill="none" />
    {steps.map((s, i) => <g key={i} transform={`translate(${i * 163} 15)`}>
      <rect width="137" height="52" rx="8" fill={i === 5 ? '#13565a' : '#123355'} stroke="#35709a" />
      <text x="68" y="31" textAnchor="middle" fill="#d6f1ff" fontSize="15">{s}</text>
      {i < 5 && <path d="M146 20l9 6-9 6" fill="none" stroke="#45e7d5" strokeWidth="2" />}
    </g>)}
    <path d="M550 120l9 6-9 6" stroke="#45e7d5" strokeWidth="2" fill="none" />
    <text x="574" y="132" fill="#ffc572" fontSize="16">污泥浓缩 → 脱水 → 外运</text>
  </svg>
}
function Production({ plant: p }) {
  return <>
    <HudPanel title="2D 工艺流程 · 主线与排泥支线示意" icon="layers"><Flow plant={p} /></HudPanel>
    <HudPanel title="再生水回用 · 近 24 小时" icon="drop">
      <HudKv cols={3} items={[
        { k: '回用产量', v: p.reuse, unit: 'm³', n: 0 }, { k: '浊度', v: p.turbidity, unit: 'NTU' }, { k: '余氯', v: p.chlorine, unit: 'mg/L', n: 3 },
        { k: '工业用户', v: p.industrial, unit: 'm³', n: 0 }, { k: '景观补水', v: p.landscape, unit: 'm³', n: 0 }, { k: '市政冲洗', v: p.street, unit: 'm³', n: 0 },
      ]} />
      <div className="p5a-note">按进水量的 2.8% 估算回用产量，分用户模拟计量。</div>
    </HudPanel>
    <HudPanel title="粉末活性炭与加药诊断周报 · 滚动 7 天" icon="flask">
      <Grid heads={['粉末活性炭 kg', '粉末活性炭 g/m³', 'PAC 除磷剂 g/m³', '碳源 g/m³']} rows={[[p.powderKg, p.powder, p.pac, p.carbon]]} />
      <div className="p5a-note">{p.diagnosis || '无可用水量，暂不诊断'}。粉末活性炭与 PAC 除磷剂分开计量。</div>
    </HudPanel>
  </>
}
function Control({ plant }) {
  const [draft, setDraft] = useState(null)
  return <>
    <HudPanel title="消毒、内回流与进水泵组合 · 保护区间" icon="lock">
      <Grid heads={['控制回路', '单位', '保护下限', '建议值', '保护上限', '模拟采纳']} rows={plant.loops.map(l => [l.name, l.unit, l.lower, <b>{l.suggest}</b>, l.upper,
        <button className="p5a-action" onClick={() => setDraft(l)}>预览草稿</button>])} />
      <div className="p5a-note">两种消毒工艺为备选示例，须核对实际设备配置。所有数值只作演示，不能用于现场操作。</div>
    </HudPanel>
    {draft && <HudPanel title="控制日志草稿" icon="clipboard">
      <div className="p5a-line">{plant.name} · {draft.name} <b>{draft.suggest} {draft.unit}</b> <HudTag c="amber">{draft.persisted === false && '未保存'}</HudTag></div>
      <div className="p5a-note">{draft.note}</div>
      <HudDeepLink inline to="/biz/work/home" params={{ plantId: plant.plantId }}>去业务系统复核</HudDeepLink>
    </HudPanel>}
  </>
}
const views = {
  equipment: ['特种设备与配电', Equipment], sludge: ['联单追踪与沼气', Sludge], safety: ['厂界除臭与作业围栏', Safety],
  production: ['2D 流程 · 回用与周报', Production], control: ['消毒 · 回流 · 泵组', Control],
}
export function ShiftBrief({ pid }) {
  const { data, error } = useP5('wwtp/shift', pid, undefined, 30000)
  const r = data?.rows[0]
  return <div className="p5a-shift">{r ? <>
    交接班 {r.from}–{r.to} <span>本班异常 <b>{r.exceptions}</b></span><span>未关闭预警 <b>{r.open}</b></span>
    <span>控制采纳 <b>{r.adopted}</b></span><span>待办 <b>{r.pending}</b></span><small>{data.caliber}</small>
  </> : error || (data ? '暂无班次' : '读取交接班…')}</div>
}
