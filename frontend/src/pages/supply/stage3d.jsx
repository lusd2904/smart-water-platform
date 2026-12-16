// 供水（T20）/ 水利（T21）Map3D 版舞台与辅助（T24-F）：MapLibre 三维底座（common.jsx 中的 Leaflet 版已移除）
// 用法：const m = useSupMap3D({ zoom: 10 })；<SupStage3D m={m} kpis left right>…浮层…</SupStage3D>
// 图层在 ready 后只建一次，之后只 setData；点击 / hover 统一走 bindInteraction（tip 的 HTML 先 escapeHtml）
import React, { useEffect } from 'react'
import { HudStage, HudCols } from '../../components/hud'
import Map3D from '../../components/map3d/Map3D'
import { useMap3D } from '../../components/map3d/useMap3D'
import { SUP_KPI_H } from './common'
import './supply.css'

// A 范式全屏舞台的 fitPoints pad（左右各 470 让开两侧浮层、顶部 KPI+浮层 260、底部 AI 提问条 90）：[上, 右, 下, 左]
export const SUP_FIT_PAD = [260, 470, 90, 470]
// 嵌入面板（E / C 范式，非全屏）的 pad：地图只占一块面板；上下多留给左上 / 左下图例（同排水防汛页 [60,40,80,40]）
export const SUP_FIT_PAD_PANEL = [60, 40, 80, 40]

// 供水 / 水利默认中心为苏州，zoom 10
export const useSupMap3D = (opts = {}) => useMap3D({ zoom: 10, ...opts })

// 数据到达后按点位自适应视野：key 变化才重新适配（不打断用户缩放）。pts 为 [[lng,lat],...]
export function useSupFit3D(m, pts, key, opts) {
  const { ready, map, fitPoints } = m
  useEffect(() => {
    if (ready && map && key) fitPoints(pts, opts)
    // eslint-disable-next-line
  }, [ready, map, key])
}

// SupStage3D：A 范式（GIS 全屏）—— Map3D 铺满 1920×1080 舞台，顶部 ≤5 张 KPI，两侧 HudCols 410px 可折叠浮层
// children 为地图区内的悬浮件（SupFloat 图例 / SupPop 点位气泡）；底部居中留给全局 AI 提问条
export function SupStage3D({ m, kpis, left, right, children, controls = true, mapRight, mapBottom, mapClassName = '', mapPanels }) {
  return <HudStage bg={<Map3D m={m} controls={controls} right={mapRight} bottom={mapBottom} className={mapClassName} />}>
    {kpis && <div className="sup-a-top">{kpis}</div>}
    <HudCols left={left} right={right} top={kpis ? SUP_KPI_H : 0} />
    {children}
  </HudStage>
}

// 面板内嵌地图（E / C 范式）：Map3D 放在 HudPanel noPad 内；切换按钮靠右下，避开面板边缘
export function SupPanelMap3D({ m, children }) {
  return <div className="sup-map"><Map3D m={m} right={52} bottom={-60}>{children}</Map3D></div>
}
