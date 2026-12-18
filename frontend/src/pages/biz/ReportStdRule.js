// 页面端预警口径：优先展示项目适用的 GB 限值；苏州特别排放限值用于本地污水出水判定。
// GB 5749-2022 常用供水指标，单位除 pH 外为 mg/L（浑浊度 NTU）。
export const SUPPLY_LIMITS = {
  turbidity: { max: 1, unit: 'NTU' }, turb: { max: 1, unit: 'NTU' },
  cl: { min: 0.3, max: 4, unit: 'mg/L' }, cl_factory: { min: 0.3, max: 4, unit: 'mg/L' }, cl_tap: { min: 0.05, unit: 'mg/L' },
  ph: { min: 6.5, max: 8.5, unit: '' }, codmn: { max: 3, unit: 'mg/L' },
  nh3: { max: 0.5, unit: 'mg/L' }, nh3n: { max: 0.5, unit: 'mg/L' },
  arsenic: { max: 0.01, unit: 'mg/L' }, lead: { max: 0.01, unit: 'mg/L' },
  fluoride: { max: 1, unit: 'mg/L' }, nitrate: { max: 10, unit: 'mg/L' },
  iron: { max: 0.3, unit: 'mg/L' }, manganese: { max: 0.1, unit: 'mg/L' },
  aluminum: { max: 0.2, unit: 'mg/L' },
}

// GB 18918-2002 一级 A 与苏州项目常用特别排放限值（mg/L）。
export const WASTEWATER_LIMITS = {
  cod_out: { gb: 50, suzhou: 30 }, nh3_out: { gb: 5, suzhou: 1.5 },
  tn_out: { gb: 15, suzhou: 10 }, tp_out: { gb: 0.5, suzhou: 0.3 },
  ss_out: { gb: 10, suzhou: 10 },
}

const norm = x => String(x || '').toLowerCase().replace(/[ _-]/g, '')
export function standardFor(item, standard = 'suzhou') {
  const key = norm(item.code)
  const name = norm(item.name)
  const water = Object.entries(SUPPLY_LIMITS).find(([k]) => key === norm(k) || key === norm(k) + 'out')?.[1]
    || (name.includes('浊度') ? SUPPLY_LIMITS.turbidity : name.includes('余氯') ? SUPPLY_LIMITS.cl
      : name.includes('高锰酸盐') ? SUPPLY_LIMITS.codmn : name.includes('ph') || name === '酸碱度' ? SUPPLY_LIMITS.ph : null)
  if (standard === 'supply') return water ? { ...water, label: 'GB 5749-2022' } : null
  if (key.endsWith('in') || key === 'doavg' || key === 'mlss') return null
  if (key === 'ph' || key === 'phout') return { min: 6, max: 9, label: 'GB 18918-2002 一级A' }
  const ew = Object.entries(WASTEWATER_LIMITS).find(([k]) => norm(k) === key)?.[1]
  if (ew) return { max: standard === 'gb' ? ew.gb : ew.suzhou, label: standard === 'gb' ? 'GB 18918-2002 一级A' : '苏州特别排放限值', gb: ew.gb }
  return Number(item.limit) > 0 ? { max: Number(item.limit), label: '厂站配置限值' } : null
}
export const finiteValue = value => value == null || String(value).trim() === '' || !Number.isFinite(Number(value)) || Number(value) < 0 ? null : Number(value)
export const exceeds = (value, rule) => { const n = finiteValue(value); return n != null && !!rule && ((rule.min != null && n < rule.min) || (rule.max != null && n > rule.max)) }
export const limitText = rule => !rule ? '未设标准' : rule.min != null ? rule.max != null ? `${rule.min}–${rule.max}` : `≥ ${rule.min}` : `≤ ${rule.max}`

export const INDUSTRY_AVG = { kwh: 0.33, drug: 43, pac: 25, carbon: 18 } // kWh/m³, g/m³；PAC 与碳源按分项独立核算，保留 drug 仅供兼容参考
export const consumptionWarning = (value, avg) => value == null || avg == null ? '' : value > avg * 1.1 ? 'biz-err' : value > avg ? 'biz-warn' : ''
