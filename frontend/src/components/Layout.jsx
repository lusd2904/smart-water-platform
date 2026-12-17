import React, { useEffect, useRef, useState } from 'react'
import { NavLink, useLocation, useNavigate, useParams } from 'react-router-dom'
import { useApp } from '../ctx'
import { api } from '../api'
import { Icon, HudDropdown, deepLink } from './hud'
import { GlobalChainBreadcrumb } from './hud/ChainBreadcrumb'
import CockpitCommandModal from './hud/CockpitCommandModal'
import { STORM_PRESETS, useStormSim, setStormParams, setStormPreset } from './twin3d/stormSim'

// 驾驶舱统一框架：顶栏（标题/板块切换/组织切换/AI 副驾驶/业务系统入口/用户）+ 二级导航 + 全局 AI 提问条与抽屉
// T22：板块下拉只列驾驶舱 6 个板块（已迁到业务系统的项由 ctx 过滤）；「统一工作台」并入业务系统「我的工作」
// T23：原生 select 换玻璃下拉；标题 27px 渐变字；业务系统按钮带红点与当前板块快捷办理菜单；最近访问的驾驶舱路由记入 sessionStorage

export const LAST_COCKPIT_KEY = 'sw_last_cockpit'

// 各板块的「去业务系统办理」快捷入口（驾驶舱只读，办理全部在业务系统）
const QUICK_COMMON = [['/biz/work/alarms', '预警处置', 'alert'], ['/biz/order/workorders', '工单中心', 'clipboard'], ['/biz/work/home', '我的工作台', 'grid']]
const QUICK = {
  cockpit: [['/biz/order/overdue', '超时督办', 'clock'], ['/biz/safety/hazards', '隐患排查治理', 'shield']],
  wwtp: [['/biz/report/lab', '化验录入', 'flask'], ['/biz/report/daily', '运行日报', 'file'], ['/biz/equip/ledger', '设备台账', 'wrench']],
  drainage: [['/biz/archive/household', '排水户档案', 'building'], ['/biz/report/rural', '农污抽检', 'drop'], ['/biz/order/dispatch', '调度指令台账', 'dispatch']],
  supply: [['/biz/order/leak', '漏损工单', 'pipe'], ['/biz/order/dispatch', '调度指令台账', 'dispatch']],
  hydro: [['/biz/safety/levee', '堤防险情', 'wave'], ['/biz/safety/plans', '应急预案库', 'book']],
  ai: [['/biz/config/ai-models', 'AI 模型与知识', 'bot'], ['/biz/config/ai-report', 'AI 智能报表', 'chart']],
}
const ASK_HINTS = {
  cockpit: ['本月各厂出水达标率排名', '今日未处理预警有哪些', '本月处理水量同比'],
  wwtp: ['今日出水 COD 和氨氮均值', '本周电耗最高的厂站', '当前故障设备有哪些'],
  drainage: ['当前积水点有哪些', '泵站本周运行时长', '液位超警戒的管网点'],
  supply: ['今日供水量与压力合格率', '本月漏损率', '水质超标监测点'],
  hydro: ['当前水位超警戒的站点', '未来 24 小时降雨', '在建水利工程进度'],
  ai: ['今日 AI 识别事件汇总', '本周预警误报率', '模型调用次数排名'],
}

function TopArc() {
  return <svg className="arc" width="1920" height="76" viewBox="0 0 1920 76" fill="none">
    <defs><linearGradient id="tbArc" x1="0" x2="1" y1="0" y2="0">
      <stop offset="0" stopColor="#38bdf8" stopOpacity="0" /><stop offset=".5" stopColor="#38bdf8" stopOpacity=".85" /><stop offset="1" stopColor="#38bdf8" stopOpacity="0" /></linearGradient></defs>
    <path d="M560 70 Q 960 84 1360 70" stroke="url(#tbArc)" strokeWidth="1.5" />
    <path d="M700 73 Q 960 80 1220 73" stroke="#2dd4bf" strokeOpacity=".35" strokeWidth="1" />
  </svg>
}

// 「业务系统」入口：点击进入业务系统；悬停展开当前板块的快捷办理菜单
function BizEntry({ todo, nav1 }) {
  const go = useNavigate(), { pathname } = useLocation(), { org } = useApp()
  const [open, setOpen] = useState(false), t = useRef()
  const enter = () => { clearTimeout(t.current); setOpen(true) }
  const leave = () => { clearTimeout(t.current); t.current = setTimeout(() => setOpen(false), 180) }
  useEffect(() => () => clearTimeout(t.current), [])
  const params = org?.type === 'plant' ? { plantId: org.id } : {}
  const list = [...(QUICK[nav1] || []), ...QUICK_COMMON]
  return <div className="hud-dd" onMouseEnter={enter} onMouseLeave={leave}>
    <button className={'hud-pill' + (open ? ' active' : '')} onClick={() => go(deepLink('/biz/work/home', {}, pathname))}
      title={todo > 0 ? `${todo} 条未处理预警，到「我的工作」处置` : '进入业务系统办理'}>
      <Icon n="checkSq" s={15} />业务系统{todo > 0 && <span className="dot-badge">{todo > 99 ? '99+' : todo}</span>}
    </button>
    {open && <div className="hud-dd-menu right" style={{ width: 220 }}>
      <div className="hud-dd-group">快捷办理</div>
      {list.map(([p, name, ic]) => <button key={p + name} className="hud-dd-item" onClick={() => { setOpen(false); go(deepLink(p, params, pathname)) }}>
        <Icon n={ic} s={14} />{name}{p === '/biz/work/alarms' && todo > 0 && <span className="r" style={{ color: '#fca5a5' }}>{todo}</span>}</button>)}
    </div>}
  </div>
}

// 全局 AI 副驾驶：底部提问条（仅全屏舞台页显示）+ 右侧抽屉，接 /ai/ask
function Copilot({ open, setOpen, nav1 }) {
  const [q, setQ] = useState(''), [msgs, setMsgs] = useState([]), [busy, setBusy] = useState(false)
  const [expanded, setExpanded] = useState(false)
  const body = useRef(), bar = useRef(), question = useRef()
  useEffect(() => { body.current && (body.current.scrollTop = body.current.scrollHeight) }, [msgs, open])
  useEffect(() => {
    if (open) setExpanded(false)
    else if (expanded) question.current?.focus()
  }, [expanded, open])
  useEffect(() => {
    const onKeyDown = e => {
      if (e.defaultPrevented || e.isComposing) return
      if (e.key === 'Escape') {
        setExpanded(false)
        if (open) setOpen(false)
        return
      }
      const target = e.target
      const typing = target?.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(target?.tagName || '')
      if (open || typing || e.repeat || !bar.current?.getClientRects().length) return
      const slash = e.key === '/' && !e.ctrlKey && !e.metaKey && !e.altKey
      const quick = e.key.toLowerCase() === 'k' && e.ctrlKey && !e.altKey
      if (slash || quick) { e.preventDefault(); setExpanded(true); question.current?.focus() }
    }
    document.addEventListener('keydown', onKeyDown)
    return () => document.removeEventListener('keydown', onKeyDown)
  }, [open, setOpen])
  const ask = async text => {
    const s = (text ?? q).trim()
    if (!s || busy) return
    setQ(''); setExpanded(false); setOpen(true); setBusy(true)
    setMsgs(m => [...m, { r: 'q', t: s }])
    try {
      const r = await api.aiAsk(s)
      setMsgs(m => [...m, { r: 'a', t: r?.answer || '未获得回答', e: r?.engine }])
    } catch (e) {
      setMsgs(m => [...m, { r: 'a', t: '请求失败：' + (e?.response?.data?.msg || e?.message || '网络错误') }])
    } finally { setBusy(false) }
  }
  const hints = ASK_HINTS[nav1] || ASK_HINTS.cockpit
  return <>
    {!open && <div ref={bar} className={'hud-copilot-bar ' + (expanded ? 'is-expanded' : 'is-collapsed')} data-testid="copilot-bar"
      onBlur={e => { if (!q.trim() && !e.currentTarget.contains(e.relatedTarget)) setExpanded(false) }}>
      {expanded ? <>
        <Icon n="spark" s={16} c="#a78bfa" />
        <input ref={question} value={q} onChange={e => setQ(e.target.value)}
          onKeyDown={e => { if (e.key === 'Enter' && !e.nativeEvent.isComposing) { e.preventDefault(); ask() } }}
          placeholder={`问 AI 副驾驶，例如「${hints[0]}」`} aria-label="向 AI 副驾驶提问" />
        <button type="button" className="send" disabled={busy || !q.trim()} onClick={() => ask()} title="发送" aria-label="发送问题"><Icon n="send" s={15} /></button>
      </> : <button type="button" className="hud-copilot-trigger" onClick={() => setExpanded(true)} aria-expanded={false}
        aria-keyshortcuts="/ Control+k" title="问 AI（/ 或 Ctrl+K 展开）">
        <Icon n="spark" s={16} c="#a78bfa" /><span>问 AI</span>
      </button>}
    </div>}
    {open && <><div className="hud-drawer-mask" onClick={() => setOpen(false)} />
      <div className="hud-drawer">
        <div className="hud-drawer-h"><Icon n="bot" s={18} c="#a78bfa" />AI 副驾驶<span className="x" onClick={() => setOpen(false)} title="关闭（Esc）"><Icon n="x" s={18} /></span></div>
        <div className="hud-drawer-b" ref={body}>
          {!msgs.length && <div className="hud-msg a">可以直接用自然语言查询当前组织范围内的运行数据，回答只读、按数据权限过滤。</div>}
          {msgs.map((m, i) => <div key={i} className={'hud-msg ' + m.r}>{m.t}{m.e && <div className="src">引擎：{m.e}</div>}</div>)}
          {busy && <div className="hud-msg a" style={{ color: 'var(--hud-t3)' }}>正在分析…</div>}
          <div className="hud-chips" style={{ marginTop: 'auto' }}>{hints.map(h => <span key={h} className="hud-chip" onClick={() => ask(h)}>{h}</span>)}</div>
        </div>
        <div className="hud-drawer-f">
          <input autoFocus value={q} onChange={e => setQ(e.target.value)} onKeyDown={e => e.key === 'Enter' && ask()} placeholder="输入问题，回车发送" />
          <button className="hud-btn ai" disabled={busy || !q.trim()} onClick={() => ask()}><Icon n="send" s={14} />发送</button>
        </div>
      </div></>}
  </>
}

const TWIN3D_THEME_KEY = 'sw-platform:twin3d-theme:v1'
const TWIN3D_THEME_EVENT = 'sw:twin3d-theme'

const WEATHER_PRESETS_6 = [
  { key: 'clear', label: '晴天', short: '晴', rainMmH: 0, durationH: 0, icon: '☀' },
  { key: 'light', label: '小雨', short: '小雨', rainMmH: 5, durationH: 0.8, icon: '🌦' },
  { key: 'moderate', label: '中雨', short: '中雨', rainMmH: 18, durationH: 1.5, icon: '🌧' },
  { key: 'heavy', label: '大雨', short: '大雨', rainMmH: 35, durationH: 2.2, icon: '🌧' },
  { key: 'storm', label: '暴雨', short: '暴雨', rainMmH: 55, durationH: 3.0, icon: '⛈' },
  { key: 'extreme', label: '特大暴雨', short: '特大', rainMmH: 90, durationH: 4.5, icon: '⛈' },
]

function weatherMeta(rainMmH, label = '') {
  const r = Number(rainMmH) || 0
  if (r <= 0) return { icon: '☀', short: '晴' }
  if (r <= 10) return { icon: '🌦', short: '小雨' }
  if (r <= 25) return { icon: '🌧', short: '中雨' }
  if (r <= 45) return { icon: '🌧', short: '大雨' }
  if (r <= 70 || (label && !label.includes('特大'))) return { icon: '⛈', short: label.includes('大暴雨') ? '大暴雨' : '暴雨' }
  return { icon: '⛈', short: '特大' }
}

function readTwinTheme() {
  try {
    if (typeof sessionStorage === 'undefined') return 'day'
    const raw = sessionStorage.getItem(TWIN3D_THEME_KEY)
    if (raw === 'day' || raw === 'night') return raw
    if (raw) {
      const parsed = JSON.parse(raw)
      const val = typeof parsed === 'string' ? parsed : (parsed?.theme || parsed?.mode)
      if (val === 'day' || val === 'night') return val
    }
  } catch { /* 隐私模式或非 JSON 忽略 */ }
  return 'day'
}

// 顶栏全站天气降雨 6 档 + 日/夜快切胶囊
function TopWeatherTwin() {
  const { state, setPreset, setParams, togglePlay } = useStormSim()
  const [open, setOpen] = useState(false)
  const [theme, setTheme] = useState(readTwinTheme)
  const wrapRef = useRef(null)

  const presets = Array.isArray(STORM_PRESETS) && STORM_PRESETS.length >= 6
    ? STORM_PRESETS.slice(0, 6).map(p => ({ ...p, ...weatherMeta(p.rainMmH, p.label) }))
    : WEATHER_PRESETS_6

  const rain = Math.round(Number(state?.rainMmH) || 0)
  const durationH = Number(state?.durationH) || 0
  const activePreset = presets.find(p => p.rainMmH === rain) || presets.find(p => p.key === state?.preset)
  const pillMeta = activePreset ? { icon: activePreset.icon, short: activePreset.short } : weatherMeta(rain)

  useEffect(() => {
    if (typeof document !== 'undefined') document.documentElement.dataset.twin3dTheme = theme
  }, [theme])

  useEffect(() => {
    if (typeof window === 'undefined') return undefined
    const onTheme = e => {
      const d = e?.detail
      const next = typeof d === 'string' ? d : (d?.theme || d?.mode || readTwinTheme())
      if ((next === 'day' || next === 'night') && next !== theme) setTheme(next)
    }
    window.addEventListener(TWIN3D_THEME_EVENT, onTheme)
    return () => window.removeEventListener(TWIN3D_THEME_EVENT, onTheme)
  }, [theme])

  useEffect(() => {
    if (!open) return undefined
    const onDown = e => { if (!wrapRef.current?.contains(e.target)) setOpen(false) }
    const onKey = e => { if (e.key === 'Escape') setOpen(false) }
    document.addEventListener('mousedown', onDown)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('mousedown', onDown)
      document.removeEventListener('keydown', onKey)
    }
  }, [open])

  const selectPreset = item => {
    const canPreset = Array.isArray(STORM_PRESETS) && STORM_PRESETS.length >= 6 &&
      STORM_PRESETS.some(p => p.key === item.key && p.rainMmH === item.rainMmH)
    if (canPreset) (setPreset || setStormPreset)(item.key)
    else (setParams || setStormParams)({ rainMmH: item.rainMmH, durationH: item.durationH, preset: item.key })
  }

  const toggleTheme = () => {
    const next = theme === 'day' ? 'night' : 'day'
    setTheme(next)
    try { sessionStorage.setItem(TWIN3D_THEME_KEY, next) } catch { /* 隐私模式忽略 */ }
    if (typeof document !== 'undefined') document.documentElement.dataset.twin3dTheme = next
    if (typeof window !== 'undefined') {
      window.dispatchEvent(new CustomEvent(TWIN3D_THEME_EVENT, {
        detail: { theme: next, mode: next, isDay: next === 'day' },
      }))
    }
  }

  return <div className="hud-env-wrap" ref={wrapRef}>
    <button type="button" className={'hud-pill hud-weather-pill' + (open ? ' active' : '') + (rain > 0 ? ' is-rain' : '')}
      onClick={() => setOpen(v => !v)} aria-expanded={open} aria-haspopup="true"
      title={`全站天气降雨：${activePreset?.label || pillMeta.short} ${rain} mm/h（点击调整情景）`}>
      <span className="hud-weather-ico" aria-hidden="true">{pillMeta.icon}</span>
      <span className="hud-weather-txt">{pillMeta.short} {rain}mm</span>
      <Icon n="chevDown" s={12} style={{ opacity: .7, transform: open ? 'rotate(180deg)' : null, transition: 'transform .15s' }} />
    </button>
    <button type="button" className={'hud-pill hud-theme-btn ' + (theme === 'day' ? 'is-day' : 'is-night')}
      onClick={toggleTheme} aria-pressed={theme === 'night'}
      aria-label={theme === 'day' ? '切换为夜景模式' : '切换为白昼模式'}
      title={theme === 'day' ? '当前：白昼晴空（点击切至深色夜景）' : '当前：深色夜景（点击切至白昼晴空）'}>
      <span aria-hidden="true">{theme === 'day' ? '☀' : '🌙'}</span>
    </button>
    {open && <div className="hud-dd-menu right hud-weather-menu" role="dialog" aria-label="全局天气与降雨设置">
      <div className="hud-weather-head">
        <span>全站天气 · 降雨情景</span>
        <span className="hud-weather-badge">{rain} mm/h · {durationH.toFixed(1)}h</span>
      </div>
      <div className="hud-weather-grid">
        {presets.map(item => {
          const on = item.rainMmH === rain && (rain === 0 || Math.abs(durationH - item.durationH) < 0.05 || state?.preset === item.key)
            || (item.rainMmH === rain && !presets.some(p => p !== item && p.rainMmH === rain))
          return <button type="button" key={item.key} className={'hud-weather-opt' + (on ? ' on' : '')}
            aria-pressed={on} onClick={() => selectPreset(item)}>
            <span className="opt-l"><span aria-hidden="true">{item.icon}</span>{item.label}</span>
            <span className="opt-r">{item.rainMmH}mm</span>
          </button>
        })}
      </div>
      <label className="hud-weather-slider">
        <div className="hud-weather-slider-row"><span>降雨强度</span><b>{rain} mm/h</b></div>
        <input type="range" min={0} max={100} step={1} value={rain} aria-label="全局降雨强度 mm/h"
          onChange={e => (setParams || setStormParams)({ rainMmH: Number(e.target.value) })} />
      </label>
      <div className="hud-weather-foot">
        <button type="button" className={'hud-weather-play' + (state?.playing ? ' on' : '')}
          aria-pressed={Boolean(state?.playing)} onClick={togglePlay}>
          <span aria-hidden="true">{state?.playing ? '⏸' : '▶'}</span>
          {state?.playing ? '暂停演进' : '自动演进'}
        </button>
        <span className="hud-weather-dur">历时 {durationH.toFixed(1)} / 6.0 h</span>
      </div>
    </div>}
  </div>
}

// 顶栏时钟自己计时，避免每秒 setState 把整个 Layout 重渲染
function HudClock() {
  const [now, setNow] = useState(new Date())
  useEffect(() => { const t = setInterval(() => setNow(new Date()), 1000); return () => clearInterval(t) }, [])
  const pad = v => String(v).padStart(2, '0')
  const clock = `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())} ${pad(now.getHours())}:${pad(now.getMinutes())}:${pad(now.getSeconds())}`
  const wk = '日一二三四五六'[now.getDay()]
  return <span className="hud-clock">{clock} 周{wk}</span>
}

export default function Layout({ children }) {
  const { nav1 } = useParams()
  const { me, flat, org, setOrgId, nav, ver } = useApp()
  const go = useNavigate(), loc = useLocation()
  const [todo, setTodo] = useState(0)
  const [ai, setAi] = useState(false)
  const [cmdOpen, setCmdOpen] = useState(false)
  useEffect(() => { api.alarms({ status: 'open' }).then(r => setTodo(r.total)).catch(() => {}) }, [ver])
  useEffect(() => { try { sessionStorage.setItem(LAST_COCKPIT_KEY, loc.pathname + loc.search) } catch { /* 隐私模式忽略 */ } }, [loc.pathname, loc.search])
  useEffect(() => { setCmdOpen(false) }, [loc.pathname, loc.search])
  // 全局指挥快搜快捷键：Mac ⌘K 或 Win/Linux Alt+K（避让 AI 副驾驶 Ctrl+K 及可编辑输入框）
  useEffect(() => {
    const onKeyDown = e => {
      if (e.defaultPrevented || e.isComposing || e.repeat) return
      const key = e.key?.toLowerCase()
      const isCmdK = e.metaKey && !e.altKey && key === 'k'
      const isAltK = e.altKey && !e.metaKey && !e.ctrlKey && key === 'k'
      if (!isCmdK && !isAltK) return
      const target = e.target
      const typing = target?.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(target?.tagName || '')
      const inCmdModal = Boolean(target?.closest?.('.hud-cmd-dialog'))
      if (typing && !inCmdModal) return
      e.preventDefault()
      setCmdOpen(v => !v)
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [])
  const first = nav.find(n => n.code === nav1)
  // 顶栏标题：集团驾驶舱为“驾驶舱总览”，其余板块为“<板块>驾驶舱”（如 污水厂驾驶舱、排水驾驶舱）
  const isCockpit = first?.code === 'cockpit'
  const title = first ? (isCockpit ? '驾驶舱总览' : `${first.name}驾驶舱`) : '智慧水务AI综合管控平台'
  const en = first ? (isCockpit ? 'COCKPIT OVERVIEW' : `${(first.nameEn || '').toUpperCase()} COCKPIT`) : 'SMART WATER · AI INTEGRATED CONTROL PLATFORM'
  const boardItems = nav.map(n => ({ k: n.code, t: n.code === 'cockpit' ? '驾驶舱总览' : n.name, group: '驾驶舱',
    disabled: n.status === 'reserved' || !n.children?.length, r: n.status === 'reserved' ? '建设中' : undefined }))
  const base = me ? me.rootOrg.path.split('/').length - 3 : 0
  const orgItems = flat.map(o => ({ k: o.id, t: o.name, indent: Math.max(0, o.path.split('/').length - 3 - base),
    r: o.type === 'plant' ? '厂站' : undefined }))
  return <>
    <div className="topbar">
      <TopArc />
      <div className="t">{title}</div>
      <div className="st">{en}</div>
      <div className="left">
        <button className="hud-pill" onClick={() => go('/')} title="返回统一门户"><Icon n="home" s={15} />门户</button>
        {/* 板块较多，平铺按钮会压到居中标题，用玻璃下拉切换 */}
        <HudDropdown value={nav1 || ''} items={boardItems} icon="grid" label={first ? undefined : '切换板块'} title="切换板块" menuWidth={200}
          onChange={code => { const c = nav.find(n => n.code === code)?.children?.[0]; c && go(c.path) }} />
        <button className={'hud-pill ai-btn' + (ai ? ' active' : '')} onClick={() => setAi(!ai)}
          title="AI 副驾驶（大屏内按 / 或 Ctrl+K 唤起底部提问条，Esc 收起）">
          <Icon n="spark" s={15} c="#c4b5fd" /><span>AI 副驾驶</span><kbd className="hud-cmd-kbd">/</kbd>
        </button>
        <button type="button" className="hud-pill" onClick={() => go('/open')}
          title="跳转市民公众门户（/open · 免登录水质公开与便民服务）">
          <Icon n="eye" s={14} c="#6ee7b7" /><span>公众门户</span>
        </button>
      </div>
      <div className="right" style={{ gap: 8 }}>
        <TopWeatherTwin />
        <HudClock />
        <HudDropdown value={org?.id || ''} items={orgItems} icon="building" align="right" menuWidth={260} title="切换组织（全站数据按该组织范围取数）"
          onChange={id => setOrgId(id)} />
        <BizEntry todo={todo} nav1={nav1} />
        <button type="button" className={'hud-pill hud-cmd-trigger' + (cmdOpen ? ' active' : '')}
          onClick={() => setCmdOpen(v => !v)} aria-expanded={cmdOpen} aria-haspopup="dialog"
          aria-keyshortcuts="Meta+k Alt+k" title="全域快搜（Mac ⌘K / Win·Linux Alt+K · 跨大屏/组织/业务/公众门户秒级直达）"
          data-testid="layout-cmd-trigger">
          <Icon n="search" s={14} /><kbd className="hud-cmd-kbd">⌘K</kbd><span>快搜</span>
        </button>
        <span className="hud-avatar" title={me?.user?.name}>{(me?.user?.name || '用')[0]}</span>
        <button className="hud-pill" style={{ padding: '0 10px' }} onClick={() => { localStorage.clear(); go('/login') }} title={`${me?.user?.name || '用户'} · 退出登录`}>
          {me?.user?.name || '用户'}<Icon n="logout" s={14} style={{ opacity: .75 }} /></button>
      </div>
    </div>
    {first && <div className="subnav">{first.children?.map(c =>
      <NavLink key={c.code} to={c.path}>{c.name}{c.aiModels > 0 && <span className="n">AI·{c.aiModels}</span>}</NavLink>)}</div>}
    {/* 全局业务主线位置：精简下拉胶囊放在副导航行左侧，悬停/点击展开上下游全链路 */}
    <div className="layout-chain" style={{ position: 'absolute', left: 24, top: 82, zIndex: 32, maxWidth: 'min(260px, 22vw)' }}>
      <GlobalChainBreadcrumb compact />
    </div>
    <div className="page" key={ver}>{children}</div>
    <Copilot open={ai} setOpen={setAi} nav1={nav1} />
    <CockpitCommandModal open={cmdOpen} onClose={() => setCmdOpen(false)} />
  </>
}

export function Building({ name }) {
  return <div style={{ height: '100%', display: 'flex', alignItems: 'center', justifyContent: 'center', flexDirection: 'column', gap: 16 }}>
    <Icon n="box" s={44} c="#38bdf8" w={1.4} />
    <div style={{ fontSize: 26, color: '#e0f2fe', letterSpacing: 3, fontWeight: 600 }}>{name}</div>
    <div className="muted">该模块属于后续期次，正在建设中</div></div>
}
