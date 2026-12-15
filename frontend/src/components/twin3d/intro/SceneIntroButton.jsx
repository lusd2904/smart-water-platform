import React, { lazy, Suspense, useCallback, useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { findTourViewport } from './liveTour.js'
import './intro.css'

const SceneIntroModal = lazy(() => import('./SceneIntroModal.jsx'))

export default function SceneIntroButton({ scene, engine }) {
  const [open, setOpen] = useState(false)
  const trigger = useRef(null), viewport = useRef(null), openRef = useRef(false)
  const close = useCallback(() => {
    openRef.current = false
    setOpen(false)
    if (trigger.current?.isConnected) trigger.current.focus({ preventScroll: true })
  }, [])
  const show = () => {
    if (openRef.current) return
    viewport.current = findTourViewport(trigger.current)
    openRef.current = true
    setOpen(true)
  }
  useEffect(() => { if (openRef.current) close() }, [scene, close])
  useEffect(() => {
    if (!open) return undefined
    const key = event => { if (event.key === 'Escape') close() }
    document.addEventListener('keydown', key)
    return () => document.removeEventListener('keydown', key)
  }, [open, close])

  return <><button ref={trigger} type="button" className="scene-intro-button" data-blockers="" aria-expanded={open} onClick={show}>🎬 场景介绍</button>{open && createPortal(
    <Suspense fallback={<div className="scene-intro-loading" data-blockers="" role="status"><span>工程导览准备中…</span><button type="button" aria-label="关闭场景介绍" onClick={close}>退出导览</button></div>}>
      <SceneIntroModal scene={scene} engine={engine} viewport={viewport.current} onClose={close} />
    </Suspense>, document.body)}
  </>
}
