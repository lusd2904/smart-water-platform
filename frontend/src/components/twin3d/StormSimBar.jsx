import React, { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { STORM_PRESETS, useStormSim } from './stormSim.js'
import './stormSim.css'

const HUD_STYLE_ID = 't29-storm-sim-hud-css'
const HUD_STYLE_TEXT = `
.storm-sim-bar {
  width: min(920px, calc(100% - 32px));
  padding: 7px 12px 6px;
  border: 1px solid var(--hud-border, rgba(148, 195, 240, 0.24));
  border-radius: var(--hud-radius, 12px);
  background: var(--hud-glass-grad, linear-gradient(158deg, rgba(8, 22, 44, 0.9) 0%, rgba(5, 14, 30, 0.84) 55%, rgba(7, 19, 38, 0.88) 100%));
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.1), 0 10px 28px rgba(2, 8, 20, 0.42);
  backdrop-filter: blur(18px) saturate(135%);
  -webkit-backdrop-filter: blur(18px) saturate(135%);
  font: 11.5px/1.35 var(--font-sans, "PingFang SC", sans-serif);
}
.storm-sim-bar.is-hud-floating {
  bottom: calc(10px + var(--hud-copilot-safe-h, 60px));
}
.storm-sim-bar .storm-sim-main {
  gap: 8px;
}
.storm-sim-bar .storm-sim-title {
  gap: 6px;
  font-size: 12px;
  color: var(--hud-t2, #dbeafe);
}
.storm-sim-bar .storm-sim-presets {
  gap: 4px;
}
.storm-sim-bar .storm-sim-preset,
.storm-sim-bar .storm-sim-play,
.storm-sim-toggle {
  height: 25px;
  padding: 0 9px;
  border: 1px solid rgba(148, 195, 240, 0.2);
  border-radius: 7px;
  font: inherit;
  font-size: 11px;
  white-space: nowrap;
  cursor: pointer;
  transition: border-color 0.15s ease, background 0.15s ease, color 0.15s ease;
}
.storm-sim-toggle {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  flex: 0 0 auto;
  color: #bae6fd;
  background: rgba(12, 33, 60, 0.72);
}
.storm-sim-toggle:hover {
  color: #fff;
  border-color: rgba(56, 189, 248, 0.55);
  background: rgba(16, 52, 92, 0.72);
}
.storm-sim-bar .storm-sim-controls {
  gap: 12px;
  margin-top: 6px;
  padding-top: 6px;
  border-top: 1px solid rgba(148, 195, 240, 0.12);
  flex-wrap: wrap;
}
.storm-sim-bar .storm-sim-rain {
  display: flex;
  align-items: center;
  gap: 8px;
  flex: 1 1 200px;
  min-width: 145px;
}
.storm-sim-bar .storm-sim-rain input {
  margin-top: 0;
  min-width: 56px;
}
.storm-sim-bar .storm-sim-duration strong {
  font-size: 15px;
}
.storm-sim-bar .storm-sim-metrics {
  gap: 12px;
  margin-left: 0;
}
.storm-sim-bar .storm-sim-metric {
  flex-direction: row;
  align-items: baseline;
  gap: 5px;
  min-width: 0;
}
.storm-sim-bar .storm-sim-footnote {
  margin-top: 0;
  margin-left: auto;
  font-size: 10px;
  color: var(--hud-t3, #9ab5d1);
  white-space: nowrap;
}
.storm-sim-bar.is-compact {
  width: min(880px, calc(100% - 24px));
  min-height: 52px;
  gap: 3px;
  padding: 5px 10px;
}
.storm-sim-bar.is-compact .storm-sim-preset,
.storm-sim-bar.is-compact .storm-sim-play,
.storm-sim-bar.is-compact .storm-sim-toggle {
  height: 22px;
  padding: 0 7px;
  font-size: 10.5px;
}
.storm-sim-bar.is-compact .storm-sim-controls {
  margin-top: 2px;
  padding-top: 3px;
  border-top: 1px solid rgba(148, 195, 240, 0.1);
}
.storm-sim-bar.is-compact .storm-sim-footnote {
  display: none;
}
.storm-sim-bar.is-collapsed {
  display: inline-flex !important;
  align-items: center;
  gap: 8px;
  width: fit-content !important;
  min-width: 0 !important;
  max-width: calc(100% - 24px) !important;
  height: 34px !important;
  min-height: 34px !important;
  max-height: 34px !important;
  padding: 0 8px 0 11px !important;
  border-radius: 999px !important;
  overflow: hidden;
}
.storm-sim-bar.is-collapsed .storm-sim-main {
  width: auto;
  min-width: 0;
  flex-wrap: nowrap !important;
  gap: 7px;
}
.storm-sim-capsule-meta {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  color: #bae6fd;
  font-size: 11px;
  font-family: var(--font-num, ui-monospace, monospace);
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}
.storm-sim-capsule-tier {
  color: var(--hud-t1, #f8fafc);
  font-family: var(--font-sans, sans-serif);
  font-weight: 600;
}
.storm-sim-bar.is-collapsed .storm-sim-play {
  height: 24px;
  padding: 0 8px;
  border-radius: 999px;
  font-size: 10.5px;
}
.storm-sim-bar.is-collapsed .storm-sim-toggle {
  height: 24px;
  padding: 0 8px;
  border-radius: 999px;
}
@media (max-width: 760px) {
  .storm-sim-bar.is-hud-floating {
    bottom: calc(8px + var(--hud-copilot-safe-h, 60px)) !important;
  }
  .storm-sim-bar .storm-sim-footnote {
    margin-left: 0;
    white-space: normal;
  }
}
@media (prefers-reduced-motion: reduce) {
  .storm-sim-toggle {
    transition: none;
  }
}
`

function ensureStormHudStyles() {
  if (typeof document === 'undefined') return
  if (document.getElementById(HUD_STYLE_ID)) return
  const style = document.createElement('style')
  style.id = HUD_STYLE_ID
  style.textContent = HUD_STYLE_TEXT
  document.head.appendChild(style)
}

const scopeMetrics = {
  network: [
    { label: '管网充盈度', value: h => Math.round(h.pipe.fillRatio * 100) + '%' },
    { label: '管网压力', value: h => Math.round(h.pipe.pressureKpa) + ' kPa' },
  ],
  pump: [
    { label: '前池抬升', value: h => h.pump.wetwellRiseM.toFixed(2) + ' m' },
    { label: '建议开泵', value: h => Math.round(h.pump.activePumpRatio * 100) + '%' },
  ],
  flood: [
    { label: '立交积水', value: h => Math.round(h.flood.underpassDepthCm) + ' cm' },
    { label: '外江顶托', value: h => h.flood.riverBackwaterM.toFixed(2) + ' m' },
  ],
  dispatch: [
    { label: '厂进水增幅', value: h => '+' + Math.round(h.dispatch.plantLoadBoostPct) + '%' },
    { label: '跨厂调水', value: h => h.dispatch.transferActive ? '已激活' : '待命' },
  ],
  hydro: [
    { label: '入库洪峰', value: h => h.hydro.reservoirInflowMult.toFixed(2) + '×' },
    { label: '建议闸门', value: h => Math.round(h.hydro.gateOpenSuggest * 100) + '%' },
  ],
  city: [
    { label: '立交积水', value: h => Math.round(h.flood.underpassDepthCm) + ' cm' },
    { label: '入库洪峰', value: h => h.hydro.reservoirInflowMult.toFixed(2) + '×' },
  ],
  wwtp: [
    { label: '进水增幅', value: h => '+' + Math.round(h.wwtp.inflowBoostPct) + '%' },
    { label: '超越风险', value: h => Math.round(h.wwtp.bypassRisk * 100) + '%' },
  ],
  supply: [
    { label: '原水浊度', value: h => Math.round(h.supply.rawTurbidityNtu) + ' NTU' },
    { label: '混凝倍数', value: h => h.supply.coagulantFactor.toFixed(1) + '×' },
  ],
  rural: [
    { label: '径流倍数', value: h => h.rural.runoffMult.toFixed(1) + '×' },
    { label: '湿地抬升', value: h => h.rural.wetlandRiseM.toFixed(2) + ' m' },
  ],
  gate: [
    { label: '建议闸门', value: h => Math.round(h.hydro.gateOpenSuggest * 100) + '%' },
    { label: '入库洪峰', value: h => h.hydro.reservoirInflowMult.toFixed(2) + '×' },
  ],
  levee: [
    { label: '河位抬升', value: h => h.levee.riverRiseM.toFixed(2) + ' m' },
    { label: '管涌风险', value: h => Math.round(h.levee.pipingRisk * 100) + '%' },
  ],
  quality: [
    { label: '原水浊度', value: h => Math.round(h.supply.rawTurbidityNtu) + ' NTU' },
    { label: '反冲加速', value: h => h.supply.backwashFreqMult.toFixed(1) + '×' },
  ],
  dma: [
    { label: '管网压力', value: h => Math.round(h.pipe.pressureKpa) + ' kPa' },
    { label: '管网充盈度', value: h => Math.round(h.pipe.fillRatio * 100) + '%' },
  ],
}

export function StormSimBar({ scope = 'flood', compact = false, defaultCollapsed = false, className = '' }) {
  const { state, hydraulics, setPreset, setParams, togglePlay } = useStormSim()
  const [collapsed, setCollapsed] = useState(() => Boolean(defaultCollapsed) && !(Number(state?.rainMmH) > 0))
  const [userToggled, setUserToggled] = useState(false)
  const [isFloating, setIsFloating] = useState(false)
  const barRef = useRef(null)
  const metrics = scopeMetrics[scope] || scopeMetrics.flood
  const activePreset = STORM_PRESETS.find(preset => preset.key === state.preset)
  const presetLabel = activePreset?.label || (state.rainMmH >= 70 ? '特大暴雨' : state.rainMmH >= 35 ? '暴雨' : state.rainMmH >= 8 ? '中雨' : state.rainMmH > 0 ? '小雨' : '晴天基准')

  useEffect(() => {
    if (!defaultCollapsed || userToggled) return
    setCollapsed(!(Number(state?.rainMmH) > 0 || state?.playing))
  }, [defaultCollapsed, userToggled, state?.rainMmH, state?.playing])

  useEffect(() => {
    ensureStormHudStyles()
  }, [])

  useLayoutEffect(() => {
    const el = barRef.current
    if (!el || typeof window === 'undefined') return undefined
    const checkPosition = () => {
      const cs = window.getComputedStyle(el)
      const pos = cs.position
      if (pos !== 'absolute' && pos !== 'fixed') {
        setIsFloating(false)
        return
      }
      const rootSafe = Number.parseFloat(window.getComputedStyle(document.documentElement).getPropertyValue('--hud-copilot-safe-h'))
      const safeH = Number.isFinite(rootSafe) && rootSafe > 0 ? rootSafe : 60
      const curBottom = Number.parseFloat(cs.bottom)
      setIsFloating(!Number.isFinite(curBottom) || curBottom < safeH + 10)
    }
    checkPosition()
    window.addEventListener('resize', checkPosition)
    return () => window.removeEventListener('resize', checkPosition)
  }, [compact, collapsed, className])

  const barClass =
    'storm-sim-bar' +
    (compact ? ' is-compact' : '') +
    (collapsed ? ' is-collapsed' : '') +
    (isFloating ? ' is-hud-floating' : '') +
    (className ? ' ' + className : '')

  return (
    <section
      ref={barRef}
      className={barClass}
      aria-label="本地暴雨一体化推演控制"
      data-weather-tier={hydraulics.weatherTier}
      data-collapsed={collapsed ? 'true' : 'false'}
      title="本地暴雨一体化推演（非现场远控）"
    >
      <div className="storm-sim-main">
        <div className="storm-sim-title"><span className="storm-sim-live" aria-hidden="true" /><span>暴雨情景</span></div>
        {collapsed ? (
          <div className="storm-sim-capsule-meta">
            <span className="storm-sim-capsule-tier">{presetLabel}</span>
            <span>· {Math.round(state.rainMmH)} mm/h</span>
          </div>
        ) : (
          <div className="storm-sim-presets" role="group" aria-label="暴雨情景预设">
            {STORM_PRESETS.map(preset => (
              <button className={'storm-sim-preset storm-sim-tier-' + preset.key + (state.preset === preset.key ? ' is-active' : '')} type="button" key={preset.key} aria-pressed={state.preset === preset.key} onClick={() => setPreset(preset.key)} title={preset.rainMmH + ' mm/h · ' + preset.durationH.toFixed(1) + ' h'}>{preset.label}</button>
            ))}
          </div>
        )}
        <button className={'storm-sim-play' + (state.playing ? ' is-playing' : '')} type="button" onClick={togglePlay} aria-pressed={state.playing} aria-label={state.playing ? '暂停演进' : '自动演进'}>
          <span aria-hidden="true">{state.playing ? 'Ⅱ' : '▶'}</span>{collapsed ? (state.playing ? '暂停' : '演进') : (state.playing ? '暂停演进' : '自动演进')}
        </button>
        <button
          type="button"
          className="storm-sim-toggle"
          aria-expanded={!collapsed}
          aria-label={collapsed ? '展开暴雨推演条' : '收起暴雨推演条'}
          title={collapsed ? '展开暴雨推演控制' : '收起为小胶囊'}
          onClick={() => { setUserToggled(true); setCollapsed(prev => !prev) }}
        >
          <span aria-hidden="true">{collapsed ? '▴' : '▾'}</span>
          <span>{collapsed ? '展开' : '收起'}</span>
        </button>
      </div>
      {!collapsed && (
        <div className="storm-sim-controls">
          <label className="storm-sim-rain">
            <span className="storm-sim-control-label">降雨量 <strong>{Math.round(state.rainMmH)}</strong> <small>mm/h</small></span>
            <input type="range" min="0" max="100" step="1" value={state.rainMmH} aria-label="降雨量 mm/h" onChange={event => setParams({ rainMmH: Number(event.target.value) })} />
          </label>
          <div className="storm-sim-duration" aria-label={'降雨历时 ' + state.durationH.toFixed(1) + ' 小时'}><span>历时</span><strong>{state.durationH.toFixed(1)}</strong><small>/ 6.0 h</small></div>
          <div className="storm-sim-metrics" aria-live="polite">{metrics.map(metric => <div className="storm-sim-metric" key={metric.label}><span>{metric.label}</span><strong>{metric.value(hydraulics)}</strong></div>)}</div>
          <div className="storm-sim-footnote">本地暴雨一体化推演（非现场远控）</div>
        </div>
      )}
    </section>
  )
}

export default StormSimBar
