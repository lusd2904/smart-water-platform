import React, { useEffect, useMemo, useState } from 'react'
import { HudDeepLink, HudKv } from '../../../components/hud'
import { fmt } from '../../../components/ui'
import { dapi } from '../api'
import { useDomainModel, number, firstNumber, rows, clamp, flag } from './useDomainModel'
import './pro.css'

const describe = value => Array.isArray(value) ? value.join('；') : typeof value === 'string' ? value : ''
const latest = (points, pattern) => firstNumber(...rows(points).filter(p => p.online !== false && pattern.test([p.kind, p.name, p.code].join(' '))).map(p => p.last))

function rank(items, relative) {
  const sorted = items.filter(x => x && typeof x === 'object').map(x => {
    const score = firstNumber(x.probabilityPct, x.probability, x.confidence, x.score)
    return { ...x, score: score == null ? null : clamp(score, 0, 100), fractional: x.probabilityPct == null && x.score == null && score != null && score <= 1 }
  }).sort((a, b) => (b.score ?? -1) - (a.score ?? -1))
  const sum = sorted.reduce((a, x) => a + (x.score ?? 0), 0)
  return sorted.slice(0, 3).map(x => ({ ...x, probability: x.score == null ? null : relative ? sum > 0 ? x.score / sum * 100 : null : x.score * (x.fractional ? 100 : 1) }))
}

function Ranking({ title, items, empty, inferred, onParams }) {
  return <div className="dr-pro-ranking"><div className="dr-pro-caption">{title}<small>{inferred ? '相对研判概率' : '模型概率'}</small></div>
    {items.length ? items.map((x, i) => <div className="dr-pro-rank" key={x.id || x.code || i}>
      <b>{String(i + 1).padStart(2, '0')}</b><div><HudDeepLink inline to="/drainage/network" params={onParams(x)}>{x.name || x.code || '待核验对象'}</HudDeepLink>
        <small>{describe(x.reasons || x.reason) || x.industry || '沿上游连通路径核查'}</small></div>
      <strong className="t-warn">{fmt(x.probability, 0)}%</strong>
    </div>) : <div className="drh-hint">{empty}</div>}
  </div>
}

export default function OutfallTraceCard({ outfall, detail, points = [], dryDay, traceData }) {
  const result = useDomainModel('/t27/domain/outfall-trace', { outfallId: outfall?.id }, outfall?.id)
  const [fallback, setFallback] = useState({ id: null, state: 'idle' })
  useEffect(() => {
    if (result.state !== 'fallback' || !outfall?.id || traceData) return
    let active = true
    const id = outfall.id
    setFallback({ id, state: 'loading' })
    dapi.outfallTrace(id).then(data => { if (active) setFallback({ id, state: 'ready', data }) })
      .catch(() => { if (active) setFallback({ id, state: 'error' }) })
    return () => { active = false }
  }, [result.state, outfall?.id, traceData])

  const model = useMemo(() => {
    const remote = result.state === 'remote' ? result.data || {} : null
    const existing = traceData || (fallback.id === outfall?.id ? fallback.data : null)
    const base = { ...outfall, ...detail?.outfall }
    const cod = firstNumber(remote?.cod, base.cod, latest(points, /cod|化学需氧/i))
    const nh3 = firstNumber(remote?.nh3, base.nh3, latest(points, /nh3|氨氮/i))
    const flow = firstNumber(remote?.flowM3h, remote?.flow, latest(points, /flow|流量/i), detail?.meta?.dryFlowM3h, base.flow)
    const dry = flag(base.dryFlow) || (dryDay === true && flow > 0)
    const suspicious = dry && base.kind !== 'plant' && (cod > 30 || nh3 > 1.5)
    const reason = base.kind === 'plant' ? '厂区排口：晴天出流需结合排污许可与出水标准复核。' : !dry ? '未确认晴天出流，暂不足以判定雨污混接。' : suspicious ? nh3 > 1.5 ? '晴天持续出流伴氨氮升高，优先核查生活污水混接；COD 同步异常时排查生产排水。' : '晴天出流伴 COD 升高，优先核查上游高有机负荷排水。' : '晴天出流已标记，需补采 COD、氨氮并比对上游水质指纹。'
    const weights = { organic: cod == null ? 0 : clamp(cod / 30, 0, 3), ammonia: nh3 == null ? 0 : clamp(nh3 / 1.5, 0, 3) }
    const legacyHouseholds = rows(existing?.suspects).map(x => ({ ...x.h, score: x.score, reasons: x.reasons }))
    const legacySegments = rows(existing?.lines).map(x => ({ id: x[0], name: '管段 #' + x[0] + ' · DN' + x[2], score: (dry ? 25 : 5) + weights.organic * 5 + weights.ammonia * 5 + 25 / (1 + Math.max(0, number(x[3]) ?? 0)), reason: '上游连通 ' + (Number(x[3]) + 1) + ' 级；水质异常沿路径待核验' }))
    return { cod, nh3, flow, dry, reason: describe(remote?.diagnosis || remote?.conclusion) || reason,
      segments: rank(remote ? rows(remote.suspectSegments || remote.segments) : legacySegments, !remote),
      households: rank(remote ? rows(remote.suspectHouseholds || remote.households || remote.suspects).map(x => ({ ...x.h, ...x })) : legacyHouseholds, !remote),
    }
  }, [result.state, result.data, fallback, outfall, detail, points, dryDay, traceData])
  const params = { outfallId: outfall?.id, plantId: outfall?.plantId, zoneId: outfall?.zoneId, river: outfall?.river }

  if (!outfall) return <div className="hud-empty">选择排口查看晴天指纹与上游嫌疑排序。</div>
  if (result.state === 'loading') return <div className="hud-skel" style={{ height: 160 }} />
  return <div className="dr-pro">
    <div className="dr-pro-head"><strong>{outfall.code} · {outfall.river}</strong><span className="hud-tag amber">{result.state === 'fallback' ? '规则研判' : result.state === 'error' ? '服务异常' : '指纹模型'}</span></div>
    {result.state === 'error' ? <div className="drh-hint" role="status">专业溯源服务请求失败：{result.error}</div> : <>
      <HudKv cols={3} items={[{ k: 'COD', v: model.cod, unit: 'mg/L', n: 1 }, { k: '氨氮', v: model.nh3, unit: 'mg/L', n: 2 }, { k: '出流', v: model.flow, unit: 'm³/h', n: 1 }]} />
      <div className="dr-pro-diagnosis"><span className={'hud-tag ' + (model.dry ? 'red' : 'gray')}>{model.dry ? '晴天出流' : '旱天证据待核'}</span>{model.reason}</div>
      <Ranking title="上游嫌疑管段" items={model.segments} inferred={result.state === 'fallback'} empty={fallback.state === 'loading' ? '正在查询既有上游连通档案…' : '暂无可核验上游管段，建议先核实接入井与流向。'} onParams={x => ({ ...params, id: x.id, segmentId: x.id, direction: 'upstream' })} />
      <Ranking title="关联排水户" items={model.households} inferred={result.state === 'fallback'} empty={fallback.state === 'loading' ? '正在匹配既有排水户…' : '暂无匹配排水户档案，不生成虚构对象。'} onParams={x => ({ ...params, householdId: x.householdId || x.id, direction: 'upstream' })} />
      <div className="drh-hint">{result.state === 'fallback' ? '规则研判：COD 30、氨氮 1.5 mg/L 仅作指纹筛查参考线，非排放限值；排序结合现有上游连通和排水户风险分归一化。' : '专业模型返回概率仅供核查排序。'} 缺失指标保留为空，核验前不作定责。{fallback.id === outfall.id && fallback.state === 'error' ? ' 既有上游溯源档案暂不可用。' : ''}</div>
    </>}
    <div className="dr-pro-links">
      <HudDeepLink inline to="/drainage/network" params={{ ...params, direction: 'upstream' }}>上游管网</HudDeepLink>
      <HudDeepLink inline to="/hydro/levee" params={params}>受纳水体</HudDeepLink>
      <HudDeepLink inline to="/biz/order/workorders" params={{ ...params, targetType: 'outfall', targetId: outfall.id, reason: '晴天出流指纹核查' }}>派发核查</HudDeepLink>
    </div>
  </div>
}
