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
    const radialSegments = opts.lowGpu ? 32 : 64
    pb.add(new THREE.CylinderGeometry(R, R, h, radialSegments, 1, true), M.concrete, 0, h / 2, 0)
    pb.add(new THREE.CylinderGeometry(R - 0.4, R - 0.4, h, radialSegments, 1, true), M.concreteLight, 0, h / 2, 0)
    pb.add(new THREE.RingGeometry(R - 0.4, R, radialSegments), M.concreteLight, 0, h, 0, -Math.PI / 2)
    pb.add(new THREE.RingGeometry(R - 0.62, R + 0.08, radialSegments), M.concreteLight, 0, h - 0.08, 0, -Math.PI / 2)
    pb.add(new THREE.CircleGeometry(R - 0.4, radialSegments), opts.variant === 'primary' ? M.waterMixed : M.waterClear, 0, h - 0.4, 0, -Math.PI / 2)
    pb.add(new THREE.RingGeometry(R - 1.6, R - 1.0, radialSegments), M.concreteDark, 0, h - 0.3, 0, -Math.PI / 2)
    pb.cyl(1.6, h + 0.6, 0, (h + 0.6) / 2, 0, M.concreteLight, opts.lowGpu ? 14 : 24)
    pb.add(new THREE.TorusGeometry(R - 0.45, 0.035, opts.lowGpu ? 4 : 6, radialSegments), M.railing, 0, h + 0.62, 0, Math.PI / 2)
    pb.add(new THREE.TorusGeometry(R - 0.45, 0.035, opts.lowGpu ? 4 : 6, radialSegments), M.railing, 0, h + 1.02, 0, Math.PI / 2)
    const railPosts = new THREE.InstancedMesh(new THREE.CylinderGeometry(0.035, 0.035, 0.98, opts.lowGpu ? 5 : 7), M.railing, radialSegments)
    const post = new THREE.Object3D()
    for (let i = 0; i < radialSegments; i++) { const angle = i / radialSegments * Math.PI * 2; post.position.set(Math.cos(angle) * (R - 0.45), h + 0.55, Math.sin(angle) * (R - 0.45)); post.updateMatrix(); railPosts.setMatrixAt(i, post.matrix) }
    railPosts.userData.noPick = true; g.add(railPosts)
    const bridge = new THREE.Group(); bridge.name = 'bridge'
    const bp = new PartBuilder()
    bp.boxC(R, 0.5, 1.6, R / 2, h + 0.9, 0, M.grating); bp.boxC(R, 0.06, 0.06, R / 2, h + 2.0, 0.8, M.railing); bp.boxC(R, 0.06, 0.06, R / 2, h + 2.0, -0.8, M.railing)
    for (let x = 0; x <= R; x += opts.lowGpu ? 4 : 2.5) for (const z of [-0.8, 0.8]) bp.boxC(0.055, 1.0, 0.055, x, h + 1.5, z, M.railing)
    bp.boxC(R, 0.07, 0.07, R / 2, h + 1.95, 0.8, M.railing); bp.boxC(R, 0.07, 0.07, R / 2, h + 1.95, -0.8, M.railing)
    bp.box(1.6, 1.3, 1.4, R - 0.8, h + 1.1, 0, M.motorBlue)
    bp.build(bridge); g.add(bridge)
    g.userData.animate = (t, dt, st) => { if (st !== 'fault') bridge.rotation.y -= dt * 0.04 }
  } else if (POOL.has(type)) {
    h = Math.min(h, 6)
    const t = 0.5
    pb.box(w, h, t, 0, 0, -d / 2 + t / 2, M.concrete); pb.box(w, h, t, 0, 0, d / 2 - t / 2, M.concrete)
    pb.box(t, h, d, -w / 2 + t / 2, 0, 0, M.concrete); pb.box(t, h, d, w / 2 - t / 2, 0, 0, M.concrete)
    pb.boxC(w, 0.25, 0.9, 0, h + 0.02, -d / 2 + 0.45, M.concreteLight); pb.boxC(w, 0.25, 0.9, 0, h + 0.02, d / 2 - 0.45, M.concreteLight)
    pb.boxC(0.9, 0.25, d, -w / 2 + 0.45, h + 0.02, 0, M.concreteLight); pb.boxC(0.9, 0.25, d, w / 2 - 0.45, h + 0.02, 0, M.concreteLight)
    pb.box(w - 0.8, 0.28, d - 0.8, 0, 0.02, 0, M.concreteDark)
    const lanes = Math.max(1, Math.round(d / 9))
    for (let i = 1; i < lanes; i++) pb.box(w - 1, h, 0.35, 0, 0, -d / 2 + i * d / lanes, M.concreteLight)
    pb.boxC(w - 1, 0.05, d - 1, 0, h - 0.5, 0, water)
    // 走道板 + 栏杆
    pb.boxC(w, 0.15, 1.4, 0, h + 0.05, d / 2 + 0.7, M.grating)
    const postStep = opts.lowGpu ? 3.2 : 1.8
    for (let x = -w / 2; x <= w / 2; x += postStep) pb.box(0.06, 1.1, 0.06, x, h, d / 2 + 1.35, M.railing)
    pb.boxC(w, 0.06, 0.06, 0, h + 1.1, d / 2 + 1.35, M.railing)
    pb.boxC(w, 0.055, 0.055, 0, h + 0.58, d / 2 + 1.35, M.railing)
    for (let x = -w / 2; x <= w / 2; x += postStep) pb.box(0.06, 1.1, 0.06, x, h, d / 2 - 0.12, M.railing)
    pb.boxC(w, 0.06, 0.06, 0, h + 1.1, d / 2 - 0.12, M.railing)
    // 固定式检修爬梯落在池外墙面，踏步与双侧扶手均并入对应材质批次
    const ladderX = -w / 2 - 0.18
    for (const z of [d / 2 - 1.15, d / 2 + 0.18]) pb.boxC(0.07, h + 0.35, 0.07, ladderX, h / 2, z, M.steel)
    for (let y = 0.5; y < h; y += opts.lowGpu ? 0.9 : 0.55) pb.boxC(0.07, 0.07, 1.25, ladderX, y, d / 2 - 0.48, M.steel)
    pb.box(1.2, h, 1.2, -w / 2 - 0.6, 0, d / 2 + 0.7, M.concreteLight)
  } else {
    // 厂房：分层勒脚、窗框、雨棚、屋架、通风帽与设备检修细节
    const isProcessHouse = HOUSE.has(type), windowStep = opts.lowGpu ? 4.5 : 3
    pb.box(w, h, d, 0, 0, 0, M.wallPanel)
    pb.boxC(w + 0.25, 0.32, d + 0.25, 0, 0.16, 0, M.concreteDark)
    pb.box(w + 0.6, 0.4, d + 0.6, 0, h, 0, M.roof)
    for (let x = -w / 2 + 2; x < w / 2 - 1; x += windowStep) {
      const wx = x + 0.5, wy = Math.min(h - 1.6, h * 0.62)
      pb.boxC(1.9, 1.35, 0.06, wx, wy, d / 2 + 0.045, M.glassTint)
      pb.frame(2.1, 1.55, 0.08, wx, wy, d / 2 + 0.08, 0.08, M.steel)
      pb.boxC(0.05, 1.3, 0.08, wx, wy, d / 2 + 0.09, M.steel)
    }
    const doorX = w / 2 - 3, doorW = isProcessHouse ? 3.6 : 2.8
    pb.boxC(doorW + 0.34, 3.55, 0.1, doorX, 1.78, d / 2 + 0.06, M.concreteDark)
    pb.boxC(doorW, 3.2, 0.12, doorX, 1.62, d / 2 + 0.13, M.steel)
    for (let y = 0.45; y < 3.05; y += 0.48) pb.boxC(doorW - 0.18, 0.035, 0.035, doorX, y, d / 2 + 0.205, M.concreteLight)
    pb.boxC(doorW + 1.1, 0.16, 1.35, doorX, 3.7, d / 2 + 0.68, M.roof)
    for (const x of [doorX - doorW / 2 - 0.35, doorX + doorW / 2 + 0.35]) pb.boxC(0.12, 3.5, 0.12, x, 1.72, d / 2 + 1.18, M.steel)
    for (const side of [-1, 1]) {
      pb.boxC(w + 0.55, 0.12, 0.12, 0, h + 0.25, side * (d / 2 + 0.2), M.concreteLight)
      pb.boxC(0.12, 0.12, d + 0.55, side * (w / 2 + 0.2), h + 0.25, 0, M.concreteLight)
    }
    // 双坡钢屋架脊梁与檩条让兜底厂房保留工业建筑轮廓。
    const roofPitch = Math.atan2(0.75, d / 2), roofSpan = Math.hypot(0.75, d / 2)
    for (const x of [-w / 2 + 1, 0, w / 2 - 1]) for (const side of [-1, 1]) pb.boxC(0.12, 0.12, roofSpan, x, h + 0.625, side * d / 4, M.steel, side * roofPitch)
    pb.boxC(w - 1, 0.18, 0.18, 0, h + 1.0, 0, M.steel)
    const ventCount = opts.lowGpu ? 1 : 2
    for (let i = 0; i < ventCount; i++) {
      const vx = (i - (ventCount - 1) / 2) * Math.min(5, w / 4)
      pb.box(1.5, 0.55, 1.25, vx, h + 0.3, -d / 4, M.steel)
      pb.cyl(0.42, 0.1, vx, h + 0.92, -d / 4, M.concreteDark, opts.lowGpu ? 8 : 12)
      for (let fin = 0; fin < (opts.lowGpu ? 3 : 5); fin++) pb.boxC(1.18, 0.035, 0.045, vx, h + 0.45 + fin * 0.08, d / 2 + 0.08, M.steel)
    }
    if (type === 'deodor') {
      const stackX = w / 2 - 2, stackY = (h + 6) / 2, segments = opts.lowGpu ? 10 : 20
      pb.cyl(0.8, h + 6, stackX, stackY, -d / 4, M.frp, segments)
      for (const y of [h + 1, h + 4.5, h + 5.8]) pb.cyl(0.87, 0.16, stackX, y, -d / 4, M.steel, segments)
      pb.boxC(1.5, 0.12, 1.5, stackX, h + 1.1, -d / 4, M.grating)
      for (const side of [-1, 1]) pb.boxC(0.06, 1.3, 0.06, stackX + side * 0.72, h + 1.75, -d / 4, M.steel)
    }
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
