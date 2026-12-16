// T29-M18：供水水质五段模型及动态特效契约检查。
export default async function ({ root, readFile, join }) {
  const fail = message => { throw new Error('T29-M18：' + message) }
  const [model, fx, page] = await Promise.all([
    'src/pages/supply/quality3d/qualityModel.js',
    'src/pages/supply/quality3d/qualityFx.js',
    'src/pages/supply/quality3d/QualityChain3D.jsx',
  ].map(path => readFile(join(root, path), 'utf8')))
  const require = (source, fragments, label) => {
    for (const fragment of fragments) if (!source.includes(fragment)) fail(label + '缺少约定：' + fragment)
  }
  const noRandom = (source, label) => { if (/Math\.random\s*\(/.test(source)) fail(label + '仍使用 Math.random') }

  require(model, [
    'export const STAGES = [', "key: 'source'", "key: 'factory'", "key: 'network'", "key: 'tank'", "key: 'tap'",
    'export const QUALITY_TONES', 'export const valueOf', 'export function stageOf(', 'export function thresholds(',
    'export function outOfRange(', 'export function alertOf(', 'export function stageMean(', 'export function buildQualityStage(builder, index, { lowGpu, palette })',
    'const seg = lowGpu ? 10 : 18', 'lowGpu ? 20 : 32', 'lowGpu ? 2 : 4',
    'Solar buoy: float collar', 'color-coded immersed probes', 'V-shaped filter beds',
    'Waterproofing upstand', 'Wall-mounted emergency eyewash', 'butterfly-valve chamber',
    'Roof tanks read as stainless', 'End-point chlorine analyser tap',
  ], '水质模型')
  require(page, [
    "group.name = 'QualityStage-' + stage.key", 'group.userData.__pickMeta = first',
    'sample.userData.__pickMeta = point', 'buoy.group.userData.__pickMeta = point',
    'const VIEWS =', "all: { label: '全链沙盘'", "factory: { label: '水源与净水厂'",
    "tank: { label: '清水池与二供'", "tap: { label: '居民末梢'",
  ], '水质页面接口')
  require(fx, [
    'export function chlorineColor(', 'export function createChlorineFlow(',
    'export function createQualityBuoy(', 'lowGpu ? 16 : 32', 'lowGpu ? 5 : 8',
    'const count = hasReadings ? (lowGpu ? 2 : 4) : 0', 'const waveGeometry = new THREE.RingGeometry',
    'wave.scale.setScalar(0.72 + phase * 1.35)', 'stormLoad * (0.08 + 0.1 * (1 - t))',
    'const position = new THREE.Vector3(), tangent = new THREE.Vector3(), rotation = new THREE.Quaternion()',
    'axis = new THREE.Vector3(1, 0, 0), vertex = new THREE.Vector3()',
  ], '水质特效')
  noRandom(model, '水质模型'); noRandom(fx, '水质特效')
  const update = fx.slice(fx.indexOf('  function update(t = 0) {'), fx.indexOf('  // Small restrained collars'))
  if (/new\s+THREE\.(?:Vector[23]|Matrix[34]|Quaternion|Color)/.test(update)) fail('流光逐帧更新分配 THREE 临时对象')
  return 'T29-M18：五段设施、拾取/视角接口、lowGpu 降档、暴雨色带、告警脉冲及逐帧零临时向量检查通过'
}
