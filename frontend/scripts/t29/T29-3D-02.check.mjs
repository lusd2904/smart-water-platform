// T29-3D-02：污水厂总图环境与兜底占位模型契约检查
export default async function ({ root, readFile, join }) {
  const read = path => readFile(join(root, path), 'utf8')
  const fail = message => { throw new Error(message) }
  const [site, placeholder, world] = await Promise.all([
    read('src/pages/wwtp/twin3d/site.js'),
    read('src/pages/wwtp/twin3d/placeholder.js'),
    read('src/pages/wwtp/twin3d/world.js'),
  ])
  for (const name of ['siteMaterials', 'buildSite', 'buildOffice', 'buildPowerRoom']) if (!site.includes(`export function ${name}`)) fail(`site.js 缺少 ${name} 导出`)
  if (!placeholder.includes('export function buildPlaceholder')) fail('placeholder.js 缺少 buildPlaceholder 导出')
  if (site.includes('Math.random(') || placeholder.includes('Math.random(')) fail('T29-3D-02 仍使用 Math.random')
  for (const marker of ['t293d02Seeded01', 't293d02AddScaledInstances', 't293d02AddRoadEdges', 'lowGpu']) if (!site.includes(marker)) fail(`site.js 缺少 ${marker} 精修构件`)
  for (const marker of ['radialSegments', 'M.railing', 'M.grating', 'M.steel', 'opts.lowGpu']) if (!placeholder.includes(marker)) fail(`placeholder.js 缺少 ${marker} 兜底细节`)
  if (!world.includes('buildSite(L, this.plant?.name)')) fail('world.js 未接入厂区总图构建')
  if (!world.includes('buildPlaceholder(it.type, opts)')) fail('world.js 未接入兜底占位构建')
  return 'T29-3D-02：厂区道路、周界、门卫、绿化、办公配套与分类占位模型契约通过'
}
