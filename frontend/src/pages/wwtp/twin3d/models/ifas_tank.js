// IFAS / MBBR 生物池：AAO 多廊道池型 + 好氧区投加悬浮填料（K5 型生物载体），出口设不锈钢拦截筛网
// 结构参考：AnoxKaldnes MBBR（悬浮载体 + 出口筛网 + 曝气格栅）、GB 50014-2021 MBBR 条文（填充率≤2/3、投加区设拦截筛网）
import * as THREE from 'three'
import { mergeGeometries } from 'three/examples/jsm/utils/BufferGeometryUtils.js'
import { buildBioTank, canvasTex, uvBox, rng } from './aao_tank.js'
import { P } from '../core/palette.js'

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

let _sieveTex
function sieveMat() {
  if (!_sieveTex) {
    _sieveTex = canvasTex(64, 64, (g, w, h) => {
      g.clearRect(0, 0, w, h); g.fillStyle = '#ffffff'
      for (let x = 0; x < w; x += 8) g.fillRect(x, 0, 3, h)
      for (let y = 0; y < h; y += 16) g.fillRect(0, y, w, 2)
    })
  }
  return new THREE.MeshStandardMaterial({ color: P.stainless, map: _sieveTex, alphaTest: 0.4, side: THREE.DoubleSide, metalness: 0.8, roughness: 0.3 })
}

export function build(opts = {}) {
  let carriers, CD, sk
  const cfg = {
    type: meta.type, W: meta.size.w, D: meta.size.d, size: meta.size,
    fAna: 0.12, fAnox: 0.24, bubbles: 1300, dropStep: 5, foamK: 0.35, boilN: 120,
    zoneColors: { ana: P.bioDeep, anox: P.bio, aer: P.bioLight },
    signs: ['厌氧区', '缺氧区', '好氧区 · IFAS 悬浮填料'],
    extra: ({ group, pb, mats, equip, laneZ, laneW, xT1, xB, aerX0, aerX1, WY, HT, NL, tI }) => {
      // ---------- 拦截筛网（好氧区出口，竖向平板筛 + 不锈钢框；兼带水平圆筒筛） ----------
      const sm = sieveMat()
      const xs = xT1 - tI / 2 - 1.4
      const sieveGroup = new THREE.Group(); sieveGroup.name = 'media-sieves'
      const geos = []
      for (let i = 0; i < NL; i++) {
        const g = new THREE.PlaneGeometry(laneW - 0.1, WY + 0.4), uv = g.attributes.uv
        for (let k = 0; k < uv.count; k++) uv.setXY(k, uv.getX(k) * laneW / 0.5, uv.getY(k) * (WY + 0.4) / 0.5)
        g.rotateY(Math.PI / 2); g.translate(xs, (WY + 0.4) / 2, laneZ[i]); geos.push(g)
        // 框架
        for (const zz of [laneZ[i] - laneW / 2 + 0.06, laneZ[i] + laneW / 2 - 0.06]) pb.boxC(0.14, WY + 0.6, 0.12, xs, (WY + 0.6) / 2, zz, mats.ss)
        for (const yy of [0.3, WY * 0.5, WY + 0.45]) pb.boxC(0.12, 0.12, laneW - 0.1, xs, yy, laneZ[i], mats.ss)
        for (let k = 1; k < 4; k++) pb.boxC(0.08, WY + 0.4, 0.08, xs, (WY + 0.4) / 2, laneZ[i] - laneW / 2 + k * laneW / 4, mats.ss)
        // 圆筒筛（穿堰墙，轴向 X）
        for (const dz of [-laneW * 0.25, laneW * 0.25]) {
          const c = new THREE.CylinderGeometry(0.42, 0.42, 1.2, 18, 1, true), cu = c.attributes.uv
          for (let k = 0; k < cu.count; k++) cu.setXY(k, cu.getX(k) * 6, cu.getY(k) * 2.5)
          c.rotateZ(Math.PI / 2); c.translate(xs + 0.65, WY - 1.5, laneZ[i] + dz); geos.push(c)
          pb.add(new THREE.CylinderGeometry(0.45, 0.45, 0.06, 18), mats.ss, xs + 1.25, WY - 1.5, laneZ[i] + dz, 0, 0, Math.PI / 2)
        }
        // 筛网冲洗空气管（air knife）
        pb.add(new THREE.CylinderGeometry(0.05, 0.05, laneW - 0.4, 8), mats.ss, xs - 0.25, 0.4, laneZ[i], Math.PI / 2, 0, 0)
        pb.add(new THREE.CylinderGeometry(0.05, 0.05, HT - 0.4, 8), mats.air, xs - 0.25, HT / 2 + 0.2, laneZ[i] - laneW / 2 + 0.3)
      }
      const geo = geos.map(g => g.toNonIndexed())
      const merged = new THREE.Mesh(mergeAll(geo), sm)
      merged.castShadow = true
      sieveGroup.add(merged); group.add(sieveGroup)
      equip.push({ key: 'media-sieve', category: '格栅机', object: sieveGroup, label: '填料拦截筛网' })
      // 填料投加口 / 观察平台（好氧区首端）
      for (let i = 0; i < NL; i += 3) pb.add(uvBox(0.9, 0.9, 0.9, 1), mats.pvc, xB + 2.2, HT, laneZ[i] + (i === 0 ? laneW / 2 - 0.9 : -laneW / 2 + 0.9))

      // ---------- 悬浮填料（InstancedMesh：随曝气翻滚循环） ----------
      const R = rng(23), N = 4200
      const cg = new THREE.CylinderGeometry(0.16, 0.16, 0.1, 10)
      const cm = new THREE.MeshStandardMaterial({ color: P.media, roughness: 0.55, metalness: 0, emissive: P.mediaGlow, emissiveIntensity: 0.25 })
      carriers = new THREE.InstancedMesh(cg, cm, N)
      carriers.frustumCulled = false; carriers.userData.noPick = true; carriers.instanceMatrix.setUsage(THREE.DynamicDrawUsage)
      const x0 = aerX0, x1 = xs - 0.4, yc = (WY + 0.5) / 2, ryM = (WY - 0.6) / 2
      CD = []
      for (let i = 0; i < N; i++) {
        const lane = (R() * NL) | 0, surf = R() < 0.55
        CD.push({
          lane, x: x0 + R() * (x1 - x0), surf, ph: R() * Math.PI * 2, rf: 0.25 + R() * 0.75, w: 0.25 + R() * 0.25,
          zs: laneZ[lane] + (R() - 0.5) * (laneW - 0.6), rx: R() * 6, ry: R() * 6, rz: R() * 6, sx: 1 + R() * 2, sy: 1 + R() * 2,
        })
      }
      const m = new THREE.Matrix4(), q = new THREE.Quaternion(), e = new THREE.Euler(), p = new THREE.Vector3(), one = new THREE.Vector3(1, 1, 1)
      let tt = 0
      sk = (t, dt, k) => {
        tt += dt * (0.15 + 0.85 * k)
        for (let i = 0; i < N; i++) {
          const d = CD[i]
          if (d.surf) {
            p.set(d.x + Math.sin(tt * 0.7 + d.ph) * 0.5, WY + 0.03 + Math.sin(tt * 3 + d.ph) * 0.04 * (0.3 + k), d.zs + Math.cos(tt * 0.6 + d.ph) * 0.5)
          } else {
            const a = tt * d.w * 2 + d.ph, hw = (laneW / 2 - 0.4) * d.rf
            p.set(d.x + Math.sin(tt * 0.4 + d.ph) * 0.6, yc + Math.sin(a) * ryM * d.rf, laneZ[d.lane] + Math.cos(a) * hw)
          }
          e.set(d.rx + tt * d.sx, d.ry + tt * d.sy, d.rz)
          q.setFromEuler(e); m.compose(p, q, one); carriers.setMatrixAt(i, m)
        }
        carriers.instanceMatrix.needsUpdate = true
      }
      sk(0, 0, 1)
      group.add(carriers)
    },
    animate: (t, dt, k) => sk && sk(t, dt, k),
  }
  return buildBioTank(opts, cfg)
}

function mergeAll(list) {
  for (const g of list) for (const k of Object.keys(g.attributes)) if (!['position', 'normal', 'uv'].includes(k)) g.deleteAttribute(k)
  return mergeGeometries(list)
}
