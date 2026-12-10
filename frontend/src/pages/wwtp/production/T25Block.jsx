import React, { useEffect, useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { fmt, DataTable } from '../../../components/ui'
import { HudPanel, HudChart, HudKv, HudTag, HudKpis, HudKpi } from '../../../components/hud'
import { wapi } from '../shared/wapi'
import { Loading } from '../shared/hud'

// 生产运行扩展：W01 矩阵、W02/X34 模板、W07 水量、W11 电量、W06 排泥、X33 SVI、A02 预测、A03 问数目录。
export default function T25Block({ pid }) {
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
  const en = d?.energySplit
  const svi = d?.svi
  const sankey = useMemo(() => {
    if (!wb?.links) return null
    return {
      tooltip: { trigger: 'item' },
      series: [{ type: 'sankey', data: wb.nodes, links: wb.links, lineStyle: { color: 'gradient', opacity: 0.35 }, label: { color: '#dbeafe', fontSize: 11 } }],
    }
  }, [wb])
  const sviOpt = useMemo(() => {
    const s = svi?.series
    if (!s?.t?.length) return null
    return {
      grid: { left: 42, right: 16, top: 28, bottom: 22 }, tooltip: { trigger: 'axis' }, legend: { top: 0, textStyle: { fontSize: 11 } },
      xAxis: { type: 'category', data: s.t },
      yAxis: { type: 'value', name: 'mL/g' },
      series: [
        { name: 'SVI', type: 'line', smooth: true, symbol: 'none', data: s.svi, lineStyle: { color: '#38bdf8' } },
        { name: '阈值150', type: 'line', symbol: 'none', data: s.t.map(() => 150), lineStyle: { color: '#f87171', type: 'dashed' } },
      ],
    }
  }, [svi])
  const enOpt = useMemo(() => {
    if (!en?.items) return null
    return { tooltip: { trigger: 'item' }, series: [{ type: 'pie', radius: ['42%', '68%'], data: en.items.map(x => ({ name: x.name, value: x.kwh })) }] }
  }, [en])

  if (d === null) return <div style={{ gridColumn: '1 / -1' }}><Loading text="加载工艺态势…" /></div>
  if (!d) return null
  const p0 = (ask?.items || []).filter(x => x.p0).slice(0, 8)

  return <>
    <div className="ck-note" style={{ gridColumn: '1 / -1' }}>
      口径来源：测点矩阵与工艺模板为厂内 ext 种子（W01、W02、X34）；水量闭合差 = 进水 − 出水 − 回用 − 自用 − 污泥带走（W07）；
      峰谷电价{en?.tou?.note || ''}；SVI {svi?.caliberNote || ''}。驾驶舱只看态势，录入与审批在业务系统。
    </div>
    <HudKpis style={{ gridColumn: '1 / -1' }}>
      <HudKpi k="测点矩阵" icon="grid" v={d.matrix?.length} n={0} unit="点" sub="W01 全工艺在线测点" />
      <HudKpi k="水量闭合差" icon="drop" v={wb?.residualPct} n={2} unit="%" sub={`${fmt(wb?.residualM3, 0)} m³`} />
      <HudKpi k="鼓风电量占比" icon="zap" v={en?.blowerRatio} n={1} unit="%" sub={en?.blowerSource} />
      <HudKpi k="SVI" icon="flask" v={svi?.svi} n={1} unit="mL/g" glow={svi?.alarm ? 'warn' : null} sub="演示口径，非考核 · 阈值 150" />
    </HudKpis>
    <HudPanel title="全工艺测点矩阵" icon="grid" style={{ gridColumn: '1 / 3' }} bodyStyle={{ display: 'flex', flexDirection: 'column' }}>
      <div className="ww-scroll"><DataTable rows={d.matrix || []} rowKey="code" columns={[
        { k: 'stage', t: '工段', w: 72 },
        { k: 'name', t: '测点' },
        { k: 'value', t: '当前值', r: x => <span className="num">{fmt(x.value, 2)} {x.unit}</span> },
        { k: 'status', t: '状态', w: 64, r: x => <HudTag c={x.status === 'alarm' ? 'red' : x.status === 'warn' ? 'amber' : 'green'}>{x.status === 'normal' ? '正常' : x.status}</HudTag> },
        { k: 'source', t: '来源', w: 80 },
      ]} /></div>
    </HudPanel>
    <HudPanel title="工艺模板" icon="layers" ext={<select value={tpl} onChange={e => setTpl(e.target.value)} style={{ background: 'transparent', color: '#dbeafe', border: '1px solid rgba(148,195,240,.3)' }}>
      {(d.processPanel?.templates || []).map(t => <option key={t.key} value={t.key}>{t.name}</option>)}
    </select>}>
      <div className="ck-note">{active?.desc}</div>
      {(active?.sensors || []).map(s => <div key={s.code} className="ck-f"><span>{s.name}</span><b>{fmt(s.value, 2)} {s.unit}</b></div>)}
      <div className="ck-note">X34 已含氧化沟、气浮、转盘滤池。当前厂工艺高亮项：{d.processPanel?.activeTemplate || '--'}。</div>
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
      {sankey && <HudChart option={sankey} />}
      <div className="ck-note">{wb?.formula}</div>
    </HudPanel>
    <HudPanel title="分单元与峰谷电量" icon="zap">
      {enOpt && <HudChart option={enOpt} />}
      <div className="ck-note">谷段占比 {fmt(en?.tou?.valleyPct, 1)}% · 估算电费 {fmt(en?.tou?.estCost, 0)} 元。演示口径，非考核。</div>
    </HudPanel>
    <HudPanel title="SV30 / SVI 与排泥回路" icon="activity">
      {sviOpt ? <HudChart option={sviOpt} /> : <div className="hud-empty">暂无 MLSS 序列</div>}
      <div className="ck-note">排泥建议 {fmt(d.sludgeLoop?.suggestWaste, 0)} m³/d（当前 {fmt(d.sludgeLoop?.currentWaste, 0)}）。{d.sludgeLoop?.note}</div>
      {d.flow2d?.nodes?.length > 0 && <div className="ck-note">二维流程：{d.flow2d.nodes.map(n => n.name).join(' → ')}</div>}
    </HudPanel>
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
        。设备剩余寿命取健康度最低的 {pred?.equipmentRul?.length || 0} 台，首台 {pred?.equipmentRul?.[0]?.name || '--'} 约 {fmt(pred?.equipmentRul?.[0]?.remainYears, 1)} 年。
      </div>
    </HudPanel>
    <HudPanel title="可问指标" icon="bot">
      <div className="ck-note">{ask?.note}</div>
      {p0.map(x => <div key={x.code} className="ck-f"><span>{x.name}</span><b>{x.askExample}</b></div>)}
      <button className="hud-btn sm" style={{ marginTop: 8 }} onClick={() => go('/ai/ask')}>去问数</button>
      <div className="ck-note">示例问题使用指标全名，才能被现有问数规则命中。问数页本身不在本批改动范围。</div>
    </HudPanel>
  </>
}
