import React, { useEffect, useMemo, useRef, useState } from 'react'
import * as THREE from 'three'
import { OrbitControls } from 'three/examples/jsm/controls/OrbitControls.js'
import './safety3d.css'

const colorFor = p => p?.exceeded ? 0xff604d : 0x48dfcf
const mat = (color, opacity) => new THREE.MeshStandardMaterial({ color, roughness: .65, metalness: .08, transparent: opacity < 1, opacity, depthWrite: opacity >= 1, side: THREE.DoubleSide })

function buildStructure(scene, gate) {
  const root = new THREE.Group(), shellMat = mat(0xa6b7c6, .48), stone = mat(0x617589, 1), core = mat(0xc8aa78, 1)
  shellMat.userData.shell = true
  const add = (geo, material, x, y, z) => { const o = new THREE.Mesh(geo, material); o.position.set(x, y, z); o.castShadow = true; o.receiveShadow = true; root.add(o); return o }
  add(new THREE.BoxGeometry(15, 1.7, 8), stone, 0, -1.2, 0)
  add(new THREE.BoxGeometry(15, .35, 4), mat(0x1884ad, .58), 0, 1.35, -3.1)
  if (gate) {
    for (let i = -2; i <= 2; i++) {
      add(new THREE.BoxGeometry(.62, 4.3, 4.6), shellMat, i * 1.8, .9, 0)
      add(new THREE.BoxGeometry(1.35, .14, .18), mat(0xd1e2ec, 1), i * 1.8, 1.25, -2.25)
      add(new THREE.BoxGeometry(1.4, .18, .24), mat(0x43c6d0, 1), i * 1.8, 2, -2.25)
    }
    add(new THREE.BoxGeometry(12, .65, 5.4), shellMat, 0, -.75, 0)
  } else {
    const s = new THREE.Shape(); s.moveTo(-6, -.55); s.lineTo(6, -.55); s.lineTo(3.3, 3.1); s.lineTo(-3.3, 3.1); s.closePath()
    const geo = new THREE.ExtrudeGeometry(s, { depth: 5.5, bevelEnabled: false }); geo.translate(0, 0, -2.75); geo.computeVertexNormals()
    const body = new THREE.Mesh(geo, shellMat); body.userData.shell = true; body.castShadow = true; root.add(body)
    add(new THREE.BoxGeometry(2, 3, .55), core, 0, 1, 0)
    add(new THREE.BoxGeometry(8, .28, .48), mat(0x43c6d0, 1), 0, -.1, .2)
    for (let z = -1.6; z <= 1.7; z += 1.1) add(new THREE.BoxGeometry(.08, .72, .08), mat(0x65cbd5, 1), 0, -.62, z)
    add(new THREE.BoxGeometry(2.5, .8, 1.25), stone, 6, -.6, .45)
    add(new THREE.BoxGeometry(12, .16, .2), stone, 0, 2.5, 2.7)
  }
  add(new THREE.BoxGeometry(7.4, .8, .8), mat(0x14293a, 1), 0, -.38, .8)
  scene.add(root); return root
}

function pointPosition(pt, i, n) {
  const t = n > 1 ? i / (n - 1) : .5, k = String(pt.kind || '')
  if (k.includes('渗压')) return [-.8 + (i % 3) * .48, -.05 + (i % 2) * .38, -1.8 + 3.6 * t]
  if (k.includes('变形') || k.includes('位移')) return [-5 + 10 * t, 2.68 - Math.abs(-5 + 10 * t) * .2, i % 2 ? 2.85 : -2.85]
  if (k.includes('渗流')) return [6 + (i % 2) * .3, -.1 + (i % 3) * .25, -1.5 + 3 * t]
  return [-4.2 + 8.4 * t, 1.35 + (i % 3) * .43, i % 2 ? 2.4 : -2.4]
}

export default function DamSafety3D({ project, safetyPoints = [], selectedPointId, onPickPoint }) {
  const host = useRef(null), sensorRefs = useRef(new Map()), [view, setView] = useState('all'), [opacity, setOpacity] = useState(.48), [section, setSection] = useState(false)
  const onPickRef = useRef(onPickPoint); onPickRef.current = onPickPoint
  const gate = /闸/.test(project?.kind || ''), points = useMemo(() => Array.isArray(safetyPoints) ? safetyPoints.slice(0, 28) : [], [safetyPoints])
  useEffect(() => {
    const el = host.current; if (!el) return
    const scene = new THREE.Scene(); scene.background = new THREE.Color(0x06111f); scene.fog = new THREE.Fog(0x06111f, 22, 48)
    const camera = new THREE.PerspectiveCamera(42, 1, .1, 100); camera.position.set(12, 9, 15)
    const renderer = new THREE.WebGLRenderer({ antialias: true }); renderer.setPixelRatio(Math.min(devicePixelRatio || 1, 2)); renderer.outputColorSpace = THREE.SRGBColorSpace; renderer.domElement.className = 's3d-canvas'; el.prepend(renderer.domElement)
    scene.add(new THREE.HemisphereLight(0xc2e7ff, 0x1a2b3b, 1.8)); const sun = new THREE.DirectionalLight(0xe9f7ff, 2); sun.position.set(7, 12, 9); scene.add(sun)
    const grid = new THREE.GridHelper(30, 30, 0x28647e, 0x18394e); grid.position.y = -1.34; scene.add(grid); buildStructure(scene, gate)
    const controls = new OrbitControls(camera, renderer.domElement); controls.enableDamping = true; controls.target.set(0, .5, 0)
    const ray = new THREE.Raycaster(), pointer = new THREE.Vector2(), clickable = []
    const resize = () => { const w = el.clientWidth || 640, h = el.clientHeight || 420; renderer.setSize(w, h, false); camera.aspect = w / h; camera.updateProjectionMatrix() }
    const observer = new ResizeObserver(resize); observer.observe(el); resize()
    const click = e => { const r = renderer.domElement.getBoundingClientRect(); pointer.set((e.clientX-r.left)/r.width*2-1, -((e.clientY-r.top)/r.height*2-1)); ray.setFromCamera(pointer, camera); const p = ray.intersectObjects(clickable, true)[0]?.object?.userData.point; if (p) onPickRef.current?.(p.id) }
    renderer.domElement.addEventListener('click', click)
    let raf; const animate = () => { raf = requestAnimationFrame(animate); controls.update(); const t = performance.now() * .002; sensorRefs.current.forEach(v => { if (v.halo) { const pulse = 1 + Math.sin(t * 2.4) * .12; v.halo.scale.setScalar(pulse); v.halo.material.opacity = .25 + (Math.sin(t * 2.4) + 1) * .15 } }); renderer.render(scene, camera) }; animate()
    el.__dam3d = { scene, camera, controls, renderer, clickable, observer, resize, click, raf }
    return () => { cancelAnimationFrame(raf); observer.disconnect(); renderer.domElement.removeEventListener('click', click); controls.dispose(); scene.traverse(o => { o.geometry?.dispose(); if (o.material) (Array.isArray(o.material) ? o.material : [o.material]).forEach(m => m.dispose()) }); renderer.dispose(); renderer.domElement.remove(); delete el.__dam3d; sensorRefs.current.clear() }
  }, [gate])
  useEffect(() => {
    const ctx = host.current?.__dam3d; if (!ctx) return
    ctx.clickable.length = 0; sensorRefs.current.clear()
    for (const child of [...ctx.scene.children]) if (child.userData.sensor) { ctx.scene.remove(child); child.traverse(o => { o.geometry?.dispose(); o.material?.dispose() }) }
    points.forEach((pt, i) => {
      const [x,y,z] = pointPosition(pt,i,points.length), c = colorFor(pt), group = new THREE.Group(); group.userData.sensor = true; group.position.set(x,y,z)
      const material = new THREE.MeshStandardMaterial({ color:c, emissive:c, emissiveIntensity:pt.exceeded ? 1.2 : .5 })
      const pole = new THREE.Mesh(new THREE.CylinderGeometry(.055,.11,.62,10), material); pole.position.y=.31; pole.userData.point=pt; group.add(pole)
      const head = new THREE.Mesh(new THREE.SphereGeometry(.14,14,10), material.clone()); head.position.y=.69; head.userData.point=pt; group.add(head)
      let halo = null; if (pt.exceeded) { halo = new THREE.Mesh(new THREE.TorusGeometry(.28,.025,8,32), new THREE.MeshBasicMaterial({ color:c, transparent:true, opacity:.38 })); halo.position.y=.68; halo.userData.point=pt; group.add(halo); ctx.clickable.push(halo) }
      ctx.scene.add(group); ctx.clickable.push(pole,head); sensorRefs.current.set(String(pt.id), { group, halo })
    })
    ctx.scene.traverse(o => { if (o.userData?.shell && o.material) { o.material.opacity=opacity; o.material.transparent=true; o.material.depthWrite=false; o.material.clippingPlanes=section ? [new THREE.Plane(new THREE.Vector3(1,0,0),.5)] : []; o.material.needsUpdate=true } })
    ctx.renderer.localClippingEnabled=section; ctx.renderer.render(ctx.scene,ctx.camera)
  }, [points, opacity, section, gate])
  useEffect(() => { const c=host.current?.__dam3d; if(!c)return; const poses={all:[12,9,15,0,.5,0],crest:[8,7,10,0,1.5,0],base:[7,3.8,8,0,-.35,.5]},p=poses[view]; c.camera.position.set(...p.slice(0,3)); c.controls.target.set(...p.slice(3)); c.controls.update() },[view,gate])
  const selected = points.find(p => String(p.id) === String(selectedPointId))
  return <div className="s3d-card dam-safety-3d"><div className="s3d-toolbar"><div><b>{gate?'大型水闸枢纽':'大坝工程'} X 光监测场</b><span>{project?.name || '当前工程'} · {project?.safetyClass ? '安全类别 '+project.safetyClass : '安全监测'}</span></div><div className="s3d-actions">{[['all','工程X光全景'],['crest','坝顶位移区'],['base','坝基渗压廊道']].map(([v,l])=><button key={v} className={view===v?'active':''} onClick={()=>setView(v)}>{l}</button>)}</div></div>
    <div className="s3d-stage" ref={host}><div className="s3d-hud"><span>{points.length} 个测点</span><span>{points.filter(p=>p.exceeded).length} 个超限</span></div><div className="s3d-controls"><label>外壳透明度<input type="range" min=".18" max=".82" step=".02" value={opacity} onChange={e=>setOpacity(+e.target.value)}/></label><button className={section?'active':''} onClick={()=>setSection(v=>!v)}>{section?'关闭截面剖切':'开启截面剖切'}</button></div><div className="s3d-legend"><i className="normal"/>正常 <i className="alarm"/>超限 · 点击测点联动曲线</div></div>
    <div className="s3d-selected">{selected?<><b>{selected.name}</b><span>{selected.kind} · {selected.value ?? '--'} {selected.unit||''} / 限值 {selected.limit ?? '--'} {selected.unit||''}</span></>:<span>选择三维测点查看实时监测值</span>}</div></div>
}
