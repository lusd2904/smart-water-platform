import * as THREE from 'three'
import { P } from '../../../wwtp/twin3d/core/palette.js'
import { M as STANDARD_M, lampMat } from '../../../wwtp/twin3d/core/materials.js'
import { PartBuilder } from '../../../wwtp/twin3d/core/builder.js'
import { sceneMaterials, sceneLamp, sceneSignalTower } from '../lowGpu.js'

export const meta = { type: 'ps_wetwell', name: '进水格栅湿井', size: { w: 20, d: 14, h: 8 }, refs: ['进水闸门井', '机械格栅', '深集水前池'] }
const box = (g, w, h, d, x, y, z, mat) => { const m = new THREE.Mesh(new THREE.BoxGeometry(w, h, d), mat); m.position.set(x, y, z); g.add(m); return m }
const cyl = (g, r, h, x, y, z, mat, rx = 0, rz = 0) => { const m = new THREE.Mesh(new THREE.CylinderGeometry(r, r, h, 20), mat); m.position.set(x, y, z); m.rotation.set(rx, 0, rz); g.add(m); return m }
export function build(opts = {}) {
  const M = sceneMaterials(STANDARD_M, opts.lowGpu)
  const g = new THREE.Group(), pb = new PartBuilder(), equip = [], moving = []
  g.name = meta.type; g.userData.size = { ...meta.size }
  // 地下混凝土池体，前侧开口用于观察水位与格栅。
  pb.box(18, .45, 12, 0, -.45, 0, M.concreteDark)
  pb.box(.5, 6.3, 12, -8.75, 2.7, 0, M.concrete); pb.box(.5, 6.3, 12, 8.75, 2.7, 0, M.concrete)
  pb.box(18, 6.3, .5, 0, 2.7, -5.75, M.concrete); pb.box(18, .4, 12, 0, 6.1, 0, M.concreteLight)
  pb.box(.35, 6.3, 6, 0, 2.7, 2.8, M.concreteDark); pb.box(6, 6.3, .3, 5.8, 2.7, -1.6, M.concrete)
  // Cast-in-place coping, chamfer bands and waterstop returns.
  const concreteDetail = new PartBuilder()
  concreteDetail.box(18.2,.18,.22,0,6.18,5.88,M.concreteLight).box(18.2,.18,.22,0,6.18,-5.88,M.concreteLight)
  for (const x of [-8.82,8.82]) concreteDetail.box(.22,.18,11.8,x,6.18,0,M.concreteLight)
  for (const y of [.18,.28]) { concreteDetail.box(17.8,.035,.08,0,y,5.55,M.concreteLight); concreteDetail.box(.08,.035,11.5,-8.48,y,0,M.concreteLight); concreteDetail.box(.08,.035,11.5,8.48,y,0,M.concreteLight) }
  concreteDetail.build(g)
  // 防水涂层的分段压边与墙脚止水带。
  for(const y of [.35,1.15,2.35,3.55,4.75,5.8]){pb.box(17.4,.035,.035,0,y,-5.48,M.concreteLight);pb.box(.035,.035,11.3,-8.48,y,0,M.concreteLight);pb.box(.035,.035,11.3,8.48,y,0,M.concreteLight)}
  // 进水干管与法兰、调节闸门。
  box(g,2.05,2.05,2.45,-9.25,3.7,-2.9,M.concreteDark);box(g,1.8,1.8,2.4,-8.9,3.7,-2.9,M.concreteLight);cyl(g, .82, 3.4, -9.3, 3.7, -2.9, M.pipeGray, 0, Math.PI / 2); cyl(g, .94, .18, -8.9, 3.7, -2.9, M.chrome, 0, Math.PI / 2)
  const gate = new THREE.Group(); gate.position.set(-7.7, 2.8, -2.9); g.add(gate)
  box(gate, .16, 2.4, 1.8, 0, 0, 0, M.steel); cyl(gate, .12, .8, 0, 1.55, 0, M.motorBlue); cyl(gate, .04, 1.1, 0, .95, 0, M.chrome)
  const gateDetail = new PartBuilder(); gateDetail.box(2.35,.14,2.35,-7.7,.08,-2.9,M.concreteLight).box(.12,3.9,.12,-8.62,1.95,-2.9,M.steel).box(.12,3.9,.12,-6.78,1.95,-2.9,M.steel); gateDetail.cyl(.055,2.7,-7.7,4.05,-2.9,M.chrome,12).cyl(.28,.08,-7.7,5.42,-2.9,M.yellow,16,Math.PI/2); for(let spoke=0;spoke<6;spoke++){const a=spoke*Math.PI/3;gateDetail.box(.035,.5,-.035,-7.7+Math.cos(a)*.2,5.42+Math.sin(a)*.2,-2.9,M.yellow)} gateDetail.build(g)
  equip.push({ key: 'inlet-gate', category: '电动调节闸门', object: gate })
  // 双回转格栅、栅条、耙齿及螺旋压榨机。
  const rakeGroups = []
  for (let lane = 0; lane < 2; lane++) {
    const z = -1.2 + lane * 2.2, frame = new THREE.Group(); frame.position.set(-2.6, 0, z); g.add(frame); rakeGroups.push(frame)
    const f = new PartBuilder(); f.box(.12, 4.2, .16, -.85, .3, 0, M.steel); f.box(.12, 4.2, .16, .85, .3, 0, M.steel)
    for (let i = 0; i < 18; i++) f.box(.055, 3.7, .035, -.65 + i * .076, .25, .05, M.chrome)
    f.box(1.9, .12, .16, 0, 2.4, 0, M.steel); f.build(frame)
    const rakeGroup = new THREE.Group(); frame.add(rakeGroup); const rakeBuilder = new PartBuilder(); rakeBuilder.box(1.7, .1, .1, 0, -1.3, .1, M.orange); for (let i = 0; i < 14; i++) rakeBuilder.box(.035, .42, .035, -.78 + i * .12, -1.5, .13, M.chrome); rakeBuilder.build(rakeGroup); rakeGroups[lane].userData.rake = rakeGroup
    // 传动链轮与导轨让回转耙链的结构清晰可见。
    const drive = new PartBuilder(); drive.cyl(.2,.12,-.85,2.4,0,M.chrome,20,Math.PI/2); drive.cyl(.2,.12,.85,2.4,0,M.chrome,20,Math.PI/2); drive.build(frame)
    for (const side of [-1,1]) { const chain = cyl(frame,.035,3.7,side*.85,.45,.08,M.orange,0,0,Math.PI/2); chain.userData.screenChain = true }
    equip.push({ key: `screen-${lane + 1}`, category: '回转式机械格栅', object: frame })
  }
  cyl(g, .34, 2.9, -.35, 2.5, 3.65, M.pipeGray, Math.PI / 2); cyl(g, .48, .65, -1.9, 3.25, 3.65, M.motorGreen, 0, Math.PI / 2)
  for (let i = 0; i < 9; i++) { const ring = cyl(g, .35, .035, -.55 + i * .28, 2.5, 3.65, M.chrome, Math.PI / 2); moving.push(ring) }
  equip.push({ key: 'screw-press', category: '螺旋压榨机', object: moving[0] })
  // 出渣溜槽与压榨机防护罩。
  const chute = new PartBuilder(); chute.box(.12,.1,1.4,-2.15,3.4,3.65,M.steel); chute.box(.12,.45,.12,-2.8,3.18,3.65,M.steel); chute.box(.12,.45,.12,-1.5,3.18,3.65,M.steel); chute.build(g)
  // Screen drive housings and the wash-press collection hopper.
  const screenDetail = new PartBuilder()
  for (let lane=0;lane<2;lane++) { const z=-1.2+lane*2.2; screenDetail.box(.48,.55,.46,-3.48,4.65,z,M.motorBlue).box(.58,.12,.54,-3.48,4.98,z,M.steel); screenDetail.cyl(.16,.24,-3.48,5.08,z,M.chrome,12,Math.PI/2); screenDetail.box(.55,.09,.5,-3.3,4.27,z,M.yellow) }
  screenDetail.box(.72,.32,.78,-.42,3.52,3.65,M.steel).box(.6,.18,.66,-.42,3.78,3.65,M.chrome)
  screenDetail.box(.92,.12,.82,-2.9,2.92,3.65,M.steel).box(.72,.42,.06,-2.9,3.18,3.2,M.yellow).box(.72,.42,.06,-2.9,3.18,4.1,M.yellow)
  screenDetail.build(g)
  // Fixed access ladder, fall-arrest hoops and double safety rails at the open channel.
  const access = new PartBuilder()
  access.box(5.9,.12,3.1,5.55,4.18,-1.15,M.grating).box(5.9,.12,.08,5.55,4.3,-2.68,M.yellow)
  for (const x of [8.05,8.62]) { access.cyl(.045,4.9,x,3.12,-5.32,M.chrome,8); access.cyl(.075,.16,x,5.55,-5.32,M.steel,8) }
  for(let i=0;i<13;i++) access.box(.64,.045,.045,8.335,.85+i*.36,-5.32,M.chrome)
  for(let i=0;i<5;i++) access.box(.72,.035,.035,8.335,2.72+i*.48,-5.32,M.yellow)
  for(const z of [-4.9,4.9]) { access.box(5.4,.07,.07,5.55,4.65,z,M.yellow).box(5.4,.07,.07,5.55,5.62,z,M.yellow).box(5.4,.12,.09,5.55,4.34,z,M.yellow); for(let i=0;i<9;i++) access.box(.06,1.0,.06,3.05+i*.62,5.13,z,M.yellow) }
  access.build(g)
  const flowDetail = new PartBuilder(); for(const x of [3.4,4.55,5.7,6.85]) flowDetail.box(.22,1.1,.62,x,.1,-.65,M.concreteDark); for(const x of [6.25,6.82]) flowDetail.cyl(.045,3.7,x,2.05,3.72,M.chrome,8); for(let i=0;i<10;i++) flowDetail.box(.64,.045,.045,6.535,.55+i*.32,3.72,M.chrome); flowDetail.build(g)
  const instrument = new PartBuilder()
  instrument.box(.08,1.55,.08,7.55,5.08,1.4,M.steel).box(.82,.1,.1,7.55,5.82,1.4,M.chrome).box(.48,.16,.4,7.55,5.68,1.4,M.white)
  instrument.cyl(.07,.14,7.55,5.51,1.4,M.chrome,12).box(.1,1.1,.1,7.1,5.24,1.4,M.steel)
  instrument.build(g)
  // 深集水前池及动态浊水面。
  const water = new THREE.Mesh(new THREE.BoxGeometry(5.7, 1, 5.8), M.waterMixed.clone()); water.position.set(5.75, 1.45, 1.55); water.userData.waterSurface = true; water.userData.levelRange = { base: .2, height: 4.5, scaleDepth: true }; g.add(water); water.userData.baseY = 0.2
  box(g, 5.4, .08, .08, 5.7, .25, -1.4, M.green); box(g, 5.4, .08, .08, 5.7, 3.7, -1.4, M.yellow); box(g, 5.4, .08, .08, 5.7, 5.2, -1.4, M.red);for(const [y,mat,text] of [[.55,M.green,'低液位'],[3.95,M.yellow,'高液位'],[5.42,M.red,'超高']]){const tag=box(g,.9,.42,.12,8.58,y,-1.32,mat);tag.userData.levelMark=text;const canvas=document.createElement('canvas');canvas.width=128;canvas.height=64;const ctx=canvas.getContext('2d');ctx.fillStyle='#f8fafc';ctx.font='bold 30px sans-serif';ctx.textAlign='center';ctx.textBaseline='middle';ctx.fillText(text,64,32);const texture=new THREE.CanvasTexture(canvas);texture.colorSpace=THREE.SRGBColorSpace;const sign=new THREE.Mesh(new THREE.PlaneGeometry(.78,.3),new THREE.MeshBasicMaterial({map:texture,transparent:true,depthWrite:false}));sign.position.set(8.58,y,-1.392);g.add(sign)}
  for (const x of [3.2, 4.1, 5, 5.9, 6.8, 7.7]) box(g, .035, .18, .035, x, .25, -1.34, M.white)
  const radar = new THREE.Group(); radar.position.set(7.55,5.7,1.4); g.add(radar); cyl(radar,.16,.12,0,0,0,M.white); cyl(radar,.055,.35,0,-.23,0,M.chrome); equip.push({key:'level-radar',category:'非接触液位雷达',object:radar})
  const ruler = new PartBuilder(); ruler.box(.12,4.8,.1,8.2,2.65,-1.32,M.steel); for(let i=0;i<=16;i++) ruler.box(.34,.035,.12,8.35, .35+i*.28,-1.32,i<9?M.green:i<13?M.yellow:M.red); ruler.build(g)
  // 可透视前立面壳体，mesh 独立标记，观察者可隐藏。
  const shell = new THREE.Mesh(new THREE.BoxGeometry(18, 6.2, .35), M.concrete.clone()); shell.position.set(0, 2.7, 6.05); shell.material.transparent = true; shell.material.opacity = .23; shell.material.depthWrite = false; shell.userData.shell = true; g.add(shell)
  pb.build(g)
  const alarm = cyl(g, .12, .14, 7.9, 6.45, -4.9, opts.lowGpu ? sceneLamp(P.run, true) : lampMat(P.run)); alarm.userData.lampColor = P.run
  const lamps = sceneSignalTower(g, 8.2, 6.3, -4.9, .22, M)
  g.userData.labelAnchor = new THREE.Vector3(0, 8.3, 0); g.userData.equip = equip
  let gateTarget = 0, clock = 0
  let smoothedLevel=.28
  g.userData.animate = (t = 0, dt = .016, state = {}) => { clock = t; gateTarget = THREE.MathUtils.clamp(state.gateOpen ?? gateTarget, 0, 1); gate.position.y = 2.8 + (1 - gateTarget) * 1.45; rakeGroups.forEach((r, i) => { const phase = state.animating ? Math.sin(t * 2.4 + i) : 0; r.userData.rake.position.y = phase * .65; r.children.filter(o=>o.userData.screenChain).forEach(o=>{o.rotation.z=phase*.08}) }); const level = THREE.MathUtils.clamp(state.levelRatio ?? .1, .1, .95);smoothedLevel=THREE.MathUtils.damp(smoothedLevel,level,1.8,dt);const depth=Math.max(.2,smoothedLevel*4.5);water.scale.y=depth;water.position.y=.2+depth/2;const overflow=state.overflowRisk ?? level>.82; const flash = overflow && state.animating && Math.sin(t * 8) > 0; alarm.material.color.setHex(flash ? P.fault : overflow ? P.lampOff : P.run); alarm.material.emissive.setHex(flash ? P.fault : overflow ? P.lampOff : P.run); for (const m of Object.values(lamps)) { m.material.color.setHex(flash ? P.fault : P.lampOff); m.material.emissive?.setHex(flash ? P.fault : P.run) } }
  g.userData.updateState = state => g.userData.animate(clock, .1, state || {})
  return g
}
