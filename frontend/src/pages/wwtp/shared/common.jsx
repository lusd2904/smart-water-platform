import React, { useEffect, useState } from 'react'
import { api } from '../../../api'
import { RANGES } from './wapi'

// 当前组织视角下的厂站列表 + 选中厂（记忆在 localStorage，切组织后若不在范围内自动回到第一个）
export function usePlants() {
  const [plants, setPlants] = useState(null)
  const [pid, setPidState] = useState(null)
  useEffect(() => {
    api.plants().then(ps => {
      ps.sort((a, b) => a.id - b.id)
      setPlants(ps)
      const saved = Number(localStorage.getItem('sw_wwtp_plant'))
      setPidState(ps.find(p => p.id === saved) ? saved : ps[0]?.id ?? null)
    }).catch(() => setPlants([]))
  }, [])
  const setPid = id => { localStorage.setItem('sw_wwtp_plant', id); setPidState(Number(id)) }
  const plant = plants?.find(p => p.id === pid) || null
  return { plants, pid, plant, setPid }
}

// 厂站选择：多厂时为切换按钮组，单厂（厂长账号）时只显示厂名
export function PlantPicker({ plants, pid, setPid }) {
  if (!plants) return <span className="muted">加载厂站…</span>
  if (!plants.length) return <span className="muted">当前组织下无污水厂</span>
  if (plants.length === 1) return <div className="ww-plant-one">{plants[0].name}</div>
  return <div className="ww-seg">{plants.map(p =>
    <button key={p.id} className={p.id === pid ? 'on' : ''} onClick={() => setPid(p.id)}>{p.shortName}</button>)}</div>
}

export function RangeTabs({ value, onChange, ranges = RANGES }) {
  return <div className="ww-seg sm">{ranges.map(r =>
    <button key={r.k} className={r.k === value ? 'on' : ''} onClick={() => onChange(r.k)}>{r.t}</button>)}</div>
}

export function NoPlant() {
  return <div className="hud-empty" style={{ height: '100%' }}>当前组织视角下没有污水厂，请在右上角切换组织</div>
}

// 指标查询结果 → { dims, col(key) }
export function toSeries(res) {
  const rows = res?.rows || []
  return { dims: rows.map(r => r.dim), col: k => rows.map(r => r[k] ?? null), rows }
}

// 图例默认样式（覆盖 legend 时保持浅色文字）
export const LEG = { textStyle: { color: '#9cc9f0' }, itemWidth: 12, itemHeight: 8 }
