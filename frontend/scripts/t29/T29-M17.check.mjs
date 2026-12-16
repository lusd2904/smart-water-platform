import assert from 'node:assert/strict'
import { pathToFileURL } from 'node:url'

// Build actual Three.js geometry in Node; only canvas text drawing is stubbed.
export default async function ({ root, readFile, join }) {
  const names = ['sec_tank', 'sec_skid', 'sec_room']
  const sources = await Promise.all(names.map(name => readFile(join(root, 'src/pages/supply/sec3d', name + '.js'), 'utf8')))
  for (const [i, source] of sources.entries()) {
    assert.deepEqual([...source.matchAll(/^export\s+(?:const|function)\s+(\w+)/gm)].map(m => m[1]).sort(), ['build', 'meta'], names[i] + ' exports')
    assert.ok(!/Math\s*\.\s*random\s*\(/.test(source), names[i] + ' deterministic coordinates')
    assert.ok(source.includes('sceneMaterials(STANDARD_M, opts.lowGpu)'), names[i] + ' lowGpu materials')
  }
  assert.ok(sources[0].includes('water.visible = t29supfKnown') && sources[0].includes('current.tankPct != null'), 'T29-SUPF level gate')
  assert.ok(sources[2].includes('if (opts.lowGpu) wallFinish = sceneMaterial'), 'T26-FIX-14a lowGpu wall')
  const previousDocument = Object.getOwnPropertyDescriptor(globalThis, 'document')
  const needsCanvas = typeof globalThis.document?.createElement !== 'function'
  if (needsCanvas) Object.defineProperty(globalThis, 'document', { configurable: true, value: { createElement: tag => {
    assert.equal(tag, 'canvas')
    return { width: 0, height: 0, getContext: () => ({
      fillRect() {}, strokeRect() {}, beginPath() {}, moveTo() {}, lineTo() {}, stroke() {}, fillText() {},
      createLinearGradient: () => ({ addColorStop() {} }),
    }) }
  } } })
  const geometries = new Set(), materials = new Set(), textures = new Set()
  const own = model => {
    model.traverse(mesh => {
      if (!mesh.isMesh) return
      geometries.add(mesh.geometry)
      for (const material of Array.isArray(mesh.material) ? mesh.material : [mesh.material]) {
        materials.add(material)
        for (const value of Object.values(material)) if (value?.isTexture) textures.add(value)
      }
    })
    return model
  }
  const fingerprint = model => {
    model.updateMatrixWorld(true)
    const out = []
    model.traverse(mesh => {
      if (!mesh.isMesh) return
      let hash = 2166136261
      for (const n of mesh.geometry.attributes.position.array) hash = Math.imul(hash ^ Math.round(n * 1e6), 16777619) >>> 0
      out.push([mesh.name, hash, mesh.geometry.attributes.position.count, mesh.geometry.index?.count, mesh.matrixWorld.toArray(), mesh.isInstancedMesh ? Array.from(mesh.instanceMatrix.array) : null])
    })
    return JSON.stringify(out)
  }
  const inspect = (model, lowGpu) => {
    let triangles = 0, meshes = 0
    const objects = new Set(); model.traverse(object => objects.add(object))
    model.updateMatrixWorld(true)
    model.traverse(mesh => {
      if (!mesh.isMesh) return
      meshes++
      const p = mesh.geometry.attributes.position
      assert.ok(p.count > 0 && p.array.every(Number.isFinite), model.name + ' finite vertices')
      assert.ok(mesh.matrixWorld.elements.every(Number.isFinite), model.name + ' finite transforms')
      if (mesh.isInstancedMesh) {
        assert.equal(mesh.instanceMatrix.count, mesh.count, 'instance capacity')
        assert.ok(mesh.instanceMatrix.array.every(Number.isFinite))
        if (mesh.instanceColor) assert.equal(mesh.instanceColor.count, mesh.count, 'instance color capacity')
      }
      triangles += (mesh.geometry.index?.count ?? p.count) / 3 * (mesh.isInstancedMesh ? mesh.count : 1)
      for (const material of Array.isArray(mesh.material) ? mesh.material : [mesh.material]) {
        assert.ok(material?.isMaterial)
        if (lowGpu) assert.ok(!material.isMeshStandardMaterial && !material.isMeshPhysicalMaterial, model.name + ' lowGpu PBR')
      }
    })
    assert.ok(meshes < 150, model.name + ' draw-call budget')
    for (const item of model.userData.equip) assert.ok(objects.has(item.object) && item.object.userData.__equip, item.key + ' equip reference')
    return { triangles, meshes }
  }
  try {
    const modules = await Promise.all(names.map(name => import(pathToFileURL(join(root, 'src/pages/supply/sec3d', name + '.js')).href)))
    const counts = []
    for (const lowGpu of [false, true]) {
      const built = modules.map(({ build }, i) => own(build({ id: names[i], lowGpu })))
      const repeat = modules.map(({ build }, i) => own(build({ id: names[i], lowGpu })))
      built.forEach((model, i) => assert.equal(fingerprint(model), fingerprint(repeat[i]), names[i] + ' repeatable geometry'))
      counts.push(built.map(model => inspect(model, lowGpu)))
      const [tank, skid, room] = built
      assert.deepEqual(tank.userData.size, { w: 5, d: 4, h: 3.25 })
      assert.deepEqual(skid.userData.size, { w: 6.5, d: 3.4, h: 2.8 })
      assert.deepEqual(room.userData.size, { w: 14, d: 10, h: 4.8 })
      assert.equal(tank.userData.shell[0].isInstancedMesh, true)
      for (const name of ['鹅颈防虫防尘呼吸帽', '不锈钢爬梯与顶部防坠护笼', '进水电动液压水位控制阀', '磁翻板远传液位计', '紫外自洁消毒指示灯']) assert.ok(tank.getObjectByName(name), name)
      const tankEquip = tank.userData.equip.find(item => item.key === 'tank').object
      assert.equal(tank.userData.equip.find(item => item.key === 'tank-cleaner').object, tankEquip)
      const water = tankEquip.children.find(mesh => mesh.geometry?.type === 'BoxGeometry' && mesh.userData.noPick)
      const surface = tankEquip.children.find(mesh => mesh.geometry?.type === 'PlaneGeometry' && mesh.userData.noPick)
      assert.ok(water && surface); assert.equal(water.visible, false)
      tank.userData.updateState({ tankPct: 65 }); tank.userData.animate(1, 1)
      assert.equal(water.visible, true); assert.equal(surface.visible, true)
      assert.ok(water.scale.y > 1 && surface.position.y > 1.5)
      const cells = tank.getObjectByName('磁翻板远传液位计')
      assert.equal(cells.count, 24)
      assert.notDeepEqual(Array.from(cells.instanceColor.array.slice(0, 3)), Array.from(cells.instanceColor.array.slice(-3)), 'flaps track level')
      tank.userData.setOpacity(.3); assert.ok(tank.userData.shell.every(mesh => mesh.material.opacity === .3))
      tank.userData.updateState({ tankPct: null }); tank.userData.animate(2, .1)
      assert.equal(water.visible, false); assert.equal(surface.visible, false)
      tank.userData.updateState({ tankPct: 0 }); tank.userData.animate(3, 1); assert.equal(water.visible, true, 'real zero level')
      const pumps = skid.userData.equip.filter(item => item.category === '水泵')
      assert.equal(pumps.length, 4)
      const shaft = skid.getObjectByName('shaft-1')
      skid.userData.animate(1, .1); assert.equal(shaft.rotation.y, 0)
      skid.userData.updateState({ pumpsRunning: 2, pumpsTotal: 4, pumpsFault: 1, outP: .5 }); skid.userData.animate(2, .1)
      assert.equal(pumps[0].object.userData.status, 'run'); assert.equal(pumps[3].object.userData.status, 'fault'); assert.ok(shaft.rotation.y > 0)
      const angle = shaft.rotation.y
      skid.userData.updateState({ outP: null }); skid.userData.animate(3, .1); assert.equal(shaft.rotation.y, angle)
      for (const key of ['uv', 'water-quality', 'sump-pump', 'reader', 'camera', 'dehumidifier', 'door', 'flood', 'smoke']) assert.ok(room.userData.equip.find(item => item.key === key), key)
      const door = room.userData.equip.find(item => item.key === 'door').object
      const rings = room.userData.equip.find(item => item.key === 'flood').object.children.filter(mesh => mesh.geometry?.type === 'RingGeometry')
      const smokeLamp = room.userData.equip.find(item => item.key === 'smoke').object.children.find(mesh => mesh.geometry?.type === 'SphereGeometry')
      assert.ok(rings.every(ring => !ring.visible))
      room.userData.updateState({ doorOpen: true, floodAlarm: true, smokeAlarm: true }); room.userData.animate(1, 1)
      assert.ok(door.rotation.y > 1); assert.ok(rings.every(ring => ring.visible))
      const alarmColor = smokeLamp.material.color.getHex()
      room.userData.animate(2, 1, { doorOpen: false, floodAlarm: false, smokeAlarm: false })
      assert.ok(door.rotation.y < .1); assert.ok(rings.every(ring => !ring.visible)); assert.notEqual(smokeLamp.material.color.getHex(), alarmColor)
    }
    for (let i = 0; i < names.length; i++) {
      assert.ok(counts[1][i].triangles < counts[0][i].triangles, names[i] + ' lowGpu reduction')
      assert.ok(counts[1][i].triangles < 20000, names[i] + ' lowGpu budget: ' + counts[1][i].triangles)
    }
    return 'T29-M17：确定性、equip/导出/尺寸、lowGpu 材质与预算、液位/水泵/门禁水浸烟感运行检查通过；lowGpu 三角面 ' + counts[1].map((stats, i) => names[i] + '=' + stats.triangles).join('、')
  } finally {
    geometries.forEach(geometry => geometry.dispose()); textures.forEach(texture => texture.dispose())
    const { M } = await import(pathToFileURL(join(root, 'src/pages/wwtp/twin3d/core/materials.js')).href)
    const shared = new Set(Object.values(M)); materials.forEach(material => { if (!shared.has(material)) material.dispose() })
    if (needsCanvas) { if (previousDocument) Object.defineProperty(globalThis, 'document', previousDocument); else delete globalThis.document }
  }
}
