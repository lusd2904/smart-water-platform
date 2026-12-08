// 水利（T21）专用前端工具：降雨等级配色、对象状态配色、响应级别、特征水位/当前时刻标线、预警列表
// 通用部件（地图、指标格、AI 卡、权限、图表构造）从 ../supply/common 引用
import React from 'react'
import { Tag } from '../../components/ui'
import './hydro.css'

export const HYD_RAIN = [['无雨', '#5b7a99'], ['小雨', '#2ee6a6'], ['中雨', '#2fb4ff'], ['大雨', '#5b8ff9'], ['暴雨', '#b37feb'], ['大暴雨', '#ff4d4f'], ['特大暴雨', '#a8071a']]
export const HYD_RAIN_C = Object.fromEntries(HYD_RAIN)
export const hydRainClass = v => v < 0.1 ? '无雨' : v < 10 ? '小雨' : v < 25 ? '中雨' : v < 50 ? '大雨' : v < 100 ? '暴雨' : v < 250 ? '大暴雨' : '特大暴雨'
export const hydRainColor = v => HYD_RAIN_C[hydRainClass(v || 0)]

// 对象状态 → 颜色 / Tag 色 / 地图图标类
export const HYD_STATE_C = {
  正常: '#2ee6a6', 临近汛限: '#ffc53d', 接近警戒: '#ffc53d', 超汛限: '#ff8a3d', 超警戒: '#ff8a3d', 超设计: '#ff4d4f', 超保证: '#ff4d4f',
  运行: '#2ee6a6', 备用: '#7a9ab8', 检修: '#ffc53d', 故障: '#ff4d4f',
}
const TAG_C = { '#2ee6a6': 'green', '#ffc53d': 'yellow', '#ff8a3d': 'orange', '#ff4d4f': 'red', '#7a9ab8': 'gray' }
const ICO_C = { '#2ee6a6': 'ok', '#ffc53d': 'warn', '#ff8a3d': 'warn', '#ff4d4f': 'bad', '#7a9ab8': 'standby' }
export const hydStateTag = s => <Tag c={TAG_C[HYD_STATE_C[s]] || 'blue'}>{s}</Tag>
export const hydStateCls = s => ICO_C[HYD_STATE_C[s]] || 'ok'

// 应急响应级别：[名称, 颜色, Tag 色]
export const HYD_LV = { 1: ['Ⅰ级', '#ff4d4f', 'red'], 2: ['Ⅱ级', '#ff8a3d', 'orange'], 3: ['Ⅲ级', '#ffc53d', 'yellow'], 4: ['Ⅳ级', '#2fb4ff', 'blue'] }
export const HYD_SAFE = { 1: ['一类', '#2ee6a6', 'green'], 2: ['二类', '#ffc53d', 'yellow'], 3: ['三类', '#ff4d4f', 'red'] }

// hydMarks：标线组。list = [[轴 'xAxis'|'yAxis', 值, 文本, 颜色], ...]，值为空的跳过
export const hydMarks = list => ({
  silent: true, symbol: 'none',
  data: list.filter(x => x[1] != null).map(([ax, v, text, color]) => ({ [ax]: v, lineStyle: { color, type: 'dashed' }, label: { color, formatter: text, position: 'insideEndTop', fontSize: 11 } })),
})
export const hydNowMark = ts => ['xAxis', ts, '现在', '#ffd666']
// hydNow：序列中最后一个实况点时刻
export const hydNow = s => { const p = (s || []).filter(x => !x.fc); return p.length ? p[p.length - 1].ts : null }

const AL_N = { red: '红色', orange: '橙色', yellow: '黄色', blue: '预报' }
export function HydAlarms({ list, empty = '暂无预警' }) {
  if (!list) return <div className="loading">加载中…</div>
  if (!list.length) return <div className="empty">{empty}</div>
  return <div className="sup-als">{list.map((a, i) => <div key={i} className="sup-al" style={{ gridTemplateColumns: 'auto 1fr' }}>
    <Tag c={a.level}>{AL_N[a.level] || a.level}</Tag><div className="m"><b title={a.text}>{a.text}</b></div></div>)}</div>
}

export const hydLoading = (q, text = '加载中…') => <div className={q?.error ? 'empty' : 'loading'}>{q?.error || text}</div>
