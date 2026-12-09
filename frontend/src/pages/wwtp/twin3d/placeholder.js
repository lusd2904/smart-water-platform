// 占位模型：模型文件尚未到位或加载失败时使用。按类别给出“像样”的简洁构筑物（混凝土水池/圆池/厂房）+ 名称铭牌，不报错。
import * as THREE from 'three'
import { M } from './core/materials.js'
import { C } from './core/palette.js'
import { PartBuilder, textTexture } from './core/builder.js'
import { DEFAULT_SIZE, TYPE_NAME } from './layout.js'

const POOL = new Set(['aao_tank', 'ifas_tank', 'ags_reactor', 'mbr_tank', 'high_eff_sed', 'buffer_tank', 'deep_bed_filter', 'uv_channel', 'hypo_disinfect', 'fine_screen_grit', 'membrane_screen'])
const HOUSE = new Set(['blower_house', 'dosing_house', 'sludge_dewater', 'deodor', 'bar_screen'])

export function buildPlaceholder(type, opts = {}) {
  const s = DEFAULT_SIZE[type] || { w: 20, d: 12, h: 5 }
  const g = new THREE.Group(); g.name = opts.id || type
  const pb = new PartBuilder()
  const { w, d } = s
  let h = s.h
  const water = type === 'mbr_tank' || type === 'aao_tank' || type === 'ifas_tank' || type === 'ags_reactor' ? M.waterMixed : M.water
  if (type === 'circular_clarifier') {
    const R = w / 2; h = 4.5
    pb.add(new THREE.CylinderGeometry(R, R, h, 64, 1, true), M.concrete, 0, h / 2, 0)
    pb.add(new THREE.CylinderGeometry(R - 0.4, R - 0.4, h, 64, 1, true), M.concreteLight, 0, h / 2, 0)
    pb.add(new THREE.RingGeometry(R - 0.4, R, 64), M.concreteLight, 0, h, 0, -Math.PI / 2)
    pb.add(new THREE.CircleGeometry(R - 0.4, 64), opts.variant === 'primary' ? M.waterMixed : M.waterClear, 0, h - 0.4, 0, -Math.PI / 2)
    pb.add(new THREE.RingGeometry(R - 1.6, R - 1.0, 64), M.concreteDark, 0, h - 0.3, 0, -Math.PI / 2)
    pb.cyl(1.6, h + 0.6, 0, (h + 0.6) / 2, 0, M.concreteLight, 24)
    const bridge = new THREE.Group(); bridge.name = 'bridge'
    const bp = new PartBuilder()
    bp.boxC(R, 0.5, 1.6, R / 2, h + 0.9, 0, M.grating); bp.boxC(R, 0.06, 0.06, R / 2, h + 2.0, 0.8, M.railing); bp.boxC(R, 0.06, 0.06, R / 2, h + 2.0, -0.8, M.railing)
    bp.box(1.6, 1.3, 1.4, R - 0.8, h + 1.1, 0, M.motorBlue)
    bp.build(bridge); g.add(bridge)
    g.userData.animate = (t, dt, st) => { if (st !== 'fault') bridge.rotation.y -= dt * 0.04 }
  } else if (POOL.has(type)) {
    h = Math.min(h, 6)
    const t = 0.5
    pb.box(w, h, t, 0, 0, -d / 2 + t / 2, M.concrete); pb.box(w, h, t, 0, 0, d / 2 - t / 2, M.concrete)
    pb.box(t, h, d, -w / 2 + t / 2, 0, 0, M.concrete); pb.box(t, h, d, w / 2 - t / 2, 0, 0, M.concrete)
    const lanes = Math.max(1, Math.round(d / 9))
    for (let i = 1; i < lanes; i++) pb.box(w - 1, h, 0.35, 0, 0, -d / 2 + i * d / lanes, M.concreteLight)
    pb.boxC(w - 1, 0.05, d - 1, 0, h - 0.5, 0, water)
    // 走道板 + 栏杆
    pb.boxC(w, 0.15, 1.4, 0, h + 0.05, d / 2 + 0.7, M.grating)
    for (let x = -w / 2; x <= w / 2; x += 2) pb.box(0.06, 1.1, 0.06, x, h, d / 2 + 1.35, M.railing)
    pb.boxC(w, 0.06, 0.06, 0, h + 1.1, d / 2 + 1.35, M.railing)
    pb.box(1.2, h, 1.2, -w / 2 - 0.6, 0, d / 2 + 0.7, M.concreteLight)
  } else {
    // 厂房：墙体 + 屋面 + 窗带 + 门
    pb.box(w, h, d, 0, 0, 0, M.wallPanel)
    pb.box(w + 0.6, 0.4, d + 0.6, 0, h, 0, M.roof)
    for (let x = -w / 2 + 2; x < w / 2 - 1; x += 3) pb.boxC(2, 1.2, 0.06, x + 0.5, h * 0.6, d / 2 + 0.03, M.glassTint)
    pb.boxC(3.2, 3.4, 0.08, w / 2 - 3, 1.7, d / 2 + 0.04, M.steel)
    if (type === 'deodor') { pb.cyl(0.8, h + 6, w / 2 - 2, (h + 6) / 2, -d / 4, M.frp, 20) }
  }
  pb.build(g)
  // 铭牌（顶面朝上，远景可读）
  const name = opts.name || TYPE_NAME[type] || type
  const tex = textTexture(name.replace(/\s*\d+#$/, ''), { w: 1024, h: 160, color: C.labelInk, font: 'bold 84px "PingFang SC","Microsoft YaHei","Noto Sans CJK SC",sans-serif' })
  const pw = Math.min(w * 0.8, 24), plate = new THREE.Mesh(new THREE.PlaneGeometry(pw, pw * 0.16), new THREE.MeshBasicMaterial({ map: tex, transparent: true, depthWrite: false }))
  plate.rotation.x = -Math.PI / 2; plate.position.set(0, (type === 'circular_clarifier' ? h + 2.3 : h + 0.45), type === 'circular_clarifier' ? w / 4 : 0); plate.userData.noPick = true
  g.add(plate)
  g.userData.size = { w, d, h }
  g.userData.labelAnchor = new THREE.Vector3(0, h + 1, 0)
  g.userData.placeholder = true
  g.userData.equip = []
  return g
}
