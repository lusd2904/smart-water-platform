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
  // 钢板围护、连续百叶窗与安全出口雨棚，玻璃观察面继续展示泵组。
  for(const x of [-7.5,-2.5,2.5,7.5]){const low=box(g,4.65,1.15,.12,x,.94,6.18,M.wallPanel),high=box(g,4.65,.72,.12,x,7.35,6.18,M.wallPanel);low.userData.shell=true;high.userData.shell=true}
  const back=box(g,20.4,6.1,.12,0,4.05,-6.15,M.wallPanel);back.userData.shell=true;for(const z of [-4.2,0,4.2]){const left=box(g,.12,6.2,4.1,-10.15,4.05,z,M.wallPanel),right=box(g,.12,6.2,4.1,10.15,4.05,z,M.wallPanel);left.userData.shell=true;right.userData.shell=true}
  const louver=new PartBuilder();for(let i=0;i<8;i++)louver.box(3.4,.075,.1,0,5.25+i*.14,6.08,M.steel);louver.build(g)
  box(g,2.4,.12,1.15,-8.8,3.2,6.8,M.roof);for(const x of [-9.85,-7.75])box(g,.1,.32,1.1,x,3.02,6.8,M.steel);const exit=box(g,1.65,2.65,.1,-8.8,1.45,6.14,M.steel);exit.userData.shell=true;box(g,.12,2.35,.04,-8.8,1.45,6.07,M.yellow)
  for (let i = 0; i < 4; i++) { const x = -7.4 + i * 4.9, p = new THREE.Group(); p.position.set(x, 0, -1.1); g.add(p); const pp = new PartBuilder(); pp.cyl(.72, 1.05, 0, 1.25, 0, M.motorBlue, 24); pp.cyl(.52, .65, 0, .55, 0, M.steel, 24); pp.cyl(.84, .16, 0, .2, 0, M.steel); pp.cyl(.2, 1.4, 0, 2.3, 0, M.steel); pp.cyl(.28, .24, 0, 2.98, 0, M.steel); pp.box(.28, .3, .28, 0, 3.25, 0, M.steel); for(let fin=0;fin<8;fin++) pp.box(.055,.65,.08,-.48+fin*.14,1.25,0,M.chrome); pp.build(p); const d = new THREE.Group(); d.position.set(0, 2.9, 0); p.add(d); const dp = new PartBuilder(); for (const [r,h,y,z] of [[.18,1.8,.8,0],[.2,.4,.8,.75],[.28,.32,.8,1.3],[.1,.45,.8,1.65]]) dp.cyl(r,h,0,y,z,M.pipeBlue,16,0,0,Math.PI/2); dp.cyl(.3,.18,0,.8,1.92,M.steel,20,Math.PI/2); dp.cyl(.25,.18,0,1.4,1.65,M.orange,20,Math.PI/2); dp.cyl(.12,.36,0,1.4,2.05,M.chrome,16,0,0,Math.PI/2); dp.build(d); for (const dz of [-.38,.38]) pb.cyl(.035,4.1,x+.6,2.15,dz-1.1,M.chrome,8); const lamp=cyl(p,.1,.13,.58,3.55,.42,opts.lowGpu ? sceneLamp(P.run, true) : lampMat(P.run)); lamp.userData.materialMutable=true; pumps.push({ rotor:p.children[0], lamp }); equip.push({ key:`lift-pump-${i+1}`,category:'立式混流排涝泵',object:p }) }
  const crane = new THREE.Group(); g.add(crane); box(crane,17,.32,.62,0,7.25,0,M.yellow);box(crane,17,.32,.62,0,7.25,1.05,M.yellow); box(crane,2.4,.5,1.9,0,6.9,.52,M.steel);const trolley=box(crane,1.45,.35,1.25,0,6.62,.52,M.yellow);box(crane,.7,.22,.75,0,6.39,.52,M.orange); const hoist=box(crane,.16,1.2,.16,0,5.62,.52,M.steel);cyl(crane,.09,.7,0,4.95,.52,M.chrome,Math.PI/2);box(crane,.42,.12,.26,0,4.57,.52,M.steel);for(const x of [-.14,.14])box(crane,.035,.2,.035,x,4.42,.52,M.chrome); equip.push({key:'bridge-crane',category:'黄色双梁桥式起重机与电动葫芦',object:crane})
  const hoistChains=new PartBuilder(); for(const x of [-.14,.14]){for(let i=0;i<9;i++)hoistChains.cyl(.018,.12,x,5.02-i*.12,.52,M.chrome,6,Math.PI/2);hoistChains.cyl(.035,.42,x,4.34,.52,M.chrome,8)} hoistChains.build(crane)
  const bridgeDetail=new PartBuilder(); bridgeDetail.box(17,.18,.18,0,7.48,-.28,M.orange); bridgeDetail.box(17,.18,.18,0,7.48,1.33,M.orange);bridgeDetail.box(.14,.12,1.6,0,6.98,.52,M.steel);for(const x of [-8.3,8.3])for(const z of [-.42,1.62])bridgeDetail.cyl(.12,.2,x,7.05,z,M.steel,12);bridgeDetail.build(crane)
  const craneSupports=new PartBuilder(); for(const x of [-8.7,-4.35,0,4.35,8.7]) for(const z of [-.42,1.62]) craneSupports.box(.22,.42,.22,x,7.02,z,M.steel); craneSupports.box(17,.12,.12,0,7.68,-.42,M.chrome).box(17,.12,.12,0,7.68,1.62,M.chrome); craneSupports.build(crane)
  pb.cyl(.32,15.8,0,4.05,-3.85,M.pipeBlue,16,0,0,Math.PI/2);for(let i=0;i<4;i++){const x=-7.4+i*4.9;pb.cyl(.16,2.05,x,3.72,-2.5,M.pipeBlue,12);pb.cyl(.25,.2,x,3.65,-2.15,M.orange,16,Math.PI/2);pb.box(.12,.48,.12,x,3.65,-2.15,M.yellow);pb.cyl(.22,.32,x,3.78,-1.86,M.steel,16,Math.PI/2);const gauge=new THREE.Group();gauge.position.set(x,4.75,-1.85);g.add(gauge);cyl(gauge,.16,.055,0,0,0,M.white,Math.PI/2);cyl(gauge,.025,.07,0,0,.045,M.orange,Math.PI/2);box(gauge,.025,.12,.025,.04,-.015,.08,M.red);equip.push({key:`discharge-pressure-gauge-${i+1}`,category:'出水压力表',object:gauge})}
  // Pump skids, discharge flanges, check-valve bodies and isolation handwheels.
  const pipeDetail = new PartBuilder()
  for(let i=0;i<4;i++){const x=-7.4+i*4.9; pipeDetail.cyl(.19,.42,x,3.72,-2.76,M.pipeGray,16,0,0,Math.PI/2).cyl(.24,.16,x,3.72,-2.98,M.rubber,16,0,0,Math.PI/2).cyl(.29,.34,x,3.72,-3.22,M.steel,16,0,0,Math.PI/2).cyl(.26,.22,x,3.72,-3.52,M.pipeBlue,16,0,0,Math.PI/2); pipeDetail.box(.08,.42,.08,x,4.28,-3.22,M.yellow); pipeDetail.cyl(.04,.45,x,4.52,-3.22,M.chrome,10)}
  for(let i=0;i<4;i++){const x=-7.4+i*4.9; const elbow=new THREE.Mesh(new THREE.TorusGeometry(.62,.16,10,18,Math.PI/2),M.pipeBlue);elbow.position.set(x,3.72,-2.5);elbow.rotation.set(Math.PI/2,0,Math.PI);g.add(elbow)}
  for(let i=0;i<4;i++){const x=-7.4+i*4.9;
    pipeDetail.box(1.25,.16,1.08,x,0.16,-1.1,M.steel).box(.11,.28,.12,x-.48,.08,-1.48,M.chrome).box(.11,.28,.12,x+.48,.08,-1.48,M.chrome)
    pipeDetail.cyl(.22,.12,x,3.72,-2.5,M.chrome,12,0,0,Math.PI/2).cyl(.22,.12,x,3.72,-1.36,M.chrome,12,0,0,Math.PI/2)
    pipeDetail.cyl(.25,.34,x,3.78,-1.82,M.pipeGray,12,Math.PI/2).cyl(.31,.1,x,4.02,-1.82,M.steel,12,Math.PI/2)
    pipeDetail.cyl(.035,.48,x,4.18,-1.82,M.chrome,10,0,0,Math.PI/2).cyl(.26,.045,x,4.18,-1.82,M.yellow,12,Math.PI/2)
    for(let spoke=0;spoke<4;spoke++){const a=spoke*Math.PI/2;pipeDetail.box(.035,.4,.035,x+Math.cos(a)*.18,4.18+Math.sin(a)*.18,-1.82,M.yellow)}
    pipeDetail.cyl(.28,.14,x,3.73,-2.18,M.steel,12,Math.PI/2).cyl(.16,.12,x,3.75,-2.18,M.pipeBlue,12,Math.PI/2)
  }
  for(const z of [-4.2,4.15]) { pipeDetail.box(20,.12,.12,0,7.15,z,M.steel); pipeDetail.box(20,.08,.08,0,6.98,z,M.yellow) }
  pipeDetail.build(g)
  const fan=new THREE.Group();fan.position.set(7,8.25,-3.6);g.add(fan);cyl(fan,.64,.18,0,0,0,M.steel);cyl(fan,.48,.08,0,.13,0,M.chrome);for(let i=0;i<5;i++){const blade=box(fan,.12,.04,.64,0,.22,0,M.pipeBlue);blade.rotation.y=i*Math.PI*2/5}const fanCover=cyl(fan,.72,.08,0,.3,0,M.roof);fanCover.userData.roof=true;equip.push({key:'roof-axial-exhaust-fan',category:'屋顶轴流排风机',object:fan})
  const stair=new PartBuilder(); for(let i=0;i<9;i++){stair.box(2.6,.12,.34,8.8,1.0+i*.38,2.2-i*.55,M.steel)} for(const z of [ -2.2,2.2]) stair.box(.08,4.1,.08,8.8,1.65,z,M.chrome); stair.box(2.6,.08,.08,8.8,3.75,0,M.chrome); stair.build(g)
  for (let i=0;i<6;i++){const x=-8.2+i*1.25,c=box(g,1.02,2.75,.72,x,1.72,5.15,M.wallPanel);box(g,.72,.78,.025,x,2.35,4.77,M.screen);equip.push({key:`vfd-${i+1}`,category:'变频控制柜',object:c})}
  const cabinetDetail=new PartBuilder()
  for(let i=0;i<6;i++){const x=-8.2+i*1.25;cabinetDetail.box(.76,.07,.06,x,3.08,4.76,M.steel).box(.42,.22,.04,x,2.62,4.72,M.chrome).cyl(.055,.05,x-.28,1.02,4.73,M.green,10,Math.PI/2).cyl(.055,.05,x-.1,1.02,4.73,M.red,10,Math.PI/2);for(let j=0;j<5;j++)cabinetDetail.box(.58,.035,.025,x,1.92+j*.12,4.76,M.steel)}
  cabinetDetail.build(g)
  const detector=cyl(g,.16,.24,9.1,6.4,-5.7,opts.lowGpu ? sceneLamp(P.run, true) : lampMat(P.run));box(g,.35,.45,.3,9.1,6.08,-5.7,M.white);equip.push({key:'gas-detector',category:'H2S/CH4气体探测器',object:detector});detector.userData.materialMutable=true;const tower=sceneSignalTower(g,-9.4,7.4,-5.7,.28,M);pb.build(g);const roof=box(g,21,.18,13,0,8.23,0,M.roof);roof.userData.roof=true
  g.userData.labelAnchor=new THREE.Vector3(0,9.2,0);g.userData.equip=equip;let clock=0
  g.userData.animate=(t=0,dt=.016,state={})=>{clock=t;const run=THREE.MathUtils.clamp(state.runningCount??2,0,4),fc=THREE.MathUtils.clamp(state.faultCount??0,0,4);pumps.forEach((p,i)=>{const fault=i>=4-fc,on=fault&&Math.sin(t*9)>0;if(!fault&&i<run)p.rotor.rotation.y+=dt*3.8;const c=fault?(on?P.fault:P.lampOff):(i<run?P.run:P.idle);p.lamp.material.color.setHex(c);p.lamp.material.emissive.setHex(c)});crane.position.x=THREE.MathUtils.damp(crane.position.x,state.maintenance?1:Math.sin(t*.22)*7,1.1,dt);trolley.position.x=THREE.MathUtils.damp(trolley.position.x,state.maintenance?0:Math.sin(t*.35)*.65,1.2,dt);hoist.position.y=5.62+(state.maintenance?.5:.08+.08*Math.sin(t));const gas=Number(state.gasLevel??0)>Number(state.gasLimit??50),flash=gas&&Math.sin(t*9)>0;detector.material.color.setHex(gas?(flash?P.fault:P.lampOff):P.run);Object.values(tower).forEach((m,i)=>{const c=gas?(flash?P.fault:P.lampOff):(i===0?P.run:P.lampOff);m.material.color.setHex(c);m.material.emissive?.setHex(c)})}
  g.userData.updateState=s=>g.userData.animate(clock,.1,s||{});return g
}
