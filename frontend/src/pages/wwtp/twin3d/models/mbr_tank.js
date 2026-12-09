// MBR 膜池：多廊道膜池 + 浸没式帘式中空纤维膜组器（不锈钢膜架、集水管、底部穿孔曝气吹扫）
// + 产水抽吸泵、膜清洗加药（NaClO / 柠檬酸）、膜池检修起重机
import * as THREE from 'three'
import { M } from '../core/materials.js'
import { PartBuilder } from '../core/builder.js'
import { mergeGeometries } from 'three/examples/jsm/utils/BufferGeometryUtils.js'
import {
  bioMats, uvBox, wall, canvasTex, railing, railingBroken, pipe, pipeRun, flange, valve, walkway, stair,
  bubbleField, boilField, waterSurface, signBoards, controlBox, setLamp, runK,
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
  _fiberTex = canvasTex(128, 128, (g, w, h) => {
    g.fillStyle = C.white; g.fillRect(0, 0, w, h)
    for (let x = 0; x < w; x += 2) { g.fillStyle = `rgba(150,158,166,${0.15 + Math.random() * 0.35})`; g.fillRect(x, 0, 1, h) }
    g.fillStyle = 'rgba(120,110,90,0.18)'; g.fillRect(0, h * 0.85, w, h * 0.15)
  })
  return _fiberTex
}

export function build(opts = {}) {
  const mats = bioMats()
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

  // ---------- 土建 ----------
  pb.add(uvBox(xT1 - xL, 0.3, D, 4), mats.floor, (xL + xT1) / 2, -0.13, 0)
  for (const s of [-1, 1]) wall(pb, xT1 - xL, HT, tO, (xL + xT1) / 2, 0, s * zIn, mats.conc)
  wall(pb, tO, HT, D, xL + tO / 2, 0, 0, mats.conc); wall(pb, tO, HT, D, xT1, 0, 0, mats.conc)
  pb.add(uvBox(xT0 - xL - tO, 2.8, D - 2 * tO, 3), mats.conc, (xL + tO + xT0) / 2, 1.4, 0)
  wall(pb, tI, HT, D - 2 * tO, xT0, 0, 0, mats.conc)
  for (const z of wallZ) wall(pb, xT1 - xT0, HT, tI, (xT0 + xT1) / 2, 0, z, mats.conc)
  for (const s of [-1, 1]) pb.add(uvBox(xT1 - xL + 0.4, 0.15, 1.2, 2), mats.concTop, (xL + xT1) / 2, HT + 0.075, s * (zIn + 0.1))
  pb.add(uvBox(1.2, 0.15, D - 2, 2), mats.concTop, xL + 0.5, HT + 0.075, 0)
  pb.add(uvBox(1.6, 0.15, D - 2, 2), mats.concTop, xT1 + 0.2, HT + 0.075, 0)
  // 走道 + 栏杆
  for (const z of wallZ) {
    walkway(pb, xT0, z - 0.6, xT1 - 0.6, z + 0.6, HT, mats)
    for (const s of [-1, 1]) railing(pb, xT0 + 0.7, z + s * 0.6, xT1 - 0.8, z + s * 0.6, HT, mats.rail)
  }
  walkway(pb, xT0 - 0.6, -zIn + 0.5, xT0 + 0.6, zIn - 0.5, HT, mats)
  for (const s of [-1, 1]) {
    railingBroken(pb, 'x', s * (zIn - 0.5), xT0 + 0.7, xT1 - 0.8, HT + 0.15, mats.rail, [], 1)
    railing(pb, xL, s * (zIn + 0.7), xT1 + 1.0, s * (zIn + 0.7), HT + 0.15, mats.rail)
  }
  railingBroken(pb, 'z', xT1 - 0.6, -zIn + 0.5, zIn - 0.5, HT + 0.15, mats.rail, wallZ, 1.2)
  railingBroken(pb, 'z', xT0 + 0.6, -zIn + 0.5, zIn - 0.5, HT, mats.rail, wallZ, 1.2)
  railing(pb, xL + 0.1, -zIn - 0.6, xL + 0.1, zIn + 0.6, HT + 0.15, mats.rail)
  // 进水渠闸门（每廊道）
  for (let i = 0; i < NL; i++) {
    pb.boxC(0.5, 0.8, 0.5, xT0 - 0.15, HT + 0.4, laneZ[i], mats.actuator)
    pb.add(new THREE.CylinderGeometry(0.03, 0.03, 1.2, 8), mats.ss, xT0 - 0.15, HT + 1.4, laneZ[i])
    pb.add(new THREE.TorusGeometry(0.2, 0.022, 6, 18), M.red, xT0 + 0.15, HT + 0.5, laneZ[i], 0, Math.PI / 2, 0)
  }
  pipeRun(pb, [[xL - 3, 0.8, -3], [xL - 1, 0.8, -3], [xL - 1, 3.6, -3], [xL + 0.3, 3.6, -3]], 0.4, mats.sludgePipe)
  pb.box(0.8, 0.5, 0.8, xL - 1, 0, -3, mats.conc)
  // 剩余污泥 / 回流管（池末端出池）
  pipeRun(pb, [[xT1 + 0.3, 0.9, 8.6], [xG1 + 2, 0.9, 8.6]], 0.25, mats.sludgePipe)

  // ---------- 膜组器 ----------
  const CL = 2.6, CW = Math.min(2.0, laneW - 1.2), mY0 = 0.55, mY1 = 3.15, top = 3.45
  const cassX = [-12.2, -6.8, -1.4]
  const sheetGeos = [], scourSrc = [], cassGroups = []
  const fiber = fiberTex()
  const liftedIdx = 3 * (NL - 1) + 1   // 前侧廊道中间一组：吊出水面离线清洗
  let ci = 0, lifted = null
  for (let i = 0; i < NL; i++) for (const cx of cassX) {
    const isLifted = ci === liftedIdx
    const cz = laneZ[i], lift = isLifted ? 4.3 : 0
    const cg = new THREE.Group(); cg.name = `membrane-${ci + 1}`
    const fpb = new PartBuilder()
    const y0 = lift
    // 底座曝气箱 + 立柱 + 横梁（SUS304 方管）
    fpb.add(uvBox(CL + 0.1, 0.42, CW + 0.1, 1), mats.ss, cx, y0 + 0.21, cz)
    for (const sx of [-1, 1]) for (const sz of [-1, 1]) {
      fpb.boxC(0.08, top, 0.08, cx + sx * CL / 2, y0 + top / 2, cz + sz * CW / 2, mats.ss)
      fpb.boxC(0.16, 0.06, 0.16, cx + sx * (CL / 2 - 0.05), y0 + 0.03, cz + sz * (CW / 2 - 0.05), mats.ss)
    }
    for (const yy of [mY0 - 0.05, top]) for (const sz of [-1, 1]) fpb.boxC(CL, 0.08, 0.08, cx, y0 + yy, cz + sz * CW / 2, mats.ss)
    for (const yy of [top]) for (const sx of [-1, 1]) fpb.boxC(0.08, 0.08, CW, cx + sx * CL / 2, y0 + yy, cz, mats.ss)
    // 顶部集水管（两侧）+ 产水出口
    for (const sz of [-1, 1]) fpb.add(new THREE.CylinderGeometry(0.07, 0.07, CL - 0.1, 12), mats.pvc, cx, y0 + mY1 + 0.08, cz + sz * (CW / 2 - 0.12), 0, 0, Math.PI / 2)
    fpb.add(new THREE.CylinderGeometry(0.09, 0.09, CW - 0.2, 12), mats.pvc, cx + CL / 2 - 0.15, y0 + mY1 + 0.08, cz, Math.PI / 2, 0, 0)
    fpb.add(new THREE.CylinderGeometry(0.09, 0.09, 0.6, 12), mats.pvc, cx + CL / 2 - 0.15, y0 + mY1 + 0.38, cz)
    // 吊耳
    for (const sx of [-1, 1]) fpb.add(new THREE.TorusGeometry(0.1, 0.025, 6, 12), mats.ss, cx + sx * (CL / 2 - 0.2), y0 + top + 0.12, cz, 0, Math.PI / 2, 0)
    fpb.build(cg); group.add(cg); cassGroups.push(cg)
    equip.push({ key: `membrane-${ci + 1}`, category: '膜组器', object: cg, lane: i + 1 })
    // 膜片（帘式）：沿 X 依次排列
    const n = 16
    for (let k = 0; k < n; k++) {
      const g = new THREE.BoxGeometry(0.035, mY1 - mY0, CW - 0.25), uv = g.attributes.uv
      for (let v = 0; v < uv.count; v++) uv.setX(v, uv.getX(v) * 2.2)
      g.translate(cx - CL / 2 + 0.18 + k * (CL - 0.36) / (n - 1), y0 + (mY0 + mY1) / 2, cz)
      // 摆动权重：顶部 / 底部固定
      const pos = g.attributes.position, wgt = new Float32Array(pos.count)
      for (let v = 0; v < pos.count; v++) { const f = (pos.getY(v) - y0 - mY0) / (mY1 - mY0); wgt[v] = isLifted ? 0 : Math.sin(Math.PI * Math.min(1, Math.max(0, f))) }
      g.setAttribute('sway', new THREE.BufferAttribute(wgt, 1))
      if (!isLifted) sheetGeos.push(g.toNonIndexed())
    }
    if (!isLifted) for (let k = 0; k < 6; k++) scourSrc.push([cx - CL / 2 + 0.3 + (k % 3) * (CL - 0.6) / 2, cz + (k < 3 ? -1 : 1) * (CW / 4)])
    else lifted = cg
    // 产水软管 + 曝气支管（至走道）
    const zWalk = cz + (i === NL - 1 ? -1 : 1) * (laneW / 2 + tI / 2)
    if (!isLifted) {
      pipeRun(pb, [[cx + CL / 2 - 0.15, mY1 + 0.68, cz], [cx + CL / 2 - 0.15, HT + 0.4, cz], [cx + CL / 2 - 0.15, HT + 0.4, zWalk - Math.sign(zWalk - cz) * 0.35]], 0.08, mats.effluent, { flanges: false })
      pipeRun(pb, [[cx - CL / 2 + 0.2, HT + 0.8, zWalk - Math.sign(zWalk - cz) * 0.1], [cx - CL / 2 + 0.2, HT + 0.8, cz + Math.sign(zWalk - cz) * (laneW / 2 - 0.25)], [cx - CL / 2 + 0.2, 0.3, cz + Math.sign(zWalk - cz) * (laneW / 2 - 0.25)], [cx - CL / 2 + 0.2, 0.3, cz]], 0.07, mats.air, { flanges: false })
    }
    ci++
  }
  // 膜片合并网格 + 摆动着色
  const uT = { value: 0 }, uAmp = { value: 1 }
  const sheetMat = new THREE.MeshStandardMaterial({ color: 0xffffff, map: fiber, roughness: 0.75, metalness: 0, side: THREE.DoubleSide })
  sheetMat.onBeforeCompile = sh => {
    sh.uniforms.uT = uT; sh.uniforms.uAmp = uAmp
    sh.vertexShader = 'uniform float uT;\nuniform float uAmp;\nattribute float sway;\n' + sh.vertexShader.replace('#include <begin_vertex>',
      '#include <begin_vertex>\ntransformed.x += sway * uAmp * 0.05 * sin(uT * 3.1 + position.x * 2.3 + position.z * 1.3);\ntransformed.z += sway * uAmp * 0.03 * sin(uT * 2.3 + position.x * 1.7);')
  }
  sheetMat.customProgramCacheKey = () => 'mbr-sway'
  const sheets = new THREE.Mesh(mergeKeep(sheetGeos), sheetMat)
  sheets.castShadow = true; sheets.userData.noPick = true
  group.add(sheets)

  // ---------- 产水总管、空气总管（沿廊道隔墙走道） ----------
  const permZ = [], airZ = []
  for (let i = 0; i < NL; i++) {
    const zW = laneZ[i] + (i === NL - 1 ? -1 : 1) * (laneW / 2 + tI / 2)
    const zp = zW - Math.sign(zW - laneZ[i]) * 0.35 + (i === NL - 1 ? -0.0 : 0)
    permZ.push(zp)
  }
  // 每廊道产水管：走道上方 -> 末端墙 -> 设备间抽吸泵
  const pumpX = 10.5, pumps = []
  const pumpZ = [-7.2, -2.4, 2.4, 7.2]
  permZ.forEach((zp, i) => {
    const zq = pumpZ[i]
    pipeRun(pb, [[-13.5, HT + 0.4, zp], [xT1 + 1.2, HT + 0.4, zp], [xT1 + 1.2, HT + 0.4, zq], [xT1 + 1.2, 0.95, zq], [pumpX - 1.05, 0.95, zq]], 0.13, mats.effluent, { flangeEvery: 4 })
    valve(pb, new THREE.Vector3(xT1 + 1.2, 2.4, zq), new THREE.Vector3(0, 1, 0), 0.14, mats, true)
    for (let x = -12; x < xT1; x += 3) pb.boxC(0.1, 0.32, 0.1, x, HT + 0.16, zp, mats.steel)
  })
  // 空气吹扫总管：从设备间沿末端墙上方横向，再沿各廊道走道
  const aY = HT + 0.8
  pipeRun(pb, [[xG1 + 1.5, 0.8, -9.5], [xT1 + 0.4, 0.8, -9.5], [xT1 + 0.4, aY, -9.5], [xT1 + 0.4, aY, 9.5]], 0.25, mats.air)
  for (let i = 0; i < NL; i++) {
    const zW = laneZ[i] + (i === NL - 1 ? -1 : 1) * (laneW / 2 + tI / 2)
    const za = zW - Math.sign(zW - laneZ[i]) * 0.1
    pipeRun(pb, [[xT1 + 0.4, aY, za], [-13.2, aY, za]], 0.12, mats.air, { flangeEvery: 5 })
    for (let x = -12.6; x < xT1; x += 3) pb.boxC(0.08, aY - HT, 0.08, x, HT + (aY - HT) / 2, za, mats.steel)
  }

  // ---------- 设备间（产水泵房 + 膜清洗加药）：地坪 + 钢结构框架 ----------
  pb.add(uvBox(xG1 - xT1 - 0.3, 0.2, D - 1, 3), mats.concTop, (xT1 + 0.3 + xG1) / 2, 0, 0)
  const colX = [xT1 + 1.6, (xT1 + xG1) / 2 + 0.8, xG1 - 0.3], colZ = [-D / 2 + 0.8, 0, D / 2 - 0.8], GH = 6.8
  for (const x of colX) for (const z of colZ) { pb.box(0.3, GH, 0.3, x, 0.2, z, mats.cabinet); pb.box(0.6, 0.3, 0.6, x, 0.1, z, mats.conc) }
  for (const x of colX) pb.boxC(0.25, 0.45, D - 1.6, x, GH, 0, mats.cabinet)
  for (const z of colZ) pb.boxC(xG1 - colX[0] + 0.3, 0.35, 0.22, (colX[0] + xG1 - 0.3) / 2, GH - 0.05, z, mats.cabinet)
  for (const z of [-D / 4, D / 4]) pb.boxC(xG1 - colX[0], 0.18, 0.12, (colX[0] + xG1 - 0.3) / 2, GH + 0.1, z, mats.cabinet)
  // 背墙（-Z 侧半高墙板）
  pb.add(uvBox(xG1 - colX[0], 2.4, 0.15, 1.5), mats.cabinet, (colX[0] + xG1) / 2, 0.2 + 1.2, -D / 2 + 0.8)
  // 吊车梁 + 电动葫芦轨（设备间）
  pb.boxC(xG1 - colX[0], 0.3, 0.2, (colX[0] + xG1) / 2, GH - 0.6, 0, mats.yellow)
  // 产水抽吸泵（卧式离心泵 + 电机）
  pumpZ.forEach((z, i) => {
    pb.add(uvBox(2.6, 0.2, 0.9, 1), mats.dark, pumpX + 0.4, 0.2, z)
    const pg = new THREE.Group(); pg.name = `permeate-pump-${i + 1}`
    const ppb = new PartBuilder()
    ppb.add(new THREE.CylinderGeometry(0.38, 0.38, 0.32, 22), mats.motor, pumpX - 0.5, 0.95, z, 0, 0, Math.PI / 2)  // 蜗壳
    ppb.add(new THREE.CylinderGeometry(0.16, 0.16, 0.5, 14), mats.motor, pumpX - 0.85, 0.95, z, 0, 0, Math.PI / 2) // 吸入口
    ppb.add(new THREE.CylinderGeometry(0.12, 0.12, 0.5, 14), mats.motor, pumpX - 0.5, 1.45, z)                    // 出口
    ppb.add(new THREE.CylinderGeometry(0.1, 0.1, 0.5, 12), mats.motor, pumpX - 0.1, 0.95, z, 0, 0, Math.PI / 2)
    ppb.add(new THREE.CylinderGeometry(0.3, 0.3, 0.9, 20), mats.motor, pumpX + 0.6, 0.95, z, 0, 0, Math.PI / 2)    // 电机
    for (let k = 0; k < 8; k++) ppb.add(new THREE.BoxGeometry(0.8, 0.03, 0.04), mats.motor, pumpX + 0.6, 0.95 + Math.cos(k * 0.78) * 0.3, z + Math.sin(k * 0.78) * 0.3, k * 0.78, 0, 0)
    ppb.boxC(0.6, 0.4, 0.5, pumpX + 0.6, 0.6, z, mats.motor)
    ppb.build(pg); group.add(pg); pumps.push(pg)
    equip.push({ key: `permeate-pump-${i + 1}`, category: '水泵', object: pg })
    // 出水：立管 -> 产水总管
    pipeRun(pb, [[pumpX - 0.5, 1.7, z], [pumpX - 0.5, 2.8, z], [14.2, 2.8, z]], 0.12, mats.effluent, { flanges: false })
    valve(pb, new THREE.Vector3(pumpX - 0.5, 2.1, z), new THREE.Vector3(0, 1, 0), 0.13, mats, false)
  })
  pipeRun(pb, [[14.2, 2.8, -8.4], [14.2, 2.8, 8.4]], 0.2, mats.effluent)
  pipeRun(pb, [[14.2, 2.8, 8.4], [14.2, 2.8, 10.2], [14.2, 0.8, 10.2], [xG1 + 2.5, 0.8, 10.2]], 0.2, mats.effluent, { flanges: false })
  // 膜清洗加药：NaClO 与柠檬酸储罐 + 计量泵撬
  const tanks = [[16.8, -6.6, P.blue, 'NaClO'], [16.8, -3.6, P.white, '柠檬酸']]
  const tankMat = { blue: new THREE.MeshStandardMaterial({ color: P.blueLight, roughness: 0.55, metalness: 0.05 }), white: new THREE.MeshStandardMaterial({ color: P.panel, roughness: 0.5, metalness: 0.05 }) }
  tanks.forEach(([x, z, , ], i) => {
    const tm = i === 0 ? tankMat.blue : tankMat.white
    pb.add(new THREE.CylinderGeometry(0.9, 0.9, 2.6, 26), tm, x, 0.2 + 1.3 + 0.2, z)
    pb.add(new THREE.SphereGeometry(0.9, 26, 8, 0, Math.PI * 2, 0, Math.PI / 6), tm, x, 1.9 + 0.2 + 0.1 - 0.1, z)
    pb.add(new THREE.CylinderGeometry(0.95, 0.95, 0.2, 26), mats.conc, x, 0.3, z)
    pb.add(new THREE.CylinderGeometry(0.06, 0.06, 0.3, 8), mats.pvc, x + 0.4, 2.85, z)
    for (let k = 0; k < 2; k++) pb.add(new THREE.TorusGeometry(0.91, 0.03, 6, 26), mats.dark, x, 1.0 + k * 1.1, z, Math.PI / 2, 0, 0)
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
    pipeRun(pb, [[16.8, 0.6, z], [16.8, 0.6, -6.6 + k * 3 + (k ? 0 : 0)], [16.0, 0.6, -6.6 + k * 3]], 0.035, mats.pvc, { flanges: false })
  }
  pipeRun(pb, [[16.0, 0.62, -0.6], [15.0, 0.62, -0.6], [15.0, 3.3, -0.6], [14.4, 3.3, -0.6]], 0.04, mats.pvc, { flanges: false })
  // 控制柜（MCC/PLC）+ 状态灯箱
  for (let k = 0; k < 4; k++) {
    pb.add(uvBox(0.8, 2.1, 0.6, 1), mats.cabinet, 18.2, 0.2 + 1.05, 3.4 + k * 0.82)
    pb.boxC(0.02, 0.6, 0.5, 17.79, 1.6, 3.4 + k * 0.82, mats.dark)
  }
  const lamp = controlBox(pb, group, 12.8, 9.6, mats, Math.PI)

  // ---------- 膜池检修桥式起重机（跨池，沿 X 行走）——吊着一组膜组器离线检修 ----------
  const crane = new THREE.Group(); crane.name = 'crane'
  {
    const cpb = new PartBuilder()
    const span = D + 0.6, cyT = HT + 3.2
    cpb.boxC(0.5, 0.6, span, 0, cyT, 0, mats.yellow)
    cpb.boxC(0.12, 0.25, span, 0.0, cyT - 0.4, 0, mats.yellow)
    for (const s of [-1, 1]) { cpb.boxC(1.8, 0.5, 0.5, 0, cyT - 0.1, s * span / 2, mats.yellow); cpb.boxC(0.6, 0.35, 0.4, 0.5, cyT + 0.4, s * (span / 2 - 0.2), mats.dark) }
    cpb.boxC(0.9, 0.6, 0.8, 0, cyT - 0.6, laneZ[NL - 1], mats.dark)
    cpb.add(new THREE.CylinderGeometry(0.2, 0.2, 0.7, 14), mats.dark, 0, cyT - 0.55, laneZ[NL - 1], Math.PI / 2, 0, 0)
    cpb.build(crane)
    group.add(crane)
    // 行走轨道（两侧外墙顶，立柱支撑）
    for (const s of [-1, 1]) {
      pb.boxC(xT1 - xL + 1, 0.22, 0.2, (xL + xT1) / 2, cyT - 0.48, s * span / 2, mats.cabinet)
      for (let x = xL + 0.4; x <= xT1 + 0.6; x += 5) pb.box(0.16, cyT - 0.6 - HT, 0.16, x, HT + 0.15, s * span / 2, mats.cabinet)
    }
  }
  const liftCx = cassX[1]
  crane.position.x = liftCx
  const cable = new THREE.Mesh(new THREE.CylinderGeometry(0.02, 0.02, 1, 6), M.black)
  cable.userData.noPick = true; group.add(cable)

  // ---------- 水面、吹扫气泡、翻腾 ----------
  const rects = []
  for (let i = 0; i < NL; i++) rects.push({ x0: xT0 + tI / 2, x1: xT1 - tO / 2, z0: laneZ[i] - laneW / 2, z1: laneZ[i] + laneW / 2, y: WY, color: P.bioLight })
  rects.push({ x0: xL + tO, x1: xT0 - tI / 2, z0: -zIn + tO / 2, z1: zIn - tO / 2, y: WY + 0.1, color: P.bio })
  const water = waterSurface(rects, 0.42); group.add(water)
  const bub = bubbleField({ src: scourSrc, n: 1700, yMin: 0.45, yMax: WY, size: 0.1, speed: 2.0, spread: 0.6, seed: 31 })
  const boil = boilField({ src: scourSrc.map(([x, z]) => [x + 0.0, z]), n: 140, y: WY, r: 0.55, seed: 32 })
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
  const ripple = mats.tex.ripple
  const cyT = HT + 3.2
  group.userData.animate = (t, dt, st) => {
    if (st && st !== status) group.userData.setStatus(st)
    const k = runK(status)
    ripple.offset.set(t * 0.012, t * 0.02)
    uT.value = t; uAmp.value = 0.15 + 0.85 * k
    bub.update(t, k); boil.update(t, k)
    // 离线清洗的膜组器缓慢升降（吊车起吊/放下演示），吊绳随动
    const ly = 4.3 + Math.sin(t * 0.35) * 0.6
    if (lifted) lifted.position.y = ly - 4.3
    const hookTop = cyT - 0.9, hookBot = ly + top + 0.15
    cable.scale.y = Math.max(0.1, hookTop - hookBot); cable.position.set(liftCx, (hookTop + hookBot) / 2, laneZ[NL - 1])
    for (const pg of pumps) pg.position.y = k > 0 ? Math.sin(t * 50) * 0.003 : 0
    for (const dg of dose) dg.position.x = k > 0 ? Math.sin(t * 8) * 0.004 : 0
    lamp.visible = status === 'fault' ? Math.floor(t * 2.5) % 2 === 0 : true
  }
  // 被吊起组器的膜片：独立小网格挂在该组器下，随吊升
  {
    const n = 16, cx = liftCx, cz = laneZ[NL - 1], geos = []
    for (let k = 0; k < n; k++) {
      const g = new THREE.BoxGeometry(0.035, mY1 - mY0, CW - 0.25); g.translate(cx - CL / 2 + 0.18 + k * (CL - 0.36) / (n - 1), 4.3 + (mY0 + mY1) / 2, cz); geos.push(g.toNonIndexed())
    }
    const m = new THREE.Mesh(mergeKeep(geos), new THREE.MeshStandardMaterial({ color: 0xffffff, map: fiber, roughness: 0.75, side: THREE.DoubleSide }))
    m.userData.noPick = true; lifted.add(m)
  }
  return group
}

function mergeKeep(list) {
  // 合并几何（保留 position/normal/uv/sway）
  const keys = ['position', 'normal', 'uv', 'sway'].filter(k => list.every(g => g.attributes[k]))
  for (const g of list) for (const k of Object.keys(g.attributes)) if (!keys.includes(k)) g.deleteAttribute(k)
  return mergeGeometries(list)
}
