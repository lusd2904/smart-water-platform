import React, { useEffect, useMemo, useState } from 'react'
import { fmt } from '../../components/ui'
import { HudChart, HudDeepLink, HudKpi, HudKpis, HudPanel, HudTag } from '../../components/hud'
import { aiApi } from './api'
import { P5Agent, P5Overlay } from './P5Catalog'
import ScenarioMatrix from './pro/Predict'
import { useEntityContext } from './pro/Ask'
import { C, EngineBadge, LEG, PageAbility, PlantSeg, Seg, Verdict, areaGrad, usePlantPick } from './common'
import './ai.css'

// T23 · D AI 研判范式：顶部 KPI + 中央预测曲线（实际 + 预测 + 80% 区间）+ 右栏 AI 预测结论 + 底部回测与各厂准确率
// 本页只读：控制下发 / 工单均需人工到业务系统确认，AI 只给建议
const TARGETS = [['inflow', '进水水量'], ['cod_out', '出水COD'], ['tn_out', '出水总氮'], ['nh3_out', '出水氨氮'], ['tp_out', '出水总磷'], ['power', '电耗']]
const BT = [['inflow', '进水水量'], ['cod_out', '出水COD'], ['power', '电耗']]
const accC = v => v >= 0.9 ? 'var(--hud-ok)' : v >= 0.85 ? 'var(--hud-primary)' : 'var(--hud-warn)'

export default function Predict() {
  const context = useEntityContext()
  const { plants, pid, setPid, plant } = usePlantPick()
  const [target, setTarget] = useState('inflow')
  const [res, setRes] = useState({})
  const [err, setErr] = useState({})
  const [acc, setAcc] = useState(null)
  const [extended, setExtended] = useState(null)
  const [maeMode, setMaeMode] = useState(false)
  const [showCases, setShowCases] = useState(false)

  useEffect(() => { aiApi.predictAccuracy().then(setAcc).catch(() => setAcc([])) }, [])
  useEffect(() => {
    if (!pid) return
    aiApi.predictExt(pid).then(setExtended).catch(() => setExtended(null))
    setRes({}); setErr({})
    const want = [...new Set([target, ...BT.map(b => b[0])])]
    want.forEach(t => aiApi.predict(pid, t).then(r => setRes(x => ({ ...x, [t]: r }))).catch(e => setErr(x => ({ ...x, [t]: e.message }))))
    // eslint-disable-next-line
  }, [pid])
  useEffect(() => {
    if (!pid || res[target] || err[target]) return
    aiApi.predict(pid, target).then(r => setRes(x => ({ ...x, [target]: r }))).catch(e => setErr(x => ({ ...x, [target]: e.message })))
    // eslint-disable-next-line
  }, [target])

  const cur = res[target]
  const peak = useMemo(() => cur?.forecast?.length ? cur.forecast.reduce((a, p) => p.yhat > a.yhat ? p : a, cur.forecast[0]) : null, [cur])
  const lim = cur?.target?.limit
  const limPct = peak && lim ? peak.yhat / lim * 100 : null
  const accKey = BT.some(b => b[0] === target) ? target : null
  const accAvg = acc?.length ? acc.reduce((s, r) => s + (accKey ? r[accKey] : (r.inflow + r.cod_out + r.power) / 3), 0) / acc.length : null
  const nm = TARGETS.find(t => t[0] === target)?.[1]

  return <><div className="grid ai-stage ai-pro-page" style={{ gridTemplateRows: 'auto minmax(0,1.15fr) minmax(0,0.7fr) minmax(0,0.85fr)' }}>
    <HudKpis>
      <HudKpi k="未来24h预测峰值" icon="trendUp" v={peak?.yhat} n={peak?.yhat > 100 ? 0 : 2} unit={cur?.target?.unit}
        sub={peak ? `${nm} · 峰值时刻 ${peak.t}` : (err[target] || '模型计算中…')} />
      <HudKpi k="峰值占排放限值" icon="shield" v={limPct ?? (cur && !lim ? '不涉及' : null)} n={1} unit={limPct != null ? '%' : ''}
        sub={!cur ? '--' : lim ? `限值 ${lim} ${cur.target.unit || ''} · 80% 为预警线` : '该指标无排放限值'}
        glow={limPct >= 100 ? 'danger' : limPct >= 80 ? 'warn' : undefined}
        color={limPct >= 100 ? 'var(--hud-danger)' : limPct >= 80 ? 'var(--hud-warn)' : undefined} />
      <HudKpi k={maeMode ? "回测 MAE" : "回测准确率"} icon="target" kind="gauge" v={cur ? (maeMode ? cur.mae : cur.accuracy * 100) : null} n={1} unit={maeMode ? (cur?.target?.unit || "") : "%"}
        pct={cur ? cur.accuracy * 100 : 0} ringColor="var(--hud-ai)" sub={<button className="hud-btn ghost sm" onClick={()=>setMaeMode(v=>!v)}>{maeMode ? "切换回准确率" : "切换到 MAE"}</button>} />
      <HudKpi k="平均绝对百分比误差" icon="activity" v={cur ? cur.mape * 100 : null} n={1} unit="%" sub={cur?.model?.name || 'MAPE'} />
      <HudKpi k="各厂平均准确率" icon="factory" v={accAvg != null ? accAvg * 100 : null} n={1} unit="%"
        sub={acc ? `${acc.length} 座厂 · ${accKey ? nm : '三项指标综合'}` : '计算中…'} />
    </HudKpis>

    <div className="grid ai-fill" style={{ gridTemplateColumns: 'minmax(0,1fr) 440px' }}>
      <HudPanel ai title={<>{cur?.target?.name || nm} · 未来24小时预测<EngineBadge suffix="预测模型" /></>}
        ext={cur ? <><span>近72小时实际 + 未来24小时预测（阴影为 80% 区间）</span><HudTag c="green">MAPE <span className="num">{(cur.mape * 100).toFixed(1)}%</span></HudTag></> : <PageAbility nav2="预测优化" />}>
        <div className="ai-toolrow">
          <span className="lbl">厂站</span><PlantSeg plants={plants} pid={pid} setPid={setPid} />
          <span className="lbl">预测对象</span><Seg value={target} onChange={setTarget} items={TARGETS} />
        </div>
        <div style={{ flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column' }}>
          {err[target] ? <div className="hud-empty">{err[target]}</div> : !cur ? <div className="hud-empty">{plant ? '模型计算中…' : '加载中…'}</div> : !cur.forecast?.length ? <div className="hud-empty">暂无预测结果</div> : <ForecastChart r={cur} />}
        </div>
      </HudPanel>
      <HudPanel ai title="AI 预测结论与建议" icon="bot" bodyStyle={{ display: 'flex', flexDirection: 'column', overflow: 'auto', minHeight: 0 }} ext={cur && <button className="hud-btn ghost sm" onClick={()=>setShowCases(true)}>模型版本与案例</button>}>
        {!cur ? <div className="hud-empty">{err[target] || '计算中…'}</div> : <>
          {cur.model?.name && <div className="ck-note" style={{ marginBottom: 8 }}>预测模型：{cur.model.name}</div>}
          <Verdict title={`AI 预测 · ${plant?.shortName || plant?.name || ''} ${nm}`} conclusion={cur.conclusion} basis={cur.basis}
            confidence={cur.accuracy} confLabel="回测准确率" advice={cur.advice}
            draftNote={cur.advice?.some(a => a.includes('下发') || a.includes('工单')) ? '控制下发与工单均需人工确认，AI 只给出建议' : null}
            extra={<HudDeepLink inline to="/biz/order/workorders" params={{ plantId: pid }}>工艺调整 · 去业务系统办理</HudDeepLink>} />
        </>}
        {extended && <div className="p5c-list"><b>出水提前量 / 溢流风险 / 设备寿命</b>{extended.effluent?.map(x=><div key={x.code}><span>{x.name} · 提前 {x.leadHours}h</span><span>MAE {x.mae ?? '--'} · 命中 {x.hitRate == null ? '--' : Math.round(x.hitRate*100)+'%'}</span></div>)}{extended.overflowRisks?.map(x=><div key={x.id}><span>风险点 {x.code} · {x.river}</span><span>{x.status} · {x.reason}</span></div>)}{extended.equipmentRul?.map(x=><div key={x.id}><span>{x.name} · 剩余寿命 {x.remainYears} 年</span><span>健康 {x.health}% · {x.status}</span></div>)}<small>{extended.caliberNote || '演示口径，非考核'}</small></div>}
      </HudPanel>
    </div>

    <div className="grid ai-fill" style={{ gridTemplateColumns: 'repeat(3,minmax(0,1fr)) 440px' }}>
      {BT.map(([k, n]) => <HudPanel key={k} title={`${n}回测`} icon="chart"
        ext={res[k] && <span>准确率 <b className="num" style={{ color: accC(res[k].accuracy) }}>{(res[k].accuracy * 100).toFixed(1)}%</b></span>}>
        {err[k] ? <div className="hud-empty">{err[k]}</div> : res[k] ? (res[k].backtest?.length ? <BacktestChart r={res[k]} /> : <div className="hud-empty">暂无回测数据</div>) : <div className="hud-empty">计算中…</div>}
      </HudPanel>)}
      <HudPanel title="各厂预测准确率（回测72h）" icon="factory" ext={<span><b className="num">{acc?.length || 0}</b> 座厂 · 点击切换</span>}>
        {!acc ? <div className="hud-empty">计算中…</div> : !acc.length ? <div className="hud-empty">暂无回测数据</div> :
          <table className="ai-acc"><thead><tr><th>厂站</th><th>进水水量</th><th>出水COD</th><th>电耗</th></tr></thead>
            <tbody>{acc.map(r => <tr key={r.plantId} className={r.plantId === pid ? 'on' : ''} onClick={() => setPid(r.plantId)}><td>{r.name}</td>
              {['inflow', 'cod_out', 'power'].map(k => <td key={k} className="num" style={{ color: accC(r[k]) }}>{fmt(r[k] * 100, 1)}%</td>)}</tr>)}</tbody></table>}
      </HudPanel>
    </div>
    <ScenarioMatrix context={context} plantId={pid} plantName={plant?.name || plant?.shortName} forecasts={res} />
  </div>{showCases&&<P5Overlay onClose={()=>setShowCases(false)}><P5Agent /></P5Overlay>}</>
}

function ForecastChart({ r }) {
  const opt = useMemo(() => {
    const hx = r.history.map(p => p[0]), fx = r.forecast.map(p => p.t)
    const x = [...hx, ...fx], nH = hx.length
    const pad = n => Array(n).fill(null)
    const lo = [...pad(nH), ...r.forecast.map(p => p.lo)], band = [...pad(nH), ...r.forecast.map(p => +(p.hi - p.lo).toFixed(3))]
    const fc = [...pad(nH - 1), r.history[nH - 1]?.[1], ...r.forecast.map(p => p.yhat)]
    return {
      grid: { left: 60, right: 44, top: 44, bottom: 26 }, legend: { ...LEG, top: 0, right: 10, data: ['实际', '预测', '80% 区间'] },
      tooltip: { trigger: 'axis' },
      xAxis: { type: 'category', data: x, boundaryGap: false, axisLabel: { interval: 11, formatter: v => v.slice(6) } },
      yAxis: { type: 'value', scale: true, name: r.target.unit },
      series: [
        { name: '实际', type: 'line', showSymbol: false, smooth: true, data: [...r.history.map(p => p[1]), ...pad(fx.length)], lineStyle: { width: 2, color: C.primary },
          itemStyle: { color: C.primary }, areaStyle: { color: areaGrad('56,189,248', 0.25) },
          markLine: { symbol: 'none', silent: true, data: [{ xAxis: hx[nH - 1], lineStyle: { color: C.aqua, type: 'solid', width: 1 }, label: { formatter: '数据截至', color: C.aqua, position: 'insideStartBottom', distance: 6 } },
            ...(r.target.limit ? [{ yAxis: r.target.limit, lineStyle: { color: C.danger, type: 'dashed' }, label: { formatter: `限值 ${r.target.limit}`, color: '#fca5a5', position: 'insideEndTop' } },
              { yAxis: +(r.target.limit * 0.8).toFixed(3), lineStyle: { color: C.warn, type: 'dotted' }, label: { formatter: '预警 80%', color: C.warn, position: 'insideEndTop' } }] : [])] } },
        { name: '80% 区间', type: 'line', stack: 'band', data: lo, lineStyle: { opacity: 0 }, showSymbol: false, tooltip: { show: false } },
        { name: '80% 区间', type: 'line', stack: 'band', data: band, lineStyle: { opacity: 0 }, showSymbol: false, itemStyle: { color: C.ai }, areaStyle: { color: 'rgba(167,139,250,.2)' }, tooltip: { show: false } },
        { name: '预测', type: 'line', smooth: true, showSymbol: false, data: fc, lineStyle: { width: 2, type: 'dashed', color: C.ai }, itemStyle: { color: C.ai },
          markPoint: { symbolSize: 44, label: { fontSize: 10 }, itemStyle: { color: C.orange }, data: [{ type: 'max', name: '峰值' }] } },
      ],
    }
  }, [r])
  return <HudChart option={opt} />
}

function BacktestChart({ r }) {
  const opt = useMemo(() => ({
    grid: { left: 50, right: 12, top: 26, bottom: 22 }, legend: { ...LEG, top: 0, right: 6, data: ['实际', '预测'] }, tooltip: { trigger: 'axis' },
    xAxis: { type: 'category', data: r.backtest.map(p => p.t), boundaryGap: false, axisLabel: { interval: 23, formatter: v => v.slice(0, 5) } },
    yAxis: { type: 'value', scale: true, splitNumber: 3 },
    series: [
      { name: '实际', type: 'line', showSymbol: false, smooth: true, data: r.backtest.map(p => p.actual), lineStyle: { width: 1.5, color: C.primary }, itemStyle: { color: C.primary } },
      { name: '预测', type: 'line', showSymbol: false, smooth: true, data: r.backtest.map(p => p.pred), lineStyle: { width: 1.5, type: 'dashed', color: C.ai }, itemStyle: { color: C.ai } },
    ],
  }), [r])
  return <HudChart option={opt} />
}
