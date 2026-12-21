import React, { useEffect, useId, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { useLocation, useNavigate } from 'react-router-dom'
import { http } from '../api'
import './DigitalHuman.css'

export const ASK_HINTS = {
  cockpit: ['全面预算执行率与吨水全成本排名', '双碳排放、绿电占比与ESG评级', '数据中台9张物理数仓表行数和最近ELT汇算'],
  wwtp: ['污水生化镜检SV30异常、膜系统TMP与再生水回用量', '排污许可COD氨氮配额余量与三部委上报合规', '工业废水超标加价应收与膜列待CIP数量'],
  drainage: ['HSE四色风险点、八大作业票超期与电子围栏SOS闭环', 'PPP特许经营保底水量差额与补偿金额', '集团合同总额、已付金额与防超付风险'],
  supply: ['供水CIS营收收缴率、超90天应收与大表强检', '滤池反冲洗、消毒CT和GB5749全分析合格率', '二供洗消合格率及爆管仿真影响户数'],
  hydro: ['大坝渗压位移测点在线告警与联合调度完成率', '水库群联合调度、生态流量与灌区配水完成率', '数据中台质量评分与最新SQL迁移版本'],
  ai: ['今日 AI 识别事件汇总', '本周预警误报率', '模型调用次数排名'],
  rural: ['农村污水设施在线情况', '本月农村污水处理量', '当前农村污水异常站点'],
  crossdomain: ['全面预算执行率与吨水全成本排名', '供水CIS营收收缴率、超90天应收与大表强检', '大坝渗压位移测点在线告警与联合调度完成率'],
}

const PREF_KEY = 'sw-platform:digital-human:v1'
const AVATAR_SIZE = 60
const EDGE_GAP = 24
const TOP_SAFE = 76
const clamp = (value, min, max) => Math.min(Math.max(value, min), max)

function viewportSize() {
  return typeof window === 'undefined' ? { width: 1920, height: 1080 }
    : { width: window.innerWidth, height: window.innerHeight }
}

function screenBounds(viewport) {
  const left = Math.min(EDGE_GAP, Math.max(0, (viewport.width - AVATAR_SIZE) / 2))
  const top = Math.min(TOP_SAFE, Math.max(0, viewport.height - AVATAR_SIZE - 8))
  const bottomSafe = viewport.height >= 800 ? 66 : EDGE_GAP
  return { left, right: Math.max(left, viewport.width - AVATAR_SIZE - EDGE_GAP),
    top, bottom: Math.max(top, viewport.height - AVATAR_SIZE - bottomSafe) }
}

function keepOnScreen(position, viewport) {
  const bounds = screenBounds(viewport)
  return { ...position, x: clamp(position.x, bounds.left, bounds.right), y: clamp(position.y, bounds.top, bounds.bottom) }
}

function dockPosition(position, viewport, edge) {
  const bounds = screenBounds(viewport)
  const side = edge || (position.x + AVATAR_SIZE / 2 < viewport.width / 2 ? 'left' : 'right')
  // 松手吸附最近左右边；上下两边同样保留磁吸区，并始终避开 76px 顶栏。
  let y = clamp(position.y, bounds.top, bounds.bottom)
  if (y - bounds.top < EDGE_GAP) y = bounds.top
  else if (bounds.bottom - y < EDGE_GAP) y = bounds.bottom
  return { x: bounds[side], y, edge: side }
}

function bubblePosition(position, viewport) {
  const margin = 8
  const safeTop = Math.min(TOP_SAFE, Math.max(margin, viewport.height - margin - 1))
  const width = Math.min(380, Math.max(1, viewport.width - margin * 2))
  const height = Math.min(440, Math.max(1, viewport.height - safeTop - margin))
  const leftward = position.x + AVATAR_SIZE / 2 > viewport.width / 2
  const upward = position.y + AVATAR_SIZE / 2 > viewport.height / 2
  return {
    left: clamp(leftward ? position.x - width - 12 : position.x + AVATAR_SIZE + 12, margin, viewport.width - width - margin),
    top: clamp(upward ? position.y + AVATAR_SIZE - height : position.y, safeTop, viewport.height - height - margin),
    width, height, direction: (leftward ? 'left' : 'right') + '-' + (upward ? 'up' : 'down'),
  }
}

function readPreferences() {
  const viewport = viewportSize()
  const fallback = { position: dockPosition({ x: viewport.width, y: viewport.height }, viewport, 'right'), expanded: false }
  try {
    const saved = JSON.parse(localStorage.getItem(PREF_KEY) || 'null')
    if (!Number.isFinite(saved?.position?.x) || !Number.isFinite(saved?.position?.y)) return fallback
    const edge = ['left', 'right'].includes(saved.position.edge) ? saved.position.edge : undefined
    return { position: dockPosition(saved.position, viewport, edge), expanded: saved.expanded === true }
  } catch { return fallback }
}

const textOf = value => value == null ? '—' : typeof value === 'object' ? JSON.stringify(value) : String(value)

function Hologram() {
  const id = useId().replace(/:/g, '')
  return <svg className="dh-hologram" viewBox="0 0 64 74" fill="none" aria-hidden="true">
    <defs>
      <linearGradient id={id} x1="16" y1="8" x2="48" y2="68" gradientUnits="userSpaceOnUse">
        <stop stopColor="#d9fbff" /><stop offset=".48" stopColor="#51d9fc" /><stop offset="1" stopColor="#4082ec" stopOpacity=".45" />
      </linearGradient>
    </defs>
    <path d="M12 65c1-13 7-20 20-20s19 7 20 20l-20 5-20-5Z" fill={'url(#' + id + ')'} fillOpacity=".28" stroke="#5cddff" />
    <path d="m21 48 11 8 11-8M21 55l-4 9m26-9 4 9M28 44v5m8-5v5" stroke="#82e9ff" strokeWidth="1.3" />
    <path d="M18 26c0-13 6-19 14-19s14 6 14 19v8c0 9-6 15-14 15s-14-6-14-15v-8Z" fill="#073856" stroke={'url(#' + id + ')'} strokeWidth="1.6" />
    <path d="m19 23 8-5h10l8 5v10l-8 6H27l-8-6V23Z" fill="#0d5575" stroke="#65dbf9" />
    <path d="M23 27h6m6 0h6M29 35h6" stroke="#e5ffff" strokeWidth="2" strokeLinecap="round" />
    <path d="M15 25v10m34-10v10M32 3v4" stroke="#54d5f5" strokeWidth="2" strokeLinecap="round" />
    <path d="M32 55s-5 5-5 8a5 5 0 0 0 10 0c0-3-5-8-5-8Z" fill="#95f5ef" />
    <ellipse cx="32" cy="70" rx="23" ry="3" stroke="#4bdbff" strokeOpacity=".7" />
    <path className="dh-scan" d="M12 30h40" stroke="#c4ffff" strokeOpacity=".8" />
  </svg>
}

function AnswerDetails({ data }) {
  const rows = Array.isArray(data.rows) ? data.rows : Array.isArray(data.result?.rows) ? data.result.rows : []
  const first = rows[0]
  const rawColumns = data.columns || data.result?.columns
  const keys = first && typeof first === 'object' ? Object.keys(first) : ['value']
  const columns = (Array.isArray(rawColumns) && rawColumns.length ? rawColumns : keys).slice(0, 6).map((column, index) => ({
    key: Array.isArray(first) ? index : typeof column === 'object' ? column.key ?? column.code ?? column.field ?? keys[index] : column,
    label: typeof column === 'object' ? textOf(column.name ?? column.label ?? column.key) : textOf(column),
  }))
  const chart = data.chart || data.result?.chart
  const series = chart?.series?.[0]?.data || chart?.data || chart?.values || []
  const labels = chart?.xAxis?.data || chart?.labels || chart?.categories || []
  const points = (Array.isArray(series) ? series : []).slice(0, 8).map((point, index) => ({
    label: textOf(point?.name ?? labels[index] ?? index + 1),
    value: Number(point?.value ?? (Array.isArray(point) ? point[1] : point)),
  })).filter(point => Number.isFinite(point.value))
  const max = Math.max(1, ...points.map(point => Math.abs(point.value)))
  return <>
    {rows.length > 0 && <details className="dh-data"><summary>数据明细 · {rows.length} 条</summary>
      <div className="dh-table-scroll"><table><thead><tr>{columns.map((column, i) => <th key={i}>{column.label}</th>)}</tr></thead>
        <tbody>{rows.slice(0, 10).map((row, i) => <tr key={i}>{columns.map((column, j) =>
          <td key={j}>{textOf(row && typeof row === 'object' ? row[column.key] : row)}</td>)}</tr>)}</tbody></table></div>
      {(rows.length > 10 || keys.length > 6) && <small>更多数据请转入全屏智问中心查看</small>}
    </details>}
    {chart && <figure className="dh-chart"><figcaption>{textOf(chart.title?.text ?? chart.title ?? '趋势概览')}</figcaption>
      {points.length ? points.map((point, i) => <div className="dh-chart-row" key={i}>
        <span title={point.label}>{point.label}</span><i style={{ width: Math.max(2, Math.abs(point.value) / max * 100) + '%' }} /><b>{point.value}</b>
      </div>) : <small>图表已返回，可转入全屏智问中心查看完整分析</small>}
    </figure>}
  </>
}

function DigitalHumanWidget({ domain, domainTitle = '全域水务', open, onOpenChange }) {
  const go = useNavigate()
  const [saved] = useState(readPreferences)
  const [viewport, setViewport] = useState(viewportSize)
  const [position, setPosition] = useState(saved.position)
  const [expanded, setExpanded] = useState(saved.expanded)
  const [dragging, setDragging] = useState(false)
  const [question, setQuestion] = useState('')
  const [messages, setMessages] = useState([])
  const [status, setStatus] = useState('idle')
  const [scope, setScope] = useState('domain')
  const avatar = useRef(), input = useRef(), history = useRef(), drag = useRef(null)
  const frame = useRef(), clickTimer = useRef(), suppressClick = useRef(false)
  const request = useRef({ seq: 0, controller: null, busy: false })
  const panelId = useId()
  const isOpen = open ?? expanded
  const busy = status === 'thinking'
  const bubble = bubblePosition(position, viewport)
  const { direction, ...panelStyle } = bubble
  const stateLabel = { idle: '在线待命', thinking: '数据推演中', alert: '请求异常', done: '应答完成' }[status]
  const hints = scope === 'domain' ? ASK_HINTS[domain] || ASK_HINTS.cockpit : [...new Set(Object.values(ASK_HINTS).flat())].slice(0, 10)
  const changeOpen = value => { setExpanded(value); onOpenChange?.(value) }

  useEffect(() => { onOpenChange?.(isOpen) }, [isOpen, onOpenChange])
  useEffect(() => {
    if (dragging) return
    try { localStorage.setItem(PREF_KEY, JSON.stringify({ position, expanded: isOpen })) } catch { /* 存储受限时仍可正常交互 */ }
  }, [position, isOpen, dragging])
  useEffect(() => {
    const resize = () => {
      const next = viewportSize()
      cancelAnimationFrame(frame.current)
      clearTimeout(clickTimer.current)
      const active = drag.current
      drag.current = null
      if (active) {
        suppressClick.current = true
        if (avatar.current?.hasPointerCapture(active.id)) avatar.current.releasePointerCapture(active.id)
      }
      setDragging(false)
      setViewport(next)
      setPosition(current => dockPosition(current, next, current.edge))
    }
    window.addEventListener('resize', resize)
    return () => window.removeEventListener('resize', resize)
  }, [])
  useEffect(() => {
    if (!isOpen) return undefined
    const focus = requestAnimationFrame(() => input.current?.focus({ preventScroll: true }))
    return () => cancelAnimationFrame(focus)
  }, [isOpen])
  useEffect(() => {
    if (history.current) history.current.scrollTop = history.current.scrollHeight
  }, [messages, busy, isOpen])
  useEffect(() => {
    const onKeyDown = e => {
      if (e.defaultPrevented || e.isComposing || e.repeat) return
      if (e.key === 'Escape') clearTimeout(clickTimer.current)
      if (e.key === 'Escape' && isOpen) {
        e.preventDefault(); setExpanded(false); onOpenChange?.(false); avatar.current?.focus(); return
      }
      const target = e.target
      const typing = target?.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(target?.tagName || '')
      if (typing) return
      const slash = e.key === '/' && !e.ctrlKey && !e.metaKey && !e.altKey
      const quick = e.key.toLowerCase() === 'k' && (e.ctrlKey || e.metaKey) && !e.altKey
      if (slash || quick) {
        e.preventDefault(); setExpanded(true); onOpenChange?.(true); input.current?.focus({ preventScroll: true })
      }
    }
    document.addEventListener('keydown', onKeyDown)
    return () => document.removeEventListener('keydown', onKeyDown)
  }, [isOpen, onOpenChange])
  useEffect(() => () => {
    cancelAnimationFrame(frame.current); clearTimeout(clickTimer.current)
    request.current.seq += 1; request.current.controller?.abort()
  }, [])

  const ask = async text => {
    const q = (text ?? question).trim()
    if (!q || request.current.busy) return
    const seq = ++request.current.seq
    const controller = new AbortController()
    request.current.controller = controller; request.current.busy = true
    setQuestion(''); changeOpen(true); setStatus('thinking')
    setMessages(items => [...items, { role: 'question', text: q }])
    try {
      // 原 api.aiAsk 使用 question；同时传 q，兼容统一问数入口的两种请求口径。
      const response = await http.post('/ai/ask', { q, question: q }, { signal: controller.signal })
      if (request.current.seq !== seq) return
      const data = typeof response === 'string' ? { answer: response } : response || {}
      const suggestions = data.suggest || data.suggestions || data.followUps || []
      const suggest = (Array.isArray(suggestions) ? suggestions : [suggestions]).map(item =>
        typeof item === 'string' ? item : item?.q || item?.question || item?.text || item?.label).filter(item => typeof item === 'string' && item.trim()).slice(0, 4)
      setMessages(items => [...items, { role: 'answer', text: textOf(data.answer || data.summary || '已返回查询结果，请查看数据明细。'), data, suggest }])
      setStatus(data.denied ? 'alert' : 'done')
    } catch (error) {
      if (request.current.seq !== seq) return
      setMessages(items => [...items, { role: 'answer', error: true, text: '请求失败：' + (error?.response?.data?.msg || error?.message || '网络错误，请稍后重试') }])
      setStatus('alert')
    } finally {
      if (request.current.seq === seq) request.current.busy = false
    }
  }

  const clear = () => {
    request.current.seq += 1; request.current.controller?.abort(); request.current.busy = false
    setMessages([]); setQuestion(''); setStatus('idle'); input.current?.focus()
  }
  const reset = () => {
    clearTimeout(clickTimer.current); cancelAnimationFrame(frame.current); drag.current = null; setDragging(false)
    setPosition(dockPosition({ x: viewport.width, y: viewport.height }, viewport, 'right'))
  }
  const pointerDown = e => {
    if (e.button !== 0 || e.isPrimary === false) return
    clearTimeout(clickTimer.current); suppressClick.current = false
    drag.current = { id: e.pointerId, startX: e.clientX, startY: e.clientY, origin: position, current: position, moved: false }
    e.currentTarget.setPointerCapture(e.pointerId)
  }
  const pointerMove = e => {
    const current = drag.current
    if (!current || current.id !== e.pointerId) return
    const dx = e.clientX - current.startX, dy = e.clientY - current.startY
    if (!current.moved && Math.hypot(dx, dy) < 5) return
    current.moved = true; setDragging(true)
    current.current = keepOnScreen({ ...current.origin, x: current.origin.x + dx, y: current.origin.y + dy }, viewport)
    cancelAnimationFrame(frame.current)
    frame.current = requestAnimationFrame(() => setPosition(current.current))
  }
  const pointerEnd = (e, cancelled = false) => {
    const current = drag.current
    if (!current || current.id !== e.pointerId) return
    if (!cancelled) {
      const dx = e.clientX - current.startX, dy = e.clientY - current.startY
      if (current.moved || Math.hypot(dx, dy) >= 5) {
        current.moved = true
        current.current = keepOnScreen({ ...current.origin, x: current.origin.x + dx, y: current.origin.y + dy }, viewport)
      }
    }
    cancelAnimationFrame(frame.current); drag.current = null
    suppressClick.current = current.moved || cancelled
    if (current.moved || cancelled) setPosition(dockPosition(current.current, viewport))
    setDragging(false)
    if (e.currentTarget.hasPointerCapture(e.pointerId)) e.currentTarget.releasePointerCapture(e.pointerId)
  }
  const click = e => {
    if (suppressClick.current) { suppressClick.current = false; return }
    if (e.detail > 1) return
    clearTimeout(clickTimer.current)
    if (e.detail === 0) changeOpen(!isOpen)
    else clickTimer.current = setTimeout(() => changeOpen(!isOpen), 220)
  }
  const fullScreen = () => {
    const q = question.trim() || [...messages].reverse().find(item => item.role === 'question')?.text || ''
    changeOpen(false); go('/ai/ask' + (q ? '?q=' + encodeURIComponent(q) : ''))
  }
  const tooltipWidth = Math.min(260, Math.max(1, viewport.width - 16))
  return createPortal(<div className="digital-human" data-state={status} data-testid="digital-human">
    <div className={'dh-anchor' + (dragging ? ' is-dragging' : '')} style={{ left: position.x, top: position.y }}>
      <button ref={avatar} type="button" className="dh-avatar" data-testid="digital-human-avatar"
        aria-label={'苏水智脑 · 数字值班官，' + stateLabel + '，点击问数，拖拽换位，双击复位'}
        aria-expanded={isOpen} aria-controls={isOpen ? panelId : undefined} aria-keyshortcuts="/ Control+k Meta+k"
        title="苏水智脑 · 点击问数 / 拖拽换位"
        onPointerDown={pointerDown} onPointerMove={pointerMove} onPointerUp={pointerEnd}
        onPointerCancel={e => pointerEnd(e, true)} onLostPointerCapture={e => pointerEnd(e, true)}
        onClick={click} onDoubleClick={reset}>
        <span className="dh-orbit dh-orbit-outer" /><span className="dh-orbit dh-orbit-inner" />
        <Hologram /><span className="dh-status-light" />
      </button>
      <span className="dh-tooltip" role="tooltip" style={{ width: tooltipWidth,
        left: clamp(position.x + AVATAR_SIZE / 2 - tooltipWidth / 2, 8, viewport.width - tooltipWidth - 8), top: Math.max(8, position.y - 38) }}>
        苏水智脑 · 点击问数 / 拖拽换位
      </span>
    </div>
    {isOpen && !dragging && <section id={panelId} className="dh-panel" style={panelStyle} data-direction={direction}
      role="dialog" aria-label="苏水智脑 · 数字值班官" aria-busy={busy}>
      <header className="dh-header"><div><small>SU WATER · AI OFFICER</small><h2>苏水智脑 <span>· 数字值班官</span></h2>
        <p><i />{stateLabel}<span> / {domainTitle}</span></p></div>
        <button type="button" className="dh-icon-button" aria-label="关闭问答（Esc）" onClick={() => changeOpen(false)}>×</button>
      </header>
      <div className="dh-history" ref={history} role="log" aria-live="polite" aria-relevant="additions">
        {!messages.length && <div className="dh-welcome"><strong>水脉相连，智慧值守</strong><p>我是您的水务数字值班官。想了解运行态势、风险预警，还是厂站指标？</p></div>}
        {messages.map((message, index) => <article key={index} className={'dh-message ' + message.role + (message.error ? ' is-error' : '')}>
          <small>{message.role === 'question' ? '您' : '苏水智脑'}</small><p>{message.text}</p>
          {message.data && <><AnswerDetails data={message.data} />{message.data.engine && <small>引擎：{textOf(message.data.engine)}</small>}</>}
          {message.suggest?.length > 0 && <div className="dh-suggestions">{message.suggest.map((hint, i) =>
            <button type="button" key={i} disabled={busy} onClick={() => ask(hint)}>{hint}</button>)}</div>}
        </article>)}
        {busy && <p className="dh-thinking" role="status"><i /><i /><i /> 正在检索水务数据并推演…</p>}
      </div>
      <div className="dh-hints"><div className="dh-hint-tabs" role="group" aria-label="快捷问题范围">
        <button type="button" aria-pressed={scope === 'domain'} onClick={() => setScope('domain')}>当前域</button>
        <button type="button" aria-pressed={scope === 'all'} onClick={() => setScope('all')}>全域热点</button>
        <button type="button" className="dh-clear" onClick={clear}>清空</button>
      </div><div className="dh-hint-list">{hints.map(hint => <button type="button" key={hint} disabled={busy} onClick={() => ask(hint)}>{hint}</button>)}</div></div>
      <form className="dh-composer" onSubmit={e => { e.preventDefault(); ask() }}>
        <input ref={input} value={question} onChange={e => setQuestion(e.target.value)} maxLength={2000}
          onKeyDown={e => { if (e.key === 'Enter' && e.nativeEvent.isComposing) e.preventDefault() }}
          placeholder="输入水务问题，回车发送" aria-label="向苏水智脑提问" />
        <button type="submit" disabled={busy || !question.trim()} aria-label="发送问题">↑</button>
      </form>
      <footer className="dh-footer"><span>按当前组织权限问数</span><button type="button" onClick={fullScreen}>转入全屏智问中心 ↗</button></footer>
    </section>}
  </div>, document.body)
}

export default function DigitalHuman(props) {
  const { pathname } = useLocation()
  if (pathname.startsWith('/biz') || pathname.startsWith('/open') || typeof document === 'undefined') return null
  return <DigitalHumanWidget {...props} domain={props.domain || pathname.split('/')[1]} />
}
