// Y05 四预、Y06 演进剖面、Y09 生态流量、X51 模型说明。确认启动仍走已有应急响应接口。
import React, { lazy, Suspense, useMemo, useState } from 'react'
import { Chart, fmt } from '../../components/ui'
import { HudPanel, HudTag } from '../../components/hud'
import { http, useApi } from '../../api'
import { hydApi } from './api'
import { hydF2 } from './api_f2'
import {
  SUP_C, SUP_LEGEND, supCatAxis, supTimeAxis, supValAxis, supLine, supBar, supLimit,
} from '../supply/common'
import { HYD_LV, hydLoading } from './common'
import { F2Note } from './F2Levee'

const HOURS = [[-12, '−12 h'], [-6, '−6 h'], [0, '现在'], [6, '+6 h'], [12, '+12 h'], [24, '+24 h'], [48, '+48 h'], [72, '+72 h']]
const FloodRouting3D = lazy(() => import('./flood3d/FloodRouting3D'))
const lvName = l => (l ? HYD_LV[l]?.[0] : '不启动') || '不启动'
const lvColor = l => HYD_LV[l]?.[1] || SUP_C.ok
const AX = '#7f9bb8'
const compactTick = v => {
  const n = Number(v)
  if (!Number.isFinite(n)) return ''
  const a = Math.abs(n)
  if (a >= 10000) {
    const x = n / 10000
    return (Math.abs(x) >= 10 ? x.toFixed(0) : x.toFixed(1)) + '万'
  }
  if (a >= 1000) return (n / 1000).toFixed(1) + '千'
  if (a >= 10) return String(Math.round(n))
  const r = Math.round(n * 10) / 10
  return Number.isInteger(r) ? String(r) : r.toFixed(1)
}
const axisLabel = { color: AX, fontSize: 11, hideOverlap: true, formatter: compactTick }
const suggestLine = (level, curLv) => `演示口径研判建议${lvName(level)}（${curLv > 0 ? `当前响应${lvName(curLv)}` : '未启动响应'}）`

const CHAIN = [
  ['降雨预报', '把数值预报落到流域上，形成面雨量。', '数值降雨预报', '未来雨量过程'],
  ['产汇流', '降雨扣除损失后，汇成河道和水库的入流。', '面雨量、前期雨量', '入流过程'],
  ['河道演进', '入流沿断面演算，得到沿程水位。', '入流、断面与堤顶', '沿程水位'],
  ['水库/闸门调度', '在汛限和警戒约束下比较调度方案。', '入流、汛限、可启用工程', '方案水位与启用工程'],
  ['淹没分析', '用演进水位对照堤顶和低洼区。', '沿程水位、堤顶高程', '超警堤段与淹没范围'],
  ['预警发布', '按既有等级规则给出研判建议。', '雨量、超限对象', '建议级别与触发条件'],
]

function SchemeTable({ schemes, scheme, onPick }) {
  if (!schemes?.length) return <div className="hud-empty">当前范围没有预演方案</div>
  return <table className="f2-table">
    <thead><tr><th>方案</th><th>最高水位</th><th>超警</th><th>较维持现状</th><th>启用工程</th></tr></thead>
    <tbody>
      {schemes.map(s => <tr key={s.code} className={'click' + (s.code === scheme ? ' on' : '')} onClick={() => onPick(s.code)}>
        <td>{s.name}</td>
        <td>{fmt(s.maxLevel, 2)} m</td>
        <td>{s.overWarnHours ?? '--'} h</td>
        <td>{s.code === 'keep' ? '—' : `低 ${fmt(s.belowKeep, 2)} m`}</td>
        <td className="wrap">{(s.works || []).join('；')}</td>
      </tr>)}
    </tbody>
  </table>
}

function F2Loop({ canLaunch, canHigh, launchHint, say, onLaunched, curLv }) {
  const fc = useApi(() => hydF2.forecast(), [])
  const rh = useApi(() => hydF2.rehearsal(), [])
  const [scheme, setScheme] = useState('pre')
  const [draft, setDraft] = useState(null)
  const [busy, setBusy] = useState(false)
  const f = fc.data
  const r = rh.data
  const h24 = f?.h24 || {}
  const h72 = f?.h72 || {}
  const w = f?.warning || {}
  const modelResult = f?.modelResult || {}
  const modelInputs = f?.modelInputs || []
  const schemes = r?.schemes || []
  const cur = schemes.find(s => s.code === scheme) || schemes[0]
  const opt = useMemo(() => schemes.length ? {
    grid: { left: 8, right: 8, top: 36, bottom: 4, containLabel: true },
    legend: SUP_LEGEND,
    tooltip: { trigger: 'axis' },
    xAxis: supCatAxis(schemes.map(s => s.name)),
    yAxis: [
      supValAxis('m', { scale: true, splitNumber: 3, minInterval: 0.1, nameGap: 12, axisLabel }),
      supValAxis('h', { position: 'right', splitLine: { show: false }, scale: false, minInterval: 1, splitNumber: 3, nameGap: 12, axisLabel }),
    ],
    series: [
      supBar('最高水位', schemes.map(s => s.maxLevel), SUP_C.aqua, { barMaxWidth: 18 }),
      supBar('超警时长', schemes.map(s => s.overWarnHours), SUP_C.orange, { yAxisIndex: 1, barMaxWidth: 18 }),
    ],
  } : null, [r])

  const gen = () => {
    const code = cur?.code || scheme
    setBusy(true)
    hydF2.draft(code)
      .then(d => { setDraft(d?.draft || null); setScheme(code) })
      .catch(e => say?.('草稿失败：' + e.message, true))
      .finally(() => setBusy(false))
  }
  const launch = () => {
    if (!draft?.level) return
    setBusy(true)
    hydApi.floodLaunch({ level: Number(draft.level), reason: draft.reason || '' })
      .then(o => onLaunched?.(`已启动 ${o.orgName || ''} ${lvName(o.level)}应急响应（${o.code || ''}）`))
      .catch(e => say?.('启动失败：' + e.message, true))
      .finally(() => setBusy(false))
  }
  const blocked = draft && draft.level <= 2 && !canHigh

  return <div className="f2-board">
    <F2Note note={f?.note || r?.note} />
    <div className="sup-grid" style={{ gridTemplateColumns: 'minmax(0,1.15fr) minmax(0,1fr) 400px' }}>
      <div className="sup-col">
        <HudPanel title="预报 · 未来洪量与峰值" icon="cloudRain" flex={0.9} ext={<HudTag c="yellow">公式演示口径</HudTag>}>
          {fc.error ? <div className="hud-empty">{fc.error}</div> : f ? <>
            <div className="f2-metrics">
              <div><span>24 h 洪量</span><b>{fmt(h24.volume, 1)}</b><small>万m³</small></div>
              <div><span>24 h 峰值流量</span><b>{fmt(h24.peakFlow, 1)}</b><small>m³/s</small></div>
              <div><span>72 h 洪量</span><b>{fmt(h72.volume, 1)}</b><small>万m³</small></div>
              <div><span>72 h 峰值流量</span><b>{fmt(h72.peakFlow, 1)}</b><small>m³/s</small></div>
            </div>
            <div className="f2-meta">
              <div><span>预见期</span><b>{h24.hours != null ? `${h24.hours} h` : '—'} / {h72.hours != null ? `${h72.hours} h` : '—'}</b></div>
              <div><span>未来 / 近 24 h 最大雨量</span><b>{fmt(w.f24, 1)} / {fmt(w.h24, 1)} mm</b></div>
              <div><span>峰值水位 24 h / 72 h</span><b>{fmt(h24.peakLevel, 2)} m（{h24.peakAt || '—'}） / {fmt(h72.peakLevel, 2)} m（{h72.peakAt || '—'}）</b></div>
              <div><span>超汛限 / 超警戒 / 超保证</span><b>{w.overLimit ?? 0} / {w.overWarn ?? 0} / {w.overGuard ?? 0}</b></div>
              <div className="span2"><span>模型结果</span><b>{modelResult.modelName || '—'} {modelResult.version ? `v${modelResult.version}` : ''} · 计算于 {modelResult.calculatedAt || '—'}</b><HudTag c="yellow">{modelResult.assessment ? '考核口径' : '非考核'}</HudTag></div>
              <div className="span2"><span>模型族说明</span><b>{modelResult.modelFamilyDescription || modelResult.reason || '—'}</b></div>
              <div className="span2"><span>边界条件来源</span><b>{(modelResult.boundaryConditions || []).map(item => item.name + '：' + item.source).join('；') || '—'}</b></div>
              {modelInputs.map(input => <div className="span2" key={input.code + input.plantId}><span>{input.name}</span><b>{fmt(input.value, 2)} {input.unit} · {input.source} · {input.quality} · {input.at}</b>{input.quality !== 'observed' && <HudTag c="yellow">演示数据</HudTag>}</div>)}
            </div>
            <p className="f2-sum">{f.summary}</p>
            <div className="f2-rule">{f.caliber}。接口没有单独的更新时间，水位与洪量按对象和时间读时推算。</div>
          </> : hydLoading(fc)}
        </HudPanel>
        <HudPanel title="预演 · 三方案对比" icon="chart" flex={1.2} ext={<span className="f2-row"><HudTag c="yellow">公式演示口径</HudTag>{r?.keySection?.name && <span className="sup-ext">{r.keySection.name}</span>}</span>}>
          {rh.error ? <div className="hud-empty">{rh.error}</div> : r ? <>
            <p className="f2-sum">{r.summary}</p>
            {opt && <Chart option={opt} style={{ height: 180 }} />}
            <SchemeTable schemes={schemes} scheme={cur?.code} onPick={setScheme} />
          </> : hydLoading(rh)}
        </HudPanel>
      </div>
      <div className="sup-col">
        <HudPanel title="预警 · 等级与触发条件" icon="alert" flex={1.05} ext={<HudTag c="yellow">公式演示口径</HudTag>}>
          {fc.error ? <div className="hud-empty">{fc.error}</div> : f ? <>
            <div className="hyd-cur">
              <div className="lv" style={{ color: lvColor(w.level) }}><span>{lvName(w.level)}</span></div>
              <div className="tx"><b className="hyd-rel">{suggestLine(w.level, curLv)}</b><span className="hyd-rel">{curLv > 0 ? '这是演示公式口径研判，与已经启动的应急响应不是同一件事。' : '这是演示公式口径研判，当前尚未启动应急响应。'}</span><span className="hyd-rel">{w.rule}</span></div>
            </div>
            {(w.triggers || []).map(t => <div key={t.code} className="f2-tr">
              <HudTag c={t.hit ? 'red' : 'gray'}>{t.hit ? '命中' : '未命中'}</HudTag><span>{t.text}</span>
            </div>)}
          </> : hydLoading(fc)}
        </HudPanel>
        <HudPanel title={cur ? `预案 · ${cur.name}` : '预案条款'} icon="clipboard" flex={0.95}>
          {!r ? hydLoading(rh) : !(cur?.clauses || []).length ? <div className="hud-empty">选定方案后这里列出匹配条款</div>
            : cur.clauses.map(c => <div key={c.no} className="f2-clause"><b>{c.no} {c.title}</b><p>{c.body}</p></div>)}
        </HudPanel>
      </div>
      <HudPanel title="响应草稿" ai flex={1} ext={<span className="f2-row"><HudTag c="yellow">公式演示口径</HudTag><HudTag c="yellow">不写库</HudTag></span>}>
        <div className="f2-draft">
          <div className="f2-row">
            <span>选定方案</span>
            <select className="hyd-in" value={cur?.code || scheme} onChange={e => { setScheme(e.target.value); setDraft(null) }}>
              {schemes.map(s => <option key={s.code} value={s.code}>{s.name}</option>)}
            </select>
            <button type="button" className="hud-btn sm" disabled={busy || !cur} onClick={gen}>{busy ? '生成中…' : '生成响应草稿'}</button>
          </div>
          <div className="f2-rule">草稿只返回响应级别、措施、涉及工程和责任单位。确认启动沿用已有应急响应接口，不会在这一步写库。险情上报仍在业务系统。</div>
          {!draft ? <div className="hud-empty">选定方案后生成草稿</div> : <>
            <div><HudTag c={HYD_LV[draft.level]?.[2] || 'gray'}>{draft.levelName}</HudTag> {draft.schemeName}</div>
            <div><span className="f2-k">措施</span><ul>{(draft.measures || []).map(x => <li key={x}>{x}</li>)}</ul></div>
            <div><span className="f2-k">涉及工程</span><ul>{(draft.works || []).map(x => <li key={x}>{x}</li>)}</ul></div>
            <div><span className="f2-k">责任单位</span> {(draft.duty || []).join('、')}</div>
            <div><span className="f2-k">匹配条款</span><ul>{(draft.clauses || []).map(c => <li key={c.no}>{c.no} {c.title}：{c.body}</li>)}</ul></div>
            {!draft.level ? <div className="sup-mute">研判为不启动，不必确认启动应急响应。</div>
              : !canLaunch ? <div className="sup-mute">{launchHint}</div>
                : blocked ? <div className="sup-hint">Ⅱ级及以上须集团级，与现有启动规则一致。</div>
                  : <button type="button" className="hud-btn danger sm" disabled={busy} onClick={launch}>{busy ? '提交中…' : '确认启动'}</button>}
          </>}
        </div>
      </HudPanel>
    </div>
  </div>
}

function F2Profile() {
  const [hour, setHour] = useState(0)
  const [river, setRiver] = useState('')
  const [view3d, setView3d] = useState(true)
  const q = useApi(() => http.get('/hydro/flood/model-result'), [])
  const d = q.data
  const allSections = d?.sections || []
  const activeRiver = river || d?.rivers?.[0] || ''
  const profile = useMemo(() => {
    let missing = 0
    const sections = allSections.filter(section => !activeRiver || section.river === activeRiver).map(section => {
      const result = (section.results || []).find(item => Number(item.hour) === Number(hour))
      if (!result) { missing += 1; return null }
      const future = (section.results || []).filter(item => Number(item.hour) >= Number(hour))
      const peak = future.reduce((max, item) => Math.max(max, Number(item.waterLevel) || 0), Number(result.waterLevel) || 0)
      return { ...section, level: result.waterLevel, flow: result.flow, uncertainty: result.uncertainty, at: result.at, fcPeak: peak }
    }).filter(Boolean)
    return { sections, missing }
  }, [allSections, activeRiver, hour])
  const secs = profile.sections
  const profileReason = d?.reason || (d && !secs.length
    ? (allSections.length ? '所选时刻或河段没有对应的预计算断面结果。' : '当前 PlantIDs 范围没有可用的预计算模型断面。')
    : profile.missing ? '部分断面缺少所选时刻的预计算结果，已略过这些断面。' : '')
  const opt = useMemo(() => d && secs.length ? {
    grid: { left: 46, right: 12, top: 28, bottom: secs.length > 6 ? 48 : 28 },
    legend: SUP_LEGEND,
    tooltip: { trigger: 'axis' },
    xAxis: supCatAxis(secs.map(s => `K${fmt(s.chainage, 2)}`), { interval: 0, rotate: secs.length > 6 ? 40 : 0 }),
    yAxis: supValAxis('m'),
    series: [
      supLine('当前水位', secs.map(s => s.level), SUP_C.aqua),
      supLine('预报最高水位', secs.map(s => s.fcPeak), SUP_C.ai),
      supLine('警戒水位', secs.map(s => s.warn), SUP_C.warn, { lineStyle: { color: SUP_C.warn, width: 1.5, type: 'dashed' } }),
      supLine('堤顶高程', secs.map(s => s.crest), SUP_C.danger, { lineStyle: { color: SUP_C.danger, width: 1.5, type: 'dashed' } }),
    ],
  } : null, [secs])
  return <div className="f2-board">
    <F2Note note={d?.note} />
    <HudPanel title="洪水演进 · 沿程水位剖面" icon="activity" flex={1}
      ext={<span className="f2-row">
        <button type="button" className="hud-btn sm" onClick={() => setView3d(v => !v)}>{view3d ? '🌊 三维洪水演进' : '📈 二维沿程曲线'}</button>
        <select className="hyd-in" value={hour} onChange={e => setHour(Number(e.target.value))}>{HOURS.map(([v, t]) => <option key={v} value={v}>{t}</option>)}</select>
        <select className="hyd-in" value={activeRiver} onChange={e => setRiver(e.target.value)}>{(d?.rivers || []).map(n => <option key={n} value={n}>{n}</option>)}</select>
      </span>}>
      {q.error ? <div className="hud-empty">{q.error}</div> : d ? <>
        {profileReason ? <div className="hud-empty">{profileReason}</div> : view3d
          ? <div style={{ height: 460, minHeight: 400, position: 'relative' }}><Suspense fallback={<div className="loading">河道洪水演进沙盘加载中…</div>}><FloodRouting3D profileData={{ ...d, sections: secs, at: secs[0]?.at }} hour={hour} onHourChange={setHour} river={activeRiver} /></Suspense></div>
          : opt ? <Chart option={opt} style={{ height: 260 }} /> : <div className="hud-empty">{profileReason || '这条河没有对应的模型结果'}</div>}
        <p className="f2-sum">模型结果：{activeRiver || '—'}，请求时刻 {hour > 0 ? '+' : ''}{hour} h；断面时刻 {secs[0]?.at || d.calculatedAt || '—'}。预报最高水位只取文件中后续时刻结果。</p>
        <div className="f2-meta">
          <div><span>模型</span><b>{d.modelName} · {d.version}</b><HudTag c="yellow">{d.assessment ? '考核口径' : '非考核'}</HudTag></div>
          <div><span>模型族</span><b>{d.modelFamilyDescription}</b></div>
          <div><span>计算时刻</span><b>{d.calculatedAt || '—'}</b></div>
          <div><span>结果来源</span><b>{d.source || '—'}</b></div>
          <div className="span2"><span>边界条件来源</span><b>{(d.boundaryConditions || []).map(item => item.name + '：' + item.source).join('；') || '—'}</b></div>
          <div className="span2"><span>不确定度</span><b>{d.uncertaintyDescription || '—'}</b></div>
          {(d.inputs || []).map(input => <div className="span2" key={input.code + input.plantId}><span>{input.name}</span><b>{fmt(input.value, 2)} {input.unit} · {input.source} · {input.quality} · {input.at}</b>{input.quality !== 'observed' && <HudTag c="yellow">演示数据</HudTag>}</div>)}
        </div>
        {!!secs.length && <table className="f2-table">
          <thead><tr><th>断面</th><th>里程 km</th><th>当前水位</th><th>预报最高</th><th>警戒</th><th>堤顶</th></tr></thead>
          <tbody>{secs.map(s => <tr key={s.id}>
            <td>{s.name}</td><td>{fmt(s.chainage, 2)}</td><td>{fmt(s.level, 2)}</td><td>{fmt(s.fcPeak, 2)}</td><td>{fmt(s.warn, 2)}</td><td>{fmt(s.crest, 2)}</td>
          </tr>)}</tbody>
        </table>}
      </> : hydLoading(q)}
    </HudPanel>
  </div>
}

function F2Eco() {
  const [id, setId] = useState('')
  const q = useApi(() => hydF2.eco(id), [id])
  const d = q.data
  const list = d?.sections || []
  const focus = list.find(s => String(s.id) === String(d?.focusId)) || list[0]
  const limitLine = text => {
    const line = supLimit(focus.limit, text)
    return { ...line, label: { ...(line.label || {}), position: 'insideStartTop', distance: 6 } }
  }
  const optI = useMemo(() => d && focus ? {
    grid: { left: 8, right: 28, top: 36, bottom: 8, containLabel: true },
    legend: SUP_LEGEND,
    tooltip: { trigger: 'axis' },
    xAxis: supTimeAxis('{dd}日{HH}时'),
    yAxis: supValAxis('m³/s', { scale: false, splitNumber: 4, axisLabel }),
    series: [supLine('瞬时流量', (d.instant || []).map(p => [p.ts, p.q]), SUP_C.aqua, { markLine: limitLine('批准下限 ' + fmt(focus.limit, 2)) })],
  } : null, [d])
  const optD = useMemo(() => d && focus ? {
    grid: { left: 8, right: 28, top: 36, bottom: 8, containLabel: true },
    legend: SUP_LEGEND,
    tooltip: { trigger: 'axis' },
    xAxis: supCatAxis((d.daily || []).map(p => p.date)),
    yAxis: supValAxis('m³/s', { scale: false, splitNumber: 4, axisLabel }),
    series: [supBar('日均流量', (d.daily || []).map(p => p.q), SUP_C.primary, { markLine: limitLine('批准下限') })],
  } : null, [d])
  return <div className="f2-board">
    <F2Note note={d?.note} />
    <div className="sup-grid" style={{ gridTemplateColumns: 'minmax(0,1.2fr) minmax(0,1fr)' }}>
      <div className="sup-col">
        <HudPanel title={focus ? `${focus.name} · 瞬时流量` : '瞬时流量'} icon="wave" flex={1}
          ext={focus && <span className="sup-ext">达标 {fmt(focus.instRate, 1)}%</span>}>
          {q.error ? <div className="hud-empty">{q.error}</div> : optI ? <Chart option={optI} /> : hydLoading(q)}
        </HudPanel>
        <HudPanel title="日均流量" icon="chart" flex={0.8} ext={focus && <span className="sup-ext">达标 {fmt(focus.dayRate, 1)}%</span>}>
          {optD ? <Chart option={optD} /> : hydLoading(q)}
        </HudPanel>
      </div>
      <HudPanel title="控制断面达标" icon="list" flex={1}>
        {d?.rule && <div className="f2-rule">{d.rule}</div>}
        {list.some(s => s.instRate === 0 || s.dayRate === 0) && <div className="f2-rule">达标率 0% 表示该时段流量都低于批准下限（本期均未达标）。接口固定给出近 24 小时和近 7 日，不是样本不足。</div>}
        {q.error ? <div className="hud-empty">{q.error}</div> : !list.length ? <div className="hud-empty">当前范围没有生态流量控制断面</div>
          : <table className="f2-table">
            <thead><tr><th>断面</th><th>批准下限</th><th>瞬时</th><th>日均</th><th>瞬时达标</th><th>日均达标</th></tr></thead>
            <tbody>{list.map(s => <tr key={s.id} className={'click' + (String(s.id) === String(d.focusId) ? ' on' : '')} onClick={() => setId(s.id)}>
              <td className="wrap">{s.name}</td>
              <td>{fmt(s.limit, 2)}</td><td>{fmt(s.instant, 2)}</td><td>{fmt(s.dayAvg, 2)}</td>
              <td style={{ color: s.instRate >= 100 ? SUP_C.ok : s.instRate >= 80 ? SUP_C.warn : SUP_C.danger }}>{fmt(s.instRate, 1)}%{s.instRate === 0 ? ' · 本期均未达标' : ''}</td>
              <td style={{ color: s.dayRate >= 100 ? SUP_C.ok : s.dayRate >= 80 ? SUP_C.warn : SUP_C.danger }}>{fmt(s.dayRate, 1)}%{s.dayRate === 0 ? ' · 本期均未达标' : ''}</td>
            </tr>)}</tbody>
          </table>}
      </HudPanel>
    </div>
  </div>
}

function F2Chain() {
  return <div className="f2-chain">
    <div className="f2-chain-h"><HudTag c="yellow">示意</HudTag><span>模型链路示意，说明各段吃什么、算出什么，不另造数值。</span></div>
    <div className="f2-chain-row">
      {CHAIN.map((n, i) => <div key={n[0]} className="f2-chain-node">
        <b>{i > 0 ? '→ ' : ''}{n[0]}</b>
        <p>{n[1]}</p>
        <p><span className="f2-k">输入 </span>{n[2]}</p>
        <p><span className="f2-k">输出 </span>{n[3]}</p>
      </div>)}
    </div>
  </div>
}

function F2Models() {
  const q = useApi(() => hydF2.forecast(), [])
  const models = q.data?.models || []
  return <div className="f2-board">
    <F2Note note={q.data?.note} />
    <HudPanel title="洪水模型族" icon="spark" flex={1} ext={<HudTag c="yellow">精度不是考核指标</HudTag>}>
      {q.error ? <div className="hud-empty">{q.error}</div> : !q.data ? hydLoading(q) : <div className="f2-model">
        <p className="f2-sum">下面三类模型说明它们各自吃什么、算出什么。NSE、水位误差和缩短超警历时只是演示数据上的回代，用来解释模型，不作为考核，也不写入考核。</p>
        <div className="f2-cards">
          {models.map(m => <div key={m.code} className="f2-card">
            <HudTag c="yellow">{m.caliber || '演示口径，非考核'}</HudTag>
            <b>{m.name}</b>
            <p><span className="f2-k">作用 </span>{m.role}</p>
            <p><span className="f2-k">输入 </span>{m.input}</p>
            <p><span className="f2-k">输出 </span>{m.output}</p>
            <p><span className="f2-k">回代（非考核） </span>{m.demo}</p>
          </div>)}
        </div>
        <F2Chain />
      </div>}
    </HudPanel>
  </div>
}

export default function F2FloodBoard(props) {
  if (props.tab === 'profile') return <F2Profile />
  if (props.tab === 'eco') return <F2Eco />
  if (props.tab === 'model') return <F2Models />
  return <F2Loop {...props} />
}
