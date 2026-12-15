// 污泥脱水机房：剖开式门式刚架厂房（+Z 前墙与屋面剖开，+X 山墙开大卷帘门供运泥车通行）
// -X 区：进泥总管 + 2 台进泥螺杆泵 + 三腔式 PAM 絮凝制备投加装置；
// 中部二层平台：3 台卧螺离心脱水机 + 进泥/PAM 管 + 泥饼落料溜槽 + 滤液管 + 顶部单梁检修起重机；
// 底层与 +X 区：水平无轴螺旋输送机 + 倾斜螺旋提升机 + 2 座高架污泥料仓 + 运泥车位（含自卸运泥车）+ 控制柜。
// 泥流方向 +X，操作面 +Z。
import * as THREE from 'three'
import { M } from '../core/materials.js'
import { PartBuilder, textTexture } from '../core/builder.js'
import { mergeGeometries } from 'three/examples/jsm/utils/BufferGeometryUtils.js'
import {
  std, pipe, pipeRun, flange, valve, railLine, stairs, cabinet,
  statusDriver, blinkRed, waterMat, plate, screwGeo, stripeTex,
} from './_kit.js'
import { C, P } from '../core/palette.js'

// 不锈钢（场景无复杂环境贴图，低金属度浅灰以免发黑）
const SS = std(P.stainless, 0.38, 0.35)

export const meta = {
  type: 'sludge_dewater',
  name: '污泥脱水机房',
  refs: [
    '污水厂污泥脱水机房布置：进泥螺杆泵区 + PAM 絮凝制备投加区 + 二层卧螺离心脱水机平台 + 无轴螺旋输送 + 高架污泥料仓 + 运泥车通道',
    '卧螺离心脱水机：底座减振器 + 圆柱/圆锥转鼓外罩 + 主/副驱动电机 + 皮带护罩 + 进泥/加药/滤液/出泥接口',
    '高架污泥料仓：四柱跨车位门架 + 圆筒直段 + 下部锥斗 + 卸料闸板，净高满足自卸运泥车直通接泥',
  ],
  size: { w: 29.0, d: 16.4, h: 9.8 },
}

export function build(opts = {}) {
  const detail = !opts.lowGpu
  const group = new THREE.Group()
  group.name = opts.id || meta.type
  const pb = new PartBuilder()
  const ep = new PartBuilder(), rp = new PartBuilder()
  const enclosure = new THREE.Group(); enclosure.name = 'enclosure'; enclosure.userData.enclosure = true; group.add(enclosure)
  const roof = new THREE.Group(); roof.name = 'roof'; roof.userData.roof = true; group.add(roof)
  const equip = []
  // T23：二层脱水机平台单独成组（分层展开时整体上抬）；检修起重机单独成组并标记为屋顶（去顶时一并隐藏）
  const fp = new PartBuilder(), cp = new PartBuilder()
  const fl2 = new THREE.Group(); fl2.name = 'floor-2'; fl2.userData.keepInCut = true; group.add(fl2)

  const W = 28.0, D = 16.0, X = W / 2, Z = D / 2
  const yf = 0.3, EH = 8.6, RH = 9.5, cut = 1.2
  const wallH = EH - yf

  // ── 1. 门式刚架厂房（后墙/左墙全高带高窗，前墙剖到 1.2m，+X 开 6.4m 宽运泥车卷帘门） ──
  pb.box(W + 0.6, yf, D + 0.6, 0, 0, 0, M.concreteLight)
  // 后墙(-Z) & 左墙(-X)
  pb.box(W, 0.9, 0.22, 0, yf, -Z + 0.11, M.wallPanel)
  ep.box(W, wallH - 0.9, 0.22, 0, yf + 0.9, -Z + 0.11, M.wallPanel)
  pb.box(0.22, 0.9, D - 0.22, -X + 0.11, yf, 0.11, M.wallPanel)
  ep.box(0.22, wallH - 0.9, D - 0.22, -X + 0.11, yf + 0.9, 0.11, M.wallPanel)
  // 高窗带
  for (let x = -X + 2.2; x < X - 2.0; x += 4.2) {
    ep.boxC(2.8, 1.2, 0.04, x, yf + wallH * 0.72, -Z + 0.24, M.glassTint)
    ep.boxC(2.9, 0.06, 0.06, x, yf + wallH * 0.72 - 0.63, -Z + 0.24, M.midGray)
  }
  for (let z = -Z + 2.2; z < Z - 2.0; z += 4.0) {
    ep.boxC(0.04, 1.2, 2.6, -X + 0.24, yf + wallH * 0.72, z, M.glassTint)
  }
  // 压型钢板立缝、檐口收边与高窗横框
  for (let x = -X + 1.1; x < X; x += 1.2) ep.boxC(0.035, wallH - 1.0, 0.035, x, yf + wallH / 2 + 0.45, -Z + 0.12, M.midGray)
  for (let z = -Z + 1.0; z < Z; z += 1.2) ep.boxC(0.035, wallH - 1.0, 0.035, -X + 0.12, yf + wallH / 2 + 0.45, z, M.midGray)
  ep.boxC(W + 0.8, 0.16, 0.55, 0, EH - 0.05, -Z + 0.05, M.darkGray)
  // 前墙(+Z) 剖切矮墙 + 压顶
  pb.box(W, 0.9, 0.22, 0, yf, Z - 0.11, M.wallPanel)
  ep.box(W, cut - 0.9, 0.22, 0, yf + 0.9, Z - 0.11, M.wallPanel)
  ep.box(W + 0.04, 0.05, 0.26, 0, yf + cut, Z - 0.11, M.darkGray)
  // 右墙(+X)：运泥车大门洞 Z ∈ [-3.2, +3.2]，两侧矮墙，门洞上方门楣+半开卷帘门（保持剖切通透）
  const GX = X - 0.11, GW = 6.4, GH = 4.6
  for (const s of [-1, 1]) {
    const segLen = Z - GW / 2 - 0.22
    pb.box(0.22, 0.9, segLen, GX, yf, s * (GW / 2 + segLen / 2), M.wallPanel)
    ep.box(0.22, cut - 0.9, segLen, GX, yf + 0.9, s * (GW / 2 + segLen / 2), M.wallPanel)
    ep.box(0.26, 0.05, segLen, GX, yf + cut, s * (GW / 2 + segLen / 2), M.darkGray)
    ep.box(0.32, GH + 0.9, 0.32, GX, yf, s * (GW / 2 + 0.16), M.midGray) // 大门立柱
  }
  ep.box(0.22, 0.95, GW + 0.64, GX, yf + GH, 0, M.wallPanel)           // 门洞上方门楣彩钢板
  ep.box(0.26, 0.05, GW + 0.68, GX, yf + GH + 0.95, 0, M.darkGray)     // 门楣剖切压顶
  ep.box(0.45, 0.5, GW + 0.4, GX, yf + GH - 0.1, 0, M.darkGray)        // 卷帘门盒
  ep.box(0.08, 1.0, GW - 0.2, GX + 0.04, yf + GH - 1.1, 0, M.midGray)  // 半收起卷帘门帘
  pb.box(2.2, 0.12, GW + 0.6, X + 1.1, 0, 0, M.concreteLight)          // 门外运泥车坡道
  // 装车门外挑雨棚与钢支撑
  ep.boxC(1.65, 0.14, GW + 1.1, X + 0.72, yf + GH + 0.58, 0, M.roof)
  for (const z of [-3.15, 3.15]) ep.boxC(0.12, 1.25, 0.12, X + 1.35, yf + GH, z, M.midGray)

  // 刚架柱、屋面梁与后沿屋面（只遮后 24%，露出全部 3 台脱水机与泵区）
  const colX = [-13.8, -8.2, -2.6, 2.6, 8.2, 13.8]
  for (const x of colX) {
    for (const s of [-1, 1]) ep.box(0.32, wallH, 0.32, x, yf, s * (Z - 0.16), M.midGray)
    for (const s of [-1, 1]) {
      const len = Math.hypot(Z, RH - EH), a = Math.atan2(RH - EH, Z)
      ep.boxC(0.26, 0.38, len, x, (EH + RH) / 2, s * Z / 2, M.midGray, s * a, 0, 0)
    }
  }
  for (const s of [-1, 1]) ep.boxC(W, 0.34, 0.28, 0, EH - 0.17, s * (Z - 0.16), M.midGray)
  {
    const frac = 0.46, len = Math.hypot(Z, RH - EH) * frac, a = Math.atan2(RH - EH, Z)
    rp.boxC(W + 0.4, 0.1, len, 0, EH + (RH - EH) * (frac / 2) + 0.22, -Z + Z * (frac / 2), M.roof, -a, 0, 0)
  }
  // 屋顶除臭集气总管与三台轴流排风机基座
  rp.boxC(12.0, 0.3, 0.32, 0, EH + 0.72, -4.8, M.midGray)
  rp.boxC(0.3, 0.75, 0.32, -5.8, EH + 0.34, -4.8, M.midGray)
  rp.boxC(0.3, 0.75, 0.32, 0, EH + 0.34, -4.8, M.midGray)
  rp.boxC(0.3, 0.75, 0.32, 5.8, EH + 0.34, -4.8, M.midGray)
  compactStaticMeshes(ep.build(enclosure), enclosure); compactStaticMeshes(rp.build(roof), roof)

  // ── 2. 单梁检修起重机（停在二层离心机上方 X = -1.2） ──
  const CY = 7.45
  for (const s of [-1, 1]) cp.boxC(W - 0.6, 0.28, 0.22, 0, CY, s * (Z - 0.55), M.railing)
  cp.boxC(0.45, 0.48, D - 1.1, -1.2, CY + 0.35, 0, M.railing) // 桥架主梁
  for (const sx of [-1, 1]) cp.boxC(0.9, 0.32, 0.28, -1.2 + sx * 0.3, CY + 0.26, Z - 0.65, M.railing)
  cp.boxC(0.65, 0.45, 0.65, -1.2, CY - 0.1, -1.8, M.railing) // 电动葫芦小车
  cp.cyl(0.03, 1.3, -1.2, CY - 0.95, -1.8, M.darkGray, 8)      // 钢丝绳
  cp.boxC(0.18, 0.2, 0.18, -1.2, CY - 1.65, -1.8, M.railing)   // 吊钩滑轮组

  // ── 3. 运泥车位地面标线 + 厂内自卸运泥车（车头朝 +X 大门） ──
  const BAY_X0 = 4.6, BAY_X1 = 13.4, BAY_Z = 0
  for (const s of [-1, 1]) pb.box(BAY_X1 - BAY_X0, 0.015, 0.1, (BAY_X0 + BAY_X1) / 2, yf, BAY_Z + s * 2.0, M.railing)
  for (const x of [BAY_X0, BAY_X1]) pb.box(0.1, 0.015, 4.0, x, yf, BAY_Z, M.railing)
  // 运泥车停在 1# 料仓下方装泥 (中心 X=8.4)
  {
    const tx = 8.4, tz = 0, ty = yf + 0.46
    for (const wx of [tx - 2.1, tx - 0.9, tx + 1.85]) {
      for (const s of [-1, 1]) pb.cyl(0.46, 0.32, wx, ty, tz + s * 1.02, M.darkGray, 16, Math.PI / 2)
    }
    pb.box(5.7, 0.28, 1.8, tx - 0.1, ty + 0.05, tz, M.midGray)                       // 车架大梁
    pb.box(1.55, 1.85, 2.1, tx + 1.95, ty + 0.32, tz, M.motorBlue)                  // 驾驶室
    pb.box(0.06, 0.72, 1.78, tx + 2.74, ty + 1.32, tz, M.glassTint)                 // 前挡风玻璃
    pb.box(3.8, 1.25, 2.2, tx - 0.85, ty + 0.34, tz, M.orange)                      // 自卸货箱
    pb.box(3.55, 0.24, 1.95, tx - 0.85, ty + 1.48, tz, M.orange)                    // 车厢内泥饼
  }

  // ── 4. 二层脱水机钢结构平台（YP = 3.2m）+ 钢梯 + 栏杆 ──
  const PX0 = -4.8, PX1 = 3.2, PZ0 = -5.6, PZ1 = 4.2, PY = 3.2, PT = 0.12
  const yd = PY + PT / 2
  fp.box(PX1 - PX0, PT, PZ1 - PZ0, (PX0 + PX1) / 2, PY - PT / 2, (PZ0 + PZ1) / 2, M.grating)
  for (const z of [PZ0 + 0.15, -1.4, 1.4, PZ1 - 0.15]) {
    fp.boxC(PX1 - PX0, 0.24, 0.16, (PX0 + PX1) / 2, PY - 0.18, z, M.midGray)
  }
  for (const x of [PX0 + 0.2, -0.8, PX1 - 0.2]) {
    for (const z of [PZ0 + 0.2, -1.4, 1.4, PZ1 - 0.2]) {
      // 避开水平螺旋通道 (x≈0.7, z∈[-3.6,0.4])
      if (Math.abs(x + 0.8) < 0.1 && Math.abs(z) < 2) continue
      pb.box(0.18, PY - yf - 0.08, 0.18, x, yf, z, M.midGray)
    }
  }
  // +Z 侧钢梯（从地面 x=2.6 向 -X 爬上二层平台）
  const SX = 2.6, SZ = PZ1 + 0.55
  const run = stairs(pb, SX, SZ, yd, 0.9, { dir: -1, axis: 'x', y0: yf })
  const LX1 = SX - run, LX0 = LX1 - 1.0
  pb.box(1.0, 0.08, 1.1, (LX0 + LX1) / 2, PY - 0.04, SZ, M.grating)
  pb.box(0.14, PY - yf, 0.14, LX0 + 0.08, yf, SZ + 0.46, M.midGray)
  railLine(fp, PX0, PZ1, LX0, PZ1, yd)
  railLine(fp, LX1, PZ1, PX1, PZ1, yd)
  railLine(pb, LX0, PZ1, LX0, SZ + 0.55, yd)
  railLine(pb, LX0, SZ + 0.55, LX1, SZ + 0.55, yd)
  railLine(fp, PX0, PZ0, PX1, PZ0, yd)
  railLine(fp, PX0, PZ0, PX0, PZ1, yd)
  railLine(fp, PX1, PZ0, PX1, PZ1, yd)

  // ── 5. 进泥管道 + 滤液管 + PAM 药管 ──
  const CZ = [-2.5, 0.1, 2.7]  // 3 台离心脱水机中心 Z（全部避开后屋面投影，俯视全可见）
  const PZ_PUMP = [-4.2, -2.2] // 2 台进泥泵 Z
  // 室外进泥总管穿左墙 (-X)
  pipeRun(pb, [[-15.2, 1.0, -3.2], [-12.6, 1.0, -3.2], [-12.6, 1.0, PZ_PUMP[0]], [-12.2, 1.0, PZ_PUMP[0]]], 0.18, M.pipeBrown, 12)
  pipe(pb, [-12.6, 1.0, -3.2], [-12.6, 1.0, PZ_PUMP[1]], 0.18, M.pipeBrown, 12)
  flange(pb, [-15.2, 1.0, -3.2], 'x', 0.28, SS, 0.06)
  valve(pb, [-14.5, 1.0, -3.2], 'x', 0.18, SS, M.motorBlue, { act: 'box' })
  // 泵后进泥立管上二层平台，经母管接 3 台离心机
  for (const z of PZ_PUMP) pipeRun(pb, [[-9.4, 1.0, z], [-8.6, 1.0, z], [-8.6, 1.0, -3.2]], 0.14, M.pipeBrown, 10)
  pipeRun(pb, [[-8.6, 1.0, -3.2], [-6.6, 1.0, -3.2], [-6.6, 4.75, -3.2], [-2.0, 4.75, -3.2], [-2.0, 4.75, 2.7]], 0.14, M.pipeBrown, 12)
  for (const z of CZ) {
    pipeRun(pb, [[-2.0, 4.75, z], [-1.7, 4.75, z], [-1.7, 3.85, z]], 0.08, M.pipeBrown, 8)
    valve(pb, [-1.85, 4.75, z], 'x', 0.08, SS, M.motorBlue, { act: 'box' })
    // 滤液回流支管（平台下方汇流后从 -X 排出）
    pipeRun(pb, [[-1.5, 3.35, z], [-1.5, 2.75, z], [-5.2, 2.75, z]], 0.09, M.pipeGray, 8)
  }
  pipeRun(pb, [[-5.2, 2.75, 2.7], [-5.2, 2.75, -4.8], [-5.2, 0.5, -4.8], [-14.6, 0.5, -4.8]], 0.12, M.pipeGray, 10)
  // PAM 药管到 3 台离心机
  pipeRun(pb, [[-7.4, 1.2, 2.4], [-6.2, 1.2, 2.4], [-6.2, 4.55, 2.4], [-1.3, 4.55, 2.4], [-1.3, 4.55, -2.5]], 0.05, M.pipeGreen, 8)
  for (const z of CZ) pipe(pb, [-1.3, 4.55, z], [-1.3, 3.85, z], 0.04, M.pipeGreen, 8)

  // ── 6. 水平与倾斜螺旋的静态支撑架 + 接料斗 + 料仓顶分配溜槽 ──
  // 水平螺旋位于 X=0.75, Y=1.15, Z ∈ [-3.5, 3.7]
  for (const z of [-3.1, -1.3, 0.7, 2.5]) pb.box(0.55, 0.9, 0.12, 0.75, yf, z, M.midGray)
  pb.boxC(0.7, 0.65, 0.7, 0.92, 0.95, 0, SS) // 水平→倾斜转接集料斗
  // 倾斜提升螺旋从 (X=1.0, Y=0.95, Z=0) 升至 (X=7.6, Y=7.55, Z=0)（+X 布料箱接 1#/2# 仓）
  for (const [x, h] of [[2.8, 2.3], [4.6, 4.1], [6.4, 5.9]]) {
    for (const s of [-1, 1]) pb.box(0.14, h, 0.14, x, yf, s * 0.42, M.midGray)
    pb.boxC(0.16, 0.14, 0.98, x, yf + h, 0, M.midGray)
  }
  // 料仓顶部水平分配溜槽 (连接 X=7.6 到 X=11.4 两个仓顶)
  pb.boxC(4.6, 0.36, 0.5, 9.5, 7.65, 0, SS)
  for (const sx of [7.8, 11.4]) pipe(pb, [sx, 7.47, 0], [sx, 7.05, 0], 0.24, SS, 10)

  // ── 7. 现场控制柜（顶置放大指示灯，全景醒目）+ MCC 柜 + 铭牌 ──
  const lamps = cabinet(pb, group, -5.6, yf, 6.2, { face: '+z', w: 1.0, h: 1.9, d: 0.5 })
  Object.values(lamps).forEach((m, i) => {
    m.scale.setScalar(1.9)
    m.position.set(-5.9 + i * 0.2, yf + 2.15, 6.2) // 移到柜顶一排大号警示灯，故障状态远景一眼可见
  })
  pb.box(0.95, 2.0, 0.5, -4.3, yf, 6.2, M.ivory)
  pb.boxC(0.012, 1.8, 0.012, -4.3, yf + 1.0, 6.46, M.darkGray)
  plate(group, '污泥脱水机房', 0, yf + 0.62, Z + 0.02, 3.8, 0.78, 0)

  compactStaticMeshes(pb.build(group), group)
  fp.build(fl2)
  const crane = new THREE.Group(); crane.name = 'crane'; crane.userData.roof = true; cp.build(crane); group.add(crane)

  // ── 8. 可交互/动画设备（equip） ──
  const rotDiscMat = new THREE.MeshStandardMaterial({
    map: stripeTex(C.orange, C.graphite, 6, true),
    roughness: 0.45,
    metalness: 0.2,
  })

  // 8.1 3 台卧螺离心脱水机 (category: '离心机')
  const rotDrums = [], animatedMeshes = new Set()
  const roofRotors = [], roofFanBases = new PartBuilder()
  const roofGroup = group.getObjectByName('roof')
  for (const x of [-5.8, 5.8]) {
    const fan = new THREE.Group(); fan.name = `deodor-roof-fan-${x}`; fan.userData.roof = true
    roofFanBases.add(new THREE.CylinderGeometry(0.55, 0.68, 0.58, 20, 1, true), M.midGray, x, EH + 0.29, -4.8)
    const rotor = new THREE.Group(); rotor.position.y = 0.58
    const vanes = new PartBuilder()
    for (let i = 0; i < 5; i++) vanes.boxC(0.72, 0.045, 0.12, 0.26, 0, 0, M.steel, 0, i * Math.PI * 2 / 5, 0)
    vanes.build(rotor)
    fan.add(rotor); fan.position.set(x, EH, -4.8); fan.userData.noPick = true; roofGroup.add(fan); roofRotors.push(rotor)
  }
  compactStaticMeshes(roofFanBases.build(roofGroup), roofGroup)
  CZ.forEach((z, idx) => {
    const g = new THREE.Group()
    g.name = `${idx + 1}#卧螺离心脱水机`
    const p = new PartBuilder()
    p.box(3.5, 0.28, 1.32, 0, 0, 0, M.midGray)                           // 机架底座
    p.box(0.42, 0.55, 1.15, -1.35, 0.28, 0, M.midGray)                  // 左端主轴承座+皮带罩
    p.box(0.42, 0.55, 1.15, 1.35, 0.28, 0, M.midGray)                   // 右端差速端罩
    p.cyl(0.46, 1.65, -0.32, 0.88, 0, SS, 20, 0, 0, Math.PI / 2)        // 大圆柱转鼓罩
    p.cyl(0.28, 0.9, 0.95, 0.88, 0, SS, 20, 0, 0, Math.PI / 2, 0.46)    // 圆锥段转鼓罩
    p.boxC(0.56, 1.9, 0.46, 1.25, -0.1, 0, SS)                          // 泥饼落料溜槽穿平台向下
    // 卧螺机检修盖板与螺栓圈，避免误用带式压滤机的叠板结构。
    if (detail) {
      p.add(new THREE.TorusGeometry(0.34, 0.026, 5, 24), M.steel, -0.32, 0.88, 0.48, 0, Math.PI / 2)
      p.cyl(0.12, 0.035, -0.32, 0.88, 0.51, M.darkGray, 12, 0, 0, Math.PI / 2)
      for (let i = 0; i < 8; i++) {
        const a = i * Math.PI / 4
        p.boxC(0.045, 0.045, 0.045, -0.32, 0.88 + Math.sin(a) * 0.29, Math.cos(a) * 0.29, M.steel, a)
      }
      // 检修盖把手、设备铭牌和罩壳分缝加强筋。
      p.boxC(0.24, 0.035, 0.045, -0.32, 1.22, 0.25, M.steel)
      p.boxC(0.28, 0.16, 0.025, 0.76, 1.15, 0.31, M.navy)
      for (const x of [-0.9, -0.3, 0.3]) p.boxC(0.025, 0.035, 0.72, x, 0.9, 0.43, M.steel)
    }
    p.cyl(0.24, 0.68, -1.1, 0.58, -0.58, SS, 14, 0, 0, Math.PI / 2) // 主电机
    p.cyl(0.16, 0.46, 1.15, 0.55, 0.56, SS, 12, 0, 0, Math.PI / 2)  // 副电机
    // 分体轴承座、驱动护罩与机壳冲洗管；细小管夹和喷嘴仅在高细节模式显示。
    p.boxC(0.42, 0.62, 0.56, -1.42, 0.48, -0.52, M.midGray)
    p.boxC(0.42, 0.62, 0.56, 1.42, 0.48, 0.52, M.midGray)
    p.boxC(0.62, 0.42, 0.58, -1.1, 0.88, -0.58, M.darkGray)
    p.cyl(0.075, 0.42, 0.35, 0.52, 0.78, M.pipeBlue, 10, Math.PI / 2)
    p.boxC(0.14, 0.12, 0.14, 0.35, 0.76, 0.78, M.pipeBlue)
    if (detail) {
      p.cyl(0.035, 1.8, -0.55, 1.52, 0.68, M.pipeBlue, 8, 0, 0, Math.PI / 2)
      for (const x of [-1.2, -0.2, 0.8]) {
        p.cyl(0.026, 0.34, x, 1.5, 0.68, M.steel, 6)
        p.cyl(0.045, 0.045, x, 1.32, 0.68, M.pipeBlue, 8)
      }
      p.cyl(0.06, 0.18, -1.3, 1.5, 0.68, SS, 10, 0, 0, Math.PI / 2)
      // 四角减振垫及地脚压板。
      for (const x of [-1.42, 1.42]) for (const z of [-0.48, 0.48]) {
        p.boxC(0.32, 0.08, 0.28, x, -0.18, z, M.rubber)
        p.boxC(0.34, 0.035, 0.3, x, -0.12, z, M.steel)
      }
    }
    p.build(g)

    // 显眼的端盖旋转轮毂（主/副驱动轴端），运行时绕 X 轴旋转
    const pulley = new THREE.Mesh(new THREE.CylinderGeometry(0.26, 0.26, 0.14, 18), rotDiscMat)
    pulley.rotation.z = Math.PI / 2
    pulley.position.set(-1.62, 0.88, 0)
    g.add(pulley)
    rotDrums.push(pulley)
    animatedMeshes.add(pulley)

    g.position.set(-0.5, yd, z)
    fl2.add(g)
    equip.push({ key: `centrifuge-${idx + 1}`, category: '离心机', object: g, label: `${idx + 1}#卧螺离心脱水机` })
  })

  // 8.2 2 台进泥单螺杆泵 (category: '水泵')
  PZ_PUMP.forEach((z, idx) => {
    const g = new THREE.Group()
    g.name = `${idx + 1}#进泥螺杆泵`
    const p = new PartBuilder()
    p.box(2.5, 0.22, 0.66, 0, 0, 0, M.motorBlue)
    p.cyl(0.2, 0.72, -0.8, 0.46, 0, M.motorBlue, 14, 0, 0, Math.PI / 2) // 驱动电机+减速机
    p.cyl(0.16, 1.25, 0.25, 0.46, 0, SS, 14, 0, 0, Math.PI / 2)         // 定子泵腔
    p.cyl(0.2, 0.35, 0.95, 0.5, 0, SS, 14, 0, 0, Math.PI / 2)           // 出口法兰腔
    p.build(g)
    g.position.set(-10.8, yf, z)
    group.add(g)
    equip.push({ key: `pump-${idx + 1}`, category: '水泵', object: g, label: `${idx + 1}#进泥螺杆泵` })
  })

  // 8.3 三腔式 PAM 絮凝制备装置 (category: '加药装置')
  const pamRotors = []
  {
    const g = new THREE.Group()
    g.name = 'PAM 制备投加装置'
    const p = new PartBuilder()
    p.box(3.8, 0.14, 1.5, 0, 0, 0, M.motorBlue)
    p.box(3.5, 1.35, 1.25, -0.1, 0.14, 0, SS)                 // 三腔不锈钢溶药箱
    p.cyl(0.38, 0.62, -1.45, 2.05, 0, SS, 14, 0, 0, 0, 0.14)  // 干粉锥形料斗
    p.cyl(0.38, 0.42, -1.45, 2.55, 0, SS, 14)
    for (const dx of [-0.75, 0.15, 1.05]) {
      p.cyl(0.13, 0.38, dx, 1.8, 0, M.motorBlue, 12)          // 3 台立式搅拌电机
    }
    p.box(0.55, 0.48, 0.5, 2.2, 0.14, -0.25, M.motorBlue)     // 集成计量加药撬
    p.build(g)

    const wPam = waterMat(C.pamLiquid, 0.72)
    const liq = new THREE.Mesh(new THREE.PlaneGeometry(3.35, 1.1), wPam)
    liq.rotation.x = -Math.PI / 2
    liq.position.set(-0.1, 1.5, 0)
    liq.userData.noPick = true
    g.add(liq)

    const rotorMesh = new THREE.InstancedMesh(new THREE.BoxGeometry(0.46, 0.04, 0.12), rotDiscMat, 3)
    const rotorLocations = [-0.75, 0.15, 1.05].map((x, i) => ({ x, angle: i * Math.PI / 3 }))
    const rotorDummy = new THREE.Object3D()
    rotorLocations.forEach((r, i) => { rotorDummy.position.set(r.x, 1.56, 0); rotorDummy.rotation.y = r.angle; rotorDummy.updateMatrix(); rotorMesh.setMatrixAt(i, rotorDummy.matrix) })
    rotorMesh.instanceMatrix.needsUpdate = true; g.add(rotorMesh); pamRotors.push({ mesh: rotorMesh, locations: rotorLocations })

    g.position.set(-9.8, yf, 3.0)
    group.add(g)
    equip.push({ key: 'pam-1', category: '加药装置', object: g, label: 'PAM 制备投加装置' })
  }

  // 8.4 水平收集螺旋输送机 (category: '螺旋输送机')
  let hScrew
  {
    const g = new THREE.Group()
    g.name = '水平污泥螺旋输送机'
    const p = new PartBuilder(), L = 7.2
    p.boxC(0.52, 0.05, L, 0, -0.2, 0, SS)
    for (const s of [-1, 1]) p.boxC(0.04, 0.44, L, s * 0.25, 0, 0, SS)
    p.boxC(0.44, 0.4, 0.4, 0, 0.02, -L / 2 - 0.2, M.motorBlue)
    p.cyl(0.14, 0.48, 0, 0.02, -L / 2 - 0.62, M.motorBlue, 12, Math.PI / 2)
    p.build(g)
    hScrew = new THREE.Mesh(screwGeo(L - 0.2, 0.16, 0.36, 0.024), SS.clone())
    g.add(hScrew)
    animatedMeshes.add(hScrew)
    g.position.set(0.75, 1.25, 0.1)
    group.add(g)
    equip.push({ key: 'conveyor-1', category: '螺旋输送机', object: g, label: '水平污泥螺旋输送机' })
  }

  // 8.5 倾斜无轴螺旋提升机 (category: '螺旋输送机')
  let incScrew
  {
    const g = new THREE.Group()
    g.name = '倾斜污泥螺旋提升机'
    const dx = 6.6, dy = 6.6, len = Math.hypot(dx, dy), ang = Math.atan2(dy, dx)
    const p = new PartBuilder()
    p.boxC(len, 0.05, 0.52, 0, -0.2, 0, SS)
    for (const s of [-1, 1]) p.boxC(len, 0.44, 0.04, 0, 0, s * 0.25, SS)
    p.boxC(0.44, 0.44, 0.44, len / 2 + 0.2, 0.02, 0, M.motorBlue)
    p.cyl(0.15, 0.5, len / 2 + 0.65, 0.02, 0, M.motorBlue, 12, 0, 0, Math.PI / 2)
    p.build(g)
    incScrew = new THREE.Mesh(screwGeo(len - 0.2, 0.16, 0.38, 0.024), SS.clone())
    const incPivot = new THREE.Group()
    incPivot.rotation.y = Math.PI / 2
    incPivot.add(incScrew)
    g.add(incPivot)
    g.position.set(1.0 + dx / 2, 0.95 + dy / 2, 0)
    g.rotation.z = ang
    group.add(g)
    equip.push({ key: 'conveyor-2', category: '螺旋输送机', object: g, label: '倾斜污泥螺旋提升机' })
  }

  // 8.6 2 座高架污泥料仓 (category: '储泥仓')
  ;[7.8, 11.4].forEach((sx, idx) => {
    const g = new THREE.Group()
    g.name = `${idx + 1}#高架污泥料仓`
    const p = new PartBuilder(), R = 1.28, YH = 3.7, CH = 1.35, BH = 2.0
    for (const lx of [-1.2, 1.2]) for (const lz of [-1.95, 1.95]) {
      p.box(0.24, YH - yf, 0.24, lx, yf, lz, SS) // 跨车道门架立柱
    }
    for (const lx of [-1.2, 1.2]) p.boxC(0.24, 0.24, 4.1, lx, YH, 0, SS)
    for (const lz of [-1.95, 1.95]) p.boxC(2.6, 0.24, 0.24, 0, YH, lz, SS)
    p.cyl(R, CH, 0, YH + CH / 2, 0, SS, 20, 0, 0, 0, 0.32)           // 卸料锥斗（上大下小）
    p.cyl(R, BH, 0, YH + CH + BH / 2, 0, SS, 24)                      // 圆柱料仓主体
    p.cyl(R + 0.05, 0.08, 0, YH + CH + BH + 0.04, 0, SS, 24)   // 仓顶盖板
    for (const y of [YH + CH + 0.45, YH + CH + 1.3, YH + CH + 1.85]) p.add(new THREE.TorusGeometry(R + 0.035, 0.035, 6, 24), SS, 0, y, 0, Math.PI / 2)
    // 仓体爬梯、液位视管、除臭支管和锥底卸料阀组
    p.boxC(0.06, BH + CH + 0.8, 0.06, R + 0.14, YH + (BH + CH) / 2, 0, M.midGray)
    p.boxC(0.06, BH + CH + 0.8, 0.06, R + 0.42, YH + (BH + CH) / 2, 0, M.midGray)
    for (let y = YH + 0.2; y < YH + CH + BH + 0.3; y += 0.28) p.boxC(0.34, 0.035, 0.045, R + 0.28, y, 0, M.midGray)
    p.cyl(0.035, BH * 0.72, R + 0.06, YH + CH + BH * 0.5, 0.45, SS, 8)
    p.cyl(0.08, 0.48, 0, YH - 0.22, 0, SS, 12)
    p.boxC(0.12, 0.12, 0.12, 0, YH - 0.48, 0, SS)
    p.cyl(0.09, 0.4, 0, YH + CH + BH + 0.26, 0, SS, 12)
    p.boxC(0.75, 0.18, 0.75, 0, YH - 0.12, 0, M.motorBlue)            // 气动/液压卸料闸门
    p.build(g)
    g.position.set(sx, 0, 0)
    group.add(g)
    equip.push({ key: `silo-${idx + 1}`, category: '储泥仓', object: g, label: `${idx + 1}#高架污泥料仓` })
  })

  group.userData.size = meta.size
  group.userData.labelAnchor = new THREE.Vector3(0, 10.2, 0)
  group.userData.equip = equip
  // T23：分层——1F 地面层（进泥泵/PAM/螺旋输送/料仓）不动，2F 卧螺离心机平台整体上抬
  const fl1 = new THREE.Group(); fl1.name = 'floor-1'; group.add(fl1)
  const mkTag = (fl, text, x, y, z) => {
    const tag = new THREE.Mesh(new THREE.PlaneGeometry(6.4, 1.0), new THREE.MeshBasicMaterial({ map: textTexture(text, { w: 768, h: 120, color: C.labelGlow, bg: 'rgba(6,28,60,0.9)', font: 'bold 54px "PingFang SC","Microsoft YaHei","Noto Sans CJK SC",sans-serif' }), transparent: true, depthTest: false }))
    tag.position.set(x, y, z); tag.visible = false; tag.renderOrder = 12; tag.userData.noPick = true
    fl.add(tag); fl.userData.tag = tag
  }
  mkTag(fl1, '1F · 进泥 / 加药 / 输送', -9.6, 3.0, Z + 0.4)
  mkTag(fl2, '2F · 离心脱水平台', -0.8, PY + 2.3, PZ1 + 0.7)
  group.userData.floors = [fl1, fl2]; group.userData.floorGap = 3
  for (const mesh of rotDrums) {
    const parent = mesh.parent
    compactStaticMeshes(parent.children.filter(child => child.isMesh && !animatedMeshes.has(child)), parent)
  }
  for (const parent of group.children.filter(x => /进泥螺杆泵|PAM 制备|污泥螺旋|高架污泥料仓/.test(x.name))) {
    compactStaticMeshes(parent.children.filter(child => child.isMesh && !animatedMeshes.has(child)), parent)
  }

  const drv = statusDriver(group, lamps, opts.status || 'run')
  group.userData.animate = (t, dt, status) => {
    drv.set(status)
    const st = drv.get()
    if (st === 'run') {
      for (const p of rotDrums) p.rotation.x += dt * 8.0
      for (const set of pamRotors) {
        const rotorDummy = new THREE.Object3D()
        set.locations.forEach((r, i) => { r.angle += dt * 2.2; rotorDummy.position.set(r.x, 1.56, 0); rotorDummy.rotation.y = r.angle; rotorDummy.updateMatrix(); set.mesh.setMatrixAt(i, rotorDummy.matrix) })
        set.mesh.instanceMatrix.needsUpdate = true
      }
      hScrew.rotation.z += dt * 2.8
      incScrew.rotation.z += dt * 2.6
      for (const rotor of roofRotors) rotor.rotation.y += dt * 9
    }
    if (st === 'fault') blinkRed(lamps, t)
  }

  return group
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
