import * as THREE from 'three'

const COLORS = { steel: 0x29445c, concrete: 0x52677b, cyan: 0x22b8dc, water: 0x087f9f, aqua: 0x32d5c5, amber: 0xf3b84e, green: 0x32c98b, white: 0xd6e9f6, land: 0x254a48, red: 0xf27062 }
const V = (value) => new THREE.Vector3(value[0], value[1], value[2])

export class IntroPlayer {
  constructor(canvas, sceneId, config, onStep) {
    this.canvas = canvas; this.config = config; this.onStep = onStep; this.disposed = false; this.paused = false; this.playing = false; this.frame = null; this.timer = null; this.hiddenRemaining = null; this.nextStepAt = 0; this.cameraTween = null; this.activeStep = -1
    this.scene = new THREE.Scene(); this.scene.background = new THREE.Color(0x071321); this.scene.fog = new THREE.Fog(0x071321, 24, 55)
    this.camera = new THREE.PerspectiveCamera(40, 16 / 9, .1, 100); this.camera.position.set(12, 10, 15)
    const ratio = Math.min(window.devicePixelRatio || 1, 1.5)
    this.renderer = new THREE.WebGLRenderer({ canvas, antialias: ratio <= 1.25, alpha: false, powerPreference: 'low-power' })
    this.renderer.setPixelRatio(ratio); this.renderer.setClearColor(0x071321, 1); this.renderer.shadowMap.enabled = false
    this.scene.add(new THREE.HemisphereLight(0x9bdcff, 0x122031, 2.0))
    const key = new THREE.DirectionalLight(0xffffff, 2.0); key.position.set(-5, 12, 8); this.scene.add(key)
    const fill = new THREE.DirectionalLight(0x39bdf8, .8); fill.position.set(8, 6, -8); this.scene.add(fill)
    this.root = new THREE.Group(); this.scene.add(this.root); this.geometries = new Map(); this.materials = new Map(); this.parts = new Map()
    this.geometry('box', () => new THREE.BoxGeometry(1, 1, 1)); this.geometry('cylinder', () => new THREE.CylinderGeometry(.42, .42, 1, 8)); this.geometry('sphere', () => new THREE.SphereGeometry(.48, 10, 7)); this.geometry('pipe', () => new THREE.CylinderGeometry(.13, .13, 1, 8)); this.geometry('bar', () => new THREE.CylinderGeometry(.045, .045, 1, 6))
    this.build(sceneId); this.resizeObserver = new ResizeObserver(() => this.resize()); this.resizeObserver.observe(canvas.parentElement); this._visibility = () => {
      if (document.hidden) {
        if (this.timer != null) { this.hiddenRemaining = Math.max(0, this.nextStepAt - performance.now()); clearTimeout(this.timer); this.timer = null }
        this.stopFrame()
      } else {
        this.drawOnce()
        if (this.playing) this.scheduleNext(this.hiddenRemaining ?? undefined)
        if (this.playing || this.cameraTween) this.startFrame()
      }
    }; document.addEventListener('visibilitychange', this._visibility); this.resize(); this.setStep(0, false)
  }
  geometry(key, create) { if (!this.geometries.has(key)) this.geometries.set(key, create()); return this.geometries.get(key) }
  material(color, partId) { const key = `${partId}:${color}`; if (!this.materials.has(key)) this.materials.set(key, new THREE.MeshStandardMaterial({ color, roughness: .72, metalness: .08, emissive: color, emissiveIntensity: .025 })); return this.materials.get(key) }
  part(id, color = COLORS.steel) { let group = this.parts.get(id); if (!group) { group = new THREE.Group(); group.name = id; group.userData.introId = id; this.parts.set(id, group); this.root.add(group) }; group.userData.color = color; return group }
  mesh(id, shape, pos, size, color) { const p = this.part(id, color); const mesh = new THREE.Mesh(this.geometry(shape), this.material(color, id)); mesh.position.set(...pos); mesh.scale.set(...size); p.add(mesh); return mesh }
  box(id, pos, size, color = COLORS.steel) { return this.mesh(id, 'box', pos, size, color) }
  cylinder(id, pos, size, color = COLORS.cyan) { return this.mesh(id, 'cylinder', pos, size, color) }
  sphere(id, pos, size, color = COLORS.aqua) { return this.mesh(id, 'sphere', pos, size, color) }
  pipe(id, a, b, radius = .13, color = COLORS.cyan) { const group = this.part(id, color), start = V(a), end = V(b), direction = end.clone().sub(start), mesh = new THREE.Mesh(this.geometry('pipe'), this.material(color, id)); mesh.position.copy(start).add(end).multiplyScalar(.5); mesh.quaternion.setFromUnitVectors(new THREE.Vector3(0, 1, 0), direction.clone().normalize()); mesh.scale.set(radius / .13, direction.length(), radius / .13); group.add(mesh); return mesh }
  bar(id, pos, length, color = COLORS.amber, axis = 'z') { const group = this.part(id, color), mesh = new THREE.Mesh(this.geometry('bar'), this.material(color, id)); mesh.position.set(...pos); mesh.scale.set(1, length, 1); mesh.rotation.z = axis === 'x' ? Math.PI / 2 : 0; mesh.rotation.x = axis === 'z' ? Math.PI / 2 : 0; group.add(mesh); return mesh }
  floor() { this.box('floor', [0, -.34, 0], [20, .5, 13], 0x142b3e); const grid = new THREE.GridHelper(20, 20, 0x1c5673, 0x17374f); grid.position.y = -.075; this.root.add(grid) }
  addTank(id, x, z, color = COLORS.steel, w = 2.2, h = 1.4, d = 2) { this.box(id, [x, h / 2, z], [w, h, d], color); this.box(id, [x, h + .04, z], [w + .12, .09, d + .12], COLORS.cyan) }
  addLamp(id, x, z, color = COLORS.amber) { this.cylinder(id, [x, .38, z], [.16, .76, .16], color) }
  build(id) {
    this.floor()
    if (id === 'pump') {
      this.box('inlet', [-6, .12, 0], [3.4, .18, 2.6], COLORS.water); this.box('wetwell', [-2.5, .6, 0], [3, 1.3, 3], COLORS.concrete); this.box('wetwell', [-2.5, 1.28, 0], [3.1, .12, 3.1], COLORS.cyan)
      this.box('screen', [-4.3, 1, 0], [.2, 2, 2.1], COLORS.amber); for (let i = 0; i < 7; i++) this.box('screen', [-4.3, .18 + i * .27, 0], [.25, .045, 2.2], COLORS.white)
      for (let i = 0; i < 3; i++) { this.cylinder('pump', [-1.2 + i * 1.05, .55, 0], [.62, 1.1, .62], COLORS.green); this.cylinder('pump', [-1.2 + i * 1.05, 1.18, 0], [.7, .2, .7], COLORS.amber) }
      this.pipe('riser', [-1.2, 1.1, 0], [-1.2, 3, 0]); this.pipe('riser', [1, 1.1, 0], [1, 3, 0]); this.pipe('outlet', [-1.2, 3, 0], [6.8, 3, 0], .21, COLORS.cyan); this.box('outlet', [6.9, 2.6, 0], [.5, .4, .6], COLORS.white)
    } else if (id === 'network') {
      this.box('surface', [0, 1.35, 0], [18, .08, 10], 0x1e3b4b); for (let i = -1; i <= 1; i++) { this.box('surface', [i * 3, 1.4, 0], [.08, .09, 10], 0x59a6a9); this.box('inlet', [i * 3, 1.48, -4], [.65, .08, .65], COLORS.amber); this.pipe('branch', [i * 3, -1.8, -4], [0, -1.8, 0], .12, COLORS.aqua) }
      this.pipe('main', [-7, -1.8, 0], [7, -1.8, 0], .25, COLORS.cyan); for (let x = -6; x <= 6; x += 3) { this.cylinder('manhole', [x, .8, 0], [.68, .25, .68], COLORS.concrete); this.cylinder('manhole', [x, .96, 0], [.52, .08, .52], COLORS.amber) } this.addLamp('sensor', 1.8, 0, COLORS.green); this.pipe('overflow', [6, -1.7, 0], [7, .7, 0], .18, COLORS.red)
    } else if (id === 'waterplant' || id === 'quality' || id === 'ruralSupply' || id === 'secondary' || id === 'ruralStation') {
      const xs = [-7, -3.5, 0, 3.5, 7], ids = id === 'waterplant' ? ['intake', 'coag', 'sediment', 'filter', 'clear'] : id === 'quality' ? ['source', 'process', 'process', 'clear', 'network'] : id === 'secondary' ? ['inlet', 'tank', 'tank', 'pump', 'outlet'] : id === 'ruralSupply' ? ['source', 'filter', 'disinfect', 'tank', 'pump'] : ['inlet', 'screen', 'equalize', 'bio', 'outlet']
      xs.forEach((x, i) => { this.addTank(ids[i], x, 0, [COLORS.water, COLORS.steel, COLORS.concrete, COLORS.cyan, COLORS.green][i], 2.2, 1.25 + (i % 2) * .45, 2.4); if (i < xs.length - 1) this.pipe(id === 'quality' ? 'network' : 'process', [x + 1.1, 1, 0], [xs[i + 1] - 1.1, 1, 0], .15) }); if (id === 'waterplant') { this.addLamp('delivery', 8.4, 0, COLORS.green); this.pipe('delivery', [7, 1.2, 0], [9, 1.2, 0], .22) } else if (id === 'secondary') { this.addLamp('pump', 4.3, 2, COLORS.green); this.addLamp('sensor', 8, -2, COLORS.amber) } else if (id === 'ruralSupply') this.addLamp('network', 8.5, 0, COLORS.aqua); else if (id === 'ruralStation') { this.addLamp('monitor', 7, 2, COLORS.amber); this.addLamp('bio', 0, 2, COLORS.green) }
    } else if (id === 'reservoir' || id === 'damSafety' || id === 'gate') {
      this.box('reservoir', [-4, .25, 0], [9, .4, 10], COLORS.water); this.box('upstream', [-1, .32, 0], [4, .14, 10], COLORS.aqua); this.box('dam', [1.3, 2, 0], [.7, 4, 11], COLORS.concrete); for (let z = -4; z <= 4; z += 4) { this.box('gate', [1.8, 1.55, z], [.2, 1.75, 1.9], COLORS.amber); this.box('discharge', [3.8, .18, z], [4, .2, 1.8], COLORS.water) }; this.box('spillway', [1.1, .2, 0], [1.2, .2, 10], COLORS.white); this.box('downstream', [7, .08, 0], [4, .15, 10], COLORS.water); this.addLamp('sensor', 0, -4, COLORS.green); this.sphere('ecoflow', [7, .45, 3], [.35, .35, .35], COLORS.aqua)
    } else if (id === 'rain') {
      const geo = new THREE.PlaneGeometry(14, 10, 18, 12); geo.rotateX(-Math.PI / 2); const pos = geo.attributes.position; for (let i = 0; i < pos.count; i++) pos.setY(i, .12 + Math.sin(pos.getX(i) * .5) * .22 + Math.cos(pos.getZ(i) * .65) * .2); geo.computeVertexNormals(); const mat = new THREE.MeshStandardMaterial({ color: 0x248c8d, emissive: 0x0c606d, emissiveIntensity: .35, wireframe: false, roughness: .9, transparent: true, opacity: .87 }); const terrain = new THREE.Mesh(geo, mat); terrain.name = 'surface'; terrain.userData.introId = 'surface'; this.part('surface', COLORS.aqua).add(terrain); for (const [x, z, c] of [[-5,-3,COLORS.cyan],[-2,2,COLORS.green],[1,-2,COLORS.amber],[4,3,COLORS.red],[5,-3,COLORS.amber],[-4,3,COLORS.cyan]]) { this.addLamp('stations', x, z, c); this.sphere('peak', [x, 1.2, z], [.3,.3,.3], c) }; this.pipe('river', [-7,.2,3], [7,.2,-3], .08, COLORS.cyan)
    } else if (id === 'city' || id === 'dispatch') {
      for (let i = 0; i < 10; i++) { const x = -6 + (i % 5) * 3, z = -3 + Math.floor(i / 5) * 5; this.box('network', [x,.2,z], [1.2,.16,.16], COLORS.cyan); this.box('event', [x,.9,z], [1.25,1.8 + (i % 3) * .8,1.3], i % 4 === 0 ? COLORS.green : COLORS.steel) }; this.addTank('plant', -5, 2, COLORS.aqua, 2.4, 1.3, 2); this.addTank('storage', 1, -2, COLORS.water, 1.6, 1, 1.6); for (const x of [-5,0,5]) this.addLamp('pump', x, 0, COLORS.amber); this.box('river', [8,-.3,3], [5,.18,3], COLORS.water); this.pipe('outfall', [5,-.4,2], [8,-.4,4], .16, COLORS.aqua)
    } else if (id === 'wwtp') {
      this.addTank('screen', -6, 0, COLORS.amber, 2.2, 1.4, 2.5); this.addTank('bio', -2, 0, COLORS.aqua, 3.2, 1.3, 3); this.addTank('clarifier', 2, 0, COLORS.steel, 2.8, 1.25, 2.8); this.addTank('filter', 6, 0, COLORS.cyan, 2.2, 1.35, 2.5); this.addTank('sludge', 0, -4, COLORS.concrete, 2, 1.2, 1.7); this.pipe('bio', [-4.8,1,0],[-3.6,1,0]); this.pipe('clarifier', [-.4,1,0],[.6,1,0]); this.pipe('filter', [3.4,1,0],[4.8,1,0]); this.pipe('sludge', [1,0,-2],[0,0,-3.2],.12,COLORS.amber); for (let x=-3; x<=-1; x+=.7) this.sphere('bio',[x,1.45,.2],[.16,.16,.16],COLORS.green)
    } else if (id === 'underpass') {
      this.box('road', [0,1.25,0], [15,.16,3.3], COLORS.concrete).rotation.z = -.08; this.box('road', [-2,.65,0], [4,.14,3.3], COLORS.concrete); this.box('road', [2,.65,0], [4,.14,3.3], COLORS.concrete); this.box('basin', [0,.15,0], [5,.25,3.4], COLORS.steel); this.box('water', [0,.33,0], [4.7,.2,3.1], COLORS.water); for (const z of [-1.9,1.9]) this.box('road',[0,1.8,z],[5,1.2,.2],COLORS.steel); this.cylinder('manhole',[3.6,.55,1.9],[.62,.18,.62],COLORS.amber); this.cylinder('pump',[-4,.55,-2],[.7,1.1,.7],COLORS.green); this.pipe('outlet',[-4,1,-2],[-4,3,-2],.18,COLORS.cyan)
    } else if (id === 'outfall') {
      this.box('river',[1,.1,0],[12,.2,8],COLORS.water); this.pipe('pipe',[-8,1,0],[-1,1,0],.55,COLORS.concrete); this.box('outfall',[-.7,.95,0],[.4,.75,1.15],COLORS.amber); this.box('gate',[-.45,1,0],[.12,.82,1],COLORS.white); for (let i=0;i<4;i++) this.sphere('plume',[0.4+i*1.1,.35,0],[1.1-i*.13,.22,.55],COLORS.aqua); this.addLamp('monitor',5,3,COLORS.green)
    } else if (id === 'levee') {
      this.box('water',[-5,.55,0],[7,1.3,8],COLORS.water); this.box('levee',[1,.85,0],[5,1.7,8],COLORS.land).rotation.z = -.12; this.box('levee',[1,1.74,0],[5.1,.14,8.1],COLORS.concrete); this.box('seepage',[2,.3,0],[2.3,.24,2.3],COLORS.aqua); for (const [x,z] of [[0,-2],[1,0],[2,2]]) this.addLamp('sensor',x,z,COLORS.amber); this.sphere('hazard',[2,.6,2],[.38,.38,.38],COLORS.red)
    } else if (id === 'dma') {
      this.pipe('network',[-8,1,-3],[6,1,-3],.25,COLORS.cyan); this.pipe('network',[-5,1,-3],[-5,1,3],.18,COLORS.aqua); this.pipe('network',[0,1,-3],[0,1,3],.18,COLORS.aqua); this.pipe('network',[5,1,-3],[5,1,3],.18,COLORS.aqua); this.cylinder('meter',[-7,1,-3],[.85,.42,.85],COLORS.amber); for (const x of [-5,0,5]) this.addLamp('sensor',x,3,COLORS.green); this.sphere('leak',[0,.15,3],[.48,.48,.48],COLORS.red); this.pipe('leak',[0,1,3],[0,.5,3],.08,COLORS.red)
    } else if (id === 'floodRoute') {
      this.box('river',[0,.2,0],[17,.35,3],COLORS.water); this.box('upstream',[-6,.32,0],[4,.15,3.2],COLORS.aqua); this.box('wave',[1,.48,0],[3,.15,3.3],COLORS.cyan); for (const z of [-3,3]) { this.box('levee',[0,.8,z],[18,1.1,2],COLORS.land); this.box('scheme',[3,1.5,z],[4,.08,1.9],COLORS.amber) }; for (const x of [-6,-1,5]) this.addLamp('gauge',x,0,COLORS.white)
    } else {
      this.addTank('plant', -3, 0, COLORS.cyan); this.addTank('process', 0, 0, COLORS.green); this.addTank('outlet', 3, 0, COLORS.aqua)
    }
  }
  resize() { if (this.disposed || !this.renderer) return; const host = this.canvas.parentElement, w = Math.max(1, Math.min(960, host.clientWidth)), h = Math.max(1, Math.min(540, host.clientHeight)); this.camera.aspect = w / h; this.camera.updateProjectionMatrix(); this.renderer.setSize(w, h, false); this.drawOnce() }
  drawOnce() { if (this.disposed || this.paused || document.hidden) return; try { this.renderer.render(this.scene, this.camera) } catch { this.onStep?.(-1, 'webgl'); this.dispose() } }
  setStep(index, animate = true) {
    if (this.disposed) return
    const steps = this.config.steps, next = (index + steps.length) % steps.length, item = steps[next]; this.activeStep = next
    const wanted = new Set(item.highlight || [])
    for (const [id, group] of this.parts) group.traverse(object => { if (!object.isMesh) return; const materials = Array.isArray(object.material) ? object.material : [object.material]; for (const material of materials) if (material?.emissive) { material.emissive.setHex(wanted.has(id) ? 0x48dfff : material.color.getHex()); material.emissiveIntensity = wanted.has(id) ? .78 : .025 } })
    const position = V(item.camera.pos), target = V(item.camera.target); this.cameraTween = animate ? { from: this.camera.position.clone(), to: position, fromTarget: this.target?.clone() || new THREE.Vector3(), toTarget: target, started: performance.now(), duration: 720 } : null
    if (!animate) { this.camera.position.copy(position); this.target = target.clone(); this.camera.lookAt(target) }
    this.onStep?.(next, item); this.drawOnce(); if (this.playing) this.scheduleNext(); if (this.playing || this.cameraTween) this.startFrame()
  }
  startFrame() { if (this.frame == null && !this.disposed && !this.paused && !document.hidden) this.frame = requestAnimationFrame(this.animate) }
  stopFrame() { if (this.frame != null) cancelAnimationFrame(this.frame); this.frame = null }
  animate = now => {
    this.frame = null; if (this.disposed || this.paused || document.hidden) return
    if (this.cameraTween) { const t = Math.min(1, (now - this.cameraTween.started) / this.cameraTween.duration), e = t * t * (3 - 2 * t); this.camera.position.lerpVectors(this.cameraTween.from, this.cameraTween.to, e); this.target.lerpVectors(this.cameraTween.fromTarget, this.cameraTween.toTarget, e); this.camera.lookAt(this.target); if (t >= 1) this.cameraTween = null }
    try { this.renderer.render(this.scene, this.camera) } catch { this.onStep?.(-1, 'webgl'); this.dispose(); return }; if (this.playing || this.cameraTween) this.startFrame()
  }
  play() { if (this.disposed || this.playing) return; this.playing = true; this.scheduleNext(); this.startFrame() }
  scheduleNext(delay) { clearTimeout(this.timer); this.timer = null; if (!this.playing || this.disposed || document.hidden) return; const duration = delay ?? Math.max(2, this.config.steps[this.activeStep]?.duration || 3) * 1000; this.nextStepAt = performance.now() + duration; this.timer = setTimeout(() => { this.timer = null; this.hiddenRemaining = null; if (this.playing) this.setStep(this.activeStep + 1) }, duration) }
  pause() { this.playing = false; clearTimeout(this.timer); this.timer = null; this.hiddenRemaining = null; this.cameraTween = null; this.stopFrame() }
  setPlaying(value) { value ? this.play() : this.pause() }
  dispose() {
    if (this.disposed) return; this.pause(); this.disposed = true; this.resizeObserver?.disconnect(); document.removeEventListener('visibilitychange', this._visibility)
    const geometries = new Set(this.geometries.values()), materials = new Set(this.materials.values()), textures = new Set()
    this.scene.traverse(object => {
      if (object.geometry) geometries.add(object.geometry)
      for (const material of Array.isArray(object.material) ? object.material : [object.material]) {
        if (!material) continue
        materials.add(material)
        for (const value of Object.values(material)) if (value?.isTexture) textures.add(value)
      }
    })
    textures.forEach(texture => texture.dispose()); geometries.forEach(geometry => geometry.dispose()); materials.forEach(material => material.dispose())
    this.root.clear(); this.scene.clear(); this.geometries.clear(); this.materials.clear(); this.parts.clear(); this.renderer.renderLists?.dispose?.(); this.renderer.dispose(); this.renderer.forceContextLoss(); this.renderer = null; this.onStep = null
  }
}
