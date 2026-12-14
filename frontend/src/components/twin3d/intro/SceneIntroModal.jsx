import React, { useEffect, useRef, useState } from 'react'
import { INTRO_SCRIPTS } from './scripts.js'

const TITLES = { pump: '排水泵站', network: '地下管网', waterplant: '自来水厂', reservoir: '水库大坝', damSafety: '大坝安全监测', rain: '流域雨量场', city: '城市水务沙盘', wwtp: '污水处理厂', underpass: '下凹式立交', outfall: '入河排口', gate: '水闸生态泄流', levee: '堤防渗压', dma: 'DMA 分区漏损', quality: '供水水质链', secondary: '二次供水泵房', ruralStation: '农村污水站', ruralSupply: '农村供水水站', dispatch: '厂站网联调', floodRoute: '河道洪水演进' }
const REDUCED = typeof window !== 'undefined' && window.matchMedia?.('(prefers-reduced-motion: reduce)').matches

export default function SceneIntroModal({ scene, onClose }) {
  const config = INTRO_SCRIPTS[scene] || INTRO_SCRIPTS.city, title = TITLES[scene] || '水务场景'
  const canvasRef = useRef(null), playerRef = useRef(null), closeRef = useRef(onClose)
  const [index, setIndex] = useState(0), [playing, setPlaying] = useState(false), [webgl, setWebgl] = useState(true), [playerReady, setPlayerReady] = useState(false)
  closeRef.current = onClose
  useEffect(() => {
    const key = event => { if (event.key === 'Escape') closeRef.current?.() }
    document.addEventListener('keydown', key); const previousOverflow = document.body.style.overflow; document.body.style.overflow = 'hidden'
    return () => { document.removeEventListener('keydown', key); document.body.style.overflow = previousOverflow }
  }, [])
  useEffect(() => {
    setIndex(0); setPlaying(false); setWebgl(true); setPlayerReady(false)
    if (REDUCED) return undefined
    let live = true
    import('./introPlayer.js').then(({ IntroPlayer }) => {
      if (!live || !canvasRef.current) return
      let player, webglFailed = false
      try {
        player = new IntroPlayer(canvasRef.current, scene, config, (step, status) => {
          if (!live) return
          if (status === 'webgl') { webglFailed = true; setWebgl(false); setPlaying(false); setPlayerReady(false); playerRef.current?.dispose(); playerRef.current = null }
          else if (step >= 0) setIndex(step)
        })
        playerRef.current = player
        if (webglFailed) player.dispose()
        else { player.play(); setPlaying(true); setPlayerReady(true) }
      } catch { player?.dispose(); setWebgl(false); setPlaying(false); setPlayerReady(false) }
    }).catch(() => live && setWebgl(false))
    return () => { live = false; playerRef.current?.dispose(); playerRef.current = null }
  }, [scene])
  const move = next => { const value = (next + config.steps.length) % config.steps.length; setIndex(value); playerRef.current?.setStep(value) }
  const toggle = () => { const next = !playing; setPlaying(next); playerRef.current?.setPlaying(next) }
  const active = config.steps[index]
  return <div className="scene-intro-backdrop" onMouseDown={event => { if (event.target === event.currentTarget) onClose() }}>
    <section className="scene-intro-dialog" role="dialog" aria-modal="true" aria-label={`${title}场景介绍`} onMouseDown={event => event.stopPropagation()}>
      <header className="scene-intro-header"><div className="scene-intro-heading"><b>🎬 {title} · 场景介绍</b></div><span className="scene-intro-count">{index + 1} / {config.steps.length}</span><button type="button" className="scene-intro-close" aria-label="关闭场景介绍" onClick={onClose}>×</button></header>
      <div className="scene-intro-viewport">{REDUCED ? <div className="scene-intro-static" aria-label="静态分步图解"><div className="scene-intro-static-icon"><span>◉</span><i /><span>◈</span><i /><span>●</span></div><strong>{active.title}</strong><span>{active.caption}</span><small>已按减少动态效果偏好显示分步图解</small></div> : webgl ? <canvas ref={canvasRef} aria-label={`${title}三维讲解画面`} /> : <div className="scene-intro-no-webgl"><strong>本设备无法显示三维画面</strong><span>可继续通过下方分镜阅读场景流程</span></div>}</div>
      <div className="scene-intro-caption" aria-live="polite"><b>{active.title}</b><span>{active.caption}</span></div>
      <nav className="scene-intro-controls" aria-label="场景介绍播放控制"><button type="button" onClick={() => move(index - 1)}>上一步</button><button type="button" aria-pressed={playing} disabled={!playerReady || REDUCED} title={REDUCED ? '减少动态效果偏好已启用' : !playerReady ? '三维画面无法播放' : undefined} onClick={toggle}>{playing ? '暂停' : '播放'}</button><div className="scene-intro-dots">{config.steps.map((item, i) => <button type="button" key={item.title} className="scene-intro-dot" aria-label={`第 ${i + 1} 步：${item.title}`} aria-current={i === index ? 'step' : undefined} onClick={() => move(i)} />)}</div><button type="button" onClick={() => move(index + 1)}>下一步</button></nav>
    </section>
  </div>
}
