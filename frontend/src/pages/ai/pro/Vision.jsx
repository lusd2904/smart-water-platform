import React from 'react'
import { HudDeepLink, HudTag } from '../../../components/hud'
import { aiApi } from '../api'
import { VISION_SCENES, visionAlarmParams, visionScene } from './domain'
import './pro.css'

// 服务端只支持算法 / 状态；先收齐该筛选内的分页，再按专业场景筛选、分页。
export async function loadVisionEvents(params, isCurrent) {
  const first = await aiApi.visionEvents({ ...params, page: 1, size: 100 })
  const list = [...(first.list || [])]
  for (let page = 2; isCurrent() && page <= Math.ceil(first.total / 100); page++) {
    const next = await aiApi.visionEvents({ ...params, page, size: 100 })
    list.push(...(next.list || []))
  }
  return Array.from(new Map(list.map(e => [e.id, e])).values())
}

export function VisionSceneFilter({ value, onChange, events }) {
  const counts = Object.fromEntries([...VISION_SCENES.map(s => s.key), 'other'].map(key => [key, (events || []).filter(e => visionScene(e) === key).length]))
  return <section className="ai-pro-context" aria-label="水务四大专业视觉场景">
    <div className="ai-pro-heading"><strong>水务四大专业视觉场景</strong><HudTag c="cyan">专业分组筛选</HudTag>
      <span className="ai-pro-note">计数基于当前算法与复核状态；未接入场景显示零事件</span></div>
    <div className="ai-pro-scenes" role="group" aria-label="选择视觉场景">
      <button type="button" aria-pressed={!value} className={!value ? 'is-selected' : ''} onClick={() => onChange('')}>全部场景<b>{events == null ? '…' : events.length}</b></button>
      {VISION_SCENES.map(scene => <button type="button" key={scene.key} aria-pressed={value === scene.key} className={value === scene.key ? 'is-selected' : ''} onClick={() => onChange(scene.key)}>
        <strong>{scene.name}</strong><span>{scene.note}</span><b>{events == null ? '…' : counts[scene.key]}</b>
      </button>)}
      <button type="button" aria-pressed={value === 'other'} className={value === 'other' ? 'is-selected' : ''} onClick={() => onChange('other')}>其他工艺 / 管网事件<b>{events == null ? '…' : counts.other}</b></button>
    </div>
    <p className="ai-pro-note">厂区浮泥、井盖缺失和排口溢流保留在其他场景；未知算法不强制归入专业组。识别结果须人工复核后进入业务闭环。</p>
  </section>
}

export function VisionEventLinks({ event, compact }) {
  const scene = VISION_SCENES.find(s => s.key === visionScene(event))
  const params = visionAlarmParams(event)
  return <div className={'ai-pro-event-links' + (compact ? ' compact' : '')}>
    {scene && scene.route !== '/biz/work/alarms' && <HudDeepLink inline to={scene.route} params={{ cameraId: event.cameraId, visionEventId: event.id, plantId: event.plantId }}>
      {scene.key === 'river' ? '河湖态势核查' : scene.key === 'flood' ? '内涝态势核查' : '厂区安全核查'}
    </HudDeepLink>}
    <HudDeepLink inline to="/biz/work/alarms" params={params}>{event.alarmId > 0 ? '预警复核签发' : '识别事件复核'}</HudDeepLink>
  </div>
}
