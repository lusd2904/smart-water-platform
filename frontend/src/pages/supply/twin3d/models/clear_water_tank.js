import * as THREE from 'three'
import { M, lampMat, statusColor } from '../../../wwtp/twin3d/core/materials.js'
import { PartBuilder, roundedBoxGeo, textTexture } from '../../../wwtp/twin3d/core/builder.js'
import { signalTower, applyLamps } from '../../../wwtp/twin3d/core/common.js'
import { P, C } from '../../../wwtp/twin3d/core/palette.js'

export const meta={type:'clear_water_tank',name:'清水池与消毒',size:{w:34,d:22,h:5.5},refs:['清水池采用蛇形折流墙延长消毒接触时间，设计接触时间不低于30 min。','次氯酸钠采用PE储罐、计量隔膜泵与在线余氯分析仪。']}
const mat=(color,extra={})=>new THREE.MeshStandardMaterial({color,roughness:.6,...extra})
function tag(g,text,x,y,z,w=3){const tx=textTexture(text,{w:512,h:96,bg:C.labelBg,color:C.labelText});const m=new THREE.Mesh(new THREE.PlaneGeometry(w,.56),new THREE.MeshBasicMaterial({map:tx,transparent:true}));m.position.set(x,y,z);g.add(m)}
export function build(opts={}){
 const g=new THREE.Group();g.name=opts.id||meta.type;const pb=new PartBuilder(),equip=[]
 const tx0=-16,tx1=10,d=17.5,depth=4.1,wall=M.concrete,roofMat=M.roof.clone()
 pb.box(26,.45,d, -3,0,0,M.concreteDark)
 for(const x of [tx0,tx1])pb.box(.42,depth,d,x,.25,0,wall)
 for(const z of [-d/2,d/2])pb.box(26,depth,.42,-3,.25,z,wall)
 // Five alternating baffle walls create a serpentine contact path.
 for(let i=0;i<5;i++){const x=-12+i*4.35,zGap=i%2===0?6.2:-6.2;pb.box(.28,3.9,d-6.3,x,.4,-zGap*.5,M.concreteLight);pb.box(.42,.16,.42,x,4.5,zGap*.5,M.concreteTop)}
 // Inlet and flared outlet ports.
 pb.cyl(.4,3,-16,2.3,-6,M.pipeBlue,20,0,0,Math.PI/2);pb.cyl(.4,3,10,2.3,6,M.pipeBlue,20,0,0,Math.PI/2);pb.cyl(.7,.65,-15.3,2.3,-6,M.steel,24,0,0,Math.PI/2);pb.cyl(.7,.65,9.3,2.3,6,M.steel,24,0,0,Math.PI/2)
 const waterMat=new THREE.MeshStandardMaterial({color:P.effluent,transparent:true,opacity:.72,roughness:.12,metalness:.1,depthWrite:false,side:THREE.DoubleSide});const water=new THREE.Mesh(new THREE.PlaneGeometry(25.1,16.6),waterMat);water.rotation.x=-Math.PI/2;water.position.set(-3,2.1,0);g.add(water)
 // Inspection manholes and breather vents on the buried roof.
 for(const x of [-13,-7,-1,5]){pb.cyl(.72,.16,x,4.95,-8.7,M.steel,20);pb.cyl(.56,.09,x,5.08,-8.7,M.darkGray,20);pb.cyl(.12,.72,x,5.2,8.7,M.steel,12);pb.cyl(.38,.12,x,5.58,8.7,M.steel,16);pb.boxC(1.15,.12,1.15,x,5.0,8.7,M.concreteLight)}
 // Chemical dosing annex at +X, with removable roof and contained floor.
 pb.box(6.5,.18,8,13.25,.2,-4.2,M.epoxy);for(const z of [-8.1,-.3])pb.box(6.5,3.2,.22,13.25,.3,z,M.concrete);for(const x of [10.1,16.4])pb.box(.22,3.2,8,x,.3,-4.2,M.concrete)
 for(let i=0;i<2;i++){const z=-6.1+i*3.6;pb.cyl(.82,2.55,12.1,1.75,z,M.frp,28);pb.cyl(.82,.16,12.1,3.05,z,M.steel,24);pb.cyl(.08,1.8,12.98,2.1,z,M.steel,8);pb.cyl(.045,.08,12.98,2.95,z,M.red,10);equip.push({key:`hypo-tank-${i+1}`,category:'次氯酸钠储罐',object:new THREE.Object3D(),label:`${i+1}号NaClO储罐`})}
 for(let i=0;i<2;i++){const z=-6+i*2.6;pb.box(1.35,.22,.95,14.8,.45,z,M.steel);pb.boxC(.55,.66,.62,14.8,1.02,z,M.ivory);pb.cyl(.11,.3,14.8,1.52,z,M.motorBlue,14);pb.cyl(.035,.75,14.8,1.95,z,M.pipeYellow,8);equip.push({key:`dosing-pump-${i+1}`,category:'计量泵',object:new THREE.Object3D()})}
 // Analyzer panel, sample tubing, and floor access curb.
 pb.add(roundedBoxGeo(.72,1.7,.36,.05),M.ivory,15.95,1.25,-1.4);pb.boxC(.48,.34,.02,15.95,1.6,-1.19,M.screen);pb.boxC(.38,.08,.02,15.95,1.15,-1.19,M.green);pb.cyl(.025,3,15.2,1.7,-2.3,M.pipeBlue,8);equip.push({key:'chlorine-analyzer',category:'余氯在线分析仪',object:new THREE.Object3D()})
 pb.build(g)
 // Roof and planted earth cap remain independently toggleable through userData tags.
 const roof=new THREE.Mesh(new THREE.BoxGeometry(26.5,.34,18.0),roofMat);roof.position.set(-3,4.86,0);roof.userData.roof=true;g.add(roof)
 const earth=new THREE.Mesh(new THREE.BoxGeometry(27,.62,18.4),mat(P.grass,{side:THREE.DoubleSide}));earth.position.set(-3,5.2,0);earth.userData.roof=true;earth.userData.shell=true;g.add(earth)
 const annexRoof=new THREE.Mesh(new THREE.BoxGeometry(6.7,.18,8.2),M.roof.clone());annexRoof.position.set(13.25,3.6,-4.2);annexRoof.userData.roof=true;g.add(annexRoof)
 const shell=new THREE.Mesh(new THREE.BoxGeometry(33.8,.12,21.8),mat(P.concreteLight,{transparent:true,opacity:.12,depthWrite:false,side:THREE.DoubleSide}));shell.position.y=4.2;shell.userData.shell=true;g.add(shell)
 const lamps=signalTower(g,16.4,3.8,-.2,.25);applyLamps(lamps,opts.status||'run');tag(g,'清水池 / 蛇形折流廊道',-3,6.2,-10.6,5.2);tag(g,'次氯酸钠加药间',13.2,4.3,-8.35,3.4)
 g.userData.size=meta.size;g.userData.labelAnchor=new THREE.Vector3(0,6.4,0);g.userData.equip=equip
 let status=opts.status||'run',pct=THREE.MathUtils.clamp(opts.tankPct??.72,.2,.95);const updateState=s=>{if(!s)return;if(s.tankPct!==undefined)pct=THREE.MathUtils.clamp(Number(s.tankPct)>1?Number(s.tankPct)/100:Number(s.tankPct),.2,.95);if(s.status){status=s.status;applyLamps(lamps,status)}};g.userData.updateState=updateState;g.userData.animate=(t,dt,s)=>{if(s)updateState(s);water.position.y=.55+4.1*pct;water.material.color.setHex(status==='fault'?P.effluent:P.effluentHi)}
 updateState({tankPct:opts.tankPct??.72});return g
}
