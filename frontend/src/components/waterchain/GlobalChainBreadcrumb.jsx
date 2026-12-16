import React, { useEffect, useMemo, useRef, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { useApp } from '../../ctx'
import { http } from '../../api'
import { safeChainReturnPath } from './useChainFocus'
import './waterchain.css'

const FALLBACK = {
  physical: [
    ['source', '水源与水库', '/hydro/reservoir'], ['raw', '取水与原水干管', '/supply/raw'], ['treatment', '净水厂制水', '/supply/source'],
    ['distribution', '供水管网与 DMA', '/supply/leak'], ['users', '用户用水与排水户', '/biz/archive/household'], ['drainage', '排水管网', '/drainage/network'],
    ['pump', '泵站与调蓄', '/drainage/dispatch'], ['wwtp', '污水处理厂', '/wwtp/twin'], ['outfall', '尾水排放', '/drainage/outfall'],
    ['reuse', '再生回用', '/wwtp/quality'], ['river', '河道受纳水体', '/hydro/levee'],
  ],
  ops: [
    ['monitoring', '物联网监测', '/biz/iot/overview'], ['alarm', '告警汇聚', '/biz/work/alarms'], ['analysis', '研判与预演', '/ai/ask'],
    ['dispatch', '调度指令', '/drainage/dispatch'], ['execution', '执行反馈', '/biz/order/workorders'], ['review', '复盘与考核', '/cockpit/benchmark'],
  ],
}

const exactRoutes = {
  '/hydro/reservoir': ['physical', 'source'], '/supply/raw': ['physical', 'raw'], '/supply/source': ['physical', 'treatment'],
  '/supply/overview': ['physical', 'distribution'], '/supply/leak': ['physical', 'distribution'], '/supply/secondary': ['physical', 'distribution'],
  '/biz/archive/household': ['physical', 'users'], '/drainage/network': ['physical', 'drainage'], '/drainage/pump': ['physical', 'pump'],
  '/wwtp/twin': ['physical', 'wwtp'], '/wwtp/control': ['physical', 'wwtp'], '/wwtp/quality': ['physical', 'wwtp'],
  '/drainage/outfall': ['physical', 'outfall'], '/hydro/levee': ['physical', 'river'], '/hydro/rain': ['physical', 'river'], '/hydro/flood': ['physical', 'river'],
  '/biz/iot/overview': ['ops', 'monitoring'], '/biz/iot/bind': ['ops', 'monitoring'], '/biz/work/alarms': ['ops', 'alarm'],
  '/ai/ask': ['ops', 'analysis'], '/ai/predict': ['ops', 'analysis'], '/supply/dispatch': ['ops', 'dispatch'], '/drainage/dispatch': ['ops', 'dispatch'],
  '/biz/order/dispatch': ['ops', 'dispatch'], '/biz/order/workorders': ['ops', 'execution'], '/biz/order/leak': ['ops', 'execution'],
  '/cockpit/benchmark': ['ops', 'review'], '/drainage/flood': ['ops', 'review'], '/cockpit/overview': ['ops', 'review'],
}

const STATUS = {
  recent_samples: '近期有读数', asset_only: '仅台账', no_records: '暂无记录', unconnected: '未接入',
  unverified_samples: '有未核验时序',
  scope_empty: '无授权厂站', has_active_records: '有待处置记录', unknown: '状态未知',
}

function inferStage(pathname) {
  if (exactRoutes[pathname]) return exactRoutes[pathname]
  if (pathname.startsWith('/biz/iot')) return ['ops', 'monitoring']
  if (pathname.startsWith('/biz/work')) return ['ops', 'alarm']
  if (pathname.startsWith('/biz/order')) return pathname.includes('dispatch') ? ['ops', 'dispatch'] : ['ops', 'execution']
  if (pathname.startsWith('/ai')) return ['ops', 'analysis']
  if (pathname.startsWith('/supply')) return pathname.includes('source') ? ['physical', 'treatment'] : ['physical', 'distribution']
  if (pathname.startsWith('/drainage')) return pathname.includes('outfall') ? ['physical', 'outfall'] : pathname.includes('pump') || pathname.includes('dispatch') ? ['physical', 'pump'] : ['physical', 'drainage']
  if (pathname.startsWith('/wwtp')) return ['physical', 'wwtp']
  if (pathname.startsWith('/hydro')) return pathname.includes('reservoir') || pathname.includes('source') ? ['physical', 'source'] : ['physical', 'river']
  if (pathname.startsWith('/cockpit')) return ['ops', 'review']
  return null
}

function fallbackStages(line) {
  return FALLBACK[line].map(([key, name, route]) => ({ key, name, route, status: 'unknown', dataNote: '业务线统计接口暂不可用。' }))
}

function stageHref(item, line, location) {
  if (!item?.route || !item.route.startsWith('/') || item.route.startsWith('//')) return ''
  const params = new URLSearchParams(location.search)
  params.set('line', line)
  params.set('stageKey', item.key)
  params.set('from', safeChainReturnPath(params.get('from')) || safeChainReturnPath(location.pathname + location.search) || '/')
  return item.route + '?' + params.toString()
}

export function GlobalChainBreadcrumb({ compact = false, className = '', style, line = 'auto', stageKey = '' }) {
  const location = useLocation()
  const navigate = useNavigate()
  const app = useApp() || {}
  const [data, setData] = useState(null)
  const [loadError, setLoadError] = useState(false)
  const [menuOpen, setMenuOpen] = useState(false)
  const wrapRef = useRef(null)
  const requestedLine = new URLSearchParams(location.search).get('line')
  const requestedStage = new URLSearchParams(location.search).get('stageKey')
  const returnPath = safeChainReturnPath(new URLSearchParams(location.search).get('from'))
  const inferred = inferStage(location.pathname)
  const activeLine = line === 'physical' || line === 'ops' ? line : (requestedLine === 'physical' || requestedLine === 'ops' ? requestedLine : inferred?.[0] || 'ops')
  const activeKey = stageKey || requestedStage || (inferred?.[0] === activeLine ? inferred?.[1] : '')

  useEffect(() => {
    let alive = true
    const controller = new AbortController()
    setData(null)
    http.get('/bizline/overview', { signal: controller.signal })
      .then(result => { if (alive) { setData(result); setLoadError(false) } })
      .catch(() => { if (alive) { setData(null); setLoadError(true) } })
    return () => { alive = false; controller.abort() }
  }, [app.ver])

  useEffect(() => { setMenuOpen(false) }, [location.pathname, location.search])

  useEffect(() => {
    if (!menuOpen) return undefined
    const onDown = e => { if (!wrapRef.current?.contains(e.target)) setMenuOpen(false) }
    const onKey = e => { if (e.key === 'Escape') setMenuOpen(false) }
    document.addEventListener('mousedown', onDown)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('mousedown', onDown)
      document.removeEventListener('keydown', onKey)
    }
  }, [menuOpen])

  const stages = useMemo(() => {
    const key = activeLine === 'physical' ? 'physicalStages' : 'opsStages'
    return data?.[key]?.length ? data[key] : fallbackStages(activeLine)
  }, [activeLine, data])
  const currentIndex = stages.findIndex(item => item.key === activeKey)
  if (currentIndex < 0) return null
  const current = stages[currentIndex]
  const previous = stages[currentIndex - 1]
  const next = stages[currentIndex + 1]
  const status = STATUS[current.status] || (loadError ? '接口暂不可用' : '状态未知')
  const go = href => { if (href) { setMenuOpen(false); navigate(href) } }
  const crumb = item => <li key={item.key} className={item.key === current.key ? 'current' : ''}>{item.key === current.key ? <span aria-current="step">{item.name}<small>{STATUS[item.status] || status}</small></span> : <a href={stageHref(item, activeLine, location)} onClick={event => { event.preventDefault(); go(stageHref(item, activeLine, location)) }}>{item.name}</a>}</li>

  return <nav ref={wrapRef} className={('wc-global-chain ' + (compact ? 'compact ' : '') + (menuOpen ? 'is-open ' : '') + className).trim()} style={style} aria-label="全局业务主线位置" data-line={activeLine} data-stage={current.key}>
    {compact ? <>
      <button type="button" className="wc-compact-trigger" onClick={() => setMenuOpen(v => !v)} aria-expanded={menuOpen} aria-haspopup="true"
        title={`${activeLine === 'physical' ? '水循环主线' : '事件处置闭环'} · ${current.name}（${status}）`}>
        <span className="wc-global-label">{activeLine === 'physical' ? '水循环' : '事件闭环'}</span>
        <strong className="wc-compact-cur">{current.name}</strong>
        <span className="wc-compact-chev" aria-hidden="true">{menuOpen ? '▴' : '▾'}</span>
      </button>
      {returnPath && <a className="wc-global-return" href={returnPath} onClick={event => { event.preventDefault(); go(returnPath) }}>返回来源</a>}
      {menuOpen && <div className="wc-compact-pop" role="dialog" aria-label="业务主线上下游导航">
        <div className="wc-compact-head">
          <span>{activeLine === 'physical' ? '城市水循环全链路' : '事件监测与处置闭环'}</span>
          <small className="wc-compact-status">{status}</small>
        </div>
        <div className="wc-global-neighbors">
          {previous ? <a href={stageHref(previous, activeLine, location)} onClick={event => { event.preventDefault(); go(stageHref(previous, activeLine, location)) }} aria-label={'上游：' + previous.name}>‹ {previous.name}</a> : <span className="wc-global-muted">起点</span>}
          <strong title={current.dataNote || ''}>{current.name}</strong>
          {next ? <a href={stageHref(next, activeLine, location)} onClick={event => { event.preventDefault(); go(stageHref(next, activeLine, location)) }} aria-label={'下游：' + next.name}>{next.name} ›</a> : <span className="wc-global-muted">终点</span>}
        </div>
        {current.dataNote && <p className="wc-compact-note">{current.dataNote}</p>}
        <ol className="wc-compact-steps">{stages.map((item, idx) => <li key={item.key} className={item.key === current.key ? 'current' : ''}>
          {item.key === current.key
            ? <span aria-current="step"><i>{String(idx + 1).padStart(2, '0')}</i>{item.name}</span>
            : <a href={stageHref(item, activeLine, location)} onClick={event => { event.preventDefault(); go(stageHref(item, activeLine, location)) }}><i>{String(idx + 1).padStart(2, '0')}</i>{item.name}</a>}
        </li>)}</ol>
        {loadError && <span className="wc-global-error">业务线统计暂不可用，已展示默认链路</span>}
      </div>}
    </> : <>
      <span className="wc-global-label">{activeLine === 'physical' ? '水循环' : '事件处置'}</span>
      <ol>{stages.map(crumb)}</ol>
      {returnPath && <a className="wc-global-return" href={returnPath} onClick={event => { event.preventDefault(); go(returnPath) }}>返回来源</a>}
      {loadError && <span className="wc-global-error">统计暂不可用</span>}
    </>}
  </nav>
}

export default GlobalChainBreadcrumb
