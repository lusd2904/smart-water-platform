import React, { useEffect, useMemo, useState } from 'react'
import { useApp } from '../../../ctx'
import { Panel, Chart, DataTable, Pager, Tag, fmt } from '../../../components/ui'
import { usePlants, PlantPicker, NoPlant, LEG } from '../shared/common'
import { w2api, hasPerm, tfmt } from './api'
import '../shared/wwtp.css'
import './control.css'

// 智能控制 /wwtp/control：精确曝气 / 精确加药 / 碳源投加 三个回路「建议—确认—记录」闭环（演示不下发 PLC）
const LOOP_UI = {
  aeration: { meas: '好氧段 DO 实测', measUnit: 'mg/L', aux: '出水氨氮', auxUnit: 'mg/L', color: '#3ff2ff', icon: '◎' },
  pac: { meas: '出水总磷 TP', measUnit: 'mg/L', aux: 'TP 限值', auxUnit: 'mg/L', color: '#2ee6a6', icon: '◇' },
  carbon: { meas: '出水总氮 TN', measUnit: 'mg/L', aux: '硝态氮(估算)', auxUnit: 'mg/L', color: '#ffc53d', icon: '△' },
}
const MODEL_ST = { online: ['green', '在线'], training: ['yellow', '训练中'], planned: ['gray', '规划'] }

export default function Control() {
  const { me } = useApp()
  const { plants, pid, plant, setPid } = usePlants()
  const [d, setD] = useState(null)
  const [err, setErr] = useState(null)
  const [logs, setLogs] = useState({ list: null, total: 0 })
  const [page, setPage] = useState(1)
  const [tick, setTick] = useState(0)
  const [dlg, setDlg] = useState(null)
  const [toast, setToast] = useState(null)
  const canIssue = hasPerm(me, 'control.issue')

  useEffect(() => {
    if (!pid) return
    setD(null); setErr(null)
    w2api.suggest(pid).then(setD).catch(e => setErr(e.message))
  }, [pid, tick])
  useEffect(() => { if (!pid) return; const t = setInterval(() => setTick(x => x + 1), 5 * 60 * 1000); return () => clearInterval(t) }, [pid])
  useEffect(() => {
    if (!pid) return
    setLogs(l => ({ ...l, list: null }))
    w2api.controlLogs({ plantId: pid, page, size: 4 }).then(setLogs).catch(() => setLogs({ list: [], total: 0 }))
  }, [pid, page, tick])
  useEffect(() => { if (toast) { const t = setTimeout(() => setToast(null), 5000); return () => clearTimeout(t) } }, [toast])

  if (plants && !plants.length) return <NoPlant />

  const submit = () => {
    const l = dlg.loop
    w2api.adopt(pid, { loop: l.loop, before: l.current, after: +dlg.after, suggest: l.suggest, savingPct: l.savingPct, confidence: l.confidence, reason: dlg.reason })
      .then(r => { setDlg(null); setToast({ ok: true, msg: `${r.loopName}：${r.param} ${r.before} → ${r.after} ${r.unit} 已记录（${r.mode}，演示环境未下发 PLC）` }); setPage(1); setTick(x => x + 1) })
      .catch(e => setToast({ ok: false, msg: '提交失败：' + e.message }))
  }

  return <div className="grid ctl" style={{ gridTemplateColumns: '1fr 1fr 1fr', gridTemplateRows: '50px 1fr 262px' }}>
    {toast && <div className={'ctl-toast' + (toast.ok ? '' : ' err')}>{toast.msg}</div>}
    <div className="ww-top" style={{ gridColumn: '1/4' }}>
      <span className="lbl">厂站</span><PlantPicker plants={plants} pid={pid} setPid={setPid} />
      {d && <div className="ww-chips">
        <span className="ww-chip">工况识别<b style={{ color: d.regime === '正常工况' ? '#2ee6a6' : '#ffc53d' }}>{d.regime}</b></span>
        <span className="ww-chip">24h 处理水量<b className="num">{fmt(d.inflow24h / 10000, 2)}</b> 万m³</span>
        <span className="ww-chip">负荷率<b className="num">{fmt(d.loadRate, 1)}</b>%</span>
        <span className="ww-chip">进水 COD / 氨氮<b className="num">{fmt(d.codIn, 0)} / {fmt(d.nh3In, 1)}</b> mg/L</span>
        <span className="ww-chip">24h 用电<b className="num">{fmt(d.power24h, 0)}</b> kWh</span>
        <span className="ww-chip warn">⚠ 建议需人工确认 · 演示不下发</span>
      </div>}
    </div>

    {err ? <div className="empty" style={{ gridColumn: '1/4' }}>加载失败：{err}</div>
      : !d ? <div className="loading" style={{ gridColumn: '1/4' }}>苏水智脑·水务大模型 计算控制建议中…</div>
        : !d.loops?.length ? <div className="empty" style={{ gridColumn: '1/4' }}>{d.error || '暂无在线数据'}</div>
          : d.loops.map(l => <LoopCard key={l.loop} l={l} canIssue={canIssue} onAdopt={() => setDlg({ loop: l, after: l.suggest, reason: '' })} />)}

    <Panel title="控制日志" style={{ gridColumn: '1/3' }} ext={<span>采纳建议 / 人工修改 记录，可追溯</span>} bodyStyle={{ display: 'flex', flexDirection: 'column', padding: '6px 12px' }}>
      <div style={{ flex: 1, minHeight: 0, overflow: 'auto' }}>
        <DataTable rows={logs.list} columns={[
          { k: 'createdAt', t: '时间', w: 110, r: r => <span className="num">{tfmt(r.createdAt)}</span> },
          { k: 'loopName', t: '控制回路', w: 120 },
          { k: 'param', t: '参数' },
          { k: 'chg', t: '调整', r: r => <span className="num">{r.before} → <b style={{ color: r.after < r.before ? '#2ee6a6' : '#ffc53d' }}>{r.after}</b> <small className="muted">{r.unit}</small></span> },
          { k: 'suggest', t: 'AI 建议', w: 70, r: r => <span className="num">{r.suggest}</span> },
          { k: 'savingPct', t: '预计节省', w: 74, r: r => <span className="num" style={{ color: r.savingPct >= 0 ? '#2ee6a6' : '#ff8a3d' }}>{fmt(r.savingPct, 1)}%</span> },
          { k: 'mode', t: '方式', w: 76, r: r => <Tag c={r.mode === '采纳建议' ? 'blue' : 'orange'}>{r.mode}</Tag> },
          { k: 'user', t: '确认人', w: 90 },
          { k: 'status', t: '状态', w: 140, r: r => <span className="muted">{r.status}</span> },
        ]} />
      </div>
      <Pager page={page} size={4} total={logs.total} onChange={setPage} />
    </Panel>

    <Panel title="本页 AI 能力" ext={<span>苏水智脑·水务大模型</span>}>
      {!d ? <div className="loading">加载中…</div> : <div className="ctl-models">{(d.models || []).map(m => <div key={m.id} className="it">
        <div className="nm">{m.name}<Tag c={MODEL_ST[m.status]?.[0] || 'gray'}>{MODEL_ST[m.status]?.[1] || m.status}</Tag></div>
        <div className="sub" title={m.algorithm}>{m.algorithm}</div>
        <div className="acc">{m.accuracy > 0 ? <><span className="num">{fmt(m.accuracy * 100, 0)}</span>%<small>准确率</small></> : <small>—</small>}</div>
      </div>)}</div>}
    </Panel>

    {dlg && <div className="ctl-mask"><div className="ctl-modal">
      <div className="panel-h">采纳控制建议 · {dlg.loop.name} <Tag c="blue">AI 建议</Tag></div>
      <div className="bd">
        <div className="warn">⚠ 控制指令须人工确认。演示环境仅写入控制日志，不向 PLC/DCS 下发；正式上线后经厂长权限审批下发。</div>
        <div className="row"><span>控制参数</span><b>{dlg.loop.param}</b></div>
        <div className="row"><span>当前值</span><b className="num">{dlg.loop.current} {dlg.loop.unit}</b></div>
        <div className="row"><span>AI 建议</span><b className="num" style={{ color: '#3ff2ff' }}>{dlg.loop.suggest} {dlg.loop.unit}</b>
          <small className="muted">置信度 {fmt(dlg.loop.confidence * 100, 0)}% · {dlg.loop.savingText}</small></div>
        <div className="row"><span>下发设定值</span><input className="ipt" type="number" step="0.01" value={dlg.after} onChange={e => setDlg({ ...dlg, after: e.target.value })} style={{ width: 140 }} />
          <small className="muted">{Math.abs(+dlg.after - dlg.loop.suggest) > 0.005 ? '已人工修改，将记录为「人工修改」' : '与 AI 建议一致'}</small></div>
        <div className="row"><span>确认说明</span><textarea className="ipt" rows={3} placeholder="如：值班长现场确认，进水平稳" value={dlg.reason} onChange={e => setDlg({ ...dlg, reason: e.target.value })} /></div>
      </div>
      <div className="ops"><button className="btn ghost" onClick={() => setDlg(null)}>取消</button><button className="btn" disabled={!(+dlg.after > 0)} onClick={submit}>确认采纳</button></div>
    </div></div>}
  </div>
}

function LoopCard({ l, canIssue, onAdopt }) {
  const ui = LOOP_UI[l.loop]
  const s = l.series
  const opt = useMemo(() => {
    const isAer = l.loop === 'aeration'
    const series = isAer ? [
      { name: 'DO 实测', type: 'line', smooth: true, symbol: 'none', data: s.measured, lineStyle: { color: ui.color, width: 2 }, itemStyle: { color: ui.color },
        areaStyle: { color: { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: 'rgba(63,242,255,.3)' }, { offset: 1, color: 'rgba(63,242,255,0)' }] } } },
      { name: 'AI 建议设定', type: 'line', step: 'middle', symbol: 'none', data: s.suggest, lineStyle: { color: '#b37feb', width: 2, type: 'dashed' }, itemStyle: { color: '#b37feb' } },
      { name: '出水氨氮', type: 'line', smooth: true, symbol: 'none', yAxisIndex: 1, data: s.aux, lineStyle: { color: '#ff8a3d', width: 1 }, itemStyle: { color: '#ff8a3d' } },
    ] : [
      { name: '实际投加率', type: 'line', smooth: true, symbol: 'none', data: s.current, lineStyle: { color: ui.color, width: 2 }, itemStyle: { color: ui.color },
        areaStyle: { color: { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: ui.color + '55' }, { offset: 1, color: ui.color + '00' }] } } },
      { name: 'AI 建议投加率', type: 'line', step: 'middle', symbol: 'none', data: s.suggest, lineStyle: { color: '#b37feb', width: 2, type: 'dashed' }, itemStyle: { color: '#b37feb' } },
      { name: l.loop === 'pac' ? '出水TP' : '出水TN', type: 'line', smooth: true, symbol: 'none', yAxisIndex: 1, data: s.measured, lineStyle: { color: '#ff8a3d', width: 1 }, itemStyle: { color: '#ff8a3d' } },
    ]
    return {
      grid: { left: 40, right: 42, top: 30, bottom: 22 }, legend: { ...LEG, top: 0, left: 'center', textStyle: { color: '#9cc9f0', fontSize: 11 } },
      xAxis: { type: 'category', data: s.t, axisLabel: { color: '#7fb0dd', interval: 3 } },
      yAxis: [{ type: 'value', scale: true, name: l.unit, nameTextStyle: { color: '#6f9cc8', padding: [0, 0, 0, -20] } },
        { type: 'value', scale: true, splitLine: { show: false }, name: 'mg/L', nameTextStyle: { color: '#6f9cc8' } }],
      series,
    }
  }, [l])
  const up = l.suggest > l.current
  const saveColor = l.savingPct >= 0 ? '#2ee6a6' : '#ff8a3d'
  return <Panel className="ctl-card" title={<>{l.name}<span className="ctl-model">{l.model || '控制模型'}</span></>}
    ext={<span className="ctl-conf">置信度 <b className="num">{fmt(l.confidence * 100, 0)}%</b></span>} bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 8, padding: '10px 12px' }}>
    <div className="ctl-tiles">
      <div><span>{ui.meas}</span><b style={{ color: ui.color }}>{fmt(l.measured, l.loop === 'pac' ? 3 : 2)}</b><small>{ui.measUnit}</small></div>
      <div><span>当前{l.loop === 'aeration' ? '设定' : '投加率'}{l.currentFromLog ? '（刚调整）' : ''}</span><b>{fmt(l.current, 2)}</b><small>{l.unit}</small></div>
      <div className="ai"><span>AI 建议</span><b>{fmt(l.suggest, 2)}<i style={{ color: up ? '#ffc53d' : '#2ee6a6' }}>{Math.abs(l.suggest - l.current) < 0.005 ? '' : up ? '▲' : '▼'}</i></b><small>{l.unit}</small></div>
      <div><span>预计节省</span><b style={{ color: saveColor }}>{fmt(l.savingPct, 1)}</b><small>%</small></div>
    </div>
    {l.loop === 'aeration' && <div className="ctl-sub">在运鼓风机 <b className="num">{l.blowers}</b> 台 · 平均频率 <b className="num">{l.blowerFreq ? fmt(l.blowerFreq, 1) : '--'}</b> Hz · 出水氨氮 <b className="num">{fmt(l.aux, 2)}</b> mg/L</div>}
    {l.loop === 'pac' && <div className="ctl-sub">TP 限值 <b className="num">{l.aux}</b> mg/L · 控制目标为限值的 60% · 单次调整幅度 ≤30%</div>}
    {l.loop === 'carbon' && <div className="ctl-sub">硝态氮估算 <b className="num">{fmt(l.aux, 2)}</b> mg/L · TN 控制目标 = 限值 × 80%</div>}
    <div className="ctl-chart"><Chart option={opt} /></div>
    <div className="ctl-concl">
      <div className="t"><b>结论</b>{l.action}，{l.savingText}</div>
      <ul>{l.reasons.map((r, i) => <li key={i}>{r}</li>)}</ul>
    </div>
    <div className="ctl-act">
      <span className="muted">依据：近 24h 在线数据 · 模型准确率 {fmt(l.accuracy * 100, 0)}%</span>
      <button className="btn" disabled={!canIssue} title={canIssue ? '' : '需要「控制下发」权限（厂长）'} onClick={onAdopt}>{canIssue ? '采纳建议' : '采纳建议（需厂长权限）'}</button>
    </div>
  </Panel>
}
