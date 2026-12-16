import React, { useEffect, useRef, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import Icon from './Icon'
import { Chart, fmt } from '../ui'

// T23 驾驶舱统一 HUD 组件：各板块只组合，不再自造 KPI / 分段 / AI 卡样式（样式在 styles/hud-tokens.css）
export { Icon }
export { PATHS } from './Icon'
export { CaliberPopover, CompactEmpty } from './CaliberPopover'

const cx = (...a) => a.filter(Boolean).join(' ')
const isNum = v => typeof v === 'number' && !isNaN(v)
const showV = (v, n) => v == null || v === '' ? '--' : isNum(v) ? fmt(v, n) : v

// ---------- 深链：驾驶舱只读，办理一律跳业务系统，带 ?id=&plantId=&from= ----------
export function deepLink(path, params = {}, from) {
  const q = new URLSearchParams()
  Object.entries(params).forEach(([k, v]) => { if (v != null && v !== '') q.set(k, v) })
  if (from && !q.has('from')) q.set('from', from)
  const s = q.toString()
  return s ? `${path}${path.includes('?') ? '&' : '?'}${s}` : path
}

export function HudDeepLink({ to, params, children = '去业务系统办理', inline, style }) {
  const go = useNavigate(), { pathname } = useLocation()
  return <a className={cx('hud-deeplink', inline && 'inline')} style={style}
    onClick={e => { e.preventDefault(); e.stopPropagation(); go(deepLink(to, params, pathname)) }} href={deepLink(to, params, pathname)}>
    {children}<Icon n="arrowRight" s={13} /></a>
}

// ---------- 面板 ----------
export function HudPanel({ title, icon, ext, ai, children, style, bodyStyle, className, flex, noPad }) {
  return <div className={cx('hud-panel', ai && 'ai-glow', className)} style={{ ...(flex != null ? { flex } : null), ...style }}>
    {title != null && <div className="hud-panel-h">
      <div className="hud-panel-title">{(icon || ai) && <Icon n={icon || 'spark'} s={16} />}<span style={{ overflow: 'hidden', textOverflow: 'ellipsis' }}>{title}</span></div>
      {ext && <div className="hud-panel-ext">{ext}</div>}
    </div>}
    <div className="hud-panel-b" style={{ ...(noPad ? { padding: 0 } : null), ...bodyStyle }}>{children}</div>
  </div>
}

// ---------- KPI ----------
// kind=standard：主值 + 单位 + trend 胶囊；kind=gauge：左环形百分比；kind=dual：两段数值（sv=[{k,v,unit}]）
// trend={t:'+2.1%', c:'ok|warn|danger'}；glow='ok|warn|danger'
function Ring({ pct = 0, c = 'var(--hud-primary)', size = 52 }) {
  const r = size / 2 - 5, L = 2 * Math.PI * r, p = Math.max(0, Math.min(100, pct || 0))
  return <svg width={size} height={size} viewBox={`0 0 ${size} ${size}`}>
    <circle cx={size / 2} cy={size / 2} r={r} fill="none" stroke="rgba(148,195,240,.14)" strokeWidth="5" />
    <circle cx={size / 2} cy={size / 2} r={r} fill="none" stroke={c} strokeWidth="5" strokeLinecap="round"
      strokeDasharray={`${L * p / 100} ${L}`} transform={`rotate(-90 ${size / 2} ${size / 2})`} />
  </svg>
}
export function HudKpi({ k, v, unit, n = 1, icon, trend, sub, kind = 'standard', sv, pct, ringColor, glow, color, onClick, title }) {
  const head = <div className="hud-kpi-head"><span className="l">{icon && <Icon n={icon} s={15} c="var(--hud-primary)" />}{k}</span>
    {trend && <span className={cx('hud-trend-chip', trend.c)}>{trend.t}</span>}</div>
  let body
  if (kind === 'dual') {
    body = <div className="hud-kpi-split">{(sv || []).map((x, i) => <React.Fragment key={i}>{i > 0 && <span className="sep" />}
      <span><span className="hud-kpi-subval" style={x.color ? { color: x.color } : null}>{showV(x.v, x.n ?? n)}{x.unit && <small>{x.unit}</small>}</span>
        {x.k && <div className="hud-kpi-sub">{x.k}</div>}</span></React.Fragment>)}</div>
  } else if (kind === 'gauge') {
    body = <div className="hud-kpi-gauge"><Ring pct={pct ?? (isNum(v) ? v : 0)} c={ringColor} />
      <div style={{ minWidth: 0 }}><div className="hud-kpi-val" style={color ? { color } : null}>{showV(v, n)}{unit && <small>{unit}</small>}</div>
        {sub && <div className="hud-kpi-sub">{sub}</div>}</div></div>
  } else {
    body = <><div className="hud-kpi-body"><div className="hud-kpi-val" style={color ? { color } : null}>{showV(v, n)}{unit && <small>{unit}</small>}</div></div>
      {sub && <div className="hud-kpi-sub">{sub}</div>}</>
  }
  return <div className={cx('hud-kpi', glow && `${glow}-glow`, onClick && 'click')} onClick={onClick} title={title}>
    {head}{kind === 'gauge' ? body : <div>{body}</div>}</div>
}
// 一行 ≤5 张（规范）；超过时只取前 5 张并在控制台提示
export function HudKpis({ children, cols, style, className }) {
  const arr = React.Children.toArray(children).filter(Boolean)
  if (arr.length > 5 && import.meta.env?.DEV) console.warn('[HudKpis] 每行 KPI 不超过 5 张，已截断', arr.length)
  const list = arr.slice(0, 5)
  return <div className={cx('hud-kpis', className)} style={{ gridTemplateColumns: `repeat(${cols || list.length || 1}, minmax(0,1fr))`, ...style }}>{list}</div>
}

// ---------- 分段切换 ----------
// items: ['日','周'] 或 [{k:'d',t:'日'}]
export function HudSeg({ items = [], value, onChange, style }) {
  return <div className="hud-seg" style={style}>{items.map(it => {
    const k = typeof it === 'object' ? it.k : it, t = typeof it === 'object' ? it.t : it
    return <span key={k} className={value === k ? 'on' : ''} onClick={() => onChange?.(k)}>{t}</span>
  })}</div>
}

// ---------- 标签 ----------
const TAG_C = { red: 'red', orange: 'orange', yellow: 'amber', amber: 'amber', green: 'green', blue: 'cyan', cyan: 'cyan', ai: 'ai', gray: 'gray' }
export function HudTag({ c = 'cyan', icon, children, style, title }) {
  return <span className={'hud-tag ' + (TAG_C[c] || c)} style={style} title={title}>{icon && <Icon n={icon} s={11} />}{children}</span>
}
export const levelTag = lv => ({ 1: <HudTag c="red">一级</HudTag>, 2: <HudTag c="orange">二级</HudTag>, 3: <HudTag c="amber">三级</HudTag> }[lv] || <HudTag c="cyan">提示</HudTag>)

// ---------- AI 研判卡：结论 / 依据 / 置信度 / 建议 / 一键采纳 ----------
export function HudAiCard({ title = 'AI 研判', conclusion, basis, conf, tips, onAdopt, adoptText = '一键采纳', adopted, extra, children, style }) {
  const [busy, setBusy] = useState(false), [done, setDone] = useState(false)
  const adopt = async () => {
    if (!onAdopt || busy) return
    setBusy(true)
    try { await onAdopt(); setDone(true) } catch { /* 由调用方提示 */ } finally { setBusy(false) }
  }
  const ok = adopted ?? done
  return <div className="hud-ai-box" style={style}>
    <div className="h"><Icon n="spark" s={15} c="var(--hud-ai)" />{title}
      {conf != null && <span className="conf">置信度 {isNum(conf) ? fmt(conf <= 1 ? conf * 100 : conf, 0) + '%' : conf}</span>}</div>
    {conclusion && <div className="c">{conclusion}</div>}
    {basis && <div className="basis">依据：{basis}</div>}
    {tips?.length > 0 && <ul>{tips.map((t, i) => <li key={i}>{t}</li>)}</ul>}
    {children}
    {(onAdopt || extra) && <div className="acts">{extra}
      {onAdopt && (ok ? <span className="adopted"><Icon n="check" s={13} />已采纳</span>
        : <button className="hud-btn ai sm" disabled={busy} onClick={adopt}><Icon n="check" s={13} />{busy ? '提交中…' : adoptText}</button>)}</div>}
  </div>
}

// ---------- 分级预警列表 ----------
// items: [{id, lv:1|2|3, tag?, title, time, onClick?}]；deep={to, params} 底部深链
export function HudAlertList({ items, max, empty = '暂无预警', deep, onItem, act, style }) {
  if (!items) return <div className="hud-alerts">{[0, 1, 2].map(i => <div key={i} className="hud-skel" style={{ height: 36 }} />)}</div>
  const list = max ? items.slice(0, max) : items
  return <div className="hud-alerts" style={style}>
    {!list.length && <div className="hud-empty">{empty}</div>}
    {list.map((a, i) => <div key={a.id ?? i} className={cx('hud-alert-row', `lv${a.lv || 4}`, (a.onClick || onItem) && 'click')}
      onClick={() => (a.onClick || onItem)?.(a)} title={a.title}>
      {a.tag ?? levelTag(a.lv)}<span className="hud-alert-title">{a.title}</span>
      {a.time && <span className="hud-alert-time">{a.time}</span>}
      {act && <span className="hud-alert-act" onClick={e => e.stopPropagation()}>{act(a)}</span>}
    </div>)}
    {deep && <HudDeepLink to={deep.to} params={deep.params}>{deep.text || '去业务系统办理'}</HudDeepLink>}
  </div>
}

// ---------- 进度条（实测 / 限值） ----------
// v 实测；limit 限值（画红色刻度，超限变红）；max 满刻度（默认 limit*1.25 或 100）
export function HudBar({ name, v, limit, max, unit, n = 1, c, onClick, idx }) {
  const M = max || (limit ? limit * 1.25 : 100)
  const p = isNum(v) ? Math.max(0, Math.min(100, v / M * 100)) : 0
  const over = limit != null && isNum(v) && v > limit
  const cls = c || (over ? 'danger' : limit != null && isNum(v) && v > limit * 0.85 ? 'warn' : limit != null ? 'ok' : '')
  return <div className={cx('hud-bar-row', onClick && 'click')} onClick={onClick}>
    {idx != null && <span className={cx('idx', idx <= 3 && 'top')}>{idx}</span>}
    {name != null && <span className="name" title={typeof name === 'string' ? name : undefined}>{name}</span>}
    <div className="hud-bar-track"><div className={cx('hud-bar-fill', cls)} style={{ width: p + '%' }} />
      {limit != null && <span className="hud-bar-mark limit" style={{ left: `calc(${Math.min(100, limit / M * 100)}% - 1px)` }} title={`限值 ${limit}`} />}</div>
    <span className="val" style={over ? { color: 'var(--hud-danger)' } : null}>{showV(v, n)}{unit && <small>{unit}</small>}</span>
  </div>
}

// ---------- 排行条（带均值线） ----------
// items: [{name, v, id?}]；avg=true 自动均值 / 数字指定均值
export function HudRankBar({ items, unit, n = 1, avg, max, c, onItem, limit = 8, empty = '暂无数据' }) {
  if (!items) return <div className="hud-bars">{[0, 1, 2, 3].map(i => <div key={i} className="hud-skel" style={{ height: 14 }} />)}</div>
  const list = items.slice(0, limit)
  if (!list.length) return <div className="hud-empty">{empty}</div>
  const M = max || Math.max(...list.map(x => +x.v || 0), 1) * 1.08
  const A = avg === true ? list.reduce((s, x) => s + (+x.v || 0), 0) / list.length : avg
  return <div className="hud-bars">{list.map((x, i) => {
    const p = Math.max(0, Math.min(100, (+x.v || 0) / M * 100))
    return <div key={x.id ?? x.name} className={cx('hud-bar-row', onItem && 'click')} onClick={() => onItem?.(x)}>
      <span className={cx('idx', i < 3 && 'top')}>{i + 1}</span>
      <span className="name" title={x.name}>{x.name}</span>
      <div className="hud-bar-track"><div className={cx('hud-bar-fill', x.c || c)} style={{ width: p + '%' }} />
        {A != null && <span className="hud-bar-mark" style={{ left: `calc(${Math.min(100, A / M * 100)}% - 1px)` }} title={`均值 ${fmt(A, n)}`} />}</div>
      <span className="val">{showV(x.v, n)}{unit && <small>{unit}</small>}</span>
    </div>
  })}</div>
}

// ---------- 指标矩阵 ----------
export function HudKv({ items = [], cols = 2 }) {
  return <div className={cx('hud-kv-grid', cols > 2 && `cols-${cols}`)}>{items.map((x, i) =>
    <div key={x.k ?? i} className="hud-kv-item"><span className="k" title={x.k}>{x.k}</span>
      <span className="v" style={x.color ? { color: x.color } : null}>{showV(x.v, x.n ?? 1)}{x.unit && <small>{x.unit}</small>}</span></div>)}</div>
}

// ---------- 图表（深色 HUD 配色由 ui.jsx baseOption 统一） ----------
export function HudChart({ option, height, style, onClick }) {
  return <div style={{ flex: height ? 'none' : 1, height: height || undefined, minHeight: 0, ...style }}><Chart option={option} onClick={onClick} /></div>
}

// ---------- 全屏舞台：地图 / 3D 画布铺满 .page 外的 1920×1080，HUD 浮层叠加 ----------
// 用法：<HudStage bg={<MapView/>}>…浮层…</HudStage>；bg 层占满舞台，children 在 .page 区域内
export function HudStage({ bg, children, vignette = true }) {
  return <>
    <div className="hud-stage" style={{ position: 'fixed' }}>
      <div className="hud-stage-bg">{bg}</div>
      {vignette && <div className="hud-vignette" />}
    </div>
    <div style={{ position: 'absolute', inset: 0, zIndex: 5, pointerEvents: 'none' }}>
      <div style={{ position: 'absolute', inset: 0, pointerEvents: 'none' }} className="hud-stage-fg">{children}</div>
    </div>
  </>
}

// ---------- 左右浮层列（410px，可折叠） ----------
export function HudCols({ left, right, width = 410, top = 0, bottom = 0, collapsible = true }) {
  const [lo, setLo] = useState(true), [ro, setRo] = useState(true)
  return <div className="hud-cols" style={{ top, bottom }}>
    {left && lo && <div className="hud-col l" style={{ width }}>{left}</div>}
    {right && ro && <div className="hud-col r" style={{ width }}>{right}</div>}
    {collapsible && left && <span className="hud-col-toggle l" style={{ left: lo ? width : 0 }} onClick={() => setLo(!lo)} title={lo ? '收起左侧' : '展开左侧'}>
      <Icon n={lo ? 'chevLeft' : 'chevRight'} s={14} /></span>}
    {collapsible && right && <span className="hud-col-toggle r" style={{ right: ro ? width : 0 }} onClick={() => setRo(!ro)} title={ro ? '收起右侧' : '展开右侧'}>
      <Icon n={ro ? 'chevRight' : 'chevLeft'} s={14} /></span>}
  </div>
}

// ---------- 玻璃下拉（替换原生 select） ----------
// items: [{k, t, group?, disabled?, r?(右侧说明), indent?}]
export function HudDropdown({ value, items = [], onChange, label, icon, align = 'left', width, menuWidth, title }) {
  const [open, setOpen] = useState(false), ref = useRef()
  useEffect(() => {
    if (!open) return
    const f = e => { if (!ref.current?.contains(e.target)) setOpen(false) }
    const k = e => { if (e.key === 'Escape') setOpen(false) }
    document.addEventListener('mousedown', f); document.addEventListener('keydown', k)
    return () => { document.removeEventListener('mousedown', f); document.removeEventListener('keydown', k) }
  }, [open])
  const cur = items.find(x => String(x.k) === String(value))
  let lastGroup
  return <div className="hud-dd" ref={ref}>
    <button className={cx('hud-pill', open && 'active')} onClick={() => setOpen(!open)} title={title} style={width ? { width, justifyContent: 'space-between' } : null}>
      {icon && <Icon n={icon} s={15} />}<span style={{ overflow: 'hidden', textOverflow: 'ellipsis', maxWidth: 200 }}>{label ?? cur?.t ?? '请选择'}</span>
      <Icon n="chevDown" s={14} style={{ opacity: .7, transform: open ? 'rotate(180deg)' : null, transition: 'transform .15s' }} /></button>
    {open && <div className={'hud-dd-menu ' + align} style={menuWidth ? { width: menuWidth } : null}>
      {items.map(x => {
        const g = x.group && x.group !== lastGroup ? <div className="hud-dd-group" key={'g' + x.group}>{x.group}</div> : null
        lastGroup = x.group
        return <React.Fragment key={x.k}>{g}
          <button className={cx('hud-dd-item', String(x.k) === String(value) && 'on', x.disabled && 'dis')} disabled={x.disabled}
            style={x.indent ? { paddingLeft: 10 + x.indent * 14 } : null}
            onClick={() => { if (x.disabled) return; setOpen(false); onChange?.(x.k, x) }}>
            {x.icon && <Icon n={x.icon} s={14} />}<span style={{ overflow: 'hidden', textOverflow: 'ellipsis' }}>{x.t}</span>{x.r && <span className="r">{x.r}</span>}</button>
        </React.Fragment>
      })}
    </div>}
  </div>
}
