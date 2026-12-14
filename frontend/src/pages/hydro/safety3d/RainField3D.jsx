import React, { useEffect, useMemo, useRef, useState } from 'react'
import * as THREE from 'three'
import { OrbitControls } from 'three/examples/jsm/controls/OrbitControls.js'
import './safety3d.css'

const W=96,D=72,NX=48,NZ=36, NAMES={h1:'1 小时',h24:'24 小时',h72:'72 小时',f24:'预报 24 小时'}
const clamp=(v,a,b)=>Math.max(a,Math.min(b,v))
const valueOf=(s,k)=>{const n=Number(s?.[k]);return Number.isFinite(n)?Math.max(0,n):0}
const terrainY=(x,z)=>.28+.9*Math.sin(x*.075+z*.038)**2+.55*Math.sin(z*.12-x*.03)**2+.22*Math.sin(x*.19+z*.1)

// Exact sample coordinates return the sample value; empty or invalid inputs safely return zero.
export function interpolateRainIDW(x,z,samples){
  if(!Array.isArray(samples)||samples.length===0)return 0
  let total=0,weightTotal=0
  for(const s of samples){const dx=x-s.x,dz=z-s.z,d2=dx*dx+dz*dz;if(d2<1e-10)return Number.isFinite(s.value)?s.value:0;const w=1/d2;total+=w*(Number.isFinite(s.value)?s.value:0);weightTotal+=w}
  return weightTotal>0?total/weightTotal:0
}
function rainColor(v,max){const t=max>0?clamp(v/max,0,1):0,stops=[[0,0xa6e7ff],[.22,0x4cc9f0],[.45,0x34d399],[.66,0xfacc15],[.82,0xfb923c],[1,0xe879f9]];let i=0;while(i<stops.length-2&&t>stops[i+1][0])i++;const [a,ca]=stops[i],[b,cb]=stops[i+1];return new THREE.Color(ca).lerp(new THREE.Color(cb),clamp((t-a)/(b-a||1),0,1))}
function mapStations(stations,metric){
  if(!Array.isArray(stations)||!stations.length)return[]
  const valid=stations.filter(s=>s.lng!=null&&s.lat!=null&&Number.isFinite(Number(s.lng))&&Number.isFinite(Number(s.lat)));if(!valid.length)return[]
  const lng=valid.map(s=>Number(s.lng)),lat=valid.map(s=>Number(s.lat)),lo=Math.min(...lng),hi=Math.max(...lng),la=Math.min(...lat),ha=Math.max(...lat)
  return valid.map(s=>({station:s,x:((hi===lo ? .5 : (Number(s.lng)-lo)/(hi-lo))*W)-W/2,z:(.5-(ha===la ? .5 : (Number(s.lat)-la)/(ha-la)))*D,value:valueOf(s,metric)}))
}
function buildTerrain(scene){
  const geo=new THREE.PlaneGeometry(W,D,96,72);geo.rotateX(-Math.PI/2);const p=geo.attributes.position,colors=new Float32Array(p.count*3)
  for(let i=0;i<p.count;i++){const x=p.getX(i),z=p.getZ(i),y=terrainY(x,z)-.22;p.setY(i,y);const c=new THREE.Color().setHSL(.39-clamp(y,0,1)*.08,.48,.24+clamp(y,0,1)*.09);colors.set([c.r,c.g,c.b],i*3)}
  geo.setAttribute('color',new THREE.BufferAttribute(colors,3));geo.computeVertexNormals();const terrain=new THREE.Mesh(geo,new THREE.MeshStandardMaterial({vertexColors:true,roughness:.94,side:THREE.DoubleSide}));scene.add(terrain)
  const grid=new THREE.GridHelper(100,24,0x31738b,0x234459);grid.position.y=-.14;scene.add(grid)
}
function surfaceGeometry(samples,max){const geo=new THREE.PlaneGeometry(W,D,NX-1,NZ-1);geo.rotateX(-Math.PI/2);const p=geo.attributes.position,colors=new Float32Array(p.count*3)
  for(let i=0;i<p.count;i++){const x=p.getX(i),z=p.getZ(i),v=interpolateRainIDW(x,z,samples);p.setY(i,terrainY(x,z)+.18+(max>0?clamp(v/max,0,1)*3.4:0));const c=rainColor(v,max);colors.set([c.r,c.g,c.b],i*3)}
  geo.setAttribute('color',new THREE.BufferAttribute(colors,3));geo.computeVertexNormals();return geo
}
function addWeather(scene,samples,max){
  const clouds=[];samples.filter(s=>s.value>0).slice(0,22).forEach((s,i)=>{const intensity=max?s.value/max:0,cloud=new THREE.Mesh(new THREE.SphereGeometry(2.6+intensity*3.8,16,10),new THREE.MeshBasicMaterial({color:0x72bfe9,transparent:true,opacity:.18,depthWrite:false}));cloud.position.set(s.x,5.1+intensity*2.2+(i%3)*.45,s.z);cloud.scale.set(1.75,.48,1.1);cloud.userData.phase=i*.74;cloud.userData.weatherCloud=true;scene.add(cloud);clouds.push(cloud)})
  const coords=[];samples.filter(s=>s.value>0).forEach(s=>{const count=8+Math.round(26*(max?s.value/max:0));for(let j=0;j<count;j++)coords.push(s.x+(Math.random()-.5)*4.2,1.1+Math.random()*6,s.z+(Math.random()-.5)*4.2)})
  if(coords.length){const geo=new THREE.BufferGeometry();geo.setAttribute('position',new THREE.Float32BufferAttribute(coords,3));const rain=new THREE.Points(geo,new THREE.PointsMaterial({color:0x8bdcff,size:.09,transparent:true,opacity:.75,depthWrite:false}));rain.userData.weatherRain=true;scene.add(rain)}return clouds
}

export default function RainField3D({stations=[],metric='h24',selectedStationId,onPickStation}){
  const host=useRef(null),stationRefs=useRef(new Map()),[ready,setReady]=useState(0),samples=useMemo(()=>mapStations(stations,metric),[stations,metric]),max=Math.max(0,...samples.map(s=>s.value)),top=useMemo(()=>[...samples].sort((a,b)=>b.value-a.value).slice(0,4),[samples])
  const onPickRef=useRef(onPickStation);onPickRef.current=onPickStation
  useEffect(()=>{const el=host.current;if(!el)return
    const scene=new THREE.Scene();scene.background=new THREE.Color(0x071421);scene.fog=new THREE.Fog(0x071421,90,190);const camera=new THREE.PerspectiveCamera(45,1,.1,260);camera.position.set(76,63,86)
    const renderer=new THREE.WebGLRenderer({antialias:true});renderer.setPixelRatio(Math.min(devicePixelRatio||1,2));renderer.outputColorSpace=THREE.SRGBColorSpace;renderer.domElement.className='s3d-canvas';el.prepend(renderer.domElement)
    scene.add(new THREE.HemisphereLight(0xc7edff,0x152d37,2));const sun=new THREE.DirectionalLight(0xf1fbff,2.1);sun.position.set(-25,45,18);scene.add(sun)
    const controls=new OrbitControls(camera,renderer.domElement);controls.enableDamping=true;controls.target.set(0,0,0);controls.maxPolarAngle=Math.PI*.48;const ray=new THREE.Raycaster(),pointer=new THREE.Vector2(),clickable=[]
    const resize=()=>{const w=el.clientWidth||640,h=el.clientHeight||420;renderer.setSize(w,h,false);camera.aspect=w/h;camera.updateProjectionMatrix()};const observer=new ResizeObserver(resize);observer.observe(el);resize()
    const click=e=>{const r=renderer.domElement.getBoundingClientRect();pointer.set((e.clientX-r.left)/r.width*2-1,-((e.clientY-r.top)/r.height*2-1));ray.setFromCamera(pointer,camera);const s=ray.intersectObjects(clickable,true)[0]?.object?.userData.station;if(s)onPickRef.current?.(s.id)};renderer.domElement.addEventListener('click',click)
    let raf;const animate=()=>{raf=requestAnimationFrame(animate);controls.update();const t=performance.now()*.0007;el.__rain3d?.clouds.forEach(c=>{c.position.x+=Math.sin(t+c.userData.phase)*.003;c.material.opacity=.13+(Math.sin(t*2+c.userData.phase)+1)*.035});stationRefs.current.forEach(v=>v.halo.scale.setScalar(1+Math.sin(t*5)*.12));renderer.render(scene,camera)};const clouds=[];el.__rain3d={scene,camera,controls,renderer,clickable,observer,resize,click,raf,clouds};buildTerrain(scene);animate();setReady(v=>v+1)
    return()=>{cancelAnimationFrame(raf);observer.disconnect();renderer.domElement.removeEventListener('click',click);controls.dispose();scene.traverse(o=>{o.geometry?.dispose();if(o.material)(Array.isArray(o.material)?o.material:[o.material]).forEach(m=>m.dispose())});renderer.dispose();renderer.domElement.remove();delete el.__rain3d;stationRefs.current.clear()}
  },[])
  useEffect(()=>{const c=host.current?.__rain3d;if(!c)return;const {scene,clickable}=c
    for(const o of [...scene.children])if(o.userData.rainField||o.userData.weatherCloud||o.userData.weatherRain||o.userData.stationRoot){scene.remove(o);o.traverse?.(v=>{v.geometry?.dispose();if(v.material)(Array.isArray(v.material)?v.material:[v.material]).forEach(m=>m.dispose())});o.geometry?.dispose();o.material?.dispose()}
    clickable.length=0;stationRefs.current.clear();c.clouds=addWeather(scene,samples,max)
    const field=new THREE.Mesh(surfaceGeometry(samples,max),new THREE.MeshStandardMaterial({vertexColors:true,transparent:true,opacity:.68,roughness:.42,metalness:.06,side:THREE.DoubleSide,depthWrite:false}));field.userData.rainField=true;scene.add(field)
    samples.forEach(s=>{const group=new THREE.Group();group.position.set(s.x,terrainY(s.x,s.z),s.z);group.userData.stationRoot=true;const m=new THREE.MeshStandardMaterial({color:0x63e3d3,emissive:0x1b827e,emissiveIntensity:.65,metalness:.65,roughness:.3});const pole=new THREE.Mesh(new THREE.CylinderGeometry(.09,.15,1.1,12),m);pole.position.y=.55;pole.userData.station=s.station;group.add(pole);const cup=new THREE.Mesh(new THREE.CylinderGeometry(.24,.18,.28,16),new THREE.MeshStandardMaterial({color:0xd7eef5,metalness:.8,roughness:.18}));cup.position.y=1.22;cup.userData.station=s.station;group.add(cup);const dot=new THREE.Mesh(new THREE.SphereGeometry(.16,16,12),new THREE.MeshBasicMaterial({color:rainColor(s.value,max)}));dot.position.y=1.48;dot.userData.station=s.station;group.add(dot);const halo=new THREE.Mesh(new THREE.TorusGeometry(.32,.035,8,28),new THREE.MeshBasicMaterial({color:rainColor(s.value,max),transparent:true,opacity:.64}));halo.position.y=1.5;halo.rotation.x=Math.PI/2;halo.userData.station=s.station;group.add(halo);scene.add(group);clickable.push(pole,cup,dot,halo);stationRefs.current.set(String(s.station.id),{group,halo})})
    c.renderer.render(scene,c.camera)
  },[samples,max,ready])
  const selected=samples.find(s=>String(s.station.id)===String(selectedStationId))
  return <div className="s3d-card rain-field-3d"><div className="s3d-toolbar"><div><b>流域 IDW 三维等雨量场</b><span>{NAMES[metric]||metric}降雨 · {stations.length} 个测站 · 地形与雨量联合插值</span></div><div className="rain-metric">{NAMES[metric]||metric}</div></div><div className="s3d-stage" ref={host}><div className="s3d-hud"><span>流域地形 96 × 72 m</span><span>IDW 网格 48 × 36</span><span>最大 {max.toFixed(1)} mm</span></div><div className="rain-top"><b>强降雨测站 TOP</b>{top.length?top.map((s,i)=><button key={s.station.id} className={String(s.station.id)===String(selectedStationId)?'active':''} onClick={()=>onPickStation?.(s.station.id)}><i>{i+1}</i>{s.station.name}<strong>{s.value.toFixed(1)} mm</strong></button>):<span>暂无测站数据</span>}</div><div className="rain-scale"><span>小雨</span><i/><span>中雨</span><i/><span>大雨</span><i/><span>暴雨</span><i/><span>大暴雨</span></div></div><div className="s3d-selected">{selected?<><b>{selected.station.name}</b><span>{NAMES[metric]||metric}实测 {selected.value.toFixed(1)} {selected.station.unit||'mm'} · {selected.station.class||'测站'}</span></>:<span>点击测站标杆或排名查看实测值</span>}</div></div>
}
