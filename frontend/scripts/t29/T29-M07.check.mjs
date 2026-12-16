export default async function ({ root, readFile, join }) {
  const models = [
    ['disp_pipe_river.js', ['buildPipeRiver'], ['setHydraulic', 'animate', 'tourAnchors', 'lowGpu', 'cutaway']],
    ['disp_pump_storage.js', ['meta', 'buildPumpStorage'], ['setState', 'updateState', 'animate', 'tourAnchors', 'lowGpu', 'tankWindow']],
    ['disp_wwtp_campus.js', ['buildWwtpCampus'], ['setLoad', 'animate', 'tourAnchors', 'lowGpu']],
  ]
  for (const [file, exports, contracts] of models) {
    const path = join(root, 'src', 'pages', 'drainage', 'dispatch3d', 'models', file)
    const source = await readFile(path, 'utf8')
    for (const name of exports) {
      const pattern = name === 'meta'
        ? /export\s+const\s+meta\s*=/
        : new RegExp('export\\s+function\\s+' + name + '\\s*\\(')
      if (!pattern.test(source)) throw new Error(file + ' 缺少导出：' + name)
    }
    if (/Math\.random\s*\(/.test(source)) throw new Error(file + ' 使用非确定性随机数')
    if (!/lowGpu\s*\?/.test(source) && !/opts\.lowGpu/.test(source)) throw new Error(file + ' 缺少 lowGpu 分支')
    for (const contract of contracts) if (!source.includes(contract)) throw new Error(file + ' 缺少兼容契约：' + contract)
  }
  return 'T29-M07：三模型导出名、确定性布局、lowGpu 与半剖/状态回调契约检查通过'
}
