import React, { useEffect, useMemo, useState } from 'react'
import { api } from '../../api'
import { fmt } from '../../components/ui'
import { HudChart, HudDeepLink, HudKpi, HudKpis, HudPanel, HudTag, Icon } from '../../components/hud'
import { aiApi } from './api'
import { P5Agent, P5Overlay } from './P5Catalog'
import ScenarioMatrix from './pro/Predict'
import { useEntityContext } from './pro/Ask'
import { C, EngineBadge, LEG, PageAbility, PlantSeg, Seg, Verdict, areaGrad, usePlantPick } from './common'
import './ai.css'

// T23 · D AI 研判范式：顶部 KPI + 中央预测曲线（实际 + 预测 + 80% 区间）+ 右栏 AI 预测结论 + 底部回测与各厂准确率
// 本页只读：控制下发 / 工单均需人工到业务系统确认，AI 只给建议
const TARGETS = [['inflow', '进水水量'], ['cod_out', '出水COD'], ['tn_out', '出水总氮'], ['nh3_out', '出水氨氮'], ['tp_out', '出水总磷'], ['power', '电耗']]
const WINDOWS = [['24h', '近24h+预测'], ['72h', '近72h+预测'], ['7d', '近7d+预测']]
const BT = [['inflow', '进水水量'], ['cod_out', '出水COD'], ['power', '电耗']]
const accC = v => v == null || !Number.isFinite(v) ? 'var(--hud-t3)' : v >= 0.9 ? 'var(--hud-ok)' : v >= 0.85 ? 'var(--hud-primary)' : 'var(--hud-warn)'

const csvCell = v => {
  const s = v == null || v === '' || (typeof v === 'number' && !Number.isFinite(v)) ? '--' : String(v)
  return /[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
}

function downloadPredictCsv(headers, rows, prefix) {
  const lines = [headers.map(csvCell).join(','), ...rows.map(r => r.map(csvCell).join(','))]
  const blob = new Blob(['\uFEFF' + lines.join('\n')], { type: 'text/csv;charset=utf-8' })
  const a = document.createElement('a')
  a.href = URL.createObjectURL(blob)
  a.download = `${prefix}_${new Date().toISOString().slice(0, 10)}.csv`
  a.click()
  setTimeout(() => URL.revokeObjectURL(a.href), 1000)
}

export default function Predict() {
  const context = useEntityContext()
  const { plants, pid, setPid, plant } = usePlantPick()
  const [target, setTarget] = useState('inflow')
  const [win, setWin] = useState('72h')
  const [res, setRes] = useState({})
  const [err, setErr] = useState({})
  const [series7d, setSeries7d] = useState({})
  const [acc, setAcc] = useState(null)
  const [extended, setExtended] = useState(null)
  const [extendedDone, setExtendedDone] = useState(false)
  const [maeMode, setMaeMode] = useState(false)
  const [showCases, setShowCases] = useState(false)

  useEffect(() => {
    let active = true
    aiApi.predictAccuracy().then(rows => { if (active) setAcc(rows) }).catch(() => { if (active) setAcc([]) })
    return () => { active = false }
  }, [])

  // 厂站切换联动：带竞态取消保护，同步刷新扩展研判、24h预测与三项回测
  useEffect(() => {
    if (!pid) return
    let active = true
    setExtended(null)
    setExtendedDone(false)
    setRes({})
    setErr({})
    setSeries7d({})
    aiApi.predictExt(pid)
      .then(d => { if (active) { setExtended(d); setExtendedDone(true) } })
      .catch(() => { if (active) { setExtended(null); setExtendedDone(true) } })
    const want = [...new Set([target, ...BT.map(b => b[0])])]
    want.forEach(t => {
      aiApi.predict(pid, t)
        .then(r => { if (active) setRes(x => ({ ...x, [t]: r })) })
        .catch(e => { if (active) setErr(x => ({ ...x, [t]: e.message })) })
    })
    return () => { active = false }
    // eslint-disable-next-line
  }, [pid])

  // 切换预测目标时按需补拉预测数据
  useEffect(() => {
    if (!pid || res[target] || err[target]) return
    let active = true
    aiApi.predict(pid, target)
      .then(r => { if (active) setRes(x => ({ ...x, [target]: r })) })
      .catch(e => { if (active) setErr(x => ({ ...x, [target]: e.message })) })
    return () => { active = false }
    // eslint-disable-next-line
  }, [pid, target])

  // 选择 7d 窗口或 tp_out 兜底时，拉取 7 天历史实际序列
  useEffect(() => {
    if (!pid) return
    if (win !== '7d' && target !== 'tp_out') return
    const key = `${pid}:${target}`
    if (series7d[key]) return
    let active = true
    api.plantSeries(pid, [target], 168)
      .then(d => { if (active) setSeries7d(x => ({ ...x, [key]: d?.[target] || [] })) })
      .catch(() => { if (active) setSeries7d(x => ({ ...x, [key]: [] })) })
    return () => { active = false }
    // eslint-disable-next-line
  }, [pid, target, win])

  // 若后端暂未在 /ai/predict/:plantId 开放 tp_out，则无缝衔接 /wwtp/predict/ext 中的出水总磷 24h 预测
  const cur = useMemo(() => {
    const direct = res[target]
    const raw7d = series7d[`${pid}:${target}`]
    if (direct) {
      if (win === '24h') return { ...direct, history: (direct.history || []).slice(-24) }
      if (win === '7d' && raw7d?.length > (direct.history?.length || 0)) {
        const prefixLen = Math.max(0, raw7d.length - (direct.history?.length || 0))
        return { ...direct, history: [...raw7d.slice(0, prefixLen), ...(direct.history || [])] }
      }
      return direct
    }
    if (target === 'tp_out' && extended?.effluent?.length) {
      const tp = extended.effluent.find(x => x.code === 'tp_out')
      if (tp?.forecast?.length) {
        const hist = raw7d?.length ? (win === '24h' ? raw7d.slice(-24) : win === '7d' ? raw7d : raw7d.slice(-72)) : []
        const avg = tp.forecast.reduce((s, p) => s + p.yhat, 0) / tp.forecast.length
        const pk = tp.forecast.reduce((a, p) => p.yhat > a.yhat ? p : a, tp.forecast[0])
        const ratio = tp.limit > 0 ? pk.yhat / tp.limit : 0
        return {
          plant: extended.plant,
          target: { code: 'tp_out', name: '出水总磷预测', metric: '出水总磷', unit: 'mg/L', limit: tp.limit },
          history: hist,
          forecast: tp.forecast,
          backtest: [],
          mape: tp.mape ?? 0,
          accuracy: tp.accuracy ?? 0,
          mae: tp.mae,
          model: { name: '出水水质软测量模型' },
          conclusion: `预计未来24小时${plant?.shortName || plant?.name || ''}出水总磷均值 ${avg.toFixed(2)} mg/L，峰值 ${pk.yhat.toFixed(2)} mg/L（${pk.t}），为限值 ${tp.limit} 的 ${Math.round(ratio * 100)}%`,
          basis: [
            `算法：${tp.method || '季节性朴素法'}（来源于水质提前量模型）`,
            `回测：近 72 小时 MAE ${tp.mae ?? '--'} mg/L，达标命中率 ${tp.hitRate != null ? Math.round(tp.hitRate * 100) + '%' : '--'}`,
            `排放限值 ${tp.limit} mg/L，预警线为限值 80%`,
          ],
          advice: ratio >= 1
            ? ['预测逼近或超标：核查除磷药剂（PAC）投加量并复核在线总磷仪', '生成工艺调整工单草稿（需人工确认）']
            : ratio >= 0.8
              ? [`进入预警区间：${pk.t} 前适当提高 PAC 投加并关注二沉池出水 SS`]
              : ['预测达标且有余量：可在保证总磷稳定达标前提下协同优化 PAC 药耗'],
        }
      }
    }
    return null
  }, [res, target, win, series7d, pid, extended, plant])

  const curMae = useMemo(() => {
    if (cur?.mae != null && Number.isFinite(cur.mae)) return cur.mae
    const extHit = extended?.effluent?.find(x => x.code === target)
    if (extHit?.mae != null && Number.isFinite(extHit.mae)) return extHit.mae
    const bt = cur?.backtest
    if (!bt?.length) return null
    return bt.reduce((s, p) => s + Math.abs((p.actual ?? 0) - (p.pred ?? 0)), 0) / bt.length
  }, [cur, extended, target])

  const peak = useMemo(() => cur?.forecast?.length ? cur.forecast.reduce((a, p) => p.yhat > a.yhat ? p : a, cur.forecast[0]) : null, [cur])
  const lim = cur?.target?.limit
  const limPct = peak && lim ? peak.yhat / lim * 100 : null
  const accKey = BT.some(b => b[0] === target) ? target : null
  const accAvg = useMemo(() => {
    if (!acc?.length) return null
    const vals = acc.map(r => {
      if (accKey) return r[accKey]
      const ks = ['inflow', 'cod_out', 'power'].map(k => r[k]).filter(Number.isFinite)
      return ks.length ? ks.reduce((a, b) => a + b, 0) / ks.length : null
    }).filter(Number.isFinite)
    return vals.length ? vals.reduce((a, b) => a + b, 0) / vals.length : null
  }, [acc, accKey])
  const nm = TARGETS.find(t => t[0] === target)?.[1]
  const curErr = cur ? '' : (target === 'tp_out' && !extendedDone ? '' : err[target])
  const winDesc = win === '24h' ? '近24小时实际 + 未来24小时预测' : win === '7d' ? '近7天实际 + 未来24小时预测' : '近72小时实际 + 未来24小时预测'
  const plantLabel = plant?.shortName || plant?.name || cur?.plant?.name || '--'
  const unitLabel = cur?.target?.unit || '--'
  const hasSeriesData = Boolean(cur && (cur.forecast?.length || cur.history?.length || cur.backtest?.length))

  const exportSeriesCsv = () => {
    if (!hasSeriesData) return
    const headers = ['厂站', '预测对象', '指标单位', '时间点', '序列类型', '实测值', '预测值', '80%置信区间下界', '80%置信区间上界', '实测与预测绝对偏差', '排放限值']
    const rows = []
    ;(cur.backtest || []).forEach(p => {
      const diff = p.actual != null && p.pred != null && Number.isFinite(p.actual) && Number.isFinite(p.pred)
        ? +Math.abs(p.actual - p.pred).toFixed(4) : null
      rows.push([plantLabel, nm, unitLabel, p.t, '72h回测对比', p.actual, p.pred, null, null, diff, lim])
    })
    ;(cur.history || []).forEach(p => {
      rows.push([plantLabel, nm, unitLabel, p[0], '历史实测', p[1], null, null, null, null, lim])
    })
    ;(cur.forecast || []).forEach(p => {
      rows.push([plantLabel, nm, unitLabel, p.t, '未来24h预测', null, p.yhat, p.lo, p.hi, null, lim])
    })
    downloadPredictCsv(headers, rows, `AI预测序列与实测对比_${plantLabel}_${nm}`)
  }

  const exportAdviceCsv = () => {
    if (!cur) return
    const headers = ['厂站', '预测对象', '预测模型', '时间视窗', '预测峰值', '峰值时刻', '单位', '排放限值', '峰值占限值(%)', '回测准确率(%)', 'MAPE(%)', 'MAE', '研判结论', '研判依据', '优化建议条目', '扩展风险与余寿摘要', '复核口径']
    const extNotes = [
      ...(extended?.effluent || []).map(x => `${x.name}提前${x.leadHours ?? '--'}h(MAE ${x.mae ?? '--'})`),
      ...(extended?.overflowRisks || []).map(x => `溢流风险${x.code || ''}(${x.river || '--'}:${x.status || '--'})`),
      ...(extended?.equipmentRul || []).slice(0, 4).map(x => `${x.name}余寿${x.remainYears ?? '--'}年/健康${x.health ?? '--'}%`),
    ]
    const extSummary = extNotes.length ? extNotes.join('；') : null
    const basisTxt = cur.basis?.length ? cur.basis.join('；') : null
    const adviceList = cur.advice?.length ? cur.advice : [null]
    const rows = adviceList.map(adv => [
      plantLabel,
      nm,
      cur.model?.name,
      winDesc,
      peak?.yhat != null && Number.isFinite(peak.yhat) ? +peak.yhat.toFixed(3) : null,
      peak?.t,
      unitLabel,
      lim,
      limPct != null && Number.isFinite(limPct) ? +limPct.toFixed(1) : null,
      cur.accuracy != null && Number.isFinite(cur.accuracy) ? +(cur.accuracy * 100).toFixed(1) : null,
      cur.mape != null && Number.isFinite(cur.mape) ? +(cur.mape * 100).toFixed(1) : null,
      curMae != null && Number.isFinite(curMae) ? +curMae.toFixed(3) : null,
      cur.conclusion,
      basisTxt,
      adv,
      extSummary,
      '控制下发与工单均需人工确认，AI 只给建议',
    ])
    downloadPredictCsv(headers, rows, `AI预测优化建议台账_${plantLabel}_${nm}`)
  }

  return <><div className="grid ai-stage ai-pro-page" style={{ gridTemplateRows: 'auto minmax(0,1.15fr) minmax(0,0.7fr) minmax(0,0.85fr)' }}>
    <HudKpis>
      <HudKpi k="未来24h预测峰值" icon="trendUp" v={peak?.yhat} n={peak?.yhat > 100 ? 0 : peak?.yhat > 10 ? 1 : 2} unit={cur?.target?.unit}
        sub={peak ? `${nm} · 峰值时刻 ${peak.t}` : (curErr || '模型计算中…')} />
      <HudKpi k="峰值占排放限值" icon="shield" v={limPct ?? (cur && !lim ? '不涉及' : null)} n={1} unit={limPct != null ? '%' : ''}
        sub={!cur ? '--' : lim ? `限值 ${lim} ${cur.target.unit || ''} · 80% 为预警线` : '该指标无排放限值'}
        glow={limPct >= 100 ? 'danger' : limPct >= 80 ? 'warn' : undefined}
        color={limPct >= 100 ? 'var(--hud-danger)' : limPct >= 80 ? 'var(--hud-warn)' : undefined} />
      <HudKpi k={maeMode ? '回测 MAE' : '回测准确率'} icon="target" kind="gauge"
        v={cur ? (maeMode ? curMae : cur.accuracy * 100) : null}
        n={maeMode ? (curMae != null && curMae < 10 ? 2 : 1) : 1}
        unit={maeMode ? (cur?.target?.unit || '') : '%'}
        pct={cur ? cur.accuracy * 100 : 0} ringColor="var(--hud-ai)"
        sub={<button type="button" className="hud-btn ghost sm ai-mae-btn" onClick={() => setMaeMode(v => !v)}>{maeMode ? '切换回准确率' : '切换到 MAE'}</button>} />
      <HudKpi k="平均绝对百分比误差" icon="activity" v={cur ? cur.mape * 100 : null} n={1} unit="%" sub={cur?.model?.name || 'MAPE'} />
      <HudKpi k="各厂平均准确率" icon="factory" v={accAvg != null ? accAvg * 100 : null} n={1} unit="%"
        sub={acc ? `${acc.length} 座厂 · ${accKey ? nm : '三项指标综合'}` : '计算中…'} />
    </HudKpis>

    <div className="grid ai-fill" style={{ gridTemplateColumns: 'minmax(0,1fr) 440px' }}>
      <HudPanel ai title={<>{cur?.target?.name || nm} · 未来24小时预测<EngineBadge suffix="预测模型" /></>}
        ext={<div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
          {cur ? <><span>{winDesc}（阴影为 80% 区间）</span><HudTag c="green">MAPE <span className="num">{(cur.mape * 100).toFixed(1)}%</span></HudTag></> : <PageAbility nav2="预测优化" />}
          <button type="button" className="hud-btn ghost sm" disabled={!hasSeriesData}
            title={hasSeriesData ? '导出未来预测序列、80%置信区间与实测对比（UTF-8 CSV）' : '暂无预测序列数据可导出'}
            onClick={exportSeriesCsv}><Icon n="file" s={12} />导出预测序列 CSV</button>
        </div>}>
        <div className="ai-toolrow">
          <span className="lbl">厂站</span><PlantSeg plants={plants} pid={pid} setPid={setPid} />
          <span className="lbl">预测对象</span><Seg value={target} onChange={setTarget} items={TARGETS} />
          <span className="lbl">时间视窗</span><Seg value={win} onChange={setWin} items={WINDOWS} />
        </div>
        <div style={{ flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column' }}>
          {curErr ? <div className="hud-empty">{curErr}</div> : !cur ? <div className="hud-empty">{plant ? '模型计算中…' : '加载中…'}</div> : !cur.forecast?.length ? <div className="hud-empty">暂无预测结果</div> : <ForecastChart r={cur} win={win} />}
        </div>
      </HudPanel>
      <HudPanel ai title="AI 预测结论与建议" icon="bot" bodyStyle={{ display: 'flex', flexDirection: 'column', overflow: 'auto', minHeight: 0 }}
        ext={<div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
          <button type="button" className="hud-btn ghost sm" disabled={!cur}
            title={cur ? '导出优化建议台账（UTF-8 CSV）' : '等待预测计算完成后可导出'}
            onClick={exportAdviceCsv}><Icon n="file" s={12} />导出建议台账 CSV</button>
          {cur && <button className="hud-btn ghost sm" onClick={() => setShowCases(true)}>模型版本与案例</button>}
        </div>}>
        {!cur ? <div className="hud-empty">{curErr || '计算中…'}</div> : <>
          {cur.model?.name && <div className="ck-note" style={{ marginBottom: 8 }}>预测模型：{cur.model.name}</div>}
          <Verdict title={`AI 预测 · ${plant?.shortName || plant?.name || ''} ${nm}`} conclusion={cur.conclusion} basis={cur.basis}
            confidence={cur.accuracy} confLabel="回测准确率" advice={cur.advice}
            draftNote={cur.advice?.some(a => a.includes('下发') || a.includes('工单')) ? '控制下发与工单均需人工确认，AI 只给出建议' : null}
            extra={<HudDeepLink inline to="/biz/order/workorders" params={{ plantId: pid }}>工艺调整 · 去业务系统办理</HudDeepLink>} />
        </>}
        {extended && <div className="ai-pred-ext">
          <div className="ai-pred-exth"><b>出水提前量 / 溢流风险 / 设备寿命</b><HudTag c="gray">只读参考</HudTag></div>
          {extended.effluent?.map(x => <div className="ai-pred-extr" key={x.code}><span>{x.name} · 提前 <b className="num">{x.leadHours}h</b></span><span className="num">MAE {x.mae ?? '--'} · 命中 {x.hitRate == null ? '--' : Math.round(x.hitRate * 100) + '%'}</span></div>)}
          {extended.overflowRisks?.map(x => <div className="ai-pred-extr warn" key={x.id}><span>风险点 {x.code} · {x.river}</span><span>{x.status} · {x.reason}</span></div>)}
          {extended.equipmentRul?.slice(0, 4).map(x => <div className="ai-pred-extr" key={x.id}><span>{x.name} · 余寿 <b className="num">{x.remainYears}</b> 年</span><span className="num">健康 {x.health}% · {x.status}</span></div>)}
          <small>{extended.caliberNote || '演示口径，非考核'}</small>
        </div>}
      </HudPanel>
    </div>

    <div className="grid ai-fill" style={{ gridTemplateColumns: 'repeat(3,minmax(0,1fr)) 440px' }}>
      {BT.map(([k, n]) => <HudPanel key={k} title={`${n}回测`} icon="chart"
        ext={res[k] && <span>准确率 <b className="num" style={{ color: accC(res[k].accuracy) }}>{(res[k].accuracy * 100).toFixed(1)}%</b></span>}>
        {err[k] ? <div className="hud-empty">{err[k]}</div> : res[k] ? (res[k].backtest?.length ? <BacktestChart r={res[k]} /> : <div className="hud-empty">暂无回测数据</div>) : <div className="hud-empty">计算中…</div>}
      </HudPanel>)}
      <HudPanel title="各厂预测准确率（回测72h）" icon="factory" bodyStyle={{ padding: '6px 12px' }} ext={<span><b className="num">{acc?.length || 0}</b> 座厂 · 点击切换</span>}>
        {!acc ? <div className="hud-empty">计算中…</div> : !acc.length ? <div className="hud-empty">暂无回测数据</div> :
          <table className="ai-acc"><thead><tr><th>厂站</th>
            {BT.map(([k, label]) => <th key={k} className={target === k ? 'on-col click' : 'click'} onClick={() => setTarget(k)} title={`切换预测对象：${label}`}>{label}</th>)}
          </tr></thead>
          <tbody>{acc.map(r => <tr key={r.plantId} className={r.plantId === pid ? 'on' : ''} onClick={() => setPid(r.plantId)}><td>{r.name}</td>
            {['inflow', 'cod_out', 'power'].map(k => <td key={k} className={'num' + (target === k ? ' on-col' : '')} style={{ color: accC(r[k]) }}>{r[k] != null && Number.isFinite(r[k]) ? `${fmt(r[k] * 100, 1)}%` : '--'}</td>)}</tr>)}</tbody></table>}
      </HudPanel>
    </div>
    <ScenarioMatrix context={context} plantId={pid} plantName={plant?.name || plant?.shortName} forecasts={res} />
  </div>{showCases && <P5Overlay onClose={() => setShowCases(false)}><P5Agent /></P5Overlay>}</>
}

function ForecastChart({ r, win }) {
  const opt = useMemo(() => {
    const hx = (r.history || []).map(p => p[0]), fx = (r.forecast || []).map(p => p.t)
    const x = [...hx, ...fx], nH = hx.length
    const pad = n => Array(n).fill(null)
    const lo = [...pad(nH), ...r.forecast.map(p => p.lo)]
    const band = [...pad(nH), ...r.forecast.map(p => +(p.hi - p.lo).toFixed(3))]
    const fc = nH > 0
      ? [...pad(nH - 1), r.history[nH - 1]?.[1], ...r.forecast.map(p => p.yhat)]
      : r.forecast.map(p => p.yhat)
    const xInterval = win === '7d' ? 23 : win === '24h' ? 5 : 11
    const markLines = [
      ...(nH > 0 ? [{
        xAxis: hx[nH - 1],
        lineStyle: { color: C.aqua, type: 'solid', width: 1.5 },
        label: { formatter: '数据截至', color: '#5eead4', fontSize: 10.5, backgroundColor: 'rgba(4,16,37,.82)', padding: [2, 5], borderRadius: 3, position: 'insideStartTop', distance: 6 },
      }] : []),
      ...(r.target.limit ? [
        {
          yAxis: r.target.limit,
          lineStyle: { color: C.danger, type: 'dashed', width: 1.5 },
          label: { formatter: `限值 ${r.target.limit}`, color: '#fecaca', fontSize: 10.5, backgroundColor: 'rgba(69,10,10,.72)', padding: [2, 5], borderRadius: 3, position: 'insideEndTop' },
        },
        {
          yAxis: +(r.target.limit * 0.8).toFixed(3),
          lineStyle: { color: C.warn, type: 'dotted', width: 1.3 },
          label: { formatter: '预警 80%', color: '#fde68a', fontSize: 10.5, backgroundColor: 'rgba(66,38,8,.72)', padding: [2, 5], borderRadius: 3, position: 'insideEndBottom' },
        },
      ] : []),
    ]
    return {
      animation: false,
      grid: { left: 10, right: 20, top: 44, bottom: 6, containLabel: true },
      legend: { ...LEG, top: 2, right: 8, itemGap: 14, textStyle: { color: '#b7d7f5', fontSize: 11.5 }, data: ['实际', '预测', '80% 区间'] },
      tooltip: { trigger: 'axis', confine: true },
      xAxis: {
        type: 'category',
        data: x,
        boundaryGap: false,
        axisLine: { lineStyle: { color: 'rgba(125,211,252,.28)' } },
        axisLabel: {
          color: '#9ec5e6',
          fontSize: 11,
          interval: xInterval,
          hideOverlap: true,
          formatter: v => (v.slice(6, 8) === '00' ? v.slice(0, 5) : v.slice(6)),
        },
      },
      yAxis: {
        type: 'value',
        scale: true,
        name: r.target.unit || '',
        nameGap: 10,
        nameTextStyle: { color: '#9ec5e6', fontSize: 11, align: 'left' },
        axisLabel: { color: '#9ec5e6', fontSize: 11 },
        splitLine: { lineStyle: { color: 'rgba(148,195,240,.10)', type: 'dashed' } },
      },
      series: [
        {
          name: '实际',
          type: 'line',
          showSymbol: false,
          smooth: true,
          data: [...(r.history || []).map(p => p[1]), ...pad(fx.length)],
          lineStyle: { width: 2, color: C.primary },
          itemStyle: { color: C.primary },
          areaStyle: { color: areaGrad('56,189,248', 0.24) },
          markLine: markLines.length ? { symbol: 'none', silent: true, animation: false, data: markLines } : undefined,
        },
        { name: '80% 区间', type: 'line', stack: 'band', data: lo, lineStyle: { opacity: 0 }, showSymbol: false, tooltip: { show: false } },
        { name: '80% 区间', type: 'line', stack: 'band', data: band, lineStyle: { opacity: 0 }, showSymbol: false, itemStyle: { color: C.ai }, areaStyle: { color: 'rgba(167,139,250,.24)' }, tooltip: { show: false } },
        {
          name: '预测',
          type: 'line',
          smooth: true,
          showSymbol: false,
          data: fc,
          lineStyle: { width: 2.2, type: 'dashed', color: '#c4b5fd' },
          itemStyle: { color: '#c4b5fd' },
          markPoint: {
            symbolSize: 38,
            label: { fontSize: 10, color: '#fff', fontWeight: 600 },
            itemStyle: { color: C.orange, borderColor: 'rgba(255,255,255,.75)', borderWidth: 1 },
            data: [{ type: 'max', name: '峰值' }],
          },
        },
      ],
    }
  }, [r, win])
  return <HudChart option={opt} />
}

function BacktestChart({ r }) {
  const opt = useMemo(() => ({
    animation: false,
    grid: { left: 8, right: 12, top: 26, bottom: 4, containLabel: true },
    legend: { ...LEG, top: 0, right: 6, itemGap: 12, textStyle: { color: '#b7d7f5', fontSize: 10.5 }, data: ['实际', '预测'] },
    tooltip: { trigger: 'axis', confine: true },
    xAxis: {
      type: 'category',
      data: r.backtest.map(p => p.t),
      boundaryGap: false,
      axisLine: { lineStyle: { color: 'rgba(125,211,252,.24)' } },
      axisLabel: { color: '#9ec5e6', fontSize: 10, interval: 23, hideOverlap: true, formatter: v => v.slice(0, 5) },
    },
    yAxis: {
      type: 'value',
      scale: true,
      splitNumber: 3,
      axisLabel: { color: '#9ec5e6', fontSize: 10 },
      splitLine: { lineStyle: { color: 'rgba(148,195,240,.10)', type: 'dashed' } },
    },
    series: [
      { name: '实际', type: 'line', showSymbol: false, smooth: true, data: r.backtest.map(p => p.actual), lineStyle: { width: 1.6, color: C.primary }, itemStyle: { color: C.primary } },
      { name: '预测', type: 'line', showSymbol: false, smooth: true, data: r.backtest.map(p => p.pred), lineStyle: { width: 1.6, type: 'dashed', color: '#c4b5fd' }, itemStyle: { color: '#c4b5fd' } },
    ],
  }), [r])
  return <HudChart option={opt} />
}
