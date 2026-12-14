import * as THREE from 'three'
import { M, lampMat, statusColor } from '../../../wwtp/twin3d/core/materials.js'
import { PartBuilder, textTexture } from '../../../wwtp/twin3d/core/builder.js'
import { signalTower, applyLamps } from '../../../wwtp/twin3d/core/common.js'
import { P, C } from '../../../wwtp/twin3d/core/palette.js'

export const meta = { type: 'v_filter', name: 'V型滤池', size: { w: 34, d: 18, h: 6.5 }, refs: ['V型滤池采用双排滤格、均质石英砂与砾石承托层、滤头滤板及气水联合反冲洗系统。'] }
const material = (color, extra = {}) => new THREE.MeshStandardMaterial({ color, roughness: 0.6, ...extra })
const pipe = (pb, a, b, r, mat) => { const va = new THREE.Vector3(...a), vb = new THREE.Vector3(...b), d = vb.clone().sub(va), geo = new THREE.CylinderGeometry(r, r, d.length(), 10); geo.applyQuaternion(new THREE.Quaternion().setFromUnitVectors(new THREE.Vector3(0,1,0), d.normalize())); const c = va.add(vb).multiplyScalar(.5); pb.add(geo, mat, c.x, c.y, c.z) }
function label(group, text, x, y, z) { const tex = textTexture(text, { w: 512, h: 96, bg: C.labelBg, color: C.labelText }); const m = new THREE.Mesh(new THREE.PlaneGeometry(3.2, 0.6), new THREE.MeshBasicMaterial({ map: tex, transparent: true })); m.position.set(x,y,z); group.add(m) }
export function build(opts = {}) {
  const g = new THREE.Group(); g.name = opts.id || meta.type
  const pb = new PartBuilder(), equip = [], cells = [], surfaces = [], bubbles = []
  const concrete = M.concrete, sand = material(P.sand), gravel = material(P.midGray), pipeGlow = material(P.lineWater, { emissive: P.lineWater, emissiveIntensity: 0.25 }), air = material(P.lineAir)
  // 2×3 concrete filter cells with visible layered media beds.
  for (let row=0; row<2; row++) for (let col=0; col<3; col++) {
    const x=-10.5+col*7, z=row===0?-4.4:4.4, idx=row*3+col
    pb.box(6.5,0.35,7.8,x,0,z,M.concreteDark)
    for (const sx of [-1,1]) pb.box(0.3,4.7,7.8,x+sx*3.1,0.35,z,concrete)
    for (const sz of [-1,1]) pb.box(6.5,4.7,0.3,x,0.35,z+sz*3.75,concrete)
    pb.box(5.9,0.12,7.2,x,1.3,z,M.grating)
    pb.box(5.8,0.82,7.1,x,1.42,z,gravel)
    pb.box(5.8,1.25,7.1,x,2.24,z,sand)
    pb.box(5.85,0.05,7.15,x,1.35,z,M.steel)
    pb.box(5.6,0.1,7.0,x,3.75,z,M.water)
    const w = new THREE.Mesh(new THREE.PlaneGeometry(5.6,7.0), new THREE.MeshStandardMaterial({ color:P.clarified, transparent:true, opacity:0.76, roughness:0.16, depthWrite:false }))
    w.rotation.x=-Math.PI/2; w.position.set(x,4.2,z); g.add(w); surfaces.push({ mesh:w, baseY:4.2, idx })
    // Per-cell compact rising air bubble point cloud, hidden outside backwash.
    const n=50, pos=new Float32Array(n*3); for(let i=0;i<n;i++){pos[i*3]=(Math.random()-.5)*5.3;pos[i*3+1]=Math.random()*2.5;pos[i*3+2]=(Math.random()-.5)*6.7}
    const geo=new THREE.BufferGeometry(); geo.setAttribute('position',new THREE.BufferAttribute(pos,3)); const cloud=new THREE.Points(geo,new THREE.PointsMaterial({color:P.bubble,size:0.10,transparent:true,opacity:0.85,depthWrite:false})); cloud.position.set(x,1.5,z); cloud.visible=false; g.add(cloud); bubbles.push({cloud,pos,idx})
    cells.push({x,z,idx})
    // Inlet V notch and level indicator.
    pb.box(0.12,1.1,5.9,x-2.75,4.15,z,M.stainless)
    pb.boxC(0.42,1.15,0.26,x+3.42,2.5,z+3.3,M.ivory); pb.boxC(0.24,0.08,0.08,x+3.42,3.08,z+3.15,M.screen)
    equip.push({key:`filter-cell-${idx+1}`,category:'滤池',object:new THREE.Object3D(),label:`${idx+1}号滤格`})
  }
  // Center backwash gallery, blue wash-water line, light-blue air manifold and valve array.
  pb.box(33,0.25,1.2,0,0.4,0,M.concreteDark)
  for (const x of [-15,-10,-5,0,5,10,15]) { pb.boxC(.14,4.1,.14,x,2.55,0,M.steel); pb.boxC(.14,.14,1.2,x,4.4,0,M.steel) }
  pipe(pb,[-16,3.4,0],[16,3.4,0],.24,pipeGlow); pipe(pb,[-16,2.65,.42],[16,2.65,.42],.16,air)
  for(const c of cells){ pipe(pb,[c.x,3.4,0],[c.x,3.4,c.z*.55],.11,pipeGlow); pipe(pb,[c.x,2.65,.42],[c.x,2.65,c.z*.55],.09,air); pb.cyl(.22,.32,c.x,3.4,c.z*.55,M.navy,12); pb.boxC(.14,.42,.14,c.x,3.92,c.z*.55,M.yellow) }
  // Safe walkway rails and access decks.
  pb.box(33,.12,1.0,0,5.2,0,M.grating)
  for(const x of [-16,-12,-8,-4,0,4,8,12,16]) for(const z of [-.46,.46]) {pb.cyl(.025,1.0,x,5.76,z,M.railing,6)}
  pb.box(33,.08,.04,0,6.26,-.46,M.railing); pb.box(33,.08,.04,0,6.26,.46,M.railing)
  // Roofless cutaway shell retaining the pool rims and visible media sections.
  pb.build(g);
  const shell = new THREE.Mesh(new THREE.BoxGeometry(33.8,.12,17.8),new THREE.MeshStandardMaterial({color:P.concreteLight,transparent:true,opacity:.14,depthWrite:false})); shell.position.y=5.8; shell.userData.shell=true; g.add(shell)
  const lamps=signalTower(g,16.2,5.2,7.9,.25); applyLamps(lamps,opts.status||'run')
  label(g,'V型滤池 / 反冲洗管廊',0,6.75,-8.7)
  g.userData.size=meta.size; g.userData.labelAnchor=new THREE.Vector3(0,7,0); g.userData.equip=equip
  let current=opts.status||'run', backwash=opts.backwash??false
  const targetOf=s=>s===true?'all':s===false||s==null?null:(Number.isInteger(Number(s))?Number(s)-1:s)
  const updateState=s=>{if(!s)return; if(s.backwash!==undefined)backwash=s.backwash; if(s.status){current=s.status;applyLamps(lamps,current)}; const target=targetOf(backwash); bubbles.forEach(b=>b.cloud.visible=target==='all'||target===b.idx||target===b.idx+1)}
  g.userData.updateState=updateState
  g.userData.animate=(t,dt,state)=>{if(state)updateState(state);const target=targetOf(backwash); for(const s of surfaces){const active=target==='all'||target===s.idx||target===s.idx+1;s.mesh.position.y=s.baseY+(active?Math.sin(t*8+s.idx)*.08:Math.sin(t*1.4+s.idx)*.025);s.mesh.material.color.setHex(active?P.foamDirty:P.clarified)} for(const b of bubbles){if(!b.cloud.visible)continue;const a=b.cloud.geometry.attributes.position; for(let i=0;i<a.count;i++){let y=a.getY(i)+dt*(1.2+(i%7)*.16);if(y>2.5)y=0;a.setY(i,y)}a.needsUpdate=true} }
  updateState({backwash}); return g
}
