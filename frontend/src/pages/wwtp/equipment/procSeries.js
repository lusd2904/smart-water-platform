// T23：设备未接入在线遥测时的「运行曲线」兜底
// 按所属单元工艺段（process_units.stage）优先、设备类别其次，映射到厂站工艺指标（metric_points，近 7 天小时值，api.plantSeries）
// 注意：这些是厂站级工艺指标，不是设备本体遥测，界面上必须标注来源
export const PROC_M = {
  inflow: { name: '处理水量', unit: 'm³' },
  cod_in: { name: '进水COD', unit: 'mg/L' },
  nh3_in: { name: '进水氨氮', unit: 'mg/L' },
  do_avg: { name: '生物池DO', unit: 'mg/L' },
  mlss: { name: 'MLSS', unit: 'mg/L' },
  cod_out: { name: '出水COD', unit: 'mg/L' },
  nh3_out: { name: '出水氨氮', unit: 'mg/L' },
  tn_out: { name: '出水总氮', unit: 'mg/L' },
  tp_out: { name: '出水总磷', unit: 'mg/L' },
  sludge: { name: '污泥产量', unit: 't' },
  pac: { name: '除磷剂投加', unit: 'kg' },
  carbon: { name: '碳源投加', unit: 'kg' },
  power: { name: '用电量', unit: 'kWh' },
}
const COLORS = ['#38bdf8', '#34d399', '#fb923c', '#a78bfa']

export function procCodes(stage, cat) {
  const s = stage || '', c = cat || ''
  if (/加药/.test(c)) return ['pac', 'carbon']
  if (/污泥/.test(s)) return ['sludge', 'pac']
  if (/生物/.test(s)) return ['do_avg', 'mlss']
  if (/深度|消毒/.test(s)) return ['cod_out', 'nh3_out', 'tn_out', 'tp_out']
  if (/预处理/.test(s)) return ['inflow', 'cod_in', 'nh3_in']
  if (/除臭/.test(s)) return ['power']
  if (/脱水|离心|储泥|污泥/.test(c)) return ['sludge', 'pac']
  if (/鼓风|风机|搅拌|膜/.test(c)) return ['do_avg', 'mlss']
  if (/紫外/.test(c)) return ['cod_out', 'nh3_out']
  if (/格栅|砂|冲洗|螺旋/.test(c)) return ['inflow', 'cod_in', 'nh3_in']
  return ['inflow', 'power']
}

// 补足到 4 项（设备抽屉 2×2 图位）
export const procCodes4 = (stage, cat) => [...new Set([...procCodes(stage, cat), 'inflow', 'power', 'cod_out', 'nh3_out'])].slice(0, 4)

export const procSeries = codes => codes.map((code, i) => ({ code, ...(PROC_M[code] || { name: code, unit: '' }), color: COLORS[i % COLORS.length] }))
