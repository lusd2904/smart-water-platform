export default async ({ root, readFile, join }) => {
  const models = [
    {
      path: 'src/pages/hydro/gate3d/hyd_sluice_gate.js',
      exports: ['meta', 'build'],
      lowGpu: [/const lowGpu = !!opts\.lowGpu/, /lowGpu \? 24 : 56/],
    },
    {
      path: 'src/pages/hydro/dam3d/models/hyd_dam_spillway.js',
      exports: ['meta', 'build'],
      lowGpu: [/chuteGeometry\(centerZ, width = 5\.2, lowGpu = false\)/, /lowGpu \? 12 : 24/, /opts\.lowGpu \? 8 : 12/],
    },
    {
      path: 'src/pages/hydro/dam3d/models/hyd_gate_discharge.js',
      exports: ['meta', 'build'],
      lowGpu: [/radialGateGeometry\(radius = 3\.25, width = 5\.05, lowGpu = false\)/, /lowGpu \? 12 : 20/, /rows = lowGpu \? 9 : 18/],
    },
  ]
  for (const model of models) {
    const source = await readFile(join(root, model.path), 'utf8')
    const actual = [...source.matchAll(/^export\s+(?:async\s+)?(?:const|let|var|function|class)\s+([\w$]+)/gm)]
      .map(match => match[1]).sort()
    const expected = [...model.exports].sort()
    if (actual.length !== expected.length || actual.some((value, index) => value !== expected[index])) {
      throw new Error(model.path + ' 导出名与 T29-M15 契约不一致')
    }
    if (/\bMath\s*\.\s*random\s*\(/.test(source)) throw new Error(model.path + ' 使用了 Math.random')
    if (!/LOW_GPU_TRIANGLE_BUDGET\s*=\s*20000/.test(source)) throw new Error(model.path + ' 缺少 2 万三角面预算声明')
    for (const pattern of model.lowGpu) {
      if (!pattern.test(source)) throw new Error(model.path + ' 缺少低显卡降面配置：' + pattern)
    }
  }
  return 'T29-M15：3 个水利模型导出契约、确定性构件、低显卡降面与 2 万三角面预算声明检查通过'
}
