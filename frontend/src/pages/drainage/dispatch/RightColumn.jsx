// 右栏：约束草稿（只生成草稿）、方案对比、只读指令与执行效果。链上对象来自拓扑，不补边。
import React, { useState } from 'react'
import { DataTable, fmt } from '../../../components/ui'
import { HudPanel, HudKv, HudSeg, HudTag, HudDeepLink } from '../../../components/hud'
import { useApi } from '../../../api'
import { dapi } from '../api'
import { MiniPager, useToast } from '../common'
import { TYPE_NAME, normalizeEffect, normalizeSimulate, sid } from './normalize'
import { NoteLine } from './bits'

const SIZE = 6
const ST = { draft: ['gray', '草稿·待确认'], issued: ['blue', '已下发'], executing: ['yellow', '执行中'], done: ['green', '已完成'], rejected: ['red', '已驳回'] }
const QUALITY_TEXT = { measured: '实测', estimated: '推算', demo: '演示数据', missing: '缺测', stale: '过期', partial: '部分覆盖', mixed: '混合口径', ledger: '台账' }
const CURVE_TEXT = { measured: '测量曲线', design: '设计曲线', formula: '公式推算', mixed: '混合来源曲线' }
const CHAIN_TYPES = new Set(['pump', 'storage', 'cso', 'outfall'])
const cell = (v, n, unit) => (v == null ? '暂无' : fmt(v, n) + (unit || ''))

function triggerText(t) {
  const v = t.value == null || t.value === '' ? '暂无' : `${t.value}${t.unit || ''}`
  const lim = t.limit == null || t.limit === '' ? '' : `（约束 ${t.limit}${t.unit || ''}）`
  const quality = QUALITY_TEXT[t.quality] || t.quality
  return `${t.name} ${v}${lim}${quality ? ` · ${quality}` : ''}`
}

function peakRows(base, draft) {
  const names = []
  const add = p => { const n = p.name || sid(p.id) || '厂'; if (n && !names.includes(n)) names.push(n) }
  ;(base?.plants || []).forEach(add)
  ;(draft?.plants || []).forEach(add)
  const find = (list, n) => (list || []).find(p => (p.name || sid(p.id) || '厂') === n)
  return names.map(n => ({ n, a: find(base?.plants, n)?.peak ?? null, b: find(draft?.plants, n)?.peak ?? null }))
}

export default function RightColumn({ ov, chain, sel, onPick, onExportCsv, exportDisabled }) {
  const suggestions = ov.data?.suggestions || []
  const checks = ov.data?.constraintCheck || []
  const steady = checks.length > 0 && checks.every(check => check.qualified === true && check.items?.length > 0 && check.items.every(item => item.value != null && item.status === 'normal'))
  const [page, setPage] = useState(1)
  const [st, setSt] = useState('')
  const [ver, setVer] = useState(0)
  const [simOpen, setSimOpen] = useState(false)
  const orders = useApi(() => dapi.dispatchOrders({ page, size: SIZE, status: st }), [page, st, ver])
  const [effect, setEffect] = useState(null)
  const [sim, setSim] = useState(null)
  const [busy, setBusy] = useState(false)
  const [toast, say] = useToast()

  const openEffect = row => {
    setEffect({ id: row.id, loading: true, data: null, error: null })
    dapi.dispatchEffect(row.id).then(d => setEffect({ id: row.id, loading: false, data: normalizeEffect(d), error: null }))
      .catch(e => setEffect({ id: row.id, loading: false, data: null, error: e.message || '请求失败' }))
  }
  const runSim = () => {
    // 后端 simulate 只认 actions[{targetType,targetId,action,params}]，最多 20 条
    const actions = suggestions.flatMap(s => s.actions || []).slice(0, 20)
      .map(a => ({ targetType: a.targetType, targetId: Number(a.targetId), action: a.action, params: a.params || {} }))
    setSim({ loading: true })
    dapi.dispatchSimulate({ actions }).then(d => setSim({ data: normalizeSimulate(d), sent: actions.length }))
      .catch(e => setSim({ error: e.message || '请求失败' }))
  }
  const issue = async () => {
    const targets = suggestions.flatMap(s => s.targets.map(t => ({ type: t.type, id: Number(t.id), command: t.command })))
    if (!targets.length) { say('当前建议没有可生成草稿的调度对象', true); return }
    setBusy(true)
    try {
      const reason = suggestions.map(s => s.conclusion).filter(Boolean).join('；').slice(0, 240) || '约束调度草稿'
      let n = 0
      for (let i = 0; i < targets.length; i += 20) {
        const r = await dapi.dispatchCreate({ reason, fromAi: true, targets: targets.slice(i, i + 20) })
        n += Array.isArray(r) ? r.length : 1
      }
      say(`已生成 ${n} 条调度指令草稿，请在业务系统确认下发`)
      setVer(v => v + 1); setSt(''); setPage(1)
    } catch (e) { say('生成失败：' + (e.message || ''), true) }
    finally { setBusy(false) }
  }

  const chainNodes = (chain?.nodes || []).filter(n => CHAIN_TYPES.has(n.type))
  const base = sim?.data?.baseline, draft = sim?.data?.draft
  const peaks = sim?.data ? peakRows(base, draft) : []
  const cols = [
    { k: 'code', t: '指令号', w: 108, r: r => <span className="num">{r.code || '暂无'}</span> },
    { k: 'targetName', t: '对象', r: r => <span title={r.command || r.reason || ''}>{r.targetName || '暂无'}</span> },
    { k: 'status', t: '状态', w: 96, r: r => <HudTag c={ST[r.status]?.[0] || 'gray'}>{ST[r.status]?.[1] || r.status || '暂无'}</HudTag> },
  ]
  const dev = effect?.data?.deviation

  return <>
    {toast}
    {sel && <HudPanel title="上下游链" icon="route" style={{ flex: 'none', maxHeight: 188 }} ext={<span>{chain?.root?.name || sel.name || '已选'}</span>}>
      <div className="drh-scroll">
        {!chain?.root ? <div className="hud-empty">拓扑未包含该对象，链上清单暂无</div>
          : !chainNodes.length ? <div className="hud-empty">链上暂无泵站、调蓄或排口</div>
            : chainNodes.map(n => <div key={n.id} className="hud-bar-row click" onClick={() => onPick({ kind: n.type, id: n.rawId ?? n.id, name: n.name, lng: n.lng, lat: n.lat }, true)}>
              <HudTag c="cyan">{TYPE_NAME[n.type] || n.type}</HudTag>
              <span className="name">{n.name || '暂无'}</span>
            </div>)}
      </div>
    </HudPanel>}
    <HudPanel title="约束调度草稿" icon="spark" flex={1.05}
      ext={<button className="hud-btn ai sm" disabled={busy || !suggestions.some(s => s.targets?.length)} onClick={issue}>{busy ? '生成中…' : '一键生成草稿'}</button>}>
      <div className="drh-scroll" style={{ display: 'flex', flexDirection: 'column', gap: 8, fontVariantNumeric: 'tabular-nums' }}>
        {ov.loading ? <div className="hud-skel" style={{ height: 88 }} />
          : ov.error ? <div className="hud-empty">{ov.error}</div>
            : !suggestions.length ? <div className={`drh-dispatch-empty${steady ? ' is-steady' : ''}`} role="status">
              {steady
                ? <>当前全网厂站网河运行平稳（无超约束触发），可切换上方暴雨情景开展预演调度；存在约束建议后可一键生成草稿。</>
                : <>当前暂无可执行建议。请确认工况数据完整，或切换上方暴雨情景开展预演调度。</>}
              </div>
              : suggestions.map((s, i) => <div key={s.id ?? i} className="drh-draft">
                <div className="t">{s.conclusion || '暂无结论'}</div>
                {s.action && <div className="drh-hint">建议：{s.action}</div>}
                <div className="drh-hint">触发约束：{s.triggers.length ? s.triggers.map(triggerText).join('；') : (s.evidence || '暂无')}</div>
                {!!s.conditions?.length && <div className="drh-hint">D01 四项核对：{s.conditions.map(triggerText).join('；')}</div>}
                <div className="drh-hint">对象 {s.targets.length ? s.targets.map(t => t.name || t.command).join('、') : '暂无'}{s.actions?.length ? `；可模拟动作 ${s.actions.length} 项` : ''}</div>
              </div>)}
      </div>
      <div className="drh-bar" style={{ margin: '8px 0 0', justifyContent: 'space-between', gap: 6 }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
          <HudDeepLink to="/biz/order/dispatch-plans" params={sel?.kind === 'plant' ? { plantId: sel.id } : undefined} inline>调度方案会签下达</HudDeepLink>
          <HudDeepLink to="/biz/config/dispatch-rules" params={sel?.kind === 'plant' ? { plantId: sel.id } : undefined} inline>调度规则维护</HudDeepLink>
        </div>
        {onExportCsv && (
          <button type="button" className="hud-btn ghost sm" style={{ height: 24, padding: '0 8px', fontSize: 11 }} disabled={exportDisabled} onClick={onExportCsv} title="导出厂站网河联调运行台账（UTF-8 BOM CSV）">
            导出联调 CSV
          </button>
        )}
      </div>
    </HudPanel>
    <HudPanel title="方案对比 · 未来 6 h" icon="chart" className={simOpen ? 'drh-compare-panel' : 'drh-compare-panel is-collapsed'} style={{ flex: 'none', height: simOpen ? 230 : 44 }}
      ext={<>
        <button className="hud-btn sm" disabled={!!sim?.loading} onClick={() => { setSimOpen(true); runSim() }}>{sim?.loading ? '计算中…' : '对比'}</button>
        {simOpen && <button type="button" className="hud-btn ghost sm" onClick={() => setSimOpen(false)} aria-label="收起方案对比">收起</button>}
      </>}>
      {simOpen && <div className="drh-scroll" style={{ display: 'flex', flexDirection: 'column', gap: 6, fontVariantNumeric: 'tabular-nums' }}>
        {!sim ? <div className="hud-empty">对比不调度与当前草稿。初雨以溢流次数和溢流量表示。</div>
          : sim.loading ? <div className="hud-skel" style={{ height: 72 }} />
            : sim.error ? <div className="hud-empty">{sim.error}</div>
              : <>
                <NoteLine note={sim.data?.note} compact />
                <div className="drh-hint">互联候选 {sim.data?.linkCount ?? 0} 条 · 曲线/水位：{sim.data?.curveSources?.length ? sim.data.curveSources.map(x => `${x.poolId}：${CURVE_TEXT[x.source] || x.source}（${QUALITY_TEXT[x.quality] || x.quality}），水位${x.levelLinked ? '已关联' : '未关联'}·${QUALITY_TEXT[x.levelQuality] || x.levelQuality || '缺测'}`).join('、') : '无可用曲线，使用公式推算'} · {QUALITY_TEXT[sim.data?.quality] || sim.data?.quality || '推算'}</div>
                <div className="drh-hint">{sim.sent ? `已按建议套用 ${sim.data?.applied?.length ?? 0} / ${sim.sent} 项动作` : '当前建议没有可模拟动作，草稿与不调度相同'}</div>
                {!!sim.data?.warnings?.length && <div className="drh-hint">提示：{sim.data.warnings.join('；')}</div>}
                <div className="drh-cmp" style={{ fontVariantNumeric: 'tabular-nums' }}>
                  <span /><span className="h">不调度</span><span className="h">草稿</span>
                  <span>溢流次数</span><span className="num">{cell(base?.overflowCount, 0, ' 次')}</span><span className="num">{cell(draft?.overflowCount, 0, ' 次')}</span>
                  <span>溢流量</span><span className="num">{cell(base?.overflowVolume, 0, ' m³')}</span><span className="num">{cell(draft?.overflowVolume, 0, ' m³')}</span>
                  <span>泵站电耗</span><span className="num">{cell(base?.energy, 0, ' kWh')}</span><span className="num">{cell(draft?.energy, 0, ' kWh')}</span>
                  {peaks.map(p => <React.Fragment key={p.n}>
                    <span title={p.n}>{p.n} 峰值</span><span className="num">{cell(p.a, 0, '%')}</span><span className="num">{cell(p.b, 0, '%')}</span>
                  </React.Fragment>)}
                </div>
                {!peaks.length && <div className="drh-hint">各厂峰值负荷暂无</div>}
              </>}
      </div>}
    </HudPanel>
    <HudPanel title="调度指令" icon="dispatch" flex={1.15}
      ext={<HudSeg items={[{ k: '', t: '全部' }, { k: 'draft', t: '待确认' }, { k: 'executing', t: '执行中' }, { k: 'done', t: '已完成' }]} value={st} onChange={v => { setSt(v); setPage(1) }} />}>
      <div className="drh-scroll" style={{ fontVariantNumeric: 'tabular-nums' }}>
        {orders.error ? <div className="hud-empty">{orders.error}</div>
          : orders.data && !orders.data.list?.length ? <div className="hud-empty">暂无调度指令</div>
            : <DataTable columns={cols} rows={orders.data?.list} onRow={openEffect} selected={effect?.id} />}
        {effect?.loading && <div className="hud-skel" style={{ height: 48, marginTop: 8 }} />}
        {effect?.error && <div className="drh-note" style={{ marginTop: 8 }}>执行效果：{effect.error}</div>}
        {effect?.data && <div style={{ marginTop: 8, display: 'flex', flexDirection: 'column', gap: 6, fontVariantNumeric: 'tabular-nums' }}>
          <NoteLine note={effect.data.note} />
          <div className="drh-hint">执行偏差：{dev?.text || (dev?.delta == null && dev?.suggested == null ? '暂无' : `建议 ${cell(dev?.suggested, 1, '')} / 实际 ${cell(dev?.actual, 1, '')} / 差 ${cell(dev?.delta, 1, '')}`)}</div>
          {!!dev?.items?.length && dev.items.map((it, i) => <div key={i} className="drh-hint">{it.name || '对象'}：建议 {it.suggested || '暂无'}，实际 {it.actual || '暂无'}</div>)}
          <HudKv cols={2} items={[
            { k: '前 6 h 溢流', v: effect.data.before?.overflowCount == null ? '暂无' : effect.data.before.overflowCount, n: 0, unit: effect.data.before?.overflowCount == null ? '' : '次' },
            { k: '后 6 h 溢流', v: effect.data.after?.overflowCount == null ? '暂无' : effect.data.after.overflowCount, n: 0, unit: effect.data.after?.overflowCount == null ? '' : '次' },
            { k: '前 6 h 溢流量', v: effect.data.before?.overflowVolume == null ? '暂无' : effect.data.before.overflowVolume, n: 0, unit: effect.data.before?.overflowVolume == null ? '' : 'm³' },
            { k: '后 6 h 溢流量', v: effect.data.after?.overflowVolume == null ? '暂无' : effect.data.after.overflowVolume, n: 0, unit: effect.data.after?.overflowVolume == null ? '' : 'm³' },
            { k: '前 6 h 电耗', v: effect.data.before?.energy == null ? '暂无' : effect.data.before.energy, n: 0, unit: effect.data.before?.energy == null ? '' : 'kWh' },
            { k: '后 6 h 电耗', v: effect.data.after?.energy == null ? '暂无' : effect.data.after.energy, n: 0, unit: effect.data.after?.energy == null ? '' : 'kWh' },
          ]} />
        </div>}
      </div>
      <div className="drh-bar" style={{ margin: '8px 0 0' }}>
        <HudDeepLink to="/biz/order/dispatch" inline>调度指令台账 · 确认下发</HudDeepLink>
        <span className="drh-sp" />
        {orders.data && <MiniPager page={page} size={SIZE} total={orders.data.total} onChange={setPage} />}
      </div>
    </HudPanel>
  </>
}
