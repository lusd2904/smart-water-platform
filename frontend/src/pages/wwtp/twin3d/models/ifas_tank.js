// IFAS / MBBR 生物池：AAO 多廊道池型 + 厌氧/缺氧/好氧生物流化隔墙（45°倒角压顶、流化导流板、防倒流预截留格栅）
// + 好氧区大量悬浮翻滚 K5 多孔生物填料（InstancedMesh）+ 好氧末段不锈钢楔形丝拦截筛网与检修平台黄色护栏
import * as THREE from 'three'
import { mergeGeometries } from 'three/examples/jsm/utils/BufferGeometryUtils.js'
import { buildBioTank, canvasTex, uvBox, rng, walkway, railing, railingBroken, valve, pipeRun } from './aao_tank.js'
import { C, P } from '../core/palette.js'

export const meta = {
  type: 'ifas_tank',
  name: 'IFAS 生物池',
  refs: [
    'Veolia AnoxKaldnes MBBR 组成：Pre-screens / MBBR Reactor / Biocarriers (K5) / Sieve / Aeration grid https://www.veoliawatertechnologies.nl/sites/g/files/dvc2966/files/document/2019/04/1695%2CMBBR-Brochure-FINAL-2015.pdf',
    'Ødegaard, Compact wastewater treatment with MBBR（载体密度≈1g/cm³，填充率可达 70%，出口筛网截留）https://www.dsd.gov.hk/rdforum/2014/abstract/Paper%20(B4-1).pdf',
    'MBBR/IFAS 拦截筛网：水平圆筒筛（好氧区）与竖向平板筛（缺氧区）https://www.academia.edu/37732879/MBBR_IFAS_Media_Retention_Screen_Design_Standard_IFAS_and_MBBR_Process_Mechanical_Design_to_Manage_System_Hydraulics',
    'GB50014-2021 移动床生物膜反应器条文解读：填充率≤2/3、投加区设拦截筛网、长宽比 2:1~4:1 https://www.h2o-china.com/news/323726.html',
    'HJ 576-2010 AAO 工程技术规范（池型、分区） https://www.mee.gov.cn/ywgz/fgbz/bz/bzwb/other/hjbhgc/201010/W020130204569098080889.pdf',
  ],
  size: { w: 56, d: 32, h: 7.4 },
}

let _sieveTex, _carrierTex
function sieveMat() {
  if (!_sieveTex) {
    _sieveTex = canvasTex(128, 128, (g, w, h) => {
      g.clearRect(0, 0, w, h)
      // 不锈钢楔形条缝筛网（密集竖向楔形丝 + 横向支撑筋）
      g.fillStyle = '#e2ecf5'
      for (let x = 0; x < w; x += 8) g.fillRect(x, 0, 3.5, h)
      g.fillStyle = '#9aaaba'
      for (let y = 0; y < h; y += 24) g.fillRect(0, y, w, 3)
    })
  }
  return new THREE.MeshStandardMaterial({ color: P.stainless, map: _sieveTex, alphaTest: 0.4, side: THREE.DoubleSide, metalness: 0.72, roughness: 0.3 })
}

function carrierTex() {
  if (!_carrierTex) {
    const R = rng(37)
    _carrierTex = canvasTex(64, 64, (g, w, h) => {
      g.fillStyle = C.media; g.fillRect(0, 0, w, h)
      // 挂膜生物膜浅褐斑纹质感
      for (let i = 0; i < 90; i++) {
        g.fillStyle = `rgba(128,98,62,${(0.12 + R() * 0.25).toFixed(2)})`
        g.beginPath(); g.arc(R() * w, R() * h, 2 + R() * 5, 0, Math.PI * 2); g.fill()
      }
      g.fillStyle = 'rgba(245,240,220,0.4)'; g.fillRect(0, 0, w, 6); g.fillRect(0, h - 6, w, 6)
    })
  }
  return _carrierTex
}

// 45° 倒角混凝土压顶（合入 pb，0 额外 draw call）
function chamferCoping(pb, len, w, h, x, y, z, axis, mat, ch = 0.06, tile = 2.5) {
  const s = new THREE.Shape(), hw = w / 2
  s.moveTo(-hw, 0); s.lineTo(hw, 0)
  s.lineTo(hw, Math.max(0.02, h - ch)); s.lineTo(hw - ch, h)
  s.lineTo(-hw + ch, h); s.lineTo(-hw, Math.max(0.02, h - ch))
  s.closePath()
  const g = new THREE.ExtrudeGeometry(s, { depth: len, bevelEnabled: false, steps: 1 })
  g.translate(0, 0, -len / 2)
  const uv = g.attributes.uv
  for (let i = 0; i < uv.count; i++) uv.setXY(i, uv.getX(i) / tile, uv.getY(i) / tile)
  pb.add(g, mat, x, y, z, 0, axis === 'x' ? Math.PI / 2 : 0, 0)
}

// K5 多孔十字筋环形生物填料几何（合并为单一几何用于 InstancedMesh）
function makeCarrierGeo() {
  const parts = [
    new THREE.CylinderGeometry(0.165, 0.165, 0.105, 10, 1, true),
    new THREE.CylinderGeometry(0.048, 0.048, 0.105, 8),
    new THREE.BoxGeometry(0.31, 0.09, 0.024),
    new THREE.BoxGeometry(0.024, 0.09, 0.31),
  ]
  return mergeAll(parts.map(g => g.toNonIndexed()))
}

export function build(opts = {}) {
  let sk, carriers, curStorm = 0
  const detail = !opts.lowGpu
  const cfg = {
    type: meta.type, W: meta.size.w, D: meta.size.d, size: meta.size,
    fAna: 0.12, fAnox: 0.24, bubbles: 1450, dropStep: 5, foamK: 0.38, boilN: 160,
    zoneColors: { ana: P.bioDeep, anox: P.bio, aer: P.bioLight },
    signs: ['厌氧区', '缺氧区', '好氧区 · IFAS 悬浮填料'],
    extra: ({ group, pb, mats, equip, laneZ, laneW, lz0, lz1, xT0, xT1, xA, xB, aerX0, WY, HT, NL, tI, zIn, W }) => {
      const xs = xT1 - tI / 2 - 1.55

      // ---------- 1. 厌氧 / 缺氧 / 好氧生物流化隔墙细化（合入 pb，0 额外 draw call） ----------
      // 池壁倒角压顶 + 外墙扶壁柱
      for (const s of [-1, 1]) {
        chamferCoping(pb, W + 0.4, 1.36, 0.14, 0, HT + 0.14, s * (zIn + 0.15), 'x', mats.concTop, 0.05)
        for (let x = -W / 2 + 2.5; x <= W / 2 - 2.5; x += 6.4) {
          pb.add(uvBox(0.42, HT - 0.15, 0.26, 2), mats.conc, x, (HT - 0.15) / 2, s * (zIn + 0.36))
        }
      }
      for (const x of [xA, xB]) {
        chamferCoping(pb, 2 * zIn - 0.6, tI + 0.18, 0.12, x, HT, 0, 'z', mats.concTop, 0.045)
      }

      // ---------- 1a. 跨廊道检修桥与 IFAS 泥膜复合设备 ----------
      // 桥架跨越各廊道，双横杆安全护栏沿两侧连续布置。
      const bx0 = xA + 0.95, bx1 = bx0 + 1.15, by = HT + 0.04, bz0 = -zIn + 0.42, bz1 = zIn - 0.42
      walkway(pb, bx0, bz0, bx1, bz1, by, mats)
      for (const x of [bx0, bx1]) {
        for (const z of [bz0, bz1]) pb.boxC(0.09, 1.1, 0.09, x, by + 0.55, z, mats.rail)
        pb.boxC(0.055, 0.055, Math.abs(bz1 - bz0), x, by + 1.1, 0, mats.rail)
        pb.boxC(0.04, 0.04, Math.abs(bz1 - bz0), x, by + 0.58, 0, mats.rail)
      }
      for (let z = bz0 + 2; z < bz1; z += 4) {
        pb.boxC(0.12, 0.28, 0.12, bx0, by - 0.12, z, mats.steel)
        pb.boxC(0.12, 0.28, 0.12, bx1, by - 0.12, z, mats.steel)
      }

      // 每条廊道的潜水推流器：导杆、提升葫芦架、导流罩与三叶轮。
      for (let i = 0; i < NL; i++) {
        const z = laneZ[i], mx = xA - 2.1, my = 2.0
        pb.boxC(0.08, HT - 0.55, 0.08, mx - 0.58, (HT + 0.55) / 2, z, mats.ss)
        pb.boxC(0.08, HT - 0.55, 0.08, mx + 0.58, (HT + 0.55) / 2, z, mats.ss)
        pb.boxC(1.45, 0.12, 0.18, mx, HT + 0.12, z, mats.steel)
        pb.boxC(0.52, 0.42, 0.42, mx, HT + 0.4, z, mats.motor)
        if (detail) {
          pb.boxC(0.26, 0.16, 0.2, mx, HT + 0.69, z, mats.dark)
          pb.cyl(0.035, 0.42, mx + 0.47, HT + 0.4, z, mats.ss, 8, 0, 0, Math.PI / 2)
          pb.add(new THREE.TorusGeometry(0.12, 0.018, 6, 12), mats.yellow, mx, HT + 0.68, z, Math.PI / 2, 0, 0)
        }
        pb.add(new THREE.CylinderGeometry(0.34, 0.48, 0.72, detail ? 12 : 8, 1, true), mats.ss, mx, my, z, Math.PI / 2, 0, 0)
        pb.add(new THREE.CylinderGeometry(0.055, 0.055, 0.46, 8), mats.steel, mx + 0.55, my, z, 0, 0, Math.PI / 2)
        for (let k = 0; k < 3; k++) {
          const a = k * Math.PI * 2 / 3
          pb.add(new THREE.BoxGeometry(0.3, 0.035, 0.1), mats.steel, mx + 0.77, my + Math.sin(a) * 0.17, z + Math.cos(a) * 0.17, a, 0, 0)
        }

        // 硝化液内回流泵、出水止回阀与拍门，布置在好氧末端回流渠侧。
        const rx = xs + 1.05, ry = 0.72, rz = z
        pb.box(0.72, 0.18, 0.62, rx, 0.09, rz, mats.conc)
        pb.add(new THREE.CylinderGeometry(0.24, 0.24, 0.46, 12), mats.steel, rx, ry, rz, 0, 0, Math.PI / 2)
        pb.add(new THREE.CylinderGeometry(0.16, 0.16, 0.4, 12), mats.motor, rx - 0.4, ry, rz, 0, 0, Math.PI / 2)
        pb.add(new THREE.CylinderGeometry(0.19, 0.19, 0.26, 12), mats.ss, rx + 0.34, ry, rz, 0, 0, Math.PI / 2)
        pb.add(new THREE.TorusGeometry(0.22, 0.035, 6, 16), mats.ss, rx + 0.52, ry, rz, 0, Math.PI / 2, 0)
        pb.boxC(0.07, 0.42, 0.36, rx + 0.84, ry + 0.05, rz, mats.ss)
        if (detail) {
          for (const dz of [-0.18, 0.18]) pb.cyl(0.022, 0.32, rx - 0.4, ry, rz + dz, mats.dark, 8)
          pb.boxC(0.34, 0.06, 0.32, rx, 1.1, rz, mats.dark)
        }
      }
      // 各廊道分区隔墙过水孔框 + 流化导流斜板 + 防填料倒流格栅
      for (let i = 0; i < NL; i++) {
        const z = laneZ[i]
        // 厌氧→缺氧（xA）过水导流窗口框架
        pb.boxC(tI + 0.18, 1.35, laneW * 0.48, xA, WY - 1.2, z, mats.ss)
        pb.boxC(0.08, 1.5, 0.12, xA + 0.25, WY - 1.2, z, mats.ss)
        // 缺氧→好氧（xB）过水口 + 防填料回流粗格栅框 + 好氧流化折流斜板（引导悬浮填料形成螺旋环流）
        pb.boxC(tI + 0.18, 1.45, laneW * 0.56, xB, WY - 1.1, z, mats.ss)
        for (let k = -2; k <= 2; k++) {
          pb.boxC(0.04, 1.35, 0.05, xB - 0.22, WY - 1.1, z + k * (laneW * 0.1), mats.ss)
        }
        // 流化导流斜板（好氧区首端，将进水斜向下导流至微孔曝气区）
        pb.add(new THREE.BoxGeometry(0.06, 1.8, laneW - 0.3), mats.ss, xB + 0.55, WY - 1.1, z, 0, 0, 0.42)
        // 好氧廊道池底两侧流化导角（防止填料堆积死角）
        for (const s of [-1, 1]) {
          pb.add(new THREE.BoxGeometry(xs - aerX0, 0.35, 0.35), mats.conc, (aerX0 + xs) / 2, 0.15, z + s * (laneW / 2 - 0.18), Math.PI / 4, 0, 0)
        }
      }

      // ---------- 2. 好氧末段不锈钢拦截筛网（竖向楔形丝平板筛 + 水平圆筒筛 + 空气刀冲洗） ----------
      const sm = sieveMat()
      const sieveGroup = new THREE.Group(); sieveGroup.name = 'media-sieves'
      const geos = []
      for (let i = 0; i < NL; i++) {
        const g = new THREE.PlaneGeometry(laneW - 0.12, WY + 0.4), uv = g.attributes.uv
        for (let k = 0; k < uv.count; k++) uv.setXY(k, uv.getX(k) * laneW / 0.65, uv.getY(k) * (WY + 0.4) / 0.65)
        g.rotateY(Math.PI / 2); g.translate(xs, (WY + 0.4) / 2, laneZ[i]); geos.push(g)

        // 不锈钢重型筛框、竖向立筋、顶部吊耳与池壁导槽（合入 pb）
        for (const zz of [lz0(i) + 0.07, lz1(i) - 0.07]) {
          pb.boxC(0.16, WY + 0.75, 0.14, xs, (WY + 0.75) / 2, zz, mats.ss)
          pb.boxC(0.1, HT, 0.08, xs, HT / 2, zz, mats.ss)
        }
        for (const yy of [0.3, WY * 0.48, WY + 0.45]) pb.boxC(0.14, 0.12, laneW - 0.08, xs, yy, laneZ[i], mats.ss)
        for (let k = 1; k < 4; k++) pb.boxC(0.08, WY + 0.45, 0.08, xs, (WY + 0.45) / 2, lz0(i) + k * laneW / 4, mats.ss)
        for (const dz of [-laneW * 0.26, laneW * 0.26]) {
          pb.add(new THREE.TorusGeometry(0.1, 0.025, 6, 12), mats.ss, xs, WY + 0.62, laneZ[i] + dz, 0, Math.PI / 2, 0)
          // 水平圆筒筛（穿入末端出水区，带加强箍环与端盲板）
          const c = new THREE.CylinderGeometry(0.42, 0.42, 1.25, 18, 1, true), cu = c.attributes.uv
          for (let k = 0; k < cu.count; k++) cu.setXY(k, cu.getX(k) * 6, cu.getY(k) * 2.5)
          c.rotateZ(Math.PI / 2); c.translate(xs + 0.68, WY - 1.45, laneZ[i] + dz); geos.push(c)
          pb.add(new THREE.CylinderGeometry(0.45, 0.45, 0.07, 18), mats.ss, xs + 1.3, WY - 1.45, laneZ[i] + dz, 0, 0, Math.PI / 2)
          pb.add(new THREE.TorusGeometry(0.43, 0.026, 6, 18), mats.ss, xs + 0.7, WY - 1.45, laneZ[i] + dz, 0, Math.PI / 2, 0)
        }
        // 筛网底部空气刀（Air Knife）反吹扫管 + 上引阀门
        pb.add(new THREE.CylinderGeometry(0.055, 0.055, laneW - 0.36, 8), mats.ss, xs - 0.28, 0.42, laneZ[i], Math.PI / 2, 0, 0)
        if (detail) for (let z = lz0(i) + 0.38; z < lz1(i) - 0.25; z += 0.28) {
          pb.add(new THREE.ConeGeometry(0.035, 0.09, 6), mats.ss, xs - 0.28, 0.42, z, Math.PI / 2, 0, 0)
        }
        pipeRun(pb, [[xs - 0.28, 0.42, lz0(i) + 0.28], [xs - 0.28, HT + 0.45, lz0(i) + 0.28], [xs - 0.72, HT + 0.45, lz0(i) + 0.28]], 0.05, mats.air, { flanges: false })
        valve(pb, new THREE.Vector3(xs - 0.28, HT + 0.45, lz0(i) + 0.28), new THREE.Vector3(1, 0, 0), 0.07, mats, false)
      }
      const merged = new THREE.Mesh(mergeAll(geos.map(g => g.toNonIndexed())), sm)
      merged.castShadow = true
      sieveGroup.add(merged); group.add(sieveGroup)
      equip.push({ key: 'media-sieve', category: '格栅机', object: sieveGroup, label: '填料拦截筛网' })

      // ---------- 3. 好氧末段筛网检修平台与黄色安全护栏（全长横跨 4 条廊道，合入 pb = 0 额外 draw call） ----------
      const px0 = xs - 0.85, px1 = xs + 0.85
      walkway(pb, px0, -zIn + 0.55, px1, zIn - 0.55, HT, mats)
      for (const z of laneZ) pb.boxC(1.75, 0.16, 0.12, xs, HT - 0.1, z, mats.steel)
      const wallBreaks = []
      for (let i = 1; i < NL; i++) wallBreaks.push((lz1(i - 1) + lz0(i)) / 2)
      railingBroken(pb, 'z', px0, -zIn + 0.55, zIn - 0.55, HT, mats.rail, wallBreaks, 1.8)
      railingBroken(pb, 'z', px1, -zIn + 0.55, zIn - 0.55, HT, mats.rail, wallBreaks, 1.8)
      // 填料投加 / 取样检修平台与护栏（好氧区首端）
      for (let i = 0; i < NL; i += 3) {
        const dz = i === 0 ? laneW / 2 - 0.9 : -laneW / 2 + 0.9
        const hx = xB + 2.2, hz = laneZ[i] + dz
        pb.add(uvBox(1.1, 0.85, 1.1, 1), mats.pvc, hx, HT - 0.2, hz)
        pb.boxC(1.2, 0.06, 1.2, hx, HT + 0.25, hz, mats.grate)
        railing(pb, hx - 0.6, hz - 0.6, hx + 0.6, hz - 0.6, HT + 0.28, mats.rail, 0.95)
        railing(pb, hx - 0.6, hz + 0.6, hx + 0.6, hz + 0.6, HT + 0.28, mats.rail, 0.95)
      }

      // ---------- 4. 大量悬浮随水流翻滚的生物填料颗粒（单 InstancedMesh，1 draw call） ----------
      const R = rng(23), N = opts.lowGpu ? 720 : 4600
      const cg = makeCarrierGeo()
      const cm = new THREE.MeshStandardMaterial({
        color: 0xffffff, map: carrierTex(), roughness: 0.55, metalness: 0,
        emissive: P.mediaGlow, emissiveIntensity: 0.22,
      })
      carriers = new THREE.InstancedMesh(cg, cm, N)
      carriers.frustumCulled = false; carriers.userData.noPick = true; carriers.instanceMatrix.setUsage(THREE.DynamicDrawUsage)
      const x0 = aerX0 + 0.35, x1 = xs - 0.38, yc = (WY + 0.5) / 2, ryM = (WY - 0.65) / 2
      const CD = []
      for (let i = 0; i < N; i++) {
        const lane = (R() * NL) | 0, surf = R() < 0.52
        CD.push({
          lane, x: x0 + R() * (x1 - x0), surf, ph: R() * Math.PI * 2, rf: 0.25 + R() * 0.75, w: 0.25 + R() * 0.28,
          zs: laneZ[lane] + (R() - 0.5) * (laneW - 0.6), rx: R() * 6, ry: R() * 6, rz: R() * 6, sx: 1.2 + R() * 2.2, sy: 1.2 + R() * 2.2,
        })
      }
      const m = new THREE.Matrix4(), q = new THREE.Quaternion(), e = new THREE.Euler(), p = new THREE.Vector3(), one = new THREE.Vector3(1, 1, 1)
      let tt = 0
      sk = (t, dt, k, storm = 0) => {
        const rate = 0.15 + 0.85 * k
        tt += (dt > 0 ? dt : 0) * rate
        for (let i = 0; i < N; i++) {
          const d = CD[i]
          if (d.surf) {
            p.set(
              d.x + Math.sin(tt * 0.8 + d.ph) * 0.55,
              WY + 0.025 + Math.sin(tt * 3.2 + d.ph) * 0.045 * (0.3 + k + storm * 0.5),
              d.zs + Math.cos(tt * 0.65 + d.ph) * 0.5,
            )
          } else {
            const a = tt * d.w * 2.1 + d.ph, hw = (laneW / 2 - 0.42) * d.rf
            p.set(
              d.x + Math.sin(tt * 0.45 + d.ph) * 0.65,
              yc + Math.sin(a) * ryM * d.rf,
              laneZ[d.lane] + Math.cos(a) * hw,
            )
          }
          e.set(d.rx + tt * d.sx, d.ry + tt * d.sy, d.rz)
          q.setFromEuler(e); m.compose(p, q, one); carriers.setMatrixAt(i, m)
        }
        carriers.instanceMatrix.needsUpdate = true
      }
      sk(0, 0, 1, 0)
      group.add(carriers)
    },
    animate: (t, dt, k) => sk && sk(t, dt, k, curStorm),
  }
  const group = buildBioTank(opts, cfg)
  const baseAnimate = group.userData.animate
  let simT = 0
  group.userData.animate = (t, dt, status, stormIntensity = 0) => {
    curStorm = Math.max(0, Math.min(2, Number(stormIntensity) || 0))
    const dts = Math.max(0, dt || 0)
    if (dts > 0) simT += dts * (1 + curStorm * 0.7)
    else simT = t
    baseAnimate?.(simT, dts * (1 + curStorm * 0.65), status)
  }
  return group
}

function mergeAll(list) {
  for (const g of list) for (const k of Object.keys(g.attributes)) if (!['position', 'normal', 'uv'].includes(k)) g.deleteAttribute(k)
  return mergeGeometries(list)
}
