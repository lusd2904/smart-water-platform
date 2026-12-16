import * as THREE from 'three'
import { M } from '../../wwtp/twin3d/core/materials.js'
import { P, C } from '../../wwtp/twin3d/core/palette.js'
import { PartBuilder, textTexture } from '../../wwtp/twin3d/core/builder.js'
import { mergeGeometries } from 'three/examples/jsm/utils/BufferGeometryUtils.js'

export const meta = { type: 'hyd_levee_section', name: '复式梯形防洪堤断面', refs: [], size: { w: 64, d: 52, h: 15 } }
export const PROFILE = Object.freeze([[-21, 0], [-3.5, 10], [3.5, 10], [9.25, 7.5], [12.25, 7.5], [18.45, 4.8], [21.45, 4.8], [26, 0]])

function prism(profile, material) {
  const shape = new THREE.Shape(profile.map(([z, y]) => new THREE.Vector2(z, y)))
  const geometry = new THREE.ExtrudeGeometry(shape, { depth: 64, bevelEnabled: false })
  geometry.rotateY(-Math.PI / 2); geometry.translate(32, 0, 0)
  const mesh = new THREE.Mesh(geometry, material); mesh.castShadow = mesh.receiveShadow = true
  return mesh
}
function strip(a, b, material) { return prism([[a[0], a[1]], [b[0], b[1]], [b[0], b[1] + 0.13], [a[0], a[1] + 0.13]], material) }
function earthMaterial(color) { return new THREE.MeshStandardMaterial({ color, roughness: 0.92, side: THREE.DoubleSide }) }
function markerAtlasTexture() {
  const canvas = document.createElement('canvas'); canvas.width = 1280; canvas.height = 128
  const context = canvas.getContext('2d'); context.fillStyle = C.white; context.fillRect(0, 0, canvas.width, canvas.height)
  context.font = 'bold 40px sans-serif'; context.fillStyle = C.ink; context.textAlign = 'center'; context.textBaseline = 'middle'
  for (let i = 0; i < 5; i++) context.fillText(i < 4 ? 'K1+' + String(i * 250).padStart(3, '0') : 'K2+000', i * 256 + 128, 64)
  const texture = new THREE.CanvasTexture(canvas); texture.colorSpace = THREE.SRGBColorSpace; texture.anisotropy = 4
  return texture
}

const yieldBuildSlice = async (opts, started) => {
  if (!opts.lowGpu) return performance.now()
  opts.onBuildSlice?.(performance.now() - started)
  await new Promise(resolve => window.setTimeout(resolve, 0))
  return performance.now()
}

async function buildPartsSliced(builder, group, opts, started, chunkSize = 24, shell = false, shells = []) {
  for (const [material, list] of builder.parts) {
    for (let offset = 0; offset < list.length; offset += chunkSize) {
      const chunk = list.slice(offset, offset + chunkSize), geometry = mergeGeometries(chunk, false)
      chunk.forEach(part => part.dispose())
      const mesh = new THREE.Mesh(geometry, (material || new THREE.MeshStandardMaterial({ color: P.gray })).clone())
      mesh.castShadow = !mesh.material.transparent; mesh.receiveShadow = !mesh.material.transparent; group.add(mesh)
      if (shell) { mesh.userData.shell = true; shells.push(mesh) }
      started = await yieldBuildSlice(opts, started)
    }
  }
  builder.parts.clear()
  return started
}

export async function build(opts = {}) {
  let sliceStarted = performance.now()
  const group = new THREE.Group(); group.name = opts.id || meta.type
  const parts = new PartBuilder(), shellParts = new PartBuilder(), shells = []
  const addShell = (mesh, name) => { mesh.userData.shell = true; mesh.name = name; shells.push(mesh); group.add(mesh); return mesh }
  const soil = earthMaterial(P.sand), silt = earthMaterial(P.carton), gravel = earthMaterial(P.cartonDark), clay = earthMaterial(P.sludgeBody), rocks = earthMaterial(P.gray)
  // Fill cross-section is closed to the foundation. Its visible outer mass is transparent shell geometry.
  const body = addShell(prism([[-21, -0.08], ...PROFILE, [26, -0.08]], soil), '压实堤身填土')
  sliceStarted = await yieldBuildSlice(opts, sliceStarted)
  const markerAtlas = opts.lowGpu ? markerAtlasTexture() : null
  parts.boxC(64, 1.45, 76, 0, -1.15, 0, silt)
  parts.boxC(64, 2.15, 76, 0, -2.95, 0, gravel)
  parts.boxC(64, 0.35, 76, 0, -0.25, 0, soil)
  const core = prism([[-1.35, -2.8], [1.35, -2.8], [0.55, 9.65], [-0.55, 9.65]], clay)
  core.name = '中央防渗心墙'; group.add(core)
  sliceStarted = await yieldBuildSlice(opts, sliceStarted)
  const cutoff = prism([[-2, -3.95], [2, -3.95], [1.35, -.1], [-1.35, -.1]], clay.clone());
  cutoff.name = '粘土截水槽与心墙嵌固'; group.add(cutoff);
  const sectionDetail = new PartBuilder();
  for (const x of [-32.025, 32.025]) {
    // Compaction lift boundaries terminate at the actual tapered clay core.
    for (let lift = 0; lift < (opts.lowGpu ? 8 : 16); lift++) {
      const y = -.5 + lift * (opts.lowGpu ? 1.2 : .6), halfWidth = 1.35 - (y + 2.8) * .8 / 12.45;
      sectionDetail.boxC(.035, .035, halfWidth * 2, x, y, 0, gravel);
    }
    for (let layer = 0; layer < 3; layer++) {
      const y = -1.05 - layer * 1.15;
      for (let band = 0; band < (opts.lowGpu ? 8 : 16); band++) {
        const z = -35 + band * (opts.lowGpu ? 9 : 4.5);
        if (Math.abs(z) < 2.5) continue;
        sectionDetail.boxC(.04, .07, opts.lowGpu ? 6.5 : 3.2, x, y + .09 * Math.sin(band * 1.7 + layer), z, layer % 2 ? silt : gravel);
      }
    }
  }
  if (opts.lowGpu) sliceStarted = await buildPartsSliced(sectionDetail, group, opts, sliceStarted, 32)
  else sectionDetail.build(group)
  // Upstream concrete facing and downstream turf protection.
  addShell(strip([-21, 0.04], [-3.5, 10.04], M.concreteLight.clone()), '迎水混凝土护坡')
  // Bedding courses and the toe platform make the revetment read as a built slope.
  addShell(strip([-21.2, -0.2], [-3.65, 9.85], M.concreteDark.clone()), '护坡垫层与砂砾反滤层')
  shellParts.box(64, 0.32, 3.8, 0, 0.2, -22.1, M.concreteLight)
  shellParts.box(64, 0.12, 5.2, 0, 0.38, -24.8, M.concreteDark)
  for (let i = 2; i < PROFILE.length - 1; i++) {
    const a = PROFILE[i], b = PROFILE[i + 1]
    const turfMat = M.grass.clone(); turfMat.color.setHex(0x164254)
    addShell(strip([a[0], a[1] + 0.04], [b[0], b[1] + 0.04], turfMat), a[1] === b[1] ? '背水侧马道草皮' : '背水草坡')
    sliceStarted = await yieldBuildSlice(opts, sliceStarted)
  }
  // Multi-level crest road, wave wall and drainage shoulders.
  shellParts.box(64, 0.16, 6.8, 0, 10.05, 0, M.asphalt)
  shellParts.box(64, 1.08, 0.42, 0, 10.0, -3.55, M.concreteLight)
  shellParts.box(64, 0.18, 0.72, 0, 11.08, -3.55, M.concreteLight)
  shellParts.box(64, 0.12, 0.32, 0, 10.06, 3.43, M.floorLine)
  for (const z of [-2.85, 2.65]) shellParts.boxC(63.5, .025, .11, 0, 10.225, z, M.white);
  for (const z of [-.1, .1]) for (let x = -30; x <= 30; x += 5) shellParts.boxC(2.8, .025, .065, x, 10.225, z, M.yellow);
  // Elastomer-filled expansion joints continue through the wave wall and coping.
  for (let x = -24; x <= 24; x += 8) {
    shellParts.boxC(.045, 1.08, .435, x, 10.54, -3.55, M.rubber);
    shellParts.boxC(.045, .19, .73, x, 11.17, -3.55, M.rubber);
    shellParts.boxC(.045, .03, 6.4, x, 10.23, -.1, M.concreteDark);
  }
  for (const [z, y] of [[11.9, 7.5], [21.1, 4.8], [30.8, 0]]) {
    shellParts.box(64, 0.1, 0.5, 0, y + 0.05, z, M.concreteDark)
    shellParts.box(64, 0.08, 0.14, 0, y + 0.14, z + 0.3, M.concrete)
  }
  const filter = addShell(prism([[24.3, 0], [30, 0], [28.8, 1.15], [25.4, 1.15]], M.concreteDark.clone()), '块石反滤排水棱体')
  const slopeDrain = new THREE.Group(); slopeDrain.name = '坡脚反滤贴坡排水体';
  slopeDrain.add(strip([23.8, 2.36], [26.1, .05], gravel.clone()));
  slopeDrain.add(strip([24.08, 2.2], [26.18, .05], silt.clone()));
  slopeDrain.add(strip([24.34, 2.04], [26.26, .05], rocks.clone()));
  group.add(slopeDrain);
  // Interlocking hexagons share one geometry; row pitch is measured along the
  // slope, so projected blocks meet without stretching or overlapping the crest.
  const facing = new THREE.Group(); facing.name = '迎水坡六角联锁混凝土护坡块';
  const tileRadius = opts.lowGpu ? 1.25 : .72, slopeAngle = Math.atan(10 / 17.5);
  const pitchX = Math.sqrt(3) * tileRadius, pitchS = 1.5 * tileRadius;
  const slopeLength = Math.hypot(17.5, 10), tilePlacements = [];
  for (let row = 0, distance = tileRadius; distance < slopeLength - tileRadius; row++, distance += pitchS) {
    for (let x = -32 + pitchX; x < 32 - pitchX / 2; x += pitchX) {
      const offsetX = x + (row % 2) * pitchX / 2;
      if (offsetX + pitchX / 2 > 32) continue;
      tilePlacements.push([offsetX, distance]);
    }
  }
  const tileGeo = new THREE.CylinderGeometry(tileRadius * .965, tileRadius * .965, .14, 6);
  const tiles = new THREE.InstancedMesh(tileGeo, M.concreteLight.clone(), tilePlacements.length), tileDummy = new THREE.Object3D();
  tiles.name = '六角联锁护坡实例'; tileDummy.rotation.x = -slopeAngle;
  for (let i = 0; i < tilePlacements.length; i++) {
    const [x, distance] = tilePlacements[i];
    tileDummy.position.set(x, distance * Math.sin(slopeAngle) + .22, -21 + distance * Math.cos(slopeAngle));
    tileDummy.updateMatrix(); tiles.setMatrixAt(i, tileDummy.matrix);
    if (i % 96 === 0) sliceStarted = await yieldBuildSlice(opts, sliceStarted);
  }
  tiles.castShadow = tiles.receiveShadow = true; facing.add(tiles);
  tiles.userData.shell = true; shells.push(tiles); group.add(facing);
  parts.box(64, 0.34, 3.2, 0, 0.05, -22.1, M.concreteDark)
  parts.cyl(0.26, 64, 0, 0.28, 29.2, M.pipeGray, 12, 0, 0, Math.PI / 2)
  // Stepped grass protection has transverse collector chutes connecting both berms.
  for (let x = -28; x <= 28; x += 14) {
    for (let i = 2; i < PROFILE.length - 1; i++) {
      const a = PROFILE[i], b = PROFILE[i + 1], length = Math.hypot(b[0] - a[0], b[1] - a[1])
      const slope = -Math.atan2(b[1] - a[1], b[0] - a[0])
      shellParts.boxC(.38, .1, length, x, (a[1] + b[1]) / 2 + .13, (a[0] + b[0]) / 2, M.concreteDark, slope)
      for (const side of [-1, 1]) shellParts.boxC(.1, .15, length, x + side * .24, (a[1] + b[1]) / 2 + .17, (a[0] + b[0]) / 2, M.concreteLight, slope)
    }
    // Outlets are clear of the downstream toe and drain toward the collector.
    parts.cyl(.16, 1.5, x, .32, 27.1, M.pipeGray, 10, Math.PI / 2)
  }
  // A coarse stone toe and the sand/gravel transition remain distinct in section.
  const transition = prism([[22.7, -.18], [29.7, -.18], [28.1, .48], [24.2, .48]], gravel.clone())
  transition.name = '砂卵石反滤过渡层'; group.add(transition)
  for (let x = -31; x <= 31; x += opts.lowGpu ? 2.6 : 1.45) {
    for (let row = 0; row < 2; row++) {
      const geo = new THREE.IcosahedronGeometry(.42 + (row % 2) * .1, 0)
      shellParts.add(geo, rocks, x, .32 + row * .25, 27.2 + row * .75, 0, x * .3, .2, 1.3, .6, .9); geo.dispose()
    }
  }
  const toeProtection = new THREE.Group(); toeProtection.name = '浆砌石护脚与抛石防冲槽';
  const toeParts = new PartBuilder();
  toeParts.boxC(64, .46, 2.4, 0, -.16, -25.1, M.concreteDark);
  for (let x = -31; x <= 31; x += opts.lowGpu ? 2.4 : 1.2) {
    for (let course = 0; course < 2; course++) {
      toeParts.boxC(opts.lowGpu ? 2.2 : 1.08, .19, .38, x + (course % 2) * .15, .15 + course * .22, -23.53, rocks);
    }
    const stone = new THREE.IcosahedronGeometry(.5, 0);
    toeParts.add(stone, rocks, x, .15 + .08 * Math.sin(x * 1.3), -25.1, .2, x * .7, .1, 1.6, .65, 1.5); stone.dispose();
  }
  if (opts.lowGpu) sliceStarted = await buildPartsSliced(toeParts, toeProtection, opts, sliceStarted, 32);
  else toeParts.build(toeProtection);
  group.add(toeProtection);
  // Facing panel joints are visible as narrow dark grooves.
  for (let x = -32; x <= 32; x += 8) {
    const joint = new THREE.BoxGeometry(0.055, 0.035, 19.5)
    shellParts.add(joint, M.concreteDark, x, 5.1, -12.3, -Math.atan(10 / 17.5), 0, 0); joint.dispose()
  }
  for (let i = 0; i < 5; i++) {
    const x = -28 + i * 14
    shellParts.box(0.36, 0.82, 0.36, x, 10.2, 2.88, M.white)
    const texture = markerAtlas || textTexture(i < 4 ? 'K1+' + String(i * 250).padStart(3, '0') : 'K2+000', { w: 256, h: 96, font: 'bold 40px sans-serif', color: C.ink, bg: C.white })
    const marker = new THREE.Mesh(new THREE.PlaneGeometry(0.98, 0.34), new THREE.MeshBasicMaterial({ map: texture, side: THREE.DoubleSide }))
    if (markerAtlas) {
      const uv = marker.geometry.attributes.uv, u0 = i / 5, span = 1 / 5
      for (let vertex = 0; vertex < uv.count; vertex++) uv.setX(vertex, u0 + (vertex % 2) * span)
      uv.needsUpdate = true
    }
    marker.position.set(x, 10.86, 3.08); group.add(marker)
    sliceStarted = await yieldBuildSlice(opts, sliceStarted)
  }
  const equipment = new PartBuilder()
  for (let x = -28; x <= 28; x += opts.lowGpu ? 28 : 14) {
    equipment.cyl(0.045, 4.2, x, 12.2, 1.85, M.metal, 8)
    equipment.boxC(0.13, 0.09, 0.32, x, 14.23, 1.85, M.yellow)
    equipment.boxC(0.16, 0.06, 0.4, x, 14.18, 1.85, M.white)
  }
  // Solar inspection lamps: cantilever, panel frame, cells, battery and LED lens.
  const solar = new THREE.Group(); solar.name = '太阳能防汛巡查路灯';
  const solarParts = new PartBuilder();
  for (let x = -28; x <= 28; x += opts.lowGpu ? 28 : 14) {
    solarParts.cyl(.18, .2, x, 10.27, 1.85, M.concreteLight, 8);
    solarParts.boxC(.08, .08, .85, x, 14.15, 1.45, M.metal);
    solarParts.boxC(.4, .09, .6, x, 14.12, 1.08, M.graphite);
    solarParts.boxC(.34, .025, .49, x, 14.06, 1.08, M.white);
    solarParts.boxC(1.05, .07, .72, x, 14.38, 1.85, M.metal, .22);
    solarParts.boxC(.95, .025, .62, x, 14.43, 1.86, M.navy, .22);
    for (let cell = -2; cell <= 2; cell++) solarParts.boxC(.012, .018, .6, x + cell * .17, 14.451, 1.86, M.steelBlue, .22);
    solarParts.boxC(.24, .4, .18, x, 11.3, 1.85, M.gray);
  }
  solarParts.build(solar); group.add(solar);
  // Toe observation wells are separate from hyd_seepage_hazard's live P1–P5 tubes.
  const wells = new THREE.Group(); wells.name = '堤脚渗压测压管观测井';
  const wellParts = new PartBuilder();
  for (const x of [-24, 0, 24]) {
    wellParts.cyl(.55, .5, x, .29, 28.8, M.concreteLight, opts.lowGpu ? 8 : 16);
    wellParts.cyl(.44, .07, x, .58, 28.8, M.metal, 12);
    wellParts.cyl(.08, 1.12, x, .86, 28.8, M.pipeBlue, 8);
    wellParts.cyl(.16, .12, x, 1.46, 28.8, M.yellow, 10);
    wellParts.boxC(.36, .035, .09, x, .64, 28.8, M.graphite);
    wellParts.cyl(.035, 2.7, x, -1.6, 28.8, M.pipeGray, 6);
  }
  wellParts.build(wells); group.add(wells);
  equipment.build(group)
  const gnss = new PartBuilder()
  for (const x of [-29, 29]) {
    gnss.cyl(0.15, 0.42, x, 10.26, 0.9, M.concreteLight, 8)
    gnss.cyl(0.045, 2.5, x, 11.72, 0.9, M.metal, 10)
    gnss.cyl(0.16, 0.1, x, 13.02, 0.9, M.yellow, 12)
  }
  const rescueBoxes = new PartBuilder()
  for (const x of [-20, 20]) {
    rescueBoxes.boxC(1.35, 0.9, 0.9, x, 10.62, 2.0, M.concreteDark)
    rescueBoxes.boxC(1.42, 0.14, 0.96, x, 11.1, 2.0, M.yellow)
    rescueBoxes.boxC(0.7, 0.035, 0.03, x, 10.65, 2.47, M.white)
    rescueBoxes.boxC(.08, .35, .06, x, 10.66, 2.49, M.yellow)
    for (const side of [-1, 1]) rescueBoxes.boxC(.06, .8, .95, x + side * .58, 10.64, 2.0, M.metal)
  }
  for (const x of [-25, 25]) {
    rescueBoxes.cyl(.05, 1.5, x, 10.98, 2.82, M.metal, 8)
    rescueBoxes.boxC(1.3, .52, .08, x, 11.62, 2.82, M.pipeBlue)
    rescueBoxes.boxC(.8, .055, .09, x, 11.62, 2.87, M.white)
  }
  rescueBoxes.build(group)
  gnss.build(group)
  const station = new THREE.Group(); station.name = '标准化防汛物资储备站';
  const store = new PartBuilder();
  store.boxC(7.8, .28, 5.6, 18, .14, 37, M.concreteDark);
  store.boxC(6.4, 2.9, 4.3, 18, 1.73, 37.3, M.ivory);
  store.boxC(6.9, .18, 2.55, 18, 3.48, 36.15, M.roof, -.15);
  store.boxC(6.9, .18, 2.55, 18, 3.48, 38.45, M.roof, .15);
  store.boxC(7.0, .16, .17, 18, 3.71, 37.3, M.steel);
  store.boxC(2.3, 2.25, .09, 17.4, 1.5, 35.1, M.steelBlue);
  for (let slat = 0; slat < (opts.lowGpu ? 6 : 12); slat++) store.boxC(2.2, .035, .04, 17.4, .5 + slat * (opts.lowGpu ? .34 : .17), 35.03, M.steel);
  store.boxC(1.1, .9, .06, 20.3, 2.1, 35.1, M.glassTint);
  store.boxC(4.8, .48, .09, 18, 3.03, 35.07, M.navy);
  store.boxC(4.2, .035, .025, 18, 2.92, 35.01, M.yellow);
  store.boxC(3.6, .12, 1.1, 17.4, .31, 34.4, M.concreteLight);
  // Palletised flood bags and stop-log planks remain visible beside the entrance.
  for (let row = 0; row < 3; row++) for (let bag = 0; bag < (opts.lowGpu ? 3 : 5); bag++) {
    store.boxC(.63, .22, .46, 14.7 + bag * .65 + (row % 2) * .16, .47 + row * .23, 33.9, M.carton);
  }
  for (let plank = 0; plank < (opts.lowGpu ? 3 : 6); plank++) store.boxC(2.4, .1, .32, 21, .43 + plank * .11, 34, M.pallet);
  store.build(station);
  const storeSign = new THREE.Mesh(new THREE.PlaneGeometry(4.5, .32), new THREE.MeshBasicMaterial({ map: textTexture('防汛物资储备站', { w: opts.lowGpu ? 256 : 512, h: 64, font: 'bold 36px sans-serif', color: C.white, bg: C.navy }) }));
  storeSign.position.set(18, 3.08, 35.005); storeSign.rotation.y = Math.PI; station.add(storeSign);
  group.add(station);
  // Floodplain context: fields, village houses, tree rows and a service track.
  const scenery = new THREE.Group(); scenery.name = '堤防周边农田与村庄'
  const fieldMat = new THREE.MeshStandardMaterial({ color: 0x14364a, roughness: 1 })
  const field = new THREE.Mesh(new THREE.PlaneGeometry(120, 44), fieldMat); field.rotation.x = -Math.PI / 2; field.position.set(0, -0.16, 39); field.receiveShadow = true; scenery.add(field)
  // Open longitudinal drain at the downstream toe, with gravel bedding and collector pipe.
  const drainBed = new THREE.Mesh(new THREE.BoxGeometry(64, 0.18, 1.4), earthMaterial(0x2b4152)); drainBed.position.set(0, 0.12, 31); scenery.add(drainBed)
  const drainWater = new THREE.Mesh(new THREE.BoxGeometry(64, 0.08, 0.62), new THREE.MeshStandardMaterial({ color: 0x438c9a, roughness: 0.25, transparent: true, opacity: 0.72 })); drainWater.position.set(0, 0.24, 31); scenery.add(drainWater)
  const drainage = new PartBuilder();
  for (const z of [30.45, 31.55]) drainage.boxC(64, .32, .16, 0, .24, z, M.concreteLight);
  for (let x = -31; x <= 31; x += opts.lowGpu ? 3.2 : 1.6) {
    drainage.boxC(.045, .18, 1.2, x, .24, 31, M.concreteDark);
    drainage.boxC(opts.lowGpu ? 2.8 : 1.3, .12, .14, x, .6, 28.9, M.cartonDark);
  }
  drainage.build(scenery);
  const drainPipe = new THREE.Mesh(new THREE.CylinderGeometry(0.16, 0.16, 64, 12), M.pipeGray.clone()); drainPipe.rotation.z = Math.PI / 2; drainPipe.position.set(0, 0.42, 30); scenery.add(drainPipe)
  const village = new PartBuilder()
  const wallMat = earthMaterial(0xe8e6dc), roofMat = earthMaterial(0x384b57), ridgeMat = earthMaterial(0x68797c)
  const windowMat = earthMaterial(0x284352), timberMat = earthMaterial(0x645345), stoneMat = earthMaterial(0x556c80)
  const treeMats = [0x184754, 0x1e5360, 0x255f6b].map(earthMaterial), trunkMat = earthMaterial(0x364754)
  const fieldMats = [0x173e52, 0x123044].map(earthMaterial), ditchMat = earthMaterial(0x1b4c60)
  const rockBase = earthMaterial(0x1e2e3d), weatheredRock = earthMaterial(0x2c4052)
  // A continuous cutaway foundation supports both the levee and floodplain.
  parts.boxC(64, 1.2, 76, 0, -4.6, 0, rockBase)
  village.boxC(120, 0.8, 44, 0, -0.56, 39, weatheredRock)
  village.boxC(120, 1.6, 44, 0, -1.76, 39, gravel)
  village.boxC(120, 2.64, 44, 0, -3.88, 39, rockBase)
  for (let i = 0; i < 6; i++) {
    const x = -43 + i * 17, z = 48 + (i % 2) * 4
    village.boxC(8, 0.2, 7.5, x, -0.03, z - 0.9, stoneMat)
    village.box(5.2, 3, 4.2, x, 0.08, z, wallMat)
    const gable = new THREE.Shape([new THREE.Vector2(-2.1, 0), new THREE.Vector2(2.1, 0), new THREE.Vector2(0, 1.2)])
    const gableGeo = new THREE.ExtrudeGeometry(gable, { depth: 5.2, bevelEnabled: false })
    village.add(gableGeo, wallMat, x - 2.6, 3.08, z, 0, Math.PI / 2, 0); gableGeo.dispose()
    // Paired pitched eaves, ridge caps and individual blue-grey tile seams.
    for (const side of [-1, 1]) {
      village.boxC(6.25, 0.16, 3.03, x, 3.64, z + side * 1.34, roofMat, side * 0.405)
      village.boxC(6.35, 0.15, 0.16, x, 3.04, z + side * 2.77, ridgeMat)
      for (let tx = -2.9; tx <= 2.9; tx += 0.48) village.boxC(0.045, 0.055, 3.03, x + tx, 3.75, z + side * 1.34, ridgeMat, side * 0.405)
    }
    village.boxC(6.4, 0.18, 0.22, x, 4.29, z, ridgeMat)
    village.boxC(1.02, 2.02, 0.1, x, 1.09, z - 2.16, timberMat)
    village.boxC(1.3, 0.16, 0.65, x, 0.1, z - 2.43, stoneMat)
    village.boxC(1.65, 0.12, 0.8, x, -0.01, z - 2.85, stoneMat)
    for (const side of [-1, 1]) {
      const wx = x + side * 1.75
      village.boxC(1.08, 1.22, 0.11, wx, 1.82, z - 2.16, windowMat)
      for (const dx of [-0.56, 0, 0.56]) village.boxC(0.07, 1.32, 0.14, wx + dx, 1.82, z - 2.2, timberMat)
      for (const dy of [-0.65, 0, 0.65]) village.boxC(1.18, 0.065, 0.14, wx, 1.82 + dy, z - 2.2, timberMat)
      village.boxC(0.14, 0.35, 6.4, x + side * 3.75, 0.14, z - 0.5, stoneMat)
    }
    for (const tx of [x - 5.2, x + 5.2]) {
      village.cyl(0.17, 2.2, tx, 0.95, z + 2.6, trunkMat, 7)
      for (let crown = 0; crown < 5; crown++) {
        const angle = crown * 2.4 + i, radius = crown ? 0.72 : 0
        const geo = new THREE.IcosahedronGeometry(crown ? 0.95 : 1.15, 1)
        village.add(geo, treeMats[(i + crown) % 3], tx + Math.cos(angle) * radius, 2.65 + (crown % 3) * 0.4, z + 2.6 + Math.sin(angle) * radius, 0, angle, 0, 1, 0.9, 1); geo.dispose()
      }
    }
    sliceStarted = await yieldBuildSlice(opts, sliceStarted)
  }
  // Alternating planted beds, raised ridges and connected irrigation channels.
  for (let parcel = 0; parcel < 10; parcel++) {
    const x = -54 + parcel * 12
    village.boxC(10.8, 0.12, 19, x, -0.06, 28, fieldMats[parcel % 2])
    village.boxC(0.6, 0.06, 25, x + 5.6, -0.1, 29, ditchMat)
    for (let row = 0; row < 8; row++) village.boxC(9.9, 0.1, 0.18, x, 0.05, 20 + row * 2.3, fieldMats[(parcel + 1) % 2])
    sliceStarted = await yieldBuildSlice(opts, sliceStarted)
  }
  village.boxC(120, 0.07, 0.65, 0, -0.08, 39.8, ditchMat)
  village.boxC(120, 0.12, 2, 0, -0.06, 43, stoneMat)
  if (opts.lowGpu) sliceStarted = await buildPartsSliced(village, scenery, opts, sliceStarted, 32)
  else village.build(scenery)
  // Daylight starts bright; the theme event updates these existing light objects.
  const daylight = new THREE.Group(); daylight.name = '堤防日照灯光';
  const sun = new THREE.DirectionalLight(0xffedc2, 2.1); sun.position.set(-32, 52, -24); sun.castShadow = true; daylight.add(sun)
  const fill = new THREE.HemisphereLight(0xcce8ff, 0x1b374e, 1.15); daylight.add(fill); scenery.add(daylight)
  scenery.userData.daylight = daylight
  group.add(scenery)
  if (opts.lowGpu) {
    sliceStarted = await buildPartsSliced(parts, group, opts, sliceStarted)
    sliceStarted = await buildPartsSliced(shellParts, group, opts, sliceStarted, 32, true, shells)
  } else {
    parts.build(group); shellParts.build(group).forEach(mesh => { mesh.userData.shell = true; shells.push(mesh) })
  }
  const setAlpha = alpha => shells.forEach(mesh => {
    mesh.material.opacity = THREE.MathUtils.clamp(alpha, 0.08, 1)
    mesh.material.transparent = alpha < 0.99; mesh.material.depthWrite = alpha >= 0.99; mesh.material.needsUpdate = true
  })
  setAlpha(opts.shellAlpha ?? 0.55)
  group.userData.size = meta.size
  group.userData.labelAnchor = new THREE.Vector3(0, 16, 0)
  group.userData.equip = [
    { key: 'levee-body', category: '堤防', name: '复式梯形堤身', object: body },
    { key: 'levee-core', category: '防渗结构', name: '中央防渗心墙', object: core },
    { key: 'levee-filter', category: '反滤排水', name: '堤脚反滤棱体', object: filter },
    { key: 'levee-piezometers', category: '安全监测', name: '堤脚测压观测井', object: wells },
    { key: 'levee-flood-store', category: '防汛设施', name: '防汛物资储备站', object: station },
  ]
  group.userData.shells = shells
  group.userData.daylight = daylight
  group.userData.updateState = state => { if (Number.isFinite(state?.shellAlpha)) setAlpha(state.shellAlpha) }
  group.userData.animate = () => {}
  ;[wallMat, roofMat, ridgeMat, windowMat, timberMat, stoneMat, trunkMat, ditchMat, rockBase, weatheredRock, ...treeMats, ...fieldMats].forEach(mat => mat.dispose())
  soil.dispose(); silt.dispose(); gravel.dispose(); clay.dispose(); rocks.dispose()
  return group
}
