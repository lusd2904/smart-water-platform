// T29-C01：副驾驶胶囊尺寸、安全区与键盘交互契约。
export default async function ({ root, readFile, join }) {
  const [layout, tokens, theme, twin, plantMap] = await Promise.all([
    'src/components/Layout.jsx', 'src/styles/hud-tokens.css', 'src/styles/theme.css',
    'src/pages/wwtp/twin/twin.css', 'src/pages/cockpit/PlantMap.jsx',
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
  const px = value => /^\d+(?:\.\d+)?px$/.test(value || '') ? Number.parseFloat(value) : NaN
  const copilot = layout.slice(layout.indexOf('function Copilot('), layout.indexOf('const TWIN3D_THEME_KEY'))
  require(/data-testid="copilot-bar"/.test(copilot), '缺少 copilot-bar 测试定位')
  require(/is-collapsed/.test(copilot) && /is-expanded/.test(copilot) && copilot.includes('问 AI'), '需要收起与展开两态及短文案')

  const collapsed = rule(tokens, '.hud-copilot-bar')
  require(px(collapsed.width) > 0 && px(collapsed.width) <= 168 && px(collapsed['max-width']) <= 168, '收起态宽度必须在 168px 以内')
  require(px(collapsed.height) === 36 && px(collapsed.bottom) === 12, '胶囊高 36px、距底 12px')
  require(collapsed.left === '50%' && collapsed.transform === 'translateX(-50%)', '胶囊必须底部居中')
  require(!collapsed.inset && !collapsed.right && collapsed['pointer-events'] === 'auto', '交互边界必须限定在胶囊内')
  const expanded = rule(tokens, '.hud-copilot-bar.is-expanded')
  require(px(expanded.width) === 520 && expanded['max-width'] === '60%', '展开宽 520px、上限为视口 60%')
  const vars = rule(tokens, ':root')
  require(px(vars['--hud-copilot-safe-h']) === 60 && px(vars['--hud-copilot-safe-w']) === 200, '安全区变量须为 60px 和 200px')
  require(rule(tokens, '.hud-avoid-copilot').translate === '0 calc(0px - var(--hud-copilot-safe-h))', '通用避让类须上移安全区高度并保留水平居中')
  require(rule(theme, '.hud-copilot-bar').display === 'none' && rule(theme, '.screen-fit:has(.hud-stage) .hud-copilot-bar').display === 'flex', '仅全屏舞台显示胶囊与展开框')
  require(!/\.hud-copilot-bar[^{}]*\{[^}]*\b(?:width|right|left|transform)\s*:/.test(twin + plantMap), '页面不可覆盖胶囊的统一尺寸和居中定位')

  require(/e\.key === 'Escape'\)\s*\{\s*setExpanded\(false\)/.test(copilot), 'Esc 必须收起胶囊')
  require(copilot.includes("e.key === '/'") && copilot.includes("e.key.toLowerCase() === 'k'") && copilot.includes('e.ctrlKey'), '需要 / 和 Ctrl+K 快捷键')
  require(copilot.includes('target?.isContentEditable') && copilot.includes('INPUT|TEXTAREA') && /if \(open \|\| typing/.test(copilot), '输入框、文本域与可编辑内容不能被快捷键劫持')
  require(copilot.includes('bar.current?.getClientRects().length'), '隐藏胶囊不可响应快捷键')
  require(copilot.includes('ref={question}') && copilot.includes('question.current?.focus()'), '展开后必须聚焦输入框')
  require(/onBlur=\{e => \{ if \(!q\.trim\(\) && !e\.currentTarget\.contains\(e\.relatedTarget\)\) setExpanded\(false\)/.test(copilot), '空问题失焦需收起，内部切换焦点需保留')
  require(copilot.includes("e.key === 'Enter'") && copilot.includes('api.aiAsk(s)') && copilot.includes('ASK_HINTS[nav1]') && copilot.includes('setOpen(true)'), '保留回车提问、提示词、请求与抽屉')
  return 'T29-C01 胶囊尺寸、安全区、快捷键、收起与抽屉契约检查通过'
}
