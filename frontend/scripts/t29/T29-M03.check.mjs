export default async ({ root, readFile, join }) => {
  const dir = join(root, 'src/pages/supply/twin3d/models')
  const expected = ['build', 'meta']
  const models = ['v_filter.js', 'ozone_bac.js', 'clear_water_tank.js', 'delivery_pump.js']
  const sources = await Promise.all(models.map(name => readFile(join(dir, name), 'utf8')))

  for (let i = 0; i < models.length; i++) {
    const name = models[i], source = sources[i]
    const exports = [...source.matchAll(/^export\s+(?:async\s+)?(?:const|let|var|function|class)\s+([\w$]+)/gm)]
      .map(match => match[1]).sort()
    if (exports.length !== expected.length || exports.some((item, index) => item !== expected[index])) {
      throw new Error(name + ' 导出名与模型契约不一致')
    }
    if (/\bMath\s*\.\s*random\s*\(/.test(source)) throw new Error(name + ' 使用了 Math.random')
    if (!/!\s*opts\s*\.\s*lowGpu/.test(source) && !/opts\.lowGpu\s*\?/.test(source)) {
      throw new Error(name + ' 缺少 lowGpu 细节降级分支')
    }
  }

  for (const name of ['ozone_bac.js', 'clear_water_tank.js', 'delivery_pump.js']) {
    if (!/userData\.roof\s*=\s*true/.test(sources[models.indexOf(name)])) {
      throw new Error(name + ' 缺少可隐藏 roof 标记')
    }
  }
  const tank = sources[models.indexOf('clear_water_tank.js')]
  if (!/setTankLevel/.test(tank) || !/pct\s*==\s*null/.test(tank)) {
    throw new Error('清水池缺少 setTankLevel 或缺测隐藏逻辑')
  }
  const pump = sources[models.indexOf('delivery_pump.js')]
  if (!/running\s*==\s*null/.test(pump) || !/status\s*!==\s*'run'/.test(pump)) {
    throw new Error('送水泵房缺少运行数据缺测门控')
  }
  return 'T29-M03：4 个模型导出契约、确定性布局、lowGpu、roof 与缺测兼容检查通过'
}
