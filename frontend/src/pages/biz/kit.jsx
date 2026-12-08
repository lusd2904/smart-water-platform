// T17 业务办理端公共层：接口封装、身份/权限上下文、浅色组件（表格、分页、弹窗、表单、提示、图表配置）
import React, { createContext, useCallback, useContext, useEffect, useRef, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { http, api } from '../../api'
import { useApp } from '../../ctx'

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
  return <div className="biz-toast-box">{list.map(t => <div key={t.id} className={'biz-toast' + (t.err ? ' biz-err' : '')}>{t.m}</div>)}</div>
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
export function Card({ title, ext, children, flush, style }) {
  return <div className="biz-card" style={style}>
    {(title || ext) && <div className="biz-card-hd"><h3>{title}</h3>{ext && <div className="biz-ext">{ext}</div>}</div>}
    <div className={'biz-card-bd' + (flush ? ' biz-flush' : '')}>{children}</div>
  </div>
}
export function Stat({ k, v, unit, onClick, color }) {
  return <div className={'biz-stat' + (onClick ? ' biz-click' : '')} onClick={onClick}>
    <div className="biz-stat-k">{k}</div>
    <div className="biz-stat-v" style={color ? { color } : null}>{v ?? '--'}{unit && <small>{unit}</small>}</div>
  </div>
}
export function Tag({ c = 'blue', children }) { return <span className={'biz-tag ' + c}>{children}</span> }
export function Btn({ kind, sm, children, ...p }) {
  const cls = ['biz-btn', kind && 'biz-' + kind, sm && 'biz-sm'].filter(Boolean).join(' ')
  return <button type="button" className={cls} {...p}>{children}</button>
}
export function Loading({ st }) {
  if (st?.error && !st.data) return <div className="biz-alert biz-err">加载失败：{st.error}</div>
  return <div className="biz-loading">加载中…</div>
}
export function Empty({ text = '暂无数据' }) { return <div className="biz-empty">{text}</div> }

export function Tabs({ items, value, onChange }) {
  return <div className="biz-tabs">{items.map(t => <div key={t.k} className={'biz-tab' + (t.k === value ? ' biz-on' : '')} onClick={() => onChange(t.k)}>
    {t.n}{t.c ? <span className="biz-badge" style={{ marginLeft: 6 }}>{t.c}</span> : null}</div>)}</div>
}

// Table：columns [{k, t, w, num, r:(row)=>node}]
export function Table({ columns, rows, onRow, rowKey = 'id', selected, rowClass, empty }) {
  return <div className="biz-table-wrap"><table className="biz-table">
    <thead><tr>{columns.map(c => <th key={c.k || c.t} style={{ width: c.w, textAlign: c.num ? 'right' : undefined }}>{c.t}</th>)}</tr></thead>
    <tbody>{(rows || []).map((r, i) => <tr key={r[rowKey] ?? i} onClick={onRow ? () => onRow(r) : undefined}
      className={[onRow && 'biz-row-click', selected != null && r[rowKey] === selected && 'biz-row-on', rowClass?.(r)].filter(Boolean).join(' ')}>
      {columns.map(c => <td key={c.k || c.t} className={c.num ? 'biz-num' : undefined}>{c.r ? c.r(r) : (r[c.k] ?? '')}</td>)}
    </tr>)}</tbody>
  </table>{!rows?.length && <Empty text={empty} />}</div>
}
export function Pager({ page, size, total, onChange }) {
  const pages = Math.max(1, Math.ceil((total || 0) / size))
  return <div className="biz-pager">共 {total || 0} 条
    <Btn sm disabled={page <= 1} onClick={() => onChange(page - 1)}>上一页</Btn>
    <span>{page} / {pages}</span>
    <Btn sm disabled={page >= pages} onClick={() => onChange(page + 1)}>下一页</Btn>
  </div>
}

export function Drawer({ title, onClose, children, footer, width = 640 }) {
  return <div className="biz-mask" onMouseDown={e => e.target === e.currentTarget && onClose()}>
    <div className="biz-drawer" style={{ width }}>
      <div className="biz-dlg-hd">{title}<span className="biz-x" onClick={onClose}>×</span></div>
      <div className="biz-dlg-bd">{children}</div>
      {footer && <div className="biz-dlg-ft">{footer}</div>}
    </div>
  </div>
}
export function Modal({ title, onClose, children, footer, width = 560 }) {
  return <div className="biz-mask biz-center" onMouseDown={e => e.target === e.currentTarget && onClose()}>
    <div className="biz-modal" style={{ width }}>
      <div className="biz-dlg-hd">{title}<span className="biz-x" onClick={onClose}>×</span></div>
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
export function PlantSelect({ value, onChange, all = '全部厂站', plants }) {
  const ps = plants || usePlants()
  return <Select value={value} onChange={onChange} all={all === false ? undefined : all} style={{ minWidth: 160 }}
    options={ps.map(p => ({ v: String(p.id), n: p.shortName || p.name }))} />
}
// 搜索框：回车或失焦提交
export function Search({ value, onChange, placeholder = '关键字' }) {
  const [v, setV] = useState(value || '')
  useEffect(() => setV(value || ''), [value])
  return <input className="biz-in" style={{ width: 180 }} placeholder={placeholder + '，回车搜索'} value={v}
    onChange={e => setV(e.target.value)} onKeyDown={e => e.key === 'Enter' && onChange(v.trim())} onBlur={() => v.trim() !== (value || '') && onChange(v.trim())} />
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

// ---------------------------------------------------------------- 浅色图表配置（覆盖 ui.jsx Chart 的深色默认值）
const lightAxis = { axisLine: { lineStyle: { color: '#c9d3df' } }, axisLabel: { color: '#5b6b80' }, splitLine: { lineStyle: { color: '#eef2f6' } }, nameTextStyle: { color: '#5b6b80' } }
export function light(o) {
  const ax = a => a && (Array.isArray(a) ? a : [a]).map(x => ({ ...lightAxis, ...x }))
  return {
    color: ['#1677ff', '#13c2c2', '#52c41a', '#faad14', '#f5222d', '#722ed1', '#fa8c16', '#2f54eb'],
    textStyle: { color: '#4b5b70' },
    tooltip: { trigger: 'axis', backgroundColor: '#fff', borderColor: '#e5eaf0', textStyle: { color: '#1f2d3d' }, extraCssText: 'box-shadow:0 4px 12px rgba(0,0,0,.12)' },
    legend: { textStyle: { color: '#4b5b70' }, top: 0, right: 10, itemWidth: 12, itemHeight: 8 },
    grid: { left: 50, right: 20, top: 34, bottom: 28 },
    ...o,
    xAxis: ax(o.xAxis), yAxis: ax(o.yAxis),
  }
}
