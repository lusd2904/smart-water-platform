import * as THREE from 'three'
import { OrbitControls } from 'three/examples/jsm/controls/OrbitControls.js'
import { P, LOOK } from './wwtp/twin3d/core/palette.js'

const modules = import.meta.glob([
  './supply/twin3d/models/*.js',
  './supply/sec3d/sec_*.js',
  './supply/rural3d/rural_station_model.js',
  './drainage/pump3d/models/*.js',
  './hydro/dam3d/models/*.js',
  './hydro/levee3d/hyd_*.js',
  './hydro/gate3d/hyd_*.js',
  './rural/rural3d/rural_wwtp_model.js',
])

const query = new URLSearchParams(location.search)
const views = { iso: [1, 0.82, 1.1], front: [0, 0.2, 1], top: [0.001, 1, 0.001], side: [1, 0.2, 0] }
const viewLabels = { iso: '等轴', front: '正视', top: '俯视', side: '侧视' }
const statuses = { run: '运行', fault: '故障', alarm: '告警' }
const initialView = views[query.get('view')] ? query.get('view') : 'iso'
const initialStatus = Object.hasOwn(statuses, query.get('status')) ? query.get('status') : 'run'
const initialShell = THREE.MathUtils.clamp(Number(query.get('shell') ?? 0.35) || 0.35, 0.05, 1)
const allKeys = Object.keys(modules).map(path => path.replace(/^\.\//, '').replace(/\.js$/, ''))
const byKey = new Map()
allKeys.forEach(key => { byKey.set(key, key); byKey.set(key.split('/').pop(), key) })
const requestedModel = query.get('model')
const selectedKey = byKey.get(requestedModel) || allKeys[0]

const renderer = new THREE.WebGLRenderer({ antialias: true, preserveDrawingBuffer: true })
renderer.setPixelRatio(Math.min(devicePixelRatio || 1, 2)); renderer.setSize(innerWidth, innerHeight)
renderer.shadowMap.enabled = true; renderer.shadowMap.type = THREE.PCFSoftShadowMap
renderer.outputColorSpace = THREE.SRGBColorSpace; renderer.toneMapping = THREE.ACESFilmicToneMapping; renderer.toneMappingExposure = LOOK.exposure
document.body.appendChild(renderer.domElement)
const scene = new THREE.Scene(); scene.background = new THREE.Color(P.bg)
scene.add(new THREE.HemisphereLight(P.hemiSky, P.hemiGround, LOOK.hemi))
const sun = new THREE.DirectionalLight(P.sun, LOOK.sun); sun.position.set(35, 55, 28); sun.castShadow = true; sun.shadow.mapSize.set(2048, 2048)
Object.assign(sun.shadow.camera, { left: -90, right: 90, top: 90, bottom: -90, near: 0.1, far: 260 }); scene.add(sun)
const ground = new THREE.Mesh(new THREE.PlaneGeometry(500, 500), new THREE.MeshStandardMaterial({ color: P.ground, roughness: 0.96 }))
ground.rotation.x = -Math.PI / 2; ground.receiveShadow = true; scene.add(ground)
const grid = new THREE.GridHelper(220, 44, 0x31506f, 0x18324d); grid.position.y = 0.012; grid.material.transparent = true; grid.material.opacity = 0.28; scene.add(grid)
const camera = new THREE.PerspectiveCamera(40, innerWidth / innerHeight, 0.05, 3000)
const controls = new OrbitControls(camera, renderer.domElement); controls.enableDamping = true; controls.dampingFactor = 0.08

const hud = document.createElement('div')
hud.style.cssText = 'position:fixed;z-index:3;left:14px;right:14px;top:14px;display:flex;align-items:center;gap:8px;flex-wrap:wrap;padding:9px 11px;color:#d8efff;background:rgba(4,15,31,.78);border:1px solid rgba(125,211,252,.24);border-radius:8px;backdrop-filter:blur(8px);font:12px/1.35 system-ui,sans-serif;user-select:none'
document.body.appendChild(hud)
function label(text, control) { const wrap = document.createElement('label'); wrap.style.cssText = 'display:inline-flex;align-items:center;gap:5px'; wrap.append(text, control); return wrap }
const select = document.createElement('select'); select.style.cssText = 'max-width:310px;background:#0b2038;color:#d8efff;border:1px solid #315977;border-radius:4px;padding:3px 5px'
allKeys.forEach(key => { const option = document.createElement('option'); option.value = key; option.textContent = key.split('/').pop(); option.title = key; select.appendChild(option) })
if (selectedKey) select.value = selectedKey
const viewWrap = document.createElement('span'); viewWrap.style.cssText = 'display:inline-flex;gap:3px'
const viewButtons = {}
Object.keys(viewLabels).forEach(key => { const button = document.createElement('button'); button.type = 'button'; button.textContent = viewLabels[key]; button.dataset.view = key; button.style.cssText = 'background:#102e49;color:#bfe8ff;border:1px solid #315977;border-radius:4px;padding:3px 7px;cursor:pointer'; viewWrap.appendChild(button); viewButtons[key] = button })
const statusWrap = document.createElement('span'); statusWrap.style.cssText = 'display:inline-flex;gap:3px'
const statusButtons = {}
Object.keys(statuses).forEach(key => { const button = document.createElement('button'); button.type = 'button'; button.textContent = statuses[key]; button.dataset.status = key; button.style.cssText = 'background:#102e49;color:#bfe8ff;border:1px solid #315977;border-radius:4px;padding:3px 7px;cursor:pointer'; statusWrap.appendChild(button); statusButtons[key] = button })
const roof = document.createElement('input'); roof.type = 'checkbox'; roof.checked = query.get('roof') !== '0'
const shell = document.createElement('input'); shell.type = 'range'; shell.min = '0.05'; shell.max = '1'; shell.step = '0.01'; shell.value = String(initialShell); shell.style.width = '90px'
const pause = document.createElement('input'); pause.type = 'checkbox'
const stats = document.createElement('span'); stats.style.cssText = 'margin-left:auto;color:#8eb7d2;white-space:nowrap'
hud.append(label('模型', select), viewWrap, statusWrap, label('去顶', roof), label('外壳', shell), label('暂停', pause), stats)

let group = null, currentModule = null, currentView = initialView, currentStatus = initialStatus
let animationPaused = false, frameHandle = 0, lastTime = performance.now(), disposed = false, pendingReady = null

function modelState(meta) {
  const status = currentStatus === 'alarm' ? 'fault' : currentStatus
  const rural = /rural_station|rural_wwtp/.test(meta?.type || '')
  return { status: rural && status === 'run' ? 'running' : status, rawStatus: currentStatus, running: currentStatus === 'run' }
}
function setMarkedVisibility(root, key, visible) { root?.traverse(object => { if (object.userData?.[key]) object.visible = visible }) }
function setShellOpacity(root, value) {
  root?.traverse(object => {
    if (!object.userData?.shell || !object.material) return
    const list = Array.isArray(object.material) ? object.material : [object.material]
    list.forEach(material => { material.transparent = true; material.opacity = value; material.depthWrite = value >= 0.98; material.needsUpdate = true })
  })
  root?.userData?.setShellOpacity?.(value)
}
function updateButtons() {
  Object.entries(viewButtons).forEach(([key, button]) => { button.style.background = key === currentView ? '#17618b' : '#102e49' })
  Object.entries(statusButtons).forEach(([key, button]) => { button.style.background = key === currentStatus ? (key === 'run' ? '#176b58' : '#7b3b45') : '#102e49' })
}
function disposeObject(root) {
  if (!root) return
  const geometries = new Set(), materials = new Set(), textures = new Set()
  root.traverse(object => {
    if (object.geometry) geometries.add(object.geometry)
    const list = Array.isArray(object.material) ? object.material : object.material ? [object.material] : []
    list.forEach(material => { materials.add(material); Object.values(material).forEach(value => { if (value?.isTexture) textures.add(value) }) })
  })
  geometries.forEach(item => item.dispose()); textures.forEach(item => item.dispose()); materials.forEach(item => item.dispose()); scene.remove(root)
}
function fitCamera(root) {
  const box = new THREE.Box3().setFromObject(root)
  if (box.isEmpty()) throw new Error('模型包围盒为空')
  const size = box.getSize(new THREE.Vector3()), center = box.getCenter(new THREE.Vector3())
  const radius = Math.max(size.x, size.y, size.z, 1) * 1.35
  camera.position.copy(center).addScaledVector(new THREE.Vector3(...(views[currentView] || views.iso)).normalize(), radius * 1.45)
  camera.near = Math.max(0.02, radius / 500); camera.far = Math.max(2000, radius * 20); camera.updateProjectionMatrix()
  controls.target.copy(center); controls.minDistance = radius * 0.25; controls.maxDistance = radius * 8; controls.update()
  return size
}
async function loadModel(key) {
  try {
    window.__ready = undefined; window.__err = undefined; pendingReady = null
    if (group) disposeObject(group)
    const loader = modules['./' + key + '.js']
    if (!loader) throw new Error('未找到模型 ' + key)
    currentModule = await loader()
    if (typeof currentModule.build !== 'function') throw new Error('模型缺少 build 导出: ' + key)
    const meta = currentModule.meta || { type: key, name: key }, state = modelState(meta)
    group = currentModule.build({ id: meta.type || key, name: meta.name || key, code: 'T26-PREVIEW', status: state.status, state })
    if (!group?.isObject3D) throw new Error('build 未返回 Three.js 对象')
    scene.add(group); setMarkedVisibility(group, 'roof', roof.checked); setShellOpacity(group, Number(shell.value)); group.userData.updateState?.(state)
    const size = fitCamera(group), name = meta.name || group.name || key
    stats.textContent = name + ' · calls 0 · tris 0 · geos 0 · size ' + size.x.toFixed(1) + '×' + size.z.toFixed(1) + '×' + size.y.toFixed(1) + 'm'
    pendingReady = { model: key, name, models: allKeys, calls: 0, tris: 0, geos: renderer.info.memory.geometries, size: { w: size.x, d: size.z, h: size.y }, view: currentView, status: currentStatus }
    updateButtons()
  } catch (error) { pendingReady = null; window.__err = String(error); stats.textContent = '加载失败 · ' + String(error.message || error) }
}
function resize() { renderer.setSize(innerWidth, innerHeight); camera.aspect = innerWidth / innerHeight; camera.updateProjectionMatrix() }
function onBeforeUnload() { disposed = true; cancelAnimationFrame(frameHandle); removeEventListener('resize', resize); controls.dispose(); disposeObject(group); ground.geometry.dispose(); ground.material.dispose(); grid.geometry.dispose(); grid.material.dispose(); renderer.dispose(); renderer.domElement.remove() }

select.addEventListener('change', () => loadModel(select.value))
Object.entries(viewButtons).forEach(([key, button]) => button.addEventListener('click', () => { currentView = key; if (group) fitCamera(group); updateButtons() }))
Object.entries(statusButtons).forEach(([key, button]) => button.addEventListener('click', () => { currentStatus = key; group?.userData?.updateState?.(modelState(currentModule?.meta)); updateButtons() }))
roof.addEventListener('change', () => setMarkedVisibility(group, 'roof', roof.checked))
shell.addEventListener('input', () => setShellOpacity(group, Number(shell.value)))
pause.addEventListener('change', () => { animationPaused = pause.checked })
addEventListener('resize', resize); addEventListener('beforeunload', onBeforeUnload, { once: true })

function loop(now) {
  if (disposed) return
  frameHandle = requestAnimationFrame(loop)
  try {
    const dt = Math.min((now - lastTime) / 1000, 0.1); lastTime = now
    const elapsed = now / 1000, state = modelState(currentModule?.meta)
    if (group && !animationPaused) { group.userData.updateState?.(state); group.userData.animate?.(elapsed, dt, state) }
    controls.update(); renderer.render(scene, camera)
    const info = renderer.info
    if (group) {
      const size = new THREE.Box3().setFromObject(group).getSize(new THREE.Vector3())
      stats.textContent = (currentModule?.meta?.name || group.name) + ' · calls ' + info.render.calls + ' · tris ' + info.render.triangles + ' · geos ' + info.memory.geometries + ' · size ' + size.x.toFixed(1) + '×' + size.z.toFixed(1) + '×' + size.y.toFixed(1) + 'm'
      const snapshot = { calls: info.render.calls, tris: info.render.triangles, geos: info.memory.geometries, size: { w: size.x, d: size.z, h: size.y }, view: currentView, status: currentStatus }
      if (pendingReady) { window.__ready = Object.assign(pendingReady, snapshot); pendingReady = null }
      else if (window.__ready) Object.assign(window.__ready, snapshot)
    }
  } catch (error) { window.__err = String(error); pendingReady = null }
}
updateButtons()
if (selectedKey) loadModel(selectedKey)
else { window.__err = '未发现 T26 模型'; stats.textContent = '未发现 T26 模型' }
requestAnimationFrame(loop)
