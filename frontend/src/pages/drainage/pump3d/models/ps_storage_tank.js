import * as THREE from 'three'
import { P } from '../../../wwtp/twin3d/core/palette.js'
import { M as STANDARD_M } from '../../../wwtp/twin3d/core/materials.js'
import { PartBuilder } from '../../../wwtp/twin3d/core/builder.js'
import { sceneMaterials } from '../lowGpu.js'

export const meta={type:'ps_storage_tank',name:'地下调蓄池',size:{w:32,d:20,h:7},refs:['四格调蓄池','门式冲洗系统','生物除臭塔']}
const box=(g,w,h,d,x,y,z,mat)=>{const m=new THREE.Mesh(new THREE.BoxGeometry(w,h,d),mat);m.position.set(x,y,z);g.add(m);return m}
const cyl=(g,r,h,x,y,z,mat,rx=0)=>{const m=new THREE.Mesh(new THREE.CylinderGeometry(r,r,h,20),mat);m.position.set(x,y,z);m.rotation.x=rx;g.add(m);return m}
export function build(opts={}){
 const M=sceneMaterials(STANDARD_M,opts.lowGpu)
 const g=new THREE.Group(),pb=new PartBuilder(),equip=[],gates=[],pumps=[];g.name=meta.type;g.userData.size={...meta.size}
 pb.box(31,.4,19,0,-.35,0,M.concreteDark);pb.box(.5,5.2,19,-15.25,2.4,0,M.concrete);pb.box(.5,5.2,19,15.25,2.4,0,M.concrete);pb.box(31,5.2,.5,0,2.4,-9.25,M.concrete);pb.box(31,5.2,.5,0,2.4,9.25,M.concrete);for(const x of [-7.6,0,7.6])pb.box(.28,5.2,18,x,2.4,0,M.concreteDark);for(const x of [-14,-7.6,0,7.6,14])for(const z of [-8,0,8]){pb.box(.72,.32,.72,x,.02,z,M.concreteDark);pb.box(.5,5.2,.5,x,2.4,z,M.concrete)}for(const z of [-8,0,8])pb.box(29,.32,.42,0,4.95,z,M.concreteDark)
 const shellDetail=new PartBuilder()
 for(const x of [-15.0,15.0]) for(const y of [.22,.38]) shellDetail.box(.08,.035,18.4,x,y,0,M.concreteLight)
 for(const z of [-9,9]) for(const y of [.22,.38]) shellDetail.box(30,.035,.08,0,y,z,M.concreteLight)
 for(const x of [-14,-7.6,0,7.6,14]) for(const z of [-8,0,8]) { shellDetail.box(.68,.08,.68,x,5.04,z,M.concreteLight); shellDetail.box(.56,.06,.56,x,5.1,z,M.concreteDark) }
 shellDetail.build(g)
 // 观察侧采用独立半透明玻璃，屋顶去除后仍可辨认池体边界。
 const glass=new THREE.Mesh(new THREE.BoxGeometry(30,4.8,.08),M.glass.clone());glass.position.set(0,2.35,9.02);glass.material.transparent=true;glass.material.opacity=.24;glass.material.depthWrite=false;glass.userData.shell=true;g.add(glass)
 const water=new THREE.Mesh(new THREE.BoxGeometry(30,1,18),M.waterMixed.clone());water.position.set(0,1.2,0);water.userData.waterSurface=true;water.userData.levelRange={base:.2,height:4.8,scaleDepth:true};g.add(water);const roof=box(g,31,.4,19,0,5.05,0,M.concreteTop);roof.userData.roof=true;roof.userData.shell=true
 for(let i=0;i<12;i++){const x=-13.2+(i%6)*5.25,z=i<6?-5.3:5.3,s=box(g,4.9,.34,8.6,x,5.42,z,M.grass);s.userData.roof=true}
 for(let i=0;i<4;i++){const x=-11.4+i*7.6,frame=new THREE.Group();frame.position.set(x,0,-7.4);g.add(frame);const f=new PartBuilder();f.box(.16,4.2,.16,-1.05,2.1,0,M.steel);f.box(.16,4.2,.16,1.05,2.1,0,M.steel);f.box(2.25,.16,.16,0,4.15,0,M.steel);f.box(2.05,.1,.5,0,4.05,-.25,M.pipeBlue);f.cyl(.13,.75,-.72,3.48,-.2,M.steel,12,Math.PI/2);f.cyl(.13,.75,.72,3.48,-.2,M.steel,12,Math.PI/2);f.box(.1,.9,.1,-.72,3.12,-.2,M.chrome);f.box(.1,.9,.1,.72,3.12,-.2,M.chrome);f.build(frame);const gate=box(frame,1.95,1.35,.16,0,.95,0,M.orange);gates.push(gate);equip.push({key:`flush-gate-${i+1}`,category:'自动门式水力冲洗翻斗槽',object:frame});for(let j=0;j<6;j++){cyl(g,.045,.28,x-.85+j*.34,4.15,-6.9,M.chrome,Math.PI/2);cyl(g,.035,.42,x-.85+j*.34,3.9,-6.9,M.pipeBlue,Math.PI/2)}}
 const flushDetail=new PartBuilder()
 for(let i=0;i<4;i++){const x=-11.4+i*7.6;flushDetail.box(.12,.12,2.0,x,4.16,-7.4,M.chrome).box(.08,.52,.08,x,3.82,-7.15,M.steel).box(.08,.52,.08,x,3.82,-7.65,M.steel);flushDetail.cyl(.08,.18,x,4.42,-7.4,M.orange,10,Math.PI/2)}
 flushDetail.build(g)
 for(let i=0;i<2;i++){const x=-12+i*2.1,p=new THREE.Group();p.position.set(x,0,7.4);g.add(p);const q=new PartBuilder();q.cyl(.42,.85,0,.75,0,M.motorBlue,20);q.cyl(.56,.15,0,.22,0,M.steel);q.cyl(.14,.25,0,1.28,0,M.green);q.build(p);pumps.push(p);equip.push({key:`drain-pump-${i+1}`,category:'放空潜污泵',object:p})}
 const sumpDetail=new PartBuilder(); for(const x of [-12,-9.9]) sumpDetail.box(1.45,.22,1.25,x,.02,7.4,M.concreteDark).box(.7,.08,.7,x,.16,7.4,M.steel); sumpDetail.box(5.2,.08,.12,-10.95,.34,7.4,M.pipeGreen); sumpDetail.build(g)
 const odor=new THREE.Group();g.add(odor);box(odor,3.3,2.3,2.4,18.1,1.35,-5.4,M.frp);for(let i=0;i<5;i++)box(odor,.3,1.55,.3,17+i*.55,.65,-5.4,M.media);box(odor,3.15,.12,2.25,18.1,2.58,-5.4,M.stainless);cyl(odor,1.35,3.2,18.1,4.25,-5.4,M.frp);cyl(odor,1.47,.16,18.1,5.9,-5.4,M.green);cyl(odor,.14,2.8,16.4,4.4,-5.4,M.pipeGreen);cyl(odor,.14,4.8,18.1,6.95,-5.4,M.pipeGreen,Math.PI/2);cyl(odor,.13,5.3,15.9,6.95,-3.9,M.pipeGreen);equip.push({key:'bio-odor',category:'玻璃钢生物除臭洗涤箱及通风立管',object:odor})
 // 地面检修口盖与周边黄色防护栏，作为可辨认的维护入口。
 for(const [x,z] of [[-13,-5.3],[-2.7,-5.3],[7.8,5.3]]){box(g,2.05,.16,1.6,x,5.66,z,M.steel);box(g,1.7,.08,1.25,x,5.78,z,M.concreteTop);for(const dx of [-1.4,1.4]){box(g,.07,.72,.07,x+dx,5.75,z-.9,M.yellow);box(g,.07,.72,.07,x+dx,5.75,z+.9,M.yellow)}for(const dz of [-.9,.9]){box(g,2.8,.07,.07,x,6.08,z+dz,M.yellow);box(g,2.8,.07,.07,x,5.58,z+dz,M.yellow)}}
 // Roof access collars, mushroom vents and a readable internal level staff.
 for(const [x,z] of [[-13,-5.3],[-2.7,-5.3],[7.8,5.3]]) { const collar=box(g,1.82,.22,1.38,x,5.88,z,M.steel);collar.userData.roof=true;const cover=box(g,.82,.08,1.42,x,6.03,z,M.chrome);cover.userData.roof=true;for(const dx of [-.32,.32]){const hinge=box(g,.06,.22,.08,x+dx,6.12,z-.68,M.yellow);hinge.userData.roof=true} }
 const vents=new PartBuilder()
 for(const [x,z] of [[-10,5.9],[0,5.9],[10,5.9]]) { vents.cyl(.16,1.25,x,6.12,z,M.pipeGray,12).cyl(.24,.12,x,6.78,z,M.steel,12).cyl(.22,.08,x,6.84,z,M.chrome,12); vents.box(.65,.08,.28,x,6.91,z,M.steel) }
 vents.build(g).forEach(mesh=>mesh.userData.roof=true)
 const odorMonitor=new PartBuilder(); odorMonitor.box(.72,.55,.28,16.25,6.55,-5.38,M.stainless).box(.42,.18,.04,16.25,6.68,-5.54,M.screen).cyl(.05,.08,16.02,6.72,-5.54,M.red,10,Math.PI/2).cyl(.05,.08,16.2,6.72,-5.54,M.green,10,Math.PI/2); odorMonitor.build(g)
 const levelStaff=new PartBuilder()
 levelStaff.box(.1,4.35,.1,14.45,2.4,8.55,M.steel)
 for(let i=0;i<=17;i++) levelStaff.box(i%2? .22:.38,.035,.08,14.27, .38+i*.24,8.48,i<9?M.green:i<14?M.yellow:M.red)
 levelStaff.build(g)
 const count=120,pos=new Float32Array(count*3),vel=new Float32Array(count);for(let i=0;i<count;i++){pos[i*3]=-12+(i%30)*.82;pos[i*3+1]=3.4;pos[i*3+2]=-6+Math.floor(i/30)*4;vel[i]=.7+(i%9)*.08}const geo=new THREE.BufferGeometry();geo.setAttribute('position',new THREE.BufferAttribute(pos,3));const mat=new THREE.PointsMaterial({color:P.effluentHi,size:.12,transparent:true,opacity:.85,depthWrite:false}),spray=new THREE.Points(geo,mat);spray.visible=false;spray.userData.materialMutable=true;g.add(spray);const overflowBubbles=new THREE.Points(geo.clone(),mat.clone());overflowBubbles.visible=false;overflowBubbles.userData.materialMutable=true;overflowBubbles.position.set(0,1,8.2);g.add(overflowBubbles);pb.build(g);g.userData.labelAnchor=new THREE.Vector3(0,7.8,0);g.userData.equip=equip;let clock=0
 g.userData.animate=(t=0,dt=.016,state={})=>{clock=t;const flushing=!!state.flushing;spray.visible=flushing;mat.opacity=flushing?.7+.22*Math.sin(t*8):0;overflowBubbles.visible=!!state.overflowRisk;overflowBubbles.material.opacity=state.overflowRisk?.72+.2*Math.sin(t*9):0;const a=geo.attributes.position;if(flushing){for(let i=0;i<count;i++){const k=i*3+1;a.array[k]-=vel[i]*dt;if(a.array[k]<.25)a.array[k]=3.4}a.needsUpdate=true;geo.computeBoundingSphere()}gates.forEach((gate,i)=>{gate.rotation.x=THREE.MathUtils.damp(gate.rotation.x,flushing?-.45:0,2,dt);gate.position.y=.95+.08*Math.sin(t*2+i)});pumps.forEach((p,i)=>p.rotation.y=Math.sin(t*.7+i)*.04)};g.userData.updateState=s=>g.userData.animate(clock,.1,s||{});return g
}
