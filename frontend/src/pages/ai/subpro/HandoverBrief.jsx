import React, { useMemo } from 'react'
import { HudTag } from '../../../components/hud'
import { defaultRecord, handoverText } from './dutyState'

export default function HandoverBrief({ play, operator, organization }) {
  const brief = useMemo(() => {
    const generatedAt = new Intl.DateTimeFormat('zh-CN', { dateStyle: 'medium', timeStyle: 'short' }).format(new Date())
    return handoverText({
      play,
      record: defaultRecord(),
      fields: { shift: '当前班次 → 下一班次', from: operator || '当前值班员', to: '接班责任人（现场确认）', actions: '待现场值班人员核实补充', followUp: '按剧本复核节点跟进' },
      organization,
      generatedAt,
    })
  }, [play, operator, organization])

  return <section className="subp-card subp-handover">
    <header className="subp-head"><div><span className="subp-kicker">SHIFT HANDOVER · READONLY BRIEF</span><h2>跨班次值班交接态势</h2></div><HudTag c="amber">只读态势参考</HudTag></header>
    <p className="subp-description">只读呈现当前「{play.name}」的交接班态势要点、核查顺序与人工复核边界，供值班沟通参照。</p>
    <div className="subp-field-grid">
      <div className="subp-field"><span>组织视角</span><div style={{ padding: '8px 9px', borderRadius: 6, background: 'rgba(3,13,27,.6)', border: '1px solid rgba(130,170,205,.18)', color: 'var(--hud-t1)' }}>{organization || '--'}</div></div>
      <div className="subp-field"><span>当前值班员</span><div style={{ padding: '8px 9px', borderRadius: 6, background: 'rgba(3,13,27,.6)', border: '1px solid rgba(130,170,205,.18)', color: 'var(--hud-t1)' }}>{operator || '--'}</div></div>
    </div>
    <div className="subp-signal">
      <span>交接关注链路 · {play.board}</span>
      <b>{play.domain}</b>
      <span>核心核验依据：{play.evidence}</span>
    </div>
    <div className="subp-field">
      <span>标准排查清单（共 {play.steps.length} 项）</span>
      <div style={{ display: 'grid', gap: 6 }}>
        {play.steps.map((s, i) => (
          <div key={s[0]} style={{ padding: '7px 10px', borderRadius: 6, background: 'rgba(5,20,37,.45)', border: '1px solid rgba(130,170,205,.16)', lineHeight: 1.55 }}>
            <b style={{ color: 'var(--hud-t1)' }}>{i + 1}. {s[0]}</b>：<span style={{ color: 'var(--hud-t2)' }}>{s[1]}</span>
          </div>
        ))}
      </div>
    </div>
    <div className="subp-stop"><b>只读边界说明</b><span>{play.boundary} 本视图不直接写入交接单，不触发导出或后台办件操作。</span></div>
    <div className="subp-field">
      <span>交接态势摘要模板（只读预览）</span>
      <pre className="subp-brief" style={{ margin: 0, padding: '10px 12px', borderRadius: 6, background: 'rgba(3,13,27,.8)', border: '1px solid rgba(130,170,205,.2)', whiteSpace: 'pre-wrap', wordBreak: 'break-word' }}>{brief}</pre>
    </div>
  </section>
}
