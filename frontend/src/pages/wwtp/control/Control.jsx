import { PlantDetail } from '../shared/P5Plant'
import React, { useEffect, useMemo, useState } from 'react'
import { useApp } from '../../../ctx'
import { DataTable, Pager, fmt } from '../../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudChart, HudSeg, HudTag, HudAiCard, Icon } from '../../../components/hud'
import { usePlants, NoPlant, LEG } from '../shared/common'
import { HudPlantPicker, WwTop, WwCap, WwToast, Loading, Empty } from '../shared/hud'
import { w2api, hasPerm, tfmt } from './api'
import EvalPanel from './EvalPanel'
import '../shared/wwtp.css'
import './control.css'

// 智能控制 /wwtp/control（C 范式）：回路态势主画布 + 底部控制日志时间轴 + 右侧 AI 指挥卡
// 精确曝气 / 精确加药 / 碳源投加 三个回路「建议—确认—记录」闭环（白名单第 4 类：采纳 AI 建议；演示不下发 PLC）
const LOOP_UI = {
  aeration: { meas: '好氧段 DO 实测', measUnit: 'mg/L', color: '#38bdf8' },
  pac: { meas: '出水总磷 TP', measUnit: 'mg/L', color: '#2dd4bf' },
  carbon: { meas: '出水总氮 TN', measUnit: 'mg/L', color: '#fbbf24' },
}
const MODEL_ST = { online: ['green', '在线'], training: ['amber', '训练中'], planned: ['cyan', '规划'] }
const SAVE_HI = '#2dd4bf'
const saveColor = v => v > 0 ? SAVE_HI : v < 0 ? 'var(--hud-orange)' : '#94b2d0'

export default function Control() {
  const { me } = useApp()
  const { plants, pid, setPid } = usePlants()
  const [d, setD] = useState(null)
  const [err, setErr] = useState(null)
  const [logs, setLogs] = useState({ list: null, total: 0 })
  const [page, setPage] = useState(1)
  const [tlTab, setTlTab] = useState('log')
  const [tick, setTick] = useState(0)
  const [lk, setLk] = useState(null)        // 当前查看的回路
  const [cfm, setCfm] = useState(null)      // 采纳确认气泡 {after, reason}
  const [busy, setBusy] = useState(false)
  const [done, setDone] = useState({})      // 本次会话已采纳回路 {loop: {after, unit, mode}}
  const [toast, setToast] = useState(null)
  const canIssue = hasPerm(me, 'control.issue')

  useEffect(() => { if (!pid) return; setD(null); setErr(null); setCfm(null); setDone({}) }, [pid])
  useEffect(() => {
    if (!pid) return
    let alive = true
    w2api.suggest(pid).then(x => { if (alive) { setD(x); setErr(null) } }).catch(e => { if (alive) setErr(e.message) })
    return () => { alive = false }
  }, [pid, tick])
  useEffect(() => { if (!pid) return; const t = setInterval(() => setTick(x => x + 1), 5 * 60 * 1000); return () => clearInterval(t) }, [pid])
  useEffect(() => {
    if (!pid) return
    setLogs(l => ({ ...l, list: null }))
    w2api.controlLogs({ plantId: pid, page, size: 4 }).then(setLogs).catch(() => setLogs({ list: [], total: 0 }))
  }, [pid, page, tick])
  useEffect(() => { if (toast) { const t = setTimeout(() => setToast(null), 5000); return () => clearTimeout(t) } }, [toast])

  if (plants && !plants.length) return <NoPlant />

  const loops = d?.loops || []
  const loop = loops.find(x => x.loop === lk) || loops[0]
  const pick = k => { setLk(k); setCfm(null) }

  const submit = () => {
    const l = loop, c = cfm
    setBusy(true)
    w2api.adopt(pid, { loop: l.loop, before: l.current, after: +c.after, suggest: l.suggest, savingPct: l.savingPct, confidence: l.confidence, reason: c.reason })
      .then(r => {
        setCfm(null)
        setDone(m => ({ ...m, [l.loop]: { after: r.after, unit: r.unit, mode: r.mode } }))
        setToast({ ok: true, msg: `${r.loopName}：${r.param} 由 ${r.before} 调整为 ${r.after} ${r.unit} 已记录（${r.mode}，演示环境未下发 PLC）` })
        setPage(1); setTick(x => x + 1)
      })
      .catch(e => setToast({ ok: false, msg: '提交失败：' + e.message }))
      .finally(() => setBusy(false))
  }

  const top = <WwTop left={<>
    <HudPlantPicker plants={plants} pid={pid} setPid={setPid} />
    <PlantDetail kind="control" pid={pid} />
    {d && !d.error && <>
      <WwCap k="工况识别" v={d.regime} color={d.regime === '正常工况' ? 'var(--hud-ok)' : 'var(--hud-warn)'} />
      <WwCap k="24h 处理水量" v={d.inflow24h != null ? fmt(d.inflow24h / 10000, 2) : null} unit="万m³" />
      <WwCap k="负荷率" v={d.loadRate != null ? fmt(d.loadRate, 1) : null} unit="%" />
      <WwCap k="进水 COD / 氨氮" v={d.codIn != null ? `${fmt(d.codIn, 0)} / ${fmt(d.nh3In, 1)}` : null} unit="mg/L" />
      <WwCap k="24h 用电" v={d.power24h != null ? fmt(d.power24h, 0) : null} unit="kWh" />
    </>}
  </>} right={<>
    <HudTag c="amber" icon="lock">建议需人工确认 · 演示不下发</HudTag>
    <button className="hud-pill" onClick={() => setTick(x => x + 1)} title="重新计算控制建议"><Icon n="refresh" s={15} />刷新</button>
  </>} />

  const state = err ? <Empty text={'加载失败：' + err} /> : !d ? <Loading text="苏水智脑·水务大模型 计算控制建议中…" />
    : !loop ? <Empty text={d.error || '暂无在线数据'} /> : null

  return <div className="ctl-c">
    <div className="ctl-toastwrap"><WwToast t={toast} /></div>
    <div className="ctl-top">{top}</div>

    {/* 主画布：回路态势 */}
    <HudPanel className="ctl-main" title={loop ? `回路态势 · ${loop.name}` : '回路态势'} icon="activity"
      ext={loops.length > 0 && <HudSeg items={loops.map(x => ({ k: x.loop, t: x.name }))} value={loop?.loop} onChange={pick} />}
      bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
      {state || <LoopView l={loop} />}
    </HudPanel>

    {/* 底部时间轴：控制日志 */}
    <HudPanel className="ctl-tl" title={tlTab === 'eval' ? '控制效果评估' : '控制日志 · 时间轴'} icon="clock"
      ext={<HudSeg items={[{ k: 'log', t: '日志' }, { k: 'eval', t: '效果评估' }]} value={tlTab} onChange={setTlTab} />}
      bodyStyle={{ display: 'flex', flexDirection: 'column', padding: '6px 12px' }}>
      {tlTab === 'eval' ? <EvalPanel pid={pid} /> : <>
      <div className="ww-scroll">
        <DataTable rows={logs.list} columns={[
          { k: 'createdAt', t: '时间', w: 110, r: r => <span className="num">{tfmt(r.createdAt)}</span> },
          { k: 'loopName', t: '控制回路', w: 120 },
          { k: 'param', t: '参数' },
          { k: 'chg', t: '调整', r: r => <span className="num">{r.before} <Icon n="arrowRight" s={12} /> <b style={{ color: r.after < r.before ? 'var(--hud-ok)' : 'var(--hud-warn)' }}>{r.after}</b> <small className="t-muted">{r.unit}</small></span> },
          { k: 'suggest', t: 'AI 建议', w: 70, r: r => <span className="num">{r.suggest}</span> },
          { k: 'savingPct', t: '预计节省', w: 80, r: r => <span className="num" style={{ color: saveColor(r.savingPct) }}>{fmt(r.savingPct, 1)}%</span> },
          { k: 'mode', t: '方式', w: 84, r: r => <HudTag c={r.mode === '采纳建议' ? 'cyan' : 'orange'}>{r.mode}</HudTag> },
          { k: 'user', t: '确认人', w: 90 },
          { k: 'status', t: '状态', w: 150, r: r => <span className="t-muted">{r.status}</span> },
        ]} />
        {logs.list && !logs.list.length && <Empty text="暂无控制记录" />}
      </div>
      <Pager page={page} size={4} total={logs.total} onChange={setPage} />
      </>}
    </HudPanel>

    {/* 右侧指挥卡：集中承载白名单动作（采纳 AI 建议），带确认气泡与状态反馈 */}
    <div className="ctl-side">
      <HudPanel className="ctl-cmd" title="AI 控制指挥卡" ai flex={1} ext={loop && <HudTag c="ai">置信度 {fmt(loop.confidence * 100, 0)}%</HudTag>}
        bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
        {state || <>
          <div className="ctl-loops">{loops.map(x => <button key={x.loop} className={'it' + (x.loop === loop.loop ? ' on' : '')} onClick={() => pick(x.loop)}>
            <span className="nm">{x.name}{done[x.loop] && <Icon n="check" s={13} c="var(--hud-ok)" />}</span>
            <span className="num cv">{fmt(x.current, 2)} <Icon n="arrowRight" s={12} /> <b>{fmt(x.suggest, 2)}</b><small>{x.unit}</small></span>
            <span className="num sv" style={{ color: saveColor(x.savingPct) }}>{fmt(x.savingPct, 1)}%</span>
          </button>)}</div>
          <div className="ww-scroll">
            <HudAiCard title={`${loop.name} · ${loop.model || '控制模型'}`} conf={loop.confidence}
              conclusion={`${loop.action}，${loop.savingText}`}
              basis={`近 24h 在线数据 · 模型准确率 ${fmt(loop.accuracy * 100, 0)}%`}
              tips={loop.reasons || []}
              extra={<>
                {done[loop.loop] && <span className="ctl-done"><Icon n="check" s={13} />已记录 {done[loop.loop].after} {done[loop.loop].unit} · {done[loop.loop].mode}</span>}
                {canIssue
                  ? <button className="hud-btn ai sm" disabled={!!cfm} onClick={() => setCfm({ after: loop.suggest, reason: '' })}><Icon n="check" s={13} />{cfm ? '待确认…' : '采纳建议'}</button>
                  : <span className="t-muted" style={{ fontSize: 12 }}>只读：采纳需「控制下发」权限（厂长）</span>}
              </>} />
          </div>
        </>}
        {cfm && loop && <div className="ww-confirm ctl-confirm">
          <div className="t">确认采纳 · {loop.name} <HudTag c="ai">AI 建议</HudTag></div>
          <div className="m">{loop.param}：<b className="num">{loop.current}</b> <Icon n="arrowRight" s={12} /> <b className="num t-ai">{loop.suggest}</b> {loop.unit} · {loop.savingText}<br />
            控制指令须人工确认。演示环境仅写入控制日志，不向 PLC/DCS 下发；正式上线后经厂长权限审批下发。</div>
          <label className="ctl-f"><span>下发设定值</span>
            <input className="ctl-ipt num" type="number" step="0.01" value={cfm.after} onChange={e => setCfm({ ...cfm, after: e.target.value })} />
            <small>{Math.abs(+cfm.after - loop.suggest) > 0.005 ? '已人工修改，将记录为「人工修改」' : '与 AI 建议一致'}</small></label>
          <label className="ctl-f"><span>确认说明</span>
            <textarea className="ctl-ipt" rows={2} placeholder="如：值班长现场确认，进水平稳" value={cfm.reason} onChange={e => setCfm({ ...cfm, reason: e.target.value })} /></label>
          <div className="acts"><button className="hud-btn ghost sm" disabled={busy} onClick={() => setCfm(null)}>取消</button>
            <button className="hud-btn ai sm" disabled={busy || !(+cfm.after > 0)} onClick={submit}><Icon n="check" s={13} />{busy ? '提交中…' : '确认采纳'}</button></div>
        </div>}
      </HudPanel>

      <HudPanel title="本页 AI 能力" icon="bot" flex="none" ext={<span>苏水智脑·水务大模型</span>}>
        {!d ? <Loading /> : !(d.models || []).length ? <Empty text="暂无模型信息" /> : <div className="ctl-models">{d.models.map(m => <div key={m.id} className="it">
          <div className="nm">{m.name}<HudTag c={MODEL_ST[m.status]?.[0] || 'cyan'}>{MODEL_ST[m.status]?.[1] || m.status}</HudTag></div>
          <div className="sub" title={m.algorithm}>{m.algorithm}</div>
          <div className="acc">{m.accuracy > 0 ? <><b className="num">{fmt(m.accuracy * 100, 0)}</b>%<small>准确率</small></> : <small className="st">{m.status === 'training' ? '训练中 · 待评估' : m.status === 'planned' ? '规划中 · 未上线' : '待评估'}</small>}</div>
        </div>)}</div>}
      </HudPanel>
    </div>
  </div>
}

// 回路态势：5 张 KPI + 工况说明 + 24h 实测 / 建议曲线
function LoopView({ l }) {
  const ui = LOOP_UI[l.loop] || LOOP_UI.aeration
  const s = l.series || {}
  const opt = useMemo(() => {
    const isAer = l.loop === 'aeration'
    const guard = l.guard || {}
    const area = { color: { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: ui.color + '55' }, { offset: 1, color: ui.color + '00' }] } }
    const ln = (name, data, color, extra) => ({ name, type: 'line', smooth: true, symbol: 'none', data, lineStyle: { color, width: 2 }, itemStyle: { color }, ...extra })
    const hasGuard = Number.isFinite(+guard.lo) && Number.isFinite(+guard.hi)
    const envelope = hasGuard ? { markArea: { silent: true, itemStyle: { color: 'rgba(52,211,153,.09)' }, label: { show: true, color: '#6ee7b7', fontSize: 10, formatter: `保护包络 ${guard.lo}–${guard.hi} ${guard.unit || l.unit}`, position: 'insideTopLeft' }, data: [[{ yAxis: +guard.lo }, { yAxis: +guard.hi }]] } } : {}
    const times = s.t || []
    const series = isAer ? [
      ln('DO 实测', s.measured, ui.color, { areaStyle: area, ...envelope }),
      ln('AI 建议设定', s.suggest, '#a78bfa', { smooth: false, step: 'middle', lineStyle: { color: '#a78bfa', width: 2, type: 'dashed' } }),
      ln('目标设定值', times.map(() => l.suggest), '#e879f9', { smooth: false, lineStyle: { color: '#e879f9', width: 1.5, type: 'dotted' } }),
      ln('出水氨氮', s.aux, '#fb923c', { yAxisIndex: 1, lineStyle: { color: '#fb923c', width: 1 } }),
    ] : [
      ln('实际投加率', s.current, ui.color, { areaStyle: area, ...envelope }),
      ln('AI 建议投加率', s.suggest, '#a78bfa', { smooth: false, step: 'middle', lineStyle: { color: '#a78bfa', width: 2, type: 'dashed' } }),
      ln('目标设定值', times.map(() => l.suggest), '#e879f9', { smooth: false, lineStyle: { color: '#e879f9', width: 1.5, type: 'dotted' } }),
      ln(l.loop === 'pac' ? '出水TP' : '出水TN', s.measured, '#fb923c', { yAxisIndex: 1, lineStyle: { color: '#fb923c', width: 1 } }),
    ]
    return {
      animation: false,
      grid: { left: 48, right: 52, top: 36, bottom: 26 }, legend: { ...LEG, top: 0, left: 'center' },
      tooltip: { trigger: 'axis' },
      xAxis: { type: 'category', data: s.t || [], axisLabel: { color: '#7f9bb8', interval: 3 } },
      yAxis: [{ type: 'value', scale: true, name: l.unit,
        min: hasGuard ? v => Math.min(v.min, +guard.lo) : undefined,
        max: hasGuard ? v => Math.max(v.max, +guard.hi) : undefined },
      { type: 'value', scale: true, splitLine: { show: false }, name: 'mg/L' }],
      series,
    }
  }, [l])
  const diff = l.suggest - l.current
  const hasSaving = Number(l.savingPct) > 0
  const hasSavingAmt = Number(l.savingAmount) > 0
  const savingUnit = l.loop === 'aeration' ? 'kWh/d' : l.loop === 'sludge' ? 'm³/d' : 'kg/d'
  const savingVerb = l.loop === 'aeration' ? '预计节电' : l.loop === 'sludge' ? '预计减排' : '预计节省'
  const savingSub = l.savingAmount != null
    ? <span className={'ctl-save-sub' + (hasSavingAmt ? ' hi' : '')}>
        {Number(l.savingAmount) >= 0 ? savingVerb : (l.loop === 'aeration' ? '预计增加电耗' : '预计增加')}
        {' '}<b className="num">{fmt(Math.abs(l.savingAmount), 0)}</b> {savingUnit}
      </span>
    : l.savingText
  return <>
    <HudKpis>
      <HudKpi k={ui.meas} icon="gauge" v={l.measured} n={l.loop === 'pac' ? 3 : 2} unit={ui.measUnit} color={ui.color} />
      <HudKpi k={l.loop === 'aeration' ? '当前设定' : '当前投加率'} icon="sliders" v={l.current} n={2} unit={l.unit} sub={l.currentFromLog ? '刚调整（来自控制日志）' : '现场运行值'} />
      <HudKpi k="AI 建议" icon="spark" v={l.suggest} n={2} unit={l.unit} color="var(--hud-ai)" glow="ai"
        sub={Math.abs(diff) < 0.005 ? '与当前一致' : `较当前 ${diff > 0 ? '上调' : '下调'} ${fmt(Math.abs(diff), 2)}`} />
      <HudKpi k="预计节省" icon="leaf" v={l.savingPct} n={1} unit="%" color={saveColor(l.savingPct)}
        glow={hasSaving ? 'ok' : Number(l.savingPct) < 0 ? 'warn' : undefined}
        trend={hasSavingAmt && l.loop === 'aeration' ? { t: `+${fmt(l.savingAmount, 0)} kWh/d`, c: 'ok' } : hasSaving ? { t: '可节降', c: 'ok' } : undefined}
        sub={savingSub} />
      <HudKpi k="模型准确率" icon="target" v={l.accuracy != null ? l.accuracy * 100 : null} n={0} unit="%" sub={l.model || '控制模型'} />
    </HudKpis>
    <div className="ctl-sub">
      {l.loop === 'aeration' && <>
        <span className="ctl-chip">在运鼓风机 <b className="num">{l.blowers ?? '--'}</b> 台</span>
        <span className={'ctl-chip' + (l.blowerFreq > 0 ? ' hi-cyan' : '')}>
          平均频率 <b className="num">{l.blowerFreq > 0 ? fmt(l.blowerFreq, 1) : '--'}</b> Hz
        </span>
        <span className={'ctl-chip' + (hasSavingAmt ? ' hi-aqua' : '')}>
          日节电量 <b className="num">{l.savingAmount != null ? `${l.savingAmount > 0 ? '+' : ''}${fmt(l.savingAmount, 0)}` : '--'}</b> kWh/d
        </span>
        <span className="ctl-chip">出水氨氮 <b className="num">{fmt(l.aux, 2)}</b> mg/L</span>
        {l.blowerRatio != null && <span className="ctl-chip mut">曝气占比 <b className="num">{fmt(l.blowerRatio, 0)}%</b></span>}
      </>}
      {l.loop === 'pac' && <>
        <span className="ctl-chip">TP 限值 <b className="num">{l.aux}</b> mg/L</span>
        <span className="ctl-chip mut">控制目标为限值的 60% · 单次调整幅度 ≤30%</span>
      </>}
      {l.loop === 'carbon' && <>
        <span className="ctl-chip">硝态氮估算 <b className="num">{fmt(l.aux, 2)}</b> mg/L</span>
        <span className="ctl-chip mut">TN 控制目标 = 限值 × 80%</span>
      </>}
      {l.loop === 'sludge' && <>
        <span className="ctl-chip">排泥阀开度 <b className="num">{fmt(l.aux, 0)}%</b></span>
        <span className="ctl-chip mut">单次调节 0.75–1.25 倍 · 安全范围 50–2500 m³/d</span>
      </>}
    </div>
    {!s.t?.length ? <Empty text="暂无 24h 曲线数据" /> : <HudChart key={l.loop} option={opt} />}
  </>
}
