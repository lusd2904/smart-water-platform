import { T29supfMeta, T29supfRowMeta } from '../t29supf-ui'
import { t29supfState, t29supfReadingText } from '../t29supf.js'
import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { TwinCanvas, ModelBreakdownTrigger } from '../../../components/twin3d'
import { useStormSim } from '../../../components/twin3d/stormSim.js'
import StormSimBar from '../../../components/twin3d/StormSimBar.jsx'
import WaterPlantWorld, { VIEWS } from './WaterPlantWorld.js'
import './waterplant.css'

const fmt = (value, digits = 2) => value != null && value !== '' && Number.isFinite(Number(value)) ? Number(value).toFixed(digits) : '--'
const stageValueText = stage => {
  if (!stage) return '--'
  if (stage.value == null || stage.source !== 'measured' || stage.isDemo === true) return '缺测（' + t29supfState(Object.values(stage.readings || {})[0] || stage) + '）'
  return fmt(stage.value)
}
const gbPass = item => item?.pass === true
const ENGINE_OPTIONS = { fov: 40, near: .1, far: 900, background: 0x040b16, clipping: true, shadowRadius: 180 }

export default function WaterPlant3D({ plant, processData, rawData, loading, immersive, onSelectStage }) {
  const worldRef = useRef(null), latestRef = useRef(null)
  const storm = useStormSim(), stormRef = useRef(storm); stormRef.current = storm
  const stormRain = Number(storm.state.rainMmH) || 0
  const stormLevel = stormRain < 8 ? 0 : stormRain < 20 ? 1 : stormRain < 38 ? 2 : stormRain < 58 ? 3 : stormRain < 78 ? 4 : 5
  const stormNtu = [2, 18, 36, 58, 82, 110][stormLevel]
  const views = useMemo(() => ({ ...VIEWS }), [])
  const [engineReady, setEngineReady] = useState(false), [view, setView] = useState('all')
  const [loadProgress, setLoadProgress] = useState(0)
  const [theme, setTheme] = useState(() => { try { return sessionStorage.getItem('sw-platform:twin3d-theme:v1') || 'day' } catch { return 'day' } })
  const [roofCut, setRoofCut] = useState(false), [shellAlpha, setShellAlpha] = useState(.84)
  const [clipValue, setClipValue] = useState(null), [patrol, setPatrol] = useState(false), [labelsOn, setLabelsOn] = useState(true)
  const [backwash, setBackwash] = useState(false), [selected, setSelected] = useState(null), [hover, setHover] = useState(null), [explodeOpen, setExplodeOpen] = useState(false)
  const engineOptions = useMemo(() => ({ ...ENGINE_OPTIONS, onSelect: (hit, object) => worldRef.current?.select(hit, object), onHover: hit => { worldRef.current?.setHover(hit); setHover(hit?.name || null) } }), [])
  const intakeTurbidity = rawData?.sources?.find(source => String(source.id) === String(processData?.plant?.sourceId))?.readings?.turb
  const worldData = useMemo(() => processData ? { ...processData, intakeTurbidity } : processData, [processData, intakeTurbidity])
  latestRef.current = { plant, processData, worldData, onSelectStage, clipValue, roofCut, shellAlpha, labelsOn, view, stormRef }

  const handleEngineReady = useCallback(engine => {
    worldRef.current?.dispose()
    setEngineReady(false)
    setLoadProgress(0)
    const latest = latestRef.current || {}
    worldRef.current = new WaterPlantWorld(engine, {
      plant: latest.plant, processData: latest.worldData, views, activeView: latest.view,
      storm: latest.stormRef,
      onProgress: setLoadProgress,
      onSelect: item => {
        setSelected(item)
        if (!item) setExplodeOpen(false)
        const stage = item?.stageData || latestRef.current?.worldData?.stages?.[item?.stage] || null
        latestRef.current?.onSelectStage?.(stage || item)
      },
      onReady: readyEngine => {
        const current = latestRef.current
        readyEngine.setClipY(current?.clipValue ?? null)
        readyEngine.setRoofCut(!!current?.roofCut)
        readyEngine.setShellOpacity(current?.shellAlpha ?? 1)
        readyEngine.setLabelsVisible(current?.labelsOn !== false)
        setEngineReady(true)
      },
    })
  }, [views])

  useEffect(() => { worldRef.current?.applyData(worldData || {}) }, [worldData])
  useEffect(() => { const rain = Number(storm.state.rainMmH) || 0; if (!worldRef.current?.manualBackwash) setBackwash(rain >= 20) }, [storm.state.rainMmH])
  useEffect(() => { const onTheme = event => { const next = event.detail?.theme || event.detail; if (next === 'day' || next === 'night') { setTheme(next); worldRef.current?.setTheme(next, false) } }; window.addEventListener('sw:twin3d-theme', onTheme); return () => window.removeEventListener('sw:twin3d-theme', onTheme) }, [])
  useEffect(() => { if (worldRef.current) { worldRef.current.plant = plant; worldRef.current.applyData(latestRef.current.worldData || {}) } }, [plant])
  // TwinCanvas owns the patrol control; replace its generic route with the
  // three process inspection stations after its engine effect has run.
  useEffect(() => {
    if (!engineReady) return
    if (patrol) worldRef.current?.startPatrol()
    else worldRef.current?.stopPatrol()
  }, [patrol, engineReady])
  useEffect(() => { setSelected(null); setExplodeOpen(false); setPatrol(false); setBackwash(false) }, [plant?.id])
  useEffect(() => {
    setView('all'); setPatrol(false); setSelected(null); setExplodeOpen(false)
    worldRef.current?.stopPatrol()
    worldRef.current?.goView('all', true)
  }, [immersive, plant?.id])
  useEffect(() => () => { worldRef.current?.dispose(); worldRef.current = null }, [])

  const selectedStage = selected ? selected.stageData || worldData?.stages?.[selected.stage] || null : null
  const selectedMissing = !!selectedStage && (selectedStage.value == null || selectedStage.source !== 'measured' || selectedStage.isDemo === true)
  const selectedReason = t29supfState(Object.values(selectedStage?.readings || {})[0] || selectedStage)
  const gb = processData?.gb5749 || {}
  const gbItems = (gb.items || []).filter(item => item.source === 'measured' && item.isDemo !== true)
  const statusItem = gbItems.find(item => item.pass === false) || gbItems.find(item => /余氯|浊度|pH/.test(item.itemName || ''))
  const extraTools = <button type="button" disabled={!engineReady} className={'wp3-tool' + (backwash ? ' is-on' : '')} aria-pressed={backwash}
      onClick={() => { const next = !backwash; worldRef.current?.setBackwash(next, true); setBackwash(next) }}><span className="wp3-tool-dot" />{backwash ? '停止反冲洗演示' : 'V型滤池反冲洗演示'}</button>
  const legend = <div className="wp3-legend"><span><i className="wp3-dot flow" />工艺水流</span><span><i className="wp3-dot chem" />加药管</span><span><i className="wp3-dot normal" />运行正常</span><span><i className="wp3-dot alarm" />指标超限</span></div>
  const infoRows = useMemo(() => {
    if (!selected) return []
    const stage = selectedStage
    return [
      ['工艺实测', stage ? stageValueText(stage) + ' ' + (stage.unit || '') : '--'],
      ['监测指标', stage?.metric || selected.metric || '--'],
      ['限值要求', stage?.limit || '--'],
      ['现场说明', stage?.detail || '--'],
      ...((selected.type === 'intake_pump' || selected.type === 'coag_floc') ? [['原水进水浊度', t29supfReadingText(intakeTurbidity, 2, 'NTU')]] : []),
      ...(selected.type === 'delivery_pump' ? [
        ['送水机组频率', stageValueText(worldData?.stages?.[4]) + ' Hz'],
        ['出厂余氯 / 压力', `${t29supfReadingText(plant?.readings?.cl, 2, 'mg/L')} · ${t29supfReadingText(plant?.readings?.press, 3, 'MPa')}`],
      ] : []),
      ['GB 5749-2022', statusItem ? (gbPass(statusItem) ? '合格' : '超限') + ' · ' + statusItem.itemName + ' ' + fmt(statusItem.value) + ' ' + (statusItem.unit || '') : (gb.allPass ? '全项合格' : '判定数据暂缺')],
    ]
  }, [selected, selectedStage, statusItem, gb.allPass, worldData, intakeTurbidity, plant?.readings?.cl, plant?.readings?.press])

  const explodeTarget = useMemo(() => {
    if (!selected) return null
    return {
      object: worldRef.current?.getUnitObject(selected.type) || null,
      key: selected.type,
      title: selected.name,
    }
  }, [selected, engineReady])

  return <TwinCanvas introScene="waterplant" explodeScene="waterplant" explodeTarget={explodeTarget} explodeOpen={explodeOpen} onExplodeOpenChange={setExplodeOpen} hideToolbarExplode key={String(plant?.id || 'plant') + ':' + String(plant?.name || '')} className="wp3-canvas" engineOpts={engineOptions} views={views} activeView={view} onView={key => { worldRef.current?.stopPatrol(); worldRef.current?.setActiveView(key); setPatrol(false); setView(key) }}
    roofCut={roofCut} onRoofCut={setRoofCut} shellAlpha={shellAlpha} onShellAlpha={setShellAlpha}
    clipRange={{ min: .5, max: 7.5, step: .2 }} clipValue={clipValue} onClipChange={v => setClipValue(v >= 7.5 ? null : v)} clipLabel="剖切高度"
    patrol={patrol} onPatrol={setPatrol}
    labelsOn={labelsOn} onLabelsOn={setLabelsOn} extraTools={extraTools} legend={legend} hoverText={hover ? hover + ' · 点击查看工艺实测与合规判定' : null}
    loadProgress={loadProgress} loading={!engineReady ? '正在装配水厂三维场景…' : null}
    onEngineReady={handleEngineReady}>
    {engineReady && loading && <div className="wp3-data-status" role="status">正在同步工艺数据…</div>}
    <div className="wp3-storm" data-blockers=""><StormSimBar scope="supply" compact /><div className="wp3-storm-status">本地推算 · 原水 {stormNtu} NTU　·　混凝加药 ×{(1 + stormLevel * .2).toFixed(1)}　·　{stormLevel >= 2 ? 'V滤池频繁自动反冲洗' : 'V滤池常规过滤'}</div></div>
    {selected && <aside className="wp3-card" data-blockers="" aria-label="工艺段实时信息">
      <header className="wp3-card-head"><div><span className="wp3-eyebrow">净水厂数字孪生 · 实时工艺</span><h3>{selected.name}</h3></div>
        <button type="button" aria-label="关闭工艺段信息" className="wp3-close" onClick={() => { setSelected(null); setExplodeOpen(false) }}>×</button></header>
      <div className="wp3-stage-line"><span className={'wp3-state' + (selectedStage?.ok === false ? ' bad' : '')}><i />{selectedMissing ? '缺测（' + selectedReason + '）' : selectedStage?.ok === false ? '指标超限' : selectedStage ? '运行正常' : '缺测（未接入）'}</span>
        <span>{selectedStage?.step ? '阶段 ' + selectedStage.step : selected.metric || '工艺单元'}</span></div>
      <div className="wp3-reading"><b>{stageValueText(selectedStage)}</b><span>{selectedStage?.unit || selected.unit || ''}</span><small>{selectedStage?.metric || selected.metric || '当前测点'}</small></div>
      <div style={{ marginBottom: 10 }}>
        <ModelBreakdownTrigger compact active={explodeOpen} label={explodeOpen ? '收起拆解' : '模型组成 / 拆解'} onClick={() => setExplodeOpen(v => !v)} />
      </div>
      <T29supfRowMeta row={selectedStage} /><dl className="wp3-info">{infoRows.map(([label, value]) => <div key={label}><dt>{label}</dt><dd className={label === 'GB 5749-2022' && statusItem?.pass === false ? 'bad' : ''}>{value}</dd></div>)}</dl>
      <footer className="wp3-card-foot"><span>GB 5749 全项</span><b className={gb.fail ? 'bad' : gb.pass == null ? '' : 'good'}>{gb.pass ?? '--'} / {gb.total ?? '--'} 合格</b></footer>
    </aside>}
    <div className="wp3-footnote" data-blockers=""><T29supfMeta data={processData} />工艺方向　原水 → 絮凝沉淀 → V滤 → 臭氧活性炭 → 清水 → 送水</div>
  </TwinCanvas>
}
