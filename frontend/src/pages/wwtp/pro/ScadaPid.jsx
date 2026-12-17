import React, { useEffect, useId, useMemo, useState } from 'react'
import { api, http } from '../../../api'
import { display, loadKg, positive, POLLUTANTS } from './processModel'
import './pro.css'

const STAGES = [
  ['screen', '粗格栅', /粗格栅|格栅泵房/], ['grit', '沉砂池', /沉砂/], ['primary', '初沉池', /初沉/],
  ['bio', 'AAO 生化池', /AAO|A²O|生化|生物池|氧化沟|SBR|MBR|AGS/i], ['secondary', '二沉池', /二沉/],
  ['settling', '高效沉淀', /高效沉淀|高效沉|混凝沉淀/], ['filter', '深床滤池', /深床|滤池/],
  ['disinfect', '消毒', /消毒/], ['outlet', '再生水 / 排口', /再生水|出水口|排口/],
]
const STATUS = { running: '运行', stopped: '停止', standby: '备用', fault: '故障', maintain: '检修', offline: '离线' }
const nameOf = n => String(n.name || n.label || n.code || '')

// Keep the shared authenticated http client. Its interceptor otherwise removes
// response.status on errors, so turn only HTTP 404 into a recognised envelope.
export const pidRequestConfig = plantId => ({
  params: { plantId }, timeout: 12000,
  validateStatus: status => status === 404 || (status >= 200 && status < 300),
  transformResponse: [].concat(http.defaults.transformResponse || [], (data, _headers, status) => status === 404 ? { code: 0, data: { unavailable: true } } : data),
})

function Symbol({ type }) {
  if (type === 'primary' || type === 'secondary' || type === 'settling') return <><ellipse cx="0" cy="2" rx="41" ry="23" /><path d="M-41 2H41M0-21V25M-25 20L0 8L25 20" /></>
  if (type === 'bio') return <><rect x="-68" y="-23" width="136" height="48" rx="3" /><path d="M-23-23V25M23-23V25" /><text x="-46" y="7">厌氧</text><text x="0" y="7">缺氧</text><text x="46" y="7">好氧</text></>
  if (type === 'grit') return <><path d="M-45-20H45V12L20 26H-20L-45 12ZM-35-7H35" /><path d="M-12 18H12" /></>
  if (type === 'screen') return <><rect x="-43" y="-21" width="86" height="44" /><path d="M-24-16L-12 18M-10-16L2 18M4-16L16 18M18-16L30 18" /></>
  if (type === 'filter') return <><rect x="-45" y="-22" width="90" height="48" /><path d="M-40-6H40M-40 6H40M-40 17H40" strokeDasharray="3 3" /></>
  if (type === 'disinfect') return <><rect x="-45" y="-22" width="90" height="48" /><path d="M-33-14L-17 19L-1-14L15 19L31-14" /></>
  return <><path d="M-45-22H45V24H-45ZM-33 6Q-20-6-7 6T19 6T40 6" /><path d="M0-20V-5" /></>
}

export default function ScadaPid({ pid, plant, units = [], stats = [], latest = {}, onDevices, focusUnitId }) {
  const marker = useId().replace(/:/g, '')
  const [source, setSource] = useState({ plantId: pid, state: 'loading', data: null })
  const [selected, setSelected] = useState('bio')
  const [devices, setDevices] = useState(null)
  const [retry, setRetry] = useState(0)
  useEffect(() => {
    if (!pid) return
    let active = true
    setSource({ plantId: pid, state: 'loading', data: null }); setSelected('bio')
    http.get('/t27/domain/wwtp-pid', pidRequestConfig(pid)).then(data => {
      if (!active) return
      const nodes = data?.nodes || data?.units
      setSource({ plantId: pid, state: data?.unavailable ? '404' : Array.isArray(nodes) && nodes.length ? 'api' : 'empty', data })
    }).catch(() => { if (active) setSource({ plantId: pid, state: 'error', data: null }) })
    return () => { active = false }
  }, [pid, retry])
  const currentSource = source.plantId === pid ? source : { state: 'loading', data: null }
  const nodes = useMemo(() => STAGES.map(([key, name, pattern], i) => {
    const rawNodes = currentSource.data?.nodes || currentSource.data?.units
    const remoteNodes = Array.isArray(rawNodes) ? rawNodes.filter(n => n && typeof n === 'object') : []
    const remote = remoteNodes.find(n => n.stageKey === key || n.key === key || pattern.test(nameOf(n)))
    const unit = units.find(u => (remote?.unitId != null && String(u.id) === String(remote.unitId)) || pattern.test(u.name || ''))
    const stat = stats.find(s => String(s.unitId) === String(unit?.id))
    const row = Math.floor(i / 3), col = row % 2 ? 2 - i % 3 : i % 3
    return { key, name: remote ? nameOf(remote) || name : unit?.name || name, unit, remote, stat, x: 150 + col * 300, y: 85 + row * 145 }
  }), [currentSource.data, units, stats])
  const node = nodes.find(n => n.key === selected) || nodes[3]
  useEffect(() => {
    if (focusUnitId == null) return
    const matched = nodes.find(n => String(n.unit?.id) === String(focusUnitId))
    if (matched) setSelected(matched.key)
  }, [focusUnitId, nodes])
  useEffect(() => {
    setDevices(null)
    if (!pid) return
    let active = true
    api.plantDevices(pid).then(d => { if (active) setDevices({ plantId: pid, list: d }) }).catch(() => { if (active) setDevices({ plantId: pid, list: [] }) })
    return () => { active = false }
  }, [pid])
  const metrics = node.remote?.metrics || node.remote?.latest || {}
  const val = (key, alias) => positive(metrics[key] ?? metrics[alias])
  const doValue = val('do', 'do_avg') ?? (node.key === 'bio' ? positive(latest.do_avg) : null)
  const mlss = val('mlss') ?? (node.key === 'bio' ? positive(latest.mlss) : null)
  // ORP can legitimately be negative.
  const orpValue = metrics.orp ?? (node.key === 'bio' ? latest.orp : null)
  const pumpRows = Array.isArray(node.remote?.dosingPumps) ? node.remote.dosingPumps : (devices?.plantId === pid && Array.isArray(devices.list) ? devices.list : []).filter(d => /加药|计量|投加|PAC|碳源/i.test(d.name + ' ' + d.category))
  return <div className="ww-pro-scada">
    <header><b>SCADA · 2D P&amp;ID</b><span className="ww-pro-source">{currentSource.state === 'api' ? '接口工艺拓扑' : '工况推算'} · {currentSource.state === 'loading' ? '工艺接口查询中' : currentSource.state === '404' ? '工艺接口未配置（404）' : currentSource.state === 'error' ? '工艺接口暂不可用' : currentSource.state === 'empty' ? '接口无有效拓扑' : '厂级测点单独标识'}</span><button type="button" onClick={() => setRetry(v => v + 1)}>刷新</button></header>
    <div className="ww-pro-pid-canvas">
      <svg viewBox="0 0 900 460" role="img" aria-label="污水处理工艺流程，点击或用键盘选择构筑物查看测点">
        <defs><marker id={marker} viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse"><path d="M0 0L10 5L0 10Z" fill="#38bdf8" /></marker><marker id={marker + 's'} viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse"><path d="M0 0L10 5L0 10Z" fill="#fbbf24" /></marker></defs>
        {nodes.slice(0, -1).map((n, i) => { const next = nodes[i + 1], across = n.y === next.y, dir = next.x > n.x ? 1 : -1
          const path = across ? 'M' + (n.x + dir * 100) + ' ' + n.y + 'H' + (next.x - dir * 100) : 'M' + n.x + ' ' + (n.y + 56) + 'V' + (next.y - 56)
          return <path key={n.key} d={path} className="ww-pro-water" markerEnd={'url(#' + marker + ')'} /> })}
        <path d="M450 285V313H750V285" className="ww-pro-return" markerEnd={'url(#' + marker + 's)'} /><text x="600" y="309" className="ww-pro-pipe-label">RAS 回流污泥（示意）</text>
        <path d="M804 206V170H695V206" className="ww-pro-air" /><text x="750" y="163" className="ww-pro-pipe-label">AAO 内回流（示意）</text>
        <g className="ww-pro-valve" transform="translate(300 85)"><path d="M-9-7L9 7V-7L-9 7ZM0 0V-15M-7-15H7" /><title>隔离阀 · 位置示意，未接入开度</title></g>
        <g className="ww-pro-dosing"><path d="M220 165H180V196" /><circle cx="231" cy="165" r="11" /><path d="M226 158L238 165L226 172Z" /><text x="270" y="168">PAC-P（示意）</text></g>
        <path d="M850 375H877V354M877 375V402" className="ww-pro-water" />
        <text x="877" y="345" className="ww-pro-pipe-label">回用</text><text x="877" y="419" className="ww-pro-pipe-label">排口</text>
        {nodes.map((n, i) => <g key={n.key} transform={'translate(' + n.x + ' ' + n.y + ')'} role="button" tabIndex={0} aria-label={n.name + '，查看工艺参数'} aria-pressed={selected === n.key}
          className={'ww-pro-pid-node' + (selected === n.key ? ' is-selected' : '')} onClick={() => setSelected(n.key)} onKeyDown={e => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); setSelected(n.key) } }}>
          <rect className="ww-pro-pid-hit" x="-100" y="-54" width="200" height="112" rx="7" />
          <text className="ww-pro-pid-tag" x="-86" y="-37">{String(i + 1).padStart(2, '0')} · {n.unit ? '构筑物' : n.remote ? '接口单元' : '参考单元＊'}</text>
          <g className="ww-pro-pid-symbol"><Symbol type={n.key} /></g>
          <text className="ww-pro-pid-name" y="45">{n.name}</text>
          <circle cx="83" cy="-36" r="4" fill={n.remote?.status === 'fault' || n.stat?.status?.fault ? '#f87171' : n.remote?.status === 'running' || n.stat?.status?.running ? '#34d399' : '#7f9bb8'} />
        </g>)}
        <g className="ww-pro-instrument" transform="translate(450 14)"><circle r="12" /><text y="4">FT</text><path d="M0 12V18" /><text x="35" y="4">进水 {display(latest.inflow, 0)} m³/h</text></g>
        <g className="ww-pro-instrument" transform="translate(859 229)"><circle r="14" /><text y="4">AIT</text><path d="M-14 0H-40" strokeDasharray="3 3" /><title>生化池 DO / MLSS / ORP 分析仪，点击生化池查看测点</title></g>
        <text x="450" y="452" className="ww-pro-pipe-label">蓝色：水线 →　黄色：污泥回流　青色虚线：内回流；＊缺失单元为参考工艺，按实际厂型校核</text>
      </svg>
    </div>
    <section className="ww-pro-pid-detail" aria-live="polite">
      <div className="ww-pro-pid-detail-title"><b>{node.name}</b><span>{plant?.shortName || plant?.name} · {node.remote ? '单元接口测点' : '厂级测点 / 未接入'}</span>{node.unit && <button type="button" onClick={() => onDevices(node.unit)}>设备清单 →</button>}</div>
      <div className="ww-pro-instruments"><span>DO <b>{display(doValue, 2)}</b> mg/L</span><span>MLSS <b>{display(mlss, 0)}</b> mg/L</span><span>ORP <b>{display(orpValue, 0)}</b> mV</span><span>设备 <b>{node.stat ? (node.stat.status?.running || 0) + '/' + node.stat.total : '—'}</b> 运行/总数</span></div>
      <div className="ww-pro-loads">{POLLUTANTS.map(p => {
        const incoming = loadKg(metrics.inflow, metrics[p.code + '_in']), outgoing = loadKg(metrics.outflow, metrics[p.code + '_out'])
        const factoryIn = loadKg(latest.inflow, latest[p.code + '_in'])
        const factoryOut = loadKg(latest.outflow ?? latest.inflow, latest[p.code + '_out'])
        return <span key={p.code}>{p.name} 负荷 <b>{display(incoming, 1)} → {display(outgoing, 1)}</b> kg/h{incoming === null && outgoing === null ? '（厂级 ' + display(factoryIn, 1) + ' → ' + display(factoryOut, 1) + '＊）' : ''}</span>
      })}</div>
      <div className="ww-pro-note">{Array.isArray(node.remote?.dosingPumps) ? '单元' : '厂级'}加药泵：{pumpRows.length ? pumpRows.map((p, i) => <span key={p.id || i} className="ww-pro-pump-state">{p.name || '计量泵'} · {STATUS[p.status] || p.status || '未接入'} </span>) : !devices ? '查询中…' : '未接入 / 未配置；不推定运行'}。— 表示未接入；＊厂级负荷仅作参照，缺出水流量时以进水量推算，不替代单元采样。</div>
    </section>
  </div>
}

export function PlantNetworkLinks({ pid, plant }) {
  const query = '?plantId=' + encodeURIComponent(pid || '') + '&from=' + encodeURIComponent('/wwtp/twin')
  return <div className="ww-pro-network" role="status" aria-label="厂站网河拓扑状态">
    <span className="ww-pro-network-tag" data-route={'/drainage/dispatch' + query}>上游泵站管网</span>
    <span>→</span>
    <span className="ww-pro-network-tag" data-route={'/wwtp/production' + query}>{plant?.shortName || '本污水厂'}</span>
    <span>→</span>
    <span className="ww-pro-network-tag" data-route={'/drainage/outfall' + query}>下游排口</span>
    <span>→</span>
    <span className="ww-pro-network-tag" data-route={'/hydro/levee' + query}>河湖 / 堤防</span>
    <small>只读拓扑状态</small>
  </div>
}
