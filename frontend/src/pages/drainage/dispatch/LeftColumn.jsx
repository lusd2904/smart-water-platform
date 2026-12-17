// 左栏：约束总览。数值只展示接口归一化结果，缺了显示「暂无」。
import React, { useMemo, useState } from 'react'
import { fmt } from '../../../components/ui'
import { HudPanel, HudKv, HudBar, HudSeg, CaliberPopover } from '../../../components/hud'
import { sid } from './normalize'

const txt = (v, n, unit) => (v == null ? '暂无' : `${fmt(v, n)}${unit || ''}`)
const qualityText = q => ({ measured: '实测', estimated: '推算', demo: '演示数据', missing: '缺测', stale: '过期', partial: '部分覆盖', ledger: '设计台账', mixed: '混合口径' }[q] || q || '')
const statusText = s => ({ exceeded: '超限', normal: '未超限', missing: '缺测', stale: '过期' }[s] || qualityText(s))
const modeText = m => ({ economic: '经济恒液位', full: '暴雨全负荷', joint: '联调', preset: '断网预置', local: '本地' }[m] || m || '暂无')
const curveText = s => ({ measured: '测量曲线', design: '设计曲线', formula: '公式推算', mixed: '混合来源曲线' }[s] || '曲线缺测')
const modeSourceText = s => ({ monitor_readings: '设备上报', monitor_points_snapshot: '点位快照推算', 'rule:status+level+rain': '规则推算' }[s] || s || '来源缺测')

export default function LeftColumn({ ov, plants, pumps, sel, onPick }) {
  const [siteFilter, setSiteFilter] = useState('all')
  const d = ov.data
  const siteView = useMemo(() => {
    const sortedForebays = [...(d?.forebays || [])].sort((a, b) => {
      if (a.gap == null && b.gap == null) return 0
      if (a.gap == null) return 1
      if (b.gap == null) return -1
      return a.gap - b.gap
    })
    const checkByPlant = new Map((d?.constraintCheck || []).map(c => [sid(c.plantId), c]))
    const suggestPlantIds = new Set()
    const suggestPumpIds = new Set()
    ;(d?.suggestions || []).forEach(s => {
      if (s.plantId != null) suggestPlantIds.add(sid(s.plantId))
      ;(s.targets || []).forEach(t => {
        if (t.type === 'plant' || t.type === 'wwtp' || t.type === 'factory') suggestPlantIds.add(sid(t.id))
        if (t.type === 'pump' || t.type === 'sewage' || t.type === 'rain' || t.type === 'integrated') suggestPumpIds.add(sid(t.id))
      })
    })
    const isPlantWarn = p => {
      if (p.load != null && p.load >= 90) return true
      const ck = checkByPlant.get(sid(p.id))
      if (ck?.items?.some(it => it.status === 'exceeded' || it.exceeded === true)) return true
      return suggestPlantIds.has(sid(p.id))
    }
    const isPlantHigh = p => (p.load != null && p.load >= 85) || isPlantWarn(p)
    const isForebayWarn = f => (f.gap != null && f.gap <= 0.3) || suggestPumpIds.has(sid(f.id))
    const isForebayHigh = f => (f.gap != null && f.gap <= 0.8) || isForebayWarn(f)

    const highPlants = plants.filter(isPlantHigh)
    const warnPlants = plants.filter(isPlantWarn)
    const highForebays = sortedForebays.filter(isForebayHigh)
    const warnForebays = sortedForebays.filter(isForebayWarn)

    const filteredPlants = siteFilter === 'warn' ? warnPlants : siteFilter === 'high' ? highPlants : plants
    const filteredTop = (siteFilter === 'warn' ? warnForebays : siteFilter === 'high' ? highForebays : sortedForebays).slice(0, 10)
    return {
      sortedForebays,
      filteredPlants,
      filteredTop,
      allCount: plants.length + sortedForebays.length,
      highCount: highPlants.length + highForebays.length,
      warnCount: warnPlants.length + warnForebays.length,
    }
  }, [d, plants, siteFilter])

  if (ov.loading || !d) return <>
    <HudPanel title="约束总览" icon="gauge" flex={1.35}><div className="hud-skel" style={{ height: 120 }} /></HudPanel>
    <HudPanel title="厂负荷与剩余能力" icon="factory" flex={1}><div className="hud-skel" style={{ flex: 1 }} /></HudPanel>
  </>
  const { sortedForebays, filteredPlants, filteredTop, allCount, highCount, warnCount } = siteView
  const modeMax = Math.max(1, ...d.modes.map(m => m.n || 0))
  const pumpAt = id => pumps.find(p => sid(p.id) === sid(id))
  const rv = d.riverLevel || {}
  const qualityTag = (q, status) => {
    const quality = qualityText(q)
    return quality && q !== 'measured' && quality !== statusText(status) ? ` · ${quality}` : ''
  }
  const itemStatusText = item => {
    if (item.value == null) return '缺测'
    const status = statusText(item.status)
    return status === qualityText(item.quality) ? status : `${status}${qualityTag(item.quality)}`
  }
  const coverage = d.storageInfo?.levelCoverage
  const riverBits = []
  if (rv.available && rv.value != null) {
    riverBits.push(`${rv.river || '受纳河道'} ${fmt(rv.value, 2)} m`)
    if (rv.limit != null) riverBits.push(`停排 ${fmt(rv.limit, 2)} m`)
    if (rv.margin != null) riverBits.push(`余量 ${fmt(rv.margin, 2)} m`)
    if (rv.backed) riverBits.push('已顶托')
  }
  const riverText = riverBits.length ? `河道水位：${riverBits.join(' · ')}` : `河道水位：${rv.note || '未关联外江测站'}`

  const hasOverviewMeta = Boolean(d.note || d.riverCoverage || coverage || d.storages?.length)
  return <>
    <HudPanel title="约束总览" icon="gauge" flex={1.35} ext={hasOverviewMeta ? <CaliberPopover label="测点口径" title="约束口径与测点覆盖明细" width={380} align="left">
      {d.note && <div className="drh-caliber-pop-block"><b>调度总览口径</b><p>{d.note}</p></div>}
      {d.riverCoverage && <div className="drh-caliber-pop-block"><b>河道测站覆盖</b><p className="num">已关联 {d.riverCoverage.linked}/{d.riverCoverage.total}（{fmt(d.riverCoverage.percent, 0)}%） · {qualityText(d.riverCoverage.quality)}</p></div>}
      {coverage && <div className="drh-caliber-pop-block"><b>调蓄水位覆盖</b><p className="num">已关联 {coverage.linked}/{coverage.total}（{fmt(coverage.percent, 0)}%）；实测 {coverage.measured} · 推算 {coverage.estimated} · 过期 {coverage.stale} · 缺测 {coverage.missing}</p></div>}
      {!!d.storages?.length && <div className="drh-caliber-pop-block"><b>调蓄池曲线与液位</b><div className="drh-caliber-list">{d.storages.map(s => <div key={s.id}>{s.name}：{curveText(s.curveSource)} · 水位{s.levelLinked ? '已关联' : '未关联'}（{qualityText(s.levelQuality)}）{qualityTag(s.quality)}</div>)}</div></div>}
    </CaliberPopover> : null}>
      <div style={{ display: 'flex', flexDirection: 'column', gap: 8, fontVariantNumeric: 'tabular-nums' }}>
        {ov.error && <div className="drh-note">{ov.error}</div>}
        <div className="drh-hint num" style={rv.backed ? { color: 'var(--hud-danger)' } : null}>{riverText}{rv.caliber ? `（${rv.caliber}）` : ''}</div>
        <HudKv cols={2} items={[
          { k: '调蓄可用容积率', v: d.storageRate == null ? '暂无' : d.storageRate, n: 0, unit: d.storageRate == null ? '' : '%' },
          { k: '未来 6 h 降雨', v: d.rain6h == null ? '暂无' : d.rain6h, n: 1, unit: d.rain6h == null ? '' : 'mm' },
          { k: '溢流风险点', v: d.csoRisk == null ? '暂无' : d.csoRisk, n: 0, unit: d.csoRisk == null ? '' : '个', color: d.csoRisk ? 'var(--hud-danger)' : undefined },
          { k: '过去 1 h 降雨', v: d.rain1h == null ? '暂无' : d.rain1h, n: 1, unit: d.rain1h == null ? '' : 'mm' },
        ]} />
        {!!d.constraintCheck?.length && <div className="drh-scroll" style={{ maxHeight: 108, display: 'flex', flexDirection: 'column', gap: 4 }}>
          {d.constraintCheck.map(check => <div key={check.plantId} className="drh-hint num">
            <b>{check.plantName}</b>{check.qualified ? ' · 四项同时满足' : ' · 未同时满足'}：{check.items.map(item => `${item.name} ${item.value == null ? '缺测' : `${fmt(item.value, 1)}${item.unit || ''}`} (${itemStatusText(item)})`).join('；')}
          </div>)}
        </div>}
      </div>
    </HudPanel>
    <HudPanel title="厂负荷与剩余能力" icon="factory" ext={<span className="num" style={{ fontVariantNumeric: 'tabular-nums' }}>{plants.length ? (siteFilter === 'all' ? `${plants.length} 座` : `${filteredPlants.length}/${plants.length} 座`) : '暂无'}</span>} flex={1.15}>
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6, marginBottom: 6, flex: 'none', flexWrap: 'wrap' }}>
        <HudSeg
          items={[
            { k: 'all', t: <span className="num" style={{ fontVariantNumeric: 'tabular-nums' }}>全部 {allCount}</span> },
            { k: 'high', t: <span className="num" style={{ fontVariantNumeric: 'tabular-nums' }}>高负荷 {highCount}</span> },
            { k: 'warn', t: <span className="num" style={{ fontVariantNumeric: 'tabular-nums' }}>预警站点 {warnCount}</span> },
          ]}
          value={siteFilter}
          onChange={setSiteFilter}
        />
        {siteFilter !== 'all' && (
          <button type="button" className="hud-btn ghost sm" style={{ height: 22, padding: '0 7px', fontSize: 11 }} onClick={() => setSiteFilter('all')}>
            重置
          </button>
        )}
      </div>
      <div className="drh-scroll" style={{ fontVariantNumeric: 'tabular-nums' }}>
        {!filteredPlants.length ? <div className="hud-empty">{plants.length ? `当前筛选下暂无${siteFilter === 'warn' ? '预警' : '高负荷'}厂站` : '暂无厂站负荷'}</div> : filteredPlants.map(p => {
          const remain = p.remain == null ? '剩余暂无' : `余 ${fmt(p.remain, 2)} ${p.remainUnit || ''}${p.remainDerived ? '（折算）' : ''}`
          return <HudBar key={p.id ?? p.short} name={`${p.short || p.name || '厂'} · ${remain}${qualityTag(p.quality)}`}
            v={p.load == null ? '暂无' : p.load} limit={100} max={120} n={0} unit={p.load == null ? '' : '%'}
            c={p.load == null ? '' : p.load >= 100 ? 'danger' : p.load >= 90 ? 'warn' : 'ok'}
            onClick={() => onPick({ kind: 'plant', id: p.id, name: p.short || p.name, lng: p.lng, lat: p.lat }, true)} />
        })}
      </div>
    </HudPanel>
    <HudPanel title="前池距警戒" icon="alert" ext={<span className="num" style={{ fontVariantNumeric: 'tabular-nums' }}>{siteFilter === 'all' ? 'Top 10 · 小=更接近警戒' : `${filteredTop.length}/${sortedForebays.length} 站`}</span>} flex={1}>
      <div className="drh-scroll" style={{ fontVariantNumeric: 'tabular-nums' }}>
        {!filteredTop.length ? <div className="hud-empty">{sortedForebays.length ? `当前筛选下暂无${siteFilter === 'warn' ? '预警' : '高负荷'}前池站点` : '暂无前池液位'}</div> : filteredTop.map((f, i) => {
          const g = pumpAt(f.id)
          const on = sel?.kind === 'pump' && sid(sel.id) === sid(f.id)
          return <div key={f.id ?? i} className="hud-bar-row click" style={on ? { outline: '1px solid var(--hud-border-hi)', borderRadius: 6 } : null}
            onClick={() => onPick({ kind: 'pump', id: f.id, name: f.name, lng: g?.lng ?? f.lng, lat: g?.lat ?? f.lat }, true)}>
            <span className="idx">{i + 1}</span>
            <span className="name" title={f.plantName ? `${f.plantName} · ${f.name}` : f.name}>{f.name || '暂无'}</span>
            <span className="val num" title={`${qualityText(f.quality)} · ${f.source || ''}`} style={{ fontVariantNumeric: 'tabular-nums', ...(f.gap != null && f.gap <= 0 ? { color: 'var(--hud-danger)' } : null) }}>{txt(f.gap, 2, ' m')}{qualityTag(f.quality)}</span>
          </div>
        })}
      </div>
    </HudPanel>
    <HudPanel title="泵站运行模式" icon="pump" flex={1} ext={<span>{qualityText(d.modeQuality) || '五类分布'}</span>}>
      <div className="hud-bars" style={{ fontVariantNumeric: 'tabular-nums' }}>
        {d.modes.map(m => <HudBar key={m.k} name={m.name} v={m.n == null ? '暂无' : m.n} max={modeMax} n={0} unit={m.n == null ? '' : '座'} />)}
      </div>
      {!!d.modeStations?.length && <div className="drh-scroll" style={{ maxHeight: 68, marginTop: 5, fontVariantNumeric: 'tabular-nums' }}>
        {d.modeStations.map(s => <div key={s.id} className="drh-hint num" title={[s.source, s.runtimeSource].filter(Boolean).join(' · ')}>{s.name}：{modeText(s.mode)} · {modeSourceText(s.source)}{qualityTag(s.quality)} · 累计运行时长 {s.runtimeHours.length ? fmt(Math.min(...s.runtimeHours), 0) + '–' + fmt(Math.max(...s.runtimeHours), 0) + ' h' + qualityTag(s.runtimeQuality) : '缺测'}</div>)}
      </div>}
    </HudPanel>
  </>
}
