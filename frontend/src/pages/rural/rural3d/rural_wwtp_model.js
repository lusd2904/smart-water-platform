import * as THREE from 'three'
import { PartBuilder } from '../../wwtp/twin3d/core/builder.js'

export const meta = {
  type: 'rural_wwtp', name: '农村污水一体化五室处理站', refs: [],
  size: { w: 16, d: 10, h: 4.8 },
}
const material = (color, extra = {}) => new THREE.MeshStandardMaterial({ color, roughness: 0.48, metalness: 0.3, ...extra })
const mark = (group, flags) => { group.traverse(node => Object.assign(node.userData, flags)); return group }
class OwnedBuilder extends PartBuilder {
  add(geometry, ...args) { try { return super.add(geometry, ...args) } finally { geometry.dispose() } }
}
const batch = (group, draw, flags = {}) => { const parts = new OwnedBuilder(); draw(parts); parts.build(group, { cloneMaterials: false }); mark(group, flags); return group }
function instances(group, name, geometry, mat, transforms) {
  const mesh = new THREE.InstancedMesh(geometry, mat, transforms.length), dummy = new THREE.Object3D()
  transforms.forEach(([x, y, z, sx = 1, sy = 1, sz = 1, rz = 0], index) => { dummy.position.set(x, y, z); dummy.scale.set(sx, sy, sz); dummy.rotation.set(0, 0, rz); dummy.updateMatrix(); mesh.setMatrixAt(index, dummy.matrix) })
  mesh.name = name; mesh.castShadow = true; mesh.receiveShadow = true; group.add(mesh); return mesh
}

export function build(opts = {}) {
  const root = new THREE.Group(); root.name = opts.id || meta.type
  const simple = !!opts.lowGpu
  root.userData.size = meta.size; root.userData.labelAnchor = new THREE.Vector3(0, 5.4, 0)
  const mats = {
    concrete: material(0x667b89, { roughness: 0.95, metalness: 0 }), steel: material(0xa3bac8, { metalness: 0.8 }),
    dark: material(0x253b4b), blue: material(0x246d99), teal: material(0x6ba9a3), green: material(0x56844c),
    gravel: material(0x9a9277, { roughness: 1, metalness: 0 }), ivory: material(0xc4d4d5), pv: material(0x173e6b, { emissive: 0x07192e, metalness: 0.6 }),
    earth: material(0x4b352c, { roughness: 1, metalness: 0 }), soil: material(0x758653, { roughness: 1, metalness: 0 }), stone: material(0xb5b09e, { roughness: 0.95, metalness: 0 }),
    plaster: material(0xe5dfcf, { roughness: 0.92, metalness: 0 }), tile: material(0x353e43, { roughness: 0.82, metalness: 0 }),
    wood: material(0x76583c, { roughness: 0.95, metalness: 0 }), foliage: material(0x477b48, { roughness: 0.96, metalness: 0 }),
    shell: material(0x99b5c9, { transparent: true, opacity: opts.shellAlpha ?? 0.4, side: THREE.DoubleSide, depthWrite: false }),
    influent: material(0x999044, { transparent: true, opacity: 0.4, depthWrite: false }),
    bio: material(0x62847a, { transparent: true, opacity: 0.28, depthWrite: false }),
    clear: material(0x55c4d3, { transparent: true, opacity: 0.38, depthWrite: false }),
    uv: material(0xb8b6fa, { emissive: 0x7768e3, emissiveIntensity: .75, roughness: .18 }),
  }
  const chambers = [], rotors = [], equip = [], lamps = {}, groups = {}, resources = new Set(Object.values(mats))
  const state = { ...opts }; let disposed = false, alpha = opts.shellAlpha ?? 0.4, roofCut = false, display, bubbles, wetlandSurface, inletOverflow, wetlandPlants, uvLamps
  const plantDummy = new THREE.Object3D()
  const makeGroup = name => { const group = new THREE.Group(); group.name = name; groups[name] = group; return group }
  const stages = [
    { name: '站台、五室隔墙与透视厢体', build: () => {
      const group = makeGroup('five-chamber-platform')
      batch(group, p => {
        p.boxC(16, 0.32, 10, 0, -0.16, 0, mats.concrete); p.boxC(14, 0.18, 5.2, 0, 0.18, 0, mats.concrete)
        for (let i = 1; i < 5; i++) p.boxC(0.11, 2.55, 5.1, -7 + i * 2.8, 1.5, 0, mats.concrete)
        p.boxC(14, 0.08, 0.18, 0, 0.12, 3.15, mats.steel)
        for (const x of [-6.5,-3.9,-1.3,1.3,3.9,6.5]) for (const z of [-2.72,2.72]) {
          p.boxC(.045,.13,.09,x,2.85,z,mats.steel); p.boxC(.24,.045,.24,x,2.95,z,mats.steel)
        }
        for(let x=-6.4;x<=6.41;x+=1.6) p.boxC(.09,.22,.09,x,3.22,2.58,mats.steel)
      })
      const shell = new THREE.Group(); shell.name = 'rainproof-xray-shell'; group.add(shell)
      batch(shell, p => {
        for (const z of [-2.6, 2.6]) p.boxC(14, 2.7, 0.055, 0, 1.6, z, mats.shell)
        for (const x of [-7, 7]) p.boxC(0.055, 2.7, 5.2, x, 1.6, 0, mats.shell)
      }, { shell: true, enclosure: true, roof: true })
      const frame = new THREE.Group(); frame.name = 'tank-enclosure-frame'; group.add(frame)
      batch(frame, p => {
        for (const x of [-7, -4.2, -1.4, 1.4, 4.2, 7]) for (const z of [-2.65, 2.65]) p.boxC(0.075, 2.85, 0.075, x, 1.65, z, mats.steel)
        for (const z of [-2.65, 2.65]) p.boxC(14.1, 0.1, 0.1, 0, 3.04, z, mats.steel)
        for (const z of [-2.69,2.69]) for (let x = -6.9; x <= 6.91; x += 1.4) {
          p.boxC(.06,2.6,.12,x,1.55,z,mats.blue)
          p.boxC(.2,.065,.13,x,.26,z,mats.steel); p.boxC(.2,.065,.13,x,2.86,z,mats.steel)
        }
        for (const z of [-2.69,2.69]) for (const y of [.4,1.5,2.7]) p.boxC(14,.065,.06,0,y,z,mats.blue)
      }, { enclosure: true, roof: true })
      const lids = new THREE.Group(); lids.name = 'removable-process-roof'; group.add(lids)
      batch(lids, p => {
        for (let i = 0; i < 5; i++) {
          const x=-5.6+i*2.8
          p.boxC(2.65,.07,5.15,x,3.1,0,mats.blue)
          p.boxC(.95,.08,1.35,x,3.17,0,mats.steel)
          for(const dx of [-.24,.24]) p.boxC(.045,.12,.24,x+dx,3.26,0,mats.dark)
          for(const dz of [-2.35,2.35]) for(const dx of [-1.05,1.05]) p.cyl(.035,.035,x+dx,3.16,dz,mats.steel,6)
          p.cyl(.12,.27,x,3.27,-1.7,mats.dark,10); p.cyl(.18,.045,x,3.42,-1.7,mats.steel,12)
        }
        // Stainless access risers and vent stacks make the buried A2O/MBBR cover serviceable.
        for (const [x, z] of [[-5.6, 1.55], [-2.8, 1.55], [0, 1.55], [2.8, 1.55], [5.6, 1.55]]) {
          p.cyl(.24, .11, x, 3.22, z, mats.steel, 16); p.cyl(.16, .08, x, 3.31, z, mats.dark, 12)
          for (let bolt = 0; bolt < 8; bolt++) { const a = bolt * Math.PI / 4; p.cyl(.018, .028, x + Math.cos(a) * .2, 3.29, z + Math.sin(a) * .2, mats.ivory, 6) }
        }
        for (const [x, z] of [[-4.2, -2.02], [1.4, -2.02]]) {
          p.cyl(.075, .45, x, 3.37, z, mats.steel, 10); p.cyl(.12, .045, x, 3.6, z, mats.blue, 12)
          p.cyl(.055, .3, x, 3.76, z, mats.steel, 10); p.boxC(.25, .045, .045, x, 3.89, z, mats.steel)
        }
      }, { roof: true })
      for (let i = 0; i < 5; i++) {
        const water = new THREE.Mesh(new THREE.BoxGeometry(2.63, 0.055, 4.92), i === 0 ? mats.influent : i === 4 ? mats.clear : mats.bio)
        water.name = 'process-water-' + (i + 1); water.position.set(-5.6 + i * 2.8, 1.52, 0); water.userData.chamber = i + 1; water.userData.noPick = true; group.add(water); chambers.push({ water, bio: i === 2, outlet: i === 4 })
      }
      const uv = new THREE.Group(); uv.name = 'ultraviolet-disinfection-bank'; uv.position.set(5.6,1.52,0); group.add(uv)
      const uvBuilder = new OwnedBuilder()
      for(let z=-1.65;z<=1.651;z+=.55) {
        uvBuilder.cyl(.065,2.05,0,.08,z,mats.uv,10,0,0,Math.PI/2)
        uvBuilder.cyl(.105,.14,-.92,.08,z,mats.ivory,10,0,0,Math.PI/2)
        uvBuilder.cyl(.105,.14,.92,.08,z,mats.ivory,10,0,0,Math.PI/2)
      }
      uvBuilder.build(uv,{cloneMaterials:false})
      uvLamps=uv.children.find(mesh=>mesh.material===mats.uv)
      uvLamps.userData.materialMutable=true
      uv.userData.process = 'uv-disinfection'
      return group
    } },
    { name: '格栅提篮、电动葫芦与潜水搅拌器', build: () => {
      const group = makeGroup('screens-and-submerged-mixers')
      batch(group, p => {
        for (let i = 0; i < 10; i++) p.boxC(0.045, 1.6, 1.7, -6.35 + i * 0.16, 1.2, -0.45, mats.steel, 0, 0, -0.16)
        for (const y of [0.45, 2]) p.boxC(1.7, 0.08, 1.8, -5.6, y, -0.45, mats.dark)
        p.cyl(0.16, 1.6, -7, 1.5, 0, mats.blue, 12, 0, 0, Math.PI / 2)
        for (const x of [-6.7, -4.5]) p.boxC(0.08, 3.5, 0.08, x, 2.05, -0.45, mats.steel)
        p.boxC(2.4, 0.13, 0.13, -5.6, 3.8, -0.45, mats.steel); p.boxC(0.4, 0.26, 0.32, -5.6, 3.58, -0.45, mats.blue)
        for (const x of [-5.65, -5.55]) p.cyl(0.018, 1.5, x, 2.7, -0.45, mats.dark, 6)
        p.boxC(0.4, 0.06, 0.3, -5.6, 1.96, -0.45, mats.steel)
        p.boxC(.32,.16,1.9,-5.6,2.12,.2,mats.steel)
        for(let i=0;i<6;i++) p.boxC(.035,.045,1.7,-5.78+i*.072,2.2,.2,mats.steel)
      })
      for (const [index, x] of [-5.5, -2.8].entries()) {
        const mixer = new THREE.Group(); mixer.name = index === 0 ? 'anaerobic-mixer' : 'anoxic-mixer'; mixer.position.set(x, 0.95, 1.45); group.add(mixer)
        batch(mixer, p => { p.cyl(0.21, 0.46, 0, 0, 0, mats.blue, 12); p.cyl(0.045, 0.65, 0, -0.3, 0, mats.steel, 8) })
        const rotor = new THREE.Group(); rotor.position.y = -0.6; mixer.add(rotor)
        batch(rotor, p => { for (let i = 0; i < 3; i++) p.boxC(0.7, 0.055, 0.13, Math.cos(i * Math.PI * 2 / 3) * 0.22, 0, Math.sin(i * Math.PI * 2 / 3) * 0.22, mats.steel, 0, -i * Math.PI * 2 / 3) })
        rotors.push(rotor)
        equip.push({ key: mixer.name, category: '搅拌', object: mixer })
      }
      return group
    } },
    { name: '好氧挂膜支架、微孔曝气与斜管蜂窝', build: () => {
      const group = makeGroup('aerobic-carriers-and-lamella')
      batch(group, p => {
        for (const x of [-0.95, 0.95]) for (const z of [-2.1, 2.1]) p.boxC(0.055, 1.6, 0.055, x, 1.42, z, mats.steel)
        for (const z of [-2.1, 2.1]) p.boxC(2.1, 0.06, 0.08, 0, 2.2, z, mats.steel)
        for (let z = -1.8; z < 2; z += 0.6) p.cyl(0.045, 2.1, 0, 0.42, z, mats.blue, 8, 0, 0, Math.PI / 2)
        p.cyl(0.07, 4.4, 1.05, 0.42, 0, mats.blue, 8, Math.PI / 2)
        for (let z=-1.9; z<=1.91; z+=.38) p.cyl(.024,1.25,.52,1.15,z,mats.teal,6,0,0,.08)
        for (const z of [-1.85,1.85]) p.boxC(2.15,.06,.075,0,2.22,z,mats.steel)
        for(const z of [-1.9,1.9]) p.boxC(2.25,.07,.08,-2.8,2.2,z,mats.steel)
        for(let x=-3.85;x<=-1.7;x+=.42) for(let z=-1.8;z<=1.81;z+=.6) p.cyl(.012,1.45,x,1.45,z,mats.dark,5)
        p.boxC(2.35,.08,4.3,2.8,.45,0,mats.dark)
        for(const z of [-2.18,2.18]) {
          p.boxC(2.5,.3,.12,2.8,2.05,z,mats.steel)
          for(let x=1.7;x<3.91;x+=.22) p.boxC(.08,.12,.04,x,2.24,z,mats.dark)
        }
        p.cyl(.09,4.5,2.8,.58,0,mats.blue,10,Math.PI/2)
      })
      const carriers = [], discs = [], anoxicCarriers = [], tubes = []
      for (let z = -1.8; z <= 1.8; z += 0.6) for (let x = -0.9; x <= 0.91; x += 0.45) {
        discs.push([x, 0.48, z]); for (let y = 0.85; y < 2.1; y += 0.32) carriers.push([x, y, z])
      }
      for(let z=-1.8;z<=1.81;z+=.6) for(let x=-3.9;x<=-1.8;x+=.42) {
        for(let y=.85;y<2.1;y+=.34) anoxicCarriers.push([x,y,z,1,.9,1,(x+z)%2*.08])
      }
      instances(group, 'anoxic-zone-submerged-biofilm-carriers', new THREE.TorusGeometry(0.13,0.035,4,8), mats.teal, anoxicCarriers)
      instances(group, 'biofilm-carrier-matrix', new THREE.TorusGeometry(0.13, 0.035, 4, 8), mats.teal, carriers)
      instances(group, 'microporous-aeration-discs', new THREE.CylinderGeometry(0.13, 0.13, 0.05, 10), mats.dark, discs)
      for (let x = 1.85; x < 3.85; x += 0.32) for (let z = -1.9; z < 2; z += 0.34) tubes.push([x, 1.85, z, 1, 1, 1, -0.5])
      const tubeMat = material(0xb7c6bd, { side: THREE.DoubleSide }); resources.add(tubeMat)
      instances(group, 'inclined-hexagonal-honeycomb-tubes', new THREE.CylinderGeometry(0.17, 0.17, 0.9, 6, 1, true), tubeMat, tubes)
      return group
    } },
    { name: '卵石滤床与水生芦苇湿地', build: () => {
      const group = makeGroup('constructed-wetland')
      batch(group, p => {
        p.boxC(2.5, 0.22, 4.9, 11.1, 1.98, 0, mats.gravel); p.boxC(2.5, 0.15, 4.9, 11.1, 1.79, 0, mats.dark); p.cyl(0.13, 1.2, 12.5, 1.05, 0, mats.blue, 12, 0, 0, Math.PI / 2)
        p.boxC(.16,.52,4.95,9.82,2.08,0,mats.stone); p.boxC(.16,.52,4.95,12.38,2.08,0,mats.stone)
        p.boxC(.3,.16,4.95,12.68,1.7,0,mats.concrete); p.boxC(1.9,.13,4.95,13.75,1.59,0,mats.stone)
        p.boxC(2.2,.08,.17,11.1,2.25,-2.52,mats.steel); p.boxC(2.2,.08,.17,11.1,2.25,2.52,mats.steel)
        // Zoned inlet distribution headers and a triangular measuring weir in the outlet channel.
        for (const z of [-1.72, -.58, .58, 1.72]) { p.cyl(.035, 2.12, 11.1, 2.12, z, mats.blue, 8, 0, 0, Math.PI / 2); for (let x = 10.18; x <= 12.02; x += .46) p.cyl(.018, .09, x, 2.08, z, mats.steel, 6) }
        p.boxC(.075,.55,1.15,13.62,1.93,0,mats.ivory); p.boxC(.08,.3,.08,13.62,1.5,-.35,mats.steel); p.boxC(.08,.3,.08,13.62,1.5,.35,mats.steel)
        p.boxC(.2,.08,1.3,13.62,2.22,0,mats.steel)
      })
      wetlandSurface = new THREE.Mesh(new THREE.PlaneGeometry(2.32, 4.72, simple ? 6 : 12, simple ? 8 : 16), mats.clear.clone())
      wetlandSurface.material.opacity = 0.36; wetlandSurface.rotation.x = -Math.PI / 2; wetlandSurface.position.set(11.1, 2.12, 0); wetlandSurface.name = 'dynamic-subsurface-wetland-water'; wetlandSurface.userData.noPick = true; group.add(wetlandSurface)
      const stones = [], stems = [], heads = []
      const stoneCount = simple ? 36 : 96, reedCount = simple ? 18 : 36
      for (let i = 0; i < stoneCount; i++) stones.push([10 + (i % 8) * 0.31, 2.13, -2.1 + Math.floor(i / 8) * 0.38, 1, 0.65, 1])
      for (let i = 0; i < reedCount; i++) { const x = 10.05 + (i % 6) * 0.4, z = -2 + Math.floor(i / 6) * 0.78, h = 0.85 + (i % 5) * 0.1; stems.push([x, 2.15 + h / 2, z, 1, h, 1, (i % 3 - 1) * 0.09]); heads.push([x, 2.15 + h, z]) }
      instances(group, 'wetland-gravel-pebbles', new THREE.IcosahedronGeometry(0.14, 0), mats.gravel, stones)
      wetlandPlants = {
        stems: instances(group, 'aquatic-reed-stems', new THREE.CylinderGeometry(0.018, 0.035, 1, 5), mats.green, stems),
        heads: instances(group, 'reed-seed-heads', new THREE.CylinderGeometry(0.045, 0.035, 0.23, 6), mats.dark, heads),
        stemTransforms: stems, headTransforms: heads,
      }
      // Emergent canna clusters add a second wetland species; low GPU keeps fewer broad leaves.
      if (!simple) {
        const cannaStems = [], cannaLeaves = []
        for (let i = 0; i < 10; i++) {
          const x = 10.18 + (i % 5) * .43, z = -1.72 + Math.floor(i / 5) * 3.35, height = 1.05 + (i % 3) * .12
          cannaStems.push([x, 2.18 + height / 2, z, 1, height, 1])
          for (let leaf = 0; leaf < 3; leaf++) cannaLeaves.push([x + (leaf - 1) * .12, 2.48 + leaf * .2, z + (leaf % 2 ? .16 : -.16), .42, .72, .12, (leaf - 1) * .3])
        }
        instances(group, 'canna-emergent-wetland-stems', new THREE.CylinderGeometry(.025, .045, 1, 5), mats.green, cannaStems)
        instances(group, 'canna-broad-leaves', new THREE.SphereGeometry(1, 7, 5), mats.teal, cannaLeaves)
      }
      return group
    } },
    { name: '隔音罗茨风机房、光伏与视频球机', build: () => {
      const group = makeGroup('blower-pv-and-telemetry')
      const blower = new THREE.Group(); blower.name = 'roots-blower'; blower.position.set(-1.1, 0.2, -3.7); group.add(blower); equip.push({ key: 'roots-blower', category: '风机', object: blower })
      batch(blower, p => {
        p.boxC(2.4, 0.14, 1.4, 0, 0.07, 0, mats.dark); p.cyl(0.31, 0.9, -0.5, 0.52, 0, mats.blue, 16, 0, 0, Math.PI / 2); p.cyl(0.35, 0.7, 0.5, 0.5, 0, mats.steel, 16, 0, 0, Math.PI / 2); p.cyl(0.1, 1.5, 0.6, 0.6, 0.6, mats.blue, 10, Math.PI / 2)
        p.cyl(.29,.48,-.5,.52,.48,mats.steel,12,0,0,Math.PI/2); p.cyl(.29,.48,.5,.5,.38,mats.steel,12,0,0,Math.PI/2)
        p.cyl(.055,.72,1.05,.58,.58,mats.blue,8,Math.PI/2); p.cyl(.11,.09,1.05,.99,.58,mats.steel,8)
      })
      const hood = new THREE.Group(); hood.name = 'acoustic-removable-blower-hood'; blower.add(hood)
      batch(hood, p => { for (const z of [-0.74, 0.74]) p.boxC(2.5, 1.4, 0.055, 0, 0.85, z, mats.ivory); for (const x of [-1.25, 1.25]) p.boxC(0.055, 1.4, 1.5, x, 0.85, 0, mats.ivory); p.boxC(2.55, 0.06, 1.55, 0, 1.58, 0, mats.ivory); for (let i = 0; i < 9; i++) p.boxC(0.15, 0.65, 0.06, -0.85 + i * 0.21, 0.85, 0.78, mats.dark) }, { enclosure: true, roof: true })
      const fan = new THREE.Group(); fan.name = 'blower-cooling-fan'; fan.position.set(-0.95, 0.54, 0); blower.add(fan)
      batch(fan, p => { for (let i = 0; i < 4; i++) p.boxC(0.035, 0.42, 0.08, 0, 0, 0, mats.steel, i * Math.PI / 4) }); root.userData.fan = fan
      const solar = new THREE.Group(); solar.name = 'pv-canopy-and-supports'; group.add(solar)
      batch(solar, p => {
        for (const x of [2.3, 5.7]) for (const z of [-4.4, -3]) p.boxC(0.08, 3.5, 0.08, x, 1.95, z, mats.steel)
        p.boxC(4, 0.08, 2.1, 4, 3.75, -3.7, mats.steel)
        for (let i = 0; i < 6; i++) {
          const x=2.4+i*.64
          p.boxC(0.6,0.045,1.95,x,3.83,-3.7,mats.pv,-.14)
          p.boxC(.012,.018,1.85,x-.16,3.87,-3.7,mats.steel,-.14)
          p.boxC(.012,.018,1.85,x,3.87,-3.7,mats.steel,-.14)
          p.boxC(.012,.018,1.85,x+.16,3.87,-3.7,mats.steel,-.14)
          for(const dz of [-.48,0,.48]) p.boxC(.55,.018,.012,x,3.87,-3.7+dz,mats.steel,-.14)
        }
      }, { roof: true, enclosure: true })
      batch(group, p => {
        p.boxC(0.75, 1.2, 0.4, 6.7, 0.9, -3.7, mats.ivory); p.boxC(0.55, 0.38, 0.04, 6.7, 1.18, -3.47, mats.dark)
        p.boxC(0.55, 0.8, 0.24, 2.4, 0.95, -3.5, mats.ivory); p.boxC(0.4, 0.12, 0.03, 2.4, 1.15, -3.36, mats.blue)
        // Chemical dosing vessel, bund, tubing, and local pressure gauge.
        p.cyl(.31,.9,1.3,.49,-3.3,mats.teal,16); p.cyl(.34,.1,1.3,.98,-3.3,mats.steel,16)
        p.cyl(.045,.72,1.3,1.32,-3.3,mats.blue,8); p.cyl(.15,.07,1.3,1.72,-3.3,mats.ivory,12)
        p.box(.92,.12,.82,1.3,.12,-3.3,mats.concrete); p.cyl(.12,.05,1.9,1.42,-3.3,mats.ivory,12,Math.PI/2)
        p.cyl(.012,.22,1.9,1.43,-3.3,mats.wood,6,0,0,.35)
        for(let rib=-5.2;rib<=-2.2;rib+=.5) p.boxC(.035,.035,.94,2.35,3.9,rib,mats.steel)
        p.cyl(0.055, 4.2, -7.2, 2.3, 3.8, mats.steel, 10); p.boxC(0.65, 0.08, 0.08, -6.9, 4.3, 3.8, mats.steel)
        p.cyl(0.16, 0.14, -6.6, 4.14, 3.8, mats.ivory, 12)
      })
      const camera = new THREE.Mesh(new THREE.SphereGeometry(0.14, 12, 8, 0, Math.PI * 2, 0, Math.PI / 2), mats.dark); camera.rotation.x = Math.PI; camera.position.set(-6.6, 4.08, 3.8); group.add(camera)
      const canvas = document.createElement('canvas'); canvas.width = 512; canvas.height = 256
      const texture = new THREE.CanvasTexture(canvas); texture.colorSpace = THREE.SRGBColorSpace
      const screen = new THREE.Mesh(new THREE.PlaneGeometry(0.51, 0.3), new THREE.MeshBasicMaterial({ map: texture })); screen.position.set(6.7, 1.18, -3.44); group.add(screen); display = { canvas, ctx: canvas.getContext('2d'), texture }; equip.push({ key: 'plc-screen', category: '仪表', object: screen })
      for (const [i, key] of ['green', 'yellow', 'red'].entries()) { const mesh = new THREE.Mesh(new THREE.CylinderGeometry(0.07, 0.07, 0.12, 10), material(0x253949)); mesh.position.set(7.2, 2 + i * 0.14, 3.8); mesh.userData.lampColor = [0x39d998, 0xffbe5e, 0xff4b55][i]; lamps[key] = mesh; group.add(mesh) }
      return group
    } },
    { name: '实例化气泡、站区流线与生态围护', build: () => {
      const group = makeGroup('water-effects-and-perimeter')
      const positions = new Float32Array((simple ? 36 : 90) * 3), geometry = new THREE.BufferGeometry(); geometry.setAttribute('position', new THREE.BufferAttribute(positions, 3))
      bubbles = new THREE.Points(geometry, new THREE.PointsMaterial({ color: 0xc5f4ff, transparent: true, opacity: 0.75, size: 0.09, depthWrite: false })); bubbles.name = 'aeration-bubbles'; group.add(bubbles)
      const fence = new THREE.Group(); fence.name = 'removable-perimeter-enclosure'; group.add(fence)
      batch(fence, p => { for (const z of [-4.65, 4.65]) { for (let x = -7.5; x < 7.6; x += 0.75) p.boxC(0.035, 0.95, 0.035, x, 0.7, z, mats.green); p.boxC(15.1, 0.04, 0.04, 0, 1.15, z, mats.green) } for (const x of [-7.5, 7.5]) p.boxC(0.04, 0.04, 9.3, x, 1.15, 0, mats.green) }, { enclosure: true, roof: true })
      return group
    } },
    { name: '苏南水乡村落、石板路与受纳河道', build: () => {
      const group = makeGroup('jiangnan-waterside-village')
      batch(group, p => {
        p.boxC(82, 2.4, 62, 0, -1.35, 0, mats.earth)
        for (const y of [-.65, -1.5, -2.2]) p.boxC(82, .09, .04, 0, y, 31.02, mats.wood)
        p.boxC(78, 0.16, 58, 0, -0.12, 0, mats.stone)
        p.boxC(57, 0.1, 3.2, -2, -0.08, 12.2, mats.stone)
        p.boxC(54, 0.06, 2.1, -1, -0.01, 12.2, mats.concrete)
        for (let i = 0; i < 18; i++) p.boxC(0.035, 0.035, 1.75, -27 + i * 3.05, 0.04, 12.2, mats.dark)
        for (let i = 0; i < 4; i++) {
          const x = -26 + i * 15, z = -20 - (i % 2) * 3
          p.boxC(8.2, 3.1, 6.3, x, 1.45, z, mats.plaster)
          p.boxC(8.9, 0.18, 7.5, x, 2.96, z, mats.wood)
          p.boxC(4.9, 0.2, 7.5, x - 2.15, 3.95, z, mats.tile, 0, 0, 0.48)
          p.boxC(4.9, 0.2, 7.5, x + 2.15, 3.95, z, mats.tile, 0, 0, -0.48)
          p.boxC(0.28, 0.3, 7.7, x, 5.1, z, mats.dark)
          for(let row=0;row<6;row++) for(let tile=-3;tile<=3;tile++) {
            const zz=z-3.05+tile*.92, offset=(row%2)*.42
            p.boxC(.72,.055,.035,x-2.1+row*.82+offset,3.88+row*.34,zz,mats.stone,0,0,.48)
            p.boxC(.72,.055,.035,x+2.1-row*.82-offset,3.88+row*.34,zz,mats.stone,0,0,-.48)
          }
          p.boxC(8.8,.14,.18,x,2.85,z+3.82,mats.dark)
          for (const dx of [-2.7, 2.7]) for (const dz of [-3.18, 3.18]) p.boxC(0.34, 3.2, 0.34, x + dx, 1.48, z + dz, mats.plaster)
          for (const wx of [-2.35, 2.35]) { p.boxC(0.92, 1.2, 0.08, x + wx, 1.92, z + 3.21, mats.dark); p.boxC(0.92, 0.08, 0.13, x + wx, 2.54, z + 3.24, mats.wood) }
          p.boxC(1.1, 2.2, 0.13, x, 1.12, z + 3.26, mats.wood)
          p.boxC(1.45, 0.16, 0.14, x, 2.3, z + 3.34, mats.wood)
          for (const wx of [-2.35, 2.35]) {
            for (const mullion of [-.35, 0, .35]) p.boxC(.045, 1.2, .1, x + wx + mullion, 1.92, z + 3.29, mats.wood)
            p.boxC(.92, .05, .1, x + wx, 1.92, z + 3.29, mats.wood)
          }
          // Stepped gable infill follows the two roof pitches, facing the village path.
          for (let g = -4; g <= 4; g++) {
            const height = 2.05 - Math.abs(g) * .48
            for (const side of [-1, 1]) p.boxC(.96, height, .12, x + g * .92, 3 + height / 2, z + side * 3.12, mats.plaster)
          }
          for (const dx of [-4.25, 4.25]) p.boxC(.12, .18, 7.7, x + dx, 2.95, z, mats.dark)
        }
        p.boxC(74, 0.26, 3.4, 0, -0.02, 25, mats.blue)
        p.boxC(74, 0.38, 1.2, 0, 0.08, 23, mats.stone); p.boxC(74, 0.38, 1.2, 0, 0.08, 27, mats.stone)
        for (let x = -35; x < 36; x += 2) p.boxC(1.45, 0.018, 1.2, x, -0.115, -27, mats.green)
        // Downstream planted polishing channel and riprap lined creek to the village river.
        p.boxC(13,.18,2.8,13.8,1.02,1.6,mats.gravel); p.boxC(12.6,.07,2.25,13.8,1.15,1.6,mats.clear)
        p.boxC(12.8,.42,.18,13.8,1.25,.13,mats.stone); p.boxC(12.8,.42,.18,13.8,1.25,3.08,mats.stone)
        p.boxC(2.1,.18,2.5,20.8,.92,1.6,mats.stone)
        for(let x=8.2;x<20;x+=.85) { p.cyl(.025,.74,x,1.46,.48,mats.green,5); p.cyl(.025,.68,x+.24,1.43,2.65,mats.green,5) }
        for(let x=8.5;x<19.5;x+=1.15) p.boxC(.72,.08,.22,x,.63,1.58,mats.stone)
        p.boxC(16,.22,.18,13.5,.16,5.4,mats.green); p.boxC(16,.18,.18,13.5,.16,7.2,mats.green)
      })
      const treeData = [], shrubData = []
      const treeCount = simple ? 16 : 34
      for (let i = 0; i < treeCount; i++) {
        const side = i % 2 ? -1 : 1, x = side * (19 + (i % 4) * 3.2), z = -21 + Math.floor(i / 2) * 2.6
        treeData.push([x, 2.65, z, 1.25, 1.1 + (i % 4) * 0.1, 1.2])
        shrubData.push([x + side * 1.4, 0.7, z + 1.1, 1.3, 1, 1.1])
      }
      const canopyClusters = treeData.flatMap(([x,y,z,sx,sy,sz]) => [[x-.6,y,z,sx*.85,sy*.8,sz*.85],[x+.65,y+.35,z+.18,sx*.72,sy*.7,sz*.74],[x,y+.8,z-.12,sx*.65,sy*.65,sz*.68]])
      instances(group, 'waterside-tree-canopies', new THREE.SphereGeometry(1, 8, 6), mats.foliage, canopyClusters)
      instances(group, 'waterside-tree-trunks', new THREE.CylinderGeometry(0.13, 0.2, 2.3, 6), mats.wood, treeData.map(([x, y, z]) => [x, 0.9, z, 1, 1, 1]))
      instances(group, 'field-edge-shrubs', new THREE.SphereGeometry(0.7, 7, 5), mats.green, shrubData)
      const willows = [-27, -12, 12, 28]
      batch(group, p => {
        for (const x of willows) {
          p.cyl(.17, 3.3, x, 1.5, 21.5, mats.wood, 7, 0, 0, -.12)
          for (let twig = 0; twig < 9; twig++) {
            const angle = twig * Math.PI * 2 / 9
            p.cyl(.035, 1.75, x + Math.cos(angle) * 1.45, 2.05, 21.5 + Math.sin(angle) * 1.2, mats.foliage, 5)
          }
        }
        for (let step = 0; step < 5; step++) p.boxC(4.4, .18, .48, 0, .34 - step * .12, 22.3 + step * .43, mats.stone)
      })
      instances(group, 'riverside-weeping-willow-crowns', new THREE.SphereGeometry(1, 8, 6), mats.foliage, willows.flatMap(x => [[x,3.1,21.5,1.8,.75,1.6],[x-1.2,2.1,21.5,.6,1.3,.65],[x+1.2,2.1,21.5,.6,1.3,.65]]))
      return group
    } },
    { name: '人工格栅井、进水跌水与巴氏槽监测', build: () => {
      const group = makeGroup('inlet-screen-and-parshall-monitor')
      batch(group, p => {
        p.boxC(2.4, 0.45, 2.5, -9.1, 0.08, 0, mats.concrete)
        p.boxC(1.92, 0.12, 2.02, -9.1, 0.33, 0, mats.dark)
        p.boxC(1.72, 0.08, 1.8, -9.1, 0.44, 0, mats.influent)
        for (let i = 0; i < 8; i++) p.boxC(0.055, 1.25, 0.055, -9.65 + i * 0.16, 0.88, -0.1, mats.steel, 0, 0, -0.22)
        p.boxC(0.22, 0.22, 0.22, -9.1, 1.72, -0.1, mats.blue)
        // Dedicated lift-pump guide rails descend through the inlet screen opening.
        for (const x of [-9.48, -8.72]) { p.cyl(.035, 1.85, x, 1.3, .7, mats.steel, 8); p.cyl(.045, .12, x, .43, .7, mats.blue, 8) }
        p.cyl(.16, .36, -9.1, .42, .7, mats.blue, 12); p.cyl(.12, .25, -9.1, .73, .7, mats.steel, 10)
        p.boxC(2.4, 0.65, 1.1, 9.1, 0.24, 0.1, mats.concrete)
        p.boxC(1.95, 0.055, 0.75, 9.1, 0.61, 0.1, mats.clear)
        p.boxC(0.22, 1.4, 0.22, 9.1, 1.1, 0.75, mats.steel)
        p.cyl(0.28, 0.18, 9.1, 1.82, 0.75, mats.dark, 12)
        p.cyl(0.11, 0.08, 9.1, 1.88, 0.61, mats.ivory, 12)
        p.cyl(0.05, 1.2, 7.7, 2.9, 3.4, mats.steel, 8)
        p.boxC(0.48, 0.07, 0.08, 7.7, 3.5, 3.4, mats.dark)
        p.cyl(0.14, 0.16, 7.82, 3.39, 3.4, mats.ivory, 12)
      })
      const camera = new THREE.Mesh(new THREE.SphereGeometry(0.12, 12, 8), mats.dark); camera.position.set(7.82, 3.39, 3.4); group.add(camera)
      return group
    } },
    { name: '调节池溢流堰与应急回流', build: () => {
      const group = makeGroup('storm-equalization-overflow')
      batch(group, p => {
        p.boxC(2.35, 0.5, 2.45, -9.1, 0.05, 0, mats.concrete)
        p.boxC(2.05, 0.08, 2.15, -9.1, 0.34, 0, mats.dark)
        p.boxC(2.1, 0.12, 0.12, -9.1, 1.1, -0.88, mats.steel)
        p.cyl(0.09, 3.2, -9.1, 0.8, -0.72, mats.blue, 10, Math.PI / 2)
        p.boxC(0.8, 0.3, 0.15, -8.3, 1.0, -0.72, mats.blue)
        p.boxC(1.35, 0.11, 0.95, -1.3, 3.18, -2.75, mats.steel)
        p.boxC(1.12, 0.08, 0.72, -1.3, 3.26, -2.75, mats.dark)
        p.boxC(0.7, 1.1, 0.65, 2.35, 0.64, -3.55, mats.ivory)
        p.boxC(0.45, 0.14, 0.04, 2.35, 0.84, -3.21, mats.blue)
      })
      inletOverflow = new THREE.Mesh(new THREE.BoxGeometry(1.62, 0.045, 1.72), mats.influent.clone())
      inletOverflow.position.set(-9.1, 0.48, 0); inletOverflow.name = 'dynamic-equalization-water'; inletOverflow.userData.noPick = true; group.add(inletOverflow)
      return group
    } },
  ]
  root.userData.chambers = chambers; root.userData.equip = equip; root.userData.lamps = lamps
  root.userData.setShellOpacity = value => {
    alpha = THREE.MathUtils.clamp(Number(value), 0.15, 1)
    root.traverse(node => { if (!node.userData.shell) return; for (const shell of Array.isArray(node.material) ? node.material : [node.material]) { if (!shell) continue; shell.opacity = alpha; shell.transparent = alpha < 1; shell.depthWrite = alpha >= 1 } })
  }
  root.userData.setRoofCut = value => { roofCut = !!value; root.traverse(node => { if (node.userData.roof || node.userData.enclosure) node.visible = !roofCut }) }
  root.userData.setCutProgress = value => root.userData.setRoofCut(Number(value) > 0.5)
  root.userData.updateState = next => {
    Object.assign(state, next || {}); root.userData.running = state.status === 'running' && !state.powerAnom; root.userData.warning = !!state.powerAnom || ['fault', 'offline'].includes(state.status)
    const runoff = THREE.MathUtils.clamp(Number(state.stormRunoff) || 0, 0, 1), qualityBad = state.compliant === false
    const rainTier = runoff < 0.08 ? 0 : runoff < 0.2 ? 1 : runoff < 0.38 ? 2 : runoff < 0.58 ? 3 : runoff < 0.8 ? 4 : 5
    root.userData.rainTier = rainTier
    if (inletOverflow) { inletOverflow.position.y = 0.48 + runoff * 0.74; inletOverflow.material.color.setHex(rainTier >= 5 ? 0x9a6440 : 0x999044) }
    if (wetlandSurface) { wetlandSurface.position.y = 2.1 + runoff * 0.31; wetlandSurface.material.opacity = 0.3 + runoff * 0.16 }
    if (chambers[4]?.water.material?.color) chambers[4].water.material.color.setHex(qualityBad ? 0xb76534 : runoff > 0.6 ? 0x927647 : 0x55c4d3)
    if (chambers[0]) chambers[0].water.position.y = 1.52 + runoff * 0.9
    if (bubbles) bubbles.visible = root.userData.running
    for (const [key, mesh] of Object.entries(lamps)) { const active = root.userData.warning ? key === 'red' : key === 'green' && root.userData.running; mesh.userData.active = active; mesh.material.color.setHex(active ? mesh.userData.lampColor : 0x253949); mesh.material.emissive.setHex(active ? mesh.userData.lampColor : 0); mesh.material.emissiveIntensity = active ? 1.5 : 0 }
    if (display) {
      const signature = [state.code, state.dailyKwh, state.loadRate, state.compliant, state.powerAnom, runoff > 0.6].join('|')
      if (display.signature !== signature) { const { ctx, canvas, texture } = display; ctx.fillStyle = '#071b2c'; ctx.fillRect(0, 0, canvas.width, canvas.height); ctx.fillStyle = '#54d5e8'; ctx.font = 'bold 27px sans-serif'; ctx.fillText(state.code || 'RURAL-STATION', 20, 48); ctx.fillStyle = '#d8f5ff'; ctx.font = '23px sans-serif'; ctx.fillText('日电 ' + (Number(state.dailyKwh) || 0).toFixed(1) + ' kWh', 20, 106); ctx.fillText('负荷 ' + (Number(state.loadRate) || 0).toFixed(1) + ' %', 20, 156); ctx.fillStyle = qualityBad || runoff > 0.6 ? '#ff9b64' : '#48d59c'; ctx.fillText(state.powerAnom ? '零电量停机' : qualityBad ? '出水超标' : runoff > 0.6 ? '暴雨浑浊风险' : '4G 在线', 20, 210); texture.needsUpdate = true; display.signature = signature }
    }
  }
  root.userData.animate = (t, dt = 0) => {
    root.userData.elapsed = t
    if (root.userData.running) { rotors.forEach((rotor, i) => { rotor.rotation.y += Math.min(dt, 0.05) * (i ? 0.8 : -0.65) }); if (root.userData.fan) root.userData.fan.rotation.x += Math.min(dt, 0.05) * 8 }
    if (bubbles && root.userData.running) { const pos = bubbles.geometry.attributes.position; for (let i = 0; i < pos.count; i++) pos.setXYZ(i, -0.95 + (i % 6) * 0.38 + Math.sin(t + i) * 0.04, 0.55 + (t * (0.35 + i % 5 * 0.08) + i * 0.27) % 1.85, -1.8 + (i % 7) * 0.6); pos.needsUpdate = true }
    if(wetlandPlants) {
      wetlandPlants.stemTransforms.forEach(([x,y,z,sx,sy,sz],i)=>{
        plantDummy.position.set(x+Math.sin(t*.85+i*.7)*.12,y,z+Math.cos(t*.7+i*.6)*.07)
        plantDummy.scale.set(sx,sy,sz); plantDummy.rotation.set(0,0,(i%3-1)*.09+Math.sin(t*.8+i)*.045); plantDummy.updateMatrix(); wetlandPlants.stems.setMatrixAt(i,plantDummy.matrix)
      })
      wetlandPlants.stems.instanceMatrix.needsUpdate=true
      wetlandPlants.headTransforms.forEach(([x,y,z],i)=>{
        plantDummy.position.set(x+Math.sin(t*.85+i*.7)*.12,y,z+Math.cos(t*.7+i*.6)*.07)
        plantDummy.scale.set(1,1,1); plantDummy.rotation.set(0,0,Math.sin(t*.8+i)*.05); plantDummy.updateMatrix(); wetlandPlants.heads.setMatrixAt(i,plantDummy.matrix)
      })
      wetlandPlants.heads.instanceMatrix.needsUpdate=true
    }
    if(uvLamps) uvLamps.material.emissiveIntensity=.55+.18*Math.sin(t*1.6)
    if (lamps.red) lamps.red.material.emissiveIntensity = root.userData.warning ? (Math.floor(t * 4) % 2 ? 2.2 : 0.08) : 0
  }
  root.userData.stages = stages.map(stage => ({ ...stage, build: () => { if (disposed) return null; const group = stage.build(); root.add(group); root.userData.updateState(state); root.userData.setShellOpacity(alpha); root.userData.setRoofCut(roofCut); for (const entry of equip) entry.object.userData.__equip = entry; return group } }))
  root.userData.dispose = () => { if (disposed) return; disposed = true; const geometries = new Set(), materials = new Set(resources), textures = new Set(); root.traverse(node => { if (node.geometry) geometries.add(node.geometry); if (node.material) materials.add(node.material) }); for (const mat of materials) { for (const value of Object.values(mat)) if (value?.isTexture) textures.add(value); mat.dispose() } geometries.forEach(geometry => geometry.dispose()); textures.forEach(texture => texture.dispose()); root.removeFromParent(); root.clear() }
  if (!opts.progressive) root.userData.stages.forEach(stage => stage.build())
  root.userData.updateState(state)
  return root
}

export function updateState(root, state = {}) { root.userData.updateState?.(state) }
