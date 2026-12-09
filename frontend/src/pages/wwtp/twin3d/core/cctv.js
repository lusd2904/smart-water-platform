// 三维摄像头（T23-T）：程序化 CCTV 模型。厂内工艺单元用「立杆 + 球机」，周界 / 厂外机位用「立杆 + 枪机」。
// 指示灯：在线青（P.sel）、离线灰（P.offline）、有待处理识别事件时红色闪烁（P.fault），底部告警光圈同步闪烁。
// 约定：局部 +Z 为镜头朝向；group.rotation.y 定朝向，pivot.rotation.x 定俯角；userData.eyeWorld() 给出镜头世界坐标。
// 共享几何体 / 材质为模块级缓存；world.dispose 统一释放后再次使用时 three 会自动重新上传，安全。
import * as THREE from 'three'
import { P } from './palette.js'

export const CAM_SCALE = 1.7          // 视觉放大：真实尺寸在全景镜头下过小，按图标尺度放大
const S = CAM_SCALE
export const POLE_H = 5.5 * S
const ARM = 0.9 * S

let G = null, M = null
function shared() {
  if (G) return { G, M }
  const cone = new THREE.ConeGeometry(4.2 * S, 11 * S, 4, 1, true)
  cone.rotateY(Math.PI / 4); cone.rotateX(-Math.PI / 2); cone.translate(0, 0, 5.5 * S); cone.scale(1, 0.58, 1)
  G = {
    base: new THREE.CylinderGeometry(0.32 * S, 0.4 * S, 0.14 * S, 16),
    pole: new THREE.CylinderGeometry(0.07 * S, 0.1 * S, POLE_H, 12),
    arm: new THREE.BoxGeometry(0.1 * S, 0.1 * S, ARM),
    mount: new THREE.CylinderGeometry(0.06 * S, 0.06 * S, 0.22 * S, 10),
    housing: new THREE.CylinderGeometry(0.27 * S, 0.27 * S, 0.16 * S, 24),
    dome: new THREE.SphereGeometry(0.25 * S, 24, 12, 0, Math.PI * 2, Math.PI / 2, Math.PI / 2),
    body: new THREE.BoxGeometry(0.26 * S, 0.26 * S, 0.72 * S),
    shade: new THREE.BoxGeometry(0.34 * S, 0.04 * S, 0.86 * S),
    lens: new THREE.CircleGeometry(0.1 * S, 20),
    lamp: new THREE.SphereGeometry(0.08 * S, 12, 8),
    ring: new THREE.RingGeometry(1.0 * S, 1.4 * S, 40).rotateX(-Math.PI / 2),
    cone,
    hit: new THREE.BoxGeometry(1.3 * S, POLE_H + 1.0 * S, 2.2 * S),
  }
  const std = (color, roughness, metalness, extra = {}) => new THREE.MeshStandardMaterial({ color, roughness, metalness, ...extra })
  M = {
    pole: std(P.steel, 0.45, 0.7),
    base: std(P.concreteDark, 0.9, 0),
    body: std(P.white, 0.35, 0.15),
    dark: std(P.graphite, 0.45, 0.3),
    glass: std(P.black, 0.05, 0.6, { transparent: true, opacity: 0.88 }),
    hit: new THREE.MeshBasicMaterial({ visible: false }),
  }
  return { G, M }
}

const lampColor = (online, pending) => (!online ? P.offline : pending ? P.fault : P.sel)

// kind: 'dome' 球机 | 'bullet' 枪机
export function buildCctv({ kind = 'dome', online = true, pending = false } = {}) {
  const { G, M } = shared()
  const g = new THREE.Group(); g.name = 'cctv'
  const mesh = (geo, mat, x = 0, y = 0, z = 0, parent = g) => {
    const m = new THREE.Mesh(geo, mat); m.position.set(x, y, z); m.castShadow = true; m.userData.noPick = true; parent.add(m); return m
  }
  mesh(G.base, M.base, 0, 0.07 * S, 0).castShadow = false
  mesh(G.pole, M.pole, 0, POLE_H / 2, 0)
  mesh(G.arm, M.pole, 0, POLE_H - 0.1 * S, ARM / 2)
  // 云台：俯仰在 pivot 上
  const pivot = new THREE.Group(); pivot.position.set(0, POLE_H - 0.1 * S, ARM); g.add(pivot)
  const c0 = lampColor(online, pending)
  const lampMat = new THREE.MeshStandardMaterial({ color: c0, emissive: c0, emissiveIntensity: 0.9, roughness: 0.3 })
  let lamp
  if (kind === 'bullet') {
    mesh(G.mount, M.dark, 0, -0.08 * S, 0, pivot)
    const head = new THREE.Group(); head.position.set(0, -0.3 * S, 0.12 * S); pivot.add(head)
    mesh(G.body, M.body, 0, 0, 0, head)
    mesh(G.shade, M.dark, 0, 0.16 * S, 0.05 * S, head)
    mesh(G.lens, M.glass, 0, 0, 0.361 * S, head).castShadow = false
    lamp = mesh(G.lamp, lampMat, 0.1 * S, 0.24 * S, -0.28 * S, head)
  } else {
    mesh(G.mount, M.pole, 0, -0.1 * S, 0, pivot)
    mesh(G.housing, M.body, 0, -0.26 * S, 0, pivot)
    mesh(G.dome, M.glass, 0, -0.33 * S, 0, pivot).castShadow = false
    lamp = mesh(G.lamp, lampMat, 0, -0.12 * S, 0.27 * S, pivot)
  }
  lamp.castShadow = false
  // 视场锥（悬停 / 打开弹窗时显示）
  const coneMat = new THREE.MeshBasicMaterial({ color: P.sel, transparent: true, opacity: 0.1, depthWrite: false, side: THREE.DoubleSide, fog: false })
  const cone = mesh(G.cone, coneMat, 0, -0.3 * S, 0.2 * S, pivot); cone.castShadow = false; cone.visible = false; cone.renderOrder = 3
  // 待处理事件光圈
  const ringMat = new THREE.MeshBasicMaterial({ color: P.fault, transparent: true, opacity: 0.5, depthWrite: false, side: THREE.DoubleSide })
  const ring = mesh(G.ring, ringMat, 0, 0.08, 0); ring.castShadow = false; ring.renderOrder = 2
  // 拾取包围盒（不可见，比模型宽松，便于全景下点中）
  const hit = new THREE.Mesh(G.hit, M.hit); hit.position.set(0, (POLE_H + 1.0 * S) / 2, ARM / 2); hit.userData.cctvHit = true; g.add(hit)

  const st = { online, pending, hover: false, active: false }
  const apply = () => {
    const c = lampColor(st.online, st.pending); lampMat.color.setHex(c); lampMat.emissive.setHex(c)
    lampMat.emissiveIntensity = st.online ? 0.9 : 0.12
    ring.visible = st.pending
    cone.visible = st.hover || st.active
    coneMat.opacity = st.active ? 0.16 : 0.1
    g.scale.setScalar(st.hover || st.active ? 1.15 : 1)
  }
  apply()
  g.userData.pivot = pivot
  g.userData.cone = cone
  g.userData.state = st
  g.userData.setState = o => { Object.assign(st, o); apply() }
  // 镜头世界坐标（取景用）
  g.userData.eyeWorld = (v = new THREE.Vector3()) => { g.updateMatrixWorld(true); return pivot.localToWorld(v.set(0, -0.3 * S, 0.55 * S)) }
  g.userData.update = t => {
    if (!st.pending) return
    const k = 0.5 + 0.5 * Math.sin(t * 7)
    if (st.online) lampMat.emissiveIntensity = 0.25 + 1.5 * k
    ringMat.opacity = 0.18 + 0.5 * k
    const r = 1 + 0.12 * k; ring.scale.set(r, 1, r)
  }
  g.userData.dispose = () => { lampMat.dispose(); coneMat.dispose(); ringMat.dispose() }
  return g
}

// 朝向：让局部 +Z 水平指向 target，并按高差设置俯角
export function aimCctv(g, target) {
  const dx = target.x - g.position.x, dz = target.z - g.position.z
  g.rotation.y = Math.atan2(dx, dz)
  const dist = Math.max(1, Math.hypot(dx, dz))
  const dy = (g.position.y + POLE_H) - (target.y ?? 0)
  g.userData.pivot.rotation.x = THREE.MathUtils.clamp(Math.atan2(dy, dist), 0.08, 1.0)
}
