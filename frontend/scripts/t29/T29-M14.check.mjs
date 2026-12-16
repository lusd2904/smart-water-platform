export default async ({ root, readFile, join }) => {
  const files = {
    supply: 'src/pages/supply/rural3d/rural_station_model.js',
    wastewater: 'src/pages/rural/rural3d/rural_wwtp_model.js',
  }
  const sources = Object.fromEntries(await Promise.all(Object.entries(files).map(async ([key, path]) => [key, await readFile(join(root, path), 'utf8')])))
  const requireMatch = (source, pattern, label) => { if (!pattern.test(source)) throw new Error('模型契约失败：' + label) }
  for (const [name, source] of Object.entries(sources)) {
    const exports = [...source.matchAll(/^export\s+(?:async\s+)?(?:const|let|var|function|class)\s+([\w$]+)/gm)].map(match => match[1]).sort()
    const expectedExports = name === 'supply' ? 'build,meta' : 'build,meta,updateState'
    if (exports.join(',') !== expectedExports) throw new Error(name + ' 导出契约必须保留 ' + expectedExports)
    if (/\bMath\s*\.\s*random\s*\(/.test(source)) throw new Error(name + ' 使用了 Math.random')
    requireMatch(source, /(?:opts\s*\.\s*lowGpu|simple\s*=\s*!!opts\.lowGpu)/, name + ' 缺少 lowGpu 分支')
    requireMatch(source, /root\.userData\.stages[\s\S]*?root\.userData\.dispose/, name + ' 缺少渐进构建或释放接口')
  }
  const supply = sources.supply, wastewater = sources.wastewater
  for (const [pattern, label] of [
    [/state\.pressQuality === 'good' && Number\.isFinite\(state\.pressMPa\)/, '压力表缺测门控'],
    [/qualityUnavailable = state\.clQuality !== 'good' \|\| state\.turbQuality !== 'good'/, '余氯/浊度缺测门控'],
    [/quality !== 'good' \|\| value == null \|\| !Number\.isFinite\(value\)/, 'PLC 缺测读数门控'],
    [/root\.userData\.setStormLevel[\s\S]*?root\.userData\.setState/, '暴雨联动与状态接口'],
    [/setShellAlpha[\s\S]*?setRoofCut[\s\S]*?userData\.animate[\s\S]*?setStatus[\s\S]*?userData\.dispose/, '供水站 userData 接口'],
  ]) requireMatch(supply, pattern, label)
  for (const [pattern, label] of [
    [/state\.stormRunoff[\s\S]*?inletOverflow\.position\.y/, '调节池液位/暴雨溢流联动'],
    [/root\.userData\.chambers[\s\S]*?root\.userData\.equip[\s\S]*?root\.userData\.lamps/, '污水站设备接口'],
    [/setShellOpacity[\s\S]*?setRoofCut[\s\S]*?setCutProgress[\s\S]*?updateState[\s\S]*?userData\.animate[\s\S]*?userData\.dispose/, '污水站 userData 接口'],
  ]) requireMatch(wastewater, pattern, label)
  for (const marker of ['斜管沉淀蜂窝组件', '消毒加药百叶间', 'sodium-hypochlorite-dosing-skid', 'Recessed concrete cistern', 'press-brake-roof-booster-pumphouse', 'perimeter-enclosure']) requireMatch(supply, new RegExp(marker), '供水站精细构件 ' + marker)
  for (const marker of ['Stainless access risers', 'Dedicated lift-pump guide rails', 'Zoned inlet distribution headers', 'canna-emergent-wetland-stems', 'riverside-weeping-willow-crowns', 'aeration-bubbles']) requireMatch(wastewater, new RegExp(marker), '污水站精细构件 ' + marker)
  return 'T29-M14：双模型导出、lowGpu、确定性布局、SUPF2 缺测门控和动态接口检查通过'
}
