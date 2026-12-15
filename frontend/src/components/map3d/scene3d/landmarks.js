const COLORS = { concrete: 0x94a9bd, concreteDark: 0x526b84, blue: 0x278bc2, cyan: 0x4bd8f2, water: 0x147db4, green: 0x42a878, roof: 0x1c4f82, red: 0xff4d4f, orange: 0xffa62b }
const KIND_COLOR = { waterplant: 0x45d8ff, wwtp: 0xb982ff, pump: 0xffb347, dam: 0x43e6b0, gate: 0x43e6b0, rural: 0x8be36c, beacon: 0xff657a }
const alertState = state => /fault|danger|over|alert|故障|超限|告警/i.test(String(state || ''))

const t293d03MaterialCache = new WeakMap()
const t293d03ResourceRefs = new WeakMap()
function t293d03Mat(THREE, color, opts = {}) {
  let cache=t293d03MaterialCache.get(THREE)
  if(!cache){cache=new Map();t293d03MaterialCache.set(THREE,cache)}
  const key=JSON.stringify([color,opts])
  if(!cache.has(key)) {
    const value=new THREE.MeshStandardMaterial({ color, roughness: 0.48, metalness: 0.25, ...opts })
    value.userData.t293d03Shared=true
    cache.set(key,value)
    t293d03ResourceRefs.set(value,{cache,key,refs:0})
  }
  return cache.get(key)
}
function t293d03DynamicMat(THREE,color,opts={}) {
  const value=new THREE.MeshStandardMaterial({color,roughness:.48,metalness:.25,...opts})
  value.userData.t293d03Shared=false
  return value
}
const geometryCache = new WeakMap()
function geometry(THREE, key, create) {
  let cache=geometryCache.get(THREE)
  if(!cache){cache=new Map();geometryCache.set(THREE,cache)}
  if(!cache.has(key)) {
    const t293d03Value=create()
    cache.set(key,t293d03Value)
    t293d03ResourceRefs.set(t293d03Value,{cache,key,refs:0})
  }
  return cache.get(key)
}
function t293d03OwnResources(group) {
  const t293d03Resources=new Set(group.userData.materials),t293d03Instances=[]
  group.traverse(t293d03Object=>{
    if(t293d03Object.geometry) t293d03Resources.add(t293d03Object.geometry)
    const t293d03Materials=Array.isArray(t293d03Object.material)?t293d03Object.material:[t293d03Object.material]
    for(const t293d03Material of t293d03Materials) if(t293d03Material) t293d03Resources.add(t293d03Material)
    if(t293d03Object.isInstancedMesh) t293d03Instances.push(t293d03Object)
  })
  for(const t293d03Resource of t293d03Resources) {
    const t293d03Reference=t293d03ResourceRefs.get(t293d03Resource)
    if(t293d03Reference) t293d03Reference.refs++
  }
  let t293d03Disposed=false
  group.userData.t293d03Dispose=()=>{
    if(t293d03Disposed) return
    t293d03Disposed=true
    for(const t293d03Instance of t293d03Instances) t293d03Instance.dispose()
    for(const t293d03Resource of t293d03Resources) {
      const t293d03Reference=t293d03ResourceRefs.get(t293d03Resource)
      if(t293d03Reference&&--t293d03Reference.refs>0) continue
      t293d03Resource.dispose()
      if(t293d03Reference) {t293d03Reference.cache.delete(t293d03Reference.key);t293d03ResourceRefs.delete(t293d03Resource)}
    }
  }
}
function t293d03BatchRepeated(THREE,group) {
  const t293d03Batches=new Map()
  for(const t293d03Mesh of group.children) {
    if(!t293d03Mesh.isMesh) continue
    const t293d03Key=t293d03Mesh.name+':'+t293d03Mesh.geometry.uuid+':'+t293d03Mesh.material.uuid
    if(!t293d03Batches.has(t293d03Key)) t293d03Batches.set(t293d03Key,[])
    t293d03Batches.get(t293d03Key).push(t293d03Mesh)
  }
  for(const t293d03Meshes of t293d03Batches.values()) {
    if(t293d03Meshes.length<2) continue
    const t293d03First=t293d03Meshes[0]
    const t293d03Batch=new THREE.InstancedMesh(t293d03First.geometry,t293d03First.material,t293d03Meshes.length)
    t293d03Batch.name=t293d03First.name
    t293d03Meshes.forEach((t293d03Mesh,t293d03I)=>{t293d03Mesh.updateMatrix();t293d03Batch.setMatrixAt(t293d03I,t293d03Mesh.matrix);group.remove(t293d03Mesh)})
    t293d03Batch.instanceMatrix.needsUpdate=true
    t293d03Batch.computeBoundingSphere()
    group.add(t293d03Batch)
  }
}
function box(THREE, group, name, size, pos, material) {
  const key=`box:${size.join(',')}`; const mesh = new THREE.Mesh(geometry(THREE,key,()=>new THREE.BoxGeometry(...size)), material)
  mesh.name = name; mesh.position.set(...pos); group.add(mesh); return mesh
}
function cylinder(THREE, group, name, radius, height, pos, material, segments = 24) {
  const key=`cylinder:${radius}:${height}:${segments}`; const mesh = new THREE.Mesh(geometry(THREE,key,()=>new THREE.CylinderGeometry(radius, radius, height, segments)), material)
  mesh.name = name; mesh.position.set(...pos); group.add(mesh); return mesh
}
function t293d03Railing(THREE,group,name,{x,z,width,depth=0.08,y=2.05,material,posts=4}) {
  box(THREE,group,name+'-top',[width,.055,depth],[x,y,z],material)
  box(THREE,group,name+'-mid',[width,.035,depth],[x,y-.36,z],material)
  for(let i=0;i<posts;i++) box(THREE,group,name+'-post',[.045,.76,depth],[x-width/2+width*i/Math.max(1,posts-1),y-.36,z],material)
}
function t293d03Pipe(THREE,group,name,radius,length,pos,material,axis='x',segments=12) {
  const key='pipe:'+radius+':'+length+':'+segments
  const mesh=new THREE.Mesh(geometry(THREE,key,()=>new THREE.CylinderGeometry(radius,radius,length,segments,1)),material)
  mesh.name=name;mesh.position.set(...pos)
  if(axis==='x') mesh.rotation.z=Math.PI/2
  else if(axis==='z') mesh.rotation.x=Math.PI/2
  group.add(mesh);return mesh
}
function addBase(THREE, group, accent, lowDetail = false) {
  const trim = t293d03Mat(THREE, accent, { emissive: accent, emissiveIntensity: 0.42, metalness: 0.62, roughness: 0.26 })
  box(THREE, group, 'landmark-plinth-shadow', [16.2, 0.32, 12.2], [0, 0.16, 0], t293d03Mat(THREE, 0x06172a, { metalness: 0.5, roughness: 0.32 }))
  box(THREE, group, 'landmark-plinth', [15, 0.7, 11], [0, 0.55, 0], t293d03Mat(THREE, 0x102640, { metalness: 0.55, roughness: 0.3 }))
  box(THREE, group, 'landmark-plinth-trim', [14.6, 0.12, 10.6], [0, 0.94, 0], trim)
  const ringSegments=lowDetail?18:32,ringSides=lowDetail?3:4
  const halo = new THREE.Mesh(geometry(THREE, 'torus:5.4:0.12:'+ringSides+':'+ringSegments, () => new THREE.TorusGeometry(5.4, 0.12, ringSides, ringSegments)), t293d03DynamicMat(THREE, accent, { emissive: accent, emissiveIntensity: 0.85 }))
  halo.name = 'landmark-halo'; halo.rotation.x = Math.PI / 2; halo.position.y = 1.08; group.add(halo)
  const pulse = new THREE.Mesh(geometry(THREE, 'torus:6.4:0.055:'+ringSides+':'+ringSegments, () => new THREE.TorusGeometry(6.4, 0.055, ringSides, ringSegments)), t293d03DynamicMat(THREE, accent, { emissive: accent, emissiveIntensity: 0.55, transparent: true, opacity: 0.48 }))
  pulse.name = 'landmark-pulse-ring'; pulse.rotation.x = Math.PI / 2; pulse.position.y = 1.1; group.add(pulse)
  group.userData.halo = halo; group.userData.basePulse = pulse; group.userData.categoryColor = accent
}

function t293d03BuildLowDetail(THREE,group,kind,materials) {
  const {concrete,dark,roof,water,cyan}=materials
  switch(kind) {
    case 'wwtp':
      box(THREE,group,'bio-tank',[5.7,1.2,3.6],[1,1.25,0],water)
      for(const z of [-2.5,2.5]) { cylinder(THREE,group,'secondary-clarifier',1.55,.5,[-4.1,1.05,z],concrete,10); cylinder(THREE,group,'clarifier-water',1.3,.07,[-4.1,1.34,z],cyan,10) }
      cylinder(THREE,group,'deodor-tower',.42,2.8,[4.8,2.2,-2.8],dark,10)
      { const beam=new THREE.Mesh(geometry(THREE,'alert-beam-low',()=>new THREE.CylinderGeometry(.12,.4,5,8,1,true)),t293d03DynamicMat(THREE,COLORS.red,{emissive:COLORS.red,transparent:true,opacity:.2,side:THREE.DoubleSide}));beam.name='alert-beam';beam.position.set(5,3.2,3.2);group.add(beam);group.userData.alertBeam=beam }
      break
    case 'waterplant':
      box(THREE,group,'sedimentation-basin',[5.2,.7,3.1],[-3.1,1,0],water)
      box(THREE,group,'clearwell',[4,.8,3],[2.3,1,0],water)
      box(THREE,group,'dosing-room',[2.7,2.2,2.4],[0,1.8,3.4],concrete)
      cylinder(THREE,group,'waterplant-beacon',.2,3.4,[5.5,2.4,3.2],cyan,10)
      break
    case 'dam':
      {const t293d03Shape=new THREE.Shape();t293d03Shape.moveTo(-1.6,0);t293d03Shape.lineTo(2.2,0);t293d03Shape.lineTo(.55,3.4);t293d03Shape.lineTo(-.55,3.4);t293d03Shape.closePath();const t293d03Dam=new THREE.Mesh(geometry(THREE,'gravity-dam:10:3.4:3.8',()=>new THREE.ExtrudeGeometry(t293d03Shape,{depth:10,steps:1,bevelEnabled:false,curveSegments:1})),concrete);t293d03Dam.name='gravity-dam';t293d03Dam.position.set(-5,.85,0);t293d03Dam.rotation.y=Math.PI/2;group.add(t293d03Dam)}
      for(const x of [-4,0,4]) box(THREE,group,'gate-pier',[.65,1.4,1],[x,4.1,0],concrete)
      box(THREE,group,'dam-bridge',[10.5,.32,1],[0,4.95,0],dark)
      break
    case 'pump':
      box(THREE,group,'pump-house',[6,3,4],[0,2.2,0],concrete)
      cylinder(THREE,group,'surge-tank',.9,2.5,[4,2,-1],water,12)
      cylinder(THREE,group,'vertical-motor',.58,1.8,[0,4.7,0],cyan,12)
      break
    case 'gate':
      box(THREE,group,'gate-bed',[10,.55,4.5],[0,.95,0],water)
      for(const x of [-4,0,4]) box(THREE,group,'gate-pier',[.8,3.8,1],[x,2.65,0],concrete)
      box(THREE,group,'gate-bridge',[11,.5,1.2],[0,4.8,0],roof)
      box(THREE,group,'gate-water-glow',[8,.08,1.2],[0,1.25,-1],cyan)
      break
    case 'rural':
      box(THREE,group,'eco-unit',[6,2.6,3],[0,2,0],t293d03Mat(THREE,COLORS.green))
      box(THREE,group,'solar-panel',[4.1,.15,2.3],[0,3.55,0],roof).rotation.z=-.25
      cylinder(THREE,group,'rural-treatment-tank',.68,1.5,[4,1.5,0],concrete,10)
      box(THREE,group,'constructed-wetland',[3,.15,2],[3.8,1.05,2],t293d03Mat(THREE,0x337d66))
      break
    case 'beacon':
      cylinder(THREE,group,'beacon-mast',.12,5,[0,3.5,0],cyan,8)
      { const beam=new THREE.Mesh(geometry(THREE,'beacon-beam-low',()=>new THREE.CylinderGeometry(.2,.5,7,8,1,true)),t293d03DynamicMat(THREE,COLORS.red,{emissive:COLORS.red,transparent:true,opacity:.35,side:THREE.DoubleSide}));beam.name='alert-beam';beam.position.y=4;group.add(beam);group.userData.alertBeam=beam }
      { const pulse=new THREE.Mesh(geometry(THREE,'beacon-pulse-low',()=>new THREE.TorusGeometry(2.8,.16,3,18)),t293d03DynamicMat(THREE,COLORS.orange,{emissive:COLORS.orange,emissiveIntensity:1}));pulse.name='alert-pulse';pulse.rotation.x=Math.PI/2;pulse.position.y=1;group.add(pulse);group.userData.pulse=pulse }
      break
    default: box(THREE,group,'landmark-body',[4,3,4],[0,2,0],concrete)
  }
}

export function buildLandmarkMesh(THREE, item = {}) {
  const group = new THREE.Group()
  group.name = `landmark-${item.kind || 'unknown'}`
  const accent = KIND_COLOR[item.kind] || COLORS.cyan
  const concrete = t293d03Mat(THREE, COLORS.concrete), dark = t293d03Mat(THREE, COLORS.concreteDark), roof = t293d03Mat(THREE, COLORS.roof, { metalness: 0.4 }), water = t293d03Mat(THREE, COLORS.water, { emissive: 0x06395f, emissiveIntensity: 0.55, transparent: true, opacity: 0.88 })
  // Storm brightness is local to this landmark; static materials remain cached.
  const cyan = (['wwtp','waterplant','gate'].includes(item.kind)?t293d03DynamicMat:t293d03Mat)(THREE, COLORS.cyan, { emissive: COLORS.cyan, emissiveIntensity: 0.9 })
  const lowDetail=item.__t293d03Lod==='low'||Boolean(item.lowGpu||item.lowEnd)
  addBase(THREE, group, accent, lowDetail)
  if(lowDetail) t293d03BuildLowDetail(THREE,group,item.kind,{concrete,dark,roof,water,cyan})
  else switch (item.kind) {
    case 'wwtp':
      box(THREE, group, 'bio-tank', [5.8,.5,3.6], [1,1.15,0], concrete)
      box(THREE, group, 'bio-tank-water', [5.3,.08,3.1], [1,1.45,0], water)
      for (const z of [-2.5, 2.5]) {
        cylinder(THREE, group, 'secondary-clarifier', 1.7, 0.55, [-4.3, 1.05, z], concrete,16)
        cylinder(THREE, group, 'clarifier-water', 1.45, 0.08, [-4.3, 1.36, z], cyan,16)
        const bridge=box(THREE,group,'clarifier-bridge',[3.4,.12,.16],[-4.3,1.55,z],dark); bridge.rotation.y=.12
        cylinder(THREE,group,'clarifier-drive',.2,.3,[-4.3,1.75,z],dark,8)
      }
      for(const x of [-1.9,.05,2,3.9]) box(THREE,group,'aao-channel',[.16,.8,3.6],[x,1.55,0],concrete)
      for(const z of [-1.8,1.8]) box(THREE,group,'bio-tank-coping',[6,.18,.18],[1,1.98,z],concrete)
      box(THREE,group,'wwtp-aeration-gallery',[6.3,.22,.65],[1,2.03,-2.25],dark)
      t293d03Pipe(THREE,group,'aeration-main',.09,5.6,[1,2.35,-2.3],cyan,'x',8)
      for(const x of [-1.4,.4,2.2,3.8]) { box(THREE,group,'aeration-column',[.13,1.15,.13],[x,1.65,-2.25],concrete); t293d03Pipe(THREE,group,'aeration-header',.06,1.1,[x,2.35,-1.8],dark,'z',8) }
      cylinder(THREE,group,'deodor-tower',.48,3.3,[4.8,2.45,-2.8],dark,16)
      cylinder(THREE,group,'deodor-cap',.58,.15,[4.8,4.18,-2.8],roof,12)
      t293d03Pipe(THREE,group,'deodor-inlet',.13,1.5,[4.8,1.4,-1.8],dark,'z',8)
      t293d03Railing(THREE,group,'clarifier-railing',{x:-4.3,z:-2.5,width:3.5,material:cyan,posts:5})
      {const beam=new THREE.Mesh(geometry(THREE,'alert-beam-geometry',()=>new THREE.CylinderGeometry(.12,.46,6,16,1,true)),t293d03DynamicMat(THREE,COLORS.red,{emissive:COLORS.red,emissiveIntensity:1,transparent:true,opacity:.32,side:THREE.DoubleSide}));beam.name='alert-beam';beam.position.set(5,3.6,3.2);group.add(beam);group.userData.alertBeam=beam}
      break
    case 'waterplant':
      box(THREE, group, 'sedimentation-basin', [5.4, 0.75, 3.2], [-3.3, 0.95, 0], water)
      box(THREE, group, 'clearwell', [4.1, 0.85, 3.2], [2.3, 1, 0], water)
      for(const x of [-1.5,5.2]){cylinder(THREE,group,'clear-water-tank',1.25,.55,[x,1.15,-3.2],concrete,12);cylinder(THREE,group,'clear-water-surface',1.08,.07,[x,1.47,-3.2],water,12)}
      box(THREE, group, 'dosing-room', [3, 2.5, 2.5], [0, 1.95, 3.4], concrete)
      box(THREE, group, 'dosing-roof', [3.3, 0.35, 2.8], [0, 3.35, 3.4], roof)
      box(THREE,group,'dosing-window-band',[2.5,.55,.07],[0,2.4,4.69],cyan)
      for(const x of [-.85,.85]) cylinder(THREE,group,'dosing-reagent-tank',.3,.9,[x,3.98,3.4],dark,8)
      box(THREE,group,'v-filter-gallery',[5.1,.22,.45],[-3.4,1.78,-1.55],concrete)
      for(const x of [-5,-3.4,-1.8]) {
        box(THREE,group,'v-filter-rib',[.12,.65,2.2],[x-.72,1.8,0],concrete)
        for(const side of [-1,1]) box(THREE,group,'v-filter-slope',[.65,.08,2.1],[x+side*.3,1.65,0],dark).rotation.z=side*.28
        box(THREE,group,'v-filter-channel',[.25,.08,2.1],[x,1.6,0],cyan)
      }
      t293d03Railing(THREE,group,'v-filter-railing',{x:-3.4,z:-1.3,width:4.2,material:cyan,posts:5})
      box(THREE,group,'clearwell-cover',[4.5,.12,3.5],[2.3,1.48,0],dark)
      for(const x of [1.4,3.2]) {box(THREE,group,'clearwell-hatch',[.6,.08,.6],[x,1.6,0],concrete);t293d03Pipe(THREE,group,'clearwell-vent',.08,.6,[x,1.85,-1],concrete,'y',8)}
      cylinder(THREE,group,'waterplant-beacon',.24,4.2,[5.7,2.8,3.4],cyan,16)
      break
    case 'dam':
      { const t293d03DamGeometry=geometry(THREE,'gravity-dam:10:3.4:3.8',()=>{const shape=new THREE.Shape();shape.moveTo(-1.6,0);shape.lineTo(2.2,0);shape.lineTo(.55,3.4);shape.lineTo(-.55,3.4);shape.closePath();return new THREE.ExtrudeGeometry(shape,{depth:10,steps:1,bevelEnabled:false,curveSegments:1})}); const mesh = new THREE.Mesh(t293d03DamGeometry, concrete); mesh.name = 'gravity-dam'; mesh.position.set(-5,.85,0); mesh.rotation.y = Math.PI / 2; group.add(mesh) }
      box(THREE, group, 'upstream-water', [12,2.5,3.2], [0,2.1,3.2], water)
      box(THREE,group,'spillway-channel',[2.4,.12,3.7],[0,2.4,-1.4],cyan).rotation.x=-1.12
      box(THREE,group,'dam-stilling-basin',[4,.08,2.6],[0,.98,-3.7],water)
      box(THREE, group, 'dam-bridge', [11, 0.35, 1.1], [0, 4.25, 0], dark)
      for (const x of [-4, 0, 4]) box(THREE, group, 'gate-pier', [0.65, 1.3, 1], [x, 3.55, 0], concrete)
      for(const x of [-4,0,4]) { box(THREE,group,'dam-hoist-frame',[.22,2.4,.22],[x,5.3,0],dark); box(THREE,group,'dam-hoist-head',[1,.24,.55],[x,6.5,0],roof) }
      t293d03Railing(THREE,group,'dam-bridge-railing',{x:0,z:-.65,width:9.4,y:4.58,material:cyan,posts:7})
      break
    case 'pump':
      // Cutaway hall exposes the pump/motor axes at floor level under the roof truss.
      box(THREE, group, 'pump-house', [6.2,.35,4.5], [0,1.05,0], concrete)
      box(THREE,group,'pump-back-wall',[6.2,3,.2],[0,2.7,-2.15],concrete)
      box(THREE,group,'pump-window-band',[5.5,.65,.08],[0,3.1,-2.02],cyan)
      box(THREE, group, 'pump-roof', [6.6,.24,1.8], [0,4.2,-1.5], roof)
      for(const x of [-3,3]) box(THREE,group,'pump-hall-column',[.22,3,.22],[x,2.7,1.9],concrete)
      for(const z of [-1.7,1.7]) box(THREE,group,'pump-roof-truss',[6.2,.18,.15],[0,4.15,z],dark)
      cylinder(THREE,group,'surge-tank',1.05,2.8,[4.5,2.5,-1.5],water,12)
      for(const x of [-1.65,1.65]) {
        cylinder(THREE,group,'pump-pedestal',.55,.35,[x,1.4,.2],dark,10)
        cylinder(THREE,group,'vertical-motor',.46,1.1,[x,2.12,.2],cyan,12)
        t293d03Pipe(THREE,group,'pump-discharge',.15,2.5,[x,1.7,1.2],dark,'z',8)
        cylinder(THREE,group,'pump-motor-cap',.5,.1,[x,2.73,.2],dark,10)
      }
      t293d03Pipe(THREE,group,'pump-common-header',.23,5,[0,1.7,2.45],cyan,'x',10)
      t293d03Railing(THREE,group,'pump-platform',{x:0,z:2.8,width:5.2,y:2.2,material:dark,posts:5})
      break
    case 'gate':
      box(THREE, group, 'gate-bed', [10, 0.55, 4.5], [0, 0.95, 0], water)
      for (const x of [-4, 0, 4]) box(THREE, group, 'gate-pier', [0.8, 4, 1], [x, 2.75, 0], concrete)
      box(THREE, group, 'gate-bridge', [11, 0.55, 1.3], [0, 4.9, 0], roof)
      box(THREE,group,'hoist-beam',[10.5,.28,.4],[0,5.45,-.1],t293d03Mat(THREE,COLORS.red,{emissive:COLORS.red,emissiveIntensity:.45}))
      box(THREE,group,'gate-water-glow',[9,.08,1.4],[0,1.25,-1.2],cyan)
      for (const x of [-2, 2]) {
        box(THREE, group, 'gate-leaf', [3.15, 2.3, 0.18], [x, 2.5, 0.1], dark)
        t293d03Pipe(THREE,group,'gate-hoist-spindle',.055,2.4,[x,4.7,.1],concrete,'y',8)
        for(const z of [1.8,2.5,3.2]) box(THREE,group,'gate-leaf-stiffener',[3,.1,.12],[x,z,.24],roof)
      }
      for(const x of [-4,0,4]) { box(THREE,group,'gate-hoist-frame',[.22,2.2,.22],[x,6.1,0],dark); box(THREE,group,'gate-hoist-cap',[1.2,.22,.55],[x,7.2,0],roof) }
      box(THREE,group,'gate-hoist-crossbeam',[9,.18,.6],[0,7.18,0],dark)
      for(const x of [-2,2]) box(THREE,group,'gate-hoist-winch',[.8,.42,.55],[x,7.5,0],roof)
      t293d03Railing(THREE,group,'gate-bridge-railing',{x:0,z:-.65,width:9.5,y:5.25,material:cyan,posts:7})
      break
    case 'rural':
      box(THREE, group, 'eco-unit', [6, 2.7, 3.2], [0, 2.05, 0], t293d03Mat(THREE, COLORS.green))
      box(THREE, group, 'eco-window', [3.8, 0.8, 0.08], [0, 2.25, 1.66], cyan)
      for(const x of [-2.7,2.7]) box(THREE,group,'eco-access-door',[.55,1.8,.08],[x,1.85,1.66],dark)
      for(const z of [-1.45,1.45]) box(THREE,group,'eco-skid-rail',[6.3,.15,.12],[0,.78,z],dark)
      { const panel = new THREE.Mesh(geometry(THREE,'box:solar-panel:4.1:0.18:2.4',()=>new THREE.BoxGeometry(4.1,0.18,2.4)), roof); panel.name = 'solar-panel'; panel.position.set(0.1, 4.1, -0.2); panel.rotation.z = -0.25; group.add(panel) }
      cylinder(THREE,group,'rural-treatment-tank',.72,1.6,[4,1.5,0],concrete,18)
      box(THREE,group,'constructed-wetland',[3.2,.16,2.2],[3.8,1.04,2.2],t293d03Mat(THREE,0x337d66,{roughness:.8}))
      for(let x=-1.4;x<=1.4;x+=1.4) box(THREE,group,'wetland-cell',[.9,.12,1.1],[3.8+x,1.18,2.2],t293d03Mat(THREE,0x53b887,{roughness:.9}))
      for(const x of [2.5,3.8,5.1]) for(const z of [1.8,2.6]) box(THREE,group,'wetland-reeds',[.08,.6,.08],[x,1.5,z],t293d03Mat(THREE,0x75ac59))
      for(const x of [-1.4,1.4]) box(THREE,group,'solar-support',[.08,.65,.08],[x,3.68,-.3],dark)
      for(const x of [-1.25,0,1.25]) {const t293d03Rib=box(THREE,group,'solar-rib',[.04,.025,2.3],[x,4.22-x*.25,-.2],cyan);t293d03Rib.rotation.z=-.25}
      break
    case 'beacon':
      cylinder(THREE,group,'beacon-mast',.14,5,[0,3.5,0],dark,10)
      cylinder(THREE,group,'beacon-sensor-cap',.42,.25,[0,6.13,0],concrete,10)
      box(THREE,group,'beacon-rtu',[.65,.9,.4],[.4,2.8,0],concrete)
      box(THREE,group,'beacon-solar-bracket',[1.3,.1,.75],[.7,4.3,0],roof).rotation.z=-.3
      { const beam = new THREE.Mesh(geometry(THREE,'beacon-beam',()=>new THREE.CylinderGeometry(0.22, 0.65, 8, 12, 1, true)), t293d03DynamicMat(THREE, COLORS.red, { color: COLORS.red, emissive: COLORS.red, emissiveIntensity: 0.8, transparent: true, opacity: 0.42, side: THREE.DoubleSide })); beam.name = 'alert-beam'; beam.position.y = 4.8; group.add(beam)
        group.userData.alertBeam=beam
        const pulse = new THREE.Mesh(geometry(THREE,'beacon-pulse',()=>new THREE.TorusGeometry(2.8, 0.18, 4, 28)), t293d03DynamicMat(THREE, COLORS.orange, { emissive: COLORS.orange, emissiveIntensity: 1 })); pulse.name = 'alert-pulse'; pulse.rotation.x = Math.PI / 2; pulse.position.y = 1; group.add(pulse); group.userData.pulse = pulse }
      break
    default:
      box(THREE, group, 'landmark-body', [4, 3, 4], [0, 2, 0], concrete)
  }
  group.userData.materials = [concrete, dark, roof, water, cyan]
  group.userData.isAlert = alertState(item.state)
  group.userData.item = item
  group.userData.t293d03Lod=lowDetail?'low':'high'
  t293d03BatchRepeated(THREE,group)
  t293d03OwnResources(group)
  return group
}

export function updateLandmarkMesh(THREE, mesh, item = {}, t = 0) {
  if (!mesh) return mesh
  const alert = alertState(item.state)
  const hue = alert ? (String(item.state).toLowerCase().includes('fault') || String(item.state).includes('故障') ? COLORS.red : COLORS.orange) : mesh.userData.categoryColor || COLORS.cyan
  const halo = mesh.userData.halo
  if (halo) { halo.material.color.setHex(hue); halo.material.emissive.setHex(hue); halo.material.emissiveIntensity = alert ? 0.65 + 0.6 * (0.5 + 0.5 * Math.sin(t * 0.006)) : 0.5 }
  const basePulse = mesh.userData.basePulse
  if (basePulse) { const wave = 0.5 + 0.5 * Math.sin(t * 0.004); basePulse.scale.setScalar(0.94 + wave * 0.12); basePulse.material.opacity = alert ? 0.48 + wave * 0.38 : 0.28 + wave * 0.22; basePulse.material.emissiveIntensity = alert ? 0.85 + wave * 0.7 : 0.45 + wave * 0.25 }
  const pulse = mesh.userData.pulse
  if (pulse) { const s = 0.8 + 0.3 * (0.5 + 0.5 * Math.sin(t * 0.006)); pulse.scale.setScalar(s); pulse.material.opacity = 0.35 + 0.45 * (0.5 + 0.5 * Math.sin(t * 0.006)) }
  mesh.userData.isAlert = alert
  const beam=mesh.userData.alertBeam; if(beam){beam.material.opacity=alert ? .58 : .2;beam.material.emissiveIntensity=alert ? 1.7 : .5}
  mesh.userData.item = item
  return mesh
}
