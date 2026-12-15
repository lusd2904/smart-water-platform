import * as THREE from 'three'
import { P } from '../../../wwtp/twin3d/core/palette.js'
import { M as STANDARD_M, lampMat } from '../../../wwtp/twin3d/core/materials.js'
import { PartBuilder } from '../../../wwtp/twin3d/core/builder.js'
import { sceneMaterials, sceneLamp, sceneSignalTower } from '../lowGpu.js'

export const meta = { type: 'ps_pumps_crane', name: '提升泵机间', size: { w: 22, d: 14, h: 8.5 }, refs: ['提升泵组', '电动单梁行车', '变频控制柜'] }
const box = (g, w, h, d, x, y, z, mat) => { const m = new THREE.Mesh(new THREE.BoxGeometry(w, h, d), mat); m.position.set(x, y, z); g.add(m); return m }
const cyl = (g, r, h, x, y, z, mat, rx = 0, rz = 0) => { const m = new THREE.Mesh(new THREE.CylinderGeometry(r, r, h, 20), mat); m.position.set(x, y, z); m.rotation.set(rx, 0, rz); g.add(m); return m }
export function build(opts = {}) {
  const M = sceneMaterials(STANDARD_M, opts.lowGpu)
  const g = new THREE.Group(), pb = new PartBuilder(), equip = [], pumps = []
  g.name = meta.type; g.userData.size = { ...meta.size }
  pb.box(21, .35, 13, 0, 0, 0, M.concreteDark); pb.boxC(21, .18, 13, 0, 8.15, 0, M.roof)
  const columns = new THREE.Group(), columnBuilder = new PartBuilder()
  columns.userData.enclosure = true; g.add(columns)
  for (const x of [-10, -5, 0, 5, 10]) { columnBuilder.box(.25, 8, .25, x, .35, -6.2, M.steel); columnBuilder.box(.25, 8, .25, x, .35, 6.2, M.steel); pb.box(.22, .22, 12.5, x, 7.7, 0, M.steel) }
  columnBuilder.build(columns)
  pb.box(20.5, .2, .2, 0, 7.95, -6.2, M.steel); pb.box(20.5, .2, .2, 0, 7.95, 6.2, M.steel)
  for (const x of [-7.5, -2.5, 2.5, 7.5]) { const w = new THREE.Mesh(new THREE.BoxGeometry(4.6, 6.7, .08), M.glass.clone()); w.position.set(x, 4.05, -6.18); w.userData.shell = true; g.add(w) }
  for (let i = 0; i < 4; i++) { const x = -7.4 + i * 4.9, p = new THREE.Group(); p.position.set(x, 0, -1.1); g.add(p); const pp = new PartBuilder(); pp.cyl(.72, 1.05, 0, 1.25, 0, M.motorBlue, 24); pp.cyl(.52, .65, 0, .55, 0, M.steel, 24); pp.cyl(.84, .16, 0, .2, 0, M.steel); pp.cyl(.2, 1.4, 0, 2.3, 0, M.steel); pp.cyl(.28, .24, 0, 2.98, 0, M.steel); pp.box(.28, .3, .28, 0, 3.25, 0, M.steel); for(let fin=0;fin<8;fin++) pp.box(.055,.65,.08,-.48+fin*.14,1.25,0,M.chrome); pp.build(p); const d = new THREE.Group(); d.position.set(0, 2.9, 0); p.add(d); const dp = new PartBuilder(); for (const [r,h,y,z] of [[.18,1.8,.8,0],[.2,.4,.8,.75],[.28,.32,.8,1.3],[.1,.45,.8,1.65]]) dp.cyl(r,h,0,y,z,M.pipeBlue,16,0,0,Math.PI/2); dp.cyl(.3,.18,0,.8,1.92,M.steel,20,Math.PI/2); dp.cyl(.25,.18,0,1.4,1.65,M.orange,20,Math.PI/2); dp.cyl(.12,.36,0,1.4,2.05,M.chrome,16,0,0,Math.PI/2); dp.build(d); for (const dz of [-.38,.38]) pb.cyl(.035,4.1,x+.6,2.15,dz-1.1,M.chrome,8); const lamp=cyl(p,.1,.13,.58,3.55,.42,opts.lowGpu ? sceneLamp(P.run, true) : lampMat(P.run)); lamp.userData.materialMutable=true; pumps.push({ rotor:p.children[0], lamp }); equip.push({ key:`lift-pump-${i+1}`,category:'立式混流排涝泵',object:p }) }
  const crane = new THREE.Group(); crane.userData.roof=true; g.add(crane); box(crane,17,.32,.48,0,7.25,0,M.orange); box(crane,2.4,.5,.7,0,6.9,0,M.steel); const hoist=box(crane,.14,1.6,.14,0,5.85,0,M.chrome); box(crane,.45,.12,.35,0,5.02,0,M.steel); equip.push({key:'bridge-crane',category:'双梁桥式起重机',object:crane})
  const bridgeDetail=new PartBuilder(); bridgeDetail.box(17,.18,.18,0,7.48,-.25,M.steel); bridgeDetail.box(17,.18,.18,0,7.48,.25,M.steel); bridgeDetail.cyl(.055,.5,0,4.18,0,M.chrome,16); bridgeDetail.cyl(.18,.12,0,3.9,0,M.orange,20); bridgeDetail.build(crane)
  const stair=new PartBuilder(); for(let i=0;i<9;i++){stair.box(2.6,.12,.34,8.8,1.0+i*.38,2.2-i*.55,M.steel)} for(const z of [ -2.2,2.2]) stair.box(.08,4.1,.08,8.8,1.65,z,M.chrome); stair.box(2.6,.08,.08,8.8,3.75,0,M.chrome); stair.build(g)
  for (let i=0;i<6;i++){const x=-8.2+i*1.25,c=box(g,1.02,2.75,.72,x,1.72,5.15,M.wallPanel);box(g,.72,.78,.025,x,2.35,4.77,M.screen);equip.push({key:`vfd-${i+1}`,category:'变频控制柜',object:c})}
  const detector=cyl(g,.16,.24,9.1,6.4,-5.7,opts.lowGpu ? sceneLamp(P.run, true) : lampMat(P.run));box(g,.35,.45,.3,9.1,6.08,-5.7,M.white);equip.push({key:'gas-detector',category:'H2S/CH4气体探测器',object:detector});detector.userData.materialMutable=true;const tower=sceneSignalTower(g,-9.4,7.4,-5.7,.28,M);pb.build(g);const roof=box(g,21,.18,13,0,8.23,0,M.roof);roof.userData.roof=true
  g.userData.labelAnchor=new THREE.Vector3(0,9.2,0);g.userData.equip=equip;let clock=0
  g.userData.animate=(t=0,dt=.016,state={})=>{clock=t;const run=THREE.MathUtils.clamp(state.runningCount??2,0,4),fc=THREE.MathUtils.clamp(state.faultCount??0,0,4);pumps.forEach((p,i)=>{const fault=i>=4-fc,on=fault&&Math.sin(t*9)>0;if(!fault&&i<run)p.rotor.rotation.y+=dt*3.8;const c=fault?(on?P.fault:P.lampOff):(i<run?P.run:P.idle);p.lamp.material.color.setHex(c);p.lamp.material.emissive.setHex(c)});crane.position.x=THREE.MathUtils.damp(crane.position.x,state.maintenance?1:Math.sin(t*.22)*7,1.1,dt);hoist.position.y=5.85+(state.maintenance?.6:.15+.1*Math.sin(t));const gas=Number(state.gasLevel??0)>Number(state.gasLimit??50),flash=gas&&Math.sin(t*9)>0;detector.material.color.setHex(gas?(flash?P.fault:P.lampOff):P.run);Object.values(tower).forEach((m,i)=>{const c=gas?(flash?P.fault:P.lampOff):(i===0?P.run:P.lampOff);m.material.color.setHex(c);m.material.emissive?.setHex(c)})}
  g.userData.updateState=s=>g.userData.animate(clock,.1,s||{});return g
}
