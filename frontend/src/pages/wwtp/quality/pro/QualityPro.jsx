import React, { useEffect, useMemo, useState } from 'react'
import { api } from '../../../../api'
import { HudChart, HudDeepLink, HudPanel, HudTag } from '../../../../components/hud'
import { wapi } from '../../shared/wapi'
import { FACTORS, CODES, aggregate, assess, calendarDays, display, periodMean, reductionRows } from './data'
import { heatOption, radarOption, reductionOption } from './options'
import './quality-pro.css'

const ONLINE = ['cod', 'nh3', 'tn', 'tp']
const statusColor = ['gray', 'amber', 'green', 'red']

export default function QualityPro({ pid, days, plantName }) {
  const [attempt, setAttempt] = useState(0)
  const [state, setState] = useState(null)
  const [selected, setSelected] = useState({ factor: 'cod', day: '', track: 'daily' })

  useEffect(() => {
    let active = true
    setState(null)
    const dates = calendarDays(days)
    Promise.allSettled([
      api.plantSeries(pid, CODES, days * 24),
      ...ONLINE.map(key => wapi.qualityDetail({ plantId: pid, days, code: FACTORS.find(f => f.key === key).code })),
    ]).then(results => {
      if (!active) return
      const details = results.slice(1).map(r => r.status === 'fulfilled' ? r.value : null)
      const detail = details.find(Boolean)
      const permits = Object.fromEntries((detail?.permitExec?.list || []).map(row => [row.factor, row]))
      const flags = Object.fromEntries(ONLINE.map((key, i) => [key, details[i]?.qSeries || []]))
      setState({ dates, permits, flags, series: results[0].status === 'fulfilled' ? results[0].value || {} : {},
        failures: results.filter(r => r.status === 'rejected').length,
        failedQuality: ONLINE.filter((key, i) => !details[i]), standard: detail?.plant?.standard })
    })
    return () => { active = false }
  }, [pid, days, attempt])

  const model = useMemo(() => {
    if (!state) return null
    const buckets = Object.fromEntries(FACTORS.map(f => [f.key,
      aggregate(state.failedQuality.includes(f.key) ? [] : state.series[f.code], state.dates, state.flags[f.key])]))
    const values = FACTORS.map(f => periodMean(buckets[f.key]))
    const reductions = reductionRows(state.series, state.dates, Object.fromEntries(ONLINE.map(key => [FACTORS.find(f => f.key === key).code, state.flags[key]])))
    return { buckets, values, reductions, radar: radarOption(values, state.permits), heat: heatOption(FACTORS, buckets, state.permits, state.dates), reduction: reductionOption(reductions, state.dates) }
  }, [state])

  const date = state?.dates.includes(selected.day) ? selected.day : state?.dates[state.dates.length - 1]
  const factor = FACTORS.find(f => f.key === selected.factor) || FACTORS[0]
  const bucket = model?.buckets[factor.key]?.get(date)
  const permit = state?.permits[factor.key]
  const result = assess(factor, bucket, permit, selected.track)
  const missing = model ? FACTORS.filter((f, i) => model.values[i] == null).map(f => f.name) : []
  const clickDay = event => {
    if (!Array.isArray(event.value)) return
    const [x, y] = event.value
    setSelected({ factor: FACTORS[Math.floor(y / 2)].key, day: state.dates[x], track: y % 2 ? 'instant' : 'daily' })
  }

  return <section className="quality-pro" aria-label="厂级水质合规研判">
    <div className="quality-pro-bar">
      <div><strong>{plantName || '当前厂站'} · 水质合规研判</strong><span>{days} 天滚动窗口 · GB 18918-2002 / 苏州特别排放限值</span></div>
      <div className="quality-pro-links">
        <HudDeepLink inline to="/drainage/outfall" params={{ plantId: pid }}>下游排口</HudDeepLink>
        <HudDeepLink inline to="/biz/report/lab" params={{ plantId: pid, day: date }}>化验台账</HudDeepLink>
        <button type="button" className="hud-btn ghost sm" onClick={() => setAttempt(v => v + 1)} disabled={!state}>刷新</button>
      </div>
    </div>
    {state?.failures > 0 && <div className="quality-pro-notice" role="status">部分水质数据读取失败，缺失区域暂不判定；点击刷新重试。</div>}
    <div className="quality-pro-grid">
      <HudPanel title="八因子雷达 · 苏州特别限值对标" icon="activity" bodyStyle={{ display: 'flex', flexDirection: 'column' }}>
        {!model ? <div className="hud-skel quality-pro-radar" /> : <>
          <HudChart option={model.radar} height={290} />
          <div className="quality-pro-note">100% 为 GB 一级A参考边界；pH 按距 7.5 的偏离度归一化，6 或 9 对应 100%。缺测因子仅保留坐标轴。</div>
          <div className="quality-pro-table"><table aria-label="八因子日均值与限值"><thead><tr><th>因子</th><th>期间日均</th><th>GB 一级A</th><th>厂级许可</th></tr></thead><tbody>
            {FACTORS.map((f, i) => <tr key={f.key}><th scope="row" title={f.unit}>{f.name}</th><td>{display(model.values[i])}</td><td>{f.lower ? '6–9' : display(f.reference)}</td>
              <td title={state.permits[f.key]?.source || '许可证未配置'}>{f.lower && permitValue(state.permits[f.key]) ? '6–' : ''}{permitValue(state.permits[f.key]) ? display(state.permits[f.key].dailyLimit) : '—'}</td></tr>)}
          </tbody></table></div>
          <div className="quality-pro-note">浓度 mg/L，菌群 个/L，pH 无量纲。{missing.length ? '缺测：' + missing.join('、') + '；需补充在线或化验记录。' : '八因子均有实测。'}</div>
        </>}
      </HudPanel>
      <HudPanel title="双轨达标日历热力图" icon="calendar" ext={<HudTag c="cyan">日均 / 瞬时分列</HudTag>} bodyStyle={{ display: 'flex', flexDirection: 'column' }}>
        {!model ? <div className="hud-skel quality-pro-heat" /> : <>
          <HudChart option={model.heat} height={400} onClick={clickDay} />
          <div className="quality-pro-selectors">
            <label>日期 <select aria-label="合规日期" value={date} onChange={e => setSelected(v => ({ ...v, day: e.target.value }))}>{state.dates.map(day => <option key={day} value={day}>{day}</option>)}</select></label>
            <label>因子 <select aria-label="合规因子" value={factor.key} onChange={e => setSelected(v => ({ ...v, factor: e.target.value }))}>{FACTORS.map(f => <option key={f.key} value={f.key}>{f.name}</option>)}</select></label>
            <label>口径 <select aria-label="合规统计口径" value={selected.track} onChange={e => setSelected(v => ({ ...v, track: e.target.value }))}><option value="daily">日均值</option><option value="instant">瞬时采样峰值</option></select></label>
          </div>
          <div className="quality-pro-detail" aria-live="polite">
            <div><strong>{date} · {factor.name}</strong><HudTag c={statusColor[result.status]}>{result.label}</HudTag></div>
            <span>{selected.track === 'daily' ? '日均' : '小时峰值'} {display(result.value)} {factor.unit} · {factor.lower ? '下限 6 / ' : ''}上限 {display(result.limit)} · 可用 {bucket?.count || 0}/24 小时{bucket?.invalid ? ' · 质控剔除 ' + bucket.invalid + ' 小时' : ''}</span>
            <span>限值来源：{permit?.source || '未配置许可证'}{state.failedQuality.includes(factor.key) ? '；质控接口读取失败，本因子暂停判定' : ''}</span>
            <HudDeepLink inline to="/biz/report/lab" params={{ plantId: pid, day: date }}>核对当日化验记录</HudDeepLink>
          </div>
        </>}
      </HudPanel>
      <HudPanel title="进出水削减率曲线" icon="chart" className="quality-pro-wide" ext={<span>COD / 氨氮 / 总氮 / 总磷</span>}>
        {!model ? <div className="hud-skel quality-pro-trend" /> : model.reductions.some(row => row.values.some(v => v != null)) ? <HudChart height={230} option={model.reduction} /> : <div className="hud-empty quality-pro-trend">暂无同小时配对的进出水数据</div>}
        <div className="quality-pro-note">同小时进出水配对后按日计算（进水浓度合计 − 出水浓度合计）÷ 进水浓度合计；进水≤0或缺测不参与，负削减率保留。此处为浓度削减率，不等同污染负荷削减率。</div>
      </HudPanel>
    </div>
    <div className="quality-pro-note quality-pro-basis">当前厂标准：{state?.standard || '读取中 / 待核对'}。日历分别采用许可证日均限值与瞬时限值，未配置不判定；不足24个小时仅提示观测结果。四项在线因子剔除接口已标记的无效数据，SS / pH 以原始序列展示。瞬时轨采用小时采样峰值，不能证明采样间隔内无超限。标注“待许可证核对”的限值只作研判参考；氨氮冬季限值需结合实际水温核对。国标雷达为一级A参考口径（TP按2006年后建厂），正式考核以有效许可证为准。</div>
  </section>
}

function permitValue(row) { return Number(row?.dailyLimit) > 0 }
