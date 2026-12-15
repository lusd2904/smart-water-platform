import { SUZHOU_WATER, SUZHOU_RIVERS, SUZHOU_ROADS, GEO_ATTRIBUTION } from './suzhouGeo.js'

const IDS = { roads: 'scene3d-city-roads', water: 'scene3d-city-water', waterGlow: 'scene3d-city-water-glow', shoreline: 'scene3d-city-shoreline', rivers: 'scene3d-city-rivers', riverGlow: 'scene3d-city-river-glow', buildings: 'scene3d-city-buildings' }
const DEFAULT_CENTERS = [[120.62,31.31],[120.68,31.31],[120.73,31.32],[120.55,31.30],[120.63,31.24],[120.65,31.38],[120.64,31.16]]
const BUILDING_COUNT = 1400
const LON_M = 111320 * Math.cos(31.3 * Math.PI / 180), LAT_M = 111320, CELL_M = 400
const project = ([x,y]) => [(x-120.6)*LON_M,(y-31.3)*LAT_M]
const unproject = ([x,y]) => [120.6+x/LON_M,31.3+y/LAT_M]
const fc = features => ({type:'FeatureCollection',features})
const bounds = points => points.reduce((b,[x,y]) => [Math.min(b[0],x),Math.min(b[1],y),Math.max(b[2],x),Math.max(b[3],y)], [Infinity,Infinity,-Infinity,-Infinity])
const overlaps = (a,b) => a[0]<=b[2] && a[2]>=b[0] && a[1]<=b[3] && a[3]>=b[1]
const corners = b => [[b[0],b[1]],[b[2],b[1]],[b[2],b[3]],[b[0],b[3]]]
function hash(seed) {
  let x=seed|0
  return () => { x=(x+0x6D2B79F5)|0; let t=Math.imul(x^(x>>>15),1|x); t^=t+Math.imul(t^(t>>>7),61|t); return ((t^(t>>>14))>>>0)/4294967296 }
}
function insideRing([x,y],ring) {
  let inside=false
  for(let i=0,j=ring.length-1;i<ring.length;j=i++) {
    const [xi,yi]=ring[i],[xj,yj]=ring[j]
    if((yi>y)!==(yj>y) && x<(xj-xi)*(y-yi)/(yj-yi)+xi) inside=!inside
  }
  return inside
}
function segmentDistance2(p,a,b) {
  const dx=b[0]-a[0],dy=b[1]-a[1],length2=dx*dx+dy*dy
  const t=length2?Math.max(0,Math.min(1,((p[0]-a[0])*dx+(p[1]-a[1])*dy)/length2)):0
  return (p[0]-a[0]-t*dx)**2+(p[1]-a[1]-t*dy)**2
}
// Liang–Barsky 检测整条线段与白模包围盒，避免仅检测中心点时建筑边角穿岸/穿路。
function segmentHitsBox(a,b,box) {
  let lo=0,hi=1
  for(let axis=0;axis<2;axis++) {
    const delta=b[axis]-a[axis]
    if(!delta) { if(a[axis]<box[axis] || a[axis]>box[axis+2]) return false; continue }
    const t0=(box[axis]-a[axis])/delta,t1=(box[axis+2]-a[axis])/delta
    lo=Math.max(lo,Math.min(t0,t1)); hi=Math.min(hi,Math.max(t0,t1))
    if(lo>hi) return false
  }
  return true
}
function corridorHitsBox({a,b,pad,box:corridorBox},box) {
  if(!overlaps(corridorBox,box)) return false
  if(segmentHitsBox(a,b,box)) return true
  const distance2=([x,y]) => Math.max(box[0]-x,0,x-box[2])**2+Math.max(box[1]-y,0,y-box[3])**2
  return Math.min(distance2(a),distance2(b),...corners(box).map(p=>segmentDistance2(p,a,b)))<=pad*pad
}
function cells(box,visit) {
  for(let x=Math.floor(box[0]/CELL_M);x<=Math.floor(box[2]/CELL_M);x++)
    for(let y=Math.floor(box[1]/CELL_M);y<=Math.floor(box[3]/CELL_M);y++) visit(x+':'+y)
}
let geography
function exclusionIndex() {
  if(geography) return geography
  const polygons=[],grid=new Map()
  const addLine=(line,pad) => {
    const points=line.map(project)
    for(let i=1;i<points.length;i++) {
      const a=points[i-1],b=points[i],box=[Math.min(a[0],b[0])-pad,Math.min(a[1],b[1])-pad,Math.max(a[0],b[0])+pad,Math.max(a[1],b[1])+pad]
      const segment={a,b,pad,box}
      cells(box,key=>{if(!grid.has(key)) grid.set(key,[]); grid.get(key).push(segment)})
    }
  }
  for(const feature of SUZHOU_WATER.features) {
    const parts=feature.geometry.type==='MultiPolygon'?feature.geometry.coordinates:[feature.geometry.coordinates]
    for(const part of parts) {
      const rings=part.map(ring=>ring.map(project))
      polygons.push({rings,box:bounds(rings[0])})
      part.forEach(ring=>addLine(ring,12))
    }
  }
  for(const data of [SUZHOU_RIVERS,SUZHOU_ROADS]) for(const feature of data.features) {
    const lines=feature.geometry.type==='MultiLineString'?feature.geometry.coordinates:[feature.geometry.coordinates]
    const pad=data===SUZHOU_ROADS?feature.properties.corridorM:feature.properties.widthM/2+12
    lines.forEach(line=>addLine(line,pad))
  }
  return (geography={polygons,grid})
}
function excluded(box,{polygons,grid}) {
  const pts=corners(box)
  for(const {rings,box:lakeBox} of polygons)
    if(overlaps(box,lakeBox) && (insideRing([(box[0]+box[2])/2,(box[1]+box[3])/2],rings[0]) || pts.some(p=>insideRing(p,rings[0])&&!rings.slice(1).some(hole=>insideRing(p,hole))))) return true
  const nearby=new Set()
  cells(box,key=>grid.get(key)?.forEach(segment=>nearby.add(segment)))
  return [...nearby].some(segment=>corridorHitsBox(segment,box))
}
function* buildingFeatures(centers) {
  const index=exclusionIndex(),occupied=new Map()
  for(let ci=0;ci<centers.length;ci++) {
    const [cx,cy]=project(centers[ci]),rand=hash(20261214+ci*7919)
    const target=Math.floor(BUILDING_COUNT/centers.length)+(ci<BUILDING_COUNT%centers.length?1:0)
    const angle=[-.04,-.10,-.10,.06,-.07,.02,-.04][ci%7],c=Math.cos(angle),s=Math.sin(angle)
    let accepted=0
    // 每次拒绝也 yield；即使中心在湖上也不会在一次 next() 中长时间阻塞。
    for(let tries=0;accepted<target && tries<target*100;tries++) {
      const bx=Math.floor(rand()*30)-15,by=Math.floor(rand()*30)-15
      const lx=bx*260+42+Math.floor(rand()*4)*49+rand()*4,ly=by*220+38+Math.floor(rand()*3)*54+rand()*4
      const x=cx+lx*c-ly*s,y=cy+lx*s+ly*c,hw=8+rand()*7,hh=9+rand()*8
      const footprint=[[-hw,-hh],[hw,-hh],[hw,hh],[-hw,hh]].map(([dx,dy])=>[x+dx*c-dy*s,y+dx*s+dy*c])
      const box=bounds(footprint),spaced=[box[0]-5,box[1]-5,box[2]+5,box[3]+5]
      let crowded=false
      cells(spaced,key=>{if(occupied.get(key)?.some(other=>overlaps(spaced,other))) crowded=true})
      if(crowded || excluded(box,index)) {yield null; continue}
      cells(spaced,key=>{if(!occupied.has(key)) occupied.set(key,[]); occupied.get(key).push(spaced)})
      const height=Math.round(14+131*Math.max(0,1-Math.hypot(lx,ly)/5200)*(.52+rand()*.48))
      const ring=[...footprint,footprint[0]].map(unproject)
      yield {type:'Feature',id:'building-'+ci+'-'+accepted++,properties:{height,colorStep:Math.floor(rand()*5)},geometry:{type:'Polygon',coordinates:[ring]}}
    }
  }
}
function firstBusinessLayer(map) {
  return (map.getStyle?.()?.layers||[]).find(l=>l.id!=='bg'&&l.id!=='basemap'&&!l.id.startsWith('scene3d-city-')&&l.type!=='background')?.id
}
function upsertGeoJSON(map,id,data) {
  const source=map.getSource(id)
  if(source) source.setData?.(data)
  else map.addSource(id,{type:'geojson',data,attribution:GEO_ATTRIBUTION})
}
const clamp = (value, min, max) => Math.min(max, Math.max(min, value))
function stormRain(payload) {
  const value = payload?.detail ?? payload ?? {}
  const rain = Number(value?.rainMmH ?? value?.state?.rainMmH ?? value?.storm?.rainMmH)
  return Number.isFinite(rain) ? clamp(rain, 0, 100) : null
}
function stormLevel(overrideRain) {
  try {
    if (Number.isFinite(Number(overrideRain))) { const mm=clamp(Number(overrideRain),0,100); return mm===0?0:Math.min(5,Math.ceil(mm/20)) }
    const raw=globalThis.sessionStorage?.getItem('sw-platform:storm-sim:v1')||globalThis.sessionStorage?.getItem('sw_storm_sim')
    if(!raw) return 0
    const data=JSON.parse(raw),mm=Number(data?.rainMmH)
    if(Number.isFinite(mm)) { const rain=clamp(mm,0,100); return rain===0?0:Math.min(5,Math.ceil(rain/20)) }
    const p=String(data?.preset||'')
    if(p==='extreme') return 5
    if(p==='heavy') return 3
    if(p==='moderate') return 1
    const text=JSON.stringify(data)
    return /特大暴雨/.test(text)?5:/大暴雨/.test(text)?3:/中雨|暴雨/.test(text)?1:0
  } catch {return 0}
}
export function applyCity3DStyle(map,opts={}) {
  const {centers=[],rivers=true,buildings=true,sky=true,light=true,roads=true}=opts
  const before=firstBusinessLayer(map),layerIds=[],sourceIds=[]
  let removed=false,timer=0,frame=0,rainOverride=null,fillRatio=0
  const addSource=(id,data)=>{upsertGeoJSON(map,id,data);sourceIds.push(id)}
  const addLayer=spec=>{if(!map.getLayer(spec.id)) map.addLayer(spec,before);layerIds.push(spec.id)}
  const rounded={'line-cap':'round','line-join':'round'}
  const riverWidth=multiplier=>['interpolate',['exponential',2],['zoom'],9,['*',['get','widthM'],.0038*multiplier],15,['*',['get','widthM'],.245*multiplier],19,['*',['get','widthM'],3.92*multiplier]]
  if(roads) {
    addSource(IDS.roads,SUZHOU_ROADS)
    addLayer({id:IDS.roads,type:'line',source:IDS.roads,minzoom:9,layout:rounded,paint:{
      'line-color':'#7796ac','line-opacity':['interpolate',['linear'],['zoom'],9,0,10.5,.08,13,.20,16,.26],
      'line-width':['interpolate',['linear'],['zoom'],9,.4,12,['match',['get','rank'],1,1.3,.7],16,['match',['get','rank'],1,4,2]],'line-blur':.45,
    }})
  }
  if(rivers) {
    addSource(IDS.water,SUZHOU_WATER)
    addLayer({id:IDS.water,type:'fill',source:IDS.water,paint:{'fill-color':'#145776','fill-opacity':.36}})
    addLayer({id:IDS.waterGlow,type:'line',source:IDS.water,layout:rounded,paint:{'line-color':'#49a9c5','line-width':['interpolate',['linear'],['zoom'],9,1.4,15,3.5],'line-opacity':.28,'line-blur':2}})
    addLayer({id:IDS.shoreline,type:'line',source:IDS.water,layout:rounded,paint:{'line-color':'#65c6d5','line-width':['interpolate',['linear'],['zoom'],9,.35,15,.9],'line-opacity':.45}})
    addSource(IDS.rivers,SUZHOU_RIVERS)
    addLayer({id:IDS.riverGlow,type:'line',source:IDS.rivers,layout:rounded,paint:{'line-color':'#49a9c5','line-width':riverWidth(1.35),'line-opacity':.18,'line-blur':2}})
    addLayer({id:IDS.rivers,type:'line',source:IDS.rivers,layout:rounded,paint:{'line-color':'#145776','line-width':riverWidth(1),'line-opacity':.54}})
  }
  if(buildings) {
    addSource(IDS.buildings,fc([]))
    addLayer({id:IDS.buildings,type:'fill-extrusion',source:IDS.buildings,minzoom:10.6,paint:{
      'fill-extrusion-color':['interpolate',['linear'],['get','colorStep'],0,'#172e43',2,'#23465d',4,'#35637a'],
      'fill-extrusion-height':['get','height'],'fill-extrusion-base':0,'fill-extrusion-vertical-gradient':true,
      'fill-extrusion-opacity':['interpolate',['linear'],['zoom'],10.2,0,10.8,.12,11.5,.5,14,.66],
    }})
    const valid=centers.filter(p=>Array.isArray(p)&&p.length>=2&&p.every(Number.isFinite))
    const iterator=buildingFeatures(valid.length?valid:DEFAULT_CENTERS),all=[]
    const now=()=>globalThis.performance?.now()??Date.now()
    const run=()=>{
      frame=0;timer=0
      if(removed||!map.getSource(IDS.buildings)) return
      const start=now(),previous=all.length
      let done=false
      // 双重预算：160 次尝试/帧，约 5ms 后让出主线程；以迭代器完成为终止条件。
      for(let i=0;i<160&&now()-start<5;i++) {
        const next=iterator.next()
        if(next.done) {done=true;break}
        if(next.value) all.push(next.value)
      }
      if(all.length!==previous) upsertGeoJSON(map,IDS.buildings,fc(all.slice()))
      if(!done) schedule()
    }
    const schedule=()=>{
      if(removed) return
      if(typeof requestAnimationFrame==='function') frame=requestAnimationFrame(run)
      else timer=setTimeout(run,16)
    }
    schedule()
  }
  const applyWeather=()=>{
    if(removed) return
    const level=stormLevel(rainOverride),wet=level/5
    if(sky) try {map.setSky?.({'sky-color':level?'#263746':'#05152e','horizon-color':level?'#425766':'#0d2b4e','fog-color':level?'#182735':'#040b16','sky-horizon-blend':.65+wet*.22,'atmosphere-blend':.5+wet*.25});map.setFog?.({'color':level?'#43535d':'#0b1a29','high-color':level?'#75838b':'#16466a','space-color':'#020914','horizon-blend':.08+wet*.3,'range':[.45-wet*.15,8-wet*3]})} catch { /* 兼容不提供 sky/fog 的宿主 */ }
    if(light) try {map.setLight?.({anchor:'viewport',color:level?'#8296a5':'#cfe8ff',intensity:.48-wet*.25,position:[1.5,195,38]})} catch { /* 兼容不提供 light 的宿主 */ }
    const color=['#145776','#17617b','#1c7088','#247b86','#337b7e','#477677'][level]
    for(const [id,property,value] of [
      [IDS.water,'fill-color',color],[IDS.water,'fill-opacity',.36+wet*.19],
      [IDS.waterGlow,'line-opacity',.28+wet*.34],[IDS.waterGlow,'line-blur',2+wet*2.2],[IDS.shoreline,'line-opacity',.45+wet*.3],
      [IDS.rivers,'line-color',color],[IDS.rivers,'line-opacity',.54+wet*.2],[IDS.riverGlow,'line-opacity',.18+wet*.26],
    ]) if(rivers&&map.getLayer(id)) map.setPaintProperty(id,property,value)
    // addLineLayer 的风险光晕随模拟满管率增强，普通地图/无风险数据仍维持低亮度。
    const pipeAlert=clamp(Math.max(wet*.45, (fillRatio-.72)/.33), 0, 1)
    for(const layer of map.getStyle?.()?.layers||[]) if(layer.id.endsWith('-alert')&&map.getLayer(layer.id)) map.setPaintProperty(layer.id,'line-opacity',.12+pipeAlert*.82)
  }
  const handle={
    setVisible(vis) {if(!removed) layerIds.forEach(id=>map.getLayer(id)&&map.setLayoutProperty(id,'visibility',vis?'visible':'none'))},
    remove() {
      if(removed) return
      removed=true
      if(frame&&typeof cancelAnimationFrame==='function') cancelAnimationFrame(frame)
      if(timer) clearTimeout(timer)
      if(typeof window!=='undefined') {
        window.removeEventListener('sw:storm-change',handleStorm)
        window.removeEventListener('sw-platform:storm-sim-change',handleStorm)
        window.removeEventListener('storage',handleStorm)
      }
      map.off?.('remove',handleRemove)
      layerIds.slice().reverse().forEach(id=>map.getLayer(id)&&map.removeLayer(id))
      sourceIds.forEach(id=>map.getSource(id)&&map.removeSource(id))
    },
  }
  const handleStorm=event=>{
    const value=event?.detail??{}
    const direct=stormRain(value)
    const hydraulics=value?.hydraulics??value?.state?.hydraulics??value?.simulation?.hydraulics
    const nextFill=Number(hydraulics?.pipe?.fillRatio??value?.pipe?.fillRatio??value?.fillRatio)
    if(direct!=null) rainOverride=direct
    else if(event?.type==='storage') rainOverride=null
    if(Number.isFinite(nextFill)) fillRatio=clamp(nextFill,0,1.2)
    applyWeather()
  },handleRemove=()=>handle.remove()
  if(typeof window!=='undefined') {
    window.addEventListener('sw:storm-change',handleStorm)
    window.addEventListener('sw-platform:storm-sim-change',handleStorm)
    window.addEventListener('storage',handleStorm)
  }
  map.on?.('remove',handleRemove)
  applyWeather()
  return handle
}
