import { SUZHOU_WATER, SUZHOU_RIVERS, SUZHOU_ROADS, GEO_ATTRIBUTION } from './suzhouGeo.js'

const IDS = { roads: 'scene3d-city-roads', roadsOutline: 'scene3d-city-roads-outline', water: 'scene3d-city-water', waterGlow: 'scene3d-city-water-glow', shoreline: 'scene3d-city-shoreline', shallows: 'scene3d-city-shallows', rivers: 'scene3d-city-rivers', riverGlow: 'scene3d-city-river-glow', t293d03RiverBank: 'scene3d-city-river-bank', parks: 'scene3d-city-parks', greenbelt: 'scene3d-city-greenbelt', buildings: 'scene3d-city-buildings', t293d03Midrise: 'scene3d-city-buildings-midrise', t293d03Lowrise: 'scene3d-city-buildings-lowrise' }
const DEFAULT_CENTERS = [[120.62,31.31],[120.68,31.31],[120.73,31.32],[120.55,31.30],[120.63,31.24],[120.65,31.38],[120.64,31.16]]
const BUILDING_COUNT = 1400
const LON_M = 111320 * Math.cos(31.3 * Math.PI / 180), LAT_M = 111320, CELL_M = 400
const project = ([x,y]) => [(x-120.6)*LON_M,(y-31.3)*LAT_M]
const unproject = ([x,y]) => [120.6+x/LON_M,31.3+y/LAT_M]
const fc = features => ({type:'FeatureCollection',features})
// The source groups primary and express roads under rank 1; retain their class distinction.
const t293d03Roads=fc(SUZHOU_ROADS.features.map(feature=>({...feature,properties:{...feature.properties,rank:/^(motorway|trunk)/.test(feature.properties.class)?1:/^primary/.test(feature.properties.class)?2:/^secondary/.test(feature.properties.class)?3:4}})))
const t293d03ParkSeeds = [[120.623,31.327,0.002,0.0015,'中心城区示意公园'],[120.704,31.312,0.002,0.0015,'东部示意公园'],[120.566,31.249,0.0015,0.002,'南部示意公园'],[120.648,31.388,0.0015,0.0015,'北部示意公园']]
const t293d03ParkOffsets=[[0,0]]
for(let t293d03Step=0.002;t293d03Step<=0.012;t293d03Step+=0.002) t293d03ParkOffsets.push([t293d03Step,0],[0,t293d03Step],[-t293d03Step,0],[0,-t293d03Step])
const bounds = points => points.reduce((b,[x,y]) => [Math.min(b[0],x),Math.min(b[1],y),Math.max(b[2],x),Math.max(b[3],y)], [Infinity,Infinity,-Infinity,-Infinity])
const overlaps = (a,b) => a[0]<=b[2] && a[2]>=b[0] && a[1]<=b[3] && a[3]>=b[1]
const corners = b => [[b[0],b[1]],[b[2],b[1]],[b[2],b[3]],[b[0],b[3]]]
function hash(seed) {
  let x=seed|0
  return () => { x=(x+0x6D2B79F5)|0; let t=Math.imul(x^(x>>>15),1|x); t^=t+Math.imul(t^(t>>>7),61|t); return ((t^(t>>>14))>>>0)/4294967296 }
}
function t293d03IndexedRing(points) {
  const rows=new Map()
  for(let i=0,j=points.length-1;i<points.length;j=i++) {
    const a=points[j],b=points[i]
    if(a[1]===b[1]) continue
    for(let row=Math.floor(Math.min(a[1],b[1])/CELL_M);row<=Math.floor(Math.max(a[1],b[1])/CELL_M);row++) {
      if(!rows.has(row)) rows.set(row,[])
      rows.get(row).push([a,b])
    }
  }
  return {points,rows}
}
function insideRing([x,y],ring) {
  let inside=false
  for(const [[xj,yj],[xi,yi]] of ring.rows.get(Math.floor(y/CELL_M))||[]) {
    if((yi>y)!==(yj>y) && x<(xj-xi)*(y-yi)/(yj-yi)+xi) inside=!inside
  }
  return inside
}
function t293d03InsidePolygon(point,polygon) {
  return insideRing(point,polygon.rings[0])&&!polygon.rings.slice(1).some(hole=>insideRing(point,hole))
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
function t293d03AddIndexedLine(grid,line,pad) {
  const points=line.map(project)
  for(let i=1;i<points.length;i++) {
    const a=points[i-1],b=points[i],box=[Math.min(a[0],b[0])-pad,Math.min(a[1],b[1])-pad,Math.max(a[0],b[0])+pad,Math.max(a[1],b[1])+pad]
    const segment={a,b,pad,box}
    cells(box,key=>{if(!grid.has(key)) grid.set(key,[]); grid.get(key).push(segment)})
  }
}
function t293d03AddIndexedPolygon(polygons,coordinates) {
  const rings=coordinates.map(t293d03IndexedRing)
  const polygon={rings,box:bounds(rings[0].points)}
  polygons.push(polygon)
  return polygon
}
function t293d03CloneGeography(index) {
  return {polygons:index.polygons.slice(),grid:new Map([...index.grid].map(([key,segments])=>[key,segments.slice()]))}
}
let geography
function exclusionIndex() {
  if(geography) return geography
  const polygons=[],grid=new Map()
  for(const feature of SUZHOU_WATER.features) {
    const parts=feature.geometry.type==='MultiPolygon'?feature.geometry.coordinates:[feature.geometry.coordinates]
    for(const part of parts) {
      t293d03AddIndexedPolygon(polygons,part.map(ring=>ring.map(project)))
      part.forEach(ring=>t293d03AddIndexedLine(grid,ring,12))
    }
  }
  for(const data of [SUZHOU_RIVERS,SUZHOU_ROADS]) for(const feature of data.features) {
    const lines=feature.geometry.type==='MultiLineString'?feature.geometry.coordinates:[feature.geometry.coordinates]
    const pad=data===SUZHOU_ROADS?feature.properties.corridorM:feature.properties.widthM/2+12
    lines.forEach(line=>t293d03AddIndexedLine(grid,line,pad))
  }
  return (geography={polygons,grid})
}
function excluded(box,{polygons,grid}) {
  const pts=corners(box)
  for(const polygon of polygons)
    if(overlaps(box,polygon.box) && (t293d03InsidePolygon([(box[0]+box[2])/2,(box[1]+box[3])/2],polygon) || pts.some(p=>t293d03InsidePolygon(p,polygon)))) return true
  const nearby=new Set()
  cells(box,key=>grid.get(key)?.forEach(segment=>nearby.add(segment)))
  return [...nearby].some(segment=>corridorHitsBox(segment,box))
}
let t293d03GreenSpace
function t293d03ParkFeatures() {
  if(t293d03GreenSpace) return t293d03GreenSpace
  const index=t293d03CloneGeography(exclusionIndex()),features=[]
  const t293d03AddPark=(ring,name,greenbelt)=>{
    if(excluded(bounds(ring.map(project)),index)) return false
    features.push({type:'Feature',id:'t293d03-park-'+features.length,properties:{name,kind:greenbelt?'waterfront':'urban',greenbelt,source:'seed',isDemo:true},geometry:{type:'Polygon',coordinates:[ring]}})
    t293d03AddIndexedPolygon(index.polygons,[ring.map(project)])
    t293d03AddIndexedLine(index.grid,ring,0)
    return true
  }
  // Use actual shore/canal segments, choosing the dry side with the same building exclusion index.
  const t293d03Waterfronts=[
    {line:SUZHOU_WATER.features[0].geometry.coordinates[0],pad:25,name:'太湖滨水示意绿带'},
    ...SUZHOU_RIVERS.features.filter(feature=>feature.properties.name==='京杭大运河').map(feature=>({line:feature.geometry.coordinates,pad:feature.properties.widthM/2+25,name:'运河滨水示意绿带'})),
  ]
  for(const t293d03Waterfront of t293d03Waterfronts) {
    const t293d03Line=t293d03Waterfront.line.map(project)
    let t293d03Accepted=0,t293d03Spacing=0
    for(let t293d03I=1;t293d03I<t293d03Line.length&&t293d03Accepted<14;t293d03I++) {
      const t293d03A=t293d03Line[t293d03I-1],t293d03B=t293d03Line[t293d03I]
      const t293d03Dx=t293d03B[0]-t293d03A[0],t293d03Dy=t293d03B[1]-t293d03A[1],t293d03Length=Math.hypot(t293d03Dx,t293d03Dy)
      t293d03Spacing+=t293d03Length
      if(t293d03Length<12||t293d03Spacing<180) continue
      const t293d03Mid=[(t293d03A[0]+t293d03B[0])/2,(t293d03A[1]+t293d03B[1])/2]
      if(t293d03Waterfront.name.startsWith('太湖')&&unproject(t293d03Mid)[0]<120.45) continue
      const t293d03Half=Math.min(45,t293d03Length*.28),t293d03Tangent=[t293d03Dx/t293d03Length,t293d03Dy/t293d03Length]
      t293d03FindDrySide: for(const t293d03Offset of [0,35,75,125]) for(const t293d03Side of [-1,1]) {
        const t293d03Normal=[-t293d03Tangent[1]*t293d03Side,t293d03Tangent[0]*t293d03Side]
        const t293d03Pad=t293d03Waterfront.pad+t293d03Offset
        const t293d03Ring=[[-t293d03Half,t293d03Pad],[t293d03Half,t293d03Pad],[t293d03Half,t293d03Pad+22],[-t293d03Half,t293d03Pad+22],[-t293d03Half,t293d03Pad]].map(([along,away])=>unproject([t293d03Mid[0]+t293d03Tangent[0]*along+t293d03Normal[0]*away,t293d03Mid[1]+t293d03Tangent[1]*along+t293d03Normal[1]*away]))
        if(t293d03AddPark(t293d03Ring,t293d03Waterfront.name,true)) {t293d03Accepted++;t293d03Spacing=0;break t293d03FindDrySide}
      }
    }
  }
  for(let i=0;i<t293d03ParkSeeds.length;i++) {
    const [lon,lat,dx,dy,name]=t293d03ParkSeeds[i]
    let ring
    for(const [offsetLon,offsetLat] of t293d03ParkOffsets) {
      const x=lon+offsetLon,y=lat+offsetLat
      const candidate=[[x-dx*.9,y-dy*.35],[x-dx*.45,y-dy],[x+dx*.6,y-dy*.85],[x+dx,y-dy*.15],[x+dx*.82,y+dy*.62],[x+dx*.1,y+dy],[x-dx*.72,y+dy*.68],[x-dx*.9,y-dy*.35]]
      const candidateBox=bounds(candidate.map(project))
      if(!excluded(candidateBox,index)) {ring=candidate;break}
    }
    if(!ring) continue
    t293d03AddPark(ring,name,false)
  }
  return (t293d03GreenSpace={features,index})
}
function* buildingFeatures(centers,index=exclusionIndex(),t293d03LowGpu=false) {
  const occupied=new Map()
  const t293d03Count=t293d03LowGpu?BUILDING_COUNT/2:BUILDING_COUNT
  for(let ci=0;ci<centers.length;ci++) {
    const [cx,cy]=project(centers[ci]),rand=hash(20261214+ci*7919)
    const target=Math.floor(t293d03Count/centers.length)+(ci<t293d03Count%centers.length?1:0)
    const angle=[-.04,-.10,-.10,.06,-.07,.02,-.04][ci%7],c=Math.cos(angle),s=Math.sin(angle)
    let accepted=0
    // 每次拒绝也 yield；即使中心在湖上也不会在一次 next() 中长时间阻塞。
    for(let tries=0;accepted<target && tries<target*100;tries++) {
      const bx=Math.floor(rand()*30)-15,by=Math.floor(rand()*30)-15
      const lx=bx*260+42+Math.floor(rand()*4)*49+rand()*4,ly=by*220+38+Math.floor(rand()*3)*54+rand()*4
      const zone=ci===0||ci===1?'core':ci===3?'industrial':'residential'
      const x=cx+lx*c-ly*s,y=cy+lx*s+ly*c
      const hw=zone==='industrial'?22+rand()*20:9+rand()*8,hh=zone==='residential'?19+rand()*10:12+rand()*8
      const footprint=[[-hw,-hh],[hw,-hh],[hw,hh],[-hw,hh]].map(([dx,dy])=>[x+dx*c-dy*s,y+dx*s+dy*c])
      const box=bounds(footprint),spaced=[box[0]-5,box[1]-5,box[2]+5,box[3]+5]
      let crowded=false
      cells(spaced,key=>{if(occupied.get(key)?.some(other=>overlaps(spaced,other))) crowded=true})
      if(crowded || excluded(box,index)) {yield null; continue}
      cells(spaced,key=>{if(!occupied.has(key)) occupied.set(key,[]); occupied.get(key).push(spaced)})
      const distanceFactor=Math.max(0,1-Math.hypot(lx,ly)/5200)
      const height=Math.round((zone==='industrial'?10:14)+(zone==='industrial'?28:zone==='core'?150:65)*distanceFactor*(.52+rand()*.48))
      const ring=[...footprint,footprint[0]].map(unproject)
      const lod=height>72?'tower':height>35?'midrise':'lowrise'
      const id='building-'+ci+'-'+accepted++
      const colorStep=Math.floor(rand()*5)
      if(zone==='core'&&height>=56) {
        const podium=Math.min(24,Math.max(12,Math.round(height*.22)))
        const towerRing=[...footprint.map(([px,py])=>[x+(px-x)*.58,y+(py-y)*.58]),[x+(footprint[0][0]-x)*.58,y+(footprint[0][1]-y)*.58]].map(unproject)
        yield {type:'Feature',id:id+'-podium',properties:{height:podium,baseHeight:0,colorStep,lod:'podium',zone},geometry:{type:'Polygon',coordinates:[ring]}}
        yield {type:'Feature',id:id+'-tower',properties:{height,baseHeight:podium,colorStep:(colorStep+1)%5,lod:'tower',zone},geometry:{type:'Polygon',coordinates:[towerRing]}}
      } else {
        yield {type:'Feature',id,properties:{height,baseHeight:0,colorStep,lod,zone},geometry:{type:'Polygon',coordinates:[ring]}}
      }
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
    if (overrideRain!=null&&Number.isFinite(Number(overrideRain))) { const mm=clamp(Number(overrideRain),0,100); return mm===0?0:Math.min(5,Math.ceil(mm/20)) }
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
  let removed=false,frame=0,rainOverride=null,fillRatio=0
  let t293d03ScheduledRun=null
  const t293d03LowGpu=Boolean(opts.lowGpu||opts.lowEnd)
  const addSource=(id,data)=>{upsertGeoJSON(map,id,data);sourceIds.push(id)}
  const addLayer=spec=>{if(!map.getLayer(spec.id)) map.addLayer(spec,before);layerIds.push(spec.id)}
  const rounded={'line-cap':'round','line-join':'round'}
  const riverWidth=multiplier=>['interpolate',['exponential',2],['zoom'],9,['*',['get','widthM'],.0038*multiplier],15,['*',['get','widthM'],.245*multiplier],19,['*',['get','widthM'],3.92*multiplier]]
  if(roads) {
    addSource(IDS.roads,t293d03Roads)
    addLayer({id:IDS.roadsOutline,type:'line',source:IDS.roads,minzoom:8.8,layout:rounded,paint:{
      'line-color':['match',['get','rank'],1,'#36566f',2,'#3a6071',3,'#3b5964','#3b5964'],
      'line-opacity':['interpolate',['linear'],['zoom'],9,0,11,.16,14,.38,18,.52],
      'line-width':['interpolate',['linear'],['zoom'],9,.9,12,['match',['get','rank'],1,3.2,2,2.2,3,1.45,1.1],16,['match',['get','rank'],1,10,2,6,3,4,2.6]],'line-blur':.1,
    }})
    addLayer({id:IDS.roads,type:'line',source:IDS.roads,minzoom:9,layout:rounded,paint:{
      'line-color':['match',['get','rank'],1,'#b7c8cf',2,'#8faeb9',3,'#6f909f','#6f909f'],
      'line-opacity':['interpolate',['linear'],['zoom'],9,0,10.5,.12,13,.34,16,.58],
      'line-width':['interpolate',['linear'],['zoom'],9,.45,12,['match',['get','rank'],1,1.55,2,1.05,3,.75,.65],16,['match',['get','rank'],1,6.5,2,4.1,3,2.7,2]],'line-blur':.25,
    }})
  }
  if(rivers) {
    addSource(IDS.water,SUZHOU_WATER)
    addLayer({id:IDS.water,type:'fill',source:IDS.water,paint:{'fill-color':'#145776','fill-opacity':.36}})
    addLayer({id:IDS.waterGlow,type:'line',source:IDS.water,layout:rounded,paint:{'line-color':'#49a9c5','line-width':['interpolate',['linear'],['zoom'],9,1.4,15,3.5],'line-opacity':.28,'line-blur':2}})
    addLayer({id:IDS.shallows,type:'line',source:IDS.water,layout:rounded,paint:{'line-color':'#b6ddc7','line-width':['interpolate',['linear'],['zoom'],9,1.2,15,5],'line-opacity':['interpolate',['linear'],['zoom'],9,.12,15,.3],'line-blur':2}})
    addLayer({id:IDS.shoreline,type:'line',source:IDS.water,layout:rounded,paint:{'line-color':'#65c6d5','line-width':['interpolate',['linear'],['zoom'],9,.35,15,.9],'line-opacity':.45}})
    addSource(IDS.rivers,SUZHOU_RIVERS)
    addLayer({id:IDS.t293d03RiverBank,type:'line',source:IDS.rivers,layout:rounded,paint:{'line-color':'#719b9d','line-width':riverWidth(1.13),'line-opacity':.62}})
    addLayer({id:IDS.riverGlow,type:'line',source:IDS.rivers,layout:rounded,paint:{'line-color':'#49a9c5','line-width':riverWidth(1.35),'line-opacity':.18,'line-blur':2}})
    addLayer({id:IDS.rivers,type:'line',source:IDS.rivers,layout:rounded,paint:{'line-color':['case',['>=',['get','widthM'],150],'#155675',['>=',['get','widthM'],45],'#1a6780','#287b87'],'line-width':riverWidth(1),'line-opacity':.58}})
  }
  const t293d03Parks=t293d03ParkFeatures()
  const parks=fc(t293d03Parks.features)
  addSource(IDS.parks,parks)
  addLayer({id:IDS.parks,type:'fill',source:IDS.parks,minzoom:8,filter:['!=',['get','greenbelt'],true],paint:{'fill-color':'#246b63','fill-opacity':['interpolate',['linear'],['zoom'],8,.12,11,.26,16,.38]}})
  addLayer({id:IDS.greenbelt,type:'fill',source:IDS.parks,minzoom:8,filter:['==',['get','greenbelt'],true],paint:{'fill-color':'#2b8d73','fill-opacity':['interpolate',['linear'],['zoom'],8,.16,11,.32,16,.46],'fill-outline-color':'#55c59d'}})
  if(buildings) {
    addSource(IDS.buildings,fc([]))
    const t293d03BuildingPaint={
      'fill-extrusion-color':['match',['get','zone'],'core',['interpolate',['linear'],['get','colorStep'],0,'#18344b',2,'#2a536c',4,'#47718a'],'industrial','#596d72',['interpolate',['linear'],['get','colorStep'],0,'#172e43',2,'#23465d',4,'#35637a']],
      'fill-extrusion-height':['interpolate',['linear'],['zoom'],9,['match',['get','lod'],'tower',25,'midrise',16,'podium',10,7],11,['*',['get','height'],.72],13,['get','height']],
      'fill-extrusion-base':['interpolate',['linear'],['zoom'],9,['*',['get','baseHeight'],.4],11,['*',['get','baseHeight'],.72],13,['get','baseHeight']],'fill-extrusion-vertical-gradient':true,
      'fill-extrusion-opacity':['interpolate',['linear'],['zoom'],9.8,0,10.5,.1,11.5,.48,14,.72],
    }
    for(const [id,minzoom,lods] of [[IDS.buildings,10.6,['tower','podium']],[IDS.t293d03Midrise,11.4,['midrise']],[IDS.t293d03Lowrise,12.2,['lowrise']]]) {
      addLayer({id,type:'fill-extrusion',source:IDS.buildings,minzoom,filter:['in',['get','lod'],['literal',lods]],paint:t293d03BuildingPaint})
    }
    const valid=centers.filter(p=>Array.isArray(p)&&p.length>=2&&p.every(Number.isFinite))
    const iterator=buildingFeatures(valid.length?valid:DEFAULT_CENTERS,t293d03Parks.index,t293d03LowGpu),all=[]
    const now=()=>globalThis.performance?.now()??Date.now()
    const run=()=>{
      frame=0;t293d03ScheduledRun=null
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
      else {t293d03ScheduledRun=run;map.once?.('render',run);map.triggerRepaint?.()}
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
      [IDS.rivers,'line-color',['case',['>=',['get','widthM'],150],color,['>=',['get','widthM'],45],level?'#367e8c':'#1a6780',level?'#438b8e':'#287b87']],[IDS.rivers,'line-opacity',.54+wet*.2],[IDS.riverGlow,'line-opacity',.18+wet*.26],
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
      if(t293d03ScheduledRun) map.off?.('render',t293d03ScheduledRun)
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
