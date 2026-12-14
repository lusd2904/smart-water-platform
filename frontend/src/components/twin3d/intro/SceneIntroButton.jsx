import React, { lazy, Suspense, useCallback, useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import './intro.css'
import { setIntroActive } from './introPause.js'

const SceneIntroModal = lazy(() => import('./SceneIntroModal.jsx'))

export default function SceneIntroButton({ scene }) {
  const [open, setOpen] = useState(false)
  const openRef = useRef(false)
  const close = useCallback(() => {
    if (!openRef.current) return
    openRef.current = false
    setIntroActive(false)
    setOpen(false)
  }, [])
  const show = () => {
    if (openRef.current) return
    openRef.current = true
    setIntroActive(true)
    setOpen(true)
  }
  useEffect(() => () => {
    if (openRef.current) setIntroActive(false)
  }, [])
  useEffect(() => {
    if (!open) return undefined
    const onKeyDown = event => { if (event.key === 'Escape') close() }
    document.addEventListener('keydown', onKeyDown)
    return () => document.removeEventListener('keydown', onKeyDown)
  }, [open, close])

  return <><button type="button" className="scene-intro-button" onClick={show}>🎬 场景介绍</button>{open && createPortal(
    <Suspense fallback={<div className="scene-intro-loading" role="status" onMouseDown={event => { if (event.target === event.currentTarget) close() }}><span>场景讲解准备中…</span><button type="button" aria-label="关闭场景介绍" onClick={close}>×</button></div>}>
      <SceneIntroModal scene={scene} onClose={close} />
    </Suspense>, document.body)}
  </>
}
