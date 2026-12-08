// 驾驶舱模块内部通用小组件（T12）
import React from 'react'
import { Icon } from '../portal/icons'

export function Kpi({ ic, k, v, unit, d, cls = '', onClick }) {
  return <div className={'ck-kpi ' + cls + (onClick ? ' click' : '')} onClick={onClick}>
    {ic && <div className="ic"><Icon n={ic} s={42} /></div>}
    <div className="k">{k}</div><div className="v">{v ?? '--'}{unit && <small>{unit}</small>}</div>{d && <div className="d">{d}</div>}
  </div>
}

export function Seg({ value, options, onChange }) {
  return <div className="ck-seg">{options.map(([v, t]) => <button key={v} className={value === v ? 'on' : ''} onClick={() => onChange(v)}>{t}</button>)}</div>
}

// 统一的加载 / 报错 / 空 提示
export function Load({ st, data, empty = '暂无数据', children }) {
  if (st?.error) return <div className="ck-err">加载失败：{st.error}</div>
  if (data == null) return <div className="loading">加载中…</div>
  if (Array.isArray(data) && !data.length) return <div className="empty">{empty}</div>
  return children
}

// AI 结论卡：结论 + 依据 + 置信度 + 建议（只给建议，不直接执行）
export function AiCard({ title = 'AI 研判', conclusion, basis = [], confidence, advice = [], children }) {
  return <div className="ck-ai">
    <div className="ck-ai-h"><span className="lg">AI</span>苏水智脑·水务大模型 · {title}
      {confidence != null && <span className="cf">置信度 <b>{Math.round(confidence * 100)}%</b></span>}</div>
    <div className="ck-ai-c">{conclusion}</div>
    {!!basis.length && <div className="ck-ai-s"><i>依据</i>{basis.map((b, i) => <div key={i}>· {b}</div>)}</div>}
    {!!advice.length && <div className="ck-ai-s"><i>建议</i>{advice.map((b, i) => <div key={i}>· {b}</div>)}</div>}
    {children}
  </div>
}

export const dstr = t => { if (!t) return '--'; const d = new Date(t); if (isNaN(d)) return '--'; const p = n => String(n).padStart(2, '0'); return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}` }
export const mdhm = t => { const d = new Date(t); if (isNaN(d)) return '--'; const p = n => String(n).padStart(2, '0'); return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}` }
