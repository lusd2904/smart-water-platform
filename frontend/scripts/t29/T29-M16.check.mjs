import { pathToFileURL } from 'node:url'
import * as THREE from 'three'

export default async ({ root, readFile, join }) => {
  const models = [
    ['intake_pump', ['格栅', '电动双梁桥式起重机', '联轴器护罩', '微阻缓闭止回阀', 'stormIntensity']],
    ['coag_floc', ['PAC加药计量支管', '电磁流量计', '摆线针轮减速机', 'stormIntensity']],
    ['adv_sediment', ['60度交错斜管壁组', 'InstancedMesh', '集水堰', '电动排泥阀井', 'stormIntensity']],
  ]
  const originals = new Map()
  const canvasContext = new Proxy({}, { get: (target, key) => key in target ? target[key] : () => {} })
  const fakeDocument = { createElement: () => ({ width: 512, height: 512, getContext: () => canvasContext }) }
  for (const key of ['document']) originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key))
  Object.defineProperty(globalThis, 'document', { configurable: true, value: fakeDocument })
  const stats = []
  const triangleCount = rootObject => {
    let total = 0
    rootObject.traverse(object => {
      if (object.isMesh) total += (object.geometry.index?.count ?? object.geometry.attributes.position.count) / 3 * (object.isInstancedMesh ? object.count : 1)
    })
    return total
  }
  try {
    for (const [name, markers] of models) {
      const path = 'src/pages/supply/twin3d/models/' + name + '.js'
      const source = await readFile(join(root, path), 'utf8')
      const exports = [...source.matchAll(/^export\s+(?:async\s+)?(?:const|let|var|function|class)\s+([\w$]+)/gm)].map(match => match[1]).sort()
      if (exports.join(',') !== 'build,meta') throw new Error(name + ' 导出名必须保持 build,meta')
      if (/\bMath\s*\.\s*random\s*\(/.test(source)) throw new Error(name + ' 禁止使用 Math.random')
      if (!/opts\.lowGpu/.test(source) || !/if \(detail\)/.test(source)) throw new Error(name + ' 缺少 lowGpu 细节降级分支')
      if (!/group\.userData\.animate\s*=\s*\(t,\s*dt,\s*status,\s*stormIntensity\s*=\s*0\)/.test(source)) throw new Error(name + ' animate(t, dt, status, stormIntensity) 接口不匹配')
      for (const marker of markers) if (!source.includes(marker)) throw new Error(name + ' 缺少工业构件标记：' + marker)
      const module = await import(pathToFileURL(join(root, path)).href)
      const built = [module.build({ lowGpu: false }), module.build({ lowGpu: true })]
      for (let i = 0; i < built.length; i++) {
        const model = built[i], lowGpu = i === 1
        if (model.userData.size !== module.meta.size || !Array.isArray(model.userData.equip) || typeof model.userData.animate !== 'function') throw new Error(name + ' meta/equip/animate 契约失败')
        model.userData.animate(1, 1 / 30, { status: 'run', turbidity: 140, stormIntensity: 0.7 }, 0.7)
        const meshes = []
        let triangles = 0
        model.traverse(object => {
          if (!object.isMesh) return
          meshes.push(object)
          triangles += (object.geometry.index?.count ?? object.geometry.attributes.position.count) / 3 * (object.isInstancedMesh ? object.count : 1)
          if (!object.geometry.boundingBox) object.geometry.computeBoundingBox()
          const box = object.geometry.boundingBox
          if (!Number.isFinite(box?.min.x)) throw new Error(name + ' 几何包围盒无效')
        })
        stats.push({ name, lowGpu, drawCalls: meshes.length, triangles })
        if (lowGpu && meshes.length > 60) throw new Error(name + ' lowGpu draw call 估算超过 60：' + meshes.length)
      }
      const [full, low] = stats.slice(-2)
      if (low.triangles >= full.triangles) throw new Error(name + ' lowGpu 三角面数没有下降')
      built.forEach(model => model.traverse(object => { object.geometry?.dispose(); if (object.material) for (const material of Array.isArray(object.material) ? object.material : [object.material]) material.dispose() }))
    }
    return 'T29-M16：3 模型构建、接口、确定性、lowGpu 面数及 draw call 预算通过；' + stats.map(item => item.name + (item.lowGpu ? ' lowGpu' : '') + '=' + item.drawCalls + ' draw/' + item.triangles + ' tri').join('；')
  } finally {
    const prior = originals.get('document')
    if (prior) Object.defineProperty(globalThis, 'document', prior)
    else delete globalThis.document
  }
}
