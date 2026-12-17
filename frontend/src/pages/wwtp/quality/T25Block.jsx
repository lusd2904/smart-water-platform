import React, { useEffect, useMemo, useState } from 'react'
import { fmt, DataTable } from '../../../components/ui'
import { HudPanel, HudChart, HudKv, HudTag } from '../../../components/hud'
import { wapi } from '../shared/wapi'
import { Loading } from '../shared/hud'

const num = v => v == null || v === '' || !Number.isFinite(Number(v)) ? null : Number(v)
// 限值余量 % = (日均限值 − 实测日均) / 日均限值；缺任一项返回 null（显示 --，不补零），负值表示已超限值
const marginOf = (avg, lim) => { const a = num(avg), l = num(lim); return a != null && l != null && l > 0 ? (l - a) / l * 100 : null }
const marginText = m => m == null ? '--' : m < 0 ? `超限 ${(-m).toFixed(1)}%` : `余 ${m.toFixed(1)}%`
const marginColor = m => m == null ? undefined : m < 0 ? 'var(--hud-danger)' : m < 20 ? 'var(--hud-warn)' : 'var(--hud-ok)'

// 水质合规扩展：W03 质控标记、W04 化验比对、W05 许可执行。
export default function T25Quality({ pid }) {
  const [d, setD] = useState(null)
  useEffect(() => {
    if (!pid) return
    setD(null)
    wapi.qualityDetail({ plantId: pid, days: 7, code: 'cod_out' }).then(setD).catch(() => setD(false))
  }, [pid])
  const q = d?.qSummary
  const opt = useMemo(() => {
    const s = d?.qSeries || []
    if (!s.length) return null
    const daily = Number(q?.dailyLimit)
    const instant = Number(q?.instantLimit)
    const marks = []
    const vals = s.map(p => num(p.value)).filter(v => v != null)
    const seriesMargin = vals.length ? marginOf(vals.reduce((a, b) => a + b, 0) / vals.length, daily) : null
    if (daily > 0) marks.push({ yAxis: daily, lineStyle: { color: '#fbbf24', type: 'dashed', width: 1.5 }, label: { color: '#fbbf24', position: 'insideStartTop', formatter: `日均限值 ${daily} · 近7日均值余量 ${seriesMargin == null ? '--' : seriesMargin.toFixed(1) + '%'}` } })
    if (instant > 0) marks.push({ yAxis: instant, lineStyle: { color: '#f87171', type: 'solid', width: 1.5 }, label: { color: '#fca5a5', position: 'insideEndTop', formatter: `瞬时限值 ${instant}` } })
    return {
      animation: false,
      grid: { left: 12, right: 18, top: 40, bottom: 10, containLabel: true },
      legend: { top: 0, left: 'center', textStyle: { color: '#9cc9f0', fontSize: 11 } },
      tooltip: { trigger: 'axis', confine: true },
      xAxis: { type: 'category', data: s.map(p => p.t), axisLabel: { color: '#7f9bb8', hideOverlap: true, margin: 8 } },
      yAxis: { type: 'value', name: 'mg/L', nameTextStyle: { color: '#7f9bb8', fontSize: 11 }, max: v => Math.ceil(Math.max(v.max || 0, daily > 0 ? daily * 1.15 : 0) * 1.05), axisLabel: { color: '#7f9bb8', margin: 8 } },
      series: [{ name: '在线值', type: 'line', smooth: true, symbol: 'none', data: s.map(p => p.value), lineStyle: { color: '#38bdf8', width: 2 }, itemStyle: { color: '#38bdf8' },
        ...(marks.length ? { markLine: { silent: true, symbol: 'none', data: marks } } : {}) }],
    }
  }, [d, q])
  if (d === null) return <div style={{ gridColumn: '1 / -1' }}><Loading text="加载质控与许可…" /></div>
  if (!d) return null
  return <div style={{ gridColumn: '1 / -1', display: 'grid', gridTemplateColumns: 'repeat(3,minmax(0,1fr))', gridTemplateRows: 'auto minmax(0,1fr) minmax(0,1fr)', gap: 12, height: '100%', minHeight: 0, overflow: 'hidden' }}>
    <div className="ck-note" style={{ gridColumn: '1 / -1' }}>{q?.basis}。日均限值 {q?.dailyLimit}，瞬时限值 {q?.instantLimit}（对标 苏州特别排放限值 / GB 18918 一级A，以许可证限值为准）。限值余量 =（日均限值 − 实测日均）/ 日均限值，负值为超限，缺值显示 --。质控标记来源 {q?.dataSource}；许可执行见下表，标「待许可证核对」的限值不能当正式考核。</div>
    <HudPanel title="HJ 356 质控标记" icon="activity" style={{ gridColumn: '1 / 3' }} bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
      <HudKv cols={4} items={[
        { k: '应测', v: q?.totalPoints, n: 0 },
        { k: '收到', v: q?.receivedPoints, n: 0 },
        { k: '缺测', v: q?.missingPoints, n: 0 },
        { k: '有效', v: q?.validPoints, n: 0 },
        { k: '有效率', v: q?.validRate, unit: '%', n: 1 },
        { k: '因子', v: d.code },
      ]} />
      {opt ? <HudChart option={opt} /> : <div className="hud-empty">近 7 日无在线点</div>}
      <div className="ck-note">非正常时段 {(d.qBands || []).length} 段。{(d.qBands || []).slice(0, 3).map(b => `${b.label} ${b.start}–${b.end}`).join('；')}</div>
    </HudPanel>
    <HudPanel title="在线与化验比对" icon="flask" bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
      <div className="ck-note">{d.labCompare?.pairs?.length ? `${d.labCompare?.basis}。比对合格率 ${fmt(d.labCompare?.passRate, 1)}%。数据来源：真实化验记录。` : '暂无真实 LIMS 化验与在线数据的同日对比，当前没有校验结论。'}{d.labCompare?.demoCount ? ` 已识别 ${d.labCompare.demoCount} 条演示化验样本，未参与判定。` : ''}</div>
      <div className="ww-scroll"><DataTable rows={(d.labCompare?.pairs || []).slice(0, 12)} rowKey={x => x.day + x.code} columns={[
        { k: 'day', t: '日期', w: 88 },
        { k: 'name', t: '指标' },
        { k: 'onlineVal', t: '在线', r: x => <span className="num">{fmt(x.onlineVal, 2)}</span> },
        { k: 'labVal', t: '化验', r: x => <span className="num">{fmt(x.labVal, 2)}</span> },
        { k: 'pass', t: '判定', w: 56, r: x => x.pass ? <HudTag c="green">通过</HudTag> : <HudTag c="red">超差</HudTag> },
      ]} /></div>
    </HudPanel>
    <HudPanel title="排污许可执行" icon="shield" style={{ gridColumn: '1 / -1' }} bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
      <div className="ck-note">{d.permitExec?.notice}</div>
      <div className="ww-scroll"><DataTable rows={d.permitExec?.list || []} rowKey="factor" columns={[
        { k: 'name', t: '因子' },
        { k: 'dailyLimit', t: '日均限值', r: x => <span className="num">{x.dailyLimit || '--'}</span> },
        { k: 'instantLimit', t: '瞬时限值', r: x => <span className="num">{x.instantLimit || '--'}</span> },
        { k: 'avgVal', t: '实测日均', r: x => <span className="num">{fmt(x.avgVal, 2)}</span> },
        { k: 'margin', t: '限值余量', r: x => { const m = marginOf(x.avgVal, x.dailyLimit); return <b className="num" style={{ color: marginColor(m) }}>{marginText(m)}</b> } },
        { k: 'selfMonitorRate', t: '监测完成率%', r: x => <span className="num">{fmt(x.selfMonitorRate, 1)}</span> },
        { k: 'measurementSource', t: '监测数据', r: x => <span>{x.measurementSource}</span> },
        { k: 'completionBasis', t: '完成率口径', r: x => <span>{x.completionBasis}{x.dataGap ? ' · 存在缺口' : ''}</span> },
        { k: 'overDaily', t: '日均超标天', r: x => <span className="num">{x.overDaily || 0}</span> },
        { k: 'instantOver', t: '瞬时超限次', r: x => <span className="num">{x.instantOver || 0}</span> },
        { k: 'source', t: '限值来源' },
      ]} /></div>
    </HudPanel>
  </div>
}
