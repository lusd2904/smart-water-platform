export default async ({ root, readFile, join }) => {
  const files = [
    ['ps_wetwell.js', ['gateDetail', 'flowDetail', 'screenChain']],
    ['ps_pumps_crane.js', ['craneSupports', 'M.rubber', 'TorusGeometry', 'hoistChains', 'discharge-pressure-gauge']],
    ['ps_storage_tank.js', ['sumpDetail', 'odorMonitor', 'vents.cyl']],
    ['ps_prefab.js', ['shellRibs', 'hatchDetail', 'emergency-alarm-pole']],
  ]
  for (const [name, markers] of files) {
    const source = await readFile(join(root, 'src/pages/drainage/pump3d/models', name), 'utf8')
    if (!/export\s+const\s+meta/.test(source) || !/export\s+function\s+build\s*\(opts\s*=\s*\{\}\)/.test(source)) throw new Error(name + ' 导出契约缺失')
    if (/Math\.random\s*\(/.test(source)) throw new Error(name + ' 不得使用 Math.random')
    if (!/lowGpu/.test(source)) throw new Error(name + ' 缺少 lowGpu 分支')
    for (const marker of markers) if (!source.includes(marker)) throw new Error(name + ' 缺少工业构件：' + marker)
  }
  return 'T29-M13：四个泵站模型导出、确定性、lowGpu 与工业构件检查通过'
}
