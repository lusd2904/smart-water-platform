import React, { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { http } from '../../api'
import { HudPanel, HudChart, HudDeepLink } from '../../components/hud'
import { addPointLayer, setData, fc, pointFeature, EMPTY_FC } from '../../components/map3d/layers'
import './p5b.css'

const CALIBER = '演示口径，非考核'
const ISO_Z = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?Z$/
const fmtIso = s => {
  const d = new Date(s)
  if (Number.isNaN(d.getTime())) return s
  const p = n => String(n).padStart(2, '0')
  const c = new Date(d.getTime() + 8 * 3600 * 1000)
  return `${p(c.getUTCMonth() + 1)}-${p(c.getUTCDate())} ${p(c.getUTCHours())}:${p(c.getUTCMinutes())}`
}
const text = value => {
  if (value == null) return '—'
  if (typeof value === 'boolean') return value ? '是' : '否'
  const s = String(value)
  return ISO_Z.test(s) ? fmtIso(s) : s
}
const provenanceName = source => ({ measured: '实测', business: '业务记录', estimated: '估算', simulated: '演示数据' }[source] || '来源未分类')
const provenanceTitle = meta => [meta?.source, meta?.quality, meta?.observedAt && '数据时间 ' + fmtIso(meta.observedAt), meta?.reference].filter(Boolean).join(' · ')
function Provenance({ meta }) {
  if (!meta) return null
  return <span title={provenanceTitle(meta)} aria-label={provenanceTitle(meta)} style={{ display: 'block', marginTop: 3, color: meta.source === 'business' || meta.source === 'measured' ? '#86efac' : '#ffd789', fontSize: 10, lineHeight: 1.35 }}>
    {provenanceName(meta.source)} · {meta.observedAt ? fmtIso(meta.observedAt) : '时间未记录'}
  </span>
}

function reservoirMetrics(data) {
  const rows = data?.groups?.find(group => group.key === 'archive')?.items || []
  const valueFor = (pattern, fallback) => {
    const item = (data?.kpis || []).find(k => pattern.test(String(k.label || k.name || '')))
    return item?.value ?? item?.count ?? fallback
  }
  const countField = fields => {
    const field = fields.find(key => rows.some(row => row[key] != null))
    return field ? rows.reduce((sum, row) => sum + (Number(row[field]) || 0), 0) : null
  }
  const options = data?.options || []
  return [
    { label: '建档数', value: valueFor(/建档|档案总|水库总数/, options.length), unit: '座', to: '/biz/equip/ledger' },
    { label: '待巡查数', value: valueFor(/待巡查|待巡检|巡查待复核/, rows.filter(row => row.inspection === '巡查待复核' || row.inspection === '待巡查').length), unit: '座', to: '/biz/equip/inspect?tab=records' },
    { label: '逾期巡查数', value: valueFor(/逾期.*巡查|逾期.*巡检|巡查.*逾期|巡检.*逾期/, countField(['overduePatrols', 'overdueCount', 'overdue'])), unit: '座', to: '/biz/equip/inspect?tab=records&status=missed' },
    { label: '隐患数', value: valueFor(/隐患|险情/, countField(['hazards', 'hazardCount', 'issues', 'riskCount']) ?? rows.filter(row => row.inspection === '隐患跟踪中').length), unit: '项', to: '/biz/safety/hazards?src=plant' },
  ]
}

// Clear the previous scope/result before a new request; stale responses never replace current data.
function useP5Data(domain, topic, period, objectId) {
  const [version, setVersion] = useState(0)
  const [state, setState] = useState({ loading: true, data: null, error: '' })
  useEffect(() => {
    const controller = new AbortController()
    setState({ loading: true, data: null, error: '' })
    http.get('/p5/' + domain + '/' + topic, { params: { period, objectId: objectId || undefined }, signal: controller.signal })
      .then(data => { if (!controller.signal.aborted) setState({ loading: false, data, error: '' }) })
      .catch(error => { if (!controller.signal.aborted) setState({ loading: false, data: null, error: error.message }) })
    return () => controller.abort()
  }, [domain, topic, period, objectId, version])
  return { ...state, retry: () => setVersion(n => n + 1) }
}

// Geographic heat bubbles use real longitude/latitude from the scoped demo catalog.
function P5Heat({ rows, quality, lowOn }) {
  if (!rows.length) return null
  const lngs = rows.map(r => r.lng), lats = rows.map(r => r.lat)
  const west = Math.min(...lngs) - .015, east = Math.max(...lngs) + .015
  const south = Math.min(...lats) - .015, north = Math.max(...lats) + .015
  const max = Math.max(1, ...rows.map(r => quality ? r.per10k : r.issues))
  return <div className="p5b-heat">
    <svg viewBox="0 0 760 220" role="img" aria-label={quality ? '投诉热力与低余氯区地理对照' : '河道巡查问题地理热力'}>
      <rect x="1" y="1" width="758" height="218" fill="#092338" stroke="#34546c" />
      {[1, 2, 3, 4].map(n => <path key={n} d={'M' + (n * 152) + ' 0V220 M0 ' + (n * 44) + 'H760'} stroke="#214459" strokeDasharray="4 5" />)}
      {rows.map(r => {
        const x = 35 + (r.lng - west) / (east - west) * 690, y = 185 - (r.lat - south) / (north - south) * 150
        const value = quality ? r.per10k : r.issues
        return <g key={r.id}><title>{r.name} · {value}{quality ? ' 件/万户' : ' 件'} · {r.lng}, {r.lat}{quality ? ' · 余氯 ' + r.chlorine + ' mg/L' : ' · 逾期 ' + r.overdue}</title>
          {quality && lowOn && r.lowChlorine && <circle cx={x} cy={y} r="30" fill="#a78bfa22" stroke="#b59bff" strokeWidth="2" strokeDasharray="4 3" />}
          <circle cx={x} cy={y} r={8 + value / max * 14} fill="#fb923c" opacity={.35 + value / max * .5} />
          <text x={x} y={y + 4} textAnchor="middle" fill="#fff" fontSize="12">{value}</text>
        </g>
      })}
      <text x="12" y="18" fill="#b9d6e8" fontSize="11">北 ↑ · 经/纬度定位示意 · 橙色半径=问题密度{quality && lowOn ? ' · 紫环=低余氯区' : ''}</text>
      <text x="12" y="210" fill="#b9d6e8" fontSize="10">{west.toFixed(3)}°E / {south.toFixed(3)}°N — {east.toFixed(3)}°E / {north.toFixed(3)}°N</text>
    </svg>
  </div>
}

export function P5BContent({ domain, topic, focusId, overlay, onOverlay, onData }) {
  const [period, setPeriod] = useState(1)
  const [objectId, setObjectId] = useState(focusId || '')
  const [tab, setTab] = useState('')
  const [lowOn, setLowOn] = useState(true)
  const q = useP5Data(domain, topic, period, objectId)
  useEffect(() => { setObjectId(focusId || '') }, [focusId])
  useEffect(() => { if (q.data) onData?.(q.data) }, [q.data, onData])
  const data = q.data
  if (topic === 'reservoir') {
    const metrics = reservoirMetrics(data)
    return <div className="p5b-content">
      <div className="p5b-toolbar"><strong className="p5b-caliber">{data?.source === '实测' ? '实测数据' : '演示数据'}</strong><span>态势汇总</span><button type="button" className="p5b-button" onClick={q.retry}>刷新</button></div>
      {q.loading ? <div className="p5b-state" role="status">正在读取当前权限范围…</div> : q.error ? <div className="p5b-state" role="alert">{q.error}<button className="p5b-button" onClick={q.retry}>重试</button></div> : <>
        <div className="p5b-kpis">{metrics.map(metric => <div key={metric.label} className="p5b-kpi"><span>{metric.label}</span><b>{text(metric.value)} <small>{metric.unit}</small></b><HudDeepLink to={metric.to}>去业务系统办理</HudDeepLink></div>)}</div>
        <p className="p5b-note">详细水库档案与巡查记录请在业务系统办理。待巡查包含待复核；隐患按跟踪状态汇总。{metrics[2].value == null && '接口未提供逾期巡查数，暂以“—”显示。'}{data?.note}</p>
      </>}
    </div>
  }
  const group = data?.groups?.find(g => g.key === tab) || data?.groups?.[0]
  const rows = group?.items || []
  const businessLink = data?.businessLinks?.[group?.key] || data?.businessLink || '/biz/equip/ledger'
  const chart = data?.series?.length ? {
    grid: { left: 18, right: 24, top: 48, bottom: 12, containLabel: true },
    legend: { top: 4, textStyle: { color: '#b9d6e8' } }, tooltip: { trigger: 'axis' },
    xAxis: { type: 'category', data: data.series.map(r => r.ts.slice(11, 16)), axisLabel: { hideOverlap: true } },
    yAxis: [{ type: 'value', name: 'DO mg/L', splitNumber: 3, axisLabel: { hideOverlap: true } }, { type: 'value', name: '氨氮 mg/L', splitNumber: 3, axisLabel: { hideOverlap: true } }],
    series: data.lines.map(l => ({ name: l.name, type: 'line', yAxisIndex: l.axis, smooth: true, showSymbol: false, data: data.series.map(r => r[l.key]) })),
  } : null
  return <div className="p5b-content">
    <div className="p5b-toolbar">
      <strong className="p5b-caliber">{CALIBER}</strong><span>只读</span>
      {topic === 'network' && <label>设计雨重现期 <select aria-label="设计雨重现期" value={period} onChange={e => setPeriod(Number(e.target.value))}>{[1, 3, 5, 10].map(n => <option key={n} value={n}>{n} 年一遇</option>)}</select></label>}
      {['outfall', 'flood'].includes(topic) && domain !== 'supply' && !(domain === 'hydro' && topic === 'flood') && <label>{topic === 'flood' ? '历史场次' : '生态河段'} <select aria-label="态势对象" value={objectId || (domain === 'drainage' && topic === 'flood' ? (data?.selectedObjectId || '') : '')} onChange={e => setObjectId(e.target.value)}>{topic !== 'flood' && <option value="">全部{topic === 'outfall' ? '（曲线为首个河段）' : ''}</option>}{data?.options?.map(r => <option key={r.id} value={r.id}>{r.name}</option>)}</select></label>}
      {topic === 'pump' && <label><input type="checkbox" checked={overlay} onChange={e => onOverlay?.(e.target.checked)} />预制泵站地图叠加（绿在线 / 红故障）</label>}
      {topic === 'quality' && <label><input type="checkbox" checked={lowOn} onChange={e => setLowOn(e.target.checked)} />叠加低余氯区</label>}
      <button type="button" className="p5b-button" onClick={q.retry}>刷新</button>
    </div>
    {q.loading ? <div className="p5b-state" role="status">正在读取当前权限范围…</div> : q.error ? <div className="p5b-state" role="alert">{q.error}<button className="p5b-button" onClick={q.retry}>重试</button></div> : <>
      {!!data?.kpis?.length && <div className="p5b-kpis">{data.kpis.map(k => <div key={k.label} className="p5b-kpi"><span>{k.label}</span><b>{text(k.value)} <small>{k.unit}</small></b><Provenance meta={k.provenance} /></div>)}</div>}
      <div className="p5b-tabs" role="tablist" aria-label="深度态势分类">{data?.groups?.map(g => <button key={g.key} type="button" role="tab" aria-selected={g.key === group?.key} className="p5b-button" onClick={() => setTab(g.key)}>{g.title}</button>)}</div>
      <div className="p5b-scroll" role="tabpanel" aria-label={group?.title}>
        {!rows.length ? <div className="p5b-state">{topic === 'flood' && domain === 'hydro' && group?.key === 'allocation' ? <>当前权限范围暂无已登记的防汛物资业务记录。<HudDeepLink to={businessLink}>前往物资台账与办理</HudDeepLink></> : '当前权限范围暂无数据'}</div> : <>
          {topic === 'quality' && <P5Heat rows={rows} quality lowOn={lowOn} />}
          {topic === 'outfall' && group?.key === 'patrol' && <P5Heat rows={rows} />}
          {topic === 'outfall' && group?.key === 'ecology' && chart && <div className="p5b-chart"><HudChart option={chart} /></div>}
          <div className="p5b-table-wrap"><table className="p5b-table"><thead><tr>{group?.columns?.map(([key, label]) => <th key={key}>{label}</th>)}</tr></thead><tbody>{rows.map(row => <tr key={row.id}>{group.columns.map(([key]) => <td key={key}>{text(row[key])}<Provenance meta={row.provenance?.[key]} /></td>)}</tr>)}</tbody></table></div>
        </>}
      </div>
      <p className="p5b-note">{data?.note}</p>
      <HudDeepLink to={businessLink}>{topic === 'flood' && domain === 'drainage' ? '复盘报告 · 前往业务系统' : topic === 'flood' && domain === 'hydro' && group?.key === 'allocation' ? '物资台账与办理 · 前往业务系统' : topic === 'flood' && domain === 'hydro' && ['irrigation', 'agriculture'].includes(group?.key) ? '灌区台账待接入 · 前往业务系统' : topic === 'flood' && domain === 'hydro' ? '业务系统入口 · 前往业务系统' : '档案与办理 · 前往业务系统'}</HudDeepLink>
    </>}
  </div>
}

export default function P5BPanel({ domain, topic, title, mapState, focusId, focusKey, inline = false, compact = false }) {
  const [open, setOpen] = useState(false)
  const [catalog, setCatalog] = useState(null)
  const [overlay, setOverlay] = useState(false)
  const dialog = useRef(null), trigger = useRef(null)
  useEffect(() => { if (focusId) setOpen(true) }, [focusId, focusKey])
  useEffect(() => {
    if (topic !== 'pump') return
    const controller = new AbortController()
    http.get('/p5/' + domain + '/' + topic, { signal: controller.signal })
      .then(data => { if (!controller.signal.aborted) setCatalog(data) }).catch(() => {})
    return () => controller.abort()
  }, [domain, topic])
  const map = mapState?.map, ready = mapState?.ready
  useEffect(() => {
    if (!map || !ready || topic !== 'pump') return
    const id = 'p5b-prefab-pumps'
    if (!map.getSource(id)) addPointLayer(map, id, { data: EMPTY_FC, color: ['get', 'color'], radius: 9, strokeColor: '#ffffff', strokeWidth: 2 })
    const points = catalog?.groups?.find(g => g.key === 'prefab')?.items || []
    setData(map, id, fc(overlay ? points.map(r => pointFeature(r.lng, r.lat, { color: !r.online ? '#94a3b8' : r.fault ? '#ff667f' : '#2ee6a6', name: r.name })) : []))
    return () => { if (map.getSource(id)) setData(map, id, EMPTY_FC) }
  }, [map, ready, topic, catalog, overlay])
  useEffect(() => {
    if (!open) return
    const previous = document.activeElement
    dialog.current?.focus()
    const keydown = event => {
      if (event.key === 'Escape') setOpen(false)
      if (event.key !== 'Tab') return
      const nodes = [...dialog.current.querySelectorAll('button, a, select, input, [tabindex="0"]')].filter(n => !n.disabled)
      const first = nodes[0], last = nodes[nodes.length - 1]
      if (event.shiftKey && (document.activeElement === first || document.activeElement === dialog.current)) { event.preventDefault(); last?.focus() }
      else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first?.focus() }
    }
    document.addEventListener('keydown', keydown)
    return () => { document.removeEventListener('keydown', keydown); if (previous?.isConnected) previous.focus() }
  }, [open])
  if (inline) return <div className="p5b-inline"><HudPanel title={title} icon="layers" flex={1}><P5BContent domain={domain} topic={topic} /></HudPanel></div>
  return <>
    {compact
      ? <button ref={trigger} type="button" className="p5b-button p5b-compact" onClick={() => setOpen(true)} title={CALIBER}>{title}</button>
      : <div className="p5b-launch"><button ref={trigger} type="button" className="p5b-button" onClick={() => setOpen(true)}>{title}<span className="p5b-launch-note">{CALIBER}</span></button>{topic === 'pump' && <label className="p5b-map-toggle"><input type="checkbox" checked={overlay} onChange={e => setOverlay(e.target.checked)} />叠加预制泵站</label>}</div>}
    {open && createPortal(<div className="p5b-backdrop" onMouseDown={e => { if (e.target === e.currentTarget) setOpen(false) }}>
      <div className="p5b-dialog" ref={dialog} role="dialog" aria-modal="true" aria-label={title} tabIndex={-1}>
        <HudPanel title={title} icon="layers" flex={1} ext={<button type="button" className="p5b-button" onClick={() => setOpen(false)}>关闭 ×</button>}>
          <P5BContent domain={domain} topic={topic} focusId={focusId} overlay={overlay} onOverlay={setOverlay} onData={topic === 'pump' ? setCatalog : undefined} />
        </HudPanel>
      </div>
    </div>, document.body)}
  </>
}
