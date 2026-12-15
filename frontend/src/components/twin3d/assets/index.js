// 全站可复用写实三维资产入口。场景只依赖本目录，不加载外链模型。
// disposeAssetTree 释放几何、材质、贴图和实例缓冲，并可安全重复调用。
export { buildEmergencyPumpTruck } from './pumpTruck.js'
export { buildSolarCarport, buildGuardhouseAndGate, buildDeodorTower, buildTankSkidBlue } from './industrialAddon.js'
export { buildInstancedForest, buildWetlandReeds } from './landscapeFoliage.js'

const MAP_KEYS = ['map', 'alphaMap', 'lightMap', 'emissiveMap', 'bumpMap', 'normalMap', 'roughnessMap', 'metalnessMap', 'aoMap', 'envMap']

export function disposeAssetTree(root) {
  if (!root || typeof root.traverse !== 'function') return
  if (root.userData?.disposed) return
  const geos = new Set()
  const mats = new Set()
  const textures = new Set()
  const instanced = []
  root.traverse(obj => {
    if (obj.userData) obj.userData.disposed = true
    if (obj.isInstancedMesh) instanced.push(obj)
    if (obj.geometry) geos.add(obj.geometry)
    const list = Array.isArray(obj.material) ? obj.material : obj.material ? [obj.material] : []
    for (const mat of list) {
      if (!mat) continue
      mats.add(mat)
      for (const key of MAP_KEYS) {
        if (mat[key]?.isTexture) textures.add(mat[key])
      }
    }
  })
  for (const mesh of instanced) {
    if (typeof mesh.dispose === 'function') mesh.dispose()
  }
  textures.forEach(texture => texture.dispose())
  geos.forEach(geo => geo.dispose())
  mats.forEach(mat => mat.dispose())
  root.clear()
}
