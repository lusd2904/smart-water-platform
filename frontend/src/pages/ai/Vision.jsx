import React, { useEffect, useMemo, useState } from 'react'
import { api } from '../../api'
import { Chart, DataTable, Pager, Panel, Tag, fmt } from '../../components/ui'
import { aiApi } from './api'
import { EngineBadge, PageAbility, Seg, Verdict, lvTag, tm } from './common'
import './ai.css'

const ST = { pending: ['yellow', '待复核'], confirmed: ['green', '已确认'], false: ['gray', '误报'], workorder: ['blue', '已转工单'] }
const stTag = s => <Tag c={ST[s]?.[0] || 'gray'}>{ST[s]?.[1] || s}</Tag>
const CAT_C = { 安全: 'red', 工艺: 'blue', 管网: 'orange', 环境: 'yellow' }
const ALGO_C = { helmet: '#ffc53d', intrusion: '#ff8a3d', fire: '#ff4d4f', float: '#2fb4ff', cover: '#b37feb', overflow: '#3ff2ff' }
// 处置建议（演示配置，按算法类别）
const ADVICE = {
  helmet: ['现场广播提醒并通知班组长到场纠正', '纳入班组安全考核，连续违规进入安全教育'],
  intrusion: ['调取前后 5 分钟录像核实人员身份', '无授权进入时通知安保到场，并检查门禁/围栏'],
  fire: ['立即通知中控与安全员现场确认，必要时启动消防预案', '确认为误报时检查摄像头视野内蒸汽/反光干扰'],
  float: ['检查二沉池排泥与刮泥机运行，观察 SV30', '持续浮泥时排查污泥膨胀，必要时投加絮凝剂'],
  cover: ['派管网养护班 2 小时内设置围挡并补装井盖', '同步上报道路主管部门，排查盗失风险点位'],
  overflow: ['核查上游泵站运行与降雨情况，必要时启动应急抽排', '对溢流点取样留证，复核管网过流能力'],
}
const WO_TYPE = { helmet: '安全', intrusion: '安全', fire: '安全', float: '工艺调整', cover: '巡检', overflow: '巡检' }

export default function Vision() {
  const [ov, setOv] = useState(null)
  const [err, setErr] = useState('')
  const [algo, setAlgo] = useState('')
  const [status, setStatus] = useState('')
  const [page, setPage] = useState(1)
  const [ev, setEv] = useState(null)
  const [cur, setCur] = useState(null)

  const loadOv = () => aiApi.visionOverview().then(setOv).catch(e => setErr(e.message))
  useEffect(() => { loadOv() }, [])
  useEffect(() => {
    aiApi.visionEvents({ algo: algo || undefined, status: status || undefined, page, size: 16 }).then(r => {
      setEv(r); setCur(c => r.list.find(x => x.id === c?.id) || r.list[0] || null)
    }).catch(e => setErr(e.message))
  }, [algo, status, page])
  const onUpdated = e => { setCur(e); setEv(x => x && { ...x, list: x.list.map(y => y.id === e.id ? e : y) }); loadOv() }

  const algos = ov?.algos || []
  const avgAcc = algos.length ? algos.reduce((a, x) => a + x.accuracy, 0) / algos.length : 0
  const fr = (() => { let f = 0, n = 0; algos.forEach(a => { f += a.falseRate * (a.week - a.pending); n += a.week - a.pending }); return n ? f / n : 0 })()
  const trendOpt = useMemo(() => ov && ({
    grid: { left: 34, right: 10, top: 30, bottom: 22 }, legend: { top: 0, right: 0, itemWidth: 10, itemHeight: 6, textStyle: { color: '#9cc9f0', fontSize: 11 } },
    tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } }, xAxis: { type: 'category', data: ov.days }, yAxis: { type: 'value', minInterval: 1 },
    series: ov.algos.map(a => ({ name: a.name.replace(/识别|佩戴/g, ''), type: 'bar', stack: 'a', barWidth: 14, color: ALGO_C[a.code], data: a.trend })),
  }), [ov])
  const plantOpt = useMemo(() => ov && ({
    grid: { left: 70, right: 36, top: 4, bottom: 4 }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: { type: 'value', show: false }, yAxis: { type: 'category', inverse: true, data: ov.byPlant.map(p => p.name), axisTick: { show: false } },
    series: [{ type: 'bar', barWidth: 10, data: ov.byPlant.map(p => p.count), itemStyle: { color: { type: 'linear', x: 0, y: 0, x2: 1, y2: 0, colorStops: [{ offset: 0, color: 'rgba(47,180,255,.2)' }, { offset: 1, color: '#3ff2ff' }] }, borderRadius: [0, 5, 5, 0] },
      label: { show: true, position: 'right', color: '#fff' } }],
  }), [ov])

  return <div className="grid" style={{ gridTemplateRows: '100px 214px minmax(0,1fr)' }}>
    <div className="ai-kpibar" style={{ gridTemplateColumns: 'repeat(6,1fr)' }}>
      <Kpi k="接入摄像头" v={ov ? `${ov.cameras.online}/${ov.cameras.total}` : '--'} d={ov ? `在线率 ${fmt(ov.cameras.online / Math.max(1, ov.cameras.total) * 100, 1)}%` : ''} />
      <Kpi k="今日识别事件" v={ov?.today} unit="起" d="北京时间 0 点起" />
      <Kpi k="近7天识别事件" v={ov?.week} unit="起" d={ov ? `紧急 ${ov.levels?.[1] || 0} · 重要 ${ov.levels?.[2] || 0} · 一般 ${ov.levels?.[3] || 0}` : ''} />
      <Kpi k="待人工复核" v={ov?.pending} unit="起" d="AI 识别结果需人工确认" color="var(--yellow)" />
      <Kpi k="算法平均准确率" v={fmt(avgAcc * 100, 1)} unit="%" d={`${algos.length} 个算法在线`} color="var(--green)" />
      <Kpi k="近7天误报率" v={fmt(fr * 100, 1)} unit="%" d="误报 ÷ 已复核" />
    </div>
    <Panel title={<>视觉算法仓<EngineBadge suffix="视觉 AI" /></>} ext={<><PageAbility nav2="视觉算法" /><span className={'chip' + (!algo ? ' on' : '')} onClick={() => { setAlgo(''); setPage(1) }}>全部算法</span></>}>
      {err && !ov ? <div className="empty">{err}</div> : <div className="ai-algos">{algos.map(a => <AlgoCard key={a.code} a={a} on={algo === a.code} onClick={() => { setAlgo(algo === a.code ? '' : a.code); setPage(1) }} />)}</div>}
    </Panel>
    <div className="grid" style={{ gridTemplateColumns: 'minmax(0,1fr) 470px 400px', minHeight: 0 }}>
      <Panel title="识别事件" ext={<><Seg sm value={status} onChange={v => { setStatus(v); setPage(1) }} items={[['', '全部'], ['pending', '待复核'], ['confirmed', '已确认'], ['false', '误报'], ['workorder', '已转工单']]} /></>}
        bodyStyle={{ display: 'flex', flexDirection: 'column' }}>
        <div style={{ flex: 1, minHeight: 0, overflow: 'auto' }}>
          <DataTable rows={ev?.list} onRow={setCur} selected={cur?.id} columns={[
            { k: 't', t: '时间', w: 96, r: e => <span className="num">{tm(e.createdAt)}</span> },
            { k: 'p', t: '厂站', w: 70, r: e => e.plantName },
            { k: 'a', t: '算法', r: e => <span><i style={{ display: 'inline-block', width: 8, height: 8, borderRadius: 4, background: ALGO_C[e.algo], marginRight: 6 }} />{e.algoName}</span> },
            { k: 'c', t: '摄像头', r: e => <span className="ai-ell" style={{ maxWidth: 230 }} title={e.cameraName}>{e.cameraName}</span> },
            { k: 'l', t: '等级', w: 56, r: e => lvTag(e.level) },
            { k: 'f', t: '置信度', w: 64, r: e => <span className="num">{Math.round(e.confidence * 100)}%</span> },
            { k: 's', t: '状态', w: 76, r: e => stTag(e.status) }]} />
        </div>
        {ev && <Pager page={page} size={16} total={ev.total} onChange={setPage} />}
      </Panel>
      <EventDetail e={cur} algos={algos} onUpdated={onUpdated} />
      <div className="grid" style={{ gridTemplateRows: '1fr 1fr', minHeight: 0 }}>
        <Panel title="近7天识别趋势" ext={<span>按算法堆叠</span>}>{trendOpt && <Chart option={trendOpt} />}</Panel>
        <Panel title="各厂事件分布" ext={<span>近7天 · {ov?.byPlant?.length || 0} 座厂</span>}>{plantOpt && <Chart option={plantOpt} />}</Panel>
      </div>
    </div>
  </div>
}

function Kpi({ k, v, unit, d, color }) {
  return <div className="ai-kpi"><div className="k">{k}</div><div className="v" style={color ? { color } : null}>{v ?? '--'}{unit && <small>{unit}</small>}</div><div className="d">{d}</div></div>
}

function AlgoCard({ a, on, onClick }) {
  const opt = useMemo(() => ({
    grid: { left: 0, right: 0, top: 4, bottom: 0 }, xAxis: { type: 'category', show: false, data: a.trend.map((_, i) => i) }, yAxis: { type: 'value', show: false },
    tooltip: { show: false },
    series: [{ type: 'bar', data: a.trend, barWidth: '55%', itemStyle: { color: ALGO_C[a.code], opacity: .75, borderRadius: [2, 2, 0, 0] } }],
  }), [a])
  return <div className={'ai-algo' + (on ? ' on' : '')} onClick={onClick} title={`${a.algorithm} · ${a.version}\n${a.scene}`}>
    <div className="h"><b>{a.name}</b><Tag c={CAT_C[a.category]}>{a.category}</Tag></div>
    <div className="acc">{(a.accuracy * 100).toFixed(1)}<small>% 准确率</small></div>
    <div className="g"><div>摄像头<b>{a.online}/{a.cameras}</b></div><div>今日<b style={{ color: a.today ? 'var(--yellow)' : '#fff' }}>{a.today}</b></div><div>误报率<b>{(a.falseRate * 100).toFixed(0)}%</b></div></div>
    <div className="sp"><Chart option={opt} /></div>
  </div>
}

function EventDetail({ e, algos, onUpdated }) {
  const [busy, setBusy] = useState(false)
  const [draft, setDraft] = useState(null)
  const [msg, setMsg] = useState('')
  useEffect(() => { setDraft(null); setMsg('') }, [e?.id])
  if (!e) return <Panel title="事件详情"><div className="empty">选择一条识别事件</div></Panel>
  const a = algos.find(x => x.code === e.algo)
  const review = async st => {
    setBusy(true); setMsg('')
    try { onUpdated(await aiApi.visionEventUpdate(e.id, { status: st })) } catch (er) { setMsg(er.message) } finally { setBusy(false) }
  }
  const makeDraft = () => setDraft({
    plantId: e.plantId, type: WO_TYPE[e.algo] || '巡检', priority: e.level, status: 'draft', fromAi: true, assignee: e.location === '厂区' ? '安全员' : '管网养护班',
    title: `[视觉AI] ${e.plantName} ${e.cameraName} ${e.algoName}`,
    content: `【识别】${e.algoName}，置信度 ${Math.round(e.confidence * 100)}%，${tm(e.createdAt)}\n【位置】${e.cameraName}\n【建议】${(ADVICE[e.algo] || []).join('；')}\n【说明】AI 生成草稿，需人工确认后派发。`,
  })
  const createWo = async () => {
    setBusy(true); setMsg('')
    try {
      const wo = await api.workorderCreate(draft)
      onUpdated(await aiApi.visionEventUpdate(e.id, { status: 'workorder', woId: wo.id }))
      setDraft(null); setMsg(`✓ 已生成工单草稿 ${wo.code}，请到业务系统「我的工作」确认派发`)
    } catch (er) { setMsg(er.message) } finally { setBusy(false) }
  }
  return <Panel title="事件详情" ext={stTag(e.status)} bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
    <Snapshot e={e} />
    <Verdict compact conclusion={`${e.cameraName} 识别到「${e.algoName}」`} confidence={e.confidence} confLabel="识别置信度"
      basis={[`${a?.algorithm || ''} ${a?.version || ''}，评估准确率 ${a ? (a.accuracy * 100).toFixed(1) : '--'}%`, `${e.plantName} · ${e.location} · ${tm(e.createdAt)}${e.reviewer ? ` · 复核人 ${e.reviewer}` : ''}`]}
      advice={ADVICE[e.algo] || []} />
    {draft ? <div className="ai-card"><div className="ct"><span>工单草稿预览（需人工确认）</span><span>{draft.type} · 优先级 {draft.priority}</span></div>
      <div style={{ fontSize: 13, color: '#fff' }}>{draft.title}</div>
      <div className="flex" style={{ justifyContent: 'flex-end', marginTop: 6 }}><button className="btn ghost" onClick={() => setDraft(null)}>取消</button><button className="btn" disabled={busy} onClick={createWo}>确认生成草稿</button></div></div>
      : <div className="flex" style={{ justifyContent: 'flex-end', flexWrap: 'wrap' }}>
        {e.status !== 'confirmed' && e.status !== 'workorder' && <button className="btn" disabled={busy} onClick={() => review('confirmed')}>✓ 确认属实</button>}
        {e.status !== 'false' && e.status !== 'workorder' && <button className="btn ghost" disabled={busy} onClick={() => review('false')}>标记误报</button>}
        {e.status !== 'workorder' && e.status !== 'false' && <button className="btn ghost" disabled={busy} onClick={makeDraft}>转工单草稿</button>}
        {e.woId > 0 && <span className="muted" style={{ fontSize: 12 }}>已关联工单 #{e.woId}</span>}
      </div>}
    {msg && <div className={msg.startsWith('✓') ? 'ok' : 'no'} style={{ fontSize: 12 }}>{msg}</div>}
  </Panel>
}

// 截图占位：按场景画示意画面 + 识别框（演示数据无真实视频）
function Snapshot({ e }) {
  const bb = (() => { try { return JSON.parse(e.bbox) } catch { return [0.4, 0.3, 0.2, 0.3] } })()
  const W = 440, H = 248, c = ALGO_C[e.algo] || '#3ff2ff'
  const [x, y, w, h] = [bb[0] * W, bb[1] * H, bb[2] * W, bb[3] * H]
  const scene = {
    厂区: <g><rect x="0" y="150" width={W} height="98" fill="#0a2240" /><rect x="30" y="70" width="140" height="90" fill="#123a63" stroke="#1d5a8f" /><rect x="40" y="82" width="30" height="20" fill="#1e5fa0" /><rect x="90" y="82" width="30" height="20" fill="#1e5fa0" />
      <ellipse cx="320" cy="170" rx="100" ry="26" fill="#0f3b5e" stroke="#2a6fa8" /><ellipse cx="320" cy="166" rx="86" ry="20" fill="#1a5a7a" /><path d="M0 150 L440 150" stroke="#2a5d8f" /></g>,
    泵站: <g><rect x="0" y="160" width={W} height="88" fill="#0b2442" /><rect x="60" y="60" width="200" height="110" fill="#14385c" stroke="#24639a" /><rect x="120" y="120" width="40" height="50" fill="#0c243e" />
      <rect x="280" y="150" width="120" height="40" fill="#0e3a5a" stroke="#2a6fa8" /><path d="M280 170 q30 -8 60 0 t60 0" stroke="#3ff2ff" fill="none" opacity=".5" /></g>,
    管网: <g><rect x="0" y="0" width={W} height={H} fill="#13202f" /><path d="M0 200 L440 120" stroke="#3a4b5e" strokeWidth="90" /><path d="M0 200 L440 120" stroke="#c9b458" strokeWidth="2" strokeDasharray="16 14" opacity=".6" />
      <ellipse cx="230" cy="164" rx="26" ry="10" fill="#060a10" stroke="#556" /></g>,
    排口: <g><rect x="0" y="130" width={W} height="118" fill="#0d3350" /><path d="M0 140 q55 -10 110 0 t110 0 t110 0 t110 0" stroke="#3ff2ff" fill="none" opacity=".4" /><rect x="0" y="40" width={W} height="92" fill="#16283a" />
      <circle cx="210" cy="120" r="22" fill="#05101c" stroke="#4a6a8a" strokeWidth="4" /></g>,
  }[e.location] || null
  return <div className="ai-snap">
    <svg viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none">
      <defs><linearGradient id="skyg" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stopColor="#0a1b33" /><stop offset="1" stopColor="#06101f" /></linearGradient></defs>
      <rect width={W} height={H} fill="url(#skyg)" />{scene}
      {e.algo === 'fire' && <g opacity=".85"><ellipse cx={x + w / 2} cy={y + h * 0.7} rx={w / 3} ry={h / 3} fill="#ff8a3d" /><ellipse cx={x + w / 2} cy={y + h * 0.6} rx={w / 5} ry={h / 4} fill="#ffc53d" /></g>}
      {(e.algo === 'helmet' || e.algo === 'intrusion') && <g fill="#9bb6cf"><circle cx={x + w / 2} cy={y + h * 0.2} r={Math.min(w, h) * 0.13} /><rect x={x + w * 0.3} y={y + h * 0.33} width={w * 0.4} height={h * 0.62} rx="6" /></g>}
      {e.algo === 'float' && <g fill="#7a6a3a" opacity=".8">{[0, 1, 2, 3, 4].map(i => <ellipse key={i} cx={x + w * (0.15 + i * 0.17)} cy={y + h * (0.4 + (i % 2) * 0.2)} rx={w * 0.09} ry={h * 0.07} />)}</g>}
      {e.algo === 'overflow' && <path d={`M${x} ${y + h * 0.7} q${w / 4} -${h * 0.2} ${w / 2} 0 t${w / 2} 0 V${y + h} H${x}Z`} fill="#3ff2ff" opacity=".35" />}
      <rect x={x} y={y} width={w} height={h} fill="none" stroke={c} strokeWidth="2" />
      <rect x={x} y={Math.max(0, y - 16)} width={Math.max(84, w)} height="16" fill={c} />
      <text x={x + 4} y={Math.max(0, y - 16) + 12} fontSize="11" fill="#031533">{e.algoName.replace(/识别|佩戴/g, '')} {Math.round(e.confidence * 100)}%</text>
      <rect x="0" y="0" width={W} height={H} fill="none" stroke="rgba(63,242,255,.3)" />
    </svg>
    <span className="rec">REC {tm(e.createdAt)}</span><span className="cam">{e.cameraName}</span>
  </div>
}
