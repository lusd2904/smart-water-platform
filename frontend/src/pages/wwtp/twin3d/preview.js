// 模型预览（仅开发自测用）：/twin-preview.html?type=<type>&view=iso|front|top|side&status=run|idle|fault|maint
import * as THREE from 'three'
import { OrbitControls } from 'three/examples/jsm/controls/OrbitControls.js'
import { P, LOOK } from './core/palette.js'
import { buildCctv, aimCctv, POLE_H } from './core/cctv.js'
const mods = import.meta.glob('./models/*.js')
const q = new URLSearchParams(location.search)
const type = q.get('type') || 'clarifier', view = q.get('view') || 'iso', status = q.get('status') || 'run'
// mock 摄像头（T23-T）：?type=cctv 单看摄像头模型；任意模型加 &cams=1 在包围盒四个外角布 mock 摄像头（在线 / 待处理 / 离线 / 枪机）
const camQ = q.get('cams') === '1'
const MOCK_CAMS = [{ kind: 'dome', online: true, pending: false }, { kind: 'dome', online: true, pending: true }, { kind: 'dome', online: false, pending: false }, { kind: 'bullet', online: true, pending: false }]
const camObjs = []
function addMockCams(box) {
  const c = box.getCenter(new THREE.Vector3()); c.y = box.max.y * 0.35
  const C4 = [[1, 1], [-1, 1], [1, -1], [-1, -1]]
  MOCK_CAMS.forEach((m, i) => {
    const o = buildCctv(m), [sx, sz] = C4[i]
    o.position.set((sx > 0 ? box.max.x : box.min.x) + sx * 2.4, 0, (sz > 0 ? box.max.z : box.min.z) + sz * 2.4)
    aimCctv(o, c); if (i === 0) o.userData.setState({ hover: true }); scene.add(o); camObjs.push(o)
  })
}
const cctvMock = {
  meta: { name: '摄像头（mock）' },
  build: () => {
    const g = new THREE.Group()
    MOCK_CAMS.forEach((m, i) => { const o = buildCctv(m), x = (i - 1.5) * 5; o.position.set(x, 0, 0); aimCctv(o, new THREE.Vector3(x, 0, 20)); if (i === 0) o.userData.setState({ hover: true }); g.add(o); camObjs.push(o) })
    return g
  },
}
const renderer = new THREE.WebGLRenderer({ antialias: true, preserveDrawingBuffer: true })
renderer.setPixelRatio(1); renderer.setSize(innerWidth, innerHeight); renderer.shadowMap.enabled = true
renderer.outputColorSpace = THREE.SRGBColorSpace; renderer.toneMapping = THREE.ACESFilmicToneMapping; renderer.toneMappingExposure = LOOK.exposure
document.body.appendChild(renderer.domElement)
const scene = new THREE.Scene(); scene.background = new THREE.Color(P.bg)
scene.add(new THREE.HemisphereLight(P.hemiSky, P.hemiGround, LOOK.hemi + 0.3))
const sun = new THREE.DirectionalLight(P.sun, LOOK.sun + 0.2); sun.position.set(30, 50, 20); sun.castShadow = true
sun.shadow.mapSize.set(2048, 2048); Object.assign(sun.shadow.camera, { left: -60, right: 60, top: 60, bottom: -60, far: 200 }); scene.add(sun)
const ground = new THREE.Mesh(new THREE.PlaneGeometry(400, 400), new THREE.MeshStandardMaterial({ color: P.ground, roughness: 0.95 }))
ground.rotation.x = -Math.PI / 2; ground.receiveShadow = true; scene.add(ground)
const camera = new THREE.PerspectiveCamera(40, innerWidth / innerHeight, 0.05, 2000)
const ctl = new OrbitControls(camera, renderer.domElement)
const info = document.getElementById('info')
let group, t0 = performance.now()
const load = type === 'cctv' ? () => Promise.resolve(cctvMock) : mods[`./models/${type}.js`]
if (!load) { info.textContent = '未找到模型 ' + type + '，可选：' + Object.keys(mods).join(', ') }
else load().then(m => {
  group = m.build({ id: type, name: m.meta?.name || type, status, code: 'DEMO-01' })
  scene.add(group)
  const box = type === 'cctv' ? new THREE.Box3() : new THREE.Box3().setFromObject(group)
  if (camQ && type !== 'cctv') addMockCams(box.clone())
  // 摄像头只按立杆位置 + 杆高计入取景（视场锥 / 拾取盒不参与）
  camObjs.forEach(o => { const v = o.getWorldPosition(new THREE.Vector3()); box.expandByPoint(v); box.expandByPoint(v.clone().setY(POLE_H * 1.1)) })
  const size = box.getSize(new THREE.Vector3()), c = box.getCenter(new THREE.Vector3())
  const r = Math.max(size.x, size.y, size.z) * 1.15
  const dirs = { iso: [1, 0.8, 1.1], front: [0, 0.25, 1], top: [0.001, 1, 0.001], side: [1, 0.25, 0] }
  const d = new THREE.Vector3(...(dirs[view] || dirs.iso)).normalize()
  camera.position.copy(c).addScaledVector(d, r * 1.25); ctl.target.copy(c); ctl.update()
  let meshes = 0; group.traverse(o => { if (o.isMesh) meshes++ })
  info.textContent = `${m.meta?.name || type} · ${size.x.toFixed(1)}×${size.z.toFixed(1)}×${size.y.toFixed(1)}m · meshes ${meshes}`
  window.__ready = { meshes, size: [size.x, size.y, size.z] }
}).catch(e => { info.textContent = '加载失败 ' + e.message; window.__err = String(e) })
function loop() {
  const t = (performance.now() - t0) / 1000
  group?.userData?.animate?.(t, 1 / 60, status)
  camObjs.forEach(o => o.userData.update(t))
  ctl.update(); renderer.render(scene, camera); requestAnimationFrame(loop)
}
loop()
addEventListener('resize', () => { renderer.setSize(innerWidth, innerHeight); camera.aspect = innerWidth / innerHeight; camera.updateProjectionMatrix() })
