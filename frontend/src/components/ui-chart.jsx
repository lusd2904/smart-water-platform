import { useEffect, useRef } from 'react'
// echarts 按需引入：只注册平台实际用到的图表/组件（新增图表类型需在此登记）。
// 本文件由 ui.jsx 的 Chart 动态加载，不进首屏。
import * as echarts from 'echarts/core'
import { LineChart, BarChart, PieChart, HeatmapChart, GraphChart, RadarChart, CustomChart } from 'echarts/charts'
import { GridComponent, TooltipComponent, LegendComponent, TitleComponent, MarkLineComponent, MarkPointComponent, DataZoomComponent, VisualMapComponent, RadarComponent } from 'echarts/components'
import { LabelLayout } from 'echarts/features'
import { CanvasRenderer } from 'echarts/renderers'
import { baseOption } from './ui'

echarts.use([LineChart, BarChart, PieChart, HeatmapChart, GraphChart, RadarChart, CustomChart,
  GridComponent, TooltipComponent, LegendComponent, TitleComponent, MarkLineComponent, MarkPointComponent, DataZoomComponent, VisualMapComponent, RadarComponent,
  LabelLayout, CanvasRenderer])

const axisCommon = { axisLine: { lineStyle: { color: 'rgba(148,195,240,.22)' } }, axisTick: { show: false }, axisLabel: { color: '#88a9ca' }, splitLine: { lineStyle: { color: 'rgba(148,195,240,.08)', type: 'dashed' } }, nameTextStyle: { color: '#7f9bb8' } }

export function Chart({ option, style, onClick }) {
  const ref = useRef(), inst = useRef()
  useEffect(() => {
    inst.current = echarts.init(ref.current)
    const ro = new ResizeObserver(() => inst.current?.resize()); ro.observe(ref.current)
    return () => { ro.disconnect(); inst.current.dispose() }
  }, [])
  useEffect(() => {
    if (!option) return
    const o = { ...baseOption, ...option }
    ;['xAxis', 'yAxis'].forEach(a => {
      if (o[a]) o[a] = (Array.isArray(o[a]) ? o[a] : [o[a]]).map(x => ({ ...axisCommon, ...x }))
    })
    inst.current.setOption(o, true)
  }, [option])
  useEffect(() => {
    if (!onClick) return
    inst.current.on('click', onClick); return () => inst.current.off('click', onClick)
  }, [onClick])
  return <div ref={ref} style={{ width: '100%', height: '100%', ...style }} />
}
