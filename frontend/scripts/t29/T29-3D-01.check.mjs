// T29-3D-01：污水深床滤池、UV 渠与次氯酸钠发生/投加单元契约检查。
export default async function ({ root, readFile, join }) {
  const fail = message => { throw new Error('T29-3D-01：' + message) }
  const files = {
    deep: 'src/pages/wwtp/twin3d/models/deep_bed_filter.js',
    uv: 'src/pages/wwtp/twin3d/models/uv_channel.js',
    hypo: 'src/pages/wwtp/twin3d/models/hypo_disinfect.js',
  }
  const [deep, uv, hypo] = await Promise.all(Object.values(files).map(path => readFile(join(root, path), 'utf8')))
  const require = (source, snippets, label) => {
    for (const snippet of snippets) if (!source.includes(snippet)) fail(label + '缺少约定构件：' + snippet)
  }
  const noRandom = (source, label) => { if (/Math\.random\s*\(/.test(source)) fail(label + '仍使用非确定随机数') }
  const signature = (source, label, size) => {
    require(source, ['export const meta = {', 'export function build(opts = {})', 'group.userData.size = meta.size', 'group.userData.labelAnchor =', 'group.userData.equip =', 'group.userData.animate = (t, dt, status, stormIntensity = 0)'], label)
    if (!source.includes(size)) fail(label + '的 meta.size 已改变')
  }

  signature(deep, '深床滤池', 'size: { w: 40, d: 19, h: 7.6 }')
  signature(uv, 'UV 渠', 'size: { w: 19, d: 5.8, h: 3.2 }')
  signature(hypo, '次钠接触池', 'size: { w: 25.0, d: 12.6, h: 5.0 }')
  for (const [source, label] of [[deep, '深床滤池'], [uv, 'UV 渠'], [hypo, '次钠接触池']]) {
    noRandom(source, label)
    require(source, ['const lowGpu = Boolean(opts.lowGpu || opts.engine?.lowGpu || opts.lowEnd)', 'function t293d01Builder(lowGpu)'], label)
    if (/new\s+THREE\.(?:GLTFLoader|TextureLoader|ImageBitmapLoader)\b|fetch\s*\(/.test(source)) fail(label + '引入了外部资源加载')
  }

  require(deep, [
    'const NCOL = 3, NROW = 2', 'function t293d01WeirTeeth', 'const troughEnd =', 'const gravel =', 'const filterBrick =',
    'const lateralCount = lowGpu ? 4 : 8', 'const t293d01Random = () =>', 'const NB = lowGpu ? 128 : 640',
    'new THREE.PlaneGeometry(CW * 0.88, cells[0].len * 0.86, lowGpu ? 6 : 16',
    'const meterY = yBw', 'for (let coil = 0; coil < 3; coil++)',
  ], '深床滤池')
  require(uv, [
    'const BANKS = [-4.6, -1.6], NMOD = 6, NLAMP = 8', 'const weirX = XU1 + 0.25', 'const uviProbe = new THREE.Group()',
    'const uviX = XU1 - 0.35', 'const uviProbeZ = Z1 - 0.22', 'uviHit.position.set(0, TOP + 0.16, (uviZ + uviProbeZ) / 2)',
    'const hose = new THREE.CatmullRomCurve3(hosePoints)', 'wp.boxC(0.075, 0.075, Z1 - Z0',
    'uvLight = lowGpu ? null : new THREE.PointLight', 'blending: lowGpu ? THREE.NormalBlending : THREE.AdditiveBlending',
    'w.position.x = (s - 0.5) * (LAMP_L - 0.12)', 'roof.userData.roof = true',
  ], 'UV 渠')
  require(hypo, [
    'function t293d01PerforatedWallGeometry(lowGpu)', 'shape.holes.push(hole)', 'const t293d01Generation = new THREE.Group()',
    '现场电解次氯酸钠制备撬', 'const t293d01SkidZ = 4.25', '双罐软水器', 'const t293d01Glass =',
    'plateIndex < (lowGpu ? 5 : 9)', '排氢风机/立管', 'const enclosure = new THREE.Group()',
    'const roofGroup = new THREE.Group()', "equip.push({ key: 'hypo-generation-skid'",
    'pb.cyl(0.11, 0.62, px + 0.48', 'for (let mark = 0; mark < (lowGpu ? 3 : 6); mark++)',
  ], '次钠接触池')

  return 'T29-3D-01：3 个模型保留 meta/build、尺寸与动态契约；滤床剖面、UV 模块/清洗/液位机构、次钠电解撬和 lowGpu 分支通过'
}
