// 三维孪生唯一色板（T23-T）：三维场景里的颜色一律从这里取，与驾驶舱 HUD 令牌（styles/hud-tokens.css 的 --hud-*）对齐。
// P：数值色 0xRRGGBB（three.js 材质 / 灯光）；C：同名 CSS 串 '#rrggbb'（canvas 贴图 / 标牌 / 图表）；rgba(n, a)：带透明度的 CSS 串。
// 分组：STATUS 设备状态 · LINE 工艺管线 · WATER 水体四档 · STRUCT 构筑物与材料 · ACCENT 涂装强调 · LABEL 标牌 · ENV 环境灯光 · FX 特效 · UI 面板图表
// 0xffffff 作为贴图乘色（不改变贴图本色）时保留字面量；贴图里的随机噪点/高光 rgba 属于纹理细节，也保留在各自文件内。

// 设备状态（HUD：--hud-green / --hud-amber / --hud-red / --hud-cyan）
export const STATUS = {
  run: 0x34d399, idle: 0xfbbf24, fault: 0xf87171, maint: 0x38bdf8, sel: 0x7dd3fc,
  offline: 0x64748b, lampOff: 0x5f6b7d,
}
// 工艺管线：水线发光青蓝（箭头更亮）、空气线淡蓝、污泥线琥珀橙、臭气线青绿、加药线紫
export const LINE = {
  lineWater: 0x38bdf8, lineWaterArrow: 0xe0f2fe,
  lineAir: 0x93c5fd, lineAirArrow: 0xeff6ff,
  lineSludge: 0xf59e0b, lineSludgeArrow: 0xfde68a,
  lineOdor: 0x2dd4bf, lineOdorArrow: 0xccfbf1,
  lineChem: 0xa78bfa, lineChemArrow: 0xede9fe,
  lineSupport: 0x2a3a52,
}
// 水体四档：进水（浊黄绿）→ 生化（褐）→ 澄清（青）→ 出水（亮青）；另含泥、泡沫、药液
export const WATER = {
  influent: 0x5f6a45, influentDeep: 0x4b5436, influentTint: 0xa6b29c,
  bio: 0x6b5a3f, bioDeep: 0x544730, bioLight: 0x826e50,
  clarified: 0x3a8ea6,
  effluent: 0x5fcde0, effluentHi: 0xb3ecf5,
  waterNeutral: 0xcfd6d4, foam: 0xe6edf3, foamDirty: 0x968e72,
  sludgeBody: 0x5a4632, sludgeCake: 0x46382a,
  chemLiquid: 0xb39a56, pamLiquid: 0x7fb5a6,
  bubble: 0xe6f6ff, bubbleGlow: 0x9fd8f5,
}
// 构筑物与材料：混凝土 / 钢材冷灰蓝、低饱和
export const STRUCT = {
  white: 0xf4f5f2, ivory: 0xe7e8e3, panel: 0xe5e7e3, panelLine: 0xb7bcb9,
  gray: 0xbfc4c1, midGray: 0x777f7b, darkGray: 0x424947, graphite: 0x292f2d, black: 0x191d1c,
  metal: 0xadb8c5, steelLight: 0x98a4b3, steel: 0x8693a3, steelDark: 0x5a6677, stainless: 0xc4cdd7, chrome: 0xd8e0e8,
  grating: 0x5e6a7a,
  concrete: 0xb6c5d4, concreteDark: 0x7c90a4, concreteLight: 0xd4e0ec, concreteTop: 0xc2d0de, concreteTint: 0xdbe6f0,
  asphalt: 0x162a42, grass: 0x153c4c, epoxy: 0x3b6378, brick: 0x7a8a99,
  roof: 0x4b6383, roofLight: 0x91a4b9, frame: 0x4d6889, steelBlue: 0x46607e, frpLight: 0x8396ab,
  pe: 0xd7dbd5, peWarm: 0xd4d0b6, frpPale: 0xc8cfcc, pvc: 0xccd4dd, media: 0xddd6b8, mediaGlow: 0x2b281c,
  lamella: 0xcddae5, lamellaLine: 0x7e96ac, sand: 0xa69172,
  rubber: 0x1f2531, belt: 0x2f3643, copper: 0xb4875e, carton: 0xc8ab82, cartonDark: 0xb5976d, pallet: 0x8d765a,
  glass: 0xb9dce4, glassTint: 0x64838b,
}
// 涂装强调色：收敛到 HUD 色系（降一档明度 / 饱和度，避免与状态色、管线色抢眼）
export const ACCENT = {
  blue: 0x2f6fae, blueLight: 0x4f86bf, navy: 0x1e3a5f, cyan: 0x38bdf8,
  teal: 0x2f9488, green: 0x3a7d66,
  orange: 0xe58a3a, yellow: 0xe3b341, red: 0xdc5f5f, violet: 0x8577d6,
  airPipe: 0x6d9fd0, sludgePipe: 0xa8692e,
  heat: 0xfb923c, heatGlow: 0xf97316,
}
// 标牌：深海蓝玻璃底 + 亮字
export const LABEL = {
  labelBg: 0x0d1f3a, labelText: 0xe0f2fe, labelGlow: 0x7dd3fc, labelChem: 0xc4b5fd,
  labelInk: 0x1e3a5f, ink: 0x1e293b,
}
// 环境：背景衔接 HUD #040b16 / 深海蓝日间舞台 #0b1f38，冷调灯光
export const DAY_ENV = {
  bg: 0x0b1f38, fog: 0x0b1f38,
  hemiSky: 0xc8e7ff, hemiGround: 0x18344c, sun: 0xeef6ff, fill: 0x6cb8e6,
  hoverEquip: 0x38bdf8, hoverUnit: 0x2563eb, hoverTint: 0x7dd3fc,
  shadow: 0x040d1a, ground: 0x162d44, groundPlate: 0x0f243a,
  bWall: 0xc2d4e6, bWall2: 0x8ea6be, bGlass: 0x62b4dc, bGlassGlow: 0x247bb0, bFrame: 0x4b6a87, bRoof: 0x28435e, bSteel: 0x5c7791,
  screen: 0x0d1f3a, screenGlow: 0x2b7fc9,
}
export const ENV = DAY_ENV
export const NIGHT_ENV = {
  bg: 0x040b16, fog: 0x040b16, hemiSky: 0x9cc3e6, hemiGround: 0x0a1a30, sun: 0xdde9f6, fill: 0x4f9fe0,
  hoverEquip: 0x38bdf8, hoverUnit: 0x2563eb, hoverTint: 0x7dd3fc, shadow: 0x01060f, ground: 0x5c6673, groundPlate: 0x0c1a2c,
  bWall: 0x15253b, bWall2: 0x0f1c2f, bGlass: 0x2a7fb8, bGlassGlow: 0x165a8c, bFrame: 0x2e4868, bRoof: 0x182a42, bSteel: 0x48617e, screen: 0x0d1f3a, screenGlow: 0x2b7fc9,
}
// 特效：紫外灯
export const FX = {
  uvLamp: 0xc4b5fd, uvEmissive: 0x7c6cf0, uvSleeve: 0xe4e0fa, uvHalo: 0x9d8cff, uvLight: 0x8b7bf6, uvFault: 0x34245e, uvOff: 0x94a3b8,
}
// 面板 / 图表（Twin3D.jsx）
export const UI = {
  axis: 0x8fb3d9, health: 0x34d399, healthWarn: 0xfbbf24, healthBad: 0xfb923c,
  seriesVib: 0x7dd3fc, seriesCurrent: 0x38bdf8, seriesTemp: 0xfb923c, seriesFreq: 0x34d399,
}

export const P = Object.freeze({ ...STATUS, ...LINE, ...WATER, ...STRUCT, ...ACCENT, ...LABEL, ...ENV, ...FX, ...UI })
export const css = n => '#' + n.toString(16).padStart(6, '0')
export const C = Object.freeze(Object.fromEntries(Object.entries(P).map(([k, v]) => [k, css(v)])))
export const rgba = (n, a) => `rgba(${(n >> 16) & 255},${(n >> 8) & 255},${n & 255},${a})`

// 环境参数（与颜色一起调，集中在这里）
export const LOOK_DAY = {
  exposure: 1.12, envIntensity: 0.45,
  hemi: 1.0, sun: 2.0, fill: 0.55,
  fogNear: 2.1, fogFar: 6.4,
  lampEmissive: 0.9,                   // 状态灯 emissive 克制
  bloom: { strength: 0.32, radius: 0.35, threshold: 0.86 },
}
export const LOOK_NIGHT = { exposure: 1.05, envIntensity: 0.38, hemi: 0.9, sun: 1.85, fill: 0.62, fogNear: 2.1, fogFar: 6.4, lampEmissive: 0.9, bloom: { strength: 0.32, radius: 0.35, threshold: 0.86 } }
export const LOOK = LOOK_DAY
