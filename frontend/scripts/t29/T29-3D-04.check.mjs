export default async ({ root, readFile, join }) => {
  const t293d04City = await readFile(join(root, 'src/pages/cockpit/city3d/CitySandtable3D.jsx'), 'utf8')
  const t293d04Network = await readFile(join(root, 'src/pages/cockpit/city3d/waterNetworkMesh.js'), 'utf8')
  const t293d04Assert = (t293d04Condition, t293d04Message) => {
    if (!t293d04Condition) throw new Error('T29-3D-04：' + t293d04Message)
  }
  for (const t293d04Source of [t293d04City, t293d04Network]) {
    t293d04Assert(!/Math\s*\.\s*random\s*\(|TextureLoader|(?:setTimeout|setInterval)\s*\(/.test(t293d04Source), '不得随机生成、加载外部纹理或新增定时器')
  }
  for (const t293d04Marker of ['export function createCityProjector', 'export default function CitySandtable3D({ plants = EMPTY, zones = EMPTY, events = EMPTY, replay, selectedPlantId, onSelectPlant, onEnterPlant })', '__pickMeta', 'eventSeverity', 'world.shells.userData.buildingCount', 'world.t293d04BuildingLod?.update(engine.camera, engine.controls.target)']) {
    t293d04Assert(t293d04City.includes(t293d04Marker), '保留接口与交互契约 ' + t293d04Marker)
  }
  const t293d04THREE = await import('three')
  const { PartBuilder: t293d04PartBuilder } = await import('../../src/pages/wwtp/twin3d/core/builder.js')
  const { P: t293d04Palette } = await import('../../src/pages/wwtp/twin3d/core/palette.js')
  const { M: t293d04Materials } = await import('../../src/pages/wwtp/twin3d/core/materials.js')
  const { createWaterNetworkMesh: t293d04CreateNetwork } = await import('../../src/pages/cockpit/city3d/waterNetworkMesh.js')
  // Evaluate the non-React scene builders using real Three geometries, without DOM/WebGL.
  const t293d04Builders = new Function('THREE', 'P', 'M', 'PartBuilder', 'cancelAnimationFrame',
    t293d04City.slice(t293d04City.indexOf('const EMPTY'), t293d04City.indexOf('export default function CitySandtable3D')).replace('export function createCityProjector', 'function createCityProjector')
    + '\nreturn { addBuildings, addPlant, t293d04AddCityInfrastructure, createCityProjector, t293d04HashUnit, disposeWorld, CANAL }')(
    t293d04THREE, t293d04Palette, t293d04Materials, t293d04PartBuilder, () => {})
  const t293d04Triangles = t293d04Root => {
    let t293d04Count = 0
    t293d04Root.traverse(t293d04Object => {
      if (t293d04Object.isMesh) t293d04Count += (t293d04Object.geometry.index?.count ?? t293d04Object.geometry.attributes.position.count) / 3 * (t293d04Object.isInstancedMesh ? t293d04Object.count : 1)
    })
    return t293d04Count
  }
  const t293d04Build = t293d04LowGpu => {
    const t293d04World = { t293d04LowGpu, base: new t293d04THREE.Group(), shells: new t293d04THREE.Group(), plants: new t293d04THREE.Group(), effects: [], plantLoads: [], plantRings: [], labels: [] }
    t293d04World.base.add(t293d04World.shells, t293d04World.plants)
    t293d04Builders.t293d04AddCityInfrastructure(t293d04World, t293d04LowGpu)
    t293d04Builders.addBuildings(t293d04World, [], t293d04LowGpu)
    return t293d04World
  }
  const t293d04Normal = t293d04Build(false), t293d04Low = t293d04Build(true), t293d04Repeat = t293d04Build(false)
  const t293d04Colors = { canal: 0x126aaa, supply: 0x2299bb, intercept: 0xaa8800, rain: 0x55aaff }
  const t293d04Plants = ['自来水厂', '污水厂', '泵站', '水库'].map((t293d04Name, t293d04Index) => ({ plant: { id: t293d04Index, name: t293d04Name }, position: new t293d04THREE.Vector3(-30 + t293d04Index * 20, 0, 22) }))
  const t293d04DetailedNetwork = t293d04CreateNetwork({ THREE: t293d04THREE, canal: t293d04Builders.CANAL, lowGpu: false, colors: t293d04Colors, plants: t293d04Plants })
  const t293d04LowNetwork = t293d04CreateNetwork({ THREE: t293d04THREE, canal: t293d04Builders.CANAL, lowGpu: true, colors: t293d04Colors, plants: t293d04Plants })
  try {
    t293d04Assert(t293d04Normal.buildingCount > 100 && t293d04Normal.buildingCount <= 360 && t293d04Low.buildingCount <= 216, '建筑实例预算')
    for (const t293d04Type of ['tower', 'slab', 'factory']) {
      const t293d04Mesh = t293d04Normal.base.getObjectByName('t293d04-building-' + t293d04Type + '-body')
      const t293d04Other = t293d04Repeat.base.getObjectByName(t293d04Mesh.name)
      t293d04Assert(t293d04Mesh.isInstancedMesh && t293d04Mesh.count > 0, '建筑原型 ' + t293d04Type)
      t293d04Assert(t293d04Mesh.instanceMatrix.array.every((t293d04Value, t293d04Index) => t293d04Value === t293d04Other.instanceMatrix.array[t293d04Index]), '相同输入必须生成相同建筑')
    }
    for (const t293d04Name of ['t293d04-lake-revetments', 't293d04-waterfront-boardwalks', 't293d04-boardwalk-rails']) t293d04Assert(t293d04Normal.base.getObjectByName(t293d04Name)?.isInstancedMesh, '岸线和栈道实例化 ' + t293d04Name)
    const t293d04Camera = new t293d04THREE.PerspectiveCamera(), t293d04Target = new t293d04THREE.Vector3()
    t293d04Camera.position.set(0, 0, 200); t293d04Normal.t293d04BuildingLod.update(t293d04Camera, t293d04Target)
    t293d04Assert(!t293d04Normal.base.getObjectByName('t293d04-building-lod-mid').visible, '远景隐藏建筑细节')
    t293d04Camera.position.z = 60; t293d04Normal.t293d04BuildingLod.update(t293d04Camera, t293d04Target); t293d04Low.t293d04BuildingLod.update(t293d04Camera, t293d04Target)
    t293d04Assert(t293d04Normal.base.getObjectByName('t293d04-building-lod-near').visible && !t293d04Low.base.getObjectByName('t293d04-building-lod-near').visible, '近景和低显卡 LOD')
    const t293d04Radius = t293d04Id => t293d04DetailedNetwork.group.getObjectByName('t293d04-route-' + t293d04Id).userData.t293d04Radius
    t293d04Assert(t293d04Radius('intercept') > t293d04Radius('supply') && t293d04Radius('supply') > t293d04Radius('rainwater') && t293d04Radius('rainwater') > t293d04Radius('plant-link-0'), '四类管径必须分级')
    for (const t293d04Name of ['t293d04-network-valve-rings', 't293d04-network-valve-chambers', 't293d04-network-booster-pumps']) t293d04Assert(t293d04DetailedNetwork.group.getObjectByName(t293d04Name)?.isInstancedMesh, '节点必须实例化 ' + t293d04Name)
    t293d04Assert(t293d04DetailedNetwork.hubs.length === 4 && t293d04DetailedNetwork.labels.length === 7, 'labels/hubs 契约')
    t293d04DetailedNetwork.update(2, 0.9)
    const t293d04Pulse = t293d04DetailedNetwork.group.children.find(t293d04Object => t293d04Object.isPoints)
    t293d04Assert(t293d04Pulse.geometry.attributes.position.array.every(Number.isFinite), '流光坐标有限')
    t293d04Assert(t293d04Triangles(t293d04Low.base) < t293d04Triangles(t293d04Normal.base) * 0.7 && t293d04Triangles(t293d04LowNetwork.group) < t293d04Triangles(t293d04DetailedNetwork.group) * 0.5, 'lowGpu 应降低城市和水网面数')
    const t293d04Infrastructure = t293d04Triangles(t293d04Normal.base.getObjectByName('t293d04-city-infrastructure'))
    const t293d04Buildings = t293d04Triangles(t293d04Normal.base.getObjectByName('t293d04-city-buildings'))
    // Charge every new infrastructure/node triangle, all three extra link tubes,
    // and a conservative 600 per refined hub. Credit only the old 360 body+roof boxes.
    let t293d04Added = t293d04Infrastructure + t293d04Buildings - 360 * 24 + 8 * 600 + 3 * 48 * 6 * 2
    for (const t293d04Name of ['t293d04-network-valve-rings', 't293d04-network-valve-chambers', 't293d04-network-booster-pumps']) t293d04Added += t293d04Triangles(t293d04DetailedNetwork.group.getObjectByName(t293d04Name))
    t293d04Assert(t293d04Added <= 20000, '新增三角形保守上界 ' + t293d04Added + ' 超过 20000')
    t293d04Plants.forEach(({ plant: t293d04Plant, position: t293d04Position }) => {
      const t293d04Stage = t293d04Builders.addPlant(t293d04Normal, t293d04Plant, t293d04Position, () => {}, 0)
      t293d04Assert(t293d04Stage.children.some(t293d04Child => t293d04Child.userData.__pickMeta?.plant === t293d04Plant), '厂站拾取契约 ' + t293d04Plant.name)
    })
    const t293d04Project = t293d04Builders.createCityProjector([{ lng: 120.6, lat: 31.3 }])
    t293d04Assert(t293d04Project({ lng: 120.6, lat: 31.3 }).toArray().every(Number.isFinite) && t293d04Builders.t293d04HashUnit('zone') === t293d04Builders.t293d04HashUnit('zone'), '投影和风险相位确定性')
    let t293d04Released = 0, t293d04Owned = 0
    const t293d04Resources = new Set()
    t293d04DetailedNetwork.group.traverse(t293d04Object => { if (t293d04Object.geometry) t293d04Resources.add(t293d04Object.geometry); for (const t293d04Material of [t293d04Object.material].flat().filter(Boolean)) t293d04Resources.add(t293d04Material) })
    for (const t293d04Resource of t293d04Resources) { t293d04Owned++; t293d04Resource.addEventListener('dispose', () => t293d04Released++) }
    t293d04DetailedNetwork.dispose(); t293d04DetailedNetwork.dispose()
    t293d04Assert(t293d04Released === t293d04Owned, '几何与共享材质仅释放一次')
    return 'T29-3D-04：构件、确定性、LOD、四级管径、拾取与释放通过；新增面数保守上界 ' + t293d04Added
  } finally {
    t293d04DetailedNetwork.dispose(); t293d04LowNetwork.dispose()
    for (const t293d04World of [t293d04Normal, t293d04Low, t293d04Repeat]) t293d04Builders.disposeWorld(t293d04World)
  }
}
