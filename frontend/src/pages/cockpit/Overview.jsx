import React, { useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { api, useApi } from '../../api'
import { useApp } from '../../ctx'
import { Panel, Chart, fmt, Tag } from '../../components/ui'
import { Icon } from '../portal/icons'
import PlantMap from './PlantMap'
import { LIMITS_KEYS, byPlantMap } from './common'
import './cockpit.css'

// 综合驾驶舱：集团/区域视角运营全景（数据：/dashboard/group、/network/stats、/devices/stats、/alarms、/metrics/defs）
const LV = { 1: ['#ff4d4f', '一级'], 2: ['#ff8a3d', '二级'], 3: ['#ffc53d', '三级'] }
const SRC = { ai: 'AI', rule: '规则', video: '视频' }

function Kpi({ ic, k, v, unit, d, cls = '', onClick }) {
  return <div className={'ck-kpi ' + cls + (onClick ? ' click' : '')} onClick={onClick}>
    <div className="ic"><Icon n={ic} s={42} /></div>
    <div className="k">{k}</div><div className="v">{v ?? '--'}{unit && <small>{unit}</small>}</div>{d && <div className="d">{d}</div>}
  </div>
}

export default function Overview() {
  const { ver, setOrgId, org } = useApp()
  const go = useNavigate()
  const dash = useApi(() => api.groupDashboard(), [ver]).data
  const net = useApi(() => api.netStats(), [ver]).data
  const dev = useApi(() => api.deviceStats(), [ver]).data
  const alarms = useApi(() => api.alarms({ status: 'open' }), [ver]).data
  const defs = useApi(() => api.metricDefs(), []).data
  const [rankBy, setRankBy] = useState('kwh_t')

  const limits = useMemo(() => Object.fromEntries((defs || []).map(d => [d.code, d.limit])), [defs])
  const plants = dash?.plants || []
  const bp = byPlantMap(dash?.byPlant?.rows)
  const yd = dash?.yesterday?.rows?.[0] || {}

  // 达标率：昨日各厂四项出水均值 ≤ 限值的比例（厂·指标）
  const comp = useMemo(() => {
    if (!dash || !defs) return null
    let ok = 0, n = 0
    plants.forEach(p => LIMITS_KEYS.forEach(({ k }) => { const v = bp[p.id]?.[k]; if (v != null && limits[k]) { n++; if (v <= limits[k]) ok++ } }))
    return n ? ok / n * 100 : null
  }, [dash, defs])
  const drug = (yd.pac || 0) + (yd.carbon || 0)

  // 30 天趋势
  const trendOpt = useMemo(() => {
    const today = new Date(), p2 = n => String(n).padStart(2, '0')
    const td = `${today.getFullYear()}-${p2(today.getMonth() + 1)}-${p2(today.getDate())}`
    const rows = (dash?.trend?.rows || []).filter(r => r.dim !== td) // 剔除当日不完整数据
    return {
      grid: { left: 46, right: 46, top: 40, bottom: 24 },
      legend: { top: 0, left: 'center', textStyle: { color: '#9cc9f0' }, itemWidth: 12, itemHeight: 8 },
      xAxis: { type: 'category', data: rows.map(r => r.dim.slice(5)), axisLabel: { color: '#7fb0dd', fontSize: 11 } },
      yAxis: [{ type: 'value', name: '万m³', nameTextStyle: { color: '#7fb0dd' } }, { type: 'value', name: '万kWh', nameTextStyle: { color: '#7fb0dd' }, splitLine: { show: false } }],
      series: [
        { name: '处理水量', type: 'bar', barWidth: '55%', data: rows.map(r => +(r.inflow / 1e4).toFixed(2)),
          itemStyle: { color: { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: '#3ff2ff' }, { offset: 1, color: 'rgba(47,180,255,.15)' }] } } },
        { name: '用电量', type: 'line', yAxisIndex: 1, smooth: true, symbol: 'none', data: rows.map(r => +(r.power / 1e4).toFixed(2)),
          lineStyle: { color: '#ffc53d', width: 2 }, itemStyle: { color: '#ffc53d' }, areaStyle: { color: 'rgba(255,197,61,.08)' } },
      ],
    }
  }, [dash])

  // 各厂对标排行
  const RANK = {
    kwh_t: { n: '吨水电耗', u: 'kWh/m³', asc: true, f: p => bp[p.id]?.kwh_t, d: 3 },
    inflow: { n: '处理水量', u: '万m³', f: p => bp[p.id]?.inflow / 1e4, d: 2 },
    load: { n: '负荷率', u: '%', f: p => bp[p.id]?.inflow / (p.capacity * 1e4) * 100, d: 1 },
  }
  const rankOpt = useMemo(() => {
    const R = RANK[rankBy]
    const list = plants.map(p => ({ n: p.shortName, v: R.f(p) })).filter(x => x.v != null && !isNaN(x.v))
      .sort((a, b) => R.asc ? b.v - a.v : a.v - b.v) // 横向条形图自下而上，最优在顶部
    const avg = list.length ? list.reduce((s, x) => s + x.v, 0) / list.length : 0
    return {
      grid: { left: 70, right: 56, top: 22, bottom: 4 }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      xAxis: { type: 'value', show: false }, yAxis: { type: 'category', data: list.map(x => x.n), axisTick: { show: false }, axisLabel: { color: '#cfe8ff' } },
      series: [{ type: 'bar', barWidth: 12, data: list.map(x => +x.v.toFixed(R.d)),
        label: { show: true, position: 'right', color: '#fff', fontFamily: 'monospace' },
        itemStyle: { borderRadius: [0, 6, 6, 0], color: { type: 'linear', x: 0, y: 0, x2: 1, y2: 0, colorStops: [{ offset: 0, color: 'rgba(47,180,255,.25)' }, { offset: 1, color: '#3ff2ff' }] } },
        markLine: { symbol: 'none', label: { formatter: '均值 {c}', color: '#ffc53d', fontSize: 11 }, lineStyle: { color: '#ffc53d', type: 'dashed' }, data: [{ xAxis: +avg.toFixed(R.d) }] } }],
    }
  }, [dash, rankBy])

  // 地图
  const mapItems = useMemo(() => {
    if (!dash) return null
    const orgById = Object.fromEntries((dash.plantOrgs || []).map(o => [o.id, o]))
    const maxCap = Math.max(...plants.map(p => p.capacity), 1)
    const openBy = {}, lv1 = {}
    ;(alarms?.list || []).forEach(a => { openBy[a.plantId] = (openBy[a.plantId] || 0) + 1; if (a.level === 1) lv1[a.plantId] = 1 })
    return plants.map(p => {
      const o = orgById[p.orgId] || {}, r = bp[p.id] || {}
      const bad = LIMITS_KEYS.some(({ k }) => limits[k] && r[k] > limits[k])
      const color = bad ? '#ff4d4f' : lv1[p.id] ? '#ffc53d' : '#3ff2ff'
      return {
        id: p.id, name: p.name, lat: o.lat, lng: o.lng, size: p.capacity / maxCap, color, label: p.shortName,
        popup: `<h4>${p.name}</h4><div>规模 <b>${p.capacity}</b> 万m³/d · ${p.district || ''}</div>
          <div>昨日处理 <b>${fmt(r.inflow / 1e4, 2)}</b> 万m³ · 负荷率 <b>${fmt(r.inflow / (p.capacity * 1e4) * 100, 1)}%</b></div>
          <div>吨水电耗 <b>${fmt(r.kwh_t, 3)}</b> kWh/m³ · 未处理预警 <b>${openBy[p.id] || 0}</b></div>
          <div>出水 COD <b>${fmt(r.cod_out, 1)}</b> 氨氮 <b>${fmt(r.nh3_out, 2)}</b> TN <b>${fmt(r.tn_out, 1)}</b> TP <b>${fmt(r.tp_out, 2)}</b></div>
          <div style="margin-top:6px"><button class="btn" data-enter>进入厂级孪生 ›</button></div>`,
        onEnter: () => { setOrgId(p.orgId); go('/wwtp/twin') },
      }
    })
  }, [dash, alarms, defs])

  // 管网 / 设备
  const sum = (arr, f = x => x.n) => (arr || []).reduce((s, x) => s + f(x), 0)
  const segLen = sum(net?.segments, x => x.len), ws = net?.segments?.find(s => s.k === 'WS'), ys = net?.segments?.find(s => s.k === 'YS')
  const devTotal = sum(dev?.byStatus), devRun = sum(dev?.byStatus?.filter(s => s.status === 'running')), devFault = sum(dev?.byStatus?.filter(s => s.status === 'fault'))
  const devHealth = devTotal ? sum(dev?.byStatus, s => s.n * s.health) / devTotal : null
  const devOpt = useMemo(() => {
    if (!dev) return null
    const ST = [['plant', '厂内'], ['pump', '泵站'], ['rural', '农污']], STS = [['running', '运行', '#2ee6a6'], ['stopped', '备用/停机', '#5b8ff9'], ['maintain', '检修', '#ffc53d'], ['fault', '故障', '#ff4d4f']]
    return {
      grid: { left: 40, right: 10, top: 26, bottom: 4, containLabel: false }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      legend: { top: 0, right: 0, textStyle: { color: '#9cc9f0', fontSize: 11 }, itemWidth: 10, itemHeight: 6 },
      xAxis: { type: 'value', show: false }, yAxis: { type: 'category', data: ST.map(s => s[1]), axisTick: { show: false } },
      series: STS.map(([k, n, c]) => ({ name: n, type: 'bar', stack: 'a', barWidth: 12, itemStyle: { color: c },
        data: ST.map(([t]) => dev.byStatus.find(x => x.stationType === t && x.status === k)?.n || 0) })),
    }
  }, [dev])

  const alarmList = (alarms?.list || []).slice(0, 14)
  const kOk = comp == null ? '' : comp >= 99 ? '' : comp >= 95 ? 'warn' : 'bad'

  return <div className="grid" style={{ gridTemplateRows: '96px 1fr' }}>
    <div className="ck-kpis">
      <Kpi ic="plant" k="接入厂站" v={dash?.plantCount} unit="座" d={org?.name} />
      <Kpi ic="layout" k="总设计规模" v={fmt(dash?.capacity, 1)} unit="万m³/d" d="设计处理能力合计" />
      <Kpi ic="river" k="昨日处理水量" v={fmt(yd.inflow / 1e4, 2)} unit="万m³" d={dash ? `负荷率 ${fmt(yd.inflow / (dash.capacity * 1e4) * 100, 1)}%` : ''} />
      <Kpi ic="trend" k="吨水电耗 kWh/m³" v={fmt(yd.kwh_t, 3)} d={`用电 ${fmt(yd.power / 1e4, 2)} 万kWh`} />
      <Kpi ic="flask" k="昨日药耗" v={fmt(drug / 1e3, 1)} unit="t" d={yd.inflow ? `吨水药耗 ${fmt(drug / yd.inflow * 1e3, 1)} g/m³` : ''} />
      <Kpi ic="shield" k="出水达标率" v={fmt(comp, 1)} unit="%" cls={kOk} d="昨日四项出水均值" />
      <Kpi ic="eye" k="未关闭预警" v={fmt(dash?.openAlarms, 0)} unit="条" cls={dash?.openAlarms > 0 ? 'warn' : ''} d="含已确认处置中" onClick={() => go('/biz/work/alarms?status=active')} />
      <Kpi ic="ai" k="AI 预警" v={fmt(dash?.aiAlarms, 0)} unit="条" d="AI 模型研判未关闭" onClick={() => go('/biz/work/alarms?status=active&source=ai')} />
      <Kpi ic="report" k="待办工单" v={fmt(dash?.pendingWorkOrders, 0)} unit="件" d="未完成工单" onClick={() => go('/biz/work/board')} />
    </div>

    <div className="grid" style={{ gridTemplateColumns: '500px 1fr 480px', minHeight: 0 }}>
      <div className="grid" style={{ gridTemplateRows: '1.15fr 1fr 1fr', minHeight: 0 }}>
        <Panel title="近30天处理水量 / 用电量" bodyStyle={{ padding: '6px 8px', overflow: 'hidden' }}>
          {dash ? <Chart option={trendOpt} /> : <div className="loading">加载中…</div>}
        </Panel>
        <Panel title="排水管网概况" ext={<span>来源：管网台账</span>} bodyStyle={{ overflow: 'hidden' }}>
          {net ? <div className="ck-mini">
            <div><span>管网总长</span><b>{fmt(segLen, 0)}<small>km</small></b></div>
            <div><span>污水 / 雨水管</span><b>{fmt(ws?.len, 0)}<small>/</small>{fmt(ys?.len, 0)}</b></div>
            <div><span>检查井</span><b>{fmt(net.manholes, 0)}<small>座</small></b></div>
            <div><span>泵站</span><b>{fmt(sum(net.pumps), 0)}<small>座</small></b></div>
            <div><span>排口</span><b>{fmt(sum(net.outfalls), 0)}<small>个</small></b></div>
            <div><span>排水户</span><b>{fmt(sum(net.households), 0)}<small>户</small></b></div>
            <div><span>高风险管段</span><b style={{ color: '#ff8a3d' }}>{fmt(net.highRiskSegments, 0)}<small>段</small></b></div>
            <div><span>监测点在线</span><b>{fmt(net.monitorOnline, 0)}<small>/{fmt(net.monitorPoints, 0)}</small></b></div>
            <div><span>农污站点运行</span><b>{fmt(net.rural?.find(r => r.k === 'running')?.n, 0)}<small>/{fmt(sum(net.rural), 0)}</small></b></div>
          </div> : <div className="loading">加载中…</div>}
        </Panel>
        <Panel title="设备概况" ext={devTotal ? <span>完好率 {fmt((devTotal - devFault) / devTotal * 100, 1)}%</span> : null} bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 6, overflow: 'hidden' }}>
          {dev ? <>
            <div className="ck-mini">
              <div><span>设备总数</span><b>{fmt(devTotal, 0)}<small>台</small></b></div>
              <div><span>运行中</span><b style={{ color: '#2ee6a6' }}>{fmt(devRun, 0)}<small>台</small></b></div>
              <div><span>故障 · 平均健康度</span><b><span style={{ color: '#ff4d4f', display: 'inline', fontSize: 20 }}>{fmt(devFault, 0)}</span><small>·</small>{fmt(devHealth, 1)}</b></div>
            </div>
            <div style={{ flex: 1, minHeight: 0 }}><Chart option={devOpt} /></div>
          </> : <div className="loading">加载中…</div>}
        </Panel>
      </div>

      <Panel title="厂站分布" ext={<span>点击厂站查看详情 · 进入厂级孪生</span>} bodyStyle={{ padding: 0, overflow: 'hidden' }}>
        <PlantMap items={mapItems} />
        <div className="ck-map-legend">
          <div><i style={{ background: '#3ff2ff' }} />运行正常</div>
          <div><i style={{ background: '#ffc53d' }} />存在一级未处理预警</div>
          <div><i style={{ background: '#ff4d4f' }} />昨日出水超限</div>
          <div className="muted">圆点大小 = 设计规模</div>
        </div>
        {dash && <div className="ck-map-sum">
          <div>厂站<b>{dash.plantCount}</b></div>
          <div>昨日污泥<b>{fmt(yd.sludge, 0)}<small style={{ fontSize: 12, color: '#6f9cc8' }}> t</small></b></div>
          <div>昨日碳源<b>{fmt(yd.carbon / 1e3, 1)}<small style={{ fontSize: 12, color: '#6f9cc8' }}> t</small></b></div>
        </div>}
      </Panel>

      <div className="grid" style={{ gridTemplateRows: '1fr 1.05fr', minHeight: 0 }}>
        <Panel title="各厂对标排行（昨日）" bodyStyle={{ padding: '4px 8px', overflow: 'hidden' }}
          ext={<div className="ck-seg">{Object.entries(RANK).map(([k, r]) => <button key={k} className={rankBy === k ? 'on' : ''} onClick={() => setRankBy(k)}>{r.n}</button>)}</div>}>
          {dash ? <Chart option={rankOpt} /> : <div className="loading">加载中…</div>}
        </Panel>
        <Panel title="最新预警" ext={<a onClick={() => go('/biz/work/alarms?status=active')} style={{ cursor: 'pointer' }}>全部 {alarms?.total ?? ''} ›</a>} bodyStyle={{ padding: '2px 12px' }}>
          {!alarms ? <div className="loading">加载中…</div> : !alarmList.length ? <div className="empty">暂无未处理预警</div> :
            alarmList.map(a => <div key={a.id} className="ck-alarm" title={a.content} onClick={() => go(`/biz/work/alarms?status=all&id=${a.id}`)}>
              <div className="lv" style={{ background: LV[a.level]?.[0] || '#5b8ff9', boxShadow: `0 0 6px ${LV[a.level]?.[0] || '#5b8ff9'}` }} />
              <div className="bd"><div className="t">{a.title}</div>
                <div className="m"><span>{a.plantName}</span><Tag c={a.source === 'ai' ? 'blue' : a.source === 'video' ? 'orange' : 'gray'}>{SRC[a.source] || a.source}</Tag>
                  <span>{a.category}</span><span style={{ marginLeft: 'auto' }}>{fmtTime(a.createdAt)}</span></div></div>
            </div>)}
        </Panel>
      </div>
    </div>
  </div>
}

export function fmtTime(s) {
  const d = new Date(s); if (isNaN(d)) return ''
  const p = n => String(n).padStart(2, '0')
  return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
}
