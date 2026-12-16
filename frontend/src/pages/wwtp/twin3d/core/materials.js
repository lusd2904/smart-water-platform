// 共享材质库（冷灰蓝工业风）。基础色取自 palette.js；设备构建时会按设备克隆，便于单独高亮。
import * as THREE from 'three';
import { P, LOOK, LOOK_DAY, LOOK_NIGHT, DAY_ENV, NIGHT_ENV } from './palette.js';
const std = (color, roughness = 0.55, metalness = 0.05, extra = {}) => new THREE.MeshStandardMaterial({ color, roughness, metalness, ...extra });
export const M = {
  white: std(P.white, 0.42, 0.05),
  ivory: std(P.ivory, 0.5, 0.05),
  gray: std(P.gray, 0.5, 0.15),
  midGray: std(P.midGray, 0.5, 0.3),
  darkGray: std(P.darkGray, 0.55, 0.3),
  graphite: std(P.graphite, 0.6, 0.2),
  black: std(P.black, 0.7, 0.1),
  metal: std(P.metal, 0.3, 0.85),
  steel: std(P.steel, 0.35, 0.8),
  stainless: std(0xd4e2ec, 0.24, 0.85),
  steelBlue: std(0x32658d, 0.38, 0.55),
  chrome: std(P.chrome, 0.15, 0.95),
  blue: std(P.blue, 0.4, 0.15),
  navy: std(P.navy, 0.45, 0.2),
  cyan: std(P.cyan, 0.4, 0.15),
  teal: std(P.teal, 0.45, 0.1),
  orange: std(P.orange, 0.5, 0.1),
  yellow: std(P.yellow, 0.5, 0.1),
  red: std(P.red, 0.5, 0.1),
  green: std(P.green, 0.5, 0.1),
  pcb: std(P.green, 0.6, 0.05),
  pcbChip: std(P.graphite, 0.5, 0.2),
  copper: std(P.copper, 0.35, 0.8),
  belt: std(P.belt, 0.85, 0.05),
  rubber: std(P.rubber, 0.9, 0.0),
  carton: std(P.carton, 0.85, 0.0),
  cartonDark: std(P.cartonDark, 0.85, 0.0),
  pallet: std(P.pallet, 0.8, 0.0),
  reel: std(P.blue, 0.4, 0.1),
  reelWhite: std(P.white, 0.4, 0.05),
  glass: new THREE.MeshStandardMaterial({ color: P.glass, roughness: 0.05, metalness: 0.2, transparent: true, opacity: 0.3, depthWrite: false }),
  glassTint: new THREE.MeshStandardMaterial({ color: P.glassTint, roughness: 0.08, metalness: 0.3, transparent: true, opacity: 0.55, depthWrite: false }),
  screen: std(P.screen, 0.25, 0.1, { emissive: P.screenGlow, emissiveIntensity: 0.5 }),
  screenUi: std(0xffffff, 0.3, 0, { emissive: P.hoverTint, emissiveIntensity: 0.5 }),
  heatGlow: std(P.heat, 0.4, 0.1, { emissive: P.heatGlow, emissiveIntensity: 0.75 }),
  lampOff: std(P.lampOff, 0.3, 0.1, { transparent: true, opacity: 0.85 }),
  floorLine: std(P.yellow, 0.6, 0),
  // ===== 水务专用 =====
  concrete: std(P.concrete, 0.92, 0.0),
  concreteDark: std(P.concreteDark, 0.95, 0.0),
  concreteLight: std(P.concreteLight, 0.9, 0.0),
  concreteTop: std(0x9aa9b7, 0.88, 0.05),
  epoxy: std(0x36556e, 0.45, 0.15),
  asphalt: std(P.asphalt, 0.95, 0.0),
  grass: std(P.grass, 0.95, 0.0),
  water: new THREE.MeshStandardMaterial({ color: P.clarified, roughness: 0.15, metalness: 0.1, transparent: true, opacity: 0.82 }),
  waterClear: new THREE.MeshStandardMaterial({ color: P.effluent, roughness: 0.08, metalness: 0.1, transparent: true, opacity: 0.7 }),
  waterMixed: new THREE.MeshStandardMaterial({ color: P.influent, roughness: 0.3, metalness: 0.05, transparent: true, opacity: 0.88 }),
  sludge: std(P.sludgeBody, 0.85, 0.0),
  sludgeCake: std(P.sludgeCake, 0.95, 0.0),
  foam: new THREE.MeshStandardMaterial({ color: P.foam, roughness: 0.9, transparent: true, opacity: 0.75 }),
  railing: std(P.yellow, 0.5, 0.3),
  grating: std(P.grating, 0.6, 0.6),
  pipeBlue: std(P.blue, 0.45, 0.35),
  pipeGreen: std(P.green, 0.45, 0.35),
  pipeBrown: std(P.sludgePipe, 0.55, 0.3),
  pipeGray: std(P.steelLight, 0.4, 0.6),
  pipeYellow: std(P.yellow, 0.45, 0.35),
  motorBlue: std(P.blue, 0.4, 0.4),
  motorGreen: std(P.green, 0.45, 0.35),
  brick: std(P.brick, 0.85, 0.0),
  roof: std(P.roof, 0.6, 0.3),
  roofLight: std(0xc9d7e3, 0.5, 0.15),
  wallPanel: std(P.panel, 0.6, 0.1),
  uvGlow: std(P.uvHalo, 0.3, 0.1, { emissive: P.uvEmissive, emissiveIntensity: 1.0 }),
  membrane: std(P.white, 0.7, 0.0),
  frp: std(P.blueLight, 0.5, 0.1),
};
// 记录材质在模型中的语义键，以便场景主题切换时同步更新 PartBuilder 克隆出的材质。
for (const [key, material] of Object.entries(M)) {
  if (material?.isMaterial) material.userData.wwtpMaterialKey = key;
}
// T23：屋顶标记（PartBuilder 克隆材质时 userData 一并复制），选中单元时据此隐藏屋面
M.roof.userData.roof = true
// 唯一一套设备状态色（world.ST_COLOR、信号灯塔、状态光环、各模型状态灯都引用这里）
export const statusColor = { run: P.run, idle: P.idle, fault: P.fault, maint: P.maint };
const NIGHT_MATERIAL_COLORS = {
  white: 0xe2ecf5, ivory: 0xcfdbe6, gray: 0x9eb2c7, midGray: 0x697f96, darkGray: 0x384c63, graphite: 0x213042, black: 0x131d2b,
  concrete: 0x9bb0c4, concreteDark: 0x6c8196, concreteLight: 0xbcd0e2, concreteTop: 0x8fa6bc, asphalt: 0x13253a, grass: 0x102e3d,
  glass: 0x8fd0f2, glassTint: 0x446888, roof: 0x3c597a, wallPanel: 0xcad9e8,
};
const DAY_MATERIAL_COLORS = {
  white: 0xeaf2f9, ivory: 0xd8e4ef, gray: 0xa7b9cb, midGray: 0x6e8499, darkGray: 0x3c5064, graphite: 0x233345, black: 0x15202e,
  concrete: 0xb6c5d4, concreteDark: 0x7c90a4, concreteLight: 0xd4e0ec, concreteTop: 0xc2d0de, asphalt: 0x162a42, grass: 0x153c4c,
  glass: 0x98d4ef, glassTint: 0x4f7694, roof: 0x405e80, wallPanel: 0xd5e2ee,
};
const ENGINEERING_MATERIAL_COLORS = {
  white: 0xd8e5f2, ivory: 0xc4d4e3, gray: 0x8ea6bd, midGray: 0x5c768f, darkGray: 0x344a61, graphite: 0x223548, black: 0x132030,
  concrete: 0x9ab0c4, concreteDark: 0x677e94, concreteLight: 0xc5d6e6, concreteTop: 0xb0c4d6, asphalt: 0x12263e, grass: 0x0a1c32,
  glass: 0x8bc5de, glassTint: 0x4b7492, roof: 0x3b5d80, wallPanel: 0xb6cadb,
};
const MATERIAL_THEME_COLORS = { day: DAY_MATERIAL_COLORS, night: NIGHT_MATERIAL_COLORS, engineering: ENGINEERING_MATERIAL_COLORS };
export function applyWwtpTheme(mode = 'day') {
  const night = mode === 'night';
  const colors = night ? NIGHT_MATERIAL_COLORS : DAY_MATERIAL_COLORS;
  for (const [name, color] of Object.entries(colors)) M[name]?.color.setHex(color);
  return { mode: night ? 'night' : 'day', env: night ? NIGHT_ENV : DAY_ENV, look: night ? LOOK_NIGHT : LOOK_DAY };
}
export function applyWwtpModelPalette(root, mode = 'day') {
  if (!root?.traverse) return;
  const colors = MATERIAL_THEME_COLORS[mode] || DAY_MATERIAL_COLORS;
  root.traverse(object => {
    const materials = Array.isArray(object.material) ? object.material : [object.material];
    for (const material of materials) {
      const key = material?.userData?.wwtpMaterialKey;
      if (key && colors[key] != null) material.color.setHex(colors[key]);
    }
  });
}
export function lampMat(color) {
  return new THREE.MeshStandardMaterial({ color, emissive: color, emissiveIntensity: LOOK.lampEmissive, roughness: 0.3, transparent: true, opacity: 0.95 });
}
