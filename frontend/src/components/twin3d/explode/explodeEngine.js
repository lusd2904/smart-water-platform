import * as THREE from 'three'
import { resolveModelSpec } from './modelSpecs.js'

// 静态复用临时对象（遵循 T26-FIX-16e：禁止在 setRatio/动画路径分配临时 Vector3/Box3/Matrix4）
const _box = new THREE.Box3()
const _itemBox = new THREE.Box3()
const _size = new THREE.Vector3()
const _center = new THREE.Vector3()
const _itemCenter = new THREE.Vector3()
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

function isStaticBackdrop(node, root) {
  const tokens = []
  for (let cur = node; cur; cur = cur.parent) {
    if (cur.name) tokens.push(cur.name)
    const data = cur.userData || {}
    if (data.isExplodeGuide || data.noExplode || data.isTerrain || data.isBackdrop || data.staticBackdrop) return true
    if (cur === root) break
  }
  const sig = tokens.join(' ').toLowerCase()
  if (/(?:^|[\s_-])(sky|skybox|skydome|backdrop|background|fog|atmosphere|raindrop|raindrops|rain_fx|cloud|terrain|landscape|mountain|road|roadway|pavement|asphalt|grass|lawn|tree|trees|fence|wall_fence|retaining_wall|site_base|ground|ground_plane|water_base|waterbody|water_surface|pipeline_background)(?:$|[\s_-])/.test(sig)) return true
  if (/(天空|天幕|背景|地形|山体|道路|路面|地坪|绿地|草坪|树木|围墙|管廊背景|水体基底)/.test(sig)) return true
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

  // 2. 未显式命中时，仅按构筑物归一化高度确定性分层；同层保持同一工艺层序。
  const count = parts.length
  if (count <= 1) return 0
  const clampedY = Math.max(0, Math.min(0.9999, ny))
  // 顶部对应 parts[0]，底部对应 parts[count - 1]
  let idx = Math.floor((1 - clampedY) * count)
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
    this.diagnostics = null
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

    const candidates = []
    _box.makeEmpty()
    let ignoredStatic = 0
    rootObject.traverse(node => {
      if (node === rootObject || node.name === GUIDE_NAME) return
      if (!isRenderable(node)) return
      if (isStaticBackdrop(node, rootObject)) { ignoredStatic += 1; return }
      candidates.push(node)
      _itemBox.setFromObject(node)
      if (!_itemBox.isEmpty()) _box.union(_itemBox)
    })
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
    // Specs are ordered from the upper works down to the foundation. Separate those layers
    // vertically with a size-aware step and use only a small normalized horizontal reveal.
    const layerStep = Math.max(0.55, Math.min(maxSpan * 0.075, spanY * 0.28, 2.4))
    const radialScale = 0.06
    const maxRadialOffset = Math.min(maxSpan * 0.08, 1.25)

    _rootMat.copy(rootObject.matrixWorld)
    _rootInv.copy(_rootMat).invert()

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
      for (let k = 0; k < list.length; k++) {
        const entry = list[k]
        const node = entry.node
        // Each part group shares the same upward layer offset. Radial reveal is normalized
        // to the root bounds and capped, so matching components stay aligned.
        const layerLift = (spec.parts.length - 1 - pIdx) * layerStep
        const radialX = entry.nx * spanX * 0.5
        const radialZ = entry.nz * spanZ * 0.5
        const radialLength = Math.hypot(radialX, radialZ)
        const radialFactor = radialLength > 1e-5 ? Math.min(radialScale, maxRadialOffset / radialLength) : 0
        _deltaWorld.set(radialX * radialFactor, layerLift, radialZ * radialFactor)
        // 转换到 node.parent 的局部坐标系，防止父节点缩放/旋转导致错位
        if (node.parent) {
          node.parent.updateWorldMatrix(true, false)
          // Transform the world-space lift through the full inverse parent matrix,
          // including rotation and non-uniform scale, without applying translation.
          _parentInv.copy(node.parent.matrixWorld).invert()
          const m = _parentInv.elements
          _deltaLocal.set(
            m[0] * _deltaWorld.x + m[4] * _deltaWorld.y + m[8] * _deltaWorld.z,
            m[1] * _deltaWorld.x + m[5] * _deltaWorld.y + m[9] * _deltaWorld.z,
            m[2] * _deltaWorld.x + m[6] * _deltaWorld.y + m[10] * _deltaWorld.z,
          )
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
    this.diagnostics = {
      candidateCount: candidates.length,
      ignoredStatic,
      includedCount: this.items.length,
      layerStep,
      radialScale,
      maxRadialOffset,
    }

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
      diagnostics: this.getDiagnostics(),
    }
  }

  getExplodedBounds() {
    if (!this.root || !this.items.length) return null
    this.root.updateWorldMatrix(true, true)
    const bounds = new THREE.Box3()
    for (const item of this.items) {
      if (!item.node?.visible) continue
      let visible = true
      for (let parent = item.node.parent; parent; parent = parent.parent) {
        if (!parent.visible) { visible = false; break }
      }
      if (!visible) continue
      _itemBox.setFromObject(item.node)
      if (!_itemBox.isEmpty()) bounds.union(_itemBox)
    }
    return bounds.isEmpty() ? null : bounds.clone()
  }

  getDiagnostics() {
    const visibleCount = this.items.reduce((count, item) => {
      if (!item.node?.visible) return count
      for (let parent = item.node.parent; parent; parent = parent.parent) {
        if (!parent.visible) return count
      }
      return count + 1
    }, 0)
    return { ...(this.diagnostics || {}), visibleCount, bounds: this.getExplodedBounds() }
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
    this.diagnostics = null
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
