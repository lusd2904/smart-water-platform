import { FACTORS, assess, display, escape, referenceRatio } from './data.js'

const legend = { top: 0, left: 'center', textStyle: { color: '#9ec5ea', fontSize: 11 } }
const STATUS = ['#26384e', '#c39232', '#21ae98', '#e86373']

export function radarOption(values, permits) {
  const national = FACTORS.map(() => 100)
  const local = FACTORS.map(f => {
    const limit = Number(permits[f.key]?.dailyLimit)
    return limit > 0 ? f.lower != null ? 100 : limit / f.reference * 100 : null
  })
  const actual = FACTORS.map((f, i) => referenceRatio(f, values[i]))
  const max = Math.max(125, ...[...actual, ...local].filter(Number.isFinite).map(v => Math.ceil(v / 25) * 25))
  const makeSeries = (name, vector, color, fill) => {
    const base = { type: 'radar', name, symbolSize: 6, itemStyle: { color } }
    // 雷达对缺测会闭合至原点；不完整八因子只画有效因子的点，避免制造“0浓度”。
    if (vector.some(v => v == null)) return vector.flatMap((v, i) => v == null ? [] : [{
      ...base, lineStyle: { opacity: 0 }, data: [{ name, value: vector.map((_, j) => j === i ? v : '-') }],
    }])
    return [{ ...base, lineStyle: { color, width: 2, type: fill ? 'solid' : 'dashed' }, areaStyle: fill ? { color, opacity: 0.12 } : undefined, data: [{ name, value: vector }] }]
  }
  return {
    animation: false,
    legend: { ...legend, type: 'scroll', data: ['GB 一级A参考线', '厂级许可日均线', '期间日均浓度'] },
    tooltip: { confine: true, formatter: () => FACTORS.map((f, i) => escape(f.name) + '：' + display(values[i]) + ' ' + f.unit + ' · 占国标 ' + display(actual[i], 1) + '%').join('<br/>') },
    radar: {
      center: ['50%', '58%'], radius: '60%', splitNumber: 5, axisNameGap: 8,
      indicator: FACTORS.map(f => ({ name: f.name, max })), axisName: { color: '#bed8ed', fontSize: 11 },
      splitArea: { areaStyle: { color: ['rgba(27,63,94,.16)', 'rgba(27,63,94,.3)'] } },
      splitLine: { lineStyle: { color: 'rgba(148,195,240,.17)' } }, axisLine: { lineStyle: { color: 'rgba(148,195,240,.2)' } },
    },
    series: [
      ...makeSeries('GB 一级A参考线', national, '#6ba6df', false),
      ...makeSeries('厂级许可日均线', local, '#e8b752', false),
      ...makeSeries('期间日均浓度', actual, '#2dd4bf', true),
    ],
  }
}

export function heatOption(factors, buckets, permits, dates) {
  const data = []
  factors.forEach((factor, i) => ['daily', 'instant'].forEach((track, j) => dates.forEach((date, x) => {
    const result = assess(factor, buckets[factor.key]?.get(date), permits[factor.key], track)
    data.push([x, i * 2 + j, result.status])
  })))
  return {
    animation: false,
    grid: { left: 12, right: 16, top: 8, bottom: 42, containLabel: true },
    tooltip: { trigger: 'item', confine: true, formatter: p => {
      const [x, y] = p.value, factor = factors[Math.floor(y / 2)], track = y % 2 ? 'instant' : 'daily'
      const bucket = buckets[factor.key]?.get(dates[x]), result = assess(factor, bucket, permits[factor.key], track)
      return escape(dates[x] + ' · ' + factor.name + ' · ' + (track === 'daily' ? '日均值' : '小时采样峰值')) + '<br/>' +
        '实测 ' + display(result.value) + ' ' + factor.unit + ' / 限值 ' + display(result.limit) + '<br/>' +
        escape(result.label) + ' · 有效小时 ' + (bucket?.count || 0) + '/24<br/>点击查看当日详情与化验记录'
    } },
    xAxis: { type: 'category', data: dates.map(d => d.slice(5)), splitArea: { show: false }, axisLabel: { color: '#7f9bb8', hideOverlap: true, interval: dates.length > 10 ? 3 : 0 } },
    yAxis: { type: 'category', inverse: true, data: factors.flatMap(f => [f.name + ' 日均', f.name + ' 瞬时']), axisLabel: { color: '#cbd5e1', fontSize: 10 } },
    visualMap: { type: 'piecewise', dimension: 2, orient: 'horizontal', left: 'center', bottom: 2, itemWidth: 12, itemHeight: 10, itemGap: 12, textStyle: { color: '#9ec5ea', fontSize: 11 }, pieces: [
      { value: 0, label: '缺测 / 无限值', color: STATUS[0] }, { value: 1, label: '数据不足', color: STATUS[1] },
      { value: 2, label: '达标', color: STATUS[2] }, { value: 3, label: '超限', color: STATUS[3] },
    ] },
    series: [{ type: 'heatmap', data, itemStyle: { borderColor: '#071426', borderWidth: 2, borderRadius: 2 }, emphasis: { itemStyle: { borderColor: '#dbeafe', borderWidth: 1 } } }],
  }
}

export function reductionOption(rows, dates) {
  return {
    animation: false,
    legend: { ...legend, type: 'scroll' }, tooltip: { trigger: 'axis', confine: true, valueFormatter: v => display(v, 1) + '%' },
    grid: { left: 12, right: 18, top: 42, bottom: 10, containLabel: true },
    xAxis: { type: 'category', data: dates.map(d => d.slice(5)), axisLabel: { color: '#7f9bb8', hideOverlap: true, margin: 8 } },
    yAxis: { type: 'value', name: '削减率 %', max: 100, nameTextStyle: { color: '#7f9bb8', fontSize: 11 }, axisLabel: { color: '#7f9bb8', formatter: '{value}%', margin: 8 } },
    series: rows.map(row => ({ name: row.name, type: 'line', connectNulls: false, showSymbol: false, data: row.values, itemStyle: { color: row.color }, lineStyle: { width: 2 } })),
  }
}
