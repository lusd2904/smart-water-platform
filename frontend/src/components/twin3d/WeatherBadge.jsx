import React, { useEffect, useRef, useState } from 'react'
import { STORM_PRESETS, useStormSim } from './stormSim.js'
import './weatherBadge.css'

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
  const rootRef = useRef(null)
  const currentPreset = getWeatherPreset(state.rainMmH)
  const rainValue = clamp(state.rainMmH, 0, 100)
  const durationValue = clamp(state.durationH, 0, 6)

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
        <section className="weather-badge-popover" role="dialog" aria-label="全局天气推演控制">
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
