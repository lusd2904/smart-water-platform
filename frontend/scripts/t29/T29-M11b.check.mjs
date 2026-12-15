export default async function ({ root, readFile, join }) {
  const models = ['blower_house', 'deodor', 'dosing_house', 'sludge_dewater']
  for (const name of models) {
    const path = join(root, 'src', 'pages', 'wwtp', 'twin3d', 'models', name + '.js')
    const source = await readFile(path, 'utf8')
    if (!/export\s+const\s+meta\s*=/.test(source)) throw new Error(name + ' 缺少原有 meta 导出')
    if (!/export\s+function\s+build\s*\(/.test(source)) throw new Error(name + ' 缺少原有 build 导出')
    if (/Math\.random\s*\(/.test(source)) throw new Error(name + ' 使用了不确定随机数')
    if (!/opts\.lowGpu/.test(source) || !/if\s*\(detail\)/.test(source)) throw new Error(name + ' 缺少 lowGpu 细节分支')
  }
  return 'T29-M11b：四个模型导出、确定性布局与 lowGpu 分支检查通过'
}
