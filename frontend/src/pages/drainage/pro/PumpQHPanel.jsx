import React, { useMemo } from 'react'
import { HudChart, HudKv } from '../../../components/hud'
import { fmt } from '../../../components/ui'
import { useDomainModel, number, firstNumber, rows, clamp } from './useDomainModel'
import './pro.css'

function makeModel(station, scada, remote) {
  const fb = scada?.forebay || {}, energy = scada?.energy || {}
  const pumps = rows(scada?.pumps)
  const total = Math.max(0, Math.trunc(firstNumber(remote?.pumpCount, station.pumpCount, pumps.length) ?? 0))
  const running = clamp(Math.trunc(firstNumber(remote?.runningPumps, pumps.length ? pumps.filter(p => p.status === 'running').length : null, station.runningPumps, station.status === 'standby' ? 0 : null) ?? 0), 0, total)
  const level = firstNumber(remote?.levelM, fb.levelM, station.level)
  const alert = firstNumber(remote?.alertLevelM, remote?.alertLevel, fb.alertM) ?? Math.max(3.5, (level ?? 2) + .6)
  const on = firstNumber(remote?.startLevelM, remote?.startLevel) ?? Math.max(.6, alert - 1.3)
  const off = firstNumber(remote?.stopLevelM, remote?.stopLevel) ?? Math.max(.2, on - .35)
  const thresholds = rows(remote?.controlLevels).map(x => ({ on: firstNumber(x.startLevelM, x.on), off: firstNumber(x.stopLevelM, x.off), count: number(x.count) })).filter(x => x.on != null && x.off != null && x.count > 0 && x.off < x.on).sort((a, b) => a.count - b.count)
  const steps = thresholds.length ? thresholds : Array.from({ length: Math.min(total, 12) }, (_, i) => ({ on: on + (alert - on) * i / Math.max(1, total), off: off + (alert - on) * i / Math.max(1, total), count: i + 1 }))
  const cap = firstNumber(remote?.designFlowM3h, station.kind !== 'storage' ? station.capacity : null)
  const perPump = cap > 0 && total > 0 ? cap / total : null
  const head = firstNumber(remote?.operatingPoint?.headM, energy.headM) ?? Math.max(2, alert - (level ?? 0) + 3)
  const flow = firstNumber(remote?.operatingPoint?.flowM3h, fb.instFlowM3h) ?? (perPump == null ? null : perPump * running * clamp((level ?? 0) / Math.max(alert, .1), .45, 1.1))
  const eta = firstNumber(remote?.operatingPoint?.efficiencyPct, energy.etaPct)
  const supplied = rows(remote?.qhCurve || remote?.qhPoints || remote?.curve).map(x => [firstNumber(x.flowM3h, x.q, x[0]), firstNumber(x.headM, x.h, x[1])]).filter(x => x.every(v => v != null && v >= 0)).sort((a, b) => a[0] - b[0])
  const curves = supplied.length > 1 ? [{ name: '模型服务 Q-H', values: supplied }] : perPump ? Array.from({ length: Math.min(total, 8) }, (_, i) => ({ name: (i + 1) + '泵并联', values: Array.from({ length: 17 }, (_, j) => {
    const ratio = j / 12
    return [perPump * (i + 1) * ratio, head * (1.25 - .25 * ratio * ratio)]
  }) })) : []
  const activeCount = Math.max(1, running)
  const bestQ = firstNumber(remote?.bestEfficiencyFlowM3h) ?? (perPump == null ? null : perPump * activeCount)
  return { total, running, level, alert, on, off, steps, cap, head, flow, eta, curves, bestQ, supplied: supplied.length > 1, estimatedSteps: !thresholds.length }
}

export default function PumpQHPanel({ station, scada }) {
  const result = useDomainModel('/t27/domain/pump-qh', { stationType: 'drainage', id: station?.id }, station?.id)
  const model = useMemo(() => station ? makeModel(station, scada, result.state === 'remote' ? result.data : null) : null, [station, scada, result.data, result.state])
  const control = useMemo(() => {
    if (!model) return null
    const { steps, alert, level, total } = model
    const max = Math.max(alert + .3, (level ?? 0) + .2, ...steps.map(x => x.on + .2))
    const staircase = key => [[0, 0], ...steps.flatMap((step, i) => [[step[key], i ? steps[i - 1].count : 0], [step[key], step.count]]), [max, steps.at(-1)?.count || 0]]
    return {
      animation: false, grid: { left: 34, right: 16, top: 30, bottom: 30 }, tooltip: { trigger: 'axis', renderMode: 'richText' },
      legend: { top: 0, left: 0, textStyle: { fontSize: 10 } },
      xAxis: { type: 'value', name: 'm', min: 0, max, axisLabel: { fontSize: 10 } },
      yAxis: { type: 'value', name: '台', min: 0, max: Math.max(1, total), minInterval: 1, axisLabel: { fontSize: 10 } },
      series: [
        { name: '升水位启泵', type: 'line', showSymbol: false, data: staircase('on'), lineStyle: { color: '#38bdf8', width: 2 }, markLine: { symbol: 'none', label: { fontSize: 9 }, data: [
          { xAxis: model.on, name: '首泵启动', label: { formatter: '启泵' }, lineStyle: { color: '#34d399' } },
          { xAxis: alert, name: '警戒水位', label: { formatter: '警戒' }, lineStyle: { color: '#fb7185' } },
          ...(level == null ? [] : [{ xAxis: level, name: '当前液位', label: { formatter: '当前', position: 'insideEndBottom' }, lineStyle: { color: '#fbbf24' } }]),
        ] } },
        { name: '降水位停泵', type: 'line', showSymbol: false, data: staircase('off'), lineStyle: { color: '#a78bfa', type: 'dashed', width: 1.5 } },
      ],
    }
  }, [model])
  const qh = useMemo(() => {
    if (!model?.curves.length) return null
    const { curves, head, flow, bestQ, running } = model
    return {
      animation: false, grid: { left: 36, right: 14, top: 24, bottom: 34 }, tooltip: { trigger: 'axis', renderMode: 'richText' }, legend: { show: false },
      xAxis: { type: 'value', name: 'm³/h', nameLocation: 'middle', nameGap: 20, axisLabel: { fontSize: 10 } },
      yAxis: { type: 'value', name: 'H / m', axisLabel: { fontSize: 10 } },
      series: [
        ...(bestQ == null ? [] : [{ name: '建议高效流量带（模型）', type: 'line', symbol: 'none', data: [[bestQ * .8, 0], [bestQ * .8, head * 1.4], [bestQ * 1.1, head * 1.4], [bestQ * 1.1, 0]], lineStyle: { width: 0 }, areaStyle: { color: 'rgba(52,211,153,.13)' }, silent: true }]),
        ...curves.map((c, i) => ({ name: c.name, type: 'line', showSymbol: false, smooth: true, data: c.values, lineStyle: { width: i + 1 === running || curves.length === 1 ? 2.5 : 1, opacity: i + 1 === running || curves.length === 1 ? 1 : .4 } })),
        ...(flow == null || !running ? [] : [{ name: '当前工况', type: 'line', data: [[flow, head]], symbol: 'circle', symbolSize: 9, itemStyle: { color: '#fbbf24' } }]),
      ],
    }
  }, [model])

  if (!station) return <div className="hud-empty">请选择泵站查看启停与 Q-H 工况。</div>
  if (result.state === 'loading') return <div className="hud-skel" style={{ height: 240 }} />
  if (result.state === 'error') return <div className="hud-empty" role="status">Q-H 服务暂不可用：{result.error}</div>
  const inferred = result.state === 'fallback' || !model.supplied || model.estimatedSteps
  return <div className="dr-pro">
    <div className="dr-pro-head"><strong>{station.name}</strong><span className="hud-tag amber">{inferred ? '模型推算' : '专业模型'}</span></div>
    <HudKv cols={3} items={[
      { k: '前池液位', v: model.level, unit: 'm', n: 2 }, { k: '运行泵组', v: model.running + '/' + model.total, unit: '台' },
      { k: scada?.energy?.etaPct != null ? '现有泵效' : '工况效率', v: model.eta, unit: '%', n: 1 },
    ]} />
    <div className="dr-pro-caption">液位—梯级启停 · 停泵滞回 {fmt(model.on - model.off, 2)}m</div>
    {model.total ? <HudChart option={control} height={165} /> : <div className="drh-hint">未取得泵组数量，无法推算梯级曲线。</div>}
    <div className="dr-pro-caption">Q-H 并联工况 · 设计 {fmt(model.cap, 0)} m³/h</div>
    {qh ? <HudChart option={qh} height={175} /> : <div className="drh-hint">{station.kind === 'storage' ? '调蓄池容量单位为 m³；未取得设计排水流量，不生成 Q-H 曲线。' : '设计流量缺失，暂不能生成 Q-H 曲线。'}</div>}
    <div className="dr-pro-legend"><span className="t-ok">绿色带：建议高效流量区 0.8–1.1 Qbep</span><span className="t-warn">黄色点：当前工况</span></div>
    <div className="drh-hint">{inferred ? '模型推算：设计流量按泵数均分，近似抛物线按当前扬程标定；启停阈值缺失时由前池警戒水位推导。' : '曲线、阈值来自专业模型服务。'} 高效带为估算建议，非实测效率认证；仅供研判，PLC 参数以现场整定为准。</div>
  </div>
}
