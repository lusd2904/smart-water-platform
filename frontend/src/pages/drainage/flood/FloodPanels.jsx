// 防汛排涝辅助面板（F01-F07、X36、X41）
import React, { useMemo } from 'react'
import { fmt } from '../../../components/ui'
import { HudKv, HudTag, HudAlertList, HudChart, Icon } from '../../../components/hud'
import { DEPTH_COLOR, CaliberNote, tsLabel } from '../common'
import { isFreshIot, pointSourceMeta, waterlogLevel as depthLevel } from './waterlog'

const EV_ST = { discovered: ['red', '已发现'], dispatched: ['orange', '已派单'], pumping: ['amber', '抽排中'], drained: ['green', '已排干'] }
const DEP_ST = { 抽排中: 'red', 已到岗: 'green', 赴援中: 'amber', 待命: 'gray' }

// 积水点关联窨井 72h 对比曲线（X36）
export function WaterlogManholePanel({ selPt, mhSeries, depthOf, mode = 'now', observedAt, jointPoint, deployItems, onOpenVideo, onClose }) {
  const opt = useMemo(() => {
    const ser = mhSeries?.series
    if (!ser?.length) return null
    return {
      grid: { left: 36, right: 38, top: 26, bottom: 20 }, tooltip: { trigger: 'axis' },
      legend: { top: 0, left: 'center', itemWidth: 10, itemHeight: 7, textStyle: { fontSize: 10 } },
      xAxis: { type: 'category', data: ser.map(x => tsLabel(x.ts)), axisLabel: { fontSize: 9, interval: 11 } },
      yAxis: [{ type: 'value', name: '积水cm' }, { type: 'value', name: '井液位m', splitLine: { show: false } }],
      series: [
        { name: '积水深度', type: 'line', showSymbol: false, smooth: true, data: ser.map(x => x.depthCm), lineStyle: { color: '#ff8a3d' } },
        { name: '窨井液位', type: 'line', yAxisIndex: 1, showSymbol: false, smooth: true, data: ser.map(x => x.manholeLevel), lineStyle: { color: '#3ff2ff' },
          markLine: mhSeries.manhole?.limitM ? { silent: true, symbol: 'none', lineStyle: { color: '#ff4d4f', type: 'dashed' }, label: { show: false }, data: [{ yAxis: mhSeries.manhole.limitM }] } : undefined },
      ],
    }
  }, [mhSeries])
  if (!selPt) return null
  const d = depthOf[selPt.id] ?? selPt.depthCm ?? 0
  const source = mode === 'now' ? pointSourceMeta(selPt) : { label: mode === 'replay' ? '演示回放' : '演示推演', hud: 'purple' }
  const live = mode === 'now' && isFreshIot(selPt)
  const backwaterSummary = jointPoint
    ? (!jointPoint.linked
        ? (jointPoint.linkNote || '未关联外江测站')
        : jointPoint.backed || jointPoint.startStatus === 'already'
          ? `已顶托（余量 ${jointPoint.marginM == null ? '--' : fmt(jointPoint.marginM, 2)}m）`
          : jointPoint.startStatus === 'forecast' && jointPoint.startAt
            ? `预计 ${tsLabel(jointPoint.startAt)} 顶托（余量 ${jointPoint.marginM == null ? '--' : fmt(jointPoint.marginM, 2)}m）`
            : `未顶托（余量 ${jointPoint.marginM == null ? '--' : fmt(jointPoint.marginM, 2)}m）`)
    : null
  const deploySummary = deployItems?.length
    ? deployItems.map(x => `${x.resourceName}（${x.status}${x.source === 'demo' ? '·演示热备' : ''}）`).join('、')
    : null
  return <div style={{ flex: 'none', marginBottom: 8, paddingBottom: 8, borderBottom: '1px solid var(--hud-border)' }}>
    <div className='drh-pop-h' style={{ marginBottom: 4 }}>
      <span>{selPt.name} <HudTag c={source.hud}>{source.label}{mode === 'now' && selPt.freshnessMinutes != null ? ` · ${selPt.freshnessMinutes} 分钟前` : ''}</HudTag> <HudTag c={selPt.policyStatus === '已完成' ? 'green' : 'amber'}>{selPt.policyStatus || '一点一策'}</HudTag></span>
      <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
        {selPt.camera?.code && <button className='hud-btn ghost sm' onClick={() => onOpenVideo?.({
          title: `${selPt.name} · 积水现场视频`, code: selPt.camera.code, online: selPt.camera.online,
          metrics: `积水深度 ${fmt(d, 1)} cm（${source.label}）· 关联窨井 ${selPt.manhole?.code || '--'} (${fmt(selPt.manhole?.levelM, 2)}m) · 停排水位 ${fmt(selPt.stopDrainLevelM, 2)}m`,
        })}><Icon n='video' s={12} />视频</button>}
        <span className='drh-x' onClick={onClose} title='关闭'><Icon n='x' s={14} /></span>
      </span>
    </div>
    <HudKv cols={4} items={[
      { k: '积水深度', v: d, unit: 'cm', n: 1, color: live ? DEPTH_COLOR[depthLevel(d)] : undefined },
      { k: '持续时长', v: selPt.durationMin, unit: 'min', n: 0 },
      { k: '关联窨井', v: selPt.manhole?.levelM, unit: `m/${fmt(selPt.manhole?.limitM, 1)}`, n: 2, color: live && selPt.manhole?.over ? 'var(--hud-danger)' : undefined },
      { k: '外江停排水位', v: selPt.stopDrainLevelM, unit: 'm', n: 2 },
    ]} />
    <div className='drh-hint num'>观测时刻：{mode === 'now' ? selPt.observedAt ? new Date(selPt.observedAt).toLocaleString('zh-CN') : '无观测记录' : observedAt ? tsLabel(observedAt) : '情景模拟'}{!live ? ' · 不计实时预警' : ''}</div>
    {(backwaterSummary || deploySummary) && <div className='drh-hint num' style={{ marginTop: 3 }}>
      {backwaterSummary ? `外河顶托：${backwaterSummary}` : ''}
      {backwaterSummary && deploySummary ? ' · ' : ''}
      {deploySummary ? `责任抢险：${deploySummary}` : ''}
    </div>}
    {selPt.onePointPolicy && <div className='drh-hint' style={{ marginTop: 4 }}>一点一策：{selPt.onePointPolicy}（受纳：{selPt.river || '--'}）</div>}
    {mhSeries?.note && <CaliberNote text={mhSeries.note} style={{ marginTop: 4 }} />}
    {opt && <HudChart option={opt} height={115} />}
  </div>
}

// F06 布防签到面板
export function FloodDeployPanel({ deploy, onFocusPoint }) {
  if (!deploy) return <div className='hud-skel' style={{ height: 100 }} />
  const demo = deploy.source === 'demo'
  return <>
    <div className='drh-hint' style={{ marginBottom: 5 }}><HudTag c={demo ? 'purple' : 'green'}>{demo ? '演示来源 · source=demo' : '现场数据 · 签到记录'}</HudTag></div>
    {demo ? <HudKv cols={4} items={[
      { k: '常态编组', v: deploy.total, unit: '组', n: 0, color: '#c4b5fd' },
      { k: '签到记录', v: '未采集' },
      { k: '抽排记录', v: '未采集' },
      { k: '布防状态', v: '常态热备', color: '#c4b5fd' },
    ]} /> : <HudKv cols={4} items={[
      { k: '应到点位', v: deploy.total, unit: '组', n: 0 },
      { k: '已签到', v: deploy.checkedIn, unit: '组', n: 0, color: 'var(--hud-ok)' },
      { k: '抽排中', v: deploy.pumping, unit: '组', n: 0, color: 'var(--hud-danger)' },
      { k: '到岗率', v: deploy.checkRatePct, unit: '%', n: 1, color: 'var(--hud-primary)' },
    ]} />}
    {demo && <div className='drh-hint'>演示编组规模仅作热备参考，不代表现场签到或实际抽排。</div>}
    <div className='drh-scroll' style={{ marginTop: 6 }}>
      <HudAlertList items={(deploy.items || []).map(x => ({
        id: x.id, x, lv: x.source === 'demo' ? 4 : x.status === '抽排中' ? 1 : x.status === '待命' ? 3 : 4,
        tag: <HudTag c={x.source === 'demo' ? 'purple' : DEP_ST[x.status] || 'gray'}>{x.source === 'demo' ? `演示 · ${x.status}` : x.status}</HudTag>,
        title: `${x.resourceName} → ${x.targetPointName}（到岗 ${fmt(x.checkedInQty, 0)}/${fmt(x.assignedQty, 0)}）`,
      }))} onItem={a => onFocusPoint?.(a.x.lng, a.x.lat)} empty='暂无布防记录' />
    </div>
  </>
}

// F07 积水事件闭环时间轴
export function FloodEventsPanel({ events, onFocusPoint, pts }) {
  if (!events) return <div className='hud-skel' style={{ height: 120 }} />
  return <>
    <div className='drh-hint' style={{ marginBottom: 5 }}><HudTag c='purple'>演示来源 · source=demo</HudTag></div>
    <HudKv cols={3} items={[
      { k: '累计事件', v: events.total, unit: '起', n: 0 },
      { k: '未关闭', v: events.openCount, unit: '起', n: 0 },
      { k: '平均排干', v: events.avgDurationMin, unit: 'min', n: 0 },
    ]} />
    <div className='drh-scroll' style={{ marginTop: 6 }}>
      <HudAlertList items={(events.items || []).map(ev => {
        const [c, t] = EV_ST[ev.status] || ['gray', ev.status]
        return {
          id: ev.id, ev, lv: ev.source === 'demo' ? 4 : ev.status !== 'drained' ? 1 : 4,
          tag: <HudTag c={ev.source === 'demo' ? 'purple' : c}>{ev.source === 'demo' ? `演示 · ${t}` : t}</HudTag>,
          title: `${ev.code} · ${ev.pointName} · 峰值 ${fmt(ev.maxDepthCm, 1)}cm · ${ev.teamName}（${ev.durationMin}min）`,
        }
      })} onItem={a => {
        const p = (pts || []).find(x => x.id === a.ev.waterlogPointId)
        if (p) onFocusPoint?.(p.lng, p.lat, p)
      }} empty='暂无积水处置事件' />
    </div>
  </>
}
