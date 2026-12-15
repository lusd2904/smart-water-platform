import React from 'react'
import { STORM_PRESETS, useStormSim } from './stormSim.js'
import './stormSim.css'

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

export function StormSimBar({ scope = 'flood', compact = false, className = '' }) {
  const { state, hydraulics, setPreset, setParams, togglePlay } = useStormSim()
  const metrics = scopeMetrics[scope] || scopeMetrics.flood
  const barClass = 'storm-sim-bar' + (compact ? ' is-compact' : '') + (className ? ' ' + className : '')
  return (
    <section className={barClass} aria-label="本地暴雨一体化推演控制" data-weather-tier={hydraulics.weatherTier} title="本地暴雨一体化推演（非现场远控）">
      <div className="storm-sim-main">
        <div className="storm-sim-title"><span className="storm-sim-live" aria-hidden="true" /><span>暴雨情景</span></div>
        <div className="storm-sim-presets" role="group" aria-label="暴雨情景预设">
          {STORM_PRESETS.map(preset => (
            <button className={'storm-sim-preset storm-sim-tier-' + preset.key + (state.preset === preset.key ? ' is-active' : '')} type="button" key={preset.key} aria-pressed={state.preset === preset.key} onClick={() => setPreset(preset.key)} title={preset.rainMmH + ' mm/h · ' + preset.durationH.toFixed(1) + ' h'}>{preset.label}</button>
          ))}
        </div>
        <button className={'storm-sim-play' + (state.playing ? ' is-playing' : '')} type="button" onClick={togglePlay} aria-pressed={state.playing}>
          <span aria-hidden="true">{state.playing ? 'Ⅱ' : '▶'}</span>{state.playing ? '暂停演进' : '自动演进'}
        </button>
      </div>
      <div className="storm-sim-controls">
        <label className="storm-sim-rain">
          <span className="storm-sim-control-label">降雨量 <strong>{Math.round(state.rainMmH)}</strong> <small>mm/h</small></span>
          <input type="range" min="0" max="100" step="1" value={state.rainMmH} aria-label="降雨量 mm/h" onChange={event => setParams({ rainMmH: Number(event.target.value) })} />
        </label>
        <div className="storm-sim-duration" aria-label={'降雨历时 ' + state.durationH.toFixed(1) + ' 小时'}><span>历时</span><strong>{state.durationH.toFixed(1)}</strong><small>/ 6.0 h</small></div>
        <div className="storm-sim-metrics" aria-live="polite">{metrics.map(metric => <div className="storm-sim-metric" key={metric.label}><span>{metric.label}</span><strong>{metric.value(hydraulics)}</strong></div>)}</div>
      </div>
      <div className="storm-sim-footnote">本地暴雨一体化推演（非现场远控）</div>
    </section>
  )
}

export default StormSimBar
