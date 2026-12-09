# map3d：MapLibre 三维地图底座

纯展示容器 + hook + 图层辅助函数。maplibre-gl 与其 CSS 均为动态 import，单独成 chunk，不进主包。每个页面只持有一个 WebGL 上下文，卸载时 `map.remove()`。

## 快速使用

```jsx
import Map3D from '../../components/map3d/Map3D'
import { useMap3D } from '../../components/map3d/useMap3D'
import { addLineLayer, linesToFC, bindInteraction, startFlow } from '../../components/map3d/layers'

const m = useMap3D({ zoom: 10, onViewport: bbox => load(bbox) })
useEffect(() => {
  if (!m.ready) return
  addLineLayer(m.map, 'net', { data: linesToFC(lines) })
  const off = bindInteraction(m.map, m.ml, ['net-base'], { tip: f => `<b>${escapeHtml(f.properties.kind)}</b>`, onClick: f => {} })
  return off
}, [m.ready])

<HudStage bg={<Map3D m={m} />}> ... </HudStage>
```

## Map3D props

| prop | 默认 | 说明 |
| --- | --- | --- |
| m | 必填 | useMap3D() 的返回值 |
| controls | true | 是否显示 2D/3D 切换按钮 |
| right | 452 | 切换按钮距右侧像素（避开 HUD 右列） |
| bottom | 84 | 切换按钮距底部像素 |
| className | '' | 附加 class |
| children | - | 叠加在画布上的内容 |

## useMap3D(opts)

返回 `{ ref, map, ml, ready, mode, setMode, lowEnd, bbox, flyTo, fitPoints }`。

opts：`center`（默认苏州 [120.66, 31.3]）、`zoom`(10)、`pitch`(50)、`bearing`(-15)、`minZoom`(9)、`maxZoom`(18)、`tiles`(true，是否加栅格底图)、`mode`('3d'|'2d')、`onReady(map, ml)`、`moveDebounce`(300ms)、`onViewport({w,s,e,n,z})`。

- maxPitch 为 65；2D 即 pitch 0、bearing 0。
- 低端 GPU 自动降级：WebGL renderer 含 swiftshader / llvmpipe，或连续 90 帧平均帧时 >33ms，则 `lowEnd=true`、pitch 0、禁用 3D 按钮，并关闭流向动画与缓动。
- `fadeDuration: 0`、`antialias: false`。
- 底图默认暗色（`dark: true`）：用 raster 调色参数复现旧版 Leaflet `.map-dark` 的 CSS 滤镜，只作用于底图；`dark: false` 为原色。常量 `DARK_RASTER` 已导出。
- Worker：`loadMapLibre()` 用 vite `?url` 引入 `maplibre-gl/dist/maplibre-gl-worker.mjs` 并调用 `setWorkerUrl`；vite.config 把这个 .mjs 资源改成 .js 后缀产出（nginx 没有 .mjs 的 MIME 映射）；dev 下需要 `optimizeDeps.exclude: ['maplibre-gl']`（已配置）。
- `flyTo(lngLat, z?)`、`fitPoints(pts, { pad:[上,右,下,左], maxZoom })`。fitPoints 默认 padding 与 drainage 的 fitStage 一致。
- 另导出 `loadMapLibre()`、`isLowEndRenderer(gl)`、`rasterStyle()`。

## layers.js

所有 addXxx 幂等：图层已存在时只更新数据。数据一律 GeoJSON source，用 `setData` 更新。

- `addLineLayer(map, id, { data, colors, widthStops, opacity, flow, before })`：线宽随管径插值，颜色按 kind（WS/YS/HL），`flow` 为 dasharray 流向动画层。返回 `{ ids, hitId, flowId }`。
- `startFlow(map, layerId, { fps=12, idleMs=15000, enabled })`：页面可见、画布在视口内、非低端、有交互时才运行，返回 stop()。
- `addPointLayer(map, id, { data, color, radius, strokeColor, strokeWidth, opacity, before })`
- `addExtrusionLayer(map, id, { data, heightProp='h', scale, color, base, opacity, before })`：配合 `circlePolygon(lng, lat, radiusM, props)` 生成柱体。
- `addPolygonLayer(map, id, { data, fillColor, fillOpacity, lineColor, lineWidth, before })`
- `addHeatLayer(map, id, { data, weightProp='w', maxWeight, radius, intensity, before })`
- `setData(map, id, data)`、`setVisible(map, ids, vis)`、`removeLayerGroup(map, id)`
- `linesToFC(lines)`、`fc(features)`、`pointFeature(lng, lat, props)`、`escapeHtml`、常量 `NET_COLOR`、`EMPTY_FC`
- `bindInteraction(map, ml, layerIds, { tip, onClick, onHover, cursor })`：用 `queryRenderedFeatures` 拾取，hover 提示为 maplibre Popup（挂在画布容器内，随 ScreenFit 一起缩放）。`tip` 返回的 HTML 须自行 escape。返回 off()。同一地图上多次调用共用登记表：hover 提示只显示最上层命中所属绑定的 tip，点击只触发最上层命中（限有 onClick 的绑定）所属绑定的回调，光标按全部可交互图层统一判断。

图层开关面板复用 `components/hud`，本目录不重复实现。

## GET /api/netgeo/lines

按拓扑把管段串成链（同 kind、度为 2 的节点处衔接；分叉点、端点、kind 变化处断链），链上坐标去重。

- 参数：`w,s,e,n`（视窗）、`minDiameter`（按链最大管径过滤）、`kind`、`maxVertices`（默认 60000，上限 200000）。
- 视窗按整条链外包框相交判断；链等级取链上最大管径。
- 返回：`{ lines: [[链id, kind, 最大管径, 最大风险, [[lng,lat],...]]], truncated, vertices, pumps, outfalls }`，pumps/outfalls 口径与 `/network/geo` 一致。
- 超过顶点上限时按链等级从大到小保留，`truncated=true`。
- 按厂站做内存缓存（TTL 10 分钟，并发安全），并按用户 PlantIDs 过滤。

## ScreenFit 结论

ScreenFit 用外层 CSS `transform: translate+scale` 等比缩放，MapLibre 容器的 CSS 尺寸不变，MapLibre 按容器 CSS 像素换算坐标。实测（无头 Chromium + llvmpipe，harness 页）：

- 1920×1080（scale 1.0）与 1440×900（scale 0.75）下，hover 命中 5/5、点击命中 5/5，空白处点击 0 命中。
- 滚轮缩放 zoom 10.0 → 10.5，光标下经纬度漂移 0。
- 拖拽 100 设计像素，地图位移 103.1（1920）/ 114.1（1440），期望约 100，坐标换算未见偏差；多出的部分应为松手后的惯性，未做专门排除。

结论：无需 portal，也无需修正。拾取与交互的 DOM（Popup、控件）都放在画布容器内，随 ScreenFit 一起缩放。不要把 Popup 挂到 body。

## 开发提示

vite dev 下依赖优化器会找不到 `maplibre-gl-worker.mjs`，导致 worker 加载失败、地图不 idle、拾取为 0。vite.config.js 需要：

```js
optimizeDeps: { exclude: ['maplibre-gl'] }
```

生产构建（vite build）不受影响。
