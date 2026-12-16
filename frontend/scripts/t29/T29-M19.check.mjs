// T29-M19：坝体安全监测断面与复式堤防工程细节、动态联动和低 GPU 契约。
export default async ({ root, readFile, join }) => {
  const read = path => readFile(join(root, path), 'utf8')
  const [dam, levee, hazards] = await Promise.all([
    read('src/pages/hydro/safety3d/DamSafety3D.jsx'),
    read('src/pages/hydro/levee3d/hyd_levee_section.js'),
    read('src/pages/hydro/levee3d/hyd_seepage_hazard.js'),
  ])
  const requireText = (text, token, label) => { if (!text.includes(token)) throw new Error('T29-M19 契约失败：' + label) }
  for (const [source, label] of [[dam, '大坝模型'], [levee, '堤防断面']]) {
    if (/\bMath\s*\.\s*random\s*\(/.test(source)) throw new Error('T29-M19 禁止非确定随机布局：' + label)
  }
  for (const token of [
    'export default function DamSafety3D', 'safetyPoints = []', 'onPickPoint', 'stormRef.current.hydraulics',
    'createUpliftEnvelope', '帷幕与排水折减扬压力面', '扬压力向上矢量杆', 'updatePressure = (level, stress)',
    '多排扬压力孔与孔隙水压力探头', '正倒垂线观测房与视准线墩', '消力池护坦与尾坎',
    'engine.lowGpu', 'onePerFrame: true', "window.addEventListener('sw:twin3d-theme'",
  ]) requireText(dam, token, token)
  requireText(dam, 'const dummy = new THREE.Object3D(), tint = new THREE.Color()', '压力矢量闭包复用变换和颜色对象')
  requireText(dam, 'anchor: (() => { const position = new THREE.Vector3()', '场景标牌锚点复用位置向量')
  requireText(dam, 'const xRows = lowGpu ? 3 : 7', '扬压力实例数具有 lowGpu 降档')
  requireText(dam, 'new THREE.PlaneGeometry(17.4, 9.1, lowGpu ? 6 : 18, lowGpu ? 12 : 36)', '扬压力曲面网格具有 lowGpu 降档')

  for (const token of [
    'export const meta', 'export const PROFILE', 'export async function build(opts = {})',
    'group.userData.updateState', 'group.userData.animate', 'opts.lowGpu', 'markerAtlasTexture',
    '迎水坡六角联锁混凝土护坡块', '千米里程碑', '太阳能防汛巡查路灯', '浪墙',
    '浆砌石护脚与抛石防冲槽', '坡脚反滤贴坡排水体', '复式戗台草坡', '粘土截水槽与心墙嵌固',
    '堤脚渗压测压管观测井', '标准化防汛物资储备站', '尺寸坐标体系',
  ]) {
    if (token === '千米里程碑') requireText(levee, "i < 4 ? 'K1+' + String(i * 250)", 'K1+000 至 K2+000 千米里程碑')
    else if (token === '浪墙') requireText(levee, 'shellParts.box(64, 1.08, 0.42', '连续混凝土防浪墙')
    else if (token === '复式戗台草坡') requireText(levee, '背水侧马道草皮', '复式戗台草皮护坡')
    else if (token === '尺寸坐标体系') { requireText(levee, 'size: { w: 64, d: 52, h: 15 }', '既有尺寸'); requireText(levee, '[[-21, 0], [-3.5, 10]', '既有断面坐标') }
    else requireText(levee, token, token)
  }
  for (const token of ['PIEZOMETERS', 'seepageState', 'setConditions', 'updateLevel', 'updateState']) {
    requireText(hazards, token, '兼容既有渗流险情接口：' + token)
  }
  // Exercise the actual envelope code with Three.js: finite geometry, six-step
  // monotonic response, stable GPU buffers and a lower lowGpu geometry budget.
  const THREE = await import('three')
  const helperStart = dam.indexOf('function upliftHead('), helperEnd = dam.indexOf('function damParts(')
  if (helperStart < 0 || helperEnd <= helperStart) throw new Error('T29-M19 扬压力函数边界丢失')
  const helpers = new Function('THREE', 'mat', dam.slice(helperStart, helperEnd) + '; return { upliftHead, createUpliftEnvelope };')(
    THREE, (color, opacity, extra) => new THREE.MeshStandardMaterial({ color, opacity, transparent: opacity < 1, ...extra }),
  )
  const triangles = object => {
    let count = 0
    object.traverse(node => { if (node.geometry) count += (node.geometry.index?.count ?? node.geometry.attributes.position.count) / 3 * (node.isInstancedMesh ? node.count : 1) })
    return count
  }
  let fullBudget = 0
  for (const lowGpu of [false, true]) {
    const group = helpers.createUpliftEnvelope(lowGpu), [surface, shafts, tips] = group.children
    const positions = surface.geometry.attributes.position, buffer = positions.array
    const shaftBuffer = shafts.instanceMatrix.array, tipBuffer = tips.instanceMatrix.array
    let previousHeel = -Infinity, previousHeight = -Infinity
    try {
      for (let step = 0; step <= 5; step++) {
        const stress = step / 5, level = 2.6 + step * .29
        const heel = helpers.upliftHead(-4.2, level, stress), toe = helpers.upliftHead(4.9, level, stress)
        if (!(heel > toe && toe > 0 && heel > previousHeel)) throw new Error('T29-M19 六档水头响应/坝踵坝趾关系错误')
        previousHeel = heel; group.userData.updatePressure(level, stress)
        const height = shafts.instanceMatrix.array[5]
        if (height <= previousHeight) throw new Error('T29-M19 压力矢量未随六档水位增大')
        previousHeight = height
        for (const values of [positions.array, shafts.instanceMatrix.array, tips.instanceMatrix.array]) {
          if (!values.every(Number.isFinite)) throw new Error('T29-M19 压力曲面/矢量出现非有限值')
        }
        if (positions.array !== buffer || shafts.instanceMatrix.array !== shaftBuffer || tips.instanceMatrix.array !== tipBuffer) throw new Error('T29-M19 更新时替换了 GPU 缓冲')
        const version = positions.version; group.userData.updatePressure(level, stress)
        if (positions.version !== version) throw new Error('T29-M19 稳态重复上传曲面缓冲')
      }
      if (lowGpu && triangles(group) >= fullBudget) throw new Error('T29-M19 lowGpu 面数未降低')
      if (!lowGpu) fullBudget = triangles(group)
    } finally {
      const materials = new Set()
      group.traverse(object => { object.geometry?.dispose(); if (object.material) materials.add(object.material) })
      materials.forEach(material => material.dispose())
    }
  }
  return 'T29-M19：大坝扬压力与观测廊道、堤防工程细部、既有接口、六档动态缓冲与 lowGpu 降面检查通过'
}
