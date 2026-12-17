import { T29supfChart as Chart } from '../t29supf-ui'
import React, { useEffect, useMemo, useState } from 'react'
import { Link } from 'react-router-dom'
import { fmt } from '../../../components/ui'
import { http } from '../../../api'
import { cleaningState, decodePumpQh, fitPumpCurve, normalizePumpQh, number, pumpInput } from './engineering'
import './professional.css'

export function CleaningCountdown({ tank, station, className = '' }) {
  const [now, setNow] = useState(() => new Date())
  useEffect(() => { const timer = window.setInterval(() => setNow(new Date()), 60000); return () => window.clearInterval(timer) }, [])
  const state = cleaningState(tank, station, now)
  return <div className={'sup-pro-clean ' + state.level + (className ? ' ' + className : '')} role="status">
    <div><b>水箱清洗周期</b><span>{station?.name || '请选择泵房'} · {state.cycle > 0 ? state.cycle + '天周期' : '周期待核验'}</span></div>
    <strong>{state.remaining == null ? '待接入' : state.remaining < 0 ? '逾期 ' + Math.abs(state.remaining) + ' 天' : state.remaining === 0 ? '今日到期' : '剩余 ' + state.remaining + ' 天'}</strong>
    <small>{state.due ? '下次清洗 ' + state.due : '暂无有效清洗日期'}{state.level === 'warn' || state.level === 'danger' ? ' · 请安排清洗与复测' : ''}</small>
  </div>
}

export default function PumpDiagnostics({ station, tank }) {
  const [request, setRequest] = useState({ id: null, state: 'idle' })
  const [version, setVersion] = useState(0)
  useEffect(() => {
    if (station?.id == null) return
    let active = true
    setRequest({ id: station.id, state: 'loading' })
    http.get('/t27/domain/pump-qh', { params: { stationType: 'supply', id: station.id }, validateStatus: s => s === 404 || (s >= 200 && s < 300), transformResponse: [decodePumpQh] })
      .then(data => {
        if (!active) return
        if (data?.missingQh) { setRequest({ id: station.id, state: 'estimated' }); return }
        const curve = normalizePumpQh(data)
        setRequest(curve ? { id: station.id, state: 'ready', curve } : { id: station.id, state: 'error', error: 'Q-H 接口数据不完整，无法识别曲线' })
      })
      .catch(error => { if (active) setRequest({ id: station.id, state: 'error', error: error.message }) })
    return () => { active = false }
  }, [station?.id, version])
  const current = request.id === station?.id ? request : { state: 'loading' }
  const input = pumpInput(station, tank, '', '')
  const curve = current.state === 'ready' ? current.curve : current.state === 'estimated' ? fitPumpCurve(input) : null
  const online = station?.status === 'running'
  const telemetryPoint = input.q > 0 && input.h > 0 ? [input.q, input.h] : null
  const point = online ? (curve?.operating || telemetryPoint) : null
  const inside = point && curve?.zone ? point[0] >= curve.zone.qMin && point[0] <= curve.zone.qMax : null
  const actualQ = point ? point[0] : (online && input.q > 0 ? input.q : null)
  const optimalQ = curve?.referenceQ ?? number(station?.ratedFlowM3h ?? tank?.ratedFlowM3h) ?? (curve?.zone ? (curve.zone.qMin + curve.zone.qMax) / 2 : null)
  const deltaQ = actualQ != null && optimalQ != null && optimalQ > 0 ? actualQ - optimalQ : null
  const deltaPct = deltaQ != null && optimalQ > 0 ? (deltaQ / optimalQ) * 100 : null
  const deviationCls = !online || deltaQ == null ? 'unknown' : inside === false ? 'alarm' : inside === true ? 'ok' : Math.abs(deltaPct) > 15 ? 'alarm' : 'ok'
  const signal = value => {
    if (value == null || /^(unknown|offline|unavailable|未接入|未知|离线)$/i.test(String(value).trim())) return { text: '未知', state: 'unknown' }
    const alarm = value === true || value === 1 || /^(true|1|open|alarm|告警|开启|异常)$/i.test(String(value).trim())
    return { text: alarm ? '告警' : '正常', state: alarm ? 'alarm' : 'ok' }
  }
  const security = [
    ['门禁', signal(station?.door)], ['水浸', signal(station?.flood)], ['烟感', signal(station?.smoke)],
  ]
  const option = useMemo(() => {
    if (!curve) return null
    const maxH = Math.max(...curve.points.map(p => p[1]), point?.[1] || 0) * 1.18
    const zone = curve.zone
    return {
      animation: false, grid: { left: 47, right: 14, top: 30, bottom: 31 },
      legend: { top: 0, left: 'center', textStyle: { color: '#9cbbd7', fontSize: 10 }, data: ['Q-H 特性', '工况点'] },
      tooltip: { trigger: 'axis' }, xAxis: { type: 'value', name: 'Q · m³/h', nameLocation: 'middle', nameGap: 21, min: 0 }, yAxis: { type: 'value', name: 'H · m', min: 0, max: maxH },
      series: [
        { name: 'Q-H 特性', type: 'line', data: curve.points, symbol: 'none', smooth: false, lineStyle: { width: 2.5, color: '#38bdf8', type: curve.estimated ? 'dashed' : 'solid' },
          markArea: zone ? { silent: true, itemStyle: { color: 'rgba(45,212,191,.14)', borderColor: 'rgba(45,212,191,.35)' }, data: [[{ xAxis: zone.qMin }, { xAxis: zone.qMax }]] } : undefined,
          markLine: zone ? { symbol: 'none', label: { show: false }, lineStyle: { color: '#2dd4bf', type: 'dashed' }, data: [{ xAxis: zone.qMin }, { xAxis: zone.qMax }] } : undefined },
        { name: '工况点', type: 'line', data: point ? [point] : [], symbol: 'circle', symbolSize: 12, itemStyle: { color: inside === false ? '#f87171' : '#fbbf24', borderColor: '#fff', borderWidth: 1.5 } },
      ],
    }
  }, [curve, point?.[0], point?.[1], inside])
  return <div className="sup-pro sup-pro-pump">
    <div className="sup-pro-heading"><b>水泵 Q-H · 高效工况诊断</b><span className={'sup-pro-badge ' + (curve?.estimated ? 'warn' : '')}>{current.state === 'estimated' ? '水力推算' : current.state === 'ready' ? '接口特性曲线' : '特性曲线'}</span></div>
    {!station ? <div className="sup-pro-empty">请选择二供泵房</div> : <div className="sup-pro-micro" aria-label="泵房四遥微状态">
      <span>进水压 <b>{fmt(station.inP, 3)} MPa</b></span><span>出水压 <b>{fmt(station.outP, 3)} MPa</b></span>
      <span>运行泵 <b>{tank?.pumpsRunning ?? station.pumpsOn ?? '--'}/{tank?.pumpsTotal ?? '--'} 台</b></span>
      {security.map(([name, item]) => <span key={name} className={item.state}>{name} <b>{item.text}</b></span>)}
    </div>}
    {station && (current.state === 'loading' || current.state === 'idle') ? <div className="sup-pro-empty">读取泵组特性曲线…</div> : station && current.state === 'error' ? <div className="sup-pro-empty">{current.error}<button className="hud-btn sm" onClick={() => setVersion(v => v + 1)}>重试</button></div> : station && <>
      <div className="sup-pro-micro" aria-label="现场流量与最佳工况点偏移分析">
        <span>现场 Q <b>{actualQ != null ? `${fmt(actualQ, 1)} m³/h` : '--'}</b></span>
        <span>最佳工况点 Q* <b>{optimalQ != null && optimalQ > 0 ? `${fmt(optimalQ, 1)} m³/h` : '--'}</b></span>
        <span className={deviationCls}>Q vs Q* 偏移 <b>{!online ? '非运行态' : deltaQ == null ? '待接入' : `${deltaQ >= 0 ? '+' : ''}${fmt(deltaQ, 1)} m³/h (${deltaPct >= 0 ? '+' : ''}${fmt(deltaPct, 1)}%)`}</b></span>
      </div>
      <div className="sup-pro-chart">{option ? <Chart option={option} /> : <div className="sup-pro-empty">流量或正扬程不足，无法拟合 Q-H 曲线</div>}</div>
      <div className={'sup-pro-result ' + (inside === false ? 'warn' : '')}>
        <b>{!online ? '非运行状态 · 暂停实时工况判定' : !point ? '工况遥测未接入' : inside == null ? '接口未提供高效区边界' : inside ? curve.estimated ? '位于参考区间 · 待厂家曲线复核' : '位于接口高效区间' : '偏离高效区 · 建议复核频率/并泵'}</b>
        <span>{point ? 'Q ' + fmt(point[0], 1) + ' m³/h · H ' + fmt(point[1], 1) + ' m' : station?.status === 'offline' ? '通讯离线，保留特性曲线供查阅' : '仅展示特性曲线'}{curve?.zone ? ' · 区间 ' + fmt(curve.zone.qMin, 1) + '–' + fmt(curve.zone.qMax, 1) + ' m³/h' : ''}</span>
      </div>
      {curve?.estimated && <p className="sup-pro-note">404 降级：H=1.25H₀−0.25H₀(Q/Q₀)²；{input.flowSource}，{input.headSource}。{input.assumedFlow ? 'Q₀按户均0.45m³/d÷24折算，并非实时流量；' : ''}{input.assumedReference ? 'Q*暂取Q₀；' : ''}0.8–1.1Q*为参考高效区，非实测效率。</p>}
      <nav className="sup-pro-links" aria-label="泵房上下游联动"><Link to="/supply/quality">来水水质</Link><Link to="/supply/dispatch">供水调度 →</Link></nav>
    </>}
  </div>
}
