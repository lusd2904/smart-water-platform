export default async ({ root, readFile, join }) => {
  const expected = {
    'aao_tank.js': ['meta', 'rng', 'canvasTex', 'uvBox', 'wall', 'bioMats', 'railing', 'railingBroken', 'pipe', 'flange', 'pipeRun', 'valve', 'walkway', 'stair', 'makeMixer', 'bubbleField', 'boilField', 'waterSurface', 'signBoards', 'controlBox', 'setLamp', 'runK', 'buildBioTank', 'build'],
    'circular_clarifier.js': ['meta', 'build'],
    'high_eff_sed.js': ['meta', 'build'],
    'mbr_tank.js': ['meta', 'build'],
  }
  for (const [name, exports] of Object.entries(expected)) {
    const source = await readFile(join(root, 'src/pages/wwtp/twin3d/models', name), 'utf8')
    const actual = [...source.matchAll(/^export\s+(?:async\s+)?(?:const|let|var|function|class)\s+([\w$]+)/gm)]
      .map(match => match[1]).sort()
    if (actual.length !== exports.length || actual.some((item, index) => item !== [...exports].sort()[index])) {
      throw new Error(name + ' 导出名与 T29 基线不一致')
    }
    if (/\bMath\s*\.\s*random\s*\(/.test(source)) throw new Error(name + ' 使用了 Math.random')
    if (!/!\s*opts\s*\.\s*lowGpu/.test(source)) throw new Error(name + ' 缺少 lowGpu 细节降级分支')
  }
  return 'T29-M12：4 个模型导出契约、确定性布局与 lowGpu 降级检查通过'
}
