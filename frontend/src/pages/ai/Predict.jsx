import React, { useEffect, useMemo, useState } from 'react'
import { Chart, Panel, Tag } from '../../components/ui'
import { aiApi } from './api'
import { EngineBadge, LEG, PageAbility, PlantSeg, Seg, Verdict, usePlantPick } from './common'
import './ai.css'

const TARGETS = [['inflow', '进水水量'], ['cod_out', '出水COD'], ['tn_out', '出水总氮'], ['nh3_out', '出水氨氮'], ['power', '电耗']]
const BT = [['inflow', '进水水量'], ['cod_out', '出水COD'], ['power', '电耗']]

export default function Predict() {
  const { plants, pid, setPid, plant } = usePlantPick()
  const [target, setTarget] = useState('inflow')
  const [res, setRes] = useState({})
  const [err, setErr] = useState({})
  const [acc, setAcc] = useState(null)

  useEffect(() => { aiApi.predictAccuracy().then(setAcc).catch(() => setAcc([])) }, [])
  useEffect(() => {
    if (!pid) return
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
  return <div className="grid" style={{ gridTemplateRows: '52px minmax(0,1fr) 290px' }}>
    <div className="ai-topbar">
      <span className="lbl">厂站</span><PlantSeg plants={plants} pid={pid} setPid={setPid} />
      <span className="lbl" style={{ marginLeft: 12 }}>预测对象</span><Seg value={target} onChange={setTarget} items={TARGETS} />
      <span className="sp" /><PageAbility nav2="预测优化" />
    </div>
    <div className="grid" style={{ gridTemplateColumns: 'minmax(0,1fr) 460px', minHeight: 0 }}>
      <Panel title={<>{cur?.target?.name || '预测'} · 未来24小时<EngineBadge suffix="预测模型" /></>}
        ext={cur && <><span>近72小时实际 + 未来24小时预测（阴影为 80% 区间）</span><Tag c="green">MAPE {(cur.mape * 100).toFixed(1)}%</Tag></>}>
        {err[target] ? <div className="empty">{err[target]}</div> : !cur ? <div className="loading">{plant ? '模型计算中…' : '加载中…'}</div> : <ForecastChart r={cur} />}
      </Panel>
      <Panel title="AI 预测结论与优化建议" ext={cur && <span>{cur.model?.name}</span>}>
        {!cur ? <div className="loading">{err[target] || '计算中…'}</div> : <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
          <Verdict conclusion={cur.conclusion} basis={cur.basis} confidence={cur.accuracy} confLabel="回测准确率" advice={cur.advice}
            draftNote={cur.advice.some(a => a.includes('下发') || a.includes('工单')) ? '控制下发与工单均需人工确认，AI 只给出建议' : null} />
        </div>}
      </Panel>
    </div>
    <div className="grid" style={{ gridTemplateColumns: 'repeat(3,minmax(0,1fr)) 460px', minHeight: 0 }}>
      {BT.map(([k, n]) => <Panel key={k} title={`${n}回测`}
        ext={res[k] && <span>预测 vs 实际 · 准确率 <b className="ai-mape">{(res[k].accuracy * 100).toFixed(1)}%</b></span>}>
        {err[k] ? <div className="empty">{err[k]}</div> : res[k] ? <BacktestChart r={res[k]} /> : <div className="loading">计算中…</div>}
      </Panel>)}
      <Panel title="各厂预测准确率（回测72h）" ext={<span>{acc?.length || 0} 座厂</span>}>
        {!acc ? <div className="loading">计算中…</div> : <table className="tb ai-acc-tb"><thead><tr><th>厂站</th><th>进水水量</th><th>出水COD</th><th>电耗</th></tr></thead>
          <tbody>{acc.map(r => <tr key={r.plantId} className={r.plantId === pid ? 'sel' : ''} style={{ cursor: 'pointer' }} onClick={() => setPid(r.plantId)}><td>{r.name}</td>
            {['inflow', 'cod_out', 'power'].map(k => <td key={k}><span className="num" style={{ color: r[k] >= 0.9 ? 'var(--green)' : r[k] >= 0.85 ? 'var(--cyan)' : 'var(--yellow)' }}>{(r[k] * 100).toFixed(1)}%</span></td>)}</tr>)}</tbody></table>}
      </Panel>
    </div>
  </div>
}

function ForecastChart({ r }) {
  const opt = useMemo(() => {
    const hx = r.history.map(p => p[0]), fx = r.forecast.map(p => p.t)
    const x = [...hx, ...fx], nH = hx.length
    const pad = n => Array(n).fill(null)
    const lo = [...pad(nH), ...r.forecast.map(p => p.lo)], band = [...pad(nH), ...r.forecast.map(p => +(p.hi - p.lo).toFixed(3))]
    const fc = [...pad(nH - 1), r.history[nH - 1]?.[1], ...r.forecast.map(p => p.yhat)]
    return {
      grid: { left: 64, right: 30, top: 40, bottom: 30 }, legend: { ...LEG, top: 0, right: 10, data: ['实际', '预测', '80% 区间'] },
      tooltip: { trigger: 'axis' },
      xAxis: { type: 'category', data: x, boundaryGap: false, axisLabel: { interval: 11, formatter: v => v.slice(6) } },
      yAxis: { type: 'value', scale: true, name: r.target.unit, nameTextStyle: { color: '#7fb0dd' } },
      series: [
        { name: '实际', type: 'line', showSymbol: false, smooth: true, data: [...r.history.map(p => p[1]), ...pad(fx.length)], lineStyle: { width: 2, color: '#2fb4ff' },
          areaStyle: { color: { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: 'rgba(47,180,255,.25)' }, { offset: 1, color: 'rgba(47,180,255,0)' }] } },
          markLine: { symbol: 'none', silent: true, data: [{ xAxis: hx[nH - 1], lineStyle: { color: '#3ff2ff', type: 'solid', width: 1 }, label: { formatter: '数据截至', color: '#3ff2ff' } },
            ...(r.target.limit ? [{ yAxis: r.target.limit, lineStyle: { color: '#ff4d4f', type: 'dashed' }, label: { formatter: `限值 ${r.target.limit}`, color: '#ff7875', position: 'insideEndTop' } },
              { yAxis: +(r.target.limit * 0.8).toFixed(3), lineStyle: { color: '#ffc53d', type: 'dotted' }, label: { formatter: '预警 80%', color: '#ffc53d', position: 'insideEndTop' } }] : [])] } },
        { name: '80% 区间', type: 'line', stack: 'band', data: lo, lineStyle: { opacity: 0 }, showSymbol: false, tooltip: { show: false } },
        { name: '80% 区间', type: 'line', stack: 'band', data: band, lineStyle: { opacity: 0 }, showSymbol: false, areaStyle: { color: 'rgba(255,197,61,.18)' }, tooltip: { show: false } },
        { name: '预测', type: 'line', smooth: true, showSymbol: false, data: fc, lineStyle: { width: 2, type: 'dashed', color: '#ffc53d' },
          markPoint: { symbolSize: 44, label: { fontSize: 10 }, itemStyle: { color: '#ff8a3d' }, data: [{ type: 'max', name: '峰值' }] } },
      ],
    }
  }, [r])
  return <Chart option={opt} />
}

function BacktestChart({ r }) {
  const opt = useMemo(() => ({
    grid: { left: 54, right: 14, top: 28, bottom: 24 }, legend: { ...LEG, top: 0, right: 6, data: ['实际', '预测'] }, tooltip: { trigger: 'axis' },
    xAxis: { type: 'category', data: r.backtest.map(p => p.t), boundaryGap: false, axisLabel: { interval: 23, formatter: v => v.slice(0, 5) } },
    yAxis: { type: 'value', scale: true, splitNumber: 3 },
    series: [
      { name: '实际', type: 'line', showSymbol: false, smooth: true, data: r.backtest.map(p => p.actual), lineStyle: { width: 1.5, color: '#2fb4ff' } },
      { name: '预测', type: 'line', showSymbol: false, smooth: true, data: r.backtest.map(p => p.pred), lineStyle: { width: 1.5, type: 'dashed', color: '#ffc53d' } },
    ],
  }), [r])
  return <Chart option={opt} />
}
