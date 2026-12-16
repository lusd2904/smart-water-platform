import * as THREE from 'three'
import { resolveModelSpec } from './modelSpecs.js'

// 静态复用临时对象（遵循 T26-FIX-16e：禁止在 setRatio/动画路径分配临时 Vector3/Box3/Matrix4）
const _box = new THREE.Box3()
const _itemBox = new THREE.Box3()
const _size = new THREE.Vector3()
const _center = new THREE.Vector3()
const _itemCenter = new THREE.Vector3()
const _worldPos = new THREE.Vector3()
const _parentInv = new THREE.Matrix4()
const _rootInv = new THREE.Matrix4()
const _rootMat = new THREE.Matrix4()
const _deltaWorld = new THREE.Vector3()
const _deltaLocal = new THREE.Vector3()
const _startRoot = new THREE.Vector3()
const _endRoot = new THREE.Vector3()
const _dir = new THREE.Vector3()
const _hiliteColor = new THREE.Color('#22d3ee')

const GUIDE_NAME = '__swModelExplodeGuides'
const isRenderable = o => !!(o && (o.isMesh || o.isInstancedMesh) && o.geometry && o.material)

function collectTextSignature(node, root) {
  const tokens = []
  for (let cur = node; cur && cur !== root?.parent; cur = cur.parent) {
    if (cur.name) tokens.push(cur.name)
    const ud = cur.userData || {}
    if (ud.roof) tokens.push('roof')
    if (ud.enclosure) tokens.push('enclosure', 'wall')
    if (ud.equip) tokens.push('equip', typeof ud.equip === 'string' ? ud.equip : (ud.equip.category || ud.equip.key || ''))
    if (ud.partType) tokens.push(String(ud.partType))
    if (ud.stage) tokens.push(String(ud.stage))
    if (ud.kind) tokens.push(String(ud.kind))
    if (ud.unitType) tokens.push(String(ud.unitType))
    if (cur === root) break
  }
  return tokens.join(' ').toLowerCase()
}

function isStaticBackdrop(node, rootBox, rootSpan) {
  const sig = (node.name || '').toLowerCase()
  if (/(?:^|[\s_-])(sky|skydome|dome|backdrop|fog|atmosphere|raindrop|raindrops|rain_fx|cloud)(?:$|[\s_-])/.test(sig)) return true
  if (node.userData?.isExplodeGuide || node.userData?.noExplode) return true
  _itemBox.setFromObject(node)
  if (_itemBox.isEmpty()) return false
  _itemBox.getSize(_size)
  // 超大且极薄的底面（如整幅园区草坪/水域平面）保持基准静止，避免拆解时整张地板遮挡视线
  const isFlatGround = _size.y < Math.max(0.45, rootSpan * 0.015) && Math.max(_size.x, _size.z) > rootSpan * 0.85
  if (isFlatGround && /(?:^|[\s_-])(ground|grass|lawn|plane|sea|ocean|site_base)(?:$|[\s_-])/.test(sig)) return true
  return false
}

function classifyPartIndex(node, root, parts, ny, nx, nz) {
  const sig = collectTextSignature(node, root)
  // 1. 优先按显式语义关键词匹配（倒序或按权重取最具体）
  let bestIdx = -1
  let bestScore = 0
  for (let i = 0; i < parts.length; i++) {
    const matchers = parts[i].matchers || []
    let score = 0
    for (let j = 0; j < matchers.length; j++) {
      const m = String(matchers[j] || '').toLowerCase()
      if (m && sig.includes(m)) score += m.length >= 4 ? 3 : 2
    }
    if (node.userData?.roof && i === 0) score += 5
    if (score > bestScore) {
      bestScore = score
      bestIdx = i
    }
  }
  if (bestIdx >= 0) return bestIdx

  // 2. 未显式命中时，按构筑物归一化高度 ny ∈ [0, 1] 与水平径向分布确定性分层
  const count = parts.length
  if (count <= 1) return 0
  const clampedY = Math.max(0, Math.min(0.9999, ny))
  // 顶部对应 parts[0]，底部对应 parts[count - 1]
  let idx = Math.floor((1 - clampedY) * count)
  // 若中间层同时覆盖左右侧工艺，按水平方位微调避免所有构件挤在同一层
  if (count >= 4 && idx > 0 && idx < count - 1 && Math.abs(nx) + Math.abs(nz) > 0.72) {
    idx = nx >= 0 ? Math.max(1, Math.min(count - 2, idx)) : Math.min(count - 2, idx + 1)
  }
  return Math.max(0, Math.min(count - 1, idx))
}

function cloneMaterialWithOverride(mat, mode) {
  const clone = mat.clone()
  clone.userData = { ...(mat.userData || {}), __swExplodeClone: true }
  if (mode === 'highlight') {
    if (clone.emissive && clone.emissive.isColor) {
      clone.emissive.lerp(_hiliteColor, 0.55)
      clone.emissiveIntensity = Math.max(0.45, Number(clone.emissiveIntensity) || 0.45)
    }
    clone.transparent = false
    clone.opacity = 1
  } else if (mode === 'ghost') {
    clone.transparent = true
    clone.opacity = Math.min(0.16, Number.isFinite(clone.opacity) ? clone.opacity : 1)
    clone.depthWrite = false
  }
  clone.needsUpdate = true
  return clone
}

export class ModelExploder {
  constructor({ onUpdate } = {}) {
    this.onUpdate = typeof onUpdate === 'function' ? onUpdate : null
    this.root = null
    this.guideHost = null
    this.spec = null
    this.items = [] // { node, partId, partIdx, origPos, origVisible, origMaterial, deltaLocal, startRoot, endRoot }
    this.parts = []
    this.ratio = 0
    this.activePartId = null
    this.isolate = false
    this.guideGroup = null
    this.guideLine = null
    this.guideGeo = null
    this.guideMat = null
    this._clonedMaterials = new Set()
    this._materialCache = new Map() // origMat -> { highlight, ghost }
  }

  attach(rootObject, { specKey, title, scene } = {}) {
    this.reset()
    if (!rootObject || !rootObject.isObject3D) {
      const spec = resolveModelSpec(specKey, title)
      this.spec = spec
      this.parts = spec.parts.map(pt => ({ ...pt, meshCount: 0, hasNodes: false }))
      return this.getSnapshot()
    }

    rootObject.updateWorldMatrix(true, true)
    const spec = resolveModelSpec(specKey || rootObject.name, title)
    this.root = rootObject
    this.guideHost = rootObject
    this.spec = spec

    _box.setFromObject(rootObject)
    if (_box.isEmpty()) {
      _box.min.set(-5, 0, -5)
      _box.max.set(5, 8, 5)
    }
    _box.getSize(_size)
    _box.getCenter(_center)
    const spanX = Math.max(0.5, _size.x)
    const spanY = Math.max(0.5, _size.y)
    const spanZ = Math.max(0.5, _size.z)
    const maxSpan = Math.max(spanX, spanY, spanZ)
    // 自适应拆解基准步幅：小模型放大比例更直观，大型厂区克制收敛不飞出视野
    const baseLift = Math.max(1.2, Math.min(maxSpan * 0.24, Math.max(spanY * 0.72, 2.2)))
    const baseSpread = Math.max(0.9, Math.min(maxSpan * 0.18, 12))

    _rootMat.copy(rootObject.matrixWorld)
    _rootInv.copy(_rootMat).invert()

    const candidates = []
    rootObject.traverse(node => {
      if (node === rootObject || node.name === GUIDE_NAME) return
      if (!isRenderable(node)) return
      if (isStaticBackdrop(node, _box, maxSpan)) return
      candidates.push(node)
    })

    const partBuckets = spec.parts.map(() => [])
    for (let i = 0; i < candidates.length; i++) {
      const node = candidates[i]
      _itemBox.setFromObject(node)
      if (_itemBox.isEmpty()) {
        node.getWorldPosition(_itemCenter)
      } else {
        _itemBox.getCenter(_itemCenter)
      }
      const ny = (_itemCenter.y - _box.min.y) / spanY
      const nx = ((_itemCenter.x - _center.x) / (spanX * 0.5))
      const nz = ((_itemCenter.z - _center.z) / (spanZ * 0.5))
      const partIdx = classifyPartIndex(node, rootObject, spec.parts, ny, nx, nz)
      partBuckets[partIdx].push({ node, center: _itemCenter.clone(), nx, ny, nz })
    }

    // 记录每个节点的无损快照与局部拆解向量
    this.items = []
    for (let pIdx = 0; pIdx < spec.parts.length; pIdx++) {
      const part = spec.parts[pIdx]
      const list = partBuckets[pIdx]
      const axis = Array.isArray(part.axis) && part.axis.length === 3 ? part.axis : [0, (spec.parts.length - 1 - pIdx) * 0.35, 0]
      for (let k = 0; k < list.length; k++) {
        const entry = list[k]
        const node = entry.node
        // 世界坐标系目标拆解向量：主轴 + 轻微径向舒展
        const radialScale = 0.22
        _deltaWorld.set(
          axis[0] * baseSpread + entry.nx * baseSpread * radialScale * Math.sign(Math.abs(axis[0]) + 0.1),
          axis[1] * baseLift,
          axis[2] * baseSpread + entry.nz * baseSpread * radialScale * Math.sign(Math.abs(axis[2]) + 0.1),
        )
        // 转换到 node.parent 的局部坐标系，防止父节点缩放/旋转导致错位
        if (node.parent) {
          node.parent.updateWorldMatrix(true, false)
          _parentInv.copy(node.parent.matrixWorld).invert()
          _deltaLocal.copy(_deltaWorld).transformDirection(_parentInv)
          // 还原缩放幅度
          _worldPos.setFromMatrixScale(node.parent.matrixWorld)
          const sx = Math.abs(_worldPos.x) > 1e-5 ? _worldPos.x : 1
          const sy = Math.abs(_worldPos.y) > 1e-5 ? _worldPos.y : 1
          const sz = Math.abs(_worldPos.z) > 1e-5 ? _worldPos.z : 1
          _deltaLocal.set(_deltaWorld.x / sx, _deltaWorld.y / sy, _deltaWorld.z / sz)
          // 若父节点有旋转则仅提取纯旋转逆矩阵
          _parentInv.extractRotation(node.parent.matrixWorld).transpose()
          _deltaLocal.applyMatrix4(_parentInv)
        } else {
          _deltaLocal.copy(_deltaWorld)
        }

        // 引导线起止点（存储在 rootObject 局部坐标系）
        _startRoot.copy(entry.center).applyMatrix4(_rootInv)
        _endRoot.copy(entry.center).add(_deltaWorld).applyMatrix4(_rootInv)

        this.items.push({
          node,
          partId: part.id,
          partIdx: pIdx,
          origPos: node.position.clone(),
          origVisible: node.visible,
          origMaterial: node.material,
          deltaLocal: _deltaLocal.clone(),
          startRoot: _startRoot.clone(),
          endRoot: _endRoot.clone(),
        })
      }
    }

    this.parts = spec.parts.map((pt, idx) => ({
      ...pt,
      meshCount: partBuckets[idx].length,
      hasNodes: partBuckets[idx].length > 0,
    }))

    this._buildGuides()
    this.ratio = 0
    this.activePartId = null
    this.isolate = false
    return this.getSnapshot()
  }

  _buildGuides() {
    if (!this.guideHost || !this.items.length) return
    // 每层挑选最多 3 条代表性引导线，既体现拆解结构美感又保持画面清爽
    const perPart = new Map()
    const picked = []
    for (let i = 0; i < this.items.length; i++) {
      const it = this.items[i]
      if (it.startRoot.distanceToSquared(it.endRoot) < 0.04) continue
      const c = perPart.get(it.partId) || 0
      if (c >= 3) continue
      perPart.set(it.partId, c + 1)
      picked.push(it)
    }
    if (!picked.length) return

    const positions = new Float32Array(picked.length * 6)
    const geo = new THREE.BufferGeometry()
    geo.setAttribute('position', new THREE.BufferAttribute(positions, 3))
    const mat = new THREE.LineDashedMaterial({
      color: 0x38bdf8,
      dashSize: 0.45,
      gapSize: 0.3,
      transparent: true,
      opacity: 0.58,
      depthTest: true,
    })
    const line = new THREE.LineSegments(geo, mat)
    line.name = GUIDE_NAME + '_lines'
    line.userData = { isExplodeGuide: true, noExplode: true }
    line.visible = false

    const group = new THREE.Group()
    group.name = GUIDE_NAME
    group.userData = { isExplodeGuide: true, noExplode: true }
    group.add(line)
    this.guideHost.add(group)

    this.guideGroup = group
    this.guideLine = line
    this.guideGeo = geo
    this.guideMat = mat
    this._guideItems = picked
  }

  _updateGuides(ratio) {
    if (!this.guideLine || !this.guideGeo || !this._guideItems?.length) return
    if (ratio <= 0.005) {
      this.guideLine.visible = false
      return
    }
    const attr = this.guideGeo.getAttribute('position')
    const arr = attr.array
    for (let i = 0; i < this._guideItems.length; i++) {
      const it = this._guideItems[i]
      const base = i * 6
      arr[base] = it.startRoot.x
      arr[base + 1] = it.startRoot.y
      arr[base + 2] = it.startRoot.z
      arr[base + 3] = it.startRoot.x + (it.endRoot.x - it.startRoot.x) * ratio
      arr[base + 4] = it.startRoot.y + (it.endRoot.y - it.startRoot.y) * ratio
      arr[base + 5] = it.startRoot.z + (it.endRoot.z - it.startRoot.z) * ratio
    }
    attr.needsUpdate = true
    this.guideGeo.computeBoundingSphere()
    this.guideLine.computeLineDistances()
    this.guideLine.visible = true
  }

  setRatio(ratio) {
    const r = Math.max(0, Math.min(1.5, Number.isFinite(Number(ratio)) ? Number(ratio) : 0))
    this.ratio = r
    for (let i = 0; i < this.items.length; i++) {
      const it = this.items[i]
      it.node.position.set(
        it.origPos.x + it.deltaLocal.x * r,
        it.origPos.y + it.deltaLocal.y * r,
        it.origPos.z + it.deltaLocal.z * r,
      )
      it.node.updateMatrix()
    }
    this._updateGuides(r)
    this.onUpdate?.()
    return this.ratio
  }

  _getMappedMaterial(origMat, mode) {
    if (!origMat) return origMat
    if (Array.isArray(origMat)) return origMat.map(m => this._getMappedMaterial(m, mode))
    let entry = this._materialCache.get(origMat)
    if (!entry) {
      entry = {}
      this._materialCache.set(origMat, entry)
    }
    if (!entry[mode]) {
      const cloned = cloneMaterialWithOverride(origMat, mode)
      entry[mode] = cloned
      this._clonedMaterials.add(cloned)
    }
    return entry[mode]
  }

  highlightPart(partId, { isolate = false } = {}) {
    this.activePartId = partId || null
    this.isolate = !!isolate && !!this.activePartId
    for (let i = 0; i < this.items.length; i++) {
      const it = this.items[i]
      if (!this.activePartId) {
        it.node.visible = it.origVisible
        it.node.material = it.origMaterial
      } else if (it.partId === this.activePartId) {
        it.node.visible = true
        it.node.material = this._getMappedMaterial(it.origMaterial, 'highlight')
      } else if (this.isolate) {
        it.node.visible = false
        it.node.material = it.origMaterial
      } else {
        it.node.visible = it.origVisible
        it.node.material = this._getMappedMaterial(it.origMaterial, 'ghost')
      }
    }
    this.onUpdate?.()
  }

  getSnapshot() {
    return {
      title: this.spec?.title || '三维模型',
      category: this.spec?.category || '',
      summary: this.spec?.summary || '',
      spec: this.spec,
      totalMeshes: this.items.length,
      ratio: this.ratio,
      activePartId: this.activePartId,
      isolate: this.isolate,
      parts: this.parts,
    }
  }

  reset() {
    for (let i = 0; i < this.items.length; i++) {
      const it = this.items[i]
      if (it.node) {
        it.node.position.copy(it.origPos)
        it.node.visible = it.origVisible
        it.node.material = it.origMaterial
        it.node.updateMatrix()
      }
    }
    if (this.guideGroup) {
      this.guideGroup.parent?.remove(this.guideGroup)
    }
    this.guideGeo?.dispose()
    this.guideMat?.dispose()
    for (const mat of this._clonedMaterials) {
      mat?.dispose?.()
    }
    this._clonedMaterials.clear()
    this._materialCache.clear()
    this.guideGroup = null
    this.guideLine = null
    this.guideGeo = null
    this.guideMat = null
    this._guideItems = null
    this.items = []
    this.parts = []
    this.root = null
    this.guideHost = null
    this.ratio = 0
    this.activePartId = null
    this.isolate = false
    this.onUpdate?.()
  }

  dispose() {
    this.reset()
    this.spec = null
    this.onUpdate = null
  }
}

export function createModelExploder(opts) {
  return new ModelExploder(opts)
}

export default ModelExploder
