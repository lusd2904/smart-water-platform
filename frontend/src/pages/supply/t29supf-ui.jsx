import React from 'react'
import { Chart } from '../../components/ui'
import { HudTag, HudKpi, HudBar, HudKv, CaliberPopover, CompactEmpty } from '../../components/hud'
import { t29supfSources, t29supfState, t29supfTime, t29supfReadingText, t29supfHasChartData, t29supfChartOption, t29supfLabels } from './t29supf'

const T29SUPF_LABELS = {
  ...t29supfLabels,
  kwh: '吨水电耗',
  pacDoseMgL: 'PAC加矾单耗',
  nacloDoseMgL: '次氯酸钠单耗',
  filterRunHours: '滤池运行周期',
}

export function T29supfMeta({ data, meta = data?.dataMeta, label, title = '数据来源与口径说明', align = 'left', direction = 'down', inline = false }) {
  const srcKey = meta?.source || 'missing'
  const srcText = t29supfSources[srcKey] || '缺测'
  const collectedAt = t29supfTime(meta)
  const noteText = meta?.note || '无有效测点为缺测（未接入）；仅可信实测进入统计'
  const isSeed = meta?.isDemo || srcKey === 'seed'
  const tone = srcKey === 'measured' ? 'info' : isSeed ? 'warn' : 'muted'

  if (inline) {
    return (
      <div className="t29supf-meta-item" role="status">
        <div className="t29supf-meta-item-hd">
          <span className="t29supf-meta-name">{label || '数据源'}</span>
          <HudTag c={srcKey === 'measured' ? 'cyan' : isSeed ? 'yellow' : 'gray'}>{srcText}</HudTag>
          <span className="t29supf-meta-time">采集 {collectedAt}</span>
        </div>
        <div className="t29supf-meta-item-note">{noteText}</div>
      </div>
    )
  }

  const pillLabel = label || (srcKey === 'measured' ? '数据口径 · 实测' : isSeed ? '数据口径 · 演示种子' : '数据口径')
  const badge = label ? srcText : (srcKey === 'measured' || isSeed ? undefined : srcText)

  return (
    <span className="t29supf-meta" role="status">
      <CaliberPopover label={pillLabel} badge={badge} tone={tone} align={align} direction={direction} title={title}>
        <div className="t29supf-pop-row"><span>数据来源</span><b>{srcText}</b></div>
        <div className="t29supf-pop-row"><span>采集时间</span><b>{collectedAt}</b></div>
        <div className="t29supf-pop-note">{noteText}</div>
      </CaliberPopover>
    </span>
  )
}

export function T29supfReading({ reading, digits = 2, unit = '', compact = false }) {
  const text = t29supfReadingText(reading, digits, unit)
  const src = t29supfSources[reading?.source] || '缺测'
  const state = t29supfState(reading)
  const ts = t29supfTime(reading)
  if (compact) {
    return <span className="t29supf-reading is-compact" title={`${src} · ${state} · 采集 ${ts} · q=${reading?.q ?? '--'}`}><b>{text === '缺测（未接入）' ? '--' : text}</b></span>
  }
  return <span className="t29supf-reading" title={'q=' + (reading?.q ?? '--')}><b>{text}</b><small>{src} · {state} · 采集 {ts}</small></span>
}

export function T29supfRowMeta({ row, label, align = 'left', direction = 'down' }) {
  const readings = Object.entries(row?.readings || {})
  if (!readings.length) return <T29supfMeta meta={row} label={label} align={align} direction={direction} />
  const measuredCount = readings.filter(([, reading]) => reading?.source === 'measured' && reading?.q === 0 && reading?.value != null).length
  const badge = measuredCount === 0 ? '待接入' : measuredCount === readings.length ? '全部实测' : `${measuredCount}/${readings.length}实测`
  const tone = measuredCount === 0 ? 'muted' : 'info'
  const pillLabel = label || `过程测点(${readings.length})`

  return (
    <span className="t29supf-row-meta" role="status">
      <CaliberPopover label={pillLabel} badge={badge} tone={tone} align={align} direction={direction} width={360} title="测点状态与采集明细">
        <div className="t29supf-pop-list">
          {readings.map(([key, reading]) => {
            const name = T29SUPF_LABELS[key] || key
            const src = t29supfSources[reading?.source] || '缺测'
            const state = t29supfState(reading)
            const ok = reading?.source === 'measured' && reading?.q === 0 && reading?.value != null
            return (
              <div key={key} className="t29supf-pop-item">
                <span className="t29supf-pop-k">{name}</span>
                <span className={'t29supf-pop-v' + (ok ? ' is-ok' : '')}>{src} / {state}</span>
                <span className="t29supf-pop-t">{t29supfTime(reading)}</span>
              </div>
            )
          })}
        </div>
      </CaliberPopover>
    </span>
  )
}

export function T29supfVerdict({ value, row, good = '合格', bad = '超标' }) {
  if (value == null || row?.isDemo || (row && row.source !== 'measured')) {
    return <HudTag c="gray">{row?.source === 'seed' ? '演示种子 · 不评定' : '待监测'}</HudTag>
  }
  return <HudTag c={value === true ? 'green' : 'red'}>{value === true ? good : bad}</HudTag>
}

export function T29supfChart({ option, hasData, emptyHint = '接入有效物联历史序列后自动绘图，缺测点不跨点连线', ...props }) {
  return (hasData ?? t29supfHasChartData(option))
    ? <Chart {...props} option={t29supfChartOption(option)} />
    : <div className="t29supf-empty-wrap" role="status"><CompactEmpty title="暂无带来源的历史" hint={emptyHint} /></div>
}

export function T29supfKpi({ v, pct, sv, color, ringColor, glow, sub, ...props }) {
  const missing = (v == null || v === '--' || v === '') && !sv
  const items = sv?.map(item => item.v == null ? { ...item, v: '--', k: item.k + ' · 未接入', color: '#7f9bb8' } : item)
  const subText = sub || (missing ? '未接入实测 · 待绑定SCADA' : undefined)
  return <HudKpi {...props} kind={missing ? 'standard' : props.kind} v={missing ? '--' : v} pct={missing ? undefined : pct} sv={items} color={missing ? '#7f9bb8' : color} ringColor={missing ? '#7f9bb8' : ringColor} glow={missing ? undefined : glow} sub={subText} />
}

export function T29supfBar({ v, ...props }) {
  return v == null ? <div className="sup-mute">{props.name ? `${props.name} · ` : ''}待接入实测</div> : <HudBar {...props} v={v} />
}

export function T29supfKv({ items, ...props }) {
  return <HudKv {...props} items={items.map(item => item.v == null ? { ...item, v: '待接入', color: '#7f9bb8' } : item)} />
}
