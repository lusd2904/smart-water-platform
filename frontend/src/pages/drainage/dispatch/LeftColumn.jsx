// 左栏：约束总览。数值只展示接口归一化结果，缺了显示「暂无」。
import React from 'react'
import { fmt } from '../../../components/ui'
import { HudPanel, HudKv, HudBar } from '../../../components/hud'
import { sid } from './normalize'
import { CaliberLine } from './bits'

const txt = (v, n, unit) => (v == null ? '暂无' : `${fmt(v, n)}${unit || ''}`)

export default function LeftColumn({ ov, plants, pumps, sel, onPick }) {
  const d = ov.data
  if (ov.loading || !d) return <>
    <HudPanel title="约束总览" icon="gauge"><div className="hud-skel" style={{ height: 120 }} /></HudPanel>
    <HudPanel title="厂负荷与剩余能力" icon="factory" flex={1}><div className="hud-skel" style={{ flex: 1 }} /></HudPanel>
  </>
  const top = [...(d.forebays || [])].sort((a, b) => {
    if (a.gap == null && b.gap == null) return 0
    if (a.gap == null) return 1
    if (b.gap == null) return -1
    return a.gap - b.gap
  }).slice(0, 10)
  const modeMax = Math.max(1, ...d.modes.map(m => m.n || 0))
  const pumpAt = id => pumps.find(p => sid(p.id) === sid(id))
  const rv = d.riverLevel || {}
  const riverBits = []
  if (rv.available && rv.value != null) {
    riverBits.push(`${rv.river || '受纳河道'} ${fmt(rv.value, 2)} m`)
    if (rv.limit != null) riverBits.push(`停排 ${fmt(rv.limit, 2)} m`)
    if (rv.margin != null) riverBits.push(`余量 ${fmt(rv.margin, 2)} m`)
    if (rv.backed) riverBits.push('已顶托')
  }
  const riverText = riverBits.length ? `河道水位：${riverBits.join(' · ')}` : `河道水位：${rv.note || '未关联外江测站'}`

  return <>
    <HudPanel title="约束总览" icon="gauge" style={{ flex: 'none' }}>
      <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
        <CaliberLine note={d.note} error={ov.error} />
        <div className="drh-hint" style={rv.backed ? { color: 'var(--hud-danger)' } : null}>{riverText}{rv.caliber ? `（${rv.caliber}）` : ''}</div>
        <HudKv cols={2} items={[
          { k: '调蓄可用容积率', v: d.storageRate == null ? '暂无' : d.storageRate, n: 0, unit: d.storageRate == null ? '' : '%' },
          { k: '未来 6 h 降雨', v: d.rain6h == null ? '暂无' : d.rain6h, n: 1, unit: d.rain6h == null ? '' : 'mm' },
          { k: '溢流风险点', v: d.csoRisk == null ? '暂无' : d.csoRisk, n: 0, unit: d.csoRisk == null ? '' : '个', color: d.csoRisk ? 'var(--hud-danger)' : undefined },
          { k: '过去 1 h 降雨', v: d.rain1h == null ? '暂无' : d.rain1h, n: 1, unit: d.rain1h == null ? '' : 'mm' },
        ]} />
      </div>
    </HudPanel>
    <HudPanel title="厂负荷与剩余能力" icon="factory" ext={<span>{plants.length ? `${plants.length} 座` : '暂无'}</span>} flex={1.15}>
      <div className="drh-scroll">
        {!plants.length ? <div className="hud-empty">暂无厂站负荷</div> : plants.map(p => {
          const remain = p.remain == null ? '剩余暂无' : `余 ${fmt(p.remain, 2)} ${p.remainUnit || ''}${p.remainDerived ? '（折算）' : ''}`
          return <HudBar key={p.id ?? p.short} name={`${p.short || p.name || '厂'} · ${remain}`}
            v={p.load == null ? '暂无' : p.load} limit={100} max={120} n={0} unit={p.load == null ? '' : '%'}
            c={p.load == null ? '' : p.load >= 100 ? 'danger' : p.load >= 90 ? 'warn' : 'ok'}
            onClick={() => onPick({ kind: 'plant', id: p.id, name: p.short || p.name, lng: p.lng, lat: p.lat }, true)} />
        })}
      </div>
    </HudPanel>
    <HudPanel title="前池距警戒" icon="alert" ext={<span>Top 10 · 小=更接近警戒</span>} flex={1}>
      <div className="drh-scroll">
        {!top.length ? <div className="hud-empty">暂无前池液位</div> : top.map((f, i) => {
          const g = pumpAt(f.id)
          const on = sel?.kind === 'pump' && sid(sel.id) === sid(f.id)
          return <div key={f.id ?? i} className="hud-bar-row click" style={on ? { outline: '1px solid var(--hud-border-hi)', borderRadius: 6 } : null}
            onClick={() => onPick({ kind: 'pump', id: f.id, name: f.name, lng: g?.lng ?? f.lng, lat: g?.lat ?? f.lat }, true)}>
            <span className="idx">{i + 1}</span>
            <span className="name" title={f.plantName ? `${f.plantName} · ${f.name}` : f.name}>{f.name || '暂无'}</span>
            <span className="val" style={f.gap != null && f.gap <= 0 ? { color: 'var(--hud-danger)' } : null}>{txt(f.gap, 2, ' m')}</span>
          </div>
        })}
      </div>
    </HudPanel>
    <HudPanel title="泵站运行模式" icon="pump" style={{ flex: 'none' }} ext={<span>五类分布</span>}>
      <div className="hud-bars">
        {d.modes.map(m => <HudBar key={m.k} name={m.name} v={m.n == null ? '暂无' : m.n} max={modeMax} n={0} unit={m.n == null ? '' : '座'} />)}
      </div>
    </HudPanel>
  </>
}
