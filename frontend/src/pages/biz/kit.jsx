// T17 业务办理端公共层：接口封装、身份/权限上下文、浅色组件（表格、分页、弹窗、表单、提示、图表配置）
// T23 kit 2.0（Clean Azure & Aqua Light）：外观按设计稿 02 业务系统规范升级，原有导出与 props 全部向后兼容；
//   新增 BizIcon / Spark / Kpi / BizChart / FilterBar / SlaBadge / Steps / Stars / useEsc，
//   Table 加 loading 骨架、数值右对齐、右侧固定操作列、空态行动按钮；Drawer / Modal 支持 Esc 关闭与 dirty 离开确认；
//   Btn 支持 icon / loading，并把旧写法里的字符图标（「+ 新建」「下一页 ›」「‹ 上一周」「清除 ×」「↻」「↑」「↓」）自动换成 SVG。
import React, { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { http, api } from '../../api'
import { useApp } from '../../ctx'
import Icon, { PATHS } from '../../components/hud/Icon'
import { Chart } from '../../components/ui'

// ---------------------------------------------------------------- 接口
export const biz = {
  get: (p, params) => http.get('/biz' + p, { params: clean(params) }),
  post: (p, body) => http.post('/biz' + p, body || {}),
  put: (p, body) => http.put('/biz' + p, body || {}),
}
function clean(o) {
  if (!o) return o
  const r = {}
  Object.entries(o).forEach(([k, v]) => { if (v !== '' && v != null && v !== false) r[k] = v === true ? 1 : v })
  return r
}

// useLoad：取数 + 手动刷新；切换组织（ver 变化）自动重取
export function useLoad(fn, deps = []) {
  const { ver } = useApp() || {}
  const [st, set] = useState({ data: null, loading: true, error: null })
  const [tick, setTick] = useState(0)
  useEffect(() => {
    let alive = true
    set(s => ({ ...s, loading: true }))
    fn().then(d => alive && set({ data: d, loading: false, error: null }))
      .catch(e => alive && set(s => ({ data: s.data, loading: false, error: e.message })))
    return () => { alive = false }
    // eslint-disable-next-line
  }, [...deps, ver, tick])
  const reload = useCallback(() => setTick(t => t + 1), [])
  return { ...st, reload }
}

// ---------------------------------------------------------------- 身份 / 权限
const BizCtx = createContext(null)
export const useBiz = () => useContext(BizCtx)
export function BizProvider({ me, reloadMe, children }) {
  const btns = new Set(me?.buttons || [])
  const value = {
    me, reloadMe,
    can: code => btns.has('*') || btns.has(code),
    menu: code => (me?.menus || []).includes(code),
  }
  return <BizCtx.Provider value={value}>{children}</BizCtx.Provider>
}
// 按钮权限：无权限时不渲染
export function Can({ b, children }) { const { can } = useBiz(); return can(b) ? children : null }

// 当前视角可见厂站（/api/plants 已按组织范围过滤）
export function usePlants() {
  const { data } = useLoad(() => api.plants(), [])
  return data || []
}

// URL 查询参数读写（?id=、?plantId=&day=、?tab=）
export function useQS() {
  const [sp, setSp] = useSearchParams()
  const get = k => sp.get(k) || ''
  const set = (patch, replace = true) => {
    const n = new URLSearchParams(sp)
    Object.entries(patch).forEach(([k, v]) => { if (v === '' || v == null) n.delete(k); else n.set(k, v) })
    setSp(n, { replace })
  }
  return [get, set]
}

// ---------------------------------------------------------------- 图标
// 优先用公共 components/hud/Icon.jsx 的 PATHS；公共库没有的少量图标在这里私有补齐（不改公共 Icon.jsx）
const PRIV = {
  star: '<path d="M12 2.8l2.8 5.8 6.4.9-4.6 4.5 1.1 6.3L12 17.3l-5.7 3 1.1-6.3L2.8 9.5l6.4-.9z"/>',
  arrowUp: '<path d="M12 19V5M5 12l7-7 7 7"/>',
  arrowDown: '<path d="M12 5v14M19 12l-7 7-7-7"/>',
  message: '<path d="M21 12a8 8 0 0 1-11.8 7L3 21l2-6.2A8 8 0 1 1 21 12z"/>',
  inbox: '<path d="M22 12h-6l-2 3h-4l-2-3H2"/><path d="M5.5 5.1 2 12v6a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-6l-3.5-6.9A2 2 0 0 0 16.8 4H7.2a2 2 0 0 0-1.7 1.1z"/>',
  checkCircle: '<circle cx="12" cy="12" r="9"/><path d="m8.5 12.2 2.4 2.4 4.8-5.2"/>',
  xCircle: '<circle cx="12" cy="12" r="9"/><path d="m15 9-6 6M9 9l6 6"/>',
  loader: '<path d="M12 3a9 9 0 1 0 9 9"/>',
  corner: '<path d="M9 14 4 9l5-5"/><path d="M4 9h10.5a5.5 5.5 0 0 1 0 11H11"/>',
  upload: '<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><path d="m17 8-5-5-5 5M12 3v12"/>',
  paperclip: '<path d="m21.44 11.05-9.19 9.19a6 6 0 0 1-8.49-8.49l8.57-8.57A4 4 0 1 1 18 8.84l-8.59 8.57a2 2 0 0 1-2.83-2.83l8.49-8.48"/>',
  download: '<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><path d="m7 10 5 5 5-5M12 15V3"/>',
  trash: '<path d="M3 6h18"/><path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6"/><path d="M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/><path d="M10 11v6M14 11v6"/>',
  externalLink: '<path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/><path d="M15 3h6v6M10 14 21 3"/>',
}
export function BizIcon({ n, s = 16, c = 'currentColor', w = 1.8, fill, style, className, title }) {
  if (!PRIV[n]) return <Icon n={n} s={s} c={c} w={w} style={style} className={className} title={title} />
  return <svg width={s} height={s} viewBox="0 0 24 24" fill={fill || 'none'} stroke={c} strokeWidth={w}
    strokeLinecap="round" strokeLinejoin="round" style={{ flex: 'none', ...style }} className={className}
    aria-hidden={title ? undefined : true} role={title ? 'img' : undefined}
    dangerouslySetInnerHTML={{ __html: (title ? `<title>${title}</title>` : '') + PRIV[n] }} />
}
export const hasIcon = n => !!(PRIV[n] || PATHS[n])

// ---------------------------------------------------------------- Esc 栈：只关最上层的抽屉/弹窗/面板
const escStack = []
let escBound = false
export function useEsc(fn, on = true) {
  const ref = useRef(fn); ref.current = fn
  useEffect(() => {
    if (!on) return
    if (!escBound) {
      escBound = true
      document.addEventListener('keydown', e => {
        if (e.key !== 'Escape' || !escStack.length) return
        e.preventDefault(); escStack[escStack.length - 1].current?.()
      })
    }
    escStack.push(ref)
    return () => { const i = escStack.lastIndexOf(ref); if (i >= 0) escStack.splice(i, 1) }
  }, [on])
}

// ---------------------------------------------------------------- 提示
const toastSubs = new Set()
export const toast = { ok: m => toastSubs.forEach(f => f({ m, err: false })), err: m => toastSubs.forEach(f => f({ m, err: true })) }
export function ToastHost() {
  const [list, set] = useState([])
  useEffect(() => {
    const f = t => {
      const id = Math.random()
      set(l => [...l, { ...t, id }])
      setTimeout(() => set(l => l.filter(x => x.id !== id)), t.err ? 4000 : 2200)
    }
    toastSubs.add(f); return () => toastSubs.delete(f)
  }, [])
  return <div className="biz-toast-box">{list.map(t => <div key={t.id} className={'biz-toast' + (t.err ? ' biz-err' : '')}>
    <BizIcon n={t.err ? 'xCircle' : 'checkCircle'} s={16} />{t.m}</div>)}</div>
}
// 写操作统一包装：busy 防重复提交，成功提示，失败弹错
export function useAct() {
  const [busy, setBusy] = useState(false)
  const run = async (fn, okMsg) => {
    if (busy) return
    setBusy(true)
    try { const r = await fn(); if (okMsg) toast.ok(okMsg); return r ?? true } catch (e) { toast.err(e.message); return undefined } finally { setBusy(false) }
  }
  return [run, busy]
}

// ---------------------------------------------------------------- 基础组件
// 卡片：title / ext 兼容旧用法；2.0 增加 icon（标题前图标）、sub（标题后灰字）、className、bodyStyle
export function Card({ title, ext, children, flush, style, icon, sub, className, bodyStyle }) {
  return <div className={'biz-card' + (className ? ' ' + className : '')} style={style}>
    {(title || ext) && <div className="biz-card-hd">
      <h3>{icon && <BizIcon n={icon} s={16} />}{title}</h3>{sub && <span className="biz-card-sub">{sub}</span>}
      {ext && <div className="biz-ext">{ext}</div>}</div>}
    <div className={'biz-card-bd' + (flush ? ' biz-flush' : '')} style={bodyStyle}>{children}</div>
  </div>
}

// 迷你趋势折线（不依赖 ECharts）；data 为数值数组
export function Spark({ data, color = '#1677ff', w = 96, h = 34 }) {
  const vs = (data || []).map(Number).filter(v => !isNaN(v))
  if (vs.length < 2) return null
  const mx = Math.max(...vs), mn = Math.min(...vs), sp = mx - mn || 1
  const pts = vs.map((v, i) => [i * (w - 4) / (vs.length - 1) + 2, h - 3 - (v - mn) / sp * (h - 8)])
  const line = pts.map(p => p.map(x => x.toFixed(1)).join(',')).join(' ')
  const last = pts[pts.length - 1]
  return <svg className="biz-spark" width={w} height={h} viewBox={`0 0 ${w} ${h}`} aria-hidden>
    <polygon points={`2,${h} ${line} ${w - 2},${h}`} fill={color} fillOpacity=".1" />
    <polyline points={line} fill="none" stroke={color} strokeWidth="1.8" strokeLinejoin="round" strokeLinecap="round" />
    <circle cx={last[0]} cy={last[1]} r="2.6" fill="#fff" stroke={color} strokeWidth="1.6" />
  </svg>
}

const TONE = {
  blue: ['#eff6ff', '#1677ff'], aqua: ['#ecfeff', '#0891b2'], green: ['#ecfdf5', '#10b981'], orange: ['#fffbeb', '#d97706'],
  red: ['#fef2f2', '#ef4444'], purple: ['#f5f3ff', '#7c3aed'], gray: ['#f1f5f9', '#64748b'],
}
// 统计卡 / KPI 卡：k v unit onClick color 兼容旧用法；2.0 增加 icon、tone、sub、spark（数组）
export function Stat({ k, v, unit, onClick, color, icon, tone, sub, spark }) {
  const [bg, fg] = TONE[tone] || TONE.blue
  return <div className={'biz-stat' + (onClick ? ' biz-click' : '') + (icon || spark ? ' biz-stat-lg' : '')} onClick={onClick}>
    <div className="biz-stat-top"><span className="biz-stat-k">{k}</span>
      {icon && <span className="biz-stat-ico" style={{ background: bg, color: fg }}><BizIcon n={icon} s={17} /></span>}</div>
    <div className="biz-stat-mid">
      <div style={{ minWidth: 0 }}>
        <div className="biz-stat-v" style={color ? { color } : null}>{v ?? '--'}{unit && <small>{unit}</small>}</div>
        {sub && <div className="biz-stat-sub">{sub}</div>}
      </div>
      {spark && <Spark data={spark} color={color || fg} />}
    </div>
  </div>
}
export const Kpi = Stat

// 语义胶囊：c = green|blue|orange|red|purple|gray；2.0 增加 dot（前置圆点）、icon
export function Tag({ c = 'blue', children, dot, icon, title }) {
  return <span className={'biz-tag ' + c} title={title}>{dot && <i className="biz-tag-dot" />}{icon && <BizIcon n={icon} s={12} w={2} />}{children}</span>
}

// 旧代码里的字符图标 → SVG（只处理首尾的固定写法，其余文字原样保留）
const HEAD = [['+ ', 'plus'], ['‹ ', 'chevLeft'], ['↻ ', 'refresh']]
const TAIL = [[' ›', 'chevRight'], [' ×', 'x']]
const ONLY = { '×': 'x', '↑': 'chevUp', '↓': 'chevDown', '↻': 'refresh', '›': 'chevRight', '‹': 'chevLeft' }
function glyph(children) {
  if (typeof children === 'string' && ONLY[children.trim()]) return [ONLY[children.trim()], null, null]
  const arr = Array.isArray(children) ? [...children] : [children]
  let pre = null, post = null
  if (typeof arr[0] === 'string') {
    const h = HEAD.find(([g]) => arr[0].startsWith(g))
    if (h) { pre = h[1]; arr[0] = arr[0].slice(h[0].length) }
  }
  const li = arr.length - 1
  if (typeof arr[li] === 'string') {
    const t = TAIL.find(([g]) => arr[li].endsWith(g))
    if (t) { post = t[1]; arr[li] = arr[li].slice(0, -t[0].length) }
  }
  return [pre, pre || post ? (Array.isArray(children) ? arr : arr[0]) : children, post]
}
// 按钮：kind = pri|danger|ok|link|soft，sm 小号；2.0 增加 icon（图标名）、loading（转圈并锁定）
export function Btn({ kind, sm, children, icon, loading, disabled, className, ...p }) {
  const cls = ['biz-btn', kind && 'biz-' + kind, sm && 'biz-sm', className].filter(Boolean).join(' ')
  const [pre, body, post] = glyph(children)
  const ic = loading ? 'loader' : icon || pre
  const s = sm ? 13 : 15
  return <button type="button" className={cls + (body == null || body === '' ? ' biz-btn-ic' : '')} disabled={disabled || loading} {...p}>
    {ic && <BizIcon n={ic} s={s} w={2} className={loading ? 'biz-spin' : undefined} />}{body}{post && <BizIcon n={post} s={s} w={2} />}
  </button>
}

export function Loading({ st }) {
  if (st?.error && !st.data) return <div className="biz-alert biz-err">加载失败：{st.error}</div>
  return <div className="biz-loading"><BizIcon n="loader" s={18} w={2.2} className="biz-spin" />加载中…</div>
}
// 空态：text 兼容旧用法；2.0 增加 icon、sub、act（行动引导按钮，如「+ 立即新建」）
export function Empty({ text = '暂无数据', icon = 'inbox', sub, act }) {
  return <div className="biz-empty">
    <span className="biz-empty-ic"><BizIcon n={icon} s={22} /></span>
    <div className="biz-empty-t">{text}</div>{sub && <div className="biz-empty-s">{sub}</div>}{act && <div className="biz-empty-a">{act}</div>}
  </div>
}

// 标签页：items [{k, n, c}]，c 为计数徽章
export function Tabs({ items, value, onChange }) {
  return <div className="biz-tabs">{items.map(t => <div key={t.k} className={'biz-tab' + (t.k === value ? ' biz-on' : '')} onClick={() => onChange(t.k)}>
    {t.icon && <BizIcon n={t.icon} s={15} />}{t.n}{t.c ? <span className="biz-tab-cnt">{t.c}</span> : null}</div>)}</div>
}

// Table：columns [{k, t, w, num, r:(row)=>node, fixed:'right', align}]
//   num 列右对齐 + 等宽数字；k === 'op' 或 fixed === 'right' 的列在窄屏横向滚动时固定在右侧
//   2.0 增加 loading（无数据时显示骨架行）、emptyAct（空态行动按钮）、maxH（限高后表头吸顶）
export function Table({ columns, rows, onRow, rowKey = 'id', selected, rowClass, empty, emptyAct, loading, maxH }) {
  const fix = c => c.fixed === 'right' || c.k === 'op'
  const cls = c => [c.num ? 'biz-num' : c.align === 'center' ? 'biz-ctr' : '', fix(c) ? 'biz-fix-r' : ''].filter(Boolean).join(' ') || undefined
  const skel = loading && !rows?.length
  return <div className={'biz-table-wrap' + (maxH ? ' biz-table-scroll' : '')} style={maxH ? { maxHeight: maxH } : null}><table className="biz-table">
    <thead><tr>{columns.map(c => <th key={c.k || c.t} className={cls(c)} style={{ width: c.w, textAlign: c.num ? 'right' : undefined }}>{c.t}</th>)}</tr></thead>
    <tbody>{skel ? [0, 1, 2, 3, 4].map(i => <tr key={'sk' + i} className="biz-skel-row">{columns.map(c => <td key={c.k || c.t}><i className="biz-skel" /></td>)}</tr>)
      : (rows || []).map((r, i) => <tr key={r[rowKey] ?? i} onClick={onRow ? () => onRow(r) : undefined}
      className={[onRow && 'biz-row-click', selected != null && r[rowKey] === selected && 'biz-row-on', rowClass?.(r)].filter(Boolean).join(' ')}>
      {columns.map(c => <td key={c.k || c.t} className={cls(c)}>{c.r ? c.r(r) : (r[c.k] ?? '')}</td>)}
    </tr>)}</tbody>
  </table>{!skel && !rows?.length && <Empty text={empty} act={emptyAct} />}</div>
}

// 分页：右对齐，带页码；page 从 1 开始
function pageList(p, n) {
  if (n <= 7) return Array.from({ length: n }, (_, i) => i + 1)
  const s = new Set([1, n, p - 1, p, p + 1].filter(x => x >= 1 && x <= n))
  const a = [...s].sort((x, y) => x - y), r = []
  a.forEach((x, i) => { if (i && x - a[i - 1] > 1) r.push('…' + x); r.push(x) })
  return r
}
export function Pager({ page, size, total, onChange }) {
  const pages = Math.max(1, Math.ceil((total || 0) / size))
  return <div className="biz-pager"><span className="biz-pager-t">共 <b>{total || 0}</b> 条</span>
    <Btn sm icon="chevLeft" disabled={page <= 1} onClick={() => onChange(page - 1)} title="上一页" />
    {pageList(page, pages).map(x => typeof x === 'string' ? <span key={x} className="biz-pager-gap">…</span>
      : <button type="button" key={x} className={'biz-pager-n' + (x === page ? ' biz-on' : '')} onClick={() => x !== page && onChange(x)}>{x}</button>)}
    <Btn sm icon="chevRight" disabled={page >= pages} onClick={() => onChange(page + 1)} title="下一页" />
  </div>
}

// 抽屉 / 弹窗：Esc 关闭最上层；dirty 为真时关闭前二次确认（未保存表单离开提醒）
function useGuardClose(onClose, dirty) {
  return useCallback(() => {
    if (dirty && !window.confirm('有未保存的修改，确定关闭吗？')) return
    onClose && onClose()
  }, [onClose, dirty])
}
export function Drawer({ title, onClose, children, footer, width = 640, dirty, sub, ext }) {
  const close = useGuardClose(onClose, dirty)
  useEsc(close)
  return <div className="biz-mask" onMouseDown={e => e.target === e.currentTarget && close()}>
    <div className="biz-drawer" style={{ width }} role="dialog" aria-modal="true">
      <div className="biz-dlg-hd"><div className="biz-dlg-tt">{title}{sub && <div className="biz-dlg-sub">{sub}</div>}</div>
        {ext && <div className="biz-dlg-ext">{ext}</div>}
        <button type="button" className="biz-x" onClick={close} title="关闭（Esc）"><BizIcon n="x" s={18} /></button></div>
      <div className="biz-dlg-bd">{children}</div>
      {footer && <div className="biz-dlg-ft">{footer}</div>}
    </div>
  </div>
}
export function Modal({ title, onClose, children, footer, width = 560, dirty }) {
  const close = useGuardClose(onClose, dirty)
  useEsc(close)
  return <div className="biz-mask biz-center" onMouseDown={e => e.target === e.currentTarget && close()}>
    <div className="biz-modal" style={{ width }} role="dialog" aria-modal="true">
      <div className="biz-dlg-hd"><div className="biz-dlg-tt">{title}</div>
        <button type="button" className="biz-x" onClick={close} title="关闭（Esc）"><BizIcon n="x" s={18} /></button></div>
      <div className="biz-dlg-bd">{children}</div>
      {footer && <div className="biz-dlg-ft">{footer}</div>}
    </div>
  </div>
}
// 意见/确认弹窗：返回 Promise<string|null>
const promptSubs = new Set()
export function askText(title, { required = false, placeholder = '', okText = '确定', danger = false } = {}) {
  return new Promise(res => promptSubs.forEach(f => f({ title, required, placeholder, okText, danger, res })))
}
export function PromptHost() {
  const [p, setP] = useState(null)
  const [v, setV] = useState('')
  useEffect(() => { const f = x => { setV(''); setP(x) }; promptSubs.add(f); return () => promptSubs.delete(f) }, [])
  if (!p) return null
  const close = r => { p.res(r); setP(null) }
  return <Modal title={p.title} onClose={() => close(null)} width={460} footer={<>
    <Btn onClick={() => close(null)}>取消</Btn>
    <Btn kind={p.danger ? 'danger' : 'pri'} disabled={p.required && !v.trim()} onClick={() => close(v.trim())}>{p.okText}</Btn></>}>
    <textarea className="biz-in" autoFocus value={v} onChange={e => setV(e.target.value)} placeholder={p.placeholder || (p.required ? '必填' : '选填')} />
  </Modal>
}

export function Field({ label, req, full, hint, children }) {
  return <div className={'biz-field' + (full ? ' biz-full' : '')}>
    {label && <label>{req && <span className="biz-req">*</span>}{label}</label>}{children}{hint && <span className="biz-hint">{hint}</span>}
  </div>
}
// 受控输入：Input/Select/Area 都接收 value + onChange(value)
export function Input({ value, onChange, type = 'text', bad, ...p }) {
  return <input className={'biz-in' + (bad ? ' biz-bad' : '')} type={type} value={value ?? ''} onChange={e => onChange(e.target.value)} {...p} />
}
export function Area({ value, onChange, ...p }) {
  return <textarea className="biz-in" value={value ?? ''} onChange={e => onChange(e.target.value)} {...p} />
}
export function Select({ value, onChange, options, all, style, ...p }) {
  return <select className="biz-in" value={value ?? ''} onChange={e => onChange(e.target.value)} style={style} {...p}>
    {all !== undefined && <option value="">{all}</option>}
    {options.map(o => typeof o === 'object' ? <option key={o.v} value={o.v}>{o.n}</option> : <option key={o} value={o}>{o}</option>)}
  </select>
}
export function Check({ checked, onChange, children, disabled }) {
  return <label className="biz-check" style={disabled ? { opacity: .5, cursor: 'not-allowed' } : null}>
    <input type="checkbox" checked={!!checked} disabled={disabled} onChange={e => onChange(e.target.checked)} />{children}</label>
}
const PLANT_BIZ_LABEL = { supply: '供水', wwtp: '污水', hydro: '水利', rural: '农水' }
const plantBizType = p => (p?.bizType || '').trim() || 'wwtp'
export function PlantSelect({ value, onChange, all = '全部厂站', plants, bizType }) {
  const ps = plants || usePlants()
  const filtered = useMemo(() => {
    if (!bizType || (Array.isArray(bizType) && !bizType.length)) return ps
    const allow = new Set((Array.isArray(bizType) ? bizType : [bizType]).map(x => String(x || '').trim()).filter(Boolean))
    if (!allow.size) return ps
    return ps.filter(p => allow.has(plantBizType(p)))
  }, [ps, bizType])
  const multiType = useMemo(() => new Set(filtered.map(plantBizType)).size > 1, [filtered])
  return <Select value={value} onChange={onChange} all={all === false ? undefined : all} style={{ minWidth: 160 }}
    options={filtered.map(p => {
      const base = p.shortName || p.name
      const suffix = multiType && PLANT_BIZ_LABEL[plantBizType(p)] ? ` · ${PLANT_BIZ_LABEL[plantBizType(p)]}` : ''
      return { v: String(p.id), n: base + suffix }
    })} />
}
// 搜索框：回车或失焦提交
export function Search({ value, onChange, placeholder = '关键字' }) {
  const [v, setV] = useState(value || '')
  useEffect(() => setV(value || ''), [value])
  return <span className="biz-search"><BizIcon n="search" s={14} />
    <input className="biz-in" style={{ width: 200 }} placeholder={placeholder + '，回车搜索'} value={v}
      onChange={e => setV(e.target.value)} onKeyDown={e => e.key === 'Enter' && onChange(v.trim())} onBlur={() => v.trim() !== (value || '') && onChange(v.trim())} /></span>
}

// 紧凑筛选工具栏：左侧 children（下拉、搜索），右侧 right（刷新 / 导出 / + 新建）
export function FilterBar({ children, right, style, className }) {
  return <div className={'biz-bar biz-filter' + (className ? ' ' + className : '')} style={style}>
    {children}{right && <><span className="biz-sp" />{right}</>}
  </div>
}

// SLA 剩余 / 超时胶囊：dueAt 为截止时间（每分钟刷新）；没有 dueAt 时只按 overdue 显示「已超时」；done 显示已完成
const dur = ms => {
  const m = Math.max(1, Math.round(ms / 60000)), d = Math.floor(m / 1440), h = Math.floor(m % 1440 / 60), mm = m % 60
  return d ? `${d} 天 ${h}h` : h ? `${h}h ${mm}m` : `${mm}m`
}
export function SlaBadge({ dueAt, overdue, done, warnHours = 4, text }) {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => { if (!dueAt || done) return; const t = setInterval(() => setNow(Date.now()), 60000); return () => clearInterval(t) }, [dueAt, done])
  if (done) return <span className="biz-sla biz-norm">已完成</span>
  const due = dueAt ? new Date(dueAt).getTime() : NaN
  if (!isNaN(due)) {
    const diff = due - now
    if (diff < 0) return <span className="biz-sla biz-over" title={'截止 ' + fmtT(dueAt)}>已超时 {dur(-diff)}</span>
    const d = new Date(due), td = new Date(now)
    if (diff < warnHours * 3600000) return <span className="biz-sla" title={'截止 ' + fmtT(dueAt)}>剩余 {dur(diff)}</span>
    const same = d.toDateString() === td.toDateString()
    return <span className="biz-sla biz-norm" title={'截止 ' + fmtT(dueAt)}>{same ? `今日 ${pad(d.getHours())}:${pad(d.getMinutes())} 截止` : `剩余 ${dur(diff)}`}</span>
  }
  if (overdue) return <span className="biz-sla biz-over">已超时</span>
  return text ? <span className="biz-sla biz-norm">{text}</span> : null
}

// 水平步骤条：items [{n, sub}] 或字符串数组；cur 为当前节点下标，finished 为全部完成
export function Steps({ items, cur = 0, finished }) {
  return <div className="biz-steps">{(items || []).map((x, i) => {
    const it = typeof x === 'object' ? x : { n: x }
    const done = finished || i < cur, on = !finished && i === cur
    return <div key={i} className={'biz-step' + (done ? ' biz-done' : on ? ' biz-cur' : '')}>
      <div className="biz-step-dot">{done ? <BizIcon n="check" s={14} w={2.6} /> : i + 1}</div>{it.n}
      {it.sub && <div className="biz-muted" style={{ fontSize: 12 }}>{it.sub}</div>}</div>
  })}</div>
}
// 评级星：n 颗实心 + (max - n) 颗空心
export function Stars({ n = 0, max = 5, s = 14 }) {
  const k = Math.max(0, Math.min(max, Math.round(Number(n) || 0)))
  return <span className="biz-stars" title={`${k} / ${max}`}>{Array.from({ length: max }, (_, i) =>
    <BizIcon key={i} n="star" s={s} w={1.6} c={i < k ? '#f59e0b' : '#cbd5e1'} fill={i < k ? '#f59e0b' : 'none'} />)}</span>
}

// 简单表单状态
export function useForm(init) {
  const [f, setF] = useState(init)
  const ref = useRef(f); ref.current = f
  const bind = k => ({ value: f[k], onChange: v => setF(x => ({ ...x, [k]: v })) })
  return [f, setF, bind]
}

// ---------------------------------------------------------------- 格式化
export const fmtN = (v, n = 2) => v == null || v === '' || isNaN(v) ? '--' : Number(v).toLocaleString('zh-CN', { maximumFractionDigits: n })
const pad = n => String(n).padStart(2, '0')
export function fmtT(t, withSec) {
  if (!t) return '--'
  const d = new Date(t); if (isNaN(d)) return String(t)
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}${withSec ? ':' + pad(d.getSeconds()) : ''}`
}
export const today = () => { const d = new Date(); return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}` }
export const thisMonth = () => today().slice(0, 7)
export const prevMonth = () => { const d = new Date(); d.setDate(1); d.setMonth(d.getMonth() - 1); return `${d.getFullYear()}-${pad(d.getMonth() + 1)}` }

export const prioName = { 1: '紧急', 2: '重要', 3: '一般' }
export const prioTag = p => <Tag c={p === 1 ? 'red' : p === 2 ? 'orange' : 'gray'}>{prioName[p] || '一般'}</Tag>
export const woStatusColor = { draft: 'gray', pending: 'orange', processing: 'blue', review: 'purple', done: 'green' }

// ---------------------------------------------------------------- 浅色图表（覆盖 ui.jsx Chart 的深色默认值）
// 设计稿色盘：清透蓝 / 青 / 绿 / 琥珀 / 紫 / 红，网格线 #eef2f6、轴线 #cbd5e1、文字 #64748b
export const BIZ_COLORS = ['#1677ff', '#0ea5e9', '#10b981', '#f59e0b', '#8b5cf6', '#ef4444', '#14b8a6', '#6366f1']
const lightAxis = {
  axisLine: { lineStyle: { color: '#cbd5e1' } }, axisTick: { show: false }, axisLabel: { color: '#64748b' },
  splitLine: { lineStyle: { color: '#eef2f6' } }, nameTextStyle: { color: '#64748b' },
}
export function light(o) {
  o = o || {}
  const ax = a => a && (Array.isArray(a) ? a : [a]).map(x => ({ ...lightAxis, ...x }))
  return {
    color: BIZ_COLORS,
    textStyle: { color: '#475569', fontFamily: '"PingFang SC","Microsoft YaHei",sans-serif' },
    tooltip: { trigger: 'axis', backgroundColor: '#fff', borderColor: '#e6ecf5', borderWidth: 1, padding: [8, 12], textStyle: { color: '#0f172a', fontSize: 12 },
      extraCssText: 'border-radius:8px;box-shadow:0 8px 24px rgba(15,23,42,.10);',
      axisPointer: { lineStyle: { color: '#94a3b8' }, shadowStyle: { color: 'rgba(22,119,255,.06)' } } },
    legend: { textStyle: { color: '#475569' }, top: 0, right: 10, itemWidth: 12, itemHeight: 8, icon: 'roundRect' },
    grid: { left: 50, right: 20, top: 34, bottom: 28 },
    ...o,
    xAxis: ax(o.xAxis), yAxis: ax(o.yAxis),
  }
}
// 浅色 ECharts 封装：<BizChart option={...} height={280} />（option 按 light() 补齐浅色默认值）
export function BizChart({ option, height = 280, onClick, style }) {
  const o = useMemo(() => option ? light(option) : null, [option])
  if (!o) return <div className="biz-chart" style={{ height, ...style }}><Empty text="暂无图表数据" icon="chart" /></div>
  return <div className="biz-chart" style={{ height, ...style }}><Chart option={o} onClick={onClick} /></div>
}

// ---------------------------------------------------------------- 统一附件 / 影像留证面板
const ATT_ACCEPT = '.jpg,.jpeg,.png,.webp,.svg,.pdf,.doc,.docx,.xls,.xlsx,.csv'
const ATT_MAX_BYTES = 10 * 1024 * 1024
const ATT_CAT_LABEL = {
  evidence: '影像留证',
  report: '检测报告',
  manifest: '转移联单',
  contract: '合同要件',
  agreement: '协议凭证',
  filing: '上报回执',
  photo: '现场照片',
  other: '其他附件',
}
function attAuthHeaders() {
  const h = {}
  const t = localStorage.getItem('sw_token')
  if (t) h.Authorization = 'Bearer ' + t
  const org = localStorage.getItem('sw_org')
  if (org) h['X-Org-ID'] = org
  return h
}
function attFmtSize(bytes) {
  const n = Number(bytes) || 0
  if (n >= 1024 * 1024) return (n / (1024 * 1024)).toFixed(2) + ' MB'
  return Math.max(0.1, n / 1024).toFixed(1) + ' KB'
}
function attExt(name) {
  const s = String(name || '')
  const i = s.lastIndexOf('.')
  return i >= 0 ? s.slice(i).toLowerCase() : ''
}
function attIcon(name) {
  const ext = attExt(name)
  if (['.jpg', '.jpeg', '.png', '.webp', '.svg'].includes(ext)) return 'camera'
  if (['.pdf', '.doc', '.docx', '.xls', '.xlsx', '.csv'].includes(ext)) return 'file'
  return 'paperclip'
}
export function AttachPanel({ bizType, bizId, plantId = 0, category = 'evidence', canEdit = true, title = '佐证附件与影像留档' }) {
  const idNum = Number(bizId) || 0
  const inputRef = useRef(null)
  const [list, setList] = useState([])
  const [loading, setLoading] = useState(false)
  const [uploading, setUploading] = useState(false)
  const [preview, setPreview] = useState(null)

  const closePreview = useCallback(() => {
    setPreview(prev => {
      if (prev?.url) URL.revokeObjectURL(prev.url)
      return null
    })
  }, [])

  useEffect(() => () => {
    setPreview(prev => {
      if (prev?.url) URL.revokeObjectURL(prev.url)
      return null
    })
  }, [])

  const loadFiles = useCallback(async () => {
    if (!bizType || idNum <= 0) { setList([]); return }
    setLoading(true)
    try {
      const res = await biz.get('/files', { bizType, bizId: idNum })
      setList(res?.list || res?.items || [])
    } catch (e) {
      toast.err(e.message || '加载附件失败')
    } finally {
      setLoading(false)
    }
  }, [bizType, idNum])

  useEffect(() => { loadFiles() }, [loadFiles])

  const handleUpload = async e => {
    const file = e.target.files?.[0]
    if (e.target) e.target.value = ''
    if (!file) return
    if (file.size > ATT_MAX_BYTES) {
      toast.err('单文件最大支持 10MB')
      return
    }
    const fd = new FormData()
    fd.append('file', file)
    fd.append('bizType', bizType || '')
    fd.append('bizId', String(idNum))
    fd.append('plantId', String(Number(plantId) || 0))
    fd.append('category', category || 'evidence')
    setUploading(true)
    try {
      const res = await fetch('/api/biz/files/upload', {
        method: 'POST',
        headers: attAuthHeaders(),
        body: fd,
      })
      if (res.status === 401) {
        localStorage.removeItem('sw_token')
        location.href = '/login'
        return
      }
      const json = await res.json().catch(() => ({}))
      if (!res.ok || json.code !== 0) {
        throw new Error(json.msg || `上传失败（${res.status}）`)
      }
      toast.ok('附件已上传')
      await loadFiles()
    } catch (err) {
      toast.err(err.message || '上传失败')
    } finally {
      setUploading(false)
    }
  }

  const handlePreview = async item => {
    try {
      const res = await fetch(`/api/biz/files/${item.id}/preview`, { headers: attAuthHeaders() })
      if (res.status === 401) {
        localStorage.removeItem('sw_token')
        location.href = '/login'
        return
      }
      if (!res.ok) {
        const errJson = await res.json().catch(() => ({}))
        throw new Error(errJson.msg || `预览失败（${res.status}）`)
      }
      const blob = await res.blob()
      const url = URL.createObjectURL(blob)
      const ext = attExt(item.origName || item.storedName)
      const mime = String(item.mimeType || blob.type || '').toLowerCase()
      const mode = ['.jpg', '.jpeg', '.png', '.webp'].includes(ext) ? 'img'
        : (ext === '.svg' || ext === '.pdf' || mime.includes('svg') || mime.includes('pdf')) ? 'frame'
          : 'other'
      setPreview(prev => {
        if (prev?.url) URL.revokeObjectURL(prev.url)
        return { item, url, mode }
      })
    } catch (err) {
      toast.err(err.message || '预览失败')
    }
  }

  const handleDownload = async item => {
    try {
      const res = await fetch(`/api/biz/files/${item.id}/download`, { headers: attAuthHeaders() })
      if (res.status === 401) {
        localStorage.removeItem('sw_token')
        location.href = '/login'
        return
      }
      if (!res.ok) {
        const errJson = await res.json().catch(() => ({}))
        throw new Error(errJson.msg || `下载失败（${res.status}）`)
      }
      const blob = await res.blob()
      const url = URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      a.download = item.origName || 'attachment'
      document.body.appendChild(a)
      a.click()
      document.body.removeChild(a)
      setTimeout(() => URL.revokeObjectURL(url), 1000)
    } catch (err) {
      toast.err(err.message || '下载失败')
    }
  }

  const handleDelete = async item => {
    if (!window.confirm(`确定删除附件「${item.origName}」吗？删除后不可恢复。`)) return
    try {
      await biz.post(`/files/${item.id}/delete`, {})
      toast.ok('附件已删除')
      if (preview?.item?.id === item.id) closePreview()
      await loadFiles()
    } catch (err) {
      toast.err(err.message || '删除失败')
    }
  }

  if (idNum <= 0) {
    return <Card title={title} icon="paperclip">
      <div className="biz-muted" style={{ fontSize: 13 }}>保存单据后可上传佐证附件</div>
    </Card>
  }

  return <>
    <Card title={title} icon="paperclip" sub={list.length ? `共 ${list.length} 份` : undefined}
      ext={canEdit && <>
        <input ref={inputRef} type="file" accept={ATT_ACCEPT} style={{ display: 'none' }} onChange={handleUpload} />
        <Btn sm kind="soft" icon="refresh" onClick={loadFiles} disabled={loading} title="刷新附件" />
        <Btn sm kind="pri" icon="upload" loading={uploading} onClick={() => inputRef.current?.click()}>上传附件</Btn>
      </>}>
      {loading && !list.length ? <Loading />
        : !list.length ? <Empty icon="paperclip" text="暂无佐证附件" sub={canEdit ? '支持图片、SVG、PDF、Office 与 CSV，单文件不超过 10MB' : undefined} />
          : <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
            {list.map(it => <div key={it.id} style={{
              display: 'flex', alignItems: 'center', gap: 10, padding: '8px 12px',
              border: '1px solid #e6ecf5', borderRadius: 8, background: '#f8fafc', flexWrap: 'wrap',
            }}>
              <BizIcon n={attIcon(it.origName)} s={18} c="#1677ff" />
              <div style={{ flex: 1, minWidth: 180 }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                  <span style={{ fontWeight: 500, color: '#0f172a', wordBreak: 'break-all' }}>{it.origName}</span>
                  <Tag c="blue">{ATT_CAT_LABEL[it.category] || it.category || '附件'}</Tag>
                </div>
                <div className="biz-muted" style={{ fontSize: 12, marginTop: 2 }}>
                  <span>{attFmtSize(it.sizeBytes)}</span>
                  {it.sha256Hex && <span title={`SHA-256: ${it.sha256Hex}`}> · SHA256 {it.sha256Hex.slice(0, 10)}</span>}
                  <span> · {it.uploaderName || '未知'}</span>
                  <span> · {fmtT(it.createdAt)}</span>
                </div>
              </div>
              <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                <Btn sm kind="link" icon="eye" onClick={() => handlePreview(it)}>预览</Btn>
                <Btn sm kind="link" icon="download" onClick={() => handleDownload(it)}>下载</Btn>
                {canEdit && <Btn sm kind="link" icon="trash" style={{ color: '#ef4444' }} onClick={() => handleDelete(it)}>删除</Btn>}
              </div>
            </div>)}
          </div>}
    </Card>
    {preview && <Modal title={preview.item.origName || '附件预览'} width={820} onClose={closePreview}
      footer={<>
        <span className="biz-muted" style={{ marginRight: 'auto', fontSize: 12 }}>
          {attFmtSize(preview.item.sizeBytes)}{preview.item.sha256Hex ? ` · SHA256 ${preview.item.sha256Hex.slice(0, 10)}` : ''}
        </span>
        <Btn icon="download" onClick={() => handleDownload(preview.item)}>下载原件</Btn>
        <Btn kind="pri" onClick={closePreview}>关闭</Btn>
      </>}>
      {preview.mode === 'img'
        ? <img src={preview.url} alt={preview.item.origName} style={{ maxWidth: '100%', maxHeight: '70vh', display: 'block', margin: '0 auto', borderRadius: 6 }} />
        : preview.mode === 'frame'
          ? <iframe src={preview.url} title={preview.item.origName} sandbox="" style={{ width: '100%', height: '70vh', border: '1px solid #e2e8f0', borderRadius: 6, background: '#fff' }} />
          : <Empty icon="file" text="该格式暂不支持在线预览" sub="请点击下方「下载原件」在本地应用中查看" />}
    </Modal>}
  </>
}
