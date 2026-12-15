// MBR 膜池：多廊道倒角池体 + 黄色安全护栏走道桥 + 浸没式帘式中空纤维膜组器（SUS304 吊装架、帘式膜片排布质感、底部穿孔吹扫）
// + 产水集水真空抽吸管道阀门（真空引水罐、电磁流量计、真空表、抽吸离心泵）+ 膜清洗加药 + 膜池电动桥式吊车
import * as THREE from 'three'
import { mergeGeometries } from 'three/examples/jsm/utils/BufferGeometryUtils.js'
import { M } from '../core/materials.js'
import { PartBuilder } from '../core/builder.js'
import {
  bioMats, uvBox, wall, canvasTex, railing, railingBroken, pipe, pipeRun, flange, valve, walkway, stair,
  bubbleField, boilField, waterSurface, signBoards, controlBox, setLamp, runK, rng,
} from './aao_tank.js'
import { C, P } from '../core/palette.js'

export const meta = {
  type: 'mbr_tank',
  name: 'MBR 膜池',
  refs: [
    'HJ 2010-2011 膜生物法污水处理工程技术规范（膜组器距池壁≥300mm、顶部距水面≥400mm、抽吸泵间歇出水）https://www.mee.gov.cn/ywgz/fgbz/bz/bzwb/other/hjbhgc/201110/W020120130568636516653.pdf',
    '海普润 MBR 帘式膜组件与组器手册（SUS304 膜支架 + ABS 集水管 + 膜片）https://library.jianglaiwang.com/upload/jlw-mall/pdf/201807271701368258_1200022.pdf',
    '膜天膜帘式膜设计导则：单元框架、产水集合管、曝气支管开孔向下 https://m.book118.com/html/2017/0524/108708579.shtm',
    'OMBR 帘式微滤膜手册：分廊道布置、单廊道≤10 组器、膜池上方吊装设备 http://www.owcycle.cn/static/upload/file/20221206/1670291263460649.pdf',
    'SPERTA MemCass MBR cassette 实物照片 https://spertasystems.com/product/sperta-memcass-mbr-cassette/',
  ],
  size: { w: 38, d: 22, h: 7.2 },
}

let _fiberTex
function fiberTex() {
  if (_fiberTex) return _fiberTex
  const R = rng(71)
  _fiberTex = canvasTex(256, 256, (g, w, h) => {
    g.fillStyle = C.white; g.fillRect(0, 0, w, h)
    // 帘式膜丝束分束明暗条纹（模拟中空纤维微束垂直排布质感）
    for (let x = 0; x < w; x += 2) {
      const bundle = Math.sin(x / w * Math.PI * 16) * 0.5 + 0.5
      const a = 0.08 + bundle * 0.16 + R() * 0.22
      g.fillStyle = `rgba(138,148,158,${a.toFixed(3)})`
      g.fillRect(x, 0, 1, h)
    }
    // 底部与顶部活性污泥微染色渐变
    const bot = g.createLinearGradient(0, h * 0.72, 0, h)
    bot.addColorStop(0, 'rgba(118,106,84,0)'); bot.addColorStop(1, 'rgba(110,98,76,0.28)')
    g.fillStyle = bot; g.fillRect(0, h * 0.72, w, h * 0.28)
    // 上下环氧树脂浇注端头与中间束缚带
    g.fillStyle = 'rgba(72,112,148,0.85)'; g.fillRect(0, 0, w, h * 0.075); g.fillRect(0, h * 0.925, w, h * 0.075)
    g.fillStyle = 'rgba(205,214,224,0.85)'; g.fillRect(0, h * 0.48, w, h * 0.035)
    g.fillStyle = 'rgba(90,102,116,0.45)'; g.fillRect(0, h * 0.075, w, 2); g.fillRect(0, h * 0.925 - 2, w, 2)
  })
  return _fiberTex
}

// 45° 倒角混凝土压顶（沿 X 或 Z 挤出，UV 按米平铺）
function chamferCoping(pb, len, w, h, x, y, z, axis, mat, ch = 0.06, tile = 2) {
  const s = new THREE.Shape()
  const hw = w / 2
  s.moveTo(-hw, 0); s.lineTo(hw, 0)
  s.lineTo(hw, Math.max(0.02, h - ch)); s.lineTo(hw - ch, h)
  s.lineTo(-hw + ch, h); s.lineTo(-hw, Math.max(0.02, h - ch))
  s.closePath()
  const g = new THREE.ExtrudeGeometry(s, { depth: len, bevelEnabled: false, steps: 1 })
  g.translate(0, 0, -len / 2)
  const uv = g.attributes.uv
  for (let i = 0; i < uv.count; i++) uv.setXY(i, uv.getX(i) / tile, uv.getY(i) / tile)
  const ry = axis === 'x' ? Math.PI / 2 : 0
  pb.add(g, mat, x, y, z, 0, ry, 0)
}

// 池角 45° 八字倒角柱（竖向棱柱）
function cornerHaunch(pb, size, h, x, y, z, rotY, mat) {
  const s = new THREE.Shape()
  s.moveTo(0, 0); s.lineTo(size, 0); s.lineTo(0, size); s.closePath()
  const g = new THREE.ExtrudeGeometry(s, { depth: h, bevelEnabled: false, steps: 1 })
  g.rotateX(-Math.PI / 2)
  pb.add(g, mat, x, y, z, 0, rotY, 0)
}

// 真空/产水管线带法兰电动蝶阀 + 真空压力表
function suctionValve(pb, p, dir, r, mats, electric = true) {
  valve(pb, p, dir, r, mats, electric)
  // 阀体旁加装小型真空表（表盘+表杆）
  const gx = p.x + (Math.abs(dir.x) > 0.5 ? 0 : 0.16)
  const gy = p.y + (Math.abs(dir.y) > 0.5 ? 0.12 : 0.22)
  const gz = p.z + (Math.abs(dir.z) > 0.5 ? 0 : 0.16)
  pb.cyl(0.015, 0.14, gx, gy, gz, mats.ss, 8)
  pb.add(new THREE.CylinderGeometry(0.075, 0.075, 0.04, 14), mats.cabinet, gx, gy + 0.09, gz, Math.PI / 2, 0, 0)
}

export function build(opts = {}) {
  const mats = bioMats()
  const detail = !opts.lowGpu
  const group = new THREE.Group(); group.name = opts.id || meta.type
  const pb = new PartBuilder()
  const equip = []
  const HT = 5.0, WY = 4.4, tO = 0.45, tI = 0.3, NL = 4
  const D = meta.size.d, zIn = D / 2 - tO / 2
  const xL = -19, xT0 = -16.8, xT1 = 6.0            // 池体 x 范围；xT0 为进水渠墙，xT1 为池末端墙
  const xG1 = 19                                     // 设备间末端
  const laneW = (2 * zIn - tO - (NL - 1) * tI) / NL
  const laneZ = [], wallZ = []
  for (let i = 0; i < NL; i++) laneZ.push(-zIn + tO / 2 + laneW / 2 + i * (laneW + tI))
  for (let i = 1; i < NL; i++) wallZ.push(-zIn + tO / 2 + i * laneW + (i - 0.5) * tI)

  // ---------- 土建（多廊道池壁倒角、外墙扶壁柱、压顶倒角） ----------
  pb.add(uvBox(xT1 - xL + 0.4, 0.3, D + 0.4, 4), mats.floor, (xL + xT1) / 2, -0.13, 0)
  for (const s of [-1, 1]) {
    wall(pb, xT1 - xL, HT, tO, (xL + xT1) / 2, 0, s * zIn, mats.conc)
    chamferCoping(pb, xT1 - xL + 0.4, 1.24, 0.18, (xL + xT1) / 2, HT, s * (zIn + 0.1), 'x', mats.concTop, 0.07)
    // 外墙扶壁柱（带斜倒角顶帽）
    for (let x = xL + 1.4; x <= xT1 - 1.0; x += 5.4) {
      pb.add(uvBox(0.45, HT - 0.18, 0.28, 2), mats.conc, x, (HT - 0.18) / 2, s * (zIn + tO / 2 + 0.12))
      chamferCoping(pb, 0.45, 0.34, 0.18, x, HT - 0.18, s * (zIn + tO / 2 + 0.12), 'x', mats.concTop, 0.06)
    }
  }
  wall(pb, tO, HT, D, xL + tO / 2, 0, 0, mats.conc)
  wall(pb, tO, HT, D, xT1, 0, 0, mats.conc)
  chamferCoping(pb, D - 0.6, 1.24, 0.18, xL + 0.5, HT, 0, 'z', mats.concTop, 0.07)
  chamferCoping(pb, D - 0.6, 1.64, 0.18, xT1 + 0.2, HT, 0, 'z', mats.concTop, 0.07)
  // 进水渠底抬高与倒角隔墙
  pb.add(uvBox(xT0 - xL - tO, 2.8, D - 2 * tO, 3), mats.conc, (xL + tO + xT0) / 2, 1.4, 0)
  wall(pb, tI, HT, D - 2 * tO, xT0, 0, 0, mats.conc)
  chamferCoping(pb, D - 2 * tO, tI + 0.16, 0.14, xT0, HT, 0, 'z', mats.concTop, 0.05)
  // 廊道隔墙 + 顶部 45° 倒角压顶 + 池角八字倒角
  for (const z of wallZ) {
    wall(pb, xT1 - xT0, HT, tI, (xT0 + xT1) / 2, 0, z, mats.conc)
    chamferCoping(pb, xT1 - xT0, tI + 0.14, 0.14, (xT0 + xT1) / 2, HT, z, 'x', mats.concTop, 0.05)
  }
  for (let i = 0; i < NL; i++) {
    const z0 = laneZ[i] - laneW / 2, z1 = laneZ[i] + laneW / 2
    cornerHaunch(pb, 0.28, HT - 0.1, xT0 + tI / 2, 0.02, z0, 0, mats.conc)
    cornerHaunch(pb, 0.28, HT - 0.1, xT0 + tI / 2, 0.02, z1, Math.PI / 2, mats.conc)
    cornerHaunch(pb, 0.28, HT - 0.1, xT1 - tO / 2, 0.02, z0, -Math.PI / 2, mats.conc)
    cornerHaunch(pb, 0.28, HT - 0.1, xT1 - tO / 2, 0.02, z1, Math.PI, mats.conc)
  }

  // ---------- 黄色安全护栏走道桥 ----------
  for (const z of wallZ) {
    walkway(pb, xT0, z - 0.65, xT1 - 0.6, z + 0.65, HT, mats)
    // 走道桥下横肋钢托梁与柱脚法兰板
    for (let x = xT0 + 1.2; x < xT1 - 0.8; x += 2.6) {
      pb.boxC(0.08, 0.14, 1.32, x, HT - 0.09, z, mats.steel)
      for (const s of [-1, 1]) pb.boxC(0.14, 0.03, 0.14, x, HT + 0.06, z + s * 0.65, mats.steel)
    }
    for (const s of [-1, 1]) railingBroken(pb, 'x', z + s * 0.65, xT0 + 0.7, xT1 - 0.8, HT, mats.rail, [-15.0], 1.2)
  }
  walkway(pb, xT0 - 0.65, -zIn + 0.5, xT0 + 0.65, zIn - 0.5, HT, mats)
  // 前段跨廊道横向检修走道桥（无管道遮挡，串联 4 条廊道）
  const xBridge = -15.0
  walkway(pb, xBridge - 0.55, -zIn + 0.5, xBridge + 0.55, zIn - 0.5, HT, mats)
  for (const z of laneZ) pb.boxC(1.16, 0.18, 0.12, xBridge, HT - 0.09, z, mats.steel)
  for (const s of [-1, 1]) railingBroken(pb, 'z', xBridge + s * 0.55, -zIn + 0.5, zIn - 0.5, HT, mats.rail, wallZ, 1.3)

  for (const s of [-1, 1]) {
    railingBroken(pb, 'x', s * (zIn - 0.5), xT0 + 0.7, xT1 - 0.8, HT + 0.15, mats.rail, [xBridge], 1.1)
    railing(pb, xL, s * (zIn + 0.7), xT1 + 1.0, s * (zIn + 0.7), HT + 0.15, mats.rail)
  }
  railingBroken(pb, 'z', xT1 - 0.6, -zIn + 0.5, zIn - 0.5, HT + 0.15, mats.rail, wallZ, 1.3)
  railingBroken(pb, 'z', xT0 + 0.65, -zIn + 0.5, zIn - 0.5, HT, mats.rail, wallZ, 1.3)
  railing(pb, xL + 0.1, -zIn - 0.6, xL + 0.1, zIn + 0.6, HT + 0.15, mats.rail)

  // 进水渠闸门（每廊道）
  for (let i = 0; i < NL; i++) {
    pb.boxC(0.5, 0.8, 0.5, xT0 - 0.15, HT + 0.4, laneZ[i], mats.actuator)
    pb.add(new THREE.CylinderGeometry(0.03, 0.03, 1.2, 8), mats.ss, xT0 - 0.15, HT + 1.4, laneZ[i])
    pb.add(new THREE.TorusGeometry(0.2, 0.022, 6, 18), M.red, xT0 + 0.15, HT + 0.5, laneZ[i], 0, Math.PI / 2, 0)
  }
  pipeRun(pb, [[xL - 3, 0.8, -3], [xL - 1, 0.8, -3], [xL - 1, 3.6, -3], [xL + 0.3, 3.6, -3]], 0.4, mats.sludgePipe)
  pb.box(0.8, 0.5, 0.8, xL - 1, 0, -3, mats.conc)
  pipeRun(pb, [[xT1 + 0.3, 0.9, 8.6], [xG1 + 2, 0.9, 8.6]], 0.25, mats.sludgePipe)

  // ---------- 膜组器（SUS304 不锈钢吊装架 + 帘式膜片 + 池壁导向槽） ----------
  const CL = 2.6, CW = Math.min(2.0, laneW - 1.2), mY0 = 0.55, mY1 = 3.15, top = 3.45
  const cassX = [-12.2, -6.8, -1.4]
  const sheetPositions = [], liftPositions = [], scourSrc = [], cassGroups = []
  const fiberCount = detail ? 5 : 2
  const fiber = fiberTex()
  const liftedIdx = 3 * (NL - 1) + 1   // 前侧廊道中间一组：吊出水面离线清洗
  let ci = 0, lifted = null
  for (let i = 0; i < NL; i++) for (const cx of cassX) {
    const isLifted = ci === liftedIdx
    const cz = laneZ[i], lift = isLifted ? 3.9 : 0
    const cg = new THREE.Group(); cg.name = `membrane-${ci + 1}`
    const fpb = new PartBuilder()
    const y0 = lift
    // 底座曝气吹扫箱 + 3 根底部穿孔空气吹扫支管
    fpb.add(uvBox(CL + 0.1, 0.38, CW + 0.1, 1), mats.ss, cx, y0 + 0.19, cz)
    for (const dz of [-CW * 0.28, 0, CW * 0.28]) {
      fpb.add(new THREE.CylinderGeometry(0.045, 0.045, CL - 0.15, 10), mats.ss, cx, y0 + 0.42, cz + dz, 0, 0, Math.PI / 2)
      // 向下微孔曝气头：短支管上的交错喷孔与端部堵头。
      if (detail) for (let h = 0; h < 9; h++) {
        const hx = cx - (CL - 0.3) / 2 + h * (CL - 0.3) / 8
        fpb.cyl(0.018, 0.012, hx, y0 + 0.39, cz + dz, mats.pvc, 8, Math.PI / 2)
      }
      fpb.cyl(0.055, 0.045, cx + (CL - 0.15) / 2, y0 + 0.42, cz + dz, mats.ss, 10, 0, 0, Math.PI / 2)
    }
    // 4 根 SUS304 立柱 + 底座加强板 + 上下横梁 + 侧面斜撑（不锈钢吊装架质感）
    for (const sx of [-1, 1]) for (const sz of [-1, 1]) {
      fpb.boxC(0.09, top, 0.09, cx + sx * CL / 2, y0 + top / 2, cz + sz * CW / 2, mats.ss)
      fpb.boxC(0.18, 0.06, 0.18, cx + sx * (CL / 2 - 0.04), y0 + 0.03, cz + sz * (CW / 2 - 0.04), mats.ss)
      // 导向滑靴（与池壁导轨咬合）
      fpb.boxC(0.14, 0.18, 0.16, cx + sx * (CL / 2 - 0.06), y0 + top - 0.25, cz + sz * (CW / 2 + 0.08), mats.ss)
    }
    for (const yy of [mY0 - 0.05, top]) for (const sz of [-1, 1]) fpb.boxC(CL, 0.08, 0.08, cx, y0 + yy, cz + sz * CW / 2, mats.ss)
    for (const yy of [mY0 - 0.05, top]) for (const sx of [-1, 1]) fpb.boxC(0.08, 0.08, CW, cx + sx * CL / 2, y0 + yy, cz, mats.ss)
    // 两侧斜撑杆（增强不锈钢吊装框架感）
    const diagLen = Math.hypot(CL, top - mY0), diagAng = Math.atan2(top - mY0, CL)
    for (const sz of [-1, 1]) {
      fpb.add(new THREE.BoxGeometry(diagLen, 0.045, 0.045), mats.ss, cx, y0 + (mY0 + top) / 2, cz + sz * CW / 2, 0, 0, diagAng)
    }
    // 顶部不锈钢吊装横梁（Spreader Beam）+ 4 点吊耳
    fpb.boxC(CL + 0.16, 0.12, 0.14, cx, y0 + top + 0.36, cz, mats.ss)
    for (const sx of [-1, 1]) {
      fpb.boxC(0.08, 0.34, 0.1, cx + sx * (CL / 2 - 0.22), y0 + top + 0.19, cz, mats.ss)
      fpb.add(new THREE.TorusGeometry(0.11, 0.025, 6, 12), mats.ss, cx + sx * (CL / 2 - 0.22), y0 + top + 0.46, cz, 0, Math.PI / 2, 0)
    }
    fpb.add(new THREE.TorusGeometry(0.13, 0.028, 6, 14), mats.ss, cx, y0 + top + 0.48, cz, 0, Math.PI / 2, 0)
    // 离线吊装组器：在同组 fpb 内整合滑轮吊钩与双腿吊索（0 额外 draw call）
    if (isLifted) {
      const hy = y0 + top + 0.85
      fpb.boxC(0.42, 0.34, 0.28, cx, hy, cz, mats.ss)
      fpb.cyl(0.06, 0.18, cx, hy - 0.24, cz, mats.ss, 10)
      for (const sx of [-1, 1]) {
        pipe(fpb, new THREE.Vector3(cx, hy - 0.24, cz), new THREE.Vector3(cx + sx * (CL / 2 - 0.22), y0 + top + 0.46, cz), 0.018, mats.ss, 6)
      }
    }
    // 顶部集水管（两侧 ABS/UPVC）+ 汇流出口立管
    for (const sz of [-1, 1]) fpb.add(new THREE.CylinderGeometry(0.07, 0.07, CL - 0.1, 12), mats.pvc, cx, y0 + mY1 + 0.08, cz + sz * (CW / 2 - 0.12), 0, 0, Math.PI / 2)
    fpb.add(new THREE.CylinderGeometry(0.09, 0.09, CW - 0.2, 12), mats.pvc, cx + CL / 2 - 0.15, y0 + mY1 + 0.08, cz, Math.PI / 2, 0, 0)
    fpb.add(new THREE.CylinderGeometry(0.09, 0.09, 0.6, 12), mats.pvc, cx + CL / 2 - 0.15, y0 + mY1 + 0.38, cz)
    fpb.build(cg); group.add(cg); cassGroups.push(cg)
    equip.push({ key: `membrane-${ci + 1}`, category: '膜组器', object: cg, lane: i + 1 })

    // 池内不锈钢导向导轨（合入 pb，0 额外 draw call）
    for (const sx of [-1, 1]) for (const sz of [-1, 1]) {
      pb.boxC(0.09, HT - 0.2, 0.06, cx + sx * (CL / 2 - 0.06), (HT - 0.2) / 2 + 0.1, cz + sz * (CW / 2 + 0.18), mats.ss)
    }

    // 帘式中空纤维束：22 帘，每帘五条低模丝束，保留透水间隙。
    const n = 22
    for (let k = 0; k < n; k++) for (let b = 0; b < fiberCount; b++) {
      const x = cx - CL / 2 + 0.16 + k * (CL - 0.32) / (n - 1)
      const z = cz - (CW - 0.24) / 2 + b * (CW - 0.24) / (fiberCount - 1)
      ;(isLifted ? liftPositions : sheetPositions).push([x, y0 + (mY0 + mY1) / 2, z])
    }
    if (!isLifted) {
      for (let k = 0; k < 8; k++) scourSrc.push([cx - CL / 2 + 0.25 + (k % 4) * (CL - 0.5) / 3, cz + (k < 4 ? -1 : 1) * (CW * 0.26)])
    } else lifted = cg

    // 产水抽吸支管（含检修隔离阀、活接）+ 曝气吹扫支管（至走道总管）
    const zWalk = cz + (i === NL - 1 ? -1 : 1) * (laneW / 2 + tI / 2)
    if (!isLifted) {
      const zpConn = zWalk - Math.sign(zWalk - cz) * 0.35
      pipeRun(pb, [[cx + CL / 2 - 0.15, mY1 + 0.68, cz], [cx + CL / 2 - 0.15, HT + 0.4, cz], [cx + CL / 2 - 0.15, HT + 0.4, zpConn]], 0.08, mats.effluent, { flanges: false })
      valve(pb, new THREE.Vector3(cx + CL / 2 - 0.15, HT + 0.4, cz + Math.sign(zpConn - cz) * 0.65), new THREE.Vector3(0, 0, 1), 0.09, mats, false)
      pipeRun(pb, [[cx - CL / 2 + 0.2, HT + 0.8, zWalk - Math.sign(zWalk - cz) * 0.1], [cx - CL / 2 + 0.2, HT + 0.8, cz + Math.sign(zWalk - cz) * (laneW / 2 - 0.25)], [cx - CL / 2 + 0.2, 0.3, cz + Math.sign(zWalk - cz) * (laneW / 2 - 0.25)], [cx - CL / 2 + 0.2, 0.3, cz]], 0.07, mats.air, { flanges: false })
      valve(pb, new THREE.Vector3(cx - CL / 2 + 0.2, HT + 0.8, cz + Math.sign(zWalk - cz) * (laneW / 2 - 0.45)), new THREE.Vector3(0, 0, 1), 0.08, mats, false)
    }
    ci++
  }

  // 膜片合并网格 + 摆动着色
  const uT = { value: 0 }, uAmp = { value: 1 }
  const sheetGeometry = new THREE.CylinderGeometry(0.06, 0.06, mY1 - mY0, 4, 1, true)
  const fiberWeights = new Float32Array(sheetGeometry.attributes.position.count)
  fiberWeights.fill(1)
  sheetGeometry.setAttribute('sway', new THREE.BufferAttribute(fiberWeights, 1))
  const sheetMat = new THREE.MeshStandardMaterial({ color: 0xffffff, map: fiber, roughness: 0.75, metalness: 0, side: THREE.DoubleSide })
  sheetMat.onBeforeCompile = sh => {
    sh.uniforms.uT = uT; sh.uniforms.uAmp = uAmp
    sh.vertexShader = 'uniform float uT;\nuniform float uAmp;\nattribute float sway;\n' + sh.vertexShader.replace('#include <begin_vertex>',
      '#include <begin_vertex>\ntransformed.x += sway * uAmp * 0.055 * sin(uT * 3.1 + position.y * 2.3 + position.x * 2.3 + position.z * 1.3);\ntransformed.z += sway * uAmp * 0.032 * sin(uT * 2.3 + position.y * 1.7 + position.x * 1.7);')
  }
  sheetMat.customProgramCacheKey = () => 'mbr-sway'
  const sheets = new THREE.InstancedMesh(sheetGeometry, sheetMat, sheetPositions.length)
  const fiberMatrix = new THREE.Matrix4()
  for (let i = 0; i < sheetPositions.length; i++) { fiberMatrix.makeTranslation(...sheetPositions[i]); sheets.setMatrixAt(i, fiberMatrix) }
  sheets.castShadow = true; sheets.userData.noPick = true
  group.add(sheets)

  // ---------- 产水集水真空抽吸总管、电动蝶阀、电磁流量计与空气吹扫总管 ----------
  const permZ = []
  for (let i = 0; i < NL; i++) {
    const zW = laneZ[i] + (i === NL - 1 ? -1 : 1) * (laneW / 2 + tI / 2)
    permZ.push(zW - Math.sign(zW - laneZ[i]) * 0.35)
  }
  const pumpX = 10.5, pumps = []
  const pumpZ = [-7.2, -2.4, 2.4, 7.2]
  permZ.forEach((zp, i) => {
    const zq = pumpZ[i]
    pipeRun(pb, [[-13.5, HT + 0.4, zp], [xT1 + 1.2, HT + 0.4, zp], [xT1 + 1.2, HT + 0.4, zq], [xT1 + 1.2, 0.95, zq], [pumpX - 1.05, 0.95, zq]], 0.13, mats.effluent, { flangeEvery: 4 })
    // 产水集水端电动蝶阀 + 真空压力表
    suctionValve(pb, new THREE.Vector3(xT1 + 1.2, 2.5, zq), new THREE.Vector3(0, 1, 0), 0.14, mats, true)
    // 电磁流量计（管段传感器 + 变送表头）
    pb.cyl(0.18, 0.42, xT1 + 0.1, HT + 0.4, zp, mats.actuator, 14, 0, 0, Math.PI / 2)
    pb.boxC(0.22, 0.26, 0.18, xT1 + 0.1, HT + 0.72, zp, mats.cabinet)
    if (detail) for (let x = -12; x < xT1; x += 3) pb.boxC(0.1, 0.32, 0.1, x, HT + 0.16, zp, mats.steel)
  })
  // 真空抽吸辅助总管 + 真空引水罐 / 气水分离罐（位于泵房入口侧）
  const vacX = 8.4, vacZ = -9.2
  pb.add(new THREE.CylinderGeometry(0.52, 0.52, 1.8, 22), mats.ss, vacX, 1.35, vacZ)
  pb.add(new THREE.SphereGeometry(0.52, 22, 10, 0, Math.PI * 2, 0, Math.PI / 2), mats.ss, vacX, 2.25, vacZ, 0, 0, 0, 1, 0.38, 1)
  pb.add(new THREE.CylinderGeometry(0.58, 0.58, 0.25, 22), mats.conc, vacX, 0.32, vacZ)
  pb.cyl(0.18, 0.48, vacX + 0.9, 0.55, vacZ, mats.actuator, 14, 0, 0, Math.PI / 2) // 配套水环真空泵
  pb.boxC(0.65, 0.18, 0.45, vacX + 0.9, 0.29, vacZ, mats.dark)
  pipeRun(pb, [[vacX, 2.5, vacZ], [vacX, 2.5, 7.2]], 0.08, mats.ss, { flangeEvery: 4 })
  for (const zq of pumpZ) {
    pipeRun(pb, [[vacX, 2.5, zq], [pumpX - 0.5, 2.5, zq], [pumpX - 0.5, 1.45, zq]], 0.06, mats.ss, { flanges: false })
    valve(pb, new THREE.Vector3(vacX + 0.6, 2.5, zq), new THREE.Vector3(1, 0, 0), 0.07, mats, true)
  }

  // 空气吹扫总管：从设备间沿末端墙上方横向，再沿各廊道走道
  const aY = HT + 0.8
  pipeRun(pb, [[xG1 + 1.5, 0.8, -9.5], [xT1 + 0.4, 0.8, -9.5], [xT1 + 0.4, aY, -9.5], [xT1 + 0.4, aY, 9.5]], 0.25, mats.air)
  valve(pb, new THREE.Vector3(xT1 + 0.4, 2.6, -9.5), new THREE.Vector3(0, 1, 0), 0.26, mats, true)
  for (let i = 0; i < NL; i++) {
    const zW = laneZ[i] + (i === NL - 1 ? -1 : 1) * (laneW / 2 + tI / 2)
    const za = zW - Math.sign(zW - laneZ[i]) * 0.1
    pipeRun(pb, [[xT1 + 0.4, aY, za], [-13.2, aY, za]], 0.12, mats.air, { flangeEvery: 5 })
    valve(pb, new THREE.Vector3(xT1 - 0.3, aY, za), new THREE.Vector3(1, 0, 0), 0.13, mats, true)
    for (let x = -12.6; x < xT1; x += 3) pb.boxC(0.08, aY - HT, 0.08, x, HT + (aY - HT) / 2, za, mats.steel)
  }

  // ---------- 设备间（产水泵房 + 膜清洗加药）：地坪 + 钢结构框架 ----------
  pb.add(uvBox(xG1 - xT1 - 0.3, 0.2, D - 1, 3), mats.concTop, (xT1 + 0.3 + xG1) / 2, 0, 0)
  const colX = [xT1 + 1.6, (xT1 + xG1) / 2 + 0.8, xG1 - 0.3], colZ = [-D / 2 + 0.8, 0, D / 2 - 0.8], GH = 6.8
  for (const x of colX) for (const z of colZ) { pb.box(0.3, GH, 0.3, x, 0.2, z, mats.cabinet); pb.box(0.6, 0.3, 0.6, x, 0.1, z, mats.conc) }
  for (const x of colX) pb.boxC(0.25, 0.45, D - 1.6, x, GH, 0, mats.cabinet)
  for (const z of colZ) pb.boxC(xG1 - colX[0] + 0.3, 0.35, 0.22, (colX[0] + xG1 - 0.3) / 2, GH - 0.05, z, mats.cabinet)
  for (const z of [-D / 4, D / 4]) pb.boxC(xG1 - colX[0], 0.18, 0.12, (colX[0] + xG1 - 0.3) / 2, GH + 0.1, z, mats.cabinet)
  pb.add(uvBox(xG1 - colX[0], 2.4, 0.15, 1.5), mats.cabinet, (colX[0] + xG1) / 2, 0.2 + 1.2, -D / 2 + 0.8)
  pb.boxC(xG1 - colX[0], 0.3, 0.2, (colX[0] + xG1) / 2, GH - 0.6, 0, mats.rail)
  // 产水抽吸泵（卧式离心泵 + 电机 + 吸入口/出口电动蝶阀与止回阀）
  pumpZ.forEach((z, i) => {
    pb.add(uvBox(2.6, 0.2, 0.9, 1), mats.dark, pumpX + 0.4, 0.2, z)
    const pg = new THREE.Group(); pg.name = `permeate-pump-${i + 1}`
    const ppb = new PartBuilder()
    ppb.add(new THREE.CylinderGeometry(0.38, 0.38, 0.32, 22), mats.motor, pumpX - 0.5, 0.95, z, 0, 0, Math.PI / 2)
    ppb.add(new THREE.CylinderGeometry(0.16, 0.16, 0.5, 14), mats.motor, pumpX - 0.85, 0.95, z, 0, 0, Math.PI / 2)
    ppb.add(new THREE.CylinderGeometry(0.12, 0.12, 0.5, 14), mats.motor, pumpX - 0.5, 1.45, z)
    ppb.add(new THREE.CylinderGeometry(0.1, 0.1, 0.5, 12), mats.motor, pumpX - 0.1, 0.95, z, 0, 0, Math.PI / 2)
    ppb.add(new THREE.CylinderGeometry(0.3, 0.3, 0.9, 20), mats.motor, pumpX + 0.6, 0.95, z, 0, 0, Math.PI / 2)
    for (let k = 0; k < 8; k++) ppb.add(new THREE.BoxGeometry(0.8, 0.03, 0.04), mats.motor, pumpX + 0.6, 0.95 + Math.cos(k * 0.78) * 0.3, z + Math.sin(k * 0.78) * 0.3, k * 0.78, 0, 0)
    ppb.boxC(0.6, 0.4, 0.5, pumpX + 0.6, 0.6, z, mats.motor)
    ppb.build(pg); group.add(pg); pumps.push(pg)
    equip.push({ key: `permeate-pump-${i + 1}`, category: '水泵', object: pg })
    // 吸入口隔离阀 + 出口止回阀 & 电动蝶阀
    suctionValve(pb, new THREE.Vector3(pumpX - 1.35, 0.95, z), new THREE.Vector3(1, 0, 0), 0.13, mats, false)
    pipeRun(pb, [[pumpX - 0.5, 1.7, z], [pumpX - 0.5, 2.8, z], [14.2, 2.8, z]], 0.12, mats.effluent, { flanges: false })
    pb.cyl(0.18, 0.18, pumpX - 0.5, 1.85, z, mats.dark, 14) // 止回阀体
    suctionValve(pb, new THREE.Vector3(pumpX - 0.5, 2.25, z), new THREE.Vector3(0, 1, 0), 0.13, mats, true)
  })
  pipeRun(pb, [[14.2, 2.8, -8.4], [14.2, 2.8, 8.4]], 0.2, mats.effluent)
  pipeRun(pb, [[14.2, 2.8, 8.4], [14.2, 2.8, 10.2], [14.2, 0.8, 10.2], [xG1 + 2.5, 0.8, 10.2]], 0.2, mats.effluent, { flanges: false })
  // 膜清洗加药：NaClO 与柠檬酸储罐（共用 mats.actuator / mats.cabinet 避免多余 draw call）+ 计量泵撬
  const tanks = [[16.8, -6.6], [16.8, -3.6]]
  tanks.forEach(([x, z], i) => {
    const tm = i === 0 ? mats.actuator : mats.cabinet
    pb.add(new THREE.CylinderGeometry(0.9, 0.9, 2.6, 26), tm, x, 1.7, z)
    pb.add(new THREE.SphereGeometry(0.9, 26, 8, 0, Math.PI * 2, 0, Math.PI / 6), tm, x, 2.1, z)
    pb.add(new THREE.CylinderGeometry(0.95, 0.95, 0.2, 26), mats.conc, x, 0.3, z)
    pb.add(new THREE.CylinderGeometry(0.06, 0.06, 0.3, 8), mats.pvc, x + 0.4, 2.85, z)
    pb.cyl(0.025, 2.0, x - 0.92, 1.7, z, mats.ss, 8) // 液位计
    if (detail) for (let k = 0; k < 2; k++) pb.add(new THREE.TorusGeometry(0.91, 0.03, 6, 26), mats.dark, x, 1.0 + k * 1.1, z, Math.PI / 2, 0, 0)
  })
  pb.add(uvBox(1.6, 0.12, 2.2, 1), mats.dark, 16.6, 0.2, -0.6)
  const dose = []
  for (let k = 0; k < 2; k++) {
    const z = -1.2 + k * 1.2, dg = new THREE.Group(); dg.name = `cip-dosing-pump-${k + 1}`
    const dpb = new PartBuilder()
    dpb.add(new THREE.CylinderGeometry(0.16, 0.16, 0.45, 16), mats.actuator, 16.4, 0.62, z, 0, 0, Math.PI / 2)
    dpb.add(uvBox(0.36, 0.3, 0.3, 1), mats.actuator, 16.85, 0.5, z)
    dpb.add(new THREE.CylinderGeometry(0.12, 0.12, 0.14, 14), mats.actuator, 16.1, 0.62, z, 0, 0, Math.PI / 2)
    dpb.build(dg); group.add(dg); dose.push(dg)
    equip.push({ key: `cip-dosing-pump-${k + 1}`, category: '加药泵', object: dg })
    pipeRun(pb, [[16.8, 0.6, z], [16.8, 0.6, -6.6 + k * 3], [16.0, 0.6, -6.6 + k * 3]], 0.035, mats.pvc, { flanges: false })
  }
  pipeRun(pb, [[16.0, 0.62, -0.6], [15.0, 0.62, -0.6], [15.0, 3.3, -0.6], [14.4, 3.3, -0.6]], 0.04, mats.pvc, { flanges: false })
  for (let k = 0; k < 4; k++) {
    pb.add(uvBox(0.8, 2.1, 0.6, 1), mats.cabinet, 18.2, 1.25, 3.4 + k * 0.82)
    pb.boxC(0.02, 0.6, 0.5, 17.79, 1.6, 3.4 + k * 0.82, mats.dark)
  }
  const lamp = controlBox(pb, group, 12.8, 9.6, mats, Math.PI)

  // ---------- 膜池电动桥式吊车（双主梁 + 电动葫芦小车 + 吊钩滑轮组 + 门架轨道） ----------
  const crane = new THREE.Group(); crane.name = 'crane'
  const cyT = HT + 4.0
  {
    const cpb = new PartBuilder()
    const span = D + 0.8
    // 双箱形黄漆主梁 + 检修走台护栏
    for (const dx of [-0.42, 0.42]) {
      cpb.boxC(0.32, 0.56, span, dx, cyT, 0, mats.rail)
      cpb.boxC(0.38, 0.08, span, dx, cyT + 0.28, 0, mats.rail)
      // 起重机主梁端部黑黄警示标识和防撞缓冲垫。
      if (detail) for (const sz of [-1, 1]) {
        cpb.boxC(0.33, 0.08, 0.34, dx, cyT - 0.18, sz * (span / 2 - 0.28), mats.dark)
        cpb.boxC(0.36, 0.11, 0.08, dx, cyT - 0.25, sz * (span / 2 - 0.3), mats.rail)
      }
    }
    // 端梁与驱动车轮箱
    for (const s of [-1, 1]) {
      cpb.boxC(2.2, 0.48, 0.48, 0, cyT - 0.08, s * span / 2, mats.rail)
      cpb.boxC(0.6, 0.35, 0.4, 0.6, cyT + 0.38, s * (span / 2 - 0.22), mats.dark)
      for (const wx of [-0.8, 0.8]) cpb.cyl(0.18, 0.16, wx, cyT - 0.26, s * span / 2, mats.dark, 12, Math.PI / 2)
    }
    // 电动葫芦小车 + 卷扬滚筒 + 驱动电机 + 电控箱
    const hz = laneZ[NL - 1]
    cpb.boxC(1.15, 0.24, 1.05, 0, cyT + 0.38, hz, mats.dark)
    cpb.cyl(0.24, 0.78, 0, cyT + 0.62, hz, mats.dark, 16, Math.PI / 2)
    cpb.cyl(0.18, 0.46, 0.52, cyT + 0.62, hz, mats.dark, 14, 0, 0, Math.PI / 2)
    cpb.boxC(0.45, 0.42, 0.35, -0.58, cyT + 0.58, hz, mats.rail)
    // 吊车警示灯 + 滑触线支架
    cpb.boxC(0.08, 0.08, span - 1, -0.78, cyT + 0.4, 0, mats.dark)
    cpb.build(crane)
    group.add(crane)
    // 行走轨道工字钢 + 门架立柱与斜撑（合入 pb）
    for (const s of [-1, 1]) {
      pb.boxC(xT1 - xL + 1.2, 0.26, 0.24, (xL + xT1) / 2, cyT - 0.46, s * span / 2, mats.cabinet)
      pb.boxC(xT1 - xL + 1.2, 0.06, 0.36, (xL + xT1) / 2, cyT - 0.33, s * span / 2, mats.steel)
      for (const sx of [-1, 1]) pb.boxC(0.2, 0.35, 0.32, (sx < 0 ? xL - 0.4 : xT1 + 0.6), cyT - 0.18, s * span / 2, mats.rail) // 防撞车挡
      for (let x = xL + 0.4; x <= xT1 + 0.6; x += 5) {
        pb.box(0.2, cyT - 0.6 - HT, 0.2, x, HT + 0.15, s * span / 2, mats.cabinet)
        pb.boxC(0.38, 0.06, 0.38, x, HT + 0.18, s * span / 2, mats.steel)
      }
    }
  }
  const liftCx = cassX[1]
  crane.position.x = liftCx
  // 吊钩钢丝绳（双绳合一网格）+ 吊钩滑轮组（挂在 lifted 上随动）
  const cableGeo = mergeGeometries([
    new THREE.CylinderGeometry(0.022, 0.022, 1, 6).translate(-0.18, 0, 0),
    new THREE.CylinderGeometry(0.022, 0.022, 1, 6).translate(0.18, 0, 0),
  ])
  const cable = new THREE.Mesh(cableGeo, M.black)
  cable.userData.noPick = true; group.add(cable)

  // ---------- 水面、强力气冲刷膜吹扫气泡、翻腾 ----------
  const rects = []
  for (let i = 0; i < NL; i++) rects.push({ x0: xT0 + tI / 2, x1: xT1 - tO / 2, z0: laneZ[i] - laneW / 2, z1: laneZ[i] + laneW / 2, y: WY, color: P.bioLight })
  rects.push({ x0: xL + tO, x1: xT0 - tI / 2, z0: -zIn + tO / 2, z1: zIn - tO / 2, y: WY + 0.1, color: P.bio })
  const water = waterSurface(rects, 0.42); group.add(water)
  const bub = bubbleField({ src: scourSrc, n: 2400, yMin: 0.45, yMax: WY, size: 0.11, speed: 2.3, spread: 0.7, seed: 31 })
  const boil = boilField({ src: scourSrc, n: 220, y: WY, r: 0.65, seed: 32 })
  group.add(bub.mesh, boil.mesh)

  // ---------- 楼梯、标识 ----------
  stair(pb, xT1 + 2.0, zIn + 1.3, HT + 0.15, -1, mats, 1.0)
  for (const a of [-0.6, 0.6]) for (const b of [-0.55, 0.55]) pb.box(0.1, HT + 0.1, 0.1, xT1 + 2.0 - (HT + 0.15) * 0.9 - 0.7 + a, 0, zIn + 1.3 + b, mats.steel)
  walkway(pb, xT1 + 2.0 - (HT + 0.15) * 0.9 - 1.3, zIn + 0.7, xT1 + 2.0 - (HT + 0.15) * 0.9, zIn + 1.9, HT + 0.15, mats)
  group.add(signBoards([
    { text: 'MBR 膜池', x: (xL + xT1) / 2 - 2, y: HT - 1.4, z: D / 2 + 0.02, w: 6, h: 1.1, bg: C.labelBg },
    { text: '产水泵房 · 膜清洗加药', x: 13, y: 4.2, z: -D / 2 + 0.9, w: 6.5, h: 0.9, bg: C.labelBg },
  ]))

  pb.build(group)
  if (opts.scale) group.scale.setScalar(opts.scale)
  group.userData.size = meta.size
  group.userData.labelAnchor = new THREE.Vector3(-4, HT + 4.5, 0)
  group.userData.equip = equip
  let status = opts.status || 'run'
  group.userData.setStatus = s => { status = s; setLamp(lamp, s) }
  group.userData.setStatus(status)
  // bioMats 是多模型共享缓存；本模型动画使用私有贴图副本。
  const ripple = mats.tex.ripple.clone(); ripple.needsUpdate = true
  water.material.map = ripple
  let airPhase = 0, wavePhase = 0
  group.userData.animate = (t, dt, st, stormIntensity = 0) => {
    if (st && st !== status) group.userData.setStatus(st)
    const k = runK(status)
    const storm = Math.max(0, Math.min(2, Number(stormIntensity) || 0))
    const dts = Math.max(0, dt || 0)
    if (dts > 0) {
      airPhase += dts * (0.2 + 0.8 * k) * (1 + storm * 1.15)
      wavePhase += dts * (0.25 + 0.75 * k) * (1 + storm * 1.4)
    } else {
      airPhase = t * (1 + storm * 1.15)
      wavePhase = t * (1 + storm * 1.4)
    }
    ripple.offset.set(wavePhase * 0.014, wavePhase * 0.024)
    water.position.y = k > 0 ? Math.sin(wavePhase * 2.6) * (0.008 + 0.022 * storm) : 0
    uT.value = airPhase; uAmp.value = (0.15 + 0.85 * k) * (1 + storm * 0.55)
    bub.update(airPhase, Math.min(1, k * (0.72 + storm * 0.28)))
    boil.update(airPhase, k * (1 + storm * 0.55))
    // 离线清洗的膜组器缓慢升降（吊车起吊/放下演示），吊绳随动
    const ly = 3.9 + Math.sin(t * 0.35) * 0.45
    if (lifted) lifted.position.y = ly - 3.9
    const hookTop = cyT + 0.55, hookBot = ly + top + 0.85
    cable.scale.y = Math.max(0.1, hookTop - hookBot); cable.position.set(liftCx, (hookTop + hookBot) / 2, laneZ[NL - 1])
    for (const pg of pumps) pg.position.y = k > 0 ? Math.sin(t * 50) * (0.003 + 0.002 * storm) : 0
    for (const dg of dose) dg.position.x = k > 0 ? Math.sin(t * 8) * 0.004 : 0
    lamp.visible = status === 'fault' ? Math.floor(t * 2.5) % 2 === 0 : true
  }

  // 被吊起组器的膜片（挂在该组器下随吊升）
  if (lifted) {
    const m = new THREE.InstancedMesh(sheetGeometry, sheetMat, liftPositions.length)
    for (let i = 0; i < liftPositions.length; i++) { fiberMatrix.makeTranslation(...liftPositions[i]); m.setMatrixAt(i, fiberMatrix) }
    m.userData.noPick = true; lifted.add(m)
  }
  return group
}
