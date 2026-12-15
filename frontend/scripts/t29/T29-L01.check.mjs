export default async function ({ root, readFile, join }) {
  const read = path => readFile(join(root, path), 'utf8')
  const [overview, region, city, css] = await Promise.all([
    read('src/pages/cockpit/Overview.jsx'),
    read('src/pages/cockpit/Region.jsx'),
    read('src/pages/cockpit/CityTwin.jsx'),
    read('src/pages/cockpit/cockpit.css'),
  ])
  if (!overview.includes('bottom="calc(var(--hud-copilot-safe-h, 60px) + 22px)"') || !css.includes('calc((100vh - 280px)/4)')) {
    throw new Error('overview 左侧栏没有受限于视口高度')
  }
  const screens = overview + region + city + css
  if (!screens.includes('var(--hud-copilot-safe-h, 60px)') || !screens.includes('var(--hud-copilot-safe-w, 200px)')) {
    throw new Error('驾驶舱没有同时引用 copilot 安全区高度和宽度变量')
  }
  return 'T29-L01：总览栏高约束和 copilot 安全区引用检查通过'
}
