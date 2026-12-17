import React from 'react'
import { fmt } from '../../../components/ui'
import { HudKv, HudTag } from '../../../components/hud'
import { PUMP_KIND, PUMP_STATUS, pumpTag } from '../common'
import { SOURCE_LABELS, energyGroups, measuredValid, metaText, metricNumber, metricText, overflowCounts, overflowState, timeText } from './dr4'
import './dr4.css'

const NUM_STYLE = { fontVariantNumeric: 'tabular-nums' }
const ABNORMAL_STATUSES = new Set(['fault', 'stopped', 'offline', 'maintain'])

function finiteNum(value) {
  if (value == null || value === '') return null
  const n = Number(value)
  return Number.isFinite(n) ? n : null
}

function csvCell(value) {
  if (value == null || value === '') return '--'
  const text = String(value)
  return /[",\r\n]/.test(text) ? `"${text.replace(/"/g, '""')}"` : text
}

function csvNum(value, digits = 2) {
  return typeof value === 'number' && Number.isFinite(value) ? value.toFixed(digits) : '--'
}

export function resolvePumpLedgerRow(station, context = {}) {
  const { scada, levelPoint, units, storageItem, energyRecord, envAlarm } = context
  const fb = scada?.forebay
  const levelM = finiteNum(fb?.levelM)
    ?? (levelPoint?.online ? finiteNum(levelPoint?.last) : null)
    ?? finiteNum(storageItem?.levelM)
    ?? finiteNum(station?.level)
  const pointLimit = finiteNum(levelPoint?.limit)
  const alertM = finiteNum(fb?.alertM)
    ?? (pointLimit != null && pointLimit > 0 ? pointLimit : null)
    ?? finiteNum(station?.alertLevelM)
    ?? finiteNum(station?.alertLevel)
    ?? finiteNum(station?.warnLevel)
  const marginM = levelM != null && alertM != null ? alertM - levelM : null

  const scadaPumps = Array.isArray(scada?.pumps) && scada.pumps.length ? scada.pumps : null
  const unitList = scadaPumps || (Array.isArray(units) && units.length ? units : null)
  const runningPumps = unitList
    ? unitList.filter(p => p.status === 'running').length
    : finiteNum(station?.runningPumps)
  const totalPumps = unitList
    ? unitList.length
    : finiteNum(station?.pumpCount)
  const faultUnits = unitList ? unitList.filter(p => p.status === 'fault').length : null

  const energy = scada?.energy || energyRecord || null
  const headUnitKwh = metricNumber(energy, 'headUnitKwh')
  const unitKwhPerKm3 = metricNumber(energy, 'unitKwhPerKm3')
  const totalKwh = metricNumber(energy, 'totalKwh')
  const energySource = energy?.source && energy.source !== 'missing'
    ? (SOURCE_LABELS[energy.source] || energy.source) + (energy.isDemo === true ? '·演示' : '')
    : '缺测'

  const overAlert = marginM != null ? marginM <= 0 : (levelM != null && levelM >= 3.5)
  const storageFull = Boolean(storageItem && ((finiteNum(storageItem.fillRatePct) ?? -1) >= 75 || storageItem.state === 'full'))
  const hasEnvAlarm = Boolean(envAlarm || scada?.env?.floodAlarm || scada?.env?.smokeAlarm || scada?.env?.doorStatus === 'alarm')
  const statusAbnormal = ABNORMAL_STATUSES.has(station?.status)
  const unitFault = faultUnits != null && faultUnits > 0
  const abnormal = statusAbnormal || overAlert || storageFull || hasEnvAlarm || unitFault

  const reasons = []
  if (station?.status === 'fault') reasons.push('站点故障')
  else if (statusAbnormal) reasons.push(PUMP_STATUS[station?.status] || '异常停机')
  if (marginM != null && marginM <= 0) reasons.push('超警戒水位')
  else if (overAlert) reasons.push('高液位告警')
  if (unitFault) reasons.push(`${faultUnits}台泵故障`)
  if (storageFull) reasons.push('调蓄高蓄容')
  if (hasEnvAlarm) reasons.push('安防告警')

  return {
    id: station?.id,
    station,
    code: station?.code || '--',
    name: station?.name || '--',
    kind: station?.kind || '',
    kindLabel: PUMP_KIND[station?.kind] || station?.kind || '--',
    status: station?.status || '',
    statusLabel: PUMP_STATUS[station?.status] || station?.status || '--',
    capacity: finiteNum(station?.capacity),
    capacityUnit: station?.kind === 'storage' ? 'm³' : 'm³/h',
    levelM,
    alertM,
    marginM,
    runningPumps,
    totalPumps,
    pumpRatioText: runningPumps == null && totalPumps == null
      ? '--'
      : `${runningPumps == null ? '--' : Math.trunc(runningPumps)}/${totalPumps == null ? '--' : Math.trunc(totalPumps)}`,
    headUnitKwh,
    unitKwhPerKm3,
    totalKwh,
    energySource,
    overAlert,
    abnormal,
    alarmLabel: reasons.length ? reasons.join(' · ') : '正常',
  }
}

export function downloadPumpLedgerCsv(filename, ledgerRows) {
  const headers = [
    '泵站编号',
    '泵站名称',
    '站点类型',
    '运行状态',
    '异常/告警定位',
    '设计排涝能力/库容',
    '能力单位',
    '前池实时液位(m)',
    '预警水位(m)',
    '水位预警余量(m)',
    '开机台数/总台数',
    '扬程单耗(kWh/(m³·m))',
    '体积单耗(kWh/千m³)',
    '区间电耗(kWh)',
    '能耗口径',
  ]
  const body = (ledgerRows || []).map(row => [
    row.code,
    row.name,
    row.kindLabel,
    row.statusLabel,
    row.alarmLabel,
    csvNum(row.capacity, 0),
    row.capacityUnit,
    csvNum(row.levelM, 2),
    csvNum(row.alertM, 2),
    csvNum(row.marginM, 2),
    row.pumpRatioText,
    csvNum(row.headUnitKwh, 6),
    csvNum(row.unitKwhPerKm3, 2),
    csvNum(row.totalKwh, 2),
    row.energySource,
  ])
  const lines = [headers.map(csvCell).join(','), ...body.map(r => r.map(csvCell).join(','))]
  const blob = new Blob(['\uFEFF' + lines.join('\r\n')], { type: 'text/csv;charset=utf-8;' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  document.body.appendChild(link)
  link.click()
  link.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

export function PumpLedgerTable({ rows, selectedId, onSelect }) {
  if (!rows) return <div className="hud-alerts">{[0, 1, 2, 3].map(i => <div key={i} className="hud-skel" style={{ height: 34 }} />)}</div>
  if (!rows.length) return <div className="hud-empty">无符合条件的泵站</div>
  return (
    <table className="tb" style={{ fontSize: 11.5, tableLayout: 'fixed', ...NUM_STYLE }}>
      <thead>
        <tr>
          <th style={{ padding: '6px 5px', width: '42%' }}>泵站 / 能力</th>
          <th style={{ padding: '6px 5px', width: '24%', textAlign: 'right' }}>液位 / 余量</th>
          <th style={{ padding: '6px 5px', width: '17%', textAlign: 'right' }}>开机</th>
          <th style={{ padding: '6px 4px', width: '17%', textAlign: 'center' }}>状态</th>
        </tr>
      </thead>
      <tbody>
        {rows.map(row => {
          const isSel = selectedId != null && String(selectedId) === String(row.id)
          const marginColor = row.marginM == null
            ? 'var(--hud-t3)'
            : row.marginM <= 0
              ? 'var(--hud-danger)'
              : row.marginM <= 0.5
                ? 'var(--hud-warn)'
                : 'var(--hud-ok)'
          const marginText = row.marginM == null
            ? '余量 --'
            : row.marginM < 0
              ? `超 ${fmt(-row.marginM, 2)}m`
              : `余 +${fmt(row.marginM, 2)}m`
          return (
            <tr
              key={row.id}
              className={isSel ? 'sel' : ''}
              onClick={() => onSelect?.(row)}
              style={{
                cursor: 'pointer',
                background: row.abnormal && !isSel ? 'rgba(248, 113, 113, .06)' : undefined,
              }}
              title={`${row.code} · ${row.name} · ${row.alarmLabel}`}
            >
              <td style={{ padding: '5px 5px', whiteSpace: 'normal' }}>
                <div style={{ fontWeight: 600, color: isSel ? '#7dd3fc' : '#e2e8f0', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>
                  {row.name}
                </div>
                <div style={{ fontSize: 10, color: 'var(--hud-t3)', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis', ...NUM_STYLE }}>
                  {row.code} · {row.capacity == null ? '--' : `${fmt(row.capacity, 0)}${row.capacityUnit}`}
                </div>
              </td>
              <td style={{ padding: '5px 5px', textAlign: 'right', ...NUM_STYLE }}>
                <div style={{ color: row.overAlert ? 'var(--hud-danger)' : '#e2e8f0', fontWeight: 600 }}>
                  {row.levelM == null ? '--' : `${fmt(row.levelM, 2)}m`}
                </div>
                <div style={{ fontSize: 10, color: marginColor, ...NUM_STYLE }}>
                  {marginText}
                </div>
              </td>
              <td style={{ padding: '5px 5px', textAlign: 'right', ...NUM_STYLE }}>
                <span style={{ color: '#e2e8f0', fontWeight: 600 }}>{row.pumpRatioText}</span>
                {row.totalPumps != null && <span style={{ fontSize: 10, color: 'var(--hud-t3)' }}> 台</span>}
              </td>
              <td style={{ padding: '5px 4px', textAlign: 'center' }}>
                <div style={{ display: 'inline-flex', flexDirection: 'column', alignItems: 'center', gap: 2 }}>
                  {pumpTag(row.status)}
                  {row.abnormal && row.status !== 'fault' && (
                    <span style={{ fontSize: 9.5, lineHeight: 1.1, color: 'var(--hud-danger)' }}>告警</span>
                  )}
                </div>
              </td>
            </tr>
          )
        })}
      </tbody>
    </table>
  )
}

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
    <div className="dr4-meta" style={NUM_STYLE}>{metaText(summary)} · <HudTag c={state.color}>{state.label}</HudTag> · alarmGrade: {summary?.source === 'missing' ? '缺测' : summary?.alarmGrade || '未分级'}</div>
    <div className="dr4-note" style={NUM_STYLE}>有效事件 {counts.confirmed == null ? '缺测' : counts.confirmed + '/' + counts.samples + ' 有值'}；待核实 {counts.pending == null ? '缺测' : counts.pending + ' 次'}。valid=false 的次数只作待核实，不作为告警事实。</div>
    <div className="dr4-note" style={NUM_STYLE}>体积 {counts.volumes == null ? '缺测' : counts.volumes + '/' + counts.samples + ' 有值'}；{summary?.caliber || '连续实测观测口径未接入'}</div>
    <div className="dr4-interception" style={NUM_STYLE}>截流率 <b>{rate == null ? '缺测' : rate.toLocaleString('zh-CN', { maximumFractionDigits: 2 }) + '%'}</b> · 同一采样时刻口径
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
      <div style={NUM_STYLE}>{event.river || '河道未注明'} · 历时 {metricText(event, 'durationMin', 'min', 0)} · 体积 {metricText(event, 'volumeM3', 'm³', 2)}</div>
      <div className="dr4-meta" style={NUM_STYLE}>{metaText(event)} · valid={String(event.valid)} · alarmGrade: {event.source === 'missing' ? '缺测' : event.alarmGrade || '未分级'}</div>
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
    <div className="dr4-meta" style={NUM_STYLE}>{metaText(energy)} · {energy?.valid === true ? '有效计量区间' : '计量区间待核实'}</div>
    <div className="dr4-note" style={NUM_STYLE}>计量区间：{timeText(energy?.fromAt)} → {timeText(energy?.asOf)}</div>
    <div className="dr4-note">{energy?.advice || '完整同期电表、水表与扬程计量未接入'}</div>
  </div>
}

export function EnergyRank({ entries, stations, scada, coverage, onSelect }) {
  const groups = energyGroups(entries, stations?.list, scada, coverage)
  return <div className="dr4-records">
    <div className="dr4-note" style={NUM_STYLE}>沿用 energyRank 返回顺序（扬程单耗降序），仅有效非演示实测项参与排名；{groups.coverage ? `候选站 ${groups.coverageSummary?.candidateCount == null ? '缺测' : groups.coverageSummary.candidateCount}，入榜 ${groups.coverageSummary?.rankedCount == null ? '缺测' : groups.coverageSummary.rankedCount}，未入榜有效 ${groups.coverageSummary?.eligibleCount == null ? '缺测' : groups.coverageSummary.eligibleCount}，无效 ${groups.coverageSummary?.invalidCount == null ? '缺测' : groups.coverageSummary.invalidCount}，缺测 ${groups.coverageSummary?.missingCount == null ? '缺测' : groups.coverageSummary.missingCount}` : `接口返回项 ${Array.isArray(entries) ? groups.ranked.length + '/' + groups.returned + ' 有值' : '缺测'}`}。数值高低不作为告警或考核结论。</div>
    {groups.ranked.length ? groups.ranked.map((record, index) => <button type="button" className="dr4-record dr4-station" key={record.id} onClick={() => onSelect?.(record)}>
      <div className="dr4-row"><strong>{index + 1}. {record.name}</strong><HudTag c="cyan">实测</HudTag></div>
      <div style={NUM_STYLE}>扬程单耗 {metricText(record, 'headUnitKwh', 'kWh/(m³·m)', 6)}</div>
      <div style={NUM_STYLE}>体积单耗 {metricText(record, 'unitKwhPerKm3', 'kWh/千m³', 2)}</div>
      <div className="dr4-meta" style={NUM_STYLE}>{metaText(record)}</div>
    </button>) : <div className="hud-empty">{Array.isArray(entries) ? '暂无有效实测能耗排行' : '能耗排行缺测'}</div>}
    <strong>缺测站（不参与排名）</strong>
    {groups.missing.map(record => <button type="button" className="dr4-record dr4-station" key={record.id} onClick={() => onSelect?.(record)}>{record.name} · 扬程单耗 <span style={NUM_STYLE}>{metricText(record, 'headUnitKwh', 'kWh/(m³·m)', 6)}</span> · 体积单耗 <span style={NUM_STYLE}>{metricText(record, 'unitKwhPerKm3', 'kWh/千m³', 2)}</span><div className="dr4-meta">{record.reason || '原因未接入'} · {metaText(record)}</div></button>)}
    {!groups.missing.length && <div className="dr4-note">当前返回数据没有明确的缺测站记录。</div>}
    {groups.reference.length > 0 && <><strong>未纳入排名的参考值</strong>{groups.reference.map(record => <button type="button" className="dr4-record dr4-station" key={record.id} onClick={() => onSelect?.(record)}>{record.name} · {metaText(record)}<div className="dr4-meta">{record.reason || '有效性待核实'}</div></button>)}</>}
    <strong>未提供能耗明细的站点</strong>
    <div className="dr4-note">{groups.coverage ? '后端已返回候选站覆盖与排除原因。' : (stations ? groups.unknown.length + ' 个候选站' : '缺测') + '。后端 energyRank 截取前12名，未提供排除原因；未入榜不能直接判定为缺测。可点选站点读取单站计量结果。'}</div>
    {groups.unknown.map(record => <button type="button" className="dr4-record dr4-station" key={record.id} onClick={() => onSelect?.(record)}>{record.name} · 能耗明细未接入排行<div className="dr4-meta">source / valid / asOf 尚未由排行接口返回；请点选后查单站数据。</div></button>)}
  </div>
}
