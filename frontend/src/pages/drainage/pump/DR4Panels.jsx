import React from 'react'
import { HudKv, HudTag } from '../../../components/hud'
import { energyGroups, measuredValid, metaText, metricNumber, metricText, overflowCounts, overflowState, timeText } from './dr4'
import './dr4.css'

export function OverflowSummary({ overview }) {
  const summary = overview?.overflows
  const counts = overflowCounts(summary)
  const state = overflowState(summary)
  const interception = summary?.interception
  const rate = metricNumber({ ...interception, rate: overview?.interceptionRatePct }, 'rate')
  return <div className="dr4-summary">
    <HudKv cols={3} items={[
      { k: summary?.valid === false ? '观测次数（待核实）' : '观测溢流次数', v: metricText(summary, 'totalCount', '次', 0) },
      { k: summary?.valid === false ? '观测历时（待核实）' : '观测溢流历时', v: metricText(summary, 'totalDurMin', 'min', 0) },
      { k: '有效溢流体积', v: measuredValid(summary) ? metricText(summary, 'totalVolM3', 'm³', 2) : '缺测' },
    ]} />
    <div className="dr4-meta">{metaText(summary)} · <HudTag c={state.color}>{state.label}</HudTag> · alarmGrade: {summary?.source === 'missing' ? '缺测' : summary?.alarmGrade || '未分级'}</div>
    <div className="dr4-note">有效事件 {counts.confirmed == null ? '缺测' : counts.confirmed + '/' + counts.samples + ' 有值'}；待核实 {counts.pending == null ? '缺测' : counts.pending + ' 次'}。valid=false 的次数只作待核实，不作为告警事实。</div>
    <div className="dr4-note">体积 {counts.volumes == null ? '缺测' : counts.volumes + '/' + counts.samples + ' 有值'}；{summary?.caliber || '连续实测观测口径未接入'}</div>
    <div className="dr4-interception">截流率 <b>{rate == null ? '缺测' : rate.toLocaleString('zh-CN', { maximumFractionDigits: 2 }) + '%'}</b> · 同一采样时刻口径
      <div className="dr4-meta">{metaText(interception)}</div>
      <div className="dr4-note">{interception?.caliber || '同期瞬时截流量/(截流量+溢流量)×100%，不能作为全日累计截流率'}</div>
    </div>
  </div>
}

export function OverflowEvents({ summary }) {
  const events = Array.isArray(summary?.items) ? summary.items : []
  return <div className="dr4-records">{events.length ? events.map((event, index) => {
    const state = overflowState(event)
    return <article className="dr4-record" key={event.id ?? index}>
      <div className="dr4-row"><strong>{event.wellName || event.code || '未命名截流井'}</strong><HudTag c={state.color}>{state.label}</HudTag></div>
      <div>{event.river || '河道未注明'} · 历时 {metricText(event, 'durationMin', 'min', 0)} · 体积 {metricText(event, 'volumeM3', 'm³', 2)}</div>
      <div className="dr4-meta">{metaText(event)} · valid={String(event.valid)} · alarmGrade: {event.source === 'missing' ? '缺测' : event.alarmGrade || '未分级'}</div>
      <div className="dr4-note">{event.reason || event.quality?.note || '原因未接入'}</div>
    </article>
  }) : <div className="hud-empty">{summary?.source === 'missing' || !summary ? '溢流数据缺测' : '暂无观测溢流事件'}</div>}</div>
}

export function EnergyMetrics({ energy }) {
  return <div className="dr4-summary">
    <HudKv cols={2} items={[
      { k: '扬程单耗', v: metricText(energy, 'headUnitKwh', 'kWh/(m³·m)', 6) },
      { k: '体积单耗', v: metricText(energy, 'unitKwhPerKm3', 'kWh/千m³', 2) },
      { k: '区间平均扬程', v: metricText(energy, 'headM', 'm', 2) },
      { k: '区间电量', v: metricText(energy, 'totalKwh', 'kWh', 2) },
      { k: '区间水量', v: metricText(energy, 'totalVolM3', 'm³', 2) },
      { k: '峰/平/谷占比', v: energy?.tariffSource === 'missing' ? '缺测（分时计量未接入）' : ['peakSharePct', 'flatSharePct', 'valleySharePct'].map(key => metricText(energy, key, '%')).join(' / ') },
    ]} />
    <div className="dr4-meta">{metaText(energy)} · {energy?.valid === true ? '有效计量区间' : '计量区间待核实'}</div>
    <div className="dr4-note">计量区间：{timeText(energy?.fromAt)} → {timeText(energy?.asOf)}</div>
    <div className="dr4-note">{energy?.advice || '完整同期电表、水表与扬程计量未接入'}</div>
  </div>
}

export function EnergyRank({ entries, stations, scada, coverage, onSelect }) {
  const groups = energyGroups(entries, stations?.list, scada, coverage)
  return <div className="dr4-records">
    <div className="dr4-note">沿用 energyRank 返回顺序（扬程单耗降序），仅有效非演示实测项参与排名；{groups.coverage ? `候选站 ${groups.coverageSummary?.candidateCount == null ? '缺测' : groups.coverageSummary.candidateCount}，入榜 ${groups.coverageSummary?.rankedCount == null ? '缺测' : groups.coverageSummary.rankedCount}，未入榜有效 ${groups.coverageSummary?.eligibleCount == null ? '缺测' : groups.coverageSummary.eligibleCount}，无效 ${groups.coverageSummary?.invalidCount == null ? '缺测' : groups.coverageSummary.invalidCount}，缺测 ${groups.coverageSummary?.missingCount == null ? '缺测' : groups.coverageSummary.missingCount}` : `接口返回项 ${Array.isArray(entries) ? groups.ranked.length + '/' + groups.returned + ' 有值' : '缺测'}`}。数值高低不作为告警或考核结论。</div>
    {groups.ranked.length ? groups.ranked.map((record, index) => <button type="button" className="dr4-record dr4-station" key={record.id} onClick={() => onSelect?.(record)}>
      <div className="dr4-row"><strong>{index + 1}. {record.name}</strong><HudTag c="cyan">实测</HudTag></div>
      <div>扬程单耗 {metricText(record, 'headUnitKwh', 'kWh/(m³·m)', 6)}</div>
      <div>体积单耗 {metricText(record, 'unitKwhPerKm3', 'kWh/千m³', 2)}</div>
      <div className="dr4-meta">{metaText(record)}</div>
    </button>) : <div className="hud-empty">{Array.isArray(entries) ? '暂无有效实测能耗排行' : '能耗排行缺测'}</div>}
    <strong>缺测站（不参与排名）</strong>
    {groups.missing.map(record => <button type="button" className="dr4-record dr4-station" key={record.id} onClick={() => onSelect?.(record)}>{record.name} · 扬程单耗 {metricText(record, 'headUnitKwh', 'kWh/(m³·m)', 6)} · 体积单耗 {metricText(record, 'unitKwhPerKm3', 'kWh/千m³', 2)}<div className="dr4-meta">{record.reason || '原因未接入'} · {metaText(record)}</div></button>)}
    {!groups.missing.length && <div className="dr4-note">当前返回数据没有明确的缺测站记录。</div>}
    {groups.reference.length > 0 && <><strong>未纳入排名的参考值</strong>{groups.reference.map(record => <button type="button" className="dr4-record dr4-station" key={record.id} onClick={() => onSelect?.(record)}>{record.name} · {metaText(record)}<div className="dr4-meta">{record.reason || '有效性待核实'}</div></button>)}</>}
    <strong>未提供能耗明细的站点</strong>
    <div className="dr4-note">{groups.coverage ? '后端已返回候选站覆盖与排除原因。' : (stations ? groups.unknown.length + ' 个候选站' : '缺测') + '。后端 energyRank 截取前12名，未提供排除原因；未入榜不能直接判定为缺测。可点选站点读取单站计量结果。'}</div>
    {groups.unknown.map(record => <button type="button" className="dr4-record dr4-station" key={record.id} onClick={() => onSelect?.(record)}>{record.name} · 能耗明细未接入排行<div className="dr4-meta">source / valid / asOf 尚未由排行接口返回；请点选后查单站数据。</div></button>)}
  </div>
}
