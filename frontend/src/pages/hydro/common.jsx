// 水利（T21）专用前端工具：降雨等级配色、对象状态配色、响应级别、特征水位/当前时刻标线、预警列表
// 通用部件（地图、A 范式舞台、AI 卡、权限、图表构造）从 ../supply/common 引用
// T23 C4：配色对齐 --hud-* 令牌（SUP_C）；标签 / 预警列表改用 components/hud
import React from 'react'
import { HudTag, HudAlertList } from '../../components/hud'
import { SUP_C } from '../supply/common'
import './hydro.css'

export const HYD_RAIN = [['无雨', '#5b7a99'], ['小雨', SUP_C.ok], ['中雨', SUP_C.primary], ['大雨', SUP_C.blue], ['暴雨', SUP_C.ai], ['大暴雨', SUP_C.danger], ['特大暴雨', '#b91c1c']]
export const HYD_RAIN_C = Object.fromEntries(HYD_RAIN)
export const hydRainClass = v => v < 0.1 ? '无雨' : v < 10 ? '小雨' : v < 25 ? '中雨' : v < 50 ? '大雨' : v < 100 ? '暴雨' : v < 250 ? '大暴雨' : '特大暴雨'
export const hydRainColor = v => HYD_RAIN_C[hydRainClass(v || 0)]

// 对象状态 → 颜色 / Tag 色 / 地图图标类
export const HYD_STATE_C = {
  正常: SUP_C.ok, 临近汛限: SUP_C.warn, 接近警戒: SUP_C.warn, 超汛限: SUP_C.orange, 超警戒: SUP_C.orange, 超设计: SUP_C.danger, 超保证: SUP_C.danger,
  运行: SUP_C.ok, 备用: SUP_C.muted, 检修: SUP_C.warn, 故障: SUP_C.danger,
}
const TAG_C = { [SUP_C.ok]: 'green', [SUP_C.warn]: 'amber', [SUP_C.orange]: 'orange', [SUP_C.danger]: 'red', [SUP_C.muted]: 'gray' }
const ICO_C = { [SUP_C.ok]: 'ok', [SUP_C.warn]: 'warn', [SUP_C.orange]: 'warn', [SUP_C.danger]: 'bad', [SUP_C.muted]: 'standby' }
export const hydStateTag = s => <HudTag c={TAG_C[HYD_STATE_C[s]] || 'cyan'}>{s}</HudTag>
export const hydStateCls = s => ICO_C[HYD_STATE_C[s]] || 'ok'

// 应急响应级别：[名称, 颜色, Tag 色]
export const HYD_LV = { 1: ['Ⅰ级', SUP_C.danger, 'red'], 2: ['Ⅱ级', SUP_C.orange, 'orange'], 3: ['Ⅲ级', SUP_C.warn, 'yellow'], 4: ['Ⅳ级', SUP_C.primary, 'blue'] }
export const HYD_SAFE = { 1: ['一类', SUP_C.ok, 'green'], 2: ['二类', SUP_C.warn, 'yellow'], 3: ['三类', SUP_C.danger, 'red'] }

// hydMarks：标线组。list = [[轴 'xAxis'|'yAxis', 值, 文本, 颜色], ...]，值为空的跳过
export const hydMarks = list => ({
  silent: true, symbol: 'none',
  data: list.filter(x => x[1] != null).map(([ax, v, text, color]) => ({ [ax]: v, lineStyle: { color, type: 'dashed' }, label: { color, formatter: text, position: 'insideEndTop', fontSize: 11 } })),
})
export const hydNowMark = ts => ['xAxis', ts, '现在', '#fde68a']
// hydNow：序列中最后一个实况点时刻
export const hydNow = s => { const p = (s || []).filter(x => !x.fc); return p.length ? p[p.length - 1].ts : null }

// 气象预警列表（HudAlertList；字段 level = red|orange|yellow|blue、text）
const AL_N = { red: '红色', orange: '橙色', yellow: '黄色', blue: '预报' }
const AL_LV = { red: 1, orange: 2, yellow: 3, blue: 4 }
export function HydAlarms({ list, empty = '暂无预警', max, deep }) {
  const items = list && list.map((a, i) => ({ id: i, lv: AL_LV[a.level] || 4, tag: <HudTag c={a.level}>{AL_N[a.level] || a.level}</HudTag>, title: a.text }))
  return <HudAlertList items={items} empty={empty} max={max} deep={deep} />
}

export const hydLoading = (q, text = '加载中…') => <div className={q?.error ? 'hud-empty' : 'loading'}>{q?.error || text}</div>
