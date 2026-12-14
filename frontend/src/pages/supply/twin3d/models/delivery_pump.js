import * as THREE from 'three'
import { M } from '../../../wwtp/twin3d/core/materials.js'
import { PartBuilder, roundedBoxGeo, textTexture } from '../../../wwtp/twin3d/core/builder.js'
import { signalTower, applyLamps } from '../../../wwtp/twin3d/core/common.js'
import { P, C } from '../../../wwtp/twin3d/core/palette.js'

export const meta={type:'delivery_pump',name:'送水泵房',size:{w:24,d:14,h:8},refs:['清水送水泵房采用卧式双吸离心泵、变频电机、出口止回阀与电动蝶阀。','出厂总管设置电磁流量计、压力、浊度与余氯在线仪表。']}
const pipe=(pb,a,b,r,material)=>{const va=new THREE.Vector3(...a),vb=new THREE.Vector3(...b),d=vb.clone().sub(va),center=va.clone().add(vb).multiplyScalar(.5),geo=new THREE.CylinderGeometry(r,r,d.length(),16);geo.applyQuaternion(new THREE.Quaternion().setFromUnitVectors(new THREE.Vector3(0,1,0),d.normalize()));pb.add(geo,material,center.x,center.y,center.z)}
function sign(g,text,x,y,z,w=4){const tx=textTexture(text,{w:1024,h:192,bg:C.labelBg,color:C.labelText,font:'bold 72px sans-serif'});const m=new THREE.Mesh(new THREE.PlaneGeometry(w,.72),new THREE.MeshBasicMaterial({map:tx,transparent:true}));m.position.set(x,y,z);g.add(m)}
export function build(opts={}){
 const g=new THREE.Group();g.name=opts.id||meta.type;const pb=new PartBuilder(),equip=[],pumpRots=[],lampsByPump=[]
 const steel=M.steel,ss=M.stainless,blue=M.pipeBlue
 // Reinforced industrial hall and slab.
 pb.box(23.5,.4,13.5,0,0,0,M.concreteDark);pb.box(23.5,.25,.25,0,7.2,-6.5,M.steel);pb.box(23.5,.25,.25,0,7.2,6.5,M.steel)
 for(const x of [-11.5,-7.5,-3.5,.5,4.5,8.5,11.5])for(const z of [-6.4,6.4]){pb.boxC(.32,7.2,.32,x,3.8,z,M.frame);pb.boxC(.52,.16,.52,x,7.45,z,M.steel)}
 // Pump bays, suction and discharge manifolds, valves and motors.
 const xs=[-8.2,-3,3,8.2];for(let i=0;i<4;i++){const x=xs[i],z=0
   pb.box(3.6,.22,4.2,x,.35,z,M.grating);pb.cyl(.85,1.5,x,1.55,z,M.blue,28);pb.cyl(1.05,.32,x,1.55,z,ss,28);pb.cyl(.35,.38,x,2.45,z,ss,20)
   // Volute outlet bend and suction bell.
   pb.cyl(.44,1.35,x,2.8,z,blue,20);pb.cyl(.6,.42,x,3.55,z,ss,24);pb.cyl(.4,.9,x,1.25,z-1.35,blue,20,Math.PI/2)
   pb.boxC(1.15,.24,1.2,x-.1,1.95,z,M.steel);pb.cyl(.48,2.15,x+1.55,1.55,z,M.motorBlue,24,0,0,Math.PI/2);for(let fin=0;fin<6;fin++){const a=fin*Math.PI/3;pb.boxC(.04,1.5,.04,x+1.55,1.55+Math.cos(a)*.42,z+Math.sin(a)*.42,M.blue)}
   pb.cyl(.19,.3,x+.86,1.55,z,ss,16,0,0,Math.PI/2);pb.boxC(.32,.46,.8,x+.9,1.55,z,M.darkGray)
   // Flexible connector and non-return/electric butterfly valves on discharge.
   pipe(pb,[x,3.4,z],[x,4.8,z],.28,blue);pb.cyl(.38,.22,x,4.15,z,M.rubber,18);pb.cyl(.43,.5,x,4.85,z,ss,20);pb.cyl(.26,.72,x,5.35,z,M.navy,20);pb.boxC(.22,.55,.22,x,5.86,z,M.motorBlue)
   pipe(pb,[x,4.85,z],[x,6.2,z],.24,blue);
   const rotor=new THREE.Group();rotor.position.set(x+1.55,1.55,z);const imp=new THREE.Mesh(new THREE.TorusGeometry(.29,.055,8,20),M.chrome);rotor.add(imp);for(let j=0;j<5;j++){const blade=new THREE.Mesh(new THREE.BoxGeometry(.48,.055,.1),M.stainless);blade.position.x=.08;blade.rotation.x=j*Math.PI/5;rotor.add(blade)}g.add(rotor);pumpRots.push(rotor)
   const indicator=new THREE.Mesh(new THREE.SphereGeometry(.10,12,8),new THREE.MeshStandardMaterial({color:P.run,emissive:P.run}));indicator.position.set(x,6.1,z);g.add(indicator);lampsByPump.push(indicator)
   const proxy=new THREE.Mesh(new THREE.BoxGeometry(3.8,3.4,4.5),new THREE.MeshBasicMaterial({visible:false}));proxy.name=`${i+1}号送水泵`;proxy.position.set(x,2.2,z);g.add(proxy);equip.push({key:`delivery-pump-${i+1}`,category:'送水泵',object:proxy,label:`${i+1}号双吸离心泵`})
 }
 // Main discharge header heads +X to plant outlet; electromagnetic meter and pressure instruments.
 pipe(pb,[-10.5,6.2,0],[11.3,6.2,0],.38,blue);pb.cyl(.48,.45,9.4,6.2,0,ss,24,0,0,Math.PI/2);pb.cyl(.19,.72,9.4,6.68,0,M.darkGray,14);pb.boxC(.56,.28,.45,9.4,7.1,0,M.ivory);pb.boxC(.36,.12,.02,9.4,7.1,.24,M.screen);pipe(pb,[11.3,6.2,0],[13,6.2,0],.38,blue)
 for(let x of [-8.2,-3,3,8.2]){pipe(pb,[x,6.2,0],[x,5.95,0],.22,blue);pb.cyl(.3,.24,x,5.95,0,ss,16)}
 // Overhead travelling bridge crane, runway beams and hoist.
 pb.box(22.4,.24,.35,0,6.7,-5.8,M.frame);pb.box(22.4,.24,.35,0,6.7,5.8,M.frame);pb.box(.4,.5,11.4,0,7.05,0,M.yellow);pb.box(.75,.38,1.3,0,6.65,0,M.steel);pb.cyl(.1,1.4,0,5.8,0,M.black,12);pb.boxC(.56,.38,.5,0,5.1,0,M.yellow)
 // Variable frequency cabinets against rear wall with grilles and status screens.
 for(let i=0;i<6;i++){const x=-9.5+i*1.65;pb.add(roundedBoxGeo(1.3,3.2,.65,.06),M.ivory,x,1.8,-5.55);pb.boxC(.035,2.7,.5,x+.68,1.85,-5.55,M.graphite);pb.boxC(.018,.34,.42,x+.71,2.4,-5.55,M.screen);for(let j=0;j<4;j++)pb.boxC(.018,.035,.38,x+.71,.75+j*.12,-5.55,M.steel)}
 pb.build(g)
 // Front glazed curtain wall is independently transparent/hideable; leave sight line to pump equipment.
 const shell=new THREE.Mesh(new THREE.BoxGeometry(23.4,5.8,.08),new THREE.MeshStandardMaterial({color:P.glass,transparent:true,opacity:.2,roughness:.12,depthWrite:false,side:THREE.DoubleSide}));shell.position.set(0,3.7,6.46);shell.userData.shell=true;g.add(shell)
 const roof=new THREE.Mesh(new THREE.BoxGeometry(23.8,.28,13.8),M.roof.clone());roof.position.y=7.45;roof.userData.roof=true;g.add(roof)
 const tower=signalTower(g,11,7.0,-5.8,.25);applyLamps(tower,opts.ok===false?'fault':'run');sign(g,'送水泵房 / 出厂水总管',0,8.15,-6.9,5.2)
 // Fixed readable instrument faces use compact labeled panels.
 const panel=new THREE.Mesh(new THREE.PlaneGeometry(2.5,1.35),new THREE.MeshBasicMaterial({map:textTexture('流量  压力  浊度  余氯',{w:768,h:384,bg:'#0d1f3a',color:'#e0f2fe',font:'bold 42px sans-serif'}),transparent:false}));panel.position.set(11.8,4.4,5.9);g.add(panel)
 g.userData.size=meta.size;g.userData.labelAnchor=new THREE.Vector3(0,8.5,0);g.userData.equip=equip
 let ok=opts.ok!==false,running=Number.isFinite(opts.running)?THREE.MathUtils.clamp(opts.running,0,4):3,ang=0
 const updateState=s=>{if(!s)return;if(s.ok!==undefined)ok=!!s.ok;if(s.running!==undefined)running=THREE.MathUtils.clamp(Number(s.running)||0,0,4);if(s.status){ok=s.status==='run';applyLamps(tower,s.status)}};g.userData.updateState=updateState
 g.userData.animate=(t,dt,s)=>{if(s)updateState(s);ang+=dt*24;for(let i=0;i<4;i++){const active=i<running;pumpRots[i].rotation.x=active?ang:0;lampsByPump[i].material.color.setHex(ok&&active?P.run:(ok?P.idle:P.fault));lampsByPump[i].material.emissive.setHex(ok&&active?P.run:(ok?P.idle:P.fault))}}
 return g
}
