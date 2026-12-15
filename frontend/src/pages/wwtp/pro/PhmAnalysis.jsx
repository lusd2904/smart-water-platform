import React, { useMemo } from 'react'
import { HudChart } from '../../../components/hud'
import { display, EXAMPLE_ZONES, positive, number, rulCurve } from './processModel'
import './pro.css'

export function IsoZoneLegend() {
  return <div className="ww-pro-zones" aria-label="ISO 10816 振动烈度分级示例">{EXAMPLE_ZONES.map(z => <span key={z.code} style={{ borderColor: z.color, color: z.color }}>{z.code} {z.name}</span>)}<small>示例区带 · 2.3 / 4.5 / 7.1 mm/s</small></div>
}

export default function PhmAnalysis({ telemetry, phm }) {
  const samples = telemetry?.series?.vibration
  const vibration = useMemo(() => {
    if (!samples?.length) return null
    const valid = samples.filter(p => positive(p[1]) !== null)
    if (!valid.length) return null
    const times = valid.map(p => /^\d{4}-\d{2}-\d{2}[T ]/.test(String(p[0])) ? Date.parse(p[0]) : NaN), timed = times.every(Number.isFinite)
    const last = timed ? times[times.length - 1] : 0
    const real = valid.map((p, i) => [timed ? (times[i] - last) / 86400000 : (i - valid.length + 1) / 24, Number(p[1])])
    const projection = phm?.hasData && !phm.error ? (phm.projection || []).filter(p => positive(p[1]) !== null).map((p, i) => {
      const timestamp = /^\d{4}-\d{2}-\d{2}[T ]/.test(String(p[0])) ? Date.parse(p[0]) : NaN
      return [timed && Number.isFinite(timestamp) ? (timestamp - last) / 86400000 : i, Number(p[1])]
    }) : []
    const min = Math.min(-1, ...real.map(p => p[0])), max = Math.max(1, ...projection.map(p => p[0]))
    const ymax = Math.max(9, ...real.map(p => p[1] + 1), ...projection.map(p => p[1] + 1))
    return {
      legend: { top: 0, left: 'center', textStyle: { color: '#abc4da', fontSize: 11 } },
      grid: { left: 42, right: 12, top: 40, bottom: 26 }, tooltip: { trigger: 'axis', valueFormatter: v => display(v, 2) + ' mm/s' },
      xAxis: { type: 'value', min, max, name: timed ? '天' : '天＊', nameGap: 0, axisLabel: { formatter: v => v === 0 ? '末次采样' : display(v, 0) + 'd', hideOverlap: true } },
      yAxis: { type: 'value', min: 0, max: ymax, name: '振速 mm/s' },
      series: [
        // CustomChart is already registered by the shared on-demand chart module.
        // Draw background zones without adding an unregistered MarkArea component.
        { type: 'custom', silent: true, z: 0, tooltip: { show: false },
          data: EXAMPLE_ZONES.map(z => [z.from, Math.min(z.to, ymax)]),
          renderItem: (params, chart) => {
            const a = chart.coord([min, chart.value(1)]), b = chart.coord([max, chart.value(0)])
            return { type: 'rect', shape: { x: a[0], y: a[1], width: b[0] - a[0], height: b[1] - a[1] }, style: { fill: EXAMPLE_ZONES[params.dataIndex].color, opacity: .12 } }
          } },
        { name: '实测振动', type: 'line', showSymbol: false, z: 3, data: real, lineStyle: { color: '#2dd4bf', width: 1.6 }, itemStyle: { color: '#2dd4bf' },
          markLine: { silent: true, symbol: 'none', data: EXAMPLE_ZONES.slice(0, -1).map(z => ({ yAxis: z.to, lineStyle: { color: z.color, type: 'dotted', opacity: .5 }, label: { show: false } })) } },
        { name: '模型劣化预测', type: 'line', showSymbol: false, data: projection, lineStyle: { color: '#fb923c', type: 'dashed', width: 2 }, itemStyle: { color: '#fb923c' },
          markLine: { silent: true, symbol: 'none', data: [['alarmThreshold', '模型报警', '#fbbf24'], ['tripThreshold', '模型停机', '#f87171']].filter(([key]) => positive(phm?.[key]) !== null).map(([key, name, color]) => ({ yAxis: Number(phm[key]), lineStyle: { color, type: 'dashed' }, label: { formatter: name + ' ' + phm[key], color, fontSize: 10, position: 'insideEndTop' } })) } },
      ],
    }
  }, [samples, phm])
  const remaining = useMemo(() => {
    const data = rulCurve(phm || {})
    if (!data.length) return null
    return {
      grid: { left: 48, right: 15, top: 40, bottom: 26 }, legend: { show: false },
      tooltip: { trigger: 'axis', valueFormatter: v => display(v, 1) + ' 天' },
      xAxis: { type: 'value', min: 0, max: Math.max(1, data[data.length - 1][0]), name: '未来天数', nameLocation: 'middle', nameGap: 17 },
      yAxis: { type: 'value', min: 0, name: '剩余寿命 RUL / 天' },
      series: [{ name: '至模型停机阈值的余寿', type: 'line', symbolSize: 3, data, lineStyle: { color: '#a78bfa', width: 2 }, itemStyle: { color: '#a78bfa' }, areaStyle: { color: 'rgba(167,139,250,.10)' },
        markLine: { silent: true, symbol: 'none', data: [{ yAxis: 0 }], label: { formatter: '余寿耗尽', color: '#f87171', position: 'insideEndTop' }, lineStyle: { color: '#f87171' } } }],
    }
  }, [phm])
  const slope = number(phm?.slopePerDay)
  return <section className="ww-pro-phm" aria-label="ISO 10816 振动区带与剩余寿命劣化分析">
    <IsoZoneLegend />
    <div className="ww-pro-phm-charts"><div>{vibration ? <HudChart option={vibration} /> : <div className="hud-empty">未接入有效振动测点，保留分区说明</div>}</div><div>{remaining ? <HudChart option={remaining} /> : <div className="hud-empty">{!phm ? 'PHM 计算中…' : phm.error ? 'PHM 服务不可用' : slope !== null && slope <= 0 ? '当前无正向劣化趋势，无法确定有限 RUL' : '有效样本不足，无法计算 RUL'}</div>}</div></div>
    <p className="ww-pro-note">ISO 10816 分区框架：A 良好 / B 合格 / C 警戒 / D 危险。标准阈值尚未核定；须结合机组类别、功率、支承、转速及 RMS 测点频带复核。背景 2.3 / 4.5 / 7.1 仅为示例参考，虚线为接口模型阈值。</p>
    <p className="ww-pro-note">RUL = max(0, (模型停机阈值 − 当前振动) / 日劣化斜率 − 未来天数)，绘制最长 365 天，未配置停机值时以 7.1 示例外推；不作自动停机依据。＊完整时间戳缺失时历史按小时、预测按日等间隔展示。</p>
  </section>
}
