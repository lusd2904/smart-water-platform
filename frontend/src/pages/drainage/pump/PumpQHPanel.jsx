import React, { useMemo } from 'react'
import { HudChart, HudKv, HudTag } from '../../../components/hud'
import { fmt } from '../../../components/ui'
import { useDomainModel, firstNumber, rows, clamp } from '../pro/useDomainModel'

function makeModel(station, scada, remote) {
  const fb = scada?.forebay || {}, energy = scada?.energy || {}
  const pumps = rows(scada?.pumps)
  const total = Math.max(0, Math.trunc(firstNumber(remote?.pumpCount, station.pumpCount, pumps.length) ?? 0))
  const running = clamp(Math.trunc(firstNumber(remote?.runningPumps, pumps.length ? pumps.filter(p => p.status === 'running').length : null, station.runningPumps, station.status === 'standby' ? 0 : null) ?? 0), 0, total)
  const level = firstNumber(remote?.levelM, fb.levelM, station.level)
  const alert = firstNumber(remote?.alertLevelM, remote?.alertLevel, fb.alertM, station.alertLevelM, station.alertLevel) ?? (level == null ? null : Math.max(3.5, level + .6))
  const on = firstNumber(remote?.startLevelM, remote?.startLevel, fb.startLevelM) ?? (alert == null ? null : Math.max(.6, alert - 1.3))
  const off = firstNumber(remote?.stopLevelM, remote?.stopLevel) ?? (on == null ? null : Math.max(.2, on - .35))
  const thresholds = rows(remote?.controlLevels).map(x => ({ on: firstNumber(x.startLevelM, x.on), off: firstNumber(x.stopLevelM, x.off), count: firstNumber(x.count) })).filter(x => x.on != null && x.off != null && x.count > 0 && x.off < x.on).sort((a, b) => a.count - b.count)
  const steps = thresholds.length ? thresholds : (total && on != null && off != null && alert != null ? Array.from({ length: Math.min(total, 12) }, (_, i) => ({ on: on + (alert - on) * i / Math.max(1, total), off: off + (alert - on) * i / Math.max(1, total), count: i + 1 })) : [])
  const cap = firstNumber(remote?.designFlowM3h, station.kind !== 'storage' ? station.capacity : null)
  const head = firstNumber(remote?.operatingPoint?.headM, energy.headM) ?? (level == null || alert == null ? null : Math.max(2, alert - level + 3))
  const flow = firstNumber(remote?.operatingPoint?.flowM3h, fb.instFlowM3h, station.instFlowM3h)
  const eta = firstNumber(remote?.operatingPoint?.efficiencyPct, energy.etaPct)
  const supplied = rows(remote?.qhCurve || remote?.qhPoints || remote?.curve).map(x => [firstNumber(x.flowM3h, x.q, x[0]), firstNumber(x.headM, x.h, x[1])]).filter(x => x.every(v => v != null && v >= 0)).sort((a, b) => a[0] - b[0])
  const curves = supplied.length > 1 ? [{ name: '专业模型 Q-H', values: supplied }] : (cap != null && head != null ? [{ name: '设计流量 Q-H（估算）', values: Array.from({ length: 17 }, (_, i) => { const ratio = i / 16; return [cap * ratio, head * (1.25 - .25 * ratio * ratio)] }) }] : [])
  return { total, running, level, alert, on, steps, cap, head, flow, eta, curves, estimated: !supplied.length || !thresholds.length }
}

export default function PumpQHPanel({ station, scada }) {
  const result = useDomainModel('/t27/domain/pump-qh', { stationType: 'drainage', id: station?.id }, station?.id)
  const model = useMemo(() => station ? makeModel(station, scada, result.state === 'remote' ? result.data : null) : null, [station, scada, result.data, result.state])
  const control = useMemo(() => {
    if (!model?.steps.length) return null
    const { steps, alert, level, total } = model
    const max = Math.max(alert + .3, (level ?? 0) + .2, ...steps.map(x => x.on + .2))
    const staircase = key => [[0, 0], ...steps.flatMap((step, i) => [[step[key], i ? steps[i - 1].count : 0], [step[key], step.count]]), [max, steps.at(-1)?.count || 0]]
    return { animation: false, grid: { left: 36, right: 16, top: 28, bottom: 30 }, tooltip: { trigger: 'axis' }, legend: { top: 0, textStyle: { fontSize: 10 } }, xAxis: { type: 'value', name: '液位 / m', min: 0, max }, yAxis: { type: 'value', name: '泵台数', min: 0, max: Math.max(1, total), minInterval: 1 }, series: [
      { name: '升水位启泵', type: 'line', showSymbol: false, data: staircase('on'), lineStyle: { color: '#38bdf8', width: 2 }, markLine: { symbol: 'none', data: [{ xAxis: model.on, name: '启泵' }, { xAxis: alert, name: '警戒' }, ...(level == null ? [] : [{ xAxis: level, name: '当前液位' }])] } },
      { name: '降水位停泵', type: 'line', showSymbol: false, data: staircase('off'), lineStyle: { color: '#a78bfa', type: 'dashed', width: 1.5 } },
    ] }
  }, [model])
  const qh = useMemo(() => {
    if (!model?.curves.length) return null
    return { animation: false, grid: { left: 42, right: 14, top: 24, bottom: 34 }, tooltip: { trigger: 'axis' }, legend: { show: false }, xAxis: { type: 'value', name: '流量 / m³/h' }, yAxis: { type: 'value', name: '扬程 / m' }, series: [
      ...model.curves.map(curve => ({ name: curve.name, type: 'line', showSymbol: false, smooth: true, data: curve.values, lineStyle: { color: '#38bdf8', width: 2.5 } })),
      ...(model.flow == null || model.head == null || !model.running ? [] : [{ name: '当前工况点', type: 'line', data: [[model.flow, model.head]], symbol: 'circle', symbolSize: 10, lineStyle: { opacity: 0 }, itemStyle: { color: '#fbbf24' } }]),
    ] }
  }, [model])
  if (!station) return <div className="hud-empty">请选择泵站查看启停与 Q-H 工况。</div>
  return <div className="dr-pump-qh">
    <div className="dr-pro-head"><strong>{station.name}</strong><HudTag c={result.state === 'remote' ? 'green' : 'amber'}>{result.state === 'remote' ? '专业模型' : '模型估算'}</HudTag></div>
    <HudKv cols={3} items={[{ k: '前池液位', v: model.level, unit: 'm', n: 2 }, { k: '运行泵组', v: `${model.running}/${model.total}`, unit: '台' }, { k: '工况效率', v: model.eta, unit: '%', n: 1 }]} />
    <div className="dr-pro-caption">液位启停控制带 · 启泵 {fmt(model.on, 2)}m / 警戒 {fmt(model.alert, 2)}m</div>
    {control ? <HudChart option={control} height={145} /> : <div className="drh-hint">泵组数量或控制液位缺测，暂不推算启停曲线。</div>}
    <div className="dr-pro-caption">Q-H 工况曲线 · 设计规模 {fmt(model.cap, 0)} m³/h</div>
    {qh ? <HudChart option={qh} height={155} /> : <div className="drh-hint">设计流量或扬程缺失，无法绘制 Q-H 曲线。</div>}
    <div className="dr-pump-qh-note">{model.estimated ? '估算曲线根据设计流量与当前扬程生成，仅供工况研判。' : '专业模型曲线；现场控制参数以设备整定为准。'} {result.state === 'error' ? `模型服务未连接（${result.error}），当前显示可用估算数据。` : ''}</div>
  </div>
}
