// T29-3D-07：流域等雨量场与堤防渗流细部静态契约。
export default async function t29d07Check({ root, readFile, join }) {
  const read = path => readFile(join(root, path), 'utf8')
  const fail = message => { throw new Error(message) }
  const [rain, seepage] = await Promise.all([
    read('src/pages/hydro/safety3d/RainField3D.jsx'),
    read('src/pages/hydro/levee3d/hyd_seepage_hazard.js'),
  ])

  if (!rain.includes('export function interpolateRainIDW')) fail('interpolateRainIDW 导出丢失')
  if (!rain.includes('export default function RainField3D')) fail('RainField3D 默认导出丢失')
  for (const token of ['InstancedMesh', 'stationGeometry', 'partEntries', "mast: 'mast'", "gauge: 'gauge'", "slatX: 'slatX'", "panel: 'panel'", "rtu: 'rtu'", "windCup: 'windCup'", "lightningTip: 'lightningTip'"]) {
    if (!rain.includes(token)) fail('测站批量构件缺失：' + token)
  }
  for (const token of ['microDam', 'radarSweep', 'radarClouds', 'hydrography', '分层雷达扫描圈', 'confluences']) {
    if (!rain.includes(token)) fail('流域场景构件缺失：' + token)
  }
  if (!rain.includes('lowGpu') || !rain.includes('continuous: !lowGpu')) fail('雨量场缺少 lowGpu 分支')
  if (/Math\.random\s*\(/.test(rain)) fail('雨量场禁止使用 Math.random()')
  if (/createTexture|TextureLoader|\.jpe?g|\.png|\.webp/i.test(rain)) fail('雨量场禁止外部纹理')

  for (const token of ['export const meta', 'export function buildHazards', 'export const build = buildHazards', 'seepageReadings', 'updateLevel', 'updateState', 'setConditions', 'PIEZOMETERS']) {
    if (!seepage.includes(token)) fail('渗流模型兼容构件缺失：' + token)
  }
  for (const token of ['graduations', 'const cap =', 'GNSS 太阳能观测墩', 'filterWall', 'anchorBags', 'bagCount']) {
    if (!seepage.includes(token)) fail('堤防险情细部缺失：' + token)
  }
  if (!seepage.includes('lowGpu')) fail('堤防模型缺少 lowGpu 分支')
  if (/Math\.random\s*\(/.test(seepage)) fail('堤防模型禁止使用 Math.random()')
  if (/createTexture|TextureLoader|\.jpe?g|\.png|\.webp/i.test(seepage)) fail('堤防模型禁止外部纹理')

  return 'T29-3D-07：测站、河网微缩坝、雷达云层与堤防渗流险情细部契约通过'
}
