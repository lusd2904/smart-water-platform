import { PlantDetail } from '../shared/P5Plant'
import React, { useEffect, useMemo, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { DataTable, Drawer, fmt } from '../../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudChart, HudSeg, HudTag, HudDeepLink, Icon, deepLink } from '../../../components/hud'
import { usePlants, NoPlant, LEG } from '../shared/common'
import { HudPlantPicker, WwTop, WwCap, Loading, Empty } from '../shared/hud'
import { wapi } from '../shared/wapi'
import { w2api, tfmt, dfmt } from '../control/api'
import '../shared/wwtp.css'
import './safety.css'

// 安全应急 /wwtp/safety（E 范式，驾驶舱只读）：顶部厂站条 + 5 张 KPI + 2 行 × 3 列卡片
// 隐患流转、作业票审批、预案台账在业务系统（安全应急）办理，驾驶舱只提供带 plantId / from 的深链
const LV = { normal: ['#34d399', '正常'], warn: ['#fbbf24', '预警'], alarm: ['#f87171', '报警'], offline: ['#7f9bb8', '离线/检修'] }
const HZ_TAG = { 待整改: 'red', 整改中: 'orange', 已整改: 'blue', 已验收: 'green' }
const PM_TAG = { 作业中: 'orange', 待审批: 'amber', 已关闭: 'gray' }
const PLAN_TAG = { 综合预案: 'blue', 专项预案: 'orange' }
const SRC = { video: '视频AI', rule: '规则', ai: 'AI' }
const DEV_ST = { running: ['green', '运行'], stopped: ['gray', '停机'], standby: ['gray', '待机'], fault: ['red', '故障'], maintain: ['amber', '检修'], offline: ['gray', '离线'] }
const AL_ST = { open: ['red', '未处理'], ack: ['amber', '已确认'], processing: ['blue', '处理中'], closed: ['gray', '已关闭'] }
const AL_LV = { 1: ['red', '紧急'], 2: ['orange', '重要'], 3: ['amber', '一般'] }
const tagOf = (m, k) => <HudTag c={m[k]?.[0] || 'gray'}>{m[k]?.[1] || k}</HudTag>
const GAS_C = { h2s: '#fb923c', ch4: '#38bdf8', nh3: '#a78bfa' }
const CORE_GASES = [
  { key: 'h2s', name: '硫化氢 H₂S', unit: 'ppm', min: 0, max: 20, warn: 5, alarm: 10, limit: 'GB 30871/GBZ 2.1：预警 5 · 报警 10 ppm' },
  { key: 'ch4', name: '甲烷 CH₄ (LEL)', unit: '%LEL', min: 0, max: 50, warn: 10, alarm: 25, refLimit: 10, limit: 'GB 30871：准入 <10 · 高报 25 %LEL' },
  { key: 'o2', name: '氧气 O₂', unit: '%', min: 15, max: 25, safe: [19.5, 23.5], limit: 'GB 30871/GB 8958：允许 19.5–23.5%' },
  { key: 'nh3', name: '氨气 NH₃', unit: 'ppm', min: 0, max: 40, warn: 15, alarm: 25, limit: 'GBZ 2.1/50493：预警 15 · 报警 25 ppm' },
]
const HZ_SEG = [{ k: 'open', t: '未验收' }, { k: '待整改', t: '待整改' }, { k: '整改中', t: '整改中' }, { k: 'all', t: '全部' }]

const isOnlineGasDev = g => g && g.level !== 'offline' && !['fault', 'maintain', 'offline'].includes(g.status)
const isGasNumValid = (key, raw) => {
  if (raw == null || raw === '') return false
  const n = Number(raw)
  return Number.isFinite(n) && (key === 'o2' ? n > 0 : n >= 0)
}
const isHazardOverdue = (x, nowTs) => {
  if (!x || x.status === '已验收' || x.status === '已整改') return false
  const dl = new Date(x.deadline).getTime()
  return Number.isFinite(dl) && dl < nowTs
}
const isMajorHazard = x => x?.level === '重大'

function resolveCoreGas(gas, gasList, permitSample) {
  const candidates = []
  for (const dev of gasList || []) {
    if (!isOnlineGasDev(dev)) continue
    const item = (dev.gases || []).find(x => x.gas === gas.key)
    if (item && isGasNumValid(gas.key, item.value)) {
      candidates.push({ value: Number(item.value), source: `在线 ${dev.code}` })
    }
  }
  if (candidates.length) {
    const worst = candidates.reduce((best, cur) => {
      if (gas.safe) {
        const mid = (gas.safe[0] + gas.safe[1]) / 2
        return Math.abs(cur.value - mid) > Math.abs(best.value - mid) ? cur : best
      }
      return cur.value > best.value ? cur : best
    })
    return { valid: true, value: worst.value, source: worst.source }
  }
  if (permitSample && isGasNumValid(gas.key, permitSample[gas.key])) {
    return { valid: true, value: Number(permitSample[gas.key]), source: `作业票 ${permitSample.code}` }
  }
  return { valid: false, value: null, source: '未接入' }
}

function gasMarginState(gas, value) {
  if (gas.safe) {
    const [lo, hi] = gas.safe
    const lowM = value - lo
    const highM = hi - value
    const minM = Math.min(lowM, highM)
    const alarm = value < lo || value > hi
    const warn = !alarm && minM < 0.5
    const marginText = alarm
      ? (value < lo ? `低于下限 ${fmt(lo - value, 1)}%` : `高于上限 ${fmt(value - hi, 1)}%`)
      : `安全余量 +${fmt(minM, 1)}%（距${lowM <= highM ? '缺氧' : '富氧'}限）`
    return { alarm, warn, marginText, tag: alarm ? '超限' : warn ? '临界' : '余量充足' }
  }
  const alarm = value >= gas.alarm
  const warn = !alarm && gas.warn != null && value >= gas.warn
  const ref = gas.refLimit ?? gas.alarm
  let marginText
  if (alarm) {
    marginText = `超报警 +${fmt(value - gas.alarm, 1)} ${gas.unit}`
  } else if (gas.refLimit != null && value >= gas.refLimit) {
    marginText = `超准入 ${fmt(value - gas.refLimit, 1)} · 距高报 ${fmt(gas.alarm - value, 1)} ${gas.unit}`
  } else {
    const margin = ref - value
    const pct = Math.max(0, Math.round((margin / ref) * 100))
    marginText = `安全余量 +${fmt(margin, 1)} ${gas.unit}（${pct}%）`
  }
  return { alarm, warn, marginText, tag: alarm ? '超限' : warn ? '预警' : '余量充足' }
}

export default function Safety() {
  const { plants, pid, plant, setPid } = usePlants()
  const go = useNavigate(), { pathname } = useLocation()
  const [d, setD] = useState(null)
  const [err, setErr] = useState(null)
  const [gasSel, setGasSel] = useState(null)
  const [gs, setGs] = useState(null)
  const [hzF, setHzF] = useState('open')
  const [hzOnlyOverdue, setHzOnlyOverdue] = useState(false)
  const [hzOnlyMajor, setHzOnlyMajor] = useState(false)
  const [plan, setPlan] = useState(null)
  const [rtab, setRtab] = useState('drill')
  const [ev, setEv] = useState(null)

  useEffect(() => {
    if (!pid) return
    setErr(null); setD(null)
    w2api.safety(pid).then(x => { setD(x); setGasSel(s => x.gas.find(g => g.deviceId === s) ? s : x.gas[0]?.deviceId ?? null) }).catch(e => setErr(e.message))
  }, [pid])
  useEffect(() => {
    if (!pid) return
    setEv(null)
    wapi.alarms({ category: '安全', plantId: pid }).then(setEv).catch(() => setEv({ list: [], total: 0 }))
  }, [pid])
  useEffect(() => {
    if (!gasSel) { setGs(null); return }
    setGs(null)
    w2api.gasSeries(gasSel, 24).then(setGs).catch(() => setGs({ series: {} }))
  }, [gasSel])

  const gasOpt = useMemo(() => {
    if (!gs?.series) return null
    const keys = Object.keys(gs.series).sort()
    if (!keys.length) return null
    const t = gs.series[keys[0]].map(p => p[0].slice(6))
    const axN = { color: '#7f9bb8', fontSize: 11 }
    return {
      animation: false,
      grid: { left: 12, right: 14, top: 44, bottom: 10, containLabel: true },
      legend: { ...LEG, top: 0, left: 'center', type: 'scroll', itemGap: 10 },
      tooltip: { trigger: 'axis', confine: true },
      xAxis: { type: 'category', data: t, axisLabel: { color: '#7f9bb8', hideOverlap: true, margin: 8 } },
      yAxis: [
        { type: 'value', name: 'ppm', nameTextStyle: axN, axisLabel: { color: '#7f9bb8', margin: 8 } },
        { type: 'value', name: keys.includes('ch4') ? '%LEL' : '', nameTextStyle: axN, splitLine: { show: false }, axisLabel: { color: '#7f9bb8', margin: 8 } },
      ],
      series: keys.map(k => {
        const lim = gs.limits[k]
        const pos = k === 'h2s' ? 'insideEndTop' : 'insideStartTop'
        return {
          name: `${lim[0]}（${gs.units[k]}）`, type: 'line', smooth: true, symbol: 'none', yAxisIndex: k === 'ch4' ? 1 : 0, data: gs.series[k].map(p => p[1]),
          lineStyle: { color: GAS_C[k], width: 2 }, itemStyle: { color: GAS_C[k] },
          markLine: { symbol: 'none', silent: true, data: [
            { yAxis: lim[1], lineStyle: { color: '#fbbf24', type: 'dashed' }, label: { formatter: `${lim[0]}预警 ${lim[1]}`, color: '#fbbf24', position: pos } },
            { yAxis: lim[2], lineStyle: { color: '#f87171', type: 'dashed' }, label: { formatter: `${lim[0]}报警 ${lim[2]}`, color: '#f87171', position: pos } }] },
        }
      }),
    }
  }, [gs])

  if (plants && !plants.length) return <NoPlant />
  const st = d?.stats || {}
  const gst = d?.gasStat || {}
  const now = Date.now()
  const allHazards = d?.hazards || []
  const overdueCount = allHazards.filter(x => isHazardOverdue(x, now)).length
  const majorCount = allHazards.filter(isMajorHazard).length
  const hz = allHazards.filter(x => {
    if (hzF === 'open' && x.status === '已验收') return false
    if (hzF !== 'all' && hzF !== 'open' && x.status !== hzF) return false
    if (hzOnlyOverdue && !isHazardOverdue(x, now)) return false
    if (hzOnlyMajor && !isMajorHazard(x)) return false
    return true
  })
  const selGas = d?.gas.find(g => g.deviceId === gasSel)
  const onlineGasCount = (d?.gas || []).filter(isOnlineGasDev).length
  const hasPermitReading = p => isGasNumValid('o2', p.o2)
  const permitSample = d?.permits?.find(p => p.status === '作业中' && hasPermitReading(p)) || d?.permits?.find(p => p.status !== '待审批' && hasPermitReading(p))
  const drillsOf = p => (d?.drills || []).filter(x => x.planId === p.id)

  const exportHazardsCsv = () => {
    if (!hz.length) return
    const esc = v => {
      const s = v == null ? '' : String(v)
      return /[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
    }
    const plantName = plant?.name || plant?.shortName || (pid != null ? `厂站#${pid}` : '污水厂')
    const headers = ['厂站', '隐患编号', '隐患等级', '隐患类别', '隐患位置', '隐患描述', '发现人', '整改责任人', '发现日期', '整改期限', '是否超期', '当前状态', '整改完成时间']
    const rows = hz.map(x => [
      plantName,
      x.code || '--',
      x.level || '--',
      x.category || '--',
      x.location || '--',
      x.desc || '--',
      x.finder || '--',
      x.rectifier || '--',
      dfmt(x.foundAt),
      dfmt(x.deadline),
      isHazardOverdue(x, now) ? '超期' : '未超期',
      x.status || '--',
      x.doneAt ? tfmt(x.doneAt, true) : '--',
    ])
    const lines = [headers.map(esc).join(','), ...rows.map(r => r.map(esc).join(','))]
    const blob = new Blob(['\uFEFF' + lines.join('\r\n')], { type: 'text/csv;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `${plant?.shortName || '污水厂'}_安全隐患_${new Date().toISOString().slice(0, 10)}.csv`
    document.body.appendChild(a)
    a.click()
    a.remove()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  }

  const chipStyle = active => ({
    display: 'inline-flex', alignItems: 'center', gap: 4, height: 24, padding: '0 9px',
    borderRadius: 99, fontSize: 11.5, fontFamily: 'inherit', cursor: 'pointer', whiteSpace: 'nowrap',
    border: active ? '1px solid rgba(248, 113, 113, .65)' : '1px solid rgba(148, 195, 240, .24)',
    background: active ? 'rgba(248, 113, 113, .2)' : 'rgba(8, 20, 40, .62)',
    color: active ? '#fecaca' : '#cbd5e1',
  })
  const actionBtnStyle = disabled => ({
    display: 'inline-flex', alignItems: 'center', gap: 4, height: 24, padding: '0 9px',
    borderRadius: 6, fontSize: 11.5, fontFamily: 'inherit', cursor: disabled ? 'not-allowed' : 'pointer',
    whiteSpace: 'nowrap', opacity: disabled ? 0.45 : 1,
    border: '1px solid rgba(56, 189, 248, .32)', background: 'rgba(13, 30, 56, .75)', color: '#bae6fd',
  })

  return <div className="ww-e sf">
    <WwTop style={{ gridColumn: '1/-1' }} left={<>
      <HudPlantPicker plants={plants} pid={pid} setPid={setPid} />
      <PlantDetail kind="safety" pid={pid} />
      {d && <>{['alarm', 'warn', 'normal', 'offline'].map(k => <WwCap key={k} k={<><i className="sf-dot" style={{ background: LV[k][0] }} />{LV[k][1]}</>} v={gst[k] || 0} unit="台" color={k === 'alarm' && gst[k] ? LV.alarm[0] : undefined} />)}
        <WwCap k="安全管理人员" v={st.safetyStaff ?? '--'} unit="人" />
        <WwCap k="安全类预警（未关闭）" v={st.safetyAlarmOpen ?? '--'} unit="条" color={st.safetyAlarmOpen ? 'var(--hud-warn)' : undefined} /></>}
    </>} right={<HudDeepLink inline to="/biz/safety/hazards" params={{ plantId: pid, src: 'plant' }}>隐患 / 作业票 / 预案：去业务系统办理</HudDeepLink>} />

    <HudKpis style={{ gridColumn: '1/-1' }}>
      <HudKpi k="有毒有害气体监测" icon="wind" kind="dual" sv={[
        { k: '检测仪', v: d ? d.gas.length : null, n: 0, unit: '台' },
        { k: '预警 / 报警', v: d ? (gst.warn || 0) + (gst.alarm || 0) : null, n: 0, unit: '台', color: (gst.warn || 0) + (gst.alarm || 0) ? 'var(--hud-warn)' : 'var(--hud-ok)' },
      ]} />
      <HudKpi k="有限空间作业票" icon="clipboard" kind="dual" sv={[
        { k: '作业中', v: st.permitActive, n: 0, unit: '张', color: 'var(--hud-orange)' },
        { k: '待审批', v: st.permitPending, n: 0, unit: '张', color: 'var(--hud-warn)' },
      ]} />
      <HudKpi k="未闭环隐患" icon="alert" v={st.hazardOpen} n={0} unit="项" color="var(--hud-danger)" sub={d ? `超期 ${st.hazardOverdue ?? '--'} 项` : null} />
      <HudKpi k="隐患整改率" icon="checkSq" kind="gauge" v={st.hazardRate} pct={st.hazardRate || 0} n={1} unit="%" ringColor="var(--hud-ok)" color="var(--hud-ok)"
        sub={d ? `累计 ${st.hazardTotal ?? '--'} 项` : null} />
      <HudKpi k="应急准备" icon="shield" kind="dual" sv={[
        { k: '应急预案', v: st.planCount, n: 0, unit: '项' },
        { k: '近一年演练', v: st.drillDone, n: 0, unit: '次', color: 'var(--hud-primary)' },
      ]} />
    </HudKpis>

    {err ? <div className="sf-err"><Empty text={`加载失败：${err}`} /></div> : <>
      <HudPanel title="有限空间气体余量与国标阈值" icon="wind" ext={<HudDeepLink inline to="/biz/safety/permits" params={{ plantId: pid, src: 'plant' }}>作业票闭环</HudDeepLink>} bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
        {!d ? <Loading /> : <div style={{ display: 'flex', flexDirection: 'column', gap: 8, flex: 1, minHeight: 0 }}>
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(2, minmax(0, 1fr))', gap: 7, flex: 'none' }}>
            {CORE_GASES.map(g => <CoreGasGauge key={g.key} gas={g} resolved={resolveCoreGas(g, d.gas, permitSample)} />)}
          </div>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8, fontSize: 11, color: '#7f9bb8', flex: 'none' }}>
            <span>{`在线 ${onlineGasCount}/${d.gas.length} 台 · ${permitSample ? '作业票 ' + permitSample.code : '暂无已检作业票'}`}</span>
            <span title="缺测测点明确显示未接入，不假造零值；准入校验以作业票与现场复测为准">国标参考 · 缺测显示未接入</span>
          </div>
          {!d.gas.length ? <Empty text="本厂未配置气体检测仪" /> :
            <div className="ww-scroll sf-gas">{d.gas.map(g => <div key={g.deviceId} className={'it' + (g.deviceId === gasSel ? ' sel' : '')} onClick={() => setGasSel(g.deviceId)}>
              <i className="sf-dot" style={{ background: LV[g.level][0] }} />
              <div className="nm"><div title={g.name}>{g.name.replace(g.unit, '')}</div><small>{g.unit} · <span className="num">{g.code}</span></small></div>
              {g.level === 'offline' ? <div className="vals"><span className="t-muted" style={{ fontSize: 11 }}>未接入</span>{tagOf(DEV_ST, g.status)}</div> : <>
                <div className="vals">{g.gases.map(x => {
                  const hasVal = isGasNumValid(x.gas, x.value)
                  if (!hasVal) {
                    return <span key={x.gas} style={{ color: '#7f9bb8' }} title={`${x.name} 当前未接入（缺测）`}>{x.name}<b style={{ fontSize: 12 }}>未接入</b></span>
                  }
                  const val = Number(x.value)
                  const margin = x.alarm != null ? Number(x.alarm) - val : null
                  const tip = `${x.name} ${fmt(val, 1)} ${x.unit} · 预警 ${x.warn} / 报警 ${x.alarm} ${x.unit}${margin != null ? ` · 余量 ${fmt(margin, 1)} ${x.unit}` : ''}`
                  return <span key={x.gas} style={{ color: LV[x.level][0] }} title={tip}>{x.name}<b className="num">{fmt(val, 1)}</b><small>{x.unit}</small></span>
                })}</div>
                <HudTag c={g.level === 'alarm' ? 'red' : g.level === 'warn' ? 'amber' : 'green'}>{LV[g.level][1]}</HudTag>
              </>}
            </div>)}</div>}
        </div>}
      </HudPanel>

      <HudPanel title={<>隐患排查治理{d && <span className="t-muted sf-ttl"> · 闭环 {(st.hazardTotal || 0) - (st.hazardOpen || 0)}/{st.hazardTotal || 0}</span>}</>} icon="shield" bodyStyle={{ display: 'flex', flexDirection: 'column', padding: '6px 10px' }}
        ext={<span className="ww-row"><HudSeg items={HZ_SEG} value={hzF} onChange={setHzF} />
          <HudDeepLink inline to="/biz/safety/hazards" params={{ plantId: pid, src: 'plant' }}>办理</HudDeepLink></span>}>
        {d && <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6, flexWrap: 'wrap', marginBottom: 6, flex: 'none' }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
            <button type="button" style={chipStyle(hzOnlyOverdue)} aria-pressed={hzOnlyOverdue} onClick={() => setHzOnlyOverdue(v => !v)}>
              <Icon n="clock" s={12} c={hzOnlyOverdue ? '#f87171' : '#92b2d0'} />仅看逾期 <span className="num">({overdueCount})</span>
            </button>
            <button type="button" style={chipStyle(hzOnlyMajor)} aria-pressed={hzOnlyMajor} onClick={() => setHzOnlyMajor(v => !v)}>
              <Icon n="alert" s={12} c={hzOnlyMajor ? '#f87171' : '#92b2d0'} />重大隐患 <span className="num">({majorCount})</span>
            </button>
            {(hzOnlyOverdue || hzOnlyMajor) && <button type="button" onClick={() => { setHzOnlyOverdue(false); setHzOnlyMajor(false) }}
              style={{ border: 0, background: 'none', color: '#7dd3fc', fontSize: 11.5, cursor: 'pointer', padding: '0 4px', fontFamily: 'inherit' }}>重置</button>}
          </div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
            <button type="button" style={actionBtnStyle(false)} onClick={() => go(deepLink('/biz/safety/permits', { plantId: pid, src: 'plant' }, pathname))}>
              <Icon n="clipboard" s={12} />危险作业票
            </button>
            <button type="button" style={actionBtnStyle(false)} onClick={() => go(deepLink('/biz/safety/plans', { plantId: pid }, pathname))}>
              <Icon n="book" s={12} />应急预案库
            </button>
            <button type="button" style={actionBtnStyle(!hz.length)} disabled={!hz.length} onClick={exportHazardsCsv} title={hz.length ? `导出当前 ${hz.length} 条隐患台账 CSV` : '当前无可导出隐患'}>
              <Icon n="file" s={12} />导出安全隐患 CSV
            </button>
          </div>
        </div>}
        {!d ? <Loading /> : !hz.length ? <Empty text={hzOnlyOverdue || hzOnlyMajor ? '当前快筛条件下暂无隐患' : '暂无符合条件的隐患'} /> : <div className="ww-scroll"><DataTable rows={hz} columns={[
          { k: 'code', t: '编号', w: 76, r: x => <span className="num">{x.code}</span> },
          { k: 'level', t: '等级', w: 50, r: x => <HudTag c={x.level === '一般' ? 'amber' : 'red'}>{x.level}</HudTag> },
          { k: 'category', t: '类别', w: 66 },
          { k: 'desc', t: '隐患描述', r: x => <span title={x.desc}><span className="t-muted">{x.location}：</span>{x.desc}</span> },
          { k: 'deadline', t: '整改期限', w: 92, r: x => { const late = isHazardOverdue(x, now); return <span className="num" style={{ color: late ? 'var(--hud-danger)' : undefined }}>{dfmt(x.deadline).slice(5)}{late && <small style={{ marginLeft: 4, color: 'var(--hud-danger)' }}>超期</small>}</span> } },
          { k: 'rectifier', t: '责任人', w: 58 },
          { k: 'status', t: '状态', w: 66, r: x => <HudTag c={HZ_TAG[x.status] || 'gray'}>{x.status}</HudTag> },
          { k: 'op', t: '办理', w: 60, r: x => x.status !== '已验收' ? <HudDeepLink inline to="/biz/safety/hazards" params={{ plantId: pid, src: 'plant', id: x.id }}>办理</HudDeepLink> : <span className="t-muted">闭环</span> },
        ]} /></div>}
      </HudPanel>

      <HudPanel title="应急预案库" icon="book" bodyStyle={{ display: 'flex', flexDirection: 'column' }}
        ext={<HudDeepLink inline to="/biz/safety/plans" params={{ plantId: pid }}>预案台账</HudDeepLink>}>
        {!d ? <Loading /> : !d.plans?.length ? <Empty text="暂无应急预案" /> :
          <div className="ww-scroll"><div className="sf-plans">{d.plans.map(p => <div key={p.id} className="it" onClick={() => setPlan(p)} title="点击查看处置流程">
            <div className="hd"><HudTag c={PLAN_TAG[p.kind] || 'green'}>{p.kind}</HudTag><span className="lvl">{p.level} 级响应</span></div>
            <div className="nm" title={p.name}>{p.name}</div>
            <div className="sub">修订 <span className="num">{dfmt(p.revisedAt)}</span> · {p.owner}</div>
          </div>)}</div></div>}
      </HudPanel>

      <HudPanel title={<>气体 24h 曲线 · <span style={{ color: 'var(--hud-aqua)' }}>{selGas?.name || '--'}</span></>} icon="chart" ext={selGas && <span>{selGas.unit}</span>}>
        {!d ? <div className="hud-skel" style={{ flex: 1 }} /> : !gasSel ? <Empty text="请选择检测仪" /> : !gs ? <div className="hud-skel" style={{ flex: 1 }} /> : gasOpt ? <HudChart option={gasOpt} /> : <Empty text="无在线数据" />}
      </HudPanel>

      <HudPanel title={<>有限空间作业票{st.permit30d != null && <span className="t-muted sf-ttl"> · 近 30 天 <span className="num">{st.permit30d}</span> 张</span>}</>} icon="clipboard"
        bodyStyle={{ display: 'flex', flexDirection: 'column', padding: '6px 10px' }}
        ext={<span className="ww-row"><span>作业前检测：O₂ 19.5–23.5% · H₂S &lt; 10ppm · CH₄ &lt; 10%LEL</span>
          <HudDeepLink inline to="/biz/safety/permits" params={{ plantId: pid, src: 'plant' }}>审批办理</HudDeepLink></span>}>
        {!d ? <Loading /> : !d.permits?.length ? <Empty text="暂无作业票" /> : <div className="ww-scroll"><DataTable rows={d.permits} columns={[
          { k: 'code', t: '票号', w: 112, r: x => <span className="num">{x.code}</span> },
          { k: 'place', t: '作业地点', r: x => <span>{x.place} <span className="t-muted">· {x.workType}</span></span> },
          { k: 'people', t: '作业/监护', w: 120, r: x => <span>{x.applicant}<span className="t-muted"> 等{x.workers}人 / </span>{x.guardian}</span> },
          { k: 'gas', t: 'O₂% / H₂S / CH₄ / CO', w: 162, r: x => x.status === '待审批' ? <span className="t-muted">待检测</span> : <span className="num">
            {isGasNumValid('o2', x.o2) ? <span style={{ color: x.o2 < 19.5 || x.o2 > 23.5 ? 'var(--hud-danger)' : 'var(--hud-ok)' }}>{x.o2}</span> : <span className="t-muted">未接入</span>}
            {' / '}
            {isGasNumValid('h2s', x.h2s) ? <span style={{ color: x.h2s >= 10 ? 'var(--hud-danger)' : x.h2s >= 5 ? 'var(--hud-warn)' : 'var(--hud-ok)' }}>{x.h2s}</span> : <span className="t-muted">未接入</span>}
            {' / '}
            {isGasNumValid('ch4', x.ch4) ? <span style={{ color: x.ch4 >= 10 ? 'var(--hud-danger)' : 'var(--hud-ok)' }}>{x.ch4}</span> : <span className="t-muted">未接入</span>}
            {' / '}
            {isGasNumValid('co', x.co) ? <span>{x.co}</span> : <span className="t-muted">未接入</span>}
          </span> },
          { k: 'startAt', t: '开始时间', w: 96, r: x => <span className="num">{tfmt(x.startAt)}</span> },
          { k: 'status', t: '状态', w: 64, r: x => <HudTag c={PM_TAG[x.status] || 'gray'}>{x.status}</HudTag> },
        ]} /></div>}
      </HudPanel>

      <HudPanel title={rtab === 'drill' ? <>应急演练记录{st.drillPlan != null && <span className="t-muted sf-ttl"> · 计划中 <span className="num">{st.drillPlan}</span> 次</span>}</> : '视频 AI / 安全类事件'}
        icon={rtab === 'drill' ? 'flag' : 'camera'} bodyStyle={{ display: 'flex', flexDirection: 'column', padding: '6px 10px' }}
        ext={<HudSeg items={[{ k: 'drill', t: '演练记录' }, { k: 'ev', t: `安全事件${ev ? `（${ev.total}）` : ''}` }]} value={rtab} onChange={setRtab} />}>
        {rtab === 'drill' ? (!d ? <Loading /> : !d.drills?.length ? <Empty text="近一年无演练记录" /> : <div className="ww-scroll sf-drill"><DataTable rows={d.drills} columns={[
          { k: 'date', t: '日期', w: 86, r: x => <span className="num">{dfmt(x.date)}</span> },
          { k: 'name', t: '演练', r: x => <span title={x.issues}>{x.name}<span className="t-muted"> · {x.kind}</span></span> },
          { k: 'participants', t: '人数', w: 44, r: x => <span className="num">{x.participants}</span> },
          { k: 'score', t: '评分', w: 56, r: x => x.status === '计划中' ? <HudTag c="blue">计划中</HudTag> : <span className="num" style={{ color: x.score >= 90 ? 'var(--hud-ok)' : x.score >= 80 ? 'var(--hud-warn)' : 'var(--hud-orange)' }}>{fmt(x.score, 1)}</span> },
        ]} /></div>)
        : !ev ? <Loading /> : !ev.list.length ? <Empty text="近期无安全类事件" /> :
          <div className="ww-scroll sf-ev">{ev.list.map(a => <div key={a.id} className="it">
            <div className="shot"><Icon n={a.source === 'video' ? 'camera' : a.source === 'ai' ? 'bot' : 'sliders'} s={18} /><span>{SRC[a.source] || a.source}</span></div>
            <div className="t"><div>{tagOf(AL_LV, a.level)} {a.title}</div>
              <div className="c" title={a.content}>{a.content}</div>
              <div className="c"><span className="num">{tfmt(a.createdAt)}</span> · {tagOf(AL_ST, a.status)}
                <HudDeepLink inline to="/biz/work/alarms" params={{ id: a.id, plantId: pid }} style={{ marginLeft: 8 }}>去业务系统处置</HudDeepLink></div></div>
          </div>)}</div>}
      </HudPanel>
    </>}

    {plan && <Drawer title={<>{plan.name} <HudTag c={PLAN_TAG[plan.kind] || 'green'}>{plan.kind}</HudTag></>} onClose={() => setPlan(null)} width={620}>
      <div className="sf-plan">
        <div className="kv"><span>编号</span><b className="num">{plan.code}</b><span>响应级别</span><b>{plan.level} 级</b><span>责任人</span><b>{plan.owner}</b><span>修订日期</span><b className="num">{dfmt(plan.revisedAt)}</b></div>
        <h4><Icon n="target" s={14} />适用范围</h4><p>{plan.summary}</p>
        <h4><Icon n="route" s={14} />处置流程</h4>
        <ol>{plan.steps.split('；').map((s, i) => <li key={i}><i className="num">{i + 1}</i>{s}</li>)}</ol>
        <h4><Icon n="box" s={14} />应急资源</h4><p>{plan.resources}</p>
        <h4><Icon n="flag" s={14} />演练情况</h4>
        {drillsOf(plan).length ? <ul>{drillsOf(plan).map(x =>
          <li key={x.id}><span className="num">{dfmt(x.date)}</span> {x.kind}，{x.participants} 人参加，评分 {fmt(x.score, 1)}；发现问题：{x.issues}</li>)}</ul> : <p className="t-muted">近一年未组织该预案演练</p>}
        <div className="ft"><HudDeepLink inline to="/biz/safety/plans" params={{ id: plan.id, plantId: pid }}>预案修订：去业务系统办理</HudDeepLink></div>
      </div>
    </Drawer>}
  </div>
}

function CoreGasGauge({ gas, resolved }) {
  const { valid, value, source } = resolved
  const state = valid ? gasMarginState(gas, value) : null
  const alarm = state?.alarm || false
  const warn = state?.warn || false
  const pct = valid ? Math.max(0, Math.min(100, (value - gas.min) / (gas.max - gas.min) * 100)) : 0
  const color = !valid ? '#7f9bb8' : alarm ? '#f87171' : warn ? '#fbbf24' : '#34d399'
  const at = n => Math.max(0, Math.min(100, (n - gas.min) / (gas.max - gas.min) * 100))
  const band = gas.safe
    ? `linear-gradient(90deg, rgba(248,113,113,.4) 0 ${at(gas.safe[0])}%, rgba(52,211,153,.35) ${at(gas.safe[0])}% ${at(gas.safe[1])}%, rgba(248,113,113,.4) ${at(gas.safe[1])}% 100%)`
    : gas.warn != null
      ? `linear-gradient(90deg, rgba(52,211,153,.35) 0 ${at(gas.warn)}%, rgba(251,191,36,.45) ${at(gas.warn)}% ${at(gas.alarm)}%, rgba(248,113,113,.45) ${at(gas.alarm)}% 100%)`
      : `linear-gradient(90deg, rgba(52,211,153,.35) 0 ${at(gas.alarm)}%, rgba(248,113,113,.45) ${at(gas.alarm)}% 100%)`
  return <div style={{ minWidth: 0, padding: '6px 9px 5px', border: '1px solid rgba(148,195,240,.16)', borderRadius: 8, background: 'rgba(8,20,40,.55)' }}>
    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 6 }}>
      <span style={{ color: '#cbd5e1', fontSize: 12, whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>{gas.name}</span>
      <HudTag c={!valid ? 'gray' : alarm ? 'red' : warn ? 'amber' : 'green'}>{!valid ? '未接入' : state.tag}</HudTag>
    </div>
    <div style={{ display: 'flex', alignItems: 'baseline', justifyContent: 'space-between', gap: 6, marginTop: 2 }}>
      <div className="num" style={{ color, fontSize: valid ? 19 : 14, lineHeight: 1.2, fontWeight: valid ? 600 : 500 }}>
        {valid ? fmt(value, 1) : '未接入'}
        <small style={{ marginLeft: 4, color: '#7f9bb8', fontSize: 11, fontWeight: 400 }}>{gas.unit}</small>
      </div>
      <span style={{ color: '#7f9bb8', fontSize: 10, whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }} title={source}>{source}</span>
    </div>
    <div style={{ position: 'relative', height: 7, margin: '6px 0 4px', borderRadius: 99, background: band }}>
      {gas.warn != null && <i style={{ position: 'absolute', left: `${at(gas.warn)}%`, top: -2, height: 11, borderLeft: '1px dashed rgba(251,191,36,.85)' }} />}
      {gas.safe ? gas.safe.map(v => <i key={v} style={{ position: 'absolute', left: `${at(v)}%`, top: -2, height: 11, borderLeft: '1px dashed rgba(226,232,240,.8)' }} />) : <i style={{ position: 'absolute', left: `${at(gas.alarm)}%`, top: -2, height: 11, borderLeft: '1px dashed rgba(248,113,113,.9)' }} />}
      {valid && <i style={{ position: 'absolute', left: `${pct}%`, top: -3, width: 3, height: 13, borderRadius: 2, background: '#f8fafc', boxShadow: `0 0 8px ${color}`, transform: 'translateX(-50%)' }} />}
    </div>
    <div style={{ color: !valid ? '#7f9bb8' : alarm ? '#fca5a5' : warn ? '#fde68a' : '#86efac', fontSize: 10.5, whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}
      title={valid ? state.marginText : '测点未接入，不以零值替代'}>
      {valid ? state.marginText : '安全余量：未接入（缺测不计零值）'}
    </div>
    <div style={{ color: '#8ea5c2', fontSize: 10, whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }} title={gas.limit}>{gas.limit}</div>
  </div>
}
