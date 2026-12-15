// 鼓风机房：门式钢架厂房（前墙与屋面剖开）+ 磁悬浮离心鼓风机 5 台（4 用 1 备）+ 出口止回阀/电动蝶阀 + 空气总管引出
// + 变频/MCC 控制柜 + 轴流排风机 + 检修单梁起重机
import * as THREE from 'three'
import { M, lampMat, statusColor } from '../core/materials.js'
import { PartBuilder, roundedBoxGeo } from '../core/builder.js'
import { vents } from '../core/common.js'
import { mergeGeometries } from 'three/examples/jsm/utils/BufferGeometryUtils.js'
import { bioMats, uvBox, wall, canvasTex, railing, pipeRun, pipe, flange, signBoards, setLamp, runK } from './aao_tank.js'
import { C, P } from '../core/palette.js'

export const meta = {
  type: 'blower_house',
  name: '鼓风机房',
  refs: [
    '磁悬浮鼓风机产品结构：主机 + 电控 + 机柜，一体化箱式，磁轴承 + 高速永磁电机 + 三元流叶轮 https://file.jgvogel.cn/2018/08/01/5b6167ad7cae5.pdf',
    'Sulzer HST 磁悬浮离心鼓风机（集成变频器、消音放空阀、触摸屏）https://www.sulzer.com/zh-cn/-/media/files/products/compressors-and-aeration/brochures/hst_turbocompressors_family_e10600.pdf',
    '磁悬浮鼓风机机房布置：多台并列同向摆放、间距≥1500mm、距墙≥1000mm、两侧百叶窗通风、风管包岩棉 https://www.raetts.com/news-show/company-news/65864',
    '磁悬浮鼓风机基础与布局设计：检修空间、软连接、独立支撑管路 http://m.zqblower.cn/article/684.html',
    'HJ 576-2010 鼓风机与鼓风机房条文 https://www.mee.gov.cn/ywgz/fgbz/bz/bzwb/other/hjbhgc/201010/W020130204569098080889.pdf',
  ],
  size: { w: 24, d: 12, h: 8 },
}

export function build(opts = {}) {
  const detail = !opts.lowGpu
  const mats = bioMats()
  const group = new THREE.Group(); group.name = opts.id || meta.type
  const pb = new PartBuilder()
  const ep = new PartBuilder(), rp = new PartBuilder()
  const enclosure = new THREE.Group(); enclosure.name = 'enclosure'; enclosure.userData.enclosure = true; group.add(enclosure)
  const roof = new THREE.Group(); roof.name = 'roof'; roof.userData.roof = true; group.add(roof)
  const equip = []
  const W = 24, D = 12, EH = 7.0, RH = 8.0       // 檐口高 / 屋脊高
  const x0 = -W / 2, x1 = W / 2, z0 = -D / 2, z1 = D / 2
  const FY = 0.3                                    // 室内地坪
  const L = {
    floor: new THREE.MeshStandardMaterial({ color: P.epoxy, roughness: 0.55, metalness: 0.05 }),
    panel: new THREE.MeshStandardMaterial({ color: P.panel, roughness: 0.6, metalness: 0.1, map: canvasTex(64, 64, (g, w, h) => { g.fillStyle = C.panel; g.fillRect(0, 0, w, h); g.fillStyle = C.panelLine; for (let x = 0; x < w; x += 16) g.fillRect(x, 0, 2, h) }) }),
    frame: new THREE.MeshStandardMaterial({ color: P.frame, roughness: 0.45, metalness: 0.4 }),
    roof: new THREE.MeshStandardMaterial({ color: P.roof, roughness: 0.55, metalness: 0.3, side: THREE.DoubleSide }),
    glass: M.glassTint,
    body: new THREE.MeshStandardMaterial({ color: P.white, roughness: 0.38, metalness: 0.12 }),
    accent: new THREE.MeshStandardMaterial({ color: P.blue, roughness: 0.4, metalness: 0.2 }),
    grille: new THREE.MeshStandardMaterial({ color: P.graphite, roughness: 0.6, metalness: 0.4 }),
    airPipe: new THREE.MeshStandardMaterial({ color: P.airPipe, roughness: 0.4, metalness: 0.35 }),
    insul: new THREE.MeshStandardMaterial({ color: P.stainless, roughness: 0.35, metalness: 0.75 }),
  }

  // ---------- 土建与厂房 ----------
  pb.add(uvBox(W + 0.6, FY, D + 0.6, 3), mats.concTop, 0, FY / 2, 0)
  pb.add(new THREE.BoxGeometry(W - 0.4, 0.02, D - 0.4), L.floor, 0, FY + 0.01, 0)
  // 地面通道黄线
  for (const z of [1.9, -2.6]) pb.boxC(W - 2, 0.012, 0.1, 0, FY + 0.025, z, M.floorLine)
  // 钢柱（门式刚架），柱距 6m
  const colX = [-12, -6, 0, 6, 12].map(x => Math.max(x0 + 0.2, Math.min(x1 - 0.2, x)))
  for (const x of colX) for (const z of [z0 + 0.2, z1 - 0.2]) {
    ep.box(0.35, EH - FY, 0.3, x, FY, z, L.frame)
    pb.box(0.6, 0.25, 0.6, x, FY, z, mats.conc)
  }
  // 屋面刚架梁（双坡）
  for (const x of colX) for (const s of [-1, 1]) {
    const len = Math.hypot(D / 2, RH - EH), a = Math.atan2(RH - EH, D / 2)
    ep.add(new THREE.BoxGeometry(0.3, 0.45, len), L.frame, x, (EH + RH) / 2, s * D / 4, s * a, 0, 0)
  }
  // 檩条 + 屋脊
  for (let k = 0; k <= 6; k++) for (const s of [-1, 1]) {
    const f = k / 6, z = s * (D / 2) * (1 - f), y = EH + (RH - EH) * f + 0.28
    rp.boxC(W, 0.14, 0.1, 0, y, z, L.frame)
  }
  // 屋面板：仅后坡后半段（剖开展示内部）
  {
    const len = Math.hypot(D / 2, RH - EH) * 0.55, a = Math.atan2(RH - EH, D / 2)
    const zc = -D / 2 + (D / 2) * 0.275, yc = EH + (RH - EH) * 0.275 + 0.38
    rp.add(new THREE.BoxGeometry(W + 0.6, 0.08, len), L.roof, 0, yc, zc, -a, 0, 0)
  }
  // 防雨檐口、屋顶通风汇管与压型板外墙立缝
  rp.boxC(W + 0.9, 0.14, 0.42, 0, EH - 0.08, -D / 2 - 0.05, L.roof)
  // 深蓝光伏组件排布在完整后坡屋面上，铝合金压边与电池片分格并入 roof 批次。
  if (detail) for (let row = 0; row < 2; row++) for (let col = 0; col < 8; col++) {
    const px = -9.1 + col * 2.6, pz = -5.15 + row * 1.05
    const py = EH + (RH - EH) * (1 + pz / (D / 2)) + 0.48
    rp.boxC(2.38, 0.055, 0.86, px, py, pz, M.navy, -0.12)
    rp.boxC(0.018, 0.058, 0.86, px, py + 0.03, pz, M.steel, -0.12)
  }
  rp.boxC(14.0, 0.28, 0.34, 0, EH + 0.72, -4.3, L.insul)
  rp.boxC(0.28, 0.7, 0.34, -6.8, EH + 0.35, -4.3, L.insul)
  rp.boxC(0.28, 0.7, 0.34, 0, EH + 0.35, -4.3, L.insul)
  rp.boxC(0.28, 0.7, 0.34, 6.8, EH + 0.35, -4.3, L.insul)
  // 后墙（-Z）：1.2m 砌体裙墙 + 压型板 + 高窗带
  pb.add(uvBox(W, 0.9, 0.25, 2), mats.conc, 0, FY + 0.45, z0 + 0.1)
  ep.add(uvBox(W, 0.3, 0.25, 2), mats.conc, 0, FY + 1.05, z0 + 0.1)
  ep.add(uvBox(W, 3.0, 0.12, 2), L.panel, 0, FY + 1.2 + 1.5, z0 + 0.1)
  ep.add(new THREE.BoxGeometry(W, 1.3, 0.06), L.glass, 0, FY + 4.2 + 0.65, z0 + 0.1)
  // 双层隔音观察窗：第二道玻璃及分格压条形成可辨认的中空层。
  if (detail) {
    ep.add(new THREE.BoxGeometry(W - 0.12, 1.16, 0.035), L.glass, 0, FY + 4.85, z0 + 0.19)
    for (let x = x0 + 2; x < x1; x += 4) ep.boxC(0.035, 1.18, 0.045, x, FY + 4.85, z0 + 0.21, M.steel)
  }
  ep.add(uvBox(W, EH - FY - 5.5, 0.12, 2), L.panel, 0, FY + 5.5 + (EH - FY - 5.5) / 2, z0 + 0.1)
  for (let x = x0 + 2; x < x1; x += 2) ep.boxC(0.08, 1.3, 0.12, x, FY + 4.85, z0 + 0.1, L.frame)
  // 侧墙（±X）：-X 侧实墙，+X 侧开卷帘门 + 百叶
  for (const s of [-1, 1]) {
    pb.add(uvBox(0.25, 0.9, D, 2), mats.conc, s * (x1 - 0.1), FY + 0.45, 0)
    ep.add(uvBox(0.25, 0.3, D, 2), mats.conc, s * (x1 - 0.1), FY + 1.05, 0)
    if (s < 0) ep.add(uvBox(0.12, EH - FY - 1.2, D, 2), L.panel, x0 + 0.1, FY + 1.2 + (EH - FY - 1.2) / 2, 0)
    else {
      ep.add(uvBox(0.12, EH - FY - 1.2, D * 0.35, 2), L.panel, x1 - 0.1, FY + 1.2 + (EH - FY - 1.2) / 2, -D / 2 + D * 0.175)
      ep.add(uvBox(0.12, EH - FY - 4.6, D * 0.65, 2), L.panel, x1 - 0.1, FY + 4.6 + (EH - FY - 4.6) / 2, D / 2 - D * 0.325)
      ep.add(uvBox(0.14, 0.25, D * 0.65 - 3.6, 1), L.panel, x1 - 0.1, FY + 4.6, D / 2 - D * 0.325)
    }
    // 山墙三角
    const sh = new THREE.Shape(); sh.moveTo(-D / 2, 0); sh.lineTo(D / 2, 0); sh.lineTo(0, RH - EH); sh.closePath()
    const tg = new THREE.ShapeGeometry(sh); tg.rotateY(Math.PI / 2)
    ep.add(tg, L.panel, s * (x1 - 0.1), EH, 0); ep.add(tg.clone().rotateY(Math.PI), L.panel, s * (x1 - 0.1), EH, 0)
  }
  // +X 卷帘门（半开）
  ep.add(uvBox(0.1, 1.6, 3.4, 0.5), L.insul, x1 - 0.05, FY + 3.4 - 0.8 + 0.4, 2.1)
  ep.boxC(0.4, 0.5, 3.8, x1 - 0.1, FY + 4.35, 2.1, L.frame)
  // 前墙（+Z）剖开：仅裙墙 + 柱间压顶
  pb.add(uvBox(W, 0.9, 0.25, 2), mats.conc, 0, FY + 0.45, z1 - 0.1)
  ep.add(uvBox(W, 0.1, 0.25, 2), mats.conc, 0, FY + 0.95, z1 - 0.1)
  ep.boxC(W, 0.35, 0.3, 0, EH - 0.2, z1 - 0.2, L.frame)
  ep.boxC(W, 0.35, 0.3, 0, EH - 0.2, z0 + 0.2, L.frame)
  // 剖切面（前墙被切的板边示意）
  for (const x of colX) ep.boxC(0.4, 0.06, 0.36, x, FY + 1.03, z1 - 0.1, mats.dark)
  // 室外踏步 + 散水
  pb.add(uvBox(3.8, 0.15, 1.4, 1), mats.concTop, x1 + 0.7, 0.075, 2.1)

  // ---------- 空气总管（后墙侧，包岩棉外护）+ 出机房 ----------
  const HY = 3.6, HZ = z0 + 1.2, HR = 0.38
  // 入口空气过滤筒与圆筒消音段，接入每台机组吸气侧。
  for (const bx of [-8.4, -4.6, -0.8, 3.0, 6.8]) {
    pb.add(new THREE.CylinderGeometry(0.34, 0.34, 0.72, 20, 1, true), L.insul, bx, 1.12, -1.95, Math.PI / 2)
    pb.add(new THREE.TorusGeometry(0.34, 0.035, 4, 16), M.steel, bx, 1.12, -2.31)
    pb.add(new THREE.CylinderGeometry(0.26, 0.32, 0.62, 16), M.white, bx, 1.12, -2.62, Math.PI / 2)
    pb.add(new THREE.CylinderGeometry(0.235, 0.235, 0.04, 16), M.graphite, bx, 1.12, -2.95, Math.PI / 2)
    pb.box(0.12, 0.5, 0.12, bx, FY, -2.3, M.steel)
    if (detail) {
      for (let k = -2; k <= 2; k++) pb.boxC(0.4, 0.022, 0.018, bx, 1.12 + k * 0.07, -2.98, M.steel)
      for (const dx of [-0.24, 0.24]) for (const dy of [-0.24, 0.24]) pb.boxC(0.045, 0.045, 0.04, bx + dx, 1.12 + dy, -2.33, M.steel)
    }
  }
  pipeRun(pb, [[x0 + 2.0, HY, HZ], [x1 - 1.2, HY, HZ], [x1 + 1.5, HY, HZ], [x1 + 1.5, 0.9, HZ], [x1 + 5, 0.9, HZ]], HR, L.insul, { flangeEvery: 4 })
  flange(pb, new THREE.Vector3(x0 + 2.0, HY, HZ), new THREE.Vector3(1, 0, 0), HR, L.insul)
  pb.add(new THREE.SphereGeometry(HR * 1.02, 16, 10, 0, Math.PI), L.insul, x0 + 2.0, HY, HZ, 0, -Math.PI / 2, 0)
  for (let x = x0 + 3; x < x1 - 1; x += 3) { pb.box(0.2, HY - HR - FY, 0.2, x, FY, HZ, L.frame); pb.boxC(0.8, 0.12, 0.25, x, HY - HR - 0.06, HZ, L.frame) }
  pb.box(0.9, 0.6, 1.0, x1 + 1.5, 0, HZ, mats.conc)
  // 总管电动调节阀 + 流量计（出机房前）
  pb.add(new THREE.CylinderGeometry(HR * 1.3, HR * 1.3, 0.25, 24), mats.dark, x1 - 2.4, HY, HZ, 0, 0, Math.PI / 2)
  pb.add(new THREE.BoxGeometry(0.5, 0.5, 0.45), mats.actuator, x1 - 2.4, HY + 0.75, HZ)
  pb.add(new THREE.CylinderGeometry(HR * 1.15, HR * 1.15, 0.6, 24), mats.ss, x1 - 3.8, HY, HZ, 0, 0, Math.PI / 2)
  pb.add(new THREE.BoxGeometry(0.3, 0.25, 0.2), mats.cabinet, x1 - 3.8, HY + 0.6, HZ)
  // 气流指示（总管外半透明流向箭头套管）
  const arrowTex = canvasTex(256, 64, (g, w, h) => {
    g.clearRect(0, 0, w, h); g.fillStyle = 'rgba(80,220,255,0.95)'
    for (let x = 0; x < w; x += 64) { g.beginPath(); g.moveTo(x + 10, 14); g.lineTo(x + 40, 32); g.lineTo(x + 10, 50); g.lineTo(x + 20, 32); g.closePath(); g.fill() }
  }, false)
  arrowTex.repeat.set(10, 2)
  const flowG = new THREE.CylinderGeometry(HR + 0.04, HR + 0.04, x1 - 1.2 - (x0 + 2.0), 20, 1, true)
  // 圆柱 UV：u 绕周向，v 沿轴向 → 旋转贴图使箭头沿轴
  arrowTex.rotation = Math.PI / 2; arrowTex.center.set(0.5, 0.5)
  const flow = new THREE.Mesh(flowG, new THREE.MeshBasicMaterial({ map: arrowTex, transparent: true, opacity: 0.85, depthWrite: false, blending: THREE.AdditiveBlending }))
  flow.rotation.z = Math.PI / 2; flow.position.set((x0 + 2.0 + x1 - 1.2) / 2, HY, HZ); flow.renderOrder = 4; flow.userData.noPick = true
  group.add(flow)

  // ---------- 磁悬浮鼓风机 ×5 ----------
  const BX = [-8.4, -4.6, -0.8, 3.0, 6.8], BW = 1.45, BD = 2.3, BH = 1.95, BZ = -0.2
  const blowers = []
  BX.forEach((bx, i) => {
    const g = new THREE.Group(); g.name = `blower-${i + 1}`
    const b = new PartBuilder()
    const zb = BZ
    // 底座
    b.add(new THREE.BoxGeometry(BW + 0.1, 0.12, BD + 0.1), L.grille, bx, FY + 0.06, zb)
    // 机柜（圆角箱体）
    b.add(roundedBoxGeo(BW, BH - 0.12, BD, 0.05), L.body, bx, FY + 0.12 + (BH - 0.12) / 2, zb)
    // 顶部蓝色饰带 + 前门分缝
    b.add(new THREE.BoxGeometry(BW + 0.02, 0.12, BD + 0.02), L.accent, bx, FY + BH - 0.32, zb)
    b.add(new THREE.BoxGeometry(BW + 0.02, 0.05, BD + 0.02), L.accent, bx, FY + 0.32, zb)
    b.add(new THREE.BoxGeometry(0.012, BH - 0.7, 0.01), L.grille, bx, FY + 0.35 + (BH - 0.7) / 2, zb + BD / 2 + 0.005)
    // HMI 触摸屏 + 急停 + 电源开关
    b.add(new THREE.BoxGeometry(0.42, 0.3, 0.03), L.grille, bx - 0.3, FY + 1.35, zb + BD / 2 + 0.015)
    b.add(new THREE.BoxGeometry(0.36, 0.24, 0.01), M.screen, bx - 0.3, FY + 1.35, zb + BD / 2 + 0.032)
    b.add(new THREE.CylinderGeometry(0.035, 0.04, 0.03, 14), L.accent, bx + 0.05, FY + 1.35, zb + BD / 2 + 0.02, Math.PI / 2, 0, 0)
    b.add(new THREE.BoxGeometry(0.12, 0.16, 0.04), L.grille, bx + 0.35, FY + 1.3, zb + BD / 2 + 0.02)
    // 进风过滤百叶（两侧）+ 冷却风百叶（前门下部）
    for (const s of [-1, 1]) {
      b.add(new THREE.BoxGeometry(0.02, 0.9, 1.4), L.grille, bx + s * (BW / 2 + 0.01), FY + 0.95, zb - 0.2)
      for (let k = 0; k < 9; k++) b.boxC(0.03, 0.03, 1.36, bx + s * (BW / 2 + 0.025), FY + 0.55 + k * 0.1, zb - 0.2, L.body)
    }
    vents(b, bx, FY + 0.42, zb + BD / 2 + 0.012, BW * 0.75, 0.42, 6, L.grille, 'z')
    // 顶部：冷却风扇格栅（风扇单独旋转）、放空消音器、出风口锥管
    b.add(new THREE.CylinderGeometry(0.36, 0.36, 0.05, 24), L.grille, bx, FY + BH + 0.02, zb + 0.55)
    b.add(new THREE.TorusGeometry(0.36, 0.025, 6, 24), L.body, bx, FY + BH + 0.05, zb + 0.55, Math.PI / 2, 0, 0)
    b.add(new THREE.CylinderGeometry(0.16, 0.16, 0.55, 16), L.body, bx + 0.45, FY + BH + 0.28, zb + 0.05)
    b.add(new THREE.CylinderGeometry(0.12, 0.12, 0.08, 12), L.grille, bx + 0.45, FY + BH + 0.58, zb + 0.05)
    b.add(new THREE.CylinderGeometry(0.2, 0.28, 0.35, 20), L.grille, bx, FY + BH + 0.17, zb - 0.7)
    // 铭牌
    b.add(new THREE.BoxGeometry(0.3, 0.12, 0.01), L.accent, bx + 0.35, FY + 1.65, zb + BD / 2 + 0.01)
    // 隔音罩门板压筋、分区散热百叶与空气过滤器端部。
    if (detail) {
      for (let k = 0; k < 6; k++) b.boxC(BW * 0.72, 0.025, 0.018, bx, FY + 0.78 + k * 0.105, zb + BD / 2 + 0.022, M.steel)
      for (const dx of [-0.52, 0.52]) {
        b.boxC(0.05, 0.22, 0.045, bx + dx, FY + 1.08, zb + BD / 2 + 0.05, M.steel)
        for (const dy of [0.55, 1.65]) b.boxC(0.07, 0.11, 0.035, bx + dx, FY + dy, zb + BD / 2 + 0.025, M.midGray)
      }
      for (const dx of [-0.55, 0.55]) for (const dz of [-0.9, 0.9]) b.boxC(0.18, 0.08, 0.18, bx + dx, FY + 0.04, zb + dz, M.rubber)
    }
    compactStaticMeshes(b.build(g), g)
    // 冷却风扇叶
    const fan = new THREE.Mesh(fanGeo(0.3, 5), new THREE.MeshStandardMaterial({ color: P.graphite, roughness: 0.5, metalness: 0.4 }))
    fan.position.set(bx, FY + BH + 0.06, zb + 0.55); fan.userData.noPick = true; g.add(fan)
    // 状态灯
    const lamp = new THREE.Mesh(new THREE.CylinderGeometry(0.06, 0.06, 0.12, 14), lampMat(statusColor.run))
    lamp.position.set(bx - 0.55, FY + BH + 0.08, zb + BD / 2 - 0.15); lamp.userData.noPick = true; g.add(lamp)
    group.add(g); blowers.push({ g, fan, lamp, standby: i === BX.length - 1, ang: i })
    equip.push({ key: `blower-${i + 1}`, category: '鼓风机', object: g, label: `${i + 1}# 磁悬浮鼓风机${i === BX.length - 1 ? '（备用）' : ''}` })
    // 出口管：锥管 -> 软接头 -> 止回阀 -> 电动蝶阀 -> 弯头 -> 总管
    const px = bx, pz = zb - 0.7, py0 = FY + BH + 0.35
    pipeRun(pb, [[px, py0, pz], [px, HY + 1.0, pz], [px, HY + 1.0, HZ], [px, HY + HR * 0.6, HZ]], 0.2, L.insul, { flanges: false })
    pb.add(new THREE.CylinderGeometry(0.24, 0.24, 0.22, 20), mats.black, px, py0 + 0.25, pz)                       // 软接头
    if (detail) for (let q = 0; q < 4; q++) pb.add(new THREE.TorusGeometry(0.245, 0.018, 4, 12), M.steel, px, py0 + 0.17 + q * 0.055, pz, Math.PI / 2)
    pb.add(new THREE.CylinderGeometry(0.27, 0.27, 0.12, 20), mats.dark, px, py0 + 0.75, pz)                        // 止回阀
    pb.add(new THREE.CylinderGeometry(0.27, 0.27, 0.14, 20), mats.dark, px, py0 + 1.25, pz)                        // 蝶阀
    pb.add(new THREE.BoxGeometry(0.3, 0.26, 0.24), mats.actuator, px + 0.38, py0 + 1.25, pz)
    pb.add(new THREE.CylinderGeometry(0.05, 0.05, 0.3, 8), mats.steel, px + 0.2, py0 + 1.25, pz, 0, 0, Math.PI / 2)
    pb.add(new THREE.CylinderGeometry(0.05, 0.05, 0.12, 10), mats.dark, px - 0.24, py0 + 0.95, pz, 0, 0, Math.PI / 2)  // 压力表接口
    pb.add(new THREE.CylinderGeometry(0.08, 0.08, 0.04, 16), mats.cabinet, px - 0.31, py0 + 0.95, pz, 0, 0, Math.PI / 2)
    if (detail) {
      pb.boxC(0.018, 0.085, 0.014, px - 0.338, py0 + 0.96, pz, M.red, 0.4)
      for (const dx of [-0.12, 0.12]) pb.boxC(0.035, 0.035, 0.035, px + 0.38 + dx, py0 + 1.4, pz, M.steel)
    }
    // 电缆桥架落线
    pb.boxC(0.3, 0.08, BD * 0.6, bx - 0.5, 5.6, zb - 0.2, L.frame)
    pb.boxC(0.12, 5.6 - FY - BH, 0.08, bx - 0.5, (5.6 + FY + BH) / 2, zb - 0.9, L.frame)
    // 检修区地面黄框
    for (const s of [-1, 1]) { pb.boxC(0.06, 0.012, BD + 0.9, bx + s * (BW / 2 + 0.45), FY + 0.025, zb + 0.1, M.floorLine); pb.boxC(BW + 0.96, 0.012, 0.06, bx, FY + 0.025, zb + 0.1 + s * (BD / 2 + 0.45), M.floorLine) }
  })
  // 电缆桥架主线
  pb.boxC(BX[BX.length - 1] - BX[0] + 2, 0.1, 0.5, (BX[0] + BX[BX.length - 1]) / 2 - 0.5, 5.6, -0.2 - 0.0, L.frame)

  // ---------- 控制柜（-X 端：变频/MCC/PLC） ----------
  for (let k = 0; k < 6; k++) {
    const z = -3.6 + k * 0.85
    pb.add(uvBox(0.65, 2.2, 0.8, 1), mats.cabinet, x0 + 0.8, FY + 1.1, z)
    pb.boxC(0.02, 1.9, 0.72, x0 + 1.13, FY + 1.15, z, mats.cabinet)
    pb.boxC(0.02, 0.02, 0.6, x0 + 1.15, FY + 2.0, z, L.grille)
    pb.boxC(0.03, 0.12, 0.03, x0 + 1.15, FY + 1.2, z + 0.28, mats.ss)
    if (k === 2) pb.boxC(0.01, 0.22, 0.32, x0 + 1.15, FY + 1.6, z, M.screen)
    else for (let j = 0; j < 3; j++) pb.add(new THREE.CylinderGeometry(0.025, 0.025, 0.02, 10), mats.dark, x0 + 1.15, FY + 1.6, z - 0.15 + j * 0.15, 0, 0, Math.PI / 2)
  }
  pb.boxC(0.8, 0.1, 5.4, x0 + 0.8, FY + 2.3, -1.45, L.frame)
  // 绝缘胶垫
  pb.boxC(1.0, 0.015, 5.2, x0 + 1.7, FY + 0.02, -1.45, mats.black)
  const mainLamp = new THREE.Mesh(new THREE.SphereGeometry(0.1, 14, 10), lampMat(statusColor.run))
  mainLamp.position.set(x0 + 0.8, FY + 2.48, -1.45); mainLamp.userData.noPick = true; group.add(mainLamp)

  // ---------- 轴流排风机（+X 墙上部）与进风百叶（后墙下部） ----------
  const wallFans = []
  for (const z of [-3.6, -1.4]) {
    const fg = new THREE.Group(); fg.name = `exhaust-fan-${wallFans.length + 1}`
    const f = new PartBuilder()
    f.add(new THREE.CylinderGeometry(0.5, 0.5, 0.35, 24, 1, true), L.frame, x1 - 0.3, 5.6, z, 0, 0, Math.PI / 2)
    f.add(new THREE.BoxGeometry(0.06, 1.15, 1.15), L.frame, x1 - 0.12, 5.6, z)
    f.add(new THREE.CylinderGeometry(0.12, 0.12, 0.3, 14), L.frame, x1 - 0.32, 5.6, z, 0, 0, Math.PI / 2)
    f.build(fg)
    const blade = new THREE.Mesh(fanGeo(0.45, 6), new THREE.MeshStandardMaterial({ color: P.steelLight, roughness: 0.4, metalness: 0.6, side: THREE.DoubleSide }))
    blade.rotation.z = Math.PI / 2; blade.position.set(x1 - 0.45, 5.6, z); blade.userData.noPick = true
    const spin = new THREE.Group(); spin.position.copy(blade.position); blade.position.set(0, 0, 0); spin.add(blade); fg.add(spin)
    group.add(fg); wallFans.push(spin)
    equip.push({ key: fg.name, category: '风机', object: fg, label: '轴流排风机' })
  }
  for (let x = x0 + 3; x < x1 - 2; x += 6) {
    ep.boxC(1.6, 0.9, 0.05, x, FY + 1.7, z0 + 0.04, L.grille)
    for (let k = 0; k < 6; k++) ep.boxC(1.56, 0.04, 0.08, x, FY + 1.33 + k * 0.15, z0 + 0.0, L.panel)
  }
  for (let x = x0 + 1.5; x <= x1 - 1.5; x += 1.5) ep.boxC(0.04, EH - FY - 1.5, 0.035, x, FY + (EH - FY) / 2 + 0.25, z0 + 0.14, L.frame)

  // ---------- 检修单梁起重机（沿 X 行走） ----------
  const crane = new THREE.Group(); crane.name = 'crane'
  {
    const c = new PartBuilder(), cy = 6.2
    c.boxC(0.4, 0.5, D - 0.8, 0, cy, 0, mats.yellow)
    for (const s of [-1, 1]) c.boxC(1.4, 0.4, 0.4, 0, cy, s * (D / 2 - 0.6), mats.yellow)
    c.boxC(0.6, 0.5, 0.6, 0, cy - 0.5, -0.2, mats.dark)
    c.add(new THREE.CylinderGeometry(0.15, 0.15, 0.6, 14), mats.dark, 0, cy - 0.5, -0.2, Math.PI / 2, 0, 0)
    c.add(new THREE.CylinderGeometry(0.012, 0.012, 2.2, 6), mats.dark, 0, cy - 1.85, -0.2)
    c.add(new THREE.TorusGeometry(0.1, 0.03, 6, 12, Math.PI * 1.5), mats.yellow, 0, cy - 3.0, -0.2)
    // 工字梁上下翼缘、端梁行走轮及轨道止挡；随行车整体运动。
    if (detail) {
      for (const y of [cy - 0.25, cy + 0.25]) c.boxC(0.65, 0.07, D - 0.8, 0, y, 0, M.yellow)
      for (const s of [-1, 1]) for (const x of [-0.5, 0.5]) c.add(new THREE.CylinderGeometry(0.14, 0.14, 0.12, 12), M.steel, x, cy - 0.18, s * (D / 2 - 0.6), Math.PI / 2)
    }
    compactStaticMeshes(c.build(crane), crane); group.add(crane)
    for (const s of [-1, 1]) {
      pb.boxC(W - 0.6, 0.3, 0.3, 0, cy - 0.35, s * (D / 2 - 0.6), L.frame)
      if (detail) for (const x of [-11, 11]) pb.boxC(0.16, 0.3, 0.38, x, cy - 0.08, s * (D / 2 - 0.6), M.rubber)
      for (const x of colX) pb.boxC(0.4, 0.15, 0.4, x, cy - 0.57, s * (D / 2 - 0.45), L.frame)
    }
  }
  crane.position.x = x0 + 3.2

  group.add(signBoards([{ text: '鼓风机房', x: 0, y: EH + 0.35, z: z1 - 0.02, w: 5, h: 0.9, bg: C.labelBg }]))

  compactStaticMeshes(ep.build(enclosure), enclosure); compactStaticMeshes(rp.build(roof), roof); compactStaticMeshes(pb.build(group), group)
  const roofGroup = group.getObjectByName('roof'), roofFans = []
  const roofFanBases = new PartBuilder()
  for (const x of [-7.5, -2.5, 2.5, 7.5]) {
    const fan = new THREE.Group(); fan.name = `roof-cooling-fan-${x}`; fan.userData.roof = true
    roofFanBases.add(new THREE.CylinderGeometry(0.58, 0.72, 0.5, 24, 1, true), L.grille, x, EH + 0.25, -4.3)
    roofFanBases.add(new THREE.TorusGeometry(0.58, 0.035, 6, 24), L.body, x, EH + 0.5, -4.3, Math.PI / 2)
    const rotor = new THREE.Group(); rotor.position.y = 0.5
    const vanes = new PartBuilder()
    for (let i = 0; i < 6; i++) vanes.boxC(0.76, 0.04, 0.13, 0.28, 0, 0, L.insul, 0, i * Math.PI / 3, 0)
    vanes.build(rotor)
    fan.add(rotor); fan.position.set(x, EH + 0.4, -4.3); fan.userData.noPick = true; roofGroup.add(fan); roofFans.push(rotor)
  }
  compactStaticMeshes(roofFanBases.build(roofGroup), roofGroup)
  if (opts.scale) group.scale.setScalar(opts.scale)
  group.userData.size = meta.size
  group.userData.labelAnchor = new THREE.Vector3(0, RH + 1.2, 0)
  group.userData.equip = equip
  let status = opts.status || 'run', stormBoost = false
  const unitState = i => {
    const b = blowers[i]
    if (status === 'run') return b.standby ? (stormBoost ? 'run' : 'idle') : 'run'
    if (status === 'fault') return i === 1 ? 'fault' : (b.standby ? 'run' : 'run')   // 2# 故障，备用机自动投入
    return status
  }
  group.userData.setStatus = s => {
    status = s
    blowers.forEach((b, i) => setLamp(b.lamp, unitState(i)))
    setLamp(mainLamp, s)
  }
  group.userData.setStatus(status)
  group.userData.animate = (t, dt, st, stormIntensity = 0) => {
    if (st && st !== status) group.userData.setStatus(st)
    const boost = status === 'run' && stormIntensity > 0.65
    if (boost !== stormBoost) { stormBoost = boost; group.userData.setStatus(status) }
    const k = runK(status)
    blowers.forEach((b, i) => {
      const us = unitState(i), kk = runK(us) >= 1 ? 1 : 0
      b.ang += dt * 14 * kk; b.fan.rotation.y = b.ang
      b.g.position.y = kk ? Math.sin(t * 90 + i) * 0.0015 : 0
      b.lamp.visible = us === 'fault' ? Math.floor(t * 3) % 2 === 0 : true
    })
    for (const f of wallFans) f.rotation.x += dt * 10 * (k > 0 || status === 'fault' ? 1 : 0)
    for (const fan of roofFans) fan.rotation.y += dt * (status === 'maint' ? 0 : (stormBoost ? 18 : 11))
    const kf = status === 'maint' ? 0 : status === 'idle' ? 0.4 : 1
    arrowTex.offset.x = -t * (stormBoost ? 1.1 : 0.6) * kf
    flow.visible = kf > 0
    flow.material.opacity = 0.35 + 0.5 * kf
    mainLamp.visible = status === 'fault' ? Math.floor(t * 2.5) % 2 === 0 : true
    crane.position.x = x0 + 3.2 + (status === 'maint' ? (Math.sin(t * 0.25) * 0.5 + 0.5) * 10 : 0)
  }
  return group
}

// 扇叶几何（绕 Y 轴旋转）
function fanGeo(r, n) {
  const list = []
  for (let i = 0; i < n; i++) {
    const b = new THREE.BoxGeometry(r * 0.85, 0.015, r * 0.32); b.translate(r * 0.5, 0, 0); b.rotateX(0.35); b.rotateY(i * Math.PI * 2 / n)
    list.push(b.toNonIndexed())
  }
  const h = new THREE.CylinderGeometry(r * 0.18, r * 0.18, 0.06, 14); list.push(h.toNonIndexed())
  for (const g of list) for (const k of Object.keys(g.attributes)) if (!['position', 'normal', 'uv'].includes(k)) g.deleteAttribute(k)
  return mergeGeometries(list)
}

// 仅在同一静态层内合批；保留材质参数并把各构件原色写入线性顶点色。
// 动画件、状态灯、透明件和实例网格由调用方保留，避免合批冻结设备状态。
function compactStaticMeshes(meshes, parent) {
  const batches = new Map()
  for (const mesh of meshes) {
    const m = mesh.material
    if (!mesh.isMesh || mesh.isInstancedMesh || Array.isArray(m) || m.transparent || m.map || m.vertexColors || Object.keys(mesh.userData).length) continue
    const key = [m.type, m.roughness, m.metalness, m.side, m.shadowSide, m.opacity, m.alphaTest, m.depthWrite, m.depthTest, m.blending, m.toneMapped, m.flatShading, m.wireframe, m.emissive?.getHex(), m.emissiveIntensity, mesh.castShadow, mesh.receiveShadow, mesh.renderOrder, mesh.visible, JSON.stringify(m.userData)].join(':')
    if (!batches.has(key)) batches.set(key, [])
    batches.get(key).push(mesh)
  }
  for (const batch of batches.values()) {
    if (batch.length < 2) continue
    const geometries = batch.map(mesh => {
      mesh.updateMatrix()
      const g = mesh.geometry.index ? mesh.geometry.toNonIndexed() : mesh.geometry.clone()
      g.applyMatrix4(mesh.matrix)
      const colors = new Float32Array(g.attributes.position.count * 3), c = mesh.material.color
      for (let i = 0; i < colors.length; i += 3) { colors[i] = c.r; colors[i + 1] = c.g; colors[i + 2] = c.b }
      g.setAttribute('color', new THREE.BufferAttribute(colors, 3))
      return g
    })
    const geometry = mergeGeometries(geometries, false)
    geometries.forEach(g => g.dispose())
    if (!geometry) continue
    const source = batch[0], material = source.material.clone()
    material.color.setHex(0xffffff); material.vertexColors = true
    const merged = new THREE.Mesh(geometry, material)
    merged.castShadow = source.castShadow; merged.receiveShadow = source.receiveShadow
    merged.renderOrder = source.renderOrder; merged.visible = source.visible
    for (const mesh of batch) { parent.remove(mesh); mesh.geometry.dispose(); mesh.material.dispose() }
    parent.add(merged)
  }
}
