// 一体化调度（T23 C 范式）：顶部 KPI + 面板网格。厂—站—网拓扑、各厂进水负荷率（实测 + 6h 预测）、AI 调度建议 → 生成调度指令草稿
// T22-3：确认下发/驳回/执行/完成已迁到业务系统「工单任务 › 调度指令台账」(/biz/order/dispatch)，此处指令表只读
import React, { useMemo, useState } from 'react'
import { DataTable, fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudBar, HudSeg, HudTag, HudAiCard, HudChart, HudDeepLink } from '../../components/hud'
import { useApi } from '../../api'
import { dapi } from './api'
import { MiniPager, aiProps, useToast, PUMP_KIND } from './common'
import './drainage.css'
import './drainage-hud.css'

const SIZE = 8
const ST = { draft: ['gray', '草稿·待确认'], issued: ['blue', '已下发'], executing: ['yellow', '执行中'], done: ['green', '已完成'], rejected: ['red', '已驳回'] }
const loadColor = v => v > 100 ? '#ff4d4f' : v > 90 ? '#ff8a3d' : v > 75 ? '#ffc53d' : '#2ee6a6'
const loadC = v => v > 100 ? 'danger' : v > 90 ? 'warn' : 'ok'

export default function Dispatch() {
  const ov = useApi(() => dapi.dispatchOverview(), [])
  const [page, setPage] = useState(1)
  const [st, setSt] = useState('')
  const [ver, setVer] = useState(0)
  const orders = useApi(() => dapi.dispatchOrders({ page, size: SIZE, status: st }), [page, st, ver])
  const [done, setDone] = useState({})
  const [plantSel, setPlantSel] = useState(null)
  const [toast, say] = useToast()
  const d = ov.data

  const graphO = useMemo(() => {
    if (!d) return null
    const maxV = Math.max(1, ...d.links.map(l => l.value))
    // 固定布局：厂站均布在椭圆上，泵站/调蓄池环绕所属厂站（避免力导向随机飘出画布）
    const plants = d.nodes.filter(n => n.type === 'plant')
    const pos = {}, np = plants.length
    plants.forEach((p, i) => {
      const a = np === 1 ? 0 : -Math.PI / 2 + i * 2 * Math.PI / np
      pos[p.id] = np === 1 ? [500, 300] : [500 + 360 * Math.cos(a), 300 + 200 * Math.sin(a)]
    })
    const kids = {}
    d.nodes.filter(n => n.type !== 'plant').forEach(n => { (kids[n.plant] = kids[n.plant] || []).push(n) })
    Object.entries(kids).forEach(([pid, arr]) => {
      const c = pos['p' + pid] || [500, 300], R = np === 1 ? 210 : np <= 3 ? 130 : 88
      arr.forEach((n, j) => { const a = j * 2 * Math.PI / arr.length + 0.3; pos[n.id] = [c[0] + R * Math.cos(a), c[1] + R * 0.8 * Math.sin(a)] })
    })
    return {
      tooltip: { trigger: 'item', formatter: p => p.dataType === 'edge' ? `${p.data.sname} → ${p.data.tname}<br/>估算流量 ${fmt(p.data.value, 0)} m³/h`
        : p.data.type === 'plant' ? `<b>${p.data.name}</b><br/>进水 ${fmt(p.data.value, 0)} m³/h · 负荷率 ${fmt(p.data.load, 1)}%`
          : `<b>${p.data.name}</b><br/>${PUMP_KIND[p.data.type] || '泵站汇总'}${p.data.level != null ? ` · 前池 ${p.data.level}m` : ''}<br/>规模 ${fmt(p.data.value, 0)} m³/h` },
      legend: { data: ['污水厂', '污水提升泵站', '调蓄池', '一体化泵站', '其余泵站'], top: 0, right: 10, itemWidth: 10, itemHeight: 10 },
      series: [{
        type: 'graph', layout: 'none', roam: true, top: 40, bottom: 20, left: 30, right: 30,
        categories: [{ name: '污水厂' }, { name: '污水提升泵站' }, { name: '调蓄池' }, { name: '一体化泵站' }, { name: '其余泵站' }].map((c, i) => ({ ...c, itemStyle: { color: ['#3ff2ff', '#2ee6a6', '#b37feb', '#2fb4ff', '#5a7fa8'][i] } })),
        label: { show: true, color: '#cfe8ff', fontSize: 11, formatter: p => p.data.type === 'plant' ? `${p.data.name}\n${fmt(p.data.load, 0)}%` : '' },
        lineStyle: { color: 'source', curveness: 0.15, opacity: 0.75 },
        emphasis: { focus: 'adjacency', label: { show: true, formatter: '{b}' } },
        data: d.nodes.map(n => ({ ...n, x: pos[n.id]?.[0], y: pos[n.id]?.[1], category: { plant: 0, sewage: 1, storage: 2, integrated: 3, group: 4 }[n.type] ?? 4,
          symbolSize: n.type === 'plant' ? 46 : n.type === 'group' ? 16 : 9 + Math.min(10, n.value / 600),
          itemStyle: n.type === 'plant' ? { color: loadColor(n.load), borderColor: '#fff', borderWidth: 1 }
            : n.status === 'fault' ? { color: '#ff4d4f' } : n.status && n.status !== 'running' ? { color: '#5a7fa8' } : undefined,
          label: n.type === 'plant' ? { show: true, position: 'inside', fontSize: 11, color: '#021028', fontWeight: 700 } : undefined })),
        links: d.links.map(l => ({ ...l, sname: d.nodes.find(n => n.id === l.source)?.name, tname: d.nodes.find(n => n.id === l.target)?.name,
          lineStyle: { width: 0.6 + 6 * l.value / maxV } })),
      }],
    }
  }, [d])

  const plants = d?.plants || []
  const cur = plants.find(p => p.id === plantSel) || plants[0]
  const loadO = useMemo(() => cur && {
    grid: { left: 40, right: 16, top: 30, bottom: 24 }, tooltip: { trigger: 'axis', valueFormatter: v => fmt(v, 1) + '%' },
    legend: { top: 0, right: 10, itemWidth: 12, itemHeight: 8 },
    xAxis: { type: 'time', axisLabel: { fontSize: 10, formatter: '{HH}:00' } },
    yAxis: { type: 'value', name: '%', min: v => Math.floor(Math.min(50, v.min) / 10) * 10 },
    series: [
      { name: '实测负荷率', type: 'line', showSymbol: false, smooth: true, data: cur.series.map(x => [x.ts, x.v]), lineStyle: { color: '#3ff2ff' }, areaStyle: { color: { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: 'rgba(63,242,255,.3)' }, { offset: 1, color: 'rgba(63,242,255,0)' }] } },
        markLine: { silent: true, symbol: 'none', lineStyle: { color: '#ff4d4f', type: 'dashed' }, label: { color: '#ff4d4f', formatter: '设计 100%', position: 'insideEndTop' }, data: [{ yAxis: 100 }] } },
      { name: '预测（6h）', type: 'line', showSymbol: true, symbolSize: 4, smooth: true, data: [cur.series.length ? [cur.series[cur.series.length - 1].ts, cur.series[cur.series.length - 1].v] : null, ...cur.forecast.map(x => [x.ts, x.v])].filter(Boolean), lineStyle: { color: '#ff8a3d', type: 'dashed' }, itemStyle: { color: '#ff8a3d' } },
    ],
  }, [cur])

  // 写操作：采纳 AI 建议 → 生成调度指令草稿（下发在业务系统确认）
  const issue = (s, i) => {
    if (!s.targets?.length) return Promise.resolve()
    return dapi.dispatchCreate({ reason: s.conclusion, fromAi: true, targets: s.targets.map(t => ({ type: t.type, id: t.id, command: t.command })) })
      .then(r => { say(`已生成 ${r.length} 条调度指令草稿，请在业务系统「调度指令台账」确认下发`); setDone(x => ({ ...x, [i]: true })); setVer(v => v + 1); setSt(''); setPage(1) })
      .catch(e => { say('生成失败：' + e.message, true); throw e })
  }

  const sugg = d?.suggestions || []
  const over = plants.filter(p => p.peak > 100).length
  const cols = [
    { k: 'code', t: '指令号', w: 128, r: r => <span className="num">{r.code}</span> },
    { k: 'targetName', t: '调度对象', r: r => <span title={r.plantName}>{r.targetName}</span> },
    { k: 'command', t: '指令', r: r => <span style={{ display: 'inline-block', maxWidth: 170, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', verticalAlign: 'middle' }} title={r.reason}>{r.command}</span> },
    { k: 'issuer', t: '下达人', r: r => <>{r.issuer}{r.fromAi && <> <HudTag c="ai">AI</HudTag></>}</> },
    { k: 'status', t: '状态', r: r => <HudTag c={ST[r.status]?.[0] || 'gray'}>{ST[r.status]?.[1] || r.status}</HudTag> },
  ]

  return <div className="drh-c">
    {toast}
    <HudKpis>
      <HudKpi k="调度厂站" icon="factory" v={d ? plants.length : null} n={0} unit="座" sub={`中途泵站/调蓄池 ${plants.reduce((a, b) => a + b.stations, 0)} 座`} />
      <HudKpi k="运行中泵站" icon="pump" v={d ? plants.reduce((a, b) => a + b.running, 0) : null} n={0} unit="座" color="var(--hud-ok)" />
      <HudKpi k="总进水" icon="drop" v={d ? plants.reduce((a, b) => a + b.inflow, 0) * 24 / 10000 : null} n={1} unit="万m³/d" sub="按当前小时折算" />
      <HudKpi k="预计超负荷厂站" icon="alert" v={d ? over : null} n={0} unit="座" color={over ? 'var(--hud-danger)' : 'var(--hud-ok)'} glow={over ? 'danger' : undefined} sub="未来 6h 峰值 >100%" />
      <HudKpi k="近 6h 面雨量" icon="cloudRain" v={d?.recentRain} n={1} unit="mm" />
    </HudKpis>
    <div className="drh-grid" style={{ gridTemplateColumns: 'minmax(0,1fr) 640px' }}>
      <div className="drh-col">
        <HudPanel title="厂—站—网调度拓扑" icon="route" ext={<span>节点颜色：厂=负荷率，站=类型/状态 · 连线粗细=估算流量 · 可拖拽缩放</span>} flex={1}>
          {ov.error ? <div className="hud-empty">{ov.error}</div>
            : graphO ? (d.nodes.length ? <HudChart option={graphO} onClick={p => p.data?.type === 'plant' && setPlantSel(+p.data.id.slice(1))} /> : <div className="hud-empty">暂无调度拓扑数据</div>)
              : <div className="hud-skel" style={{ flex: 1 }} />}
        </HudPanel>
        <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 14, height: 290, flex: 'none', minHeight: 0 }}>
          <HudPanel title="各厂进水负荷率" icon="gauge" ext={<span>条=当前 · 括号=6h 预测峰值 · 刻度=设计 100%</span>}>
            <div className="drh-scroll">
              {!d ? <div className="hud-skel" style={{ height: 160 }} />
                : !plants.length ? <div className="hud-empty">暂无厂站负荷数据</div>
                  : plants.map(p => <div key={p.id} style={{ opacity: cur?.id === p.id ? 1 : 0.78 }}>
                    <HudBar name={`${p.short}（峰 ${fmt(p.peak, 0)}%）`} v={p.load} limit={100} max={120} unit="%" n={0} c={loadC(Math.max(p.load, p.peak))} onClick={() => setPlantSel(p.id)} />
                  </div>)}
            </div>
          </HudPanel>
          <HudPanel title={cur ? `${cur.name} 负荷率趋势` : '负荷率趋势'} icon="trendUp" ext={cur && <span className="num">设计 {cur.capacity} 万m³/d</span>}>
            {loadO ? <HudChart option={loadO} /> : d ? <div className="hud-empty">暂无负荷率数据</div> : <div className="hud-skel" style={{ flex: 1 }} />}
          </HudPanel>
        </div>
      </div>
      <div className="drh-col">
        <HudPanel title="AI 调度建议" icon="bot" ext={<span>{sugg.length} 条 · 生成指令为草稿，需人工确认下发</span>} flex={1.05}>
          <div className="drh-scroll" style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
            {ov.error ? <div className="hud-empty">{ov.error}</div>
              : !d ? <div className="hud-skel" style={{ height: 140 }} />
                : !sugg.length ? <div className="hud-empty">各厂负荷均衡，暂无调度建议</div>
                  : sugg.map((s, i) => <HudAiCard key={i} {...aiProps(s)} style={{ flex: 'none' }}
                    onAdopt={s.targets?.length ? () => issue(s, i) : undefined}
                    adoptText={done[i] ? '已生成草稿' : `生成调度指令（${s.targets?.length || 0}）`} adopted={done[i]} />)}
          </div>
        </HudPanel>
        <HudPanel title="调度指令" icon="dispatch" ext={<HudSeg items={[{ k: '', t: '全部' }, { k: 'draft', t: '待确认' }, { k: 'issued', t: '已下发' }, { k: 'executing', t: '执行中' }, { k: 'done', t: '已完成' }]} value={st} onChange={v => { setSt(v); setPage(1) }} />} flex={1}>
          <div className="drh-scroll">
            {orders.error ? <div className="hud-empty">{orders.error}</div>
              : orders.data && !orders.data.list.length ? <div className="hud-empty">暂无调度指令</div>
                : <DataTable columns={cols} rows={orders.data?.list} />}
          </div>
          <div className="drh-bar" style={{ margin: '8px 0 0' }}>
            <HudDeepLink to="/biz/order/dispatch" inline>调度指令台账 · 确认下发</HudDeepLink>
            <span className="drh-sp" />
            {orders.data && <MiniPager page={page} size={SIZE} total={orders.data.total} onChange={setPage} />}
          </div>
        </HudPanel>
      </div>
    </div>
  </div>
}
