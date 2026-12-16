export default async ({ root, readFile, join }) => {
  const overview = await readFile(join(root, 'src/pages/supply/Overview.jsx'), 'utf8')
  const layers = await readFile(join(root, 'src/pages/supply/overview/supplyNetLayers.js'), 'utf8')
  const checks = [
    ['/api/supply/v2/network', overview.includes("'/supply/v2/network'")],
    ['diameter based line widths', /widthStops: \[\[100/.test(overview) && /diameter >= 1200/.test(layers)],
    ['ring and facilities layers', /环状配水干网/.test(overview) && /valve_well/.test(layers) && /hydrant/.test(layers)],
    ['facility legend', /阀门井/.test(overview) && /测压点/.test(overview)],
    ['deterministic geometry', !/Math\.random/.test(overview + layers)],
  ]
  const failed = checks.filter(([, ok]) => !ok)
  if (failed.length) throw new Error('T29-N02 static checks failed: ' + failed.map(([name]) => name).join(', '))
  return 'T29-N02：供水拓扑接口、管径分级、设施图例与确定性检查通过'
}
