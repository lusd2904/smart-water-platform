import React from 'react'
import { HudDropdown, HudSeg, Icon } from '../../../components/hud'
import { RANGES } from './wapi'
import './hud.css'

// T23-C2 污水厂板块 HUD 小件：只组合公共 HUD 组件，样式见 ./hud.css（只放布局）

// 厂站选择：多厂为玻璃下拉，单厂只显示厂名
export function HudPlantPicker({ plants, pid, setPid }) {
  if (!plants) return <span className="hud-pill"><Icon n="factory" s={15} />加载厂站…</span>
  if (!plants.length) return <span className="hud-pill">当前组织下无污水厂</span>
  if (plants.length === 1) return <span className="hud-pill hi"><Icon n="factory" s={15} />{plants[0].name}</span>
  return <HudDropdown icon="factory" value={pid} items={plants.map(p => ({ k: p.id, t: p.name }))} onChange={k => setPid(k)} menuWidth={260} />
}

// 时间范围分段（24小时 / 7天 / 30天）
export function HudRange({ value, onChange, ranges = RANGES }) {
  return <HudSeg items={ranges.map(r => ({ k: r.k, t: r.t }))} value={value} onChange={onChange} />
}

// 顶部上下文条：左侧厂站 + 胶囊，右侧筛选 / 周期
export function WwTop({ left, right, style }) {
  return <div className="ww-hudtop" style={style}><div className="l">{left}</div>{right && <div className="r">{right}</div>}</div>
}

// 只读信息胶囊：k 标签 + v 数值
export function WwCap({ k, v, unit, color, title }) {
  return <span className="ww-cap" title={title}>{k && <span className="k">{k}</span>}<b className="num" style={color ? { color } : null}>{v ?? '--'}</b>{unit && <small>{unit}</small>}</span>
}

// 结果提示（顶部居中，5 秒自动消失由调用方控制）
export function WwToast({ t }) {
  if (!t) return null
  return <div className={'ww-hudtoast' + (t.ok ? '' : ' err')}><Icon n={t.ok ? 'check' : 'alert'} s={15} />{t.msg}</div>
}

// 空态 / 加载占位
export const Loading = ({ text = '加载中…', h }) => <div className="hud-empty" style={h ? { height: h } : null}>{text}</div>
export const Empty = ({ text = '暂无数据' }) => <div className="hud-empty">{text}</div>
