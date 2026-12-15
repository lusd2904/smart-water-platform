const requireText = (source, fragment, label) => {
  if (!source.includes(fragment)) throw new Error(label + ' 缺少场景构件：' + fragment)
}

export default async function ({ root, readFile, join }) {
  const [outfall, underpass] = await Promise.all([
    readFile(join(root, 'src', 'pages', 'drainage', 'flood3d', 'OutfallRiver3D.jsx'), 'utf8'),
    readFile(join(root, 'src', 'pages', 'drainage', 'flood3d', 'UnderpassFlood3D.jsx'), 'utf8'),
  ])

  for (const [name, source] of [['排口河道', outfall], ['下穿立交', underpass]]) {
    if (/Math\.random\s*\(/.test(source)) throw new Error(name + ' 场景使用了非确定性随机数')
    requireText(source, 'new THREE.InstancedMesh', name + ' 场景')
    requireText(source, 'lowGpu ?', name + ' 场景')
  }

  for (const feature of [
    '河床与生态护岸断面', '箱涵、翼墙与铰接拍门', '消能台阶、抛石护坦与截流井',
    '在线监测箱、雷达液位计与水位标识', '河岸浮标与太阳能采样亭',
  ]) requireText(outfall, feature, '排口河道')
  for (const feature of [
    '横截沟', '固定式集水泵井与泵房', 'fx.floodBarriers.visible',
    'warningCase', '限高 4.5m', '电子水尺', 'buildEmergencyPumpTruck',
  ]) requireText(underpass, feature, '下穿立交')

  requireText(outfall, 'export default function OutfallRiver3D({ outfall, section, blackOdor, detail, onClose })', '排口河道导出契约')
  requireText(underpass, 'export default function UnderpassFlood3D({ point, depthCm = 0, rainMmH = 0, manhole, onClose })', '下穿立交导出契约')
  return 'T29-M08：排口河道与下穿立交构件、确定性和 lowGpu 检查通过'
}
