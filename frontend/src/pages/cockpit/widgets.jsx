// 驾驶舱模块内部工具（T23-C1：KPI / 分段 / AI 卡已统一到 components/hud，这里只留加载态与日期格式）
import React from 'react'

// 统一的加载 / 报错 / 空 提示（HUD 骨架与空态）
export function Load({ st, data, empty = '暂无数据', children }) {
  if (st?.error) return <div className="hud-empty" style={{ color: 'var(--hud-danger)' }}>加载失败：{st.error}</div>
  if (data == null) return <div className="hud-skel" style={{ flex: 1, minHeight: 60 }} />
  if (Array.isArray(data) && !data.length) return <div className="hud-empty">{empty}</div>
  return children
}

// 顶部上下文条（E 范式）：标题 + 周期/筛选 + 口径说明
export function CtxBar({ icon, title, children, note }) {
  return <div className="ck-ctx">
    <span className="lb">{icon}{title}</span>{children}<span className="sp" />{note && <span title={typeof note === 'string' ? note : undefined} style={{ overflow: 'hidden', textOverflow: 'ellipsis', maxWidth: 900 }}>{note}</span>}
  </div>
}

export const dstr = t => { if (!t) return '--'; const d = new Date(t); if (isNaN(d)) return '--'; const p = n => String(n).padStart(2, '0'); return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}` }
export const mdhm = t => { const d = new Date(t); if (isNaN(d)) return '--'; const p = n => String(n).padStart(2, '0'); return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}` }
