import React, { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { STORM_PRESETS, useStormSim } from './stormSim.js'
import './weatherBadge.css'

const WEATHER_HUD_STYLE_ID = 't29-weather-badge-hud-css'
const WEATHER_HUD_STYLE_TEXT = `
.weather-badge {
  color: var(--hud-t1, #f8fafc);
  font: 12px/1.35 var(--font-sans, "PingFang SC", sans-serif);
  color-scheme: dark;
}
.weather-badge-trigger,
.weather-badge-popover {
  border: 1px solid var(--hud-border, rgba(148, 195, 240, 0.28));
  background: var(--hud-glass-grad, linear-gradient(158deg, rgba(8, 22, 44, 0.92) 0%, rgba(5, 14, 30, 0.88) 55%, rgba(7, 19, 38, 0.9) 100%));
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.1), 0 10px 28px rgba(2, 8, 20, 0.44);
  backdrop-filter: blur(18px) saturate(135%);
  -webkit-backdrop-filter: blur(18px) saturate(135%);
}
.weather-badge-trigger {
  height: 34px;
  min-height: 34px;
  max-height: 34px;
  box-sizing: border-box;
  padding: 0 11px;
  line-height: 1;
}
.weather-badge-rain {
  font-family: var(--font-num, ui-monospace, SFMono-Regular, Menlo, monospace);
  font-variant-numeric: tabular-nums;
}
.weather-badge-popover {
  width: min(312px, calc(100vw - 24px));
  max-width: calc(100vw - 24px);
  max-height: calc(100dvh - 108px);
  overflow-y: auto;
  box-sizing: border-box;
  padding: 12px;
  border-radius: var(--hud-radius, 12px);
}
.weather-badge-control strong {
  font-family: var(--font-num, ui-monospace, SFMono-Regular, Menlo, monospace);
  font-variant-numeric: tabular-nums;
}
@media (prefers-color-scheme: light) {
  .weather-badge { color: var(--hud-t1, #f8fafc); color-scheme: dark; }
  .weather-badge-trigger,
  .weather-badge-popover {
    border-color: var(--hud-border, rgba(148, 195, 240, 0.28));
    background: var(--hud-glass-grad, linear-gradient(158deg, rgba(8, 22, 44, 0.92) 0%, rgba(5, 14, 30, 0.88) 55%, rgba(7, 19, 38, 0.9) 100%));
    box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.1), 0 10px 28px rgba(2, 8, 20, 0.44);
  }
  .weather-badge-trigger:hover, .weather-badge-trigger[aria-expanded="true"] {
    border-color: rgba(103, 220, 255, 0.6);
    background: linear-gradient(145deg, rgba(17, 55, 78, 0.97), rgba(8, 28, 45, 0.96));
  }
  .weather-badge-rain { color: #a9e9ff; }
  .weather-badge-rain small, .weather-badge-chevron { color: #8bb5d2; }
  .weather-badge-header strong { color: #edf8ff; }
  .weather-badge-header > div > span, .weather-badge-control > span:first-child { color: #9bb5c8; }
  .weather-badge-theme, .weather-badge-play { border-color: rgba(139, 186, 218, 0.2); color: #cee8f7; background: rgba(26, 56, 78, 0.7); }
  .weather-badge-preset { border-color: rgba(129, 175, 207, 0.16); color: #abc4d5; background: rgba(13, 33, 52, 0.65); }
  .weather-badge-preset small, .weather-badge-range-scale { color: #718fa6; }
  .weather-badge-preset:hover, .weather-badge-preset.is-active { border-color: rgba(63, 203, 236, 0.5); color: #effbff; background: rgba(15, 101, 127, 0.35); }
  .weather-badge-control strong { color: #e5f7ff; }
  .weather-badge-control strong small { color: #86a3b8; }
  .weather-badge-play { border-color: rgba(64, 203, 191, 0.24); color: #dbfffa; background: rgba(10, 70, 75, 0.45); }
}
`

function ensureWeatherHudStyles() {
  if (typeof document === 'undefined') return
  if (document.getElementById(WEATHER_HUD_STYLE_ID)) return
  const style = document.createElement('style')
  style.id = WEATHER_HUD_STYLE_ID
  style.textContent = WEATHER_HUD_STYLE_TEXT
  document.head.appendChild(style)
}

const WEATHER_PRESETS = [
  { key: 'clear', label: '晴天', icon: '☀', rainMmH: 0, durationH: 0 },
  { key: 'light', label: '小雨', icon: '🌦', rainMmH: 5, durationH: 0.5 },
  { key: 'moderate', label: '中雨', icon: '🌧', rainMmH: 18, durationH: 1.5 },
  { key: 'heavy', label: '大雨', icon: '🌧', rainMmH: 35, durationH: 2.5 },
  { key: 'storm', label: '暴雨', icon: '⛈', rainMmH: 55, durationH: 3.5 },
  { key: 'extreme', label: '特大暴雨', icon: '⛈', rainMmH: 90, durationH: 4.5 },
]

const THEME_STORAGE_KEY = 'sw-platform:twin3d-theme:v1'
const THEME_EVENT = 'sw:twin3d-theme'
const clamp = (value, min, max) => Math.min(max, Math.max(min, Number(value) || 0))

function readTheme() {
  try {
    return sessionStorage.getItem(THEME_STORAGE_KEY) === 'night' ? 'night' : 'day'
  } catch { return 'day' }
}

function getWeatherPreset(rainMmH) {
  const rain = Number(rainMmH) || 0
  return WEATHER_PRESETS.reduce((closest, preset) => (
    Math.abs(preset.rainMmH - rain) < Math.abs(closest.rainMmH - rain) ? preset : closest
  ), WEATHER_PRESETS[0])
}

export function WeatherBadge({ showThemeToggle = true, className = '' }) {
  const { state, setPreset, setParams, togglePlay } = useStormSim()
  const [open, setOpen] = useState(false)
  const [theme, setTheme] = useState(readTheme)
  const [popoverShift, setPopoverShift] = useState({ dx: 0, dy: 0, maxHeight: undefined })
  const rootRef = useRef(null)
  const popoverRef = useRef(null)
  const appliedShiftRef = useRef({ dxScreen: 0, dyScreen: 0 })
  const currentPreset = getWeatherPreset(state.rainMmH)
  const rainValue = clamp(state.rainMmH, 0, 100)
  const durationValue = clamp(state.durationH, 0, 6)

  useEffect(() => {
    ensureWeatherHudStyles()
  }, [])

  useEffect(() => {
    const onPointerDown = event => {
      if (rootRef.current && !rootRef.current.contains(event.target)) setOpen(false)
    }
    const onKeyDown = event => {
      if (event.key === 'Escape') setOpen(false)
    }
    document.addEventListener('pointerdown', onPointerDown)
    document.addEventListener('keydown', onKeyDown)
    return () => {
      document.removeEventListener('pointerdown', onPointerDown)
      document.removeEventListener('keydown', onKeyDown)
    }
  }, [])

  useEffect(() => {
    const onThemeChange = event => {
      const nextTheme = event.detail?.theme
      if (nextTheme === 'day' || nextTheme === 'night') setTheme(nextTheme)
    }
    window.addEventListener(THEME_EVENT, onThemeChange)
    return () => window.removeEventListener(THEME_EVENT, onThemeChange)
  }, [])

  useLayoutEffect(() => {
    if (!open || typeof window === 'undefined') {
      appliedShiftRef.current = { dxScreen: 0, dyScreen: 0 }
      setPopoverShift({ dx: 0, dy: 0, maxHeight: undefined })
      return undefined
    }
    const adjustPopoverBounds = () => {
      const root = rootRef.current
      const pop = popoverRef.current
      if (!root || !pop) return
      const rootRect = root.getBoundingClientRect()
      const popRect = pop.getBoundingClientRect()
      const scaleX = root.offsetWidth > 0 ? rootRect.width / root.offsetWidth : 1
      const scaleY = root.offsetHeight > 0 ? rootRect.height / root.offsetHeight : 1
      const baseLeft = popRect.left - appliedShiftRef.current.dxScreen
      const baseRight = popRect.right - appliedShiftRef.current.dxScreen
      const baseTop = popRect.top - appliedShiftRef.current.dyScreen

      let navBottom = 0
      document.querySelectorAll('.topbar, .subnav').forEach(navEl => {
        const style = window.getComputedStyle(navEl)
        if (style.display === 'none' || style.visibility === 'hidden') return
        const rect = navEl.getBoundingClientRect()
        if (rect.height > 0 && rect.top < 160 && rect.bottom <= 220) {
          navBottom = Math.max(navBottom, rect.bottom)
        }
      })

      let dxScreen = 0
      const margin = 12
      if (baseRight > window.innerWidth - margin) {
        dxScreen = (window.innerWidth - margin) - baseRight
      }
      if (baseLeft + dxScreen < margin) {
        dxScreen = margin - baseLeft
      }

      let dyScreen = 0
      if (navBottom > 0 && baseTop < navBottom + 8) {
        dyScreen = (navBottom + 8) - baseTop
      }

      const maxHeight = Math.max(180, Math.floor((window.innerHeight - (baseTop + dyScreen) - 14) / (scaleY || 1)))
      const dx = Math.round(dxScreen / (scaleX || 1))
      const dy = Math.round(dyScreen / (scaleY || 1))
      appliedShiftRef.current = { dxScreen: dx * (scaleX || 1), dyScreen: dy * (scaleY || 1) }
      setPopoverShift(prev => (
        prev.dx === dx && prev.dy === dy && prev.maxHeight === maxHeight
          ? prev
          : { dx, dy, maxHeight }
      ))
    }

    adjustPopoverBounds()
    window.addEventListener('resize', adjustPopoverBounds)
    return () => window.removeEventListener('resize', adjustPopoverBounds)
  }, [open])

  const choosePreset = preset => {
    const compatible = STORM_PRESETS.find(item => item.rainMmH === preset.rainMmH && item.durationH === preset.durationH)
    if (compatible) setPreset(compatible.key)
    else setParams({ rainMmH: preset.rainMmH, durationH: preset.durationH, preset: preset.key })
  }

  const changeTheme = () => {
    const nextTheme = theme === 'day' ? 'night' : 'day'
    setTheme(nextTheme)
    try { sessionStorage.setItem(THEME_STORAGE_KEY, nextTheme) } catch { /* storage can be disabled */ }
    window.dispatchEvent(new CustomEvent(THEME_EVENT, { detail: { theme: nextTheme } }))
  }

  const popoverStyle = (popoverShift.dx || popoverShift.dy || popoverShift.maxHeight)
    ? {
        translate: (popoverShift.dx || popoverShift.dy) ? `${popoverShift.dx}px ${popoverShift.dy}px` : undefined,
        maxHeight: popoverShift.maxHeight ? `${popoverShift.maxHeight}px` : undefined,
      }
    : undefined

  return (
    <div className={'weather-badge' + (className ? ' ' + className : '')} ref={rootRef}>
      <button
        type="button"
        className="weather-badge-trigger"
        aria-expanded={open}
        aria-haspopup="dialog"
        aria-label={'全局天气推演：' + currentPreset.label + '，' + Math.round(rainValue) + ' mm/h'}
        onClick={() => setOpen(value => !value)}
      >
        <span className="weather-badge-icon" aria-hidden="true">{currentPreset.icon}</span>
        <span className="weather-badge-label">{currentPreset.label}</span>
        <span className="weather-badge-rain">{Math.round(rainValue)}<small>mm/h</small></span>
        <span className="weather-badge-chevron" aria-hidden="true">{open ? '⌃' : '⌄'}</span>
      </button>

      {open && (
        <section
          ref={popoverRef}
          className="weather-badge-popover"
          style={popoverStyle}
          role="dialog"
          aria-label="全局天气推演控制"
        >
          <header className="weather-badge-header">
            <div>
              <strong>全局天气推演</strong>
              <span>同步全站 3D 工况</span>
            </div>
            {showThemeToggle && (
              <button className="weather-badge-theme" type="button" onClick={changeTheme} aria-label={'切换为' + (theme === 'day' ? '夜景' : '日景')}>
                {theme === 'day' ? '☀ 日景' : '🌙 夜景'}
              </button>
            )}
          </header>

          <div className="weather-badge-presets" role="group" aria-label="天气预设">
            {WEATHER_PRESETS.map(preset => {
              const active = rainValue === preset.rainMmH
              return (
                <button
                  key={preset.key}
                  type="button"
                  className={'weather-badge-preset' + (active ? ' is-active' : '')}
                  aria-pressed={active}
                  onClick={() => choosePreset(preset)}
                >
                  <span aria-hidden="true">{preset.icon}</span>
                  <span>{preset.label}</span>
                  <small>{preset.rainMmH}</small>
                </button>
              )
            })}
          </div>

          <label className="weather-badge-control weather-badge-rain-control">
            <span><span>降雨强度</span><strong>{Math.round(rainValue)} <small>mm/h</small></strong></span>
            <input type="range" min="0" max="100" step="1" value={rainValue} aria-label="降雨强度 mm/h" onChange={event => setParams({ rainMmH: Number(event.target.value) })} />
            <span className="weather-badge-range-scale"><small>0</small><small>100 mm/h</small></span>
          </label>

          <label className="weather-badge-control weather-badge-duration-control">
            <span><span>降雨历时</span><strong>{durationValue.toFixed(1)} <small>h</small></strong></span>
            <input type="range" min="0" max="6" step="0.1" value={durationValue} aria-label="降雨历时 小时" onChange={event => setParams({ durationH: Number(event.target.value) })} />
            <span className="weather-badge-range-scale"><small>0 h</small><small>6 h</small></span>
          </label>

          <button className={'weather-badge-play' + (state.playing ? ' is-playing' : '')} type="button" onClick={togglePlay} aria-pressed={state.playing}>
            <span aria-hidden="true">{state.playing ? 'Ⅱ' : '▶'}</span>
            {state.playing ? '暂停自动演进' : '自动演进播放'}
          </button>
        </section>
      )}
    </div>
  )
}

export default WeatherBadge
