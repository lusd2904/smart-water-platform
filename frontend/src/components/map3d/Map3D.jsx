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
  return <div className={'m3d-wrap ' + className}>
    <div ref={ref} className="m3d-canvas" />
    {controls && <div className="m3d-ctl" style={{ right, bottom: bottom + 112 }}>
      <button className={mode === '3d' ? 'on' : ''} disabled={lowEnd} onClick={() => setMode('3d')} title={lowEnd ? '当前设备图形性能较低，已自动使用 2D' : '三维视角'}>3D</button>
      <button className={mode === '2d' ? 'on' : ''} onClick={() => setMode('2d')} title="二维俯视">2D</button>
    </div>}
    {!ready && <div className="m3d-loading">地图加载中…</div>}
    {children}
  </div>
}
