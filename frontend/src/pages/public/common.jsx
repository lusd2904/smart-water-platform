// 公众服务大屏公共组件与字典（T19，样式前缀 pub-）
import React, { useEffect, useRef, useState } from 'react'
import L from 'leaflet'
import { Tag } from '../../components/ui'
import { TILE_URL } from '../../api'

// 校验规则与后端保持一致（ext_public.go）
export const PHONE_RE = /^1[3-9]\d{9}$/
export const NAME_RE = /^[\p{Script=Han}A-Za-z·]{1,20}$/u
export const len = s => [...(s || '')].length

// 时间格式：Go 零值时间（0001-01-01）与空值显示为 --
const p2 = n => String(n).padStart(2, '0')
export function tsFmt(t, mode = 'md') {
  if (!t) return '--'
  const d = new Date(t)
  if (isNaN(d) || d.getFullYear() < 1971) return '--'
  const md = `${p2(d.getMonth() + 1)}-${p2(d.getDate())}`, hm = `${p2(d.getHours())}:${p2(d.getMinutes())}`
  if (mode === 'hm') return hm
  if (mode === 'date') return `${d.getFullYear()}-${md}`
  if (mode === 'full') return `${d.getFullYear()}-${md} ${hm}`
  return `${md} ${hm}`
}

export const APPEAL_ST = { accepted: ['yellow', '已受理'], dispatched: ['blue', '处置中'], handled: ['orange', '已处置'], visited: ['green', '已办结'] }
export const BOOK_ST = { pending: ['yellow', '待审核'], approved: ['green', '预约成功'], rejected: ['red', '未通过'] }
export const SESS_ST = { open: ['green', '报名中'], closed: ['gray', '已截止报名'], cancelled: ['red', '已取消'] }
export const REC_ST = { published: ['green', '生效中'], superseded: ['gray', '已更新'], revoked: ['red', '已撤回'] }
export const SCI_ST = { draft: ['gray', '草稿'], published: ['green', '已发布'] }
export const PRIORITY = [[1, '高（紧急）'], [2, '中'], [3, '低']]

export function STag({ map, s }) { return <Tag c={map[s]?.[0] || 'gray'}>{map[s]?.[1] || s || '--'}</Tag> }

export function Kpi({ k, v, unit, c, sub }) {
  return <div className="pub-kpi"><div className="k">{k}</div>
    <div className="v num" style={c ? { color: c } : null}>{v ?? '--'}{unit && <small>{unit}</small>}</div>
    {sub && <div className="s">{sub}</div>}</div>
}

export function Seg({ value, options, onChange }) {
  return <div className="pub-seg">{options.map(([v, t]) => <button key={v} className={value === v ? 'on' : ''} onClick={() => onChange(v)}>{t}</button>)}</div>
}

export function Field({ label, children, title }) {
  return <div className="pub-field"><span>{label}</span><b title={title}>{children}</b></div>
}

export function FormRow({ label, req, full, hint, children }) {
  return <div className={'pub-fr' + (full ? ' full' : '')}><label>{label}{req && <i>*</i>}</label>{children}{hint && <div className="h">{hint}</div>}</div>
}

// 轻提示
export function useToast() {
  const [msg, setMsg] = useState(null)
  useEffect(() => { if (!msg) return; const t = setTimeout(() => setMsg(null), 4000); return () => clearTimeout(t) }, [msg])
  const node = msg && <div className={'pub-toast' + (msg.err ? ' err' : '')}>{msg.text}</div>
  return [node, (text, err) => setMsg({ text, err, at: Date.now() })]
}

// 居中弹窗（相对页面区定位，不超出 1872×920）
export function Modal({ title, onClose, children, footer, width = 620 }) {
  return <><div className="mask" onClick={onClose} />
    <div className="pub-modal" style={{ width }}>
      <div className="panel-h">{title}<div className="ext"><button className="btn ghost sm" onClick={onClose}>关闭</button></div></div>
      <div className="pub-modal-b">{children}</div>
      {footer && <div className="pub-modal-f">{footer}</div>}
    </div></>
}

// 输入/确认弹窗：ask({ title, label, text, input=true, min, max, placeholder, okText, danger, onOk: v => Promise })
export function usePrompt() {
  const [p, setP] = useState(null)
  const [v, setV] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  const close = () => { if (!busy) setP(null) }
  const ok = () => {
    const s = v.trim()
    if (p.input !== false) {
      if (p.min && len(s) < p.min) return setErr(`请至少输入 ${p.min} 个字`)
      if (p.max && len(s) > p.max) return setErr(`不超过 ${p.max} 个字`)
    }
    setBusy(true); setErr('')
    Promise.resolve(p.onOk(s)).then(() => setP(null)).catch(e => setErr(e.message || '操作失败')).finally(() => setBusy(false))
  }
  const node = p && <Modal title={p.title} onClose={close} width={520} footer={<>
    {err && <span className="pub-err">{err}</span>}
    <button className="btn ghost" disabled={busy} onClick={close}>取消</button>
    <button className={'btn' + (p.danger ? ' danger' : '')} disabled={busy} onClick={ok}>{busy ? '提交中…' : p.okText || '确定'}</button></>}>
    {p.text && <div className="pub-text" style={{ marginBottom: p.input === false ? 0 : 10 }}>{p.text}</div>}
    {p.input !== false && <FormRow label={p.label} req={p.min > 0} hint={p.max ? `${len(v.trim())} / ${p.max} 字` : null}>
      <textarea className="ipt" style={{ height: 70 }} value={v} placeholder={p.placeholder} maxLength={p.max ? p.max + 20 : undefined} onChange={e => setV(e.target.value)} autoFocus /></FormRow>}
  </Modal>
  return [node, opts => { setV(opts.value || ''); setErr(''); setBusy(false); setP(opts) }]
}

// 横向条形列表
export function Bars({ rows, empty = '暂无数据' }) {
  if (!rows) return <div className="loading">加载中…</div>
  if (!rows.length) return <div className="empty">{empty}</div>
  const max = Math.max(1, ...rows.map(r => r.n))
  return <div className="pub-bars">{rows.map((r, i) => <div key={r.name + i} className="r" title={r.title}>
    <span className="n">{r.name}</span>
    <div className="b"><i style={{ width: (r.n / max * 100) + '%', background: r.color }} /></div>
    <span className="v">{r.label ?? r.n}</span></div>)}</div>
}

// 前端分页（后端一次返回全部时使用）
export const slicePage = (list, page, size) => (list || []).slice((page - 1) * size, page * size)

// 诉求分类配色（顺序与后端 pubCategories 一致）
export const CAT_C = ['#ff4d4f', '#ff8a3d', '#ffc53d', '#2fb4ff', '#b37feb', '#3ff2ff', '#2ee6a6', '#8aa4c0']

// 地图：Leaflet + 后端瓦片代理 + 暗色滤镜（ScreenFit 缩放下尺寸变化时刷新）
const SUZHOU = [31.3, 120.62]
export function usePubMap({ zoom = 11, center = SUZHOU } = {}) {
  const ref = useRef()
  const [map, setMap] = useState(null)
  useEffect(() => {
    const m = L.map(ref.current, { preferCanvas: true, zoomControl: false, attributionControl: false, center, zoom, minZoom: 8, maxZoom: 17, zoomSnap: 0.5 })
    L.control.zoom({ position: 'bottomright' }).addTo(m)
    L.tileLayer(TILE_URL(), { maxZoom: 18 }).addTo(m)
    setMap(m)
    const ro = new ResizeObserver(() => m.invalidateSize()); ro.observe(ref.current)
    return () => { ro.disconnect(); m.remove() }
    // eslint-disable-next-line
  }, [])
  return [ref, map]
}

export function PubMap({ mref, children }) {
  return <div className="pub-map"><div ref={mref} className="pub-map-in map-dark" />{children}</div>
}

// 星级（ro=只读）
export function Stars({ v, onChange, ro }) {
  return <span className={'pub-stars' + (ro ? ' ro' : '')}>{[1, 2, 3, 4, 5].map(i =>
    <button key={i} type="button" className={i <= v ? 'on' : ''} onClick={ro ? undefined : () => onChange(i)}>★</button>)}</span>
}

// 时长（小时）→ “x.x 小时 / x.x 天”
export const hoursFmt = h => h == null ? '--' : h >= 48 ? `${(h / 24).toFixed(1)} 天` : `${Number(h).toFixed(1)} 小时`
