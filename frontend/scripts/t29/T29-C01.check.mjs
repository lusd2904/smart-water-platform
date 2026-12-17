// T29-C01 / T40-01：悬浮数字值班官、收紧安全区与视口几何回归契约。
import { runInNewContext } from 'node:vm'

export default async function ({ root, readFile, join }) {
  const [layout, human, css, tokens, theme] = await Promise.all([
    'src/components/Layout.jsx', 'src/components/DigitalHuman.jsx', 'src/components/DigitalHuman.css',
    'src/styles/hud-tokens.css', 'src/styles/theme.css',
  ].map(path => readFile(join(root, path), 'utf8')))
  const require = (ok, label) => { if (!ok) throw new Error('T29-C01：' + label) }
  const rule = (source, selector) => {
    const clean = source.replace(/\/\*[\s\S]*?\*\//g, '')
    const blocks = [...clean.matchAll(/([^{}]+)\{([^{}]*)\}/g)]
    const body = blocks.filter(match => match[1].split(',').some(name => name.trim() === selector)).map(match => match[2]).join(';')
    require(body.length > 0, '缺少 CSS 规则 ' + selector)
    return Object.fromEntries(body.split(';').filter(value => value.includes(':')).map(value => {
      const colon = value.indexOf(':')
      return [value.slice(0, colon).trim(), value.slice(colon + 1).trim()]
    }))
  }
  require(layout.includes('<DigitalHuman ') && /export\s*\{\s*ASK_HINTS\s*\}\s*from '\.\/DigitalHuman'/.test(layout), '统一挂载数字人并兼容 ASK_HINTS 导出')
  require(!/\bCopilot\b|hud-copilot-bar/.test(layout), 'Layout 不得保留旧底栏组件')
  require(!/\.hud-copilot-bar\b/.test(tokens + theme), '全局样式不得保留固定底栏占位')
  require(!/\/biz\/|GlobalChainBreadcrumb|CockpitCommandModal|downloadCsv/.test(layout), 'Layout 保持纯驾驶舱边界')
  const vars = rule(tokens, ':root')
  require(vars['--hud-copilot-safe-h'] === '10px' && vars['--hud-copilot-safe-w'] === '10px', '保留安全区变量名并统一收紧为 10px')
  require(rule(tokens, '.hud-avoid-copilot').translate === '0 calc(0px - var(--hud-copilot-safe-h))', '兼容原有通用避让类')
  require(human.includes('createPortal(') && human.includes('document.body'), '数字人必须挂载到 body，避开 ScreenFit 缩放')
  require(human.includes("pathname.startsWith('/biz')") && human.includes("pathname.startsWith('/open')"), '业务系统与开放门户禁止显示数字人')
  require(rule(css, '.digital-human').position === 'fixed' && rule(css, '.digital-human')['pointer-events'] === 'none', '浮层不占布局且允许舞台指针穿透')
  require(rule(css, '.dh-avatar')['pointer-events'] === 'auto' && rule(css, '.dh-panel')['pointer-events'] === 'auto', '交互范围仅限数字人与气泡')
  for (const event of ['onPointerDown', 'onPointerMove', 'onPointerUp', 'onPointerCancel', 'onLostPointerCapture', 'onDoubleClick']) {
    require(human.includes(event + '='), '缺少交互处理 ' + event)
  }
  require(human.includes('setPointerCapture(') && human.includes('releasePointerCapture(') && /Math\.hypot\(dx, dy\) < 5/.test(human), '指针捕获与 5px 点击拖拽阈值必须保留')
  require(human.includes('requestAnimationFrame(') && human.includes('cancelAnimationFrame('), '拖拽更新按动画帧调度并释放')
  require(human.includes('localStorage.getItem(PREF_KEY)') && human.includes('localStorage.setItem(PREF_KEY') && human.includes("window.addEventListener('resize'"), '位置与展开偏好持久化，视口变化重新限位')
  require(human.includes("e.key === '/'") && human.includes("e.key.toLowerCase() === 'k'") && human.includes("e.key === 'Escape'"), '保留 /、Ctrl+K 与 Esc 快捷键')
  require(human.includes('target?.isContentEditable') && human.includes('INPUT|TEXTAREA|SELECT') && human.includes('if (typing) return'), '输入框和可编辑内容不能被快捷键劫持')
  require(human.includes('ref={input}') && human.includes('input.current?.focus(') && human.includes('onSubmit=') && human.includes("e.key === 'Enter'") && human.includes('isComposing'), '打开聚焦、回车发送与中文输入兼容')
  require(/http\.post\('\/ai\/ask',\s*\{\s*q,\s*question:\s*q\s*\}/.test(human), '真实问数接口同时兼容 q 与原 question 请求字段')
  require(human.includes("go('/ai/ask'") && human.includes('encodeURIComponent(q)') && !human.includes('/biz/'), '全屏智问链接只携带编码问题，不得进入业务系统')
  for (const field of ['data.answer', 'data.summary', 'data.rows', 'data.chart', 'data.suggest', 'data.result?.rows']) require(human.includes(field), '缺少问数返回值兼容：' + field)
  require(human.includes('role="log"') && human.includes('setMessages([])') && human.includes('controller?.abort()'), '保留历史、清空及过期请求取消')
  for (const state of ['idle', 'thinking', 'alert', 'done']) require(human.includes("'" + state + "'"), '缺少数字人状态 ' + state)
  require(css.includes('dh-orbit-outer') && css.includes('dh-orbit-inner') && css.includes('prefers-reduced-motion'), '双层光环与减少动态效果偏好兼容')

  // 直接执行组件实际使用的纯几何函数，覆盖四象限、极端坐标、小屏和持久化恢复。
  let stored = null
  const start = human.indexOf('const PREF_KEY =')
  const end = human.indexOf('const textOf =')
  require(start >= 0 && end > start, '缺少可验证的视口几何函数')
  const geometry = runInNewContext(human.slice(start, end) + '\n({ screenBounds, keepOnScreen, dockPosition, bubblePosition, readPreferences })', {
    window: { innerWidth: 1280, innerHeight: 720 }, localStorage: { getItem: () => stored },
  })
  const directions = new Set()
  let cases = 0
  for (const viewport of [{ width: 320, height: 240 }, { width: 390, height: 844 }, { width: 768, height: 568 }, { width: 1920, height: 1080 }]) {
    const bounds = geometry.screenBounds(viewport)
    for (const x of [-1000, viewport.width / 2, viewport.width + 1000]) {
      for (const y of [-1000, viewport.height / 2, viewport.height + 1000]) {
        const position = geometry.dockPosition(geometry.keepOnScreen({ x, y }, viewport), viewport)
        require(position.x === bounds.left || position.x === bounds.right, '松手必须吸附到左右安全边缘')
        require(position.y >= 76 && position.y <= viewport.height - 84, '数字人不得遮挡顶栏或超出底部安全边界')
        const bubble = geometry.bubblePosition(position, viewport)
        require(bubble.left >= 8 && bubble.top >= 76 && bubble.left + bubble.width <= viewport.width - 8 && bubble.top + bubble.height <= viewport.height - 8, '问答气泡必须完整处于可视区')
        require(bubble.width <= 380 && bubble.height <= 440, '气泡尺寸必须适应小屏')
        directions.add(bubble.direction); cases += 1
      }
    }
  }
  require(directions.size === 4, '必须覆盖左上、右上、左下、右下四种展开方向')
  const fallback = geometry.readPreferences()
  require(fallback.position.x === 1280 - 84 && fallback.position.y === 720 - 84 && !fallback.expanded, '默认右下角距边 24px')
  stored = JSON.stringify({ position: { x: -500, y: 99999, edge: 'left' }, expanded: true })
  const restored = geometry.readPreferences()
  require(restored.position.x === 24 && restored.position.y === 636 && restored.expanded, '持久化坐标越界时自动归位并保留展开偏好')
  stored = 'invalid-json'
  require(geometry.readPreferences().position.edge === 'right', '损坏的本地偏好不能阻断组件挂载')
  return 'T29-C01 数字人 Portal、只读问数、快捷键、10px 安全区及 ' + cases + ' 组视口几何检查通过'
}
