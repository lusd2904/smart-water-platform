import * as THREE from 'three'
import { P, C } from '../../../wwtp/twin3d/core/palette.js'
import { M as STANDARD_M, lampMat } from '../../../wwtp/twin3d/core/materials.js'
import { PartBuilder } from '../../../wwtp/twin3d/core/builder.js'
import { sceneMaterials, sceneLamp } from '../lowGpu.js'

export const meta={type:'ps_prefab',name:'一体化预制泵站',size:{w:10,d:10,h:9},refs:['GRP预制筒体','双潜污泵','粉碎型格栅']}
const box=(g,w,h,d,x,y,z,mat)=>{const m=new THREE.Mesh(new THREE.BoxGeometry(w,h,d),mat);m.position.set(x,y,z);g.add(m);return m}
const cyl=(g,r,h,x,y,z,mat,rx=0)=>{const m=new THREE.Mesh(new THREE.CylinderGeometry(r,r,h,24),mat);m.position.set(x,y,z);m.rotation.x=rx;g.add(m);return m}
export function build(opts={}){
 const M=sceneMaterials(STANDARD_M,opts.lowGpu)
 const g=new THREE.Group(),pb=new PartBuilder(),equip=[],rotors=[];g.name=meta.type;g.userData.size={...meta.size}
 const shell=new THREE.Mesh(new THREE.CylinderGeometry(3.05,3.05,7.15,24,1,true,Math.PI*.08,Math.PI*1.84),M.frp.clone());shell.position.y=3.65;shell.material.transparent=true;shell.material.opacity=.26;shell.material.depthWrite=false;shell.userData.shell=true;g.add(shell);for(const y of [.3,.55,1.1,2.3,3.5,4.7,5.9,6.85,7.1]){const r=new THREE.Mesh(new THREE.TorusGeometry(3.06,.055,8,48),M.frp);r.rotation.x=Math.PI/2;r.position.y=y;g.add(r)}cyl(g,2.85,.28,0,.25,0,M.concreteDark);cyl(g,2.8,.18,0,.42,0,M.concreteLight);for(const y of [.32,.52,7.15])cyl(g,3.16,.12,0,y,0,M.steel)
 // GRP axial stiffeners and stainless cover hardware reinforce the manufactured shell.
 const shellRibs=new PartBuilder()
 for(let i=0;i<18;i++){const a=Math.PI*.12+i*Math.PI*1.76/17,x=Math.sin(a)*3.04,z=Math.cos(a)*3.04;shellRibs.box(.1,6.7,.16,x,3.65,z,M.frp)}
 shellRibs.build(g)
 const base=new PartBuilder();base.cyl(1.35,.42,0,.68,0,M.steel,24);base.cyl(.82,.62,0,1.1,0,M.steel,24);base.box(2.5,.15,.32,0,.55,0,M.concreteDark);base.build(g)
 // 进水口内侧的不锈钢提篮格栅与防缠绕导流板。
 const basket=new PartBuilder();basket.box(1.12,.1,1.25,-2.25,1.25,0,M.steel);for(const x of [-2.78,-2.5,-2.22,-1.94,-1.66])basket.box(.045,1.2,1.18,x,1.9,0,M.chrome);for(const z of [-.58,.58])basket.box(1.12,1.2,.045,-2.22,1.9,z,M.steel);const basketMesh=basket.build(g)[0];equip.push({key:'stainless-screen-basket',category:'不锈钢提篮格栅',object:basketMesh})
 cyl(g,.72,.38,-2.15,2.2,0,M.pipeGray,Math.PI/2);cyl(g,.54,.6,-1.65,2.2,0,M.steel,Math.PI/2);for(let i=0;i<11;i++){const y=.8+i*.48;box(g,.055,.045,.055,-2.45,y,-.52,M.chrome);box(g,.055,.045,.055,-1.95,y,-.52,M.chrome)}for(const y of [.9,1.8,2.7,3.6,4.5,5.4])box(g,.58,.055,.07,-2.2,y,-.52,M.metal);
 equip.push({key:'grinder-screen',category:'粉碎型格栅',object:basketMesh})
 for(let i=0;i<2;i++){const x=i?1.2:-1.2,pump=new THREE.Group();pump.position.set(x,0,.9);g.add(pump);const p=new PartBuilder();p.cyl(.5,.92,0,.9,0,M.motorBlue,24);p.cyl(.62,.15,0,.34,0,M.steel);p.cyl(.18,.24,0,1.48,0,M.green);p.cyl(.11,.65,0,1.88,0,M.pipeBlue);p.box(.92,.12,.72,0,.15,0,M.steel);p.box(.22,.3,.22,0,.38,.34,M.chrome);p.build(pump);for(const dz of [-.38,.38])cyl(g,.04,5.6,x+.45,3.1,.9+dz,M.chrome);const rotor=cyl(pump,.12,.08,0,.9,0,M.chrome);rotors.push(rotor);cyl(g,.14,3.2,x,4,.2,M.pipeBlue);cyl(g,.24,.24,x,5.15,.2,M.motorBlue);const guideTop=box(g,.1,.1,.1,x+.45,5.95,.9,M.steel);guideTop.userData.guideRail=true;equip.push({key:`submersible-pump-${i+1}`,category:'自动耦合潜污泵',object:pump})}
 const float=new THREE.Group();g.add(float);cyl(float,.22,.35,2.2,1,.5,M.yellow);cyl(g,.035,3.8,2.2,3.2,.5,M.chrome);equip.push({key:'level-float',category:'液位浮球开关',object:float})
 pb.box(6.5,.22,6.5,0,7.35,0,M.grating);pb.box(2.1,.12,2.1,0,7.53,0,M.steel);for(const x of [-3,3]){pb.box(.08,1.15,.08,x,7.9,0,M.yellow);pb.box(.08,1.15,.08,x,7.9,2.8,M.yellow)}for(const z of [-3,3]){pb.box(6,.08,.08,0,8.42,z,M.yellow);pb.box(6,.08,.08,0,7.92,z,M.yellow)}for(let i=0;i<11;i++){const y=.55+i*.62;pb.box(.7,.055,.08,-3.35,y,-.45,M.metal);pb.box(.7,.055,.08,-2.8,y,-.45,M.metal)}const hatch=box(g,2.15,.16,2.15,0,7.53,0,M.roof);hatch.userData.roof=true;pb.build(g)
 // Split non-slip access covers, hinge barrels, gas struts and a caged ladder.
 const access=new PartBuilder()
 access.box(1.0,.1,2.05,-.55,7.66,0,M.stainless).box(1.0,.1,2.05,.55,7.66,0,M.stainless)
 for(const x of [-1.0,0,1.0]) access.cyl(.045,.32,x,7.72,-1.08,M.chrome,10,Math.PI/2)
 for(const x of [-.85,.85]) access.cyl(.035,1.15,x,8.15,-.82,M.chrome,8,0,0,-.28)
 for(const x of [2.35,2.82]) access.cyl(.045,6.75,x,4.1,-.65,M.chrome,8)
 for(let i=0;i<12;i++) access.box(.52,.045,.045,2.585,.82+i*.55,-.65,M.chrome)
 for(const y of [2.1,3.3,4.5,5.7]) access.box(.65,.035,.035,2.585,y,-.65,M.yellow)
 access.build(g)
 const hatchDetail=new PartBuilder(); hatchDetail.box(1.85,.05,1.85,0,7.86,0,M.grating).box(.08,.08,1.92,-.96,7.89,0,M.yellow).box(.08,.08,1.92,.96,7.89,0,M.yellow); hatchDetail.cyl(.045,1.45,-.82,8.3,-.78,M.chrome,8,0,0,-.28).cyl(.045,1.45,.82,8.3,-.78,M.chrome,8,0,0,.28); hatchDetail.build(g)
 const cabinet=new THREE.Group();cabinet.position.set(4,0,0);g.add(cabinet);box(cabinet,1.25,2.1,.72,0,1.12,0,M.stainless);box(cabinet,1.4,.12,.9,0,2.25,0,M.steel);for(const x of [-.42,-.3,-.18,.18,.3,.42])box(cabinet,.025,.38,.025,x,1.38,-.38,M.chrome);const canvas=document.createElement('canvas');canvas.width=512;canvas.height=256;const ctx=canvas.getContext('2d'),tex=new THREE.CanvasTexture(canvas);tex.colorSpace=THREE.SRGBColorSpace;const screen=box(cabinet,.82,.52,.035,0,1.65,-.38,new THREE.MeshBasicMaterial({map:tex}));box(cabinet,.96,.07,.04,0,2.22,0,M.steel);const lamp=cyl(cabinet,.075,.08,-.35,.76,-.4,opts.lowGpu ? sceneLamp(P.run, true) : lampMat(P.run),Math.PI/2);lamp.userData.materialMutable=true;equip.push({key:'outdoor-control-cabinet',category:'防雨控制柜',object:cabinet})
 const cabinetDetail=new PartBuilder()
 cabinetDetail.box(1.7,.12,1.16,4,2.52,.06,M.stainless).box(.12,.18,1.12,3.28,2.38,.06,M.steel).box(.12,.18,1.12,4.72,2.38,.06,M.steel)
 for(let i=0;i<7;i++)cabinetDetail.box(.78,.035,.025,4,1.06+i*.1,-.39,M.chrome)
 cabinetDetail.cyl(.065,.06,4.28,.78,-.42,M.red,10,Math.PI/2).cyl(.065,.06,4.48,.78,-.42,M.green,10,Math.PI/2)
 cabinetDetail.build(g)
 const alarmPole=new PartBuilder(); alarmPole.cyl(.07,2.6,5.05,1.3,.25,M.steel,12).cyl(.16,.18,5.05,2.62,.25,M.red,16); alarmPole.build(g); const alarmLamp=cyl(g,.13,.16,5.05,2.7,.25,opts.lowGpu ? sceneLamp(P.fault,true) : lampMat(P.fault),Math.PI/2); alarmLamp.userData.materialMutable=true; equip.push({key:'emergency-alarm-pole',category:'户外应急报警灯柱',object:alarmLamp})
 const top=box(g,3.1,.16,3.1,0,8.62,0,M.frp);top.userData.roof=true;g.userData.labelAnchor=new THREE.Vector3(0,9.5,0);g.userData.equip=equip;let level=.3,clock=0
 let screenLevel = -1, screenRunning = null
 const draw=(ratio,running)=>{const percent=Math.round(ratio*100);if(percent===screenLevel&&running===screenRunning)return;screenLevel=percent;screenRunning=running;ctx.fillStyle=C.labelBg;ctx.fillRect(0,0,512,256);ctx.fillStyle=C.labelText;ctx.font='bold 30px sans-serif';ctx.fillText('一体化泵站',24,48);ctx.font='24px sans-serif';ctx.fillText(`液位 ${percent}%`,24,100);ctx.fillStyle=C.darkGray;ctx.fillRect(24,130,464,36);ctx.fillStyle=running?C.run:C.idle;ctx.fillRect(24,130,464*ratio,36);ctx.fillStyle=C.labelText;ctx.fillText(running?'运行中':'待机',24,216);tex.needsUpdate=true}
 g.userData.animate=(t=0,dt=.016,state={})=>{clock=t;level=THREE.MathUtils.damp(level,THREE.MathUtils.clamp(state.levelRatio??level,.05,.95),2,dt);const n=THREE.MathUtils.clamp(state.runningCount??1,0,2);rotors.forEach((r,i)=>{if(i<n)r.rotation.y+=dt*4});float.position.y=level*5.7;const fault=Number(state.faultCount??0)>0,flash=fault&&Math.sin(t*9)>0,c=fault?(flash?P.fault:P.lampOff):(n?P.run:P.idle);lamp.material.color.setHex(c);lamp.material.emissive.setHex(c);draw(level,n>0)};g.userData.updateState=s=>g.userData.animate(clock,.1,s||{});draw(level,false);return g
}
