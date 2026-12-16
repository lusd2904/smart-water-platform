export default async ({ root, readFile, join }) => {
  const models = {
    'ags_reactor.js': ['SBR', 'decanter', 'InstancedMesh', '布水', '排泥总管', 'DO、MLSS'],
    'ifas_tank.js': ['buildBioTank', 'InstancedMesh', 'media-sieve', '潜水推流器', '硝化液内回流泵', 'air'],
    'membrane_screen.js': ['mergeGeometries', 'drumPivot', '压力表', '摆线针轮', '现场 PLC'],
  }
  for (const [name, markers] of Object.entries(models)) {
    const path = join(root, 'src/pages/wwtp/twin3d/models', name)
    const source = await readFile(path, 'utf8')
    if (!/^export\s+const\s+meta\s*=/m.test(source)) throw new Error(name + ' 缺少原有 meta 导出')
    if (!/^export\s+function\s+build\s*\(opts\s*=\s*\{\}\)/m.test(source)) throw new Error(name + ' 缺少原有 build(opts = {}) 导出')
    const exports = [...source.matchAll(/^export\s+(?:const|let|var|function|class)\s+([\w$]+)/gm)].map(m => m[1]).sort()
    if (exports.join(',') !== 'build,meta') throw new Error(name + ' 导出名与 T29 契约不一致')
    if (/\bMath\s*\.\s*random\s*\(/.test(source)) throw new Error(name + ' 使用了 Math.random')
    if (!/opts\s*\.\s*lowGpu/.test(source) || !/if\s*\(detail\)/.test(source)) throw new Error(name + ' 缺少 lowGpu 细节降级分支')
    if (!/group\.userData\.animate\s*=\s*\(t,\s*dt,\s*status,\s*stormIntensity\s*=\s*0\)/.test(source)) throw new Error(name + ' animate 参数契约发生变化')
    for (const marker of markers) if (!source.includes(marker)) throw new Error(name + ' 缺少工艺或合批标记：' + marker)
    if (!/PartBuilder|mergeGeometries|InstancedMesh/.test(source)) throw new Error(name + ' 缺少合批或实例化绘制路径')
    if ((source.match(/new THREE\.InstancedMesh/g) || []).length > 3) throw new Error(name + ' 实例网格数量异常，检查 draw call')
  }
  return 'T29-M11：三模型导出、动画、确定性布局、lowGpu 与合批绘制检查通过'
}
