import React from 'react'
import { Chart } from '../../components/ui'
import { HudTag, HudKpi, HudBar, HudKv } from '../../components/hud'
import { t29supfSources, t29supfState, t29supfTime, t29supfReadingText, t29supfHasChartData, t29supfChartOption, t29supfLabels } from './t29supf'

export function T29supfMeta({ data, meta = data?.dataMeta }) {
  return <span className="t29supf-meta" role="status"><HudTag c={meta?.source === 'measured' ? 'cyan' : meta?.isDemo || meta?.source === 'seed' ? 'yellow' : 'gray'}>{t29supfSources[meta?.source] || '缺测'}</HudTag><span>采集 {t29supfTime(meta)} · {meta?.note || '无有效测点为缺测（未接入）；仅可信实测进入统计'}</span></span>
}
export function T29supfReading({ reading, digits = 2, unit = '' }) {
  return <span className="t29supf-reading" title={'q=' + (reading?.q ?? '--')}><b>{t29supfReadingText(reading, digits, unit)}</b><small>{t29supfSources[reading?.source] || '缺测'} · {t29supfState(reading)} · 采集 {t29supfTime(reading)}</small></span>
}
export function T29supfRowMeta({ row }) {
  const readings = Object.entries(row?.readings || {})
  return readings.length ? <span className="t29supf-reading">{readings.map(([key, reading]) => <small key={key}>{t29supfLabels[key] || key}：{t29supfSources[reading?.source] || '缺测'} / {t29supfState(reading)} · {t29supfTime(reading)}</small>)}</span> : <T29supfMeta meta={row} />
}
export function T29supfVerdict({ value, row, good = '合格', bad = '超标' }) {
  if (value == null || row?.isDemo || (row && row.source !== 'measured')) return <HudTag c="gray">{row?.source === 'seed' ? '演示/台账种子 · 不评定' : '缺测 · 未评定'}</HudTag>
  return <HudTag c={value === true ? 'green' : 'red'}>{value === true ? good : bad}</HudTag>
}
export function T29supfChart({ option, hasData, ...props }) {
  return (hasData ?? t29supfHasChartData(option)) ? <Chart {...props} option={t29supfChartOption(option)} /> : <div className="hud-empty" role="status">暂无带来源的历史</div>
}
export function T29supfKpi({ v, pct, sv, color, ringColor, glow, sub, ...props }) {
  const missing = (v == null || v === '--' || v === '') && !sv
  const items = sv?.map(item => item.v == null ? { ...item, v: '--', k: item.k + ' · 缺测（未接入）', color: '#7f9bb8' } : item)
  return <HudKpi {...props} kind={missing ? 'standard' : props.kind} v={missing ? '--' : v} pct={missing ? undefined : pct} sv={items} color={missing ? '#7f9bb8' : color} ringColor={missing ? '#7f9bb8' : ringColor} glow={missing ? undefined : glow} sub={[sub, missing ? '缺测 · 未接入' : null].filter(Boolean).join(' · ')} />
}
export function T29supfBar({ v, ...props }) {
  return v == null ? <div className="sup-mute">{props.name} · 缺测（未接入）</div> : <HudBar {...props} v={v} />
}
export function T29supfKv({ items, ...props }) {
  return <HudKv {...props} items={items.map(item => item.v == null ? { ...item, v: '缺测（未接入）', color: '#7f9bb8' } : item)} />
}
