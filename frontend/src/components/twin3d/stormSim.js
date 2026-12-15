import { useEffect, useMemo, useState } from 'react'

export const STORM_PRESETS = [
  { key: 'clear', label: '晴天基准', rainMmH: 0, durationH: 0 },
  { key: 'light', label: '小雨', rainMmH: 5, durationH: 1.0 },
  { key: 'moderate', label: '中雨', rainMmH: 18, durationH: 1.5 },
  { key: 'heavy', label: '大雨', rainMmH: 35, durationH: 2.5 },
  { key: 'storm', label: '暴雨', rainMmH: 55, durationH: 3.5 },
  { key: 'extreme', label: '特大暴雨', rainMmH: 90, durationH: 4.5 },
]

const STORAGE_KEY = 'sw-platform:storm-sim:v1'
const LEGACY_KEY = 'sw_storm_sim'
const EVENT_NAME = 'sw-platform:storm-sim-change'
const LEGACY_EVENT = 'sw:storm-change'
const MAX_DURATION_H = 6
const clamp = (value, min, max) => Math.min(max, Math.max(min, value))
const finite = (value, fallback) => Number.isFinite(Number(value)) ? Number(value) : fallback

function presetFor(rainMmH, durationH) {
  return STORM_PRESETS.find(preset => preset.rainMmH === rainMmH && preset.durationH === durationH)?.key || 'custom'
}

function normalizeState(value = {}) {
  const rainMmH = clamp(finite(value.rainMmH, 0), 0, 100)
  const durationH = clamp(finite(value.durationH, 0), 0, MAX_DURATION_H)
  const match = presetFor(rainMmH, durationH)
  return { preset: match === 'custom' ? (typeof value.preset === 'string' ? value.preset : 'custom') : match, rainMmH, durationH, playing: Boolean(value.playing) }
}

function readStoredState() {
  try {
    if (typeof sessionStorage === 'undefined') return null
    const stored = sessionStorage.getItem(STORAGE_KEY) || sessionStorage.getItem(LEGACY_KEY)
    return stored ? normalizeState(JSON.parse(stored)) : null
  } catch { return null }
}

let stormState = readStoredState() || normalizeState()
const listeners = new Set()
let playTimer = null

function syncPlayTimer() {
  if (!stormState.playing) {
    if (playTimer !== null) clearInterval(playTimer)
    playTimer = null
    return
  }
  if (playTimer !== null) return
  playTimer = setInterval(() => {
    const current = getStormState()
    const durationH = current.durationH >= MAX_DURATION_H ? 0 : Math.min(MAX_DURATION_H, current.durationH + 0.05)
    publishState({ ...current, durationH, preset: presetFor(current.rainMmH, durationH) })
  }, 250)
}

function publishState(nextState) {
  stormState = normalizeState(nextState)
  const label = STORM_PRESETS.find(item => item.key === stormState.preset)?.label || (stormState.rainMmH >= 70 ? '特大暴雨' : stormState.rainMmH >= 35 ? '大暴雨' : stormState.rainMmH >= 8 ? '中雨' : '晴天基准')
  const payload = { ...stormState, label }
  try {
    if (typeof sessionStorage !== 'undefined') {
      const json = JSON.stringify(payload)
      sessionStorage.setItem(STORAGE_KEY, json)
      sessionStorage.setItem(LEGACY_KEY, json)
    }
  } catch { /* storage can be disabled */ }
  syncPlayTimer()
  if (typeof window !== 'undefined') {
    window.dispatchEvent(new CustomEvent(EVENT_NAME, { detail: stormState }))
    window.dispatchEvent(new CustomEvent(LEGACY_EVENT, { detail: payload }))
  } else listeners.forEach(listener => listener(stormState))
  return stormState
}

function subscribe(listener) {
  listeners.add(listener)
  if (typeof window === 'undefined') return () => listeners.delete(listener)
  const onExternalChange = event => {
    const incoming = event.detail || readStoredState()
    if (incoming) { stormState = normalizeState(incoming); listener(stormState) }
  }
  window.addEventListener(EVENT_NAME, onExternalChange)
  return () => { listeners.delete(listener); window.removeEventListener(EVENT_NAME, onExternalChange) }
}

export function computeHydraulics({ rainMmH = 0, durationH = 0 } = {}) {
  const rain = clamp(finite(rainMmH, 0), 0, 100)
  const hours = clamp(finite(durationH, 0), 0, MAX_DURATION_H)
  const rainIntensity = clamp(rain / 100, 0, 1)
  // Runoff responds nonlinearly to rainfall and accumulates with a short catchment lag.
  const stormLoad = Math.pow(rainIntensity, 1.18)
  const lag = 1 - Math.exp(-hours / 1.35)
  const durationTail = clamp(hours / 4.5, 0, 1)
  const runoff = clamp(stormLoad * (0.28 + 0.72 * lag) * (0.88 + 0.12 * durationTail), 0, 1)
  const skyDarkness = clamp(0.04 + 0.92 * Math.pow(rainIntensity, 0.72), 0, 1)
  const windSpeed = clamp(1.8 + 18 * Math.pow(rainIntensity, 0.82) + 2.2 * runoff, 0, 25)
  const pipeFill = clamp(0.32 + 0.73 * runoff, 0.32, 1.05)
  const pressureKpa = clamp(8 + 157 * Math.pow(runoff, 1.12), 8, 165)
  const manholeSurge = clamp(Math.pow(Math.max(0, (pipeFill - 0.72) / 0.33), 1.35), 0, 1)
  const surchargeRisk = pipeFill >= 0.99 ? 'critical' : pipeFill >= 0.82 ? 'high' : pipeFill >= 0.62 ? 'warn' : 'normal'
  const wetwellRiseM = clamp(3.6 * Math.pow(runoff, 0.92), 0, 3.6)
  const activePumpRatio = clamp(0.25 + 0.75 * Math.pow(runoff, 0.68), 0.25, 1)
  const loadPct = clamp(35 + 65 * Math.pow(runoff, 0.78), 35, 100)
  const storageFillPct = clamp(10 + 88 * Math.pow(runoff, 0.9), 10, 98)
  const riverBackwaterM = clamp(2.4 * Math.pow(runoff, 1.15), 0, 2.4)
  const weatherTier = rain === 0 ? 'clear' : rain <= 10 ? 'light' : rain <= 26 ? 'moderate' : rain <= 44 ? 'heavy' : rain <= 70 ? 'storm' : 'extreme'
  const wetness = clamp(0.08 + 0.92 * Math.pow(runoff, 0.58), 0, 1)
  const cloudCover = clamp(0.04 + 0.96 * Math.pow(rainIntensity, 0.62), 0, 1)
  const turbidityStorm = Math.pow(rainIntensity, 0.92) * (0.45 + 0.55 * lag)
  const underpassDepthCm = clamp(88 * Math.pow(Math.max(0, (runoff - 0.28) / 0.72), 1.15), 0, 88)
  return {
    rainIntensity, skyDarkness, windSpeed,
    pipe: { fillRatio: pipeFill, pressureKpa, flowSpeedMult: clamp(1 + 1.8 * Math.pow(runoff, 0.78), 1, 2.8), manholeSurge, surchargeRisk },
    pump: { wetwellRiseM, activePumpRatio, loadPct, storageFillPct, overflowRisk: storageFillPct >= 88 },
    flood: { underpassDepthCm, pumpTruckPower: clamp(Math.max(0, (underpassDepthCm - 8) / 80), 0, 1), csoPlumeIntensity: clamp(0.1 + 0.9 * Math.pow(runoff, 0.84), 0.1, 1), riverBackwaterM },
    dispatch: { plantLoadBoostPct: clamp(42 * Math.pow(runoff, 0.88), 0, 42), transferActive: runoff >= 0.48 },
    hydro: { reservoirInflowMult: clamp(1 + 3.5 * Math.pow(runoff, 1.05), 1, 4.5), gateOpenSuggest: clamp(0.05 + 0.9 * Math.pow(runoff, 0.82), 0.05, 0.95) },
    weatherTier, wetness, cloudCover,
    wwtp: { inflowBoostPct: rain === 0 ? 0 : clamp(18 + 165 * Math.pow(runoff, 0.9), 18, 183), wetwellLevelM: clamp(2.2 + 2.8 * runoff, 2.2, 5), bypassRisk: clamp(Math.pow(Math.max(0, (runoff - 0.52) / 0.48), 1.35), 0, 1), aerationBoostPct: rain === 0 ? 0 : clamp(8 + 42 * runoff, 8, 50) },
    supply: { rawTurbidityNtu: clamp(8 + 132 * turbidityStorm, 8, 140), coagulantFactor: clamp(1 + 4.8 * turbidityStorm, 1, 5.8), backwashFreqMult: clamp(1 + 3.2 * turbidityStorm, 1, 4.2) },
    rural: { runoffMult: clamp(1 + 5.5 * runoff, 1, 6.5), tankLevelPct: clamp(28 + 68 * Math.pow(runoff, 0.78), 28, 96), wetlandRiseM: clamp(1.4 * Math.pow(runoff, 0.9), 0, 1.4) },
    levee: { riverRiseM: clamp(2.8 * Math.pow(runoff, 1.08), 0, 2.8), seepageRiseRatio: clamp(1 + 2.8 * runoff, 1, 3.8), pipingRisk: clamp(Math.pow(Math.max(0, (runoff - 0.68) / 0.32), 1.2), 0, 1) },
  }
}

export function getStormState() {
  const stored = readStoredState()
  if (stored) stormState = stored
  return { ...stormState }
}

export function setStormPreset(key) {
  const preset = STORM_PRESETS.find(item => item.key === key)
  return preset ? publishState({ ...stormState, ...preset }) : getStormState()
}

export function setStormParams(patch = {}) {
  const next = { ...stormState, ...patch }
  if ('rainMmH' in patch || 'durationH' in patch) next.preset = presetFor(clamp(finite(next.rainMmH, 0), 0, 100), clamp(finite(next.durationH, 0), 0, MAX_DURATION_H))
  return publishState(next)
}

export function useStormSim() {
  const [state, setState] = useState(getStormState)
  useEffect(() => subscribe(setState), [])
  const hydraulics = useMemo(() => computeHydraulics(state), [state.rainMmH, state.durationH])
  return { state, hydraulics, setPreset: setStormPreset, setParams: setStormParams, togglePlay: () => setStormParams({ playing: !getStormState().playing }) }
}
