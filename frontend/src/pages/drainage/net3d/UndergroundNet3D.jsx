import React, { useCallback, useState } from 'react'
import { TwinCanvas, TwinEngine, WaterEffects } from '../../../components/twin3d'
import { createUndergroundNetScene } from './UndergroundNetScene'
import './net3d.css'

const VIEWS = { all: '地下透视全景', top: '正射俯瞰', section: '低角度剖面' }

export default function UndergroundNet3D({ lines = [], manholes = [], sensors = [], crossConnects = [], trace, colorMode = 'kind', onPickPipe, onPickManhole }) {
  const [shellAlpha, setShellAlpha] = useState(0.35)
  const [clipY, setClipY] = useState(-0.2)
  const [view, setView] = useState('all')
  const [picked, setPicked] = useState(null)
  const buildScene = useCallback(engine => createUndergroundNetScene(engine, {
    lines, manholes, sensors, crossConnects, trace, colorMode, shellAlpha,
    onPickPipe: pipe => { setPicked({ type: 'pipe', value: pipe }); onPickPipe?.(pipe) },
    onPickManhole: manhole => { setPicked({ type: 'manhole', value: manhole }); onPickManhole?.(manhole) },
  }), [lines, manholes, sensors, crossConnects, trace, colorMode, shellAlpha, onPickPipe, onPickManhole])

  const pickedData = picked?.value
  const pipe = picked?.type === 'pipe'
  return <section className="underground-net3d">
    <TwinCanvas
      engine={TwinEngine}
      effects={WaterEffects}
      buildScene={buildScene}
      view={view}
      views={VIEWS}
      shellAlpha={shellAlpha}
      onShellAlphaChange={setShellAlpha}
      clipY={clipY}
      clipRange={{ min: -8, max: 0.5, step: 0.2 }}
      onClipYChange={setClipY}
      onCanvasMiss={() => setPicked(null)}
      className="underground-net3d__canvas"
    >
      <nav className="underground-net3d__views" aria-label="三维视角">
        {Object.entries(VIEWS).map(([key, label]) => <button type="button" key={key} className={view === key ? 'active' : ''} onClick={() => setView(key)}>{label}</button>)}
      </nav>
      <label className="underground-net3d__slider underground-net3d__shell">地表透明度 <input type="range" min="0" max="1" step="0.05" value={shellAlpha} onChange={e => setShellAlpha(Number(e.target.value))} /><span>{Math.round(shellAlpha * 100)}%</span></label>
      <label className="underground-net3d__slider underground-net3d__clip">开挖深度 <input type="range" min="-8" max="0.5" step="0.2" value={clipY} onChange={e => setClipY(Number(e.target.value))} /><span>{clipY.toFixed(1)} m</span></label>
      {pickedData && <aside className="underground-net3d__card">
        <button type="button" className="close" aria-label="关闭参数卡" onClick={() => setPicked(null)}>×</button>
        <strong>{pipe ? '管段参数' : '检查井参数'}</strong>
        <dl>
          {pipe ? <><dt>编号</dt><dd>{pickedData.id ?? '--'}</dd><dt>类型</dt><dd>{pickedData.kind ?? '--'}</dd><dt>管径</dt><dd>DN {pickedData.diameter ?? pickedData.d ?? '--'} mm</dd><dt>风险</dt><dd>{pickedData.risk ?? '--'}</dd><dt>埋深</dt><dd>{pickedData.depth ?? '--'} m</dd></> : <><dt>编号</dt><dd>{pickedData.code ?? pickedData.id ?? '--'}</dd><dt>类型</dt><dd>{pickedData.kind ?? '--'}</dd><dt>状态</dt><dd>{pickedData.status ?? '--'}</dd><dt>井深</dt><dd>{pickedData.depth ?? '--'} m</dd></>}
        </dl>
      </aside>}
      {!lines.length && <div className="underground-net3d__empty">暂无管网数据，请调整视窗或筛选范围</div>}
      {lines.length > 380 && <span className="underground-net3d__budget">已按管径与风险优先显示 380 段</span>}
    </TwinCanvas>
  </section>
}
