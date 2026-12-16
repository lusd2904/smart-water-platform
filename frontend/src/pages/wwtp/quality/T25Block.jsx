import React, { useEffect, useMemo, useState } from 'react'
import { fmt, DataTable } from '../../../components/ui'
import { HudPanel, HudChart, HudKv, HudTag } from '../../../components/hud'
import { wapi } from '../shared/wapi'
import { Loading } from '../shared/hud'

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
    return {
      grid: { left: 42, right: 16, top: 28, bottom: 22 }, tooltip: { trigger: 'axis' },
      xAxis: { type: 'category', data: s.map(p => p.t) },
      yAxis: { type: 'value', name: 'mg/L' },
      series: [{ name: '在线值', type: 'line', smooth: true, symbol: 'none', data: s.map(p => p.value), lineStyle: { color: '#38bdf8' } }],
    }
  }, [d])
  if (d === null) return <div style={{ gridColumn: '1 / -1' }}><Loading text="加载质控与许可…" /></div>
  if (!d) return null
  return <div style={{ gridColumn: '1 / -1', display: 'grid', gridTemplateColumns: 'repeat(3,minmax(0,1fr))', gridTemplateRows: 'auto minmax(0,1fr) minmax(0,1fr)', gap: 12, height: '100%', minHeight: 0, overflow: 'hidden' }}>
    <div className="ck-note" style={{ gridColumn: '1 / -1' }}>{q?.basis}。日均限值 {q?.dailyLimit}，瞬时限值 {q?.instantLimit}。质控标记来源 {q?.dataSource}；许可执行见下表，标「待许可证核对」的限值不能当正式考核。</div>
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
