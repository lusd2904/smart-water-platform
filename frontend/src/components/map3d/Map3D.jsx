// Map3D：MapLibre 三维地图底座组件（纯展示容器，地图实例由 useMap3D 创建）
// 用法：
//   const m = useMap3D({ zoom: 10, onReady: (map, ml) => { ...addLayer } })
//   <HudStage bg={<Map3D m={m} />}> ... </HudStage>
// props：
//   m          useMap3D() 的返回值（必填）
//   controls   是否显示 2D/3D 切换按钮，默认 true
//   right      切换按钮距右侧像素（避开 HUD 右列），默认 452
//   bottom     切换按钮距底部像素，默认 84
//   className  附加 class
//   children   叠加在画布上的内容
import React from 'react'
import './map3d.css'

export default function Map3D({ m, controls = true, right = 452, bottom = 84, className = '', children }) {
  const { ref, mode, setMode, lowEnd, ready } = m
  const navBottom = Math.max(12, bottom)
  const ctlBottom = Math.max(navBottom + 104, bottom + 112)
  const wrapStyle = {
    '--m3d-right': `${right}px`,
    '--m3d-bottom': `${navBottom}px`,
    '--m3d-ctl-bottom': `${ctlBottom}px`,
  }
  return <div className={'m3d-wrap ' + className} data-auto-fit={right === 452 ? '1' : '0'} style={wrapStyle}>
    <div ref={ref} className="m3d-canvas" />
    {controls && <div className="m3d-ctl">
      <button className={mode === '3d' ? 'on' : ''} disabled={lowEnd} onClick={() => setMode('3d')} title={lowEnd ? '当前设备图形性能较低，已自动使用 2D' : '三维视角'}>3D</button>
      <button className={mode === '2d' ? 'on' : ''} onClick={() => setMode('2d')} title="二维俯视">2D</button>
    </div>}
    {!ready && <div className="m3d-loading">地图加载中…</div>}
    {children}
  </div>
}
