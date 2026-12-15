import * as THREE from 'three'

export const THEME_STORAGE_KEY = 'sw-platform:twin3d-theme:v1'
const THEME_EVENT = 'sw:twin3d-theme'
const normalize = (mode) => mode === 'night' ? 'night' : 'day'
export function readThemeMode() { try { return normalize(globalThis.sessionStorage?.getItem(THEME_STORAGE_KEY) || 'day') } catch { return 'day' } }
export function createDaylightBackdrop(scene, opts = {}) {
  const mode = normalize(opts.mode || readThemeMode())
  scene.background = new THREE.Color(mode === 'night' ? '#040b16' : (opts.background || '#c9d9e7'))
  const old = scene.getObjectByName('realistic-daylight-haze')
  if (old) { scene.remove(old); old.geometry.dispose(); old.material.dispose() }
  if (mode === 'day' && opts.ground !== false) {
    const haze = new THREE.Mesh(new THREE.SphereGeometry(900, 12, 8), new THREE.MeshBasicMaterial({ color: 0xe7eef1, side: THREE.BackSide, fog: false }))
    haze.name = 'realistic-daylight-haze'; haze.userData.realisticEnvironment = true; scene.add(haze)
  }
  return scene.background
}
export function applyThemeLighting(engineOrCtx, mode = 'day') {
  mode = normalize(mode); const scene = engineOrCtx?.scene || engineOrCtx?.engine?.scene, renderer = engineOrCtx?.renderer || engineOrCtx?.engine?.renderer, camera = engineOrCtx?.camera || engineOrCtx?.engine?.camera
  if (scene) createDaylightBackdrop(scene, { mode })
  if (renderer) { renderer.toneMapping = THREE.ACESFilmicToneMapping; renderer.toneMappingExposure = mode === 'day' ? 1.08 : .82; renderer.outputColorSpace = THREE.SRGBColorSpace }
  const lights = scene?.children?.filter((o) => o.isLight && o.userData?.realisticThemeLight) || []
  for (const light of lights) { scene.remove(light); light.dispose?.() }
  if (scene) {
    const hemi = new THREE.HemisphereLight(mode === 'day' ? 0xe7f3ff : 0x203856, mode === 'day' ? 0x66705b : 0x080e19, mode === 'day' ? 1.45 : .35); hemi.userData.realisticThemeLight = true; scene.add(hemi)
    const sun = new THREE.DirectionalLight(mode === 'day' ? 0xfff2d7 : 0x91baff, mode === 'day' ? 2.1 : .55); sun.position.set(-60, 100, 40); sun.castShadow = mode === 'day'; sun.userData.realisticThemeLight = true; sun.shadow.mapSize.set(1024, 1024); sun.shadow.camera.left = sun.shadow.camera.bottom = -100; sun.shadow.camera.right = sun.shadow.camera.top = 100; scene.add(sun)
  }
  if (camera && renderer) renderer.renderLists?.dispose?.()
  return mode
}
export function setThemeMode(mode, target = globalThis) {
  mode = normalize(mode); try { target.sessionStorage?.setItem(THEME_STORAGE_KEY, mode) } catch {}
  target.dispatchEvent?.(new CustomEvent(THEME_EVENT, { detail: { mode } })); return mode
}
export function listenThemeMode(handler, target = globalThis) { const listener = (event) => handler(normalize(event.detail?.mode)); target.addEventListener?.(THEME_EVENT, listener); return () => target.removeEventListener?.(THEME_EVENT, listener) }
