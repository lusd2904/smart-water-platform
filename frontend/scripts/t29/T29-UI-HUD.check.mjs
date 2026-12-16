// T29-UI-HUD：全站 3D 舞台公共悬浮微件精致化、防遮挡安全区与导出契约检查。
export default async function ({ root, readFile, join }) {
  const [storm, weather, introModal, introCss, twinIndex] = await Promise.all([
    'src/components/twin3d/StormSimBar.jsx',
    'src/components/twin3d/WeatherBadge.jsx',
    'src/components/twin3d/intro/SceneIntroModal.jsx',
    'src/components/twin3d/intro/intro.css',
    'src/components/twin3d/index.js',
  ].map(path => readFile(join(root, path), 'utf8')))

  const require = (ok, label) => {
    if (!ok) throw new Error('T29-UI-HUD：' + label)
  }

  // 1. StormSimBar 契约、安全区与折叠胶囊检查
  require(/export\s+function\s+StormSimBar\s*\(\{\s*scope\s*=\s*'flood',\s*compact\s*=\s*false/.test(storm), 'StormSimBar 必须保留原有具名导出及 scope/compact props 契约')
  require(/export\s+default\s+StormSimBar\b/.test(storm), 'StormSimBar 必须保留默认导出')
  require(storm.includes('STORM_PRESETS') && storm.includes('useStormSim') && storm.includes('本地暴雨一体化推演（非现场远控）'), 'StormSimBar 必须保留 6 档预设、统一事件源与本地推演口径说明')
  require(storm.includes('--hud-copilot-safe-h'), 'StormSimBar 必须引用 --hud-copilot-safe-h 避让底部 AI 胶囊安全区')
  require(storm.includes('is-collapsed') && storm.includes('storm-sim-toggle') && storm.includes('aria-expanded'), 'StormSimBar 必须具备一键折叠/展开为小胶囊能力')

  // 2. WeatherBadge 契约、34px 紧凑高度与防超右边界/防遮挡顶栏检查
  require(/export\s+function\s+WeatherBadge\s*\(\{\s*showThemeToggle\s*=\s*true,\s*className\s*=\s*''/.test(weather), 'WeatherBadge 必须保留原有具名导出及 showThemeToggle/className props 契约')
  require(/export\s+default\s+WeatherBadge\b/.test(weather), 'WeatherBadge 必须保留默认导出')
  require(/height:\s*34px/.test(weather), 'WeatherBadge 触发胶囊须保持 34px 单行紧凑高度')
  require(weather.includes('.topbar, .subnav') && weather.includes('window.innerWidth'), 'WeatherBadge 下拉面板须校验右边界与顶部主导航避让')

  // 3. SceneIntroModal 与 intro.css 安全区抬升、交互与导出契约检查
  require(/export\s+default\s+function\s+SceneIntroModal\b/.test(introModal), 'SceneIntroModal 必须保留默认导出')
  require(introModal.includes('createLiveTour') && introModal.includes('resolveTourHost') && introModal.includes('watchTourDock'), 'SceneIntroModal 必须保留导览宿主交互')
  require(introModal.includes("event.key === 'Escape'") && introModal.includes('--hud-copilot-safe-h'), 'SceneIntroModal 必须保留键盘快捷键并与 --hud-copilot-safe-h 安全区协同抬升')
  require(/\.scene-intro-live\s*\{[^}]*--hud-copilot-safe-h/.test(introCss), 'intro.css 的 .scene-intro-live 必须引用 --hud-copilot-safe-h 避开底部 AI 胶囊')
  require(/\.scene-intro-loading\s*\{[^}]*--hud-copilot-safe-h/.test(introCss), 'intro.css 的 .scene-intro-loading 必须引用 --hud-copilot-safe-h')

  // 4. twin3d 统一导出入口
  require(twinIndex.includes('StormSimBar') && twinIndex.includes('WeatherBadge'), 'twin3d/index.js 必须保留 StormSimBar 与 WeatherBadge 导出')

  return 'T29-UI-HUD：StormSimBar/WeatherBadge/SceneIntroModal 安全区避让、折叠胶囊、防遮挡与导出契约检查通过'
}
