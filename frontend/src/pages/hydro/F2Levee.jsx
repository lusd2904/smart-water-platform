// Y04 堤防警戒与保证。险情只看类型和分布，上报仍去业务系统。
import { useMemo } from 'react'
import { Chart, fmt } from '../../components/ui'
import { HudPanel, HudAlertList, HudTag, HudDeepLink } from '../../components/hud'
import { SUP_C, SUP_LEGEND, supCatAxis, supValAxis, supBar } from '../supply/common'
import { hydStateTag, hydLoading } from './common'

export function f2Dist(m, name) {
  if (m == null || Number.isNaN(+m)) return '--'
  if (+m < 0) return `已超${name} ${fmt(-m, 2)} m`
  return `距${name}还有 ${fmt(m, 2)} m`
}

export function F2Note({ note }) {
  return <div className="f2-note"><HudTag c="yellow">演示口径，非考核</HudTag><span>{note || '演示口径，非考核'}</span></div>
}

function segItems(list, onPick) {
  return list && list.map(s => ({
    id: s.leveeId,
    lv: s.overGuard ? 1 : s.overWarn ? 2 : 4,
    tag: hydStateTag(s.state),
    title: `${s.name} · 警戒 ${fmt(s.warn, 2)} · 保证 ${fmt(s.guard, 2)} · 堤顶 ${fmt(s.crest, 2)} m`,
    time: `${f2Dist(s.marginWarn, '警戒')} · ${f2Dist(s.marginGuard, '保证')}`,
    onClick: onPick ? () => onPick(s.leveeId) : undefined,
  }))
}

export function F2DefenseLeft({ q, onPick }) {
  const d = q?.data
  const items = d ? segItems(d.segments || [], onPick) : null
  return <HudPanel title="堤段警戒与保证" icon="shield" flex={1} ext={<span className="sup-ext">{d ? `${(d.segments || []).length} 段` : ''}</span>}>
    <F2Note note={d?.note} />
    {d?.rule && <div className="f2-rule">{d.rule}</div>}
    {q?.error ? <div className="hud-empty">{q.error}</div>
      : <HudAlertList items={items} empty="当前范围没有堤防台账" onItem={a => onPick?.(a.id)} />}
  </HudPanel>
}

export function F2DefenseRight({ q }) {
  const d = q?.data
  const kinds = d?.kinds || []
  const opt = useMemo(() => d && ({
    grid: { left: 36, right: 8, top: 28, bottom: 24 },
    legend: SUP_LEGEND,
    tooltip: { trigger: 'axis' },
    xAxis: supCatAxis(kinds.map(k => k.kind), { interval: 0 }),
    yAxis: supValAxis('起', { scale: false, minInterval: 1 }),
    series: [
      supBar('全部', kinds.map(k => k.n || 0), SUP_C.orange, { barMaxWidth: 14 }),
      supBar('未销号', kinds.map(k => k.open || 0), SUP_C.danger, { barMaxWidth: 14 }),
    ],
  }), [d])
  const dist = d && (d.byLevee || []).map(x => ({
    id: x.leveeId,
    lv: x.open ? 2 : 4,
    tag: <HudTag c={x.open ? 'orange' : 'gray'}>{x.open ? '未销号' : '已销号'}</HudTag>,
    title: `${x.name} · ${(x.kinds || []).map(k => `${k.kind} ${k.n}`).join(' · ') || '无'}`,
    time: `${x.n} 起`,
  }))
  const overWarn = d ? segItems(d.overWarn || []) : null
  const overGuard = d ? segItems(d.overGuard || []) : null
  return <>
    <HudPanel title="险情类型" icon="chart" flex={1} ext={<span className="sup-ext">渗水、管涌、裂缝、跌窝、滑坡、漫溢</span>}>
      {q?.error ? <div className="hud-empty">{q.error}</div> : opt ? <Chart option={opt} style={{ height: 168 }} /> : hydLoading(q)}
    </HudPanel>
    <HudPanel title="险情分布" icon="list" flex={0.85}>
      {q?.error ? <div className="hud-empty">{q.error}</div>
        : <HudAlertList items={dist} empty="当前范围没有这六类险情" deep={{ to: '/biz/safety/levee', text: '险情上报在业务系统，这里只看态势' }} />}
    </HudPanel>
    <HudPanel title="超警戒 / 超保证" icon="alert" flex={1.05}>
      {q?.error ? <div className="hud-empty">{q.error}</div> : <div className="f2-split">
        <div>
          <h4>超警戒 {d ? (d.overWarn || []).length : '--'} 段</h4>
          <HudAlertList items={overWarn} empty="没有超过警戒的堤段" />
        </div>
        <div>
          <h4>超保证 {d ? (d.overGuard || []).length : '--'} 段</h4>
          <HudAlertList items={overGuard} empty="没有超过保证的堤段" />
        </div>
      </div>}
      {d && <HudDeepLink to="/biz/safety/levee">去业务系统办理险情</HudDeepLink>}
    </HudPanel>
  </>
}
