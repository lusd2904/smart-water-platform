export default async ({ root, readFile, join }) => {
  const models = [
    'src/pages/wwtp/twin3d/models/bar_screen.js',
    'src/pages/wwtp/twin3d/models/fine_screen_grit.js',
    'src/pages/wwtp/twin3d/models/buffer_tank.js',
  ]

  for (const file of models) {
    const source = await readFile(join(root, file), 'utf8')
    if (!/\bexport\s+const\s+meta\b/.test(source) || !/\bexport\s+function\s+build\s*\(/.test(source)) {
      throw new Error(file + ' must retain its meta and build exports')
    }
    if (/\bMath\s*\.\s*random\s*\(/.test(source)) throw new Error(file + ' must not use Math.random')
    if (!/\blowGpu\b/.test(source)) throw new Error(file + ' must provide a lowGpu branch')
  }

  return 'T29-M10: all three WWTP models retain exports and deterministic lowGpu branches'
}
