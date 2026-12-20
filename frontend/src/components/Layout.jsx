import React, { useEffect, useRef, useState } from 'react'
import { NavLink, useLocation, useNavigate, useParams } from 'react-router-dom'
import { useApp } from '../ctx'
import { api } from '../api'
import { Icon, HudDropdown } from './hud'
import DigitalHuman from './DigitalHuman'
import { STORM_PRESETS, useStormSim, setStormParams, setStormPreset } from './twin3d/stormSim'

export { ASK_HINTS } from './DigitalHuman'

// 驾驶舱统一框架：顶栏、板块导航与悬浮水务数字值班官。

export const LAST_COCKPIT_KEY = 'sw_last_cockpit'

function TopArc() {
  return <svg className="arc" width="1920" height="76" viewBox="0 0 1920 76" fill="none">
    <defs><linearGradient id="tbArc" x1="0" x2="1" y1="0" y2="0">
      <stop offset="0" stopColor="#38bdf8" stopOpacity="0" /><stop offset=".5" stopColor="#38bdf8" stopOpacity=".85" /><stop offset="1" stopColor="#38bdf8" stopOpacity="0" /></linearGradient></defs>
    <path d="M560 70 Q 960 84 1360 70" stroke="url(#tbArc)" strokeWidth="1.5" />
    <path d="M700 73 Q 960 80 1220 73" stroke="#2dd4bf" strokeOpacity=".35" strokeWidth="1" />
  </svg>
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
  const [ai, setAi] = useState(undefined)
  useEffect(() => { try { sessionStorage.setItem(LAST_COCKPIT_KEY, loc.pathname + loc.search) } catch { /* 隐私模式忽略 */ } }, [loc.pathname, loc.search])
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
          title="苏水智脑 · 数字值班官（/ 或 Ctrl+K 唤起，Esc 收起）" aria-expanded={Boolean(ai)}>
          <Icon n="spark" s={15} c="#c4b5fd" /><span>苏水智脑</span>
        </button>
      </div>
      <div className="right" style={{ gap: 8 }}>
        <TopWeatherTwin />
        <HudClock />
        <HudDropdown value={org?.id || ''} items={orgItems} icon="building" align="right" menuWidth={260} title="切换组织（全站数据按该组织范围取数）"
          onChange={id => setOrgId(id)} />
        <span className="hud-avatar" title={me?.user?.name}>{(me?.user?.name || '用')[0]}</span>
        <button className="hud-pill" style={{ padding: '0 10px' }} onClick={() => { api.logout().finally(() => { localStorage.clear(); go('/login') }) }} title={`${me?.user?.name || '用户'} · 退出登录`}>
          {me?.user?.name || '用户'}<Icon n="logout" s={14} style={{ opacity: .75 }} /></button>
      </div>
    </div>
    {first && <div className="subnav">{first.children?.map(c =>
      <NavLink key={c.code} to={c.path}>{c.name}{c.aiModels > 0 && <span className="n">AI·{c.aiModels}</span>}</NavLink>)}</div>}
    <div className="page" key={ver}>{children}</div>
    <DigitalHuman domain={nav1} domainTitle={first?.name || '全域水务'} open={ai} onOpenChange={setAi} />
  </>
}

export function Building({ name }) {
  return <div style={{ height: '100%', display: 'flex', alignItems: 'center', justifyContent: 'center', flexDirection: 'column', gap: 16 }}>
    <Icon n="box" s={44} c="#38bdf8" w={1.4} />
    <div style={{ fontSize: 26, color: '#e0f2fe', letterSpacing: 3, fontWeight: 600 }}>{name}</div>
    <div className="muted">该模块属于后续期次，正在建设中</div></div>
}
