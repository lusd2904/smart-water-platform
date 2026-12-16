import React, { useEffect, useId, useRef, useState } from 'react'
import { INTRO_SCRIPTS } from './scripts.js'
import { IntroPlayer } from './introPlayer.js'
import { createLiveTour, prefersReducedMotion, resolveTourHost, watchTourDock } from './liveTour.js'
import { setIntroActive } from './introPause.js'
import './intro.css'

// Engineering process symbols; no second 3D renderer is created.
const SYMBOLS = {
  source: 'M8 24Q20 12 32 24T56 24T80 24 M8 40Q20 28 32 40T56 40T80 40 M8 56Q20 44 32 56T56 56T80 56',
  tank: 'M10 10V62H78V10 M10 34Q27 25 44 34T78 34 M14 48H74',
  pump: 'M12 38H23 M65 38H80 M65 38A21 21 0 1 1 23 38A21 21 0 1 1 65 38 M36 25L56 38L36 51Z M28 62H60',
  screen: 'M18 10V64H70V10 M26 16V58 M36 16V58 M46 16V58 M56 16V58 M64 16V58 M5 37H18 M70 37H84',
  filter: 'M12 10H76L55 39V62H33V39Z M22 23H66 M28 31L36 27L44 31L52 27L60 31',
  gate: 'M14 12V62 M74 12V62 M10 12H78 M25 24H63V54H25Z M44 4V24 M34 4H54 M5 60H83',
  sensor: 'M44 22V62 M28 62H60 M50 15A8 8 0 1 1 34 15A8 8 0 1 1 50 15 M22 5Q12 17 22 29 M66 5Q76 17 66 29',
  network: 'M10 14H78V23H10Z M26 23V60H35V23 M55 23V60H64V23 M16 60H44 M46 60H74',
  plant: 'M10 62V28L32 16V28L54 16V28H78V62Z M19 40H29V51H19Z M40 40H50V51H40Z M61 40H70V51H61Z',
  bio: 'M10 14V62H78V14 M10 43Q26 35 44 43T78 43 M32 30A4 4 0 1 1 24 30A4 4 0 1 1 32 30 M61 23A5 5 0 1 1 51 23A5 5 0 1 1 61 23',
  monitor: 'M10 10H78V54H10Z M17 42L29 30L42 38L55 21L71 28 M44 54V65 M28 65H60',
  settle: 'M10 14H78V44L44 64L10 44Z M10 32H78 M44 14V48 M27 44H61 M44 64V70',
}

function ProcessDiagram({ config, active }) {
  const prefix = 'intro-' + useId().replace(/:/g, '')
  const flow = config.flow
  const mainCount = flow.nodes.filter(node => !node.branch).length
  const positions = new Map(flow.nodes.map((node, i) => [node.key, { x: 80 + (node.branch ? 2 : i) * (740 / Math.max(1, mainCount - 1)), y: node.branch ? 250 : 112 }]))
  const wanted = new Set(active.highlight)
  return <svg className="scene-intro-flow" viewBox={'0 0 900 ' + (flow.nodes.some(node => node.branch) ? 330 : 220)} role="img" aria-labelledby={prefix + '-title ' + prefix + '-desc'}>
    <title id={prefix + '-title'}>{config.title + '工程工艺流程图'}</title>
    <desc id={prefix + '-desc'}>{flow.nodes.map(node => node.label).join('，')}。当前步骤：{active.title}；青色描边标识当前关注的工艺节点。</desc>
    <defs>
      <marker id={prefix + '-arrow'} viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse"><path d="M0 0L10 5L0 10Z" fill="currentColor" /></marker>
      {Object.entries(SYMBOLS).map(([key, d]) => <symbol key={key} id={prefix + '-' + key} viewBox="0 0 88 76"><path d={d} /></symbol>)}
    </defs>
    {flow.links.map(([from, to, label], i) => {
      const a = positions.get(from), b = positions.get(to), sameRow = a.y === b.y
      const d = sameRow ? 'M' + (a.x + 60) + ' ' + a.y + 'H' + (b.x - 64)
        : a.y < b.y ? 'M' + a.x + ' ' + (a.y + 54) + 'V' + (b.y - 76) + 'H' + b.x + 'V' + (b.y - 58)
          : 'M' + (a.x - 60) + ' ' + a.y + 'H' + b.x + 'V' + (b.y + 58)
      return <g key={i} className="scene-intro-flow-link"><path d={d} markerEnd={'url(#' + prefix + '-arrow)'} />{label && <text x={(a.x + b.x) / 2} y={sameRow ? a.y - 14 : (a.y + b.y) / 2 + 8}>{label}</text>}</g>
    })}
    {flow.nodes.map(node => {
      const point = positions.get(node.key), selected = (node.highlights || [node.key]).some(key => wanted.has(key))
      return <g key={node.key} transform={'translate(' + point.x + ',' + point.y + ')'} className={'scene-intro-flow-node' + (selected ? ' is-active' : '')}>
        <rect x="-59" y="-51" width="118" height="104" rx="10" />
        <use href={'#' + prefix + '-' + node.kind} x="-35" y="-44" width="70" height="62" />
        <text y="39">{node.label}</text>
        {selected && <circle cx="46" cy="-39" r="4" />}
      </g>
    })}
  </svg>
}

export default function SceneIntroModal({ scene, engine, viewport, onClose }) {
  const config = INTRO_SCRIPTS[scene] || INTRO_SCRIPTS.city
  const [index, setIndex] = useState(0), [playing, setPlaying] = useState(false)
  const [live, setLive] = useState(() => Boolean(resolveTourHost(engine, scene)))
  const [reduced, setReduced] = useState(prefersReducedMotion), [unavailable, setUnavailable] = useState(false)
  const playerRef = useRef(null), tourRef = useRef(null), panelRef = useRef(null), closeButton = useRef(null)
  const closeRef = useRef(onClose), exitRef = useRef(null), owner = useRef(Symbol('scene-intro'))
  closeRef.current = onClose
  exitRef.current = () => {
    playerRef.current?.pause()
    tourRef.current?.stop()
    setPlaying(false)
    closeRef.current?.()
  }

  useEffect(() => {
    let started = false
    setIndex(0)
    setPlaying(false)
    setUnavailable(false)
    const tour = createLiveTour({ scene, engine, viewport, onReplaced: () => closeRef.current?.(), onUnavailable: () => {
      setLive(false)
      setUnavailable(true)
      playerRef.current?.pause()
      setPlaying(false)
      setIntroActive(true, { owner: owner.current })
    } })
    tourRef.current = tour
    const player = new IntroPlayer(null, scene, config, (next, step) => {
      setIndex(next)
      if (started) tour.step(next, step)
      else {
        started = true
        const isLive = tour.start(next, step)
        setLive(isLive)
        setIntroActive(true, { live: isLive, owner: owner.current })
      }
    }, { loop: false, onEnd: () => exitRef.current?.() })
    playerRef.current = player
    return () => {
      player.dispose()
      tour.stop()
      if (playerRef.current === player) playerRef.current = null
      if (tourRef.current === tour) tourRef.current = null
      setIntroActive(false, { owner: owner.current })
    }
  }, [scene, engine, viewport, config])

  useEffect(() => {
    const media = window.matchMedia?.('(prefers-reduced-motion: reduce)')
    const change = () => {
      setReduced(Boolean(media?.matches))
      if (media?.matches) { playerRef.current?.pause(); setPlaying(false) }
      const player = playerRef.current
      if (player) tourRef.current?.step(player.activeStep, config.steps[player.activeStep])
    }
    media?.addEventListener?.('change', change)
    return () => media?.removeEventListener?.('change', change)
  }, [config])

  useEffect(() => {
    if (!live || !panelRef.current) return undefined
    const panelEl = panelRef.current
    const stopDock = watchTourDock(panelEl, viewport, tourRef.current?.host)
    let applying = false

    const resolveSafeBottom = () => {
      const rootStyle = window.getComputedStyle(document.documentElement)
      const tokenVal = Number.parseFloat(rootStyle.getPropertyValue('--hud-copilot-safe-h'))
      const safeH = Number.isFinite(tokenVal) && tokenVal > 0 ? tokenVal : 60
      let minBottom = safeH + 12
      const copilot = document.querySelector('[data-testid="copilot-bar"], .hud-copilot-bar')
      if (copilot && copilot.getClientRects().length > 0) {
        const rect = copilot.getBoundingClientRect()
        minBottom = Math.max(minBottom, Math.ceil(window.innerHeight - rect.top + 10))
      }
      return minBottom
    }

    const liftAboveCopilot = () => {
      if (applying || !panelEl.isConnected) return
      const minBottom = resolveSafeBottom()
      const currentBottom = Number.parseFloat(panelEl.style.bottom)
      if (!Number.isFinite(currentBottom) || currentBottom < minBottom - 0.5) {
        applying = true
        panelEl.style.bottom = `${minBottom}px`
        applying = false
      }
    }

    liftAboveCopilot()
    const observer = typeof MutationObserver !== 'undefined'
      ? new MutationObserver(liftAboveCopilot)
      : null
    observer?.observe(panelEl, { attributes: true, attributeFilter: ['style'] })
    window.addEventListener('resize', liftAboveCopilot)

    return () => {
      observer?.disconnect()
      window.removeEventListener('resize', liftAboveCopilot)
      stopDock?.()
    }
  }, [live, viewport, engine])

  useEffect(() => {
    const previous = document.activeElement
    closeButton.current?.focus({ preventScroll: true })
    const key = event => {
      if (event.key === 'Escape') { event.stopPropagation(); exitRef.current?.(); return }
      const target = event.target
      const typing = target?.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(target?.tagName || '')
      if (!typing && !event.ctrlKey && !event.metaKey && !event.altKey) {
        if (event.key === 'ArrowLeft') {
          event.preventDefault()
          const cur = playerRef.current?.activeStep ?? 0
          playerRef.current?.setStep(Math.max(0, cur - 1))
          return
        }
        if (event.key === 'ArrowRight') {
          event.preventDefault()
          const cur = playerRef.current?.activeStep ?? 0
          playerRef.current?.setStep(Math.min(config.steps.length - 1, cur + 1))
          return
        }
      }
      if (live || event.key !== 'Tab') return
      const buttons = [...panelRef.current.querySelectorAll('button:not(:disabled)')]
      const first = buttons[0], last = buttons[buttons.length - 1]
      if (event.shiftKey && (document.activeElement === first || !panelRef.current.contains(document.activeElement))) { event.preventDefault(); last?.focus() }
      else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first?.focus() }
    }
    document.addEventListener('keydown', key)
    return () => {
      document.removeEventListener('keydown', key)
      if (previous?.isConnected) previous.focus?.({ preventScroll: true })
    }
  }, [live, config.steps.length])

  const move = next => playerRef.current?.setStep(Math.max(0, Math.min(config.steps.length - 1, next)))
  const toggle = () => {
    const player = playerRef.current
    if (!player || reduced) return
    if (!player.playing && player.activeStep === config.steps.length - 1) player.setStep(0)
    player.setPlaying(!player.playing)
    setPlaying(player.playing)
    tourRef.current?.step(player.activeStep, config.steps[player.activeStep])
  }
  const active = config.steps[index] || config.steps[0]
  const progressPct = Math.round(((index + 1) / Math.max(1, config.steps.length)) * 100)
  const panel = <section ref={panelRef} className={live ? 'scene-intro-live' : 'scene-intro-dialog'} data-blockers="" role={live ? 'region' : 'dialog'} aria-modal={live ? undefined : 'true'} aria-label={config.title + '工程导览'} onPointerDown={event => event.stopPropagation()} onClick={event => event.stopPropagation()} onWheel={event => event.stopPropagation()}>
    <div className="scene-intro-progress" aria-hidden="true"><i style={{ width: progressPct + '%' }} /></div>
    <header className="scene-intro-header"><div className="scene-intro-heading"><small>{live ? '实景工程导览' : '工程工艺图解'}</small><b>{config.title}</b></div><span className="scene-intro-count" aria-label={'第' + (index + 1) + '步，共' + config.steps.length + '步'}>步骤 {index + 1}/{config.steps.length}</span><button ref={closeButton} type="button" className="scene-intro-close" aria-label="关闭场景介绍，退出导览" onClick={() => exitRef.current?.()}>退出导览</button></header>
    {!live && <div className="scene-intro-viewport"><ProcessDiagram config={config} active={active} /><small>箭头表示工艺或信息流向 · 青色节点对应当前讲解</small></div>}
    <div className="scene-intro-caption" aria-live="polite" aria-atomic="true"><b>{active.title}</b><p>{active.caption}</p></div>
    {unavailable && <p className="scene-intro-note" role="status">实景连接暂不可用，可继续阅读工程图解。</p>}
    <nav className="scene-intro-controls" aria-label="场景介绍播放控制"><button type="button" disabled={index === 0} onClick={() => move(index - 1)}>上一步</button><button type="button" aria-pressed={playing} disabled={reduced} title={reduced ? '已按减少动态效果偏好关闭自动播放，可手动逐步阅读' : undefined} onClick={toggle}>{playing ? '暂停' : '自动播放'}</button><div className="scene-intro-dots">{config.steps.map((step, i) => <button type="button" key={step.title} className={'scene-intro-dot' + (i < index ? ' is-done' : '')} aria-label={'第 ' + (i + 1) + ' 步：' + step.title} aria-current={i === index ? 'step' : undefined} onClick={() => move(i)} />)}</div><button type="button" disabled={index === config.steps.length - 1} onClick={() => move(index + 1)}>下一步</button></nav>
    {reduced && <small className="scene-intro-note">减少动态效果已启用 · 镜头直接定位 · 手动切换步骤</small>}
  </section>
  return live ? panel : <div className="scene-intro-backdrop" onMouseDown={event => { if (event.target === event.currentTarget) exitRef.current?.() }}>{panel}</div>
}
