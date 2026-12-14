import * as THREE from 'three'
import { M } from '../../../wwtp/twin3d/core/materials.js'
import { PartBuilder, roundedBoxGeo, textTexture } from '../../../wwtp/twin3d/core/builder.js'
import { signalTower, applyLamps } from '../../../wwtp/twin3d/core/common.js'
import { P, C } from '../../../wwtp/twin3d/core/palette.js'

export const meta = { type:'ozone_bac', name:'臭氧活性炭池', size:{w:26,d:14,h:6}, refs:['臭氧接触池采用微孔曝气；生物活性炭滤池采用上向流与不锈钢集水槽。','臭氧制备系统包括臭氧发生器、高压电源、气体总管与尾气破坏器。'] }
const std=(color,roughness=.55,metalness=.2,extra={})=>new THREE.MeshStandardMaterial({color,roughness,metalness,...extra})
function label(g,text,x,y,z){const map=textTexture(text,{w:512,h:96,bg:C.labelBg,color:C.labelText});const m=new THREE.Mesh(new THREE.PlaneGeometry(3,.56),new THREE.MeshBasicMaterial({map,transparent:true}));m.position.set(x,y,z);g.add(m)}
export function build(opts={}){
 const g=new THREE.Group();g.name=opts.id||meta.type;const pb=new PartBuilder(),equip=[]
 const ss=std(P.stainless,.32,.55), ozone=std(P.lineWater,.4,.3,{emissive:P.lineWater,emissiveIntensity:.18}), carbon=std(P.black,.96,0), carbonGlint=std(P.mediaGlow,.9,0), cyanWater=M.waterClear
 // Concrete process basins with separated ozone contact and BAC stages.
 pb.box(25.6,.35,13.6,0,0,0,M.concreteDark)
 // Ozone preparation half section at -X.
 pb.box(7,.18,12.8,-9,.25,0,M.epoxy)
 for(const z of [-6.1,6.1])pb.box(7,4.3,.25,-9,.35,z,M.concrete)
 pb.box(.25,4.3,12.2,-12.35,.35,0,M.concrete);pb.box(.25,4.3,12.2,-5.65,.35,0,M.concrete)
 for(let i=0;i<2;i++){const z=-2.25+i*4.5;pb.add(new THREE.CylinderGeometry(.68,.68,4.25,24),ss,-9,2.05,z,Math.PI/2,0,0);pb.cyl(.72,.16,-11.15,2.05,z,ss,24,Math.PI/2);pb.cyl(.72,.16,-6.85,2.05,z,ss,24,Math.PI/2);pb.boxC(4.5,.12,1.55,-9,.95,z,M.steel);pb.cyl(.08,1.0,-9,3.0,z,ss,12);equip.push({key:`ozone-generator-${i+1}`,category:'臭氧发生器',object:new THREE.Object3D(),label:`${i+1}号臭氧发生器`})}
 // High voltage supply cabinets.
 for(let i=0;i<3;i++){let z=-4.5+i*2.3;pb.add(roundedBoxGeo(.8,2.2,1.55,.06),M.ivory,-11.55,1.4,z);pb.boxC(.04,1.7,1.2,-11.12,1.45,z,M.graphite);pb.boxC(.02,.26,.55,-11.08,1.9,z,M.screen);pb.cyl(.045,.04,-11.07,1.05,z,M.green,12)}
 // Ozone header and blue-white alternating gas branches; tail gas destruction vessel.
 pb.cyl(.14,6.2,-8,4.35,-.4,ozone,14,0,0,Math.PI/2);for(let z of [-2.25,2.25]){pb.cyl(.07,2.6,-8,3.8,z,ss,10,0,0,Math.PI/2);pb.cyl(.065,.48,-8,3.8,z,ozone,12,0,0,Math.PI/2)}
 pb.cyl(.45,1.7,-6.7,1.4,4.4,ss,20);pb.cyl(.5,.12,-6.7,2.28,4.4,M.steel,20);pb.boxC(1.1,.12,1.2,-6.7,.52,4.4,M.steel);equip.push({key:'off-gas-destroyer',category:'尾气破坏器',object:new THREE.Object3D()})
 // Enclosed ozone contact basin, pale cyan water and fine rising bubble fields.
 const ox=-.4, ow=9.6, oz=0, od=12.5
 for(const x of [ox-ow/2,ox+ow/2])pb.box(.3,3.5,od,x,.35,oz,M.concrete)
 for(const z of [-od/2,od/2])pb.box(ow,3.5,.3,ox,.35,z,M.concrete)
 for(const x of [-2.3,.9,3.6])pb.box(.22,3.0,11.8,x,.45,0,M.concreteLight)
 const surface=new THREE.Mesh(new THREE.PlaneGeometry(9.2,12.1),cyanWater.clone());surface.rotation.x=-Math.PI/2;surface.position.set(ox,3.0,0);g.add(surface)
 const n=380,pos=new Float32Array(n*3),seed=new Float32Array(n);for(let i=0;i<n;i++){pos[i*3]=(Math.random()-.5)*9;pos[i*3+1]=Math.random()*2.4;pos[i*3+2]=(Math.random()-.5)*12;seed[i]=Math.random()}const bg=new THREE.BufferGeometry();bg.setAttribute('position',new THREE.BufferAttribute(pos,3));const cloud=new THREE.Points(bg,new THREE.PointsMaterial({color:P.bubbleGlow,size:.055,transparent:true,opacity:.8,depthWrite:false}));cloud.position.set(ox,.5,0);g.add(cloud)
 for(let x=-4.2;x<=3.4;x+=1.25)pb.boxC(.1,.08,11.4,x,.62,0,ss)
 // Upflow BAC beds on +X side: granular carbon layers, support gravel and stainless troughs.
 for(let k=0;k<2;k++){const x=7.5;const z=-3.1+k*6.2;pb.box(7.6,.3,5.6,x,.35,z,M.concrete);for(const sx of [-1,1])pb.box(.24,3.5,5.6,x+sx*3.68,.5,z,M.concrete);for(const sz of [-1,1])pb.box(7.6,3.5,.24,x,.5,z+sz*2.68,M.concrete);pb.box(7.05,.55,5.0,x,.55,z,M.gravel);pb.box(7.05,1.5,5.0,x,1.1,z,carbon);pb.box(7.05,.18,5.0,x,2.65,z,carbonGlint);pb.boxC(7.2,.16,.32,x,3.1,z-2.45,ss);pb.boxC(7.2,.16,.32,x,3.1,z+2.45,ss);equip.push({key:`bac-cell-${k+1}`,category:'活性炭滤池',object:new THREE.Object3D(),label:`${k+1}号BAC滤池`})}
 // Roof canopy over the ozone room, tagged for roof visibility control.
 pb.build(g);const roof=new THREE.Mesh(new THREE.BoxGeometry(7.25,.22,12.9),M.roof.clone());roof.position.set(-9,4.78,0);roof.userData.roof=true;g.add(roof)
 const shell=new THREE.Mesh(new THREE.BoxGeometry(25.5,.12,13.5),new THREE.MeshStandardMaterial({color:P.concreteLight,transparent:true,opacity:.12,depthWrite:false,side:THREE.DoubleSide}));shell.position.y=4.05;shell.userData.shell=true;g.add(shell)
 const lamps=signalTower(g,-12.3,4.6,5.9,.25);applyLamps(lamps,opts.status||'run');label(g,'臭氧制备间',-9,5.3,-6.35);label(g,'臭氧接触池 / BAC',4.2,4.35,-6.7)
 g.userData.size=meta.size;g.userData.labelAnchor=new THREE.Vector3(0,5.7,0);g.userData.equip=equip
 let status=opts.status||'run';const updateState=s=>{if(s?.status){status=s.status;applyLamps(lamps,status)}};g.userData.updateState=updateState;g.userData.animate=(t,dt,s)=>{if(s)updateState(s);if(status==='run'){const a=bg.attributes.position;for(let i=0;i<n;i++){let y=a.getY(i)+dt*(.55+seed[i]*.5);if(y>2.8)y=0;a.setY(i,y)}a.needsUpdate=true;surface.material.opacity=.7+.05*Math.sin(t*1.4)}}
 return g
}
