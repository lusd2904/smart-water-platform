import React, { useEffect, useMemo, useState } from 'react'
import { api } from '../../api'
import { Pager, fmt } from '../../components/ui'
import { HudChart, HudDeepLink, HudKpi, HudKpis, HudKv, HudPanel, HudRankBar, HudSeg, HudTag, Icon } from '../../components/hud'
import { aiApi } from './api'
import { P5Overlay, P5Vision } from './P5Catalog'
import { C, EngineBadge, LEG, PageAbility, Verdict, lvTag, tm } from './common'
import { loadVisionEvents, VisionEventLinks, VisionSceneFilter } from './pro/Vision'
import { visionScene } from './pro/domain'
import './ai.css'

// T23 · D AI 研判范式：顶部 KPI + 左栏识别事件队列 + 中央（视觉算法仓 / 事件研判：抓拍 + AI 研判卡）+ 右栏（识别趋势 / 厂站分布）
// 写操作（均为原页面已有调用）：预警确认（visionEventUpdate confirmed/false，确认属实挂在 AI 卡「一键采纳」上）、
// 一键派单（workorderCreate 草稿 + visionEventUpdate workorder）；其余办理深链业务系统
const ST = { pending: ['amber', '待复核'], confirmed: ['green', '已确认'], false: ['gray', '误报'], workorder: ['cyan', '已转工单'] }
const stTag = s => <HudTag c={ST[s]?.[0] || 'gray'}>{ST[s]?.[1] || s}</HudTag>
const CAT_C = { 安全: 'red', 工艺: 'cyan', 管网: 'orange', 环境: 'amber' }
const ALGO_C = { helmet: C.warn, intrusion: C.orange, fire: C.danger, float: C.primary, cover: C.ai, overflow: C.aqua }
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
const STATUS = [{ k: '', t: '全部' }, { k: 'pending', t: '待复核' }, { k: 'confirmed', t: '已确认' }, { k: 'false', t: '误报' }, { k: 'workorder', t: '转工单' }]
const SIZE = 16

export default function Vision() {
  const [ov, setOv] = useState(null)
  const [err, setErr] = useState('')
  const [algo, setAlgo] = useState('')
  const [status, setStatus] = useState('')
  const [scene, setScene] = useState('')
  const [page, setPage] = useState(1)
  const [ev, setEv] = useState(null)
  const [allEvents, setAllEvents] = useState(null)
  const [cur, setCur] = useState(null)
  const [showCatalog,setShowCatalog]=useState(false)

  const loadOv = () => aiApi.visionOverview().then(setOv).catch(e => setErr(e.message))
  useEffect(() => { loadOv() }, [])
  useEffect(() => {
    let active = true
    setAllEvents(null)
    loadVisionEvents({ algo: algo || undefined, status: status || undefined }, () => active).then(list => {
      if (active) { setAllEvents(list); setErr('') }
    }).catch(e => { if (active) { setErr(e.message); setAllEvents([]) } })
    return () => { active = false }
  }, [algo, status])

  const algos = ov?.algos || []
  const avgAcc = algos.length ? algos.reduce((a, x) => a + x.accuracy, 0) / algos.length : null
  const fr = (() => { let f = 0, n = 0; algos.forEach(a => { f += a.falseRate * (a.week - a.pending); n += a.week - a.pending }); return n ? f / n : 0 })()
  const trendOpt = useMemo(() => ov && ({
    grid: { left: 34, right: 10, top: 30, bottom: 22 }, legend: { ...LEG, top: 0, right: 0, textStyle: { ...LEG.textStyle, fontSize: 11 } },
    tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } }, xAxis: { type: 'category', data: ov.days }, yAxis: { type: 'value', minInterval: 1 },
    series: ov.algos.map(a => ({ name: a.name.replace(/识别|佩戴/g, ''), type: 'bar', stack: 'a', barWidth: 12, color: ALGO_C[a.code], data: a.trend })),
  }), [ov])
  const pickAlgo = code => { setAlgo(code); setPage(1) }
  const pickStatus = s => { setStatus(s); setPage(1) }
  const sceneEvents = useMemo(() => allEvents?.filter(e => !scene || visionScene(e) === scene) || null, [allEvents, scene])
  const pageEvents = useMemo(() => sceneEvents?.slice((page - 1) * SIZE, page * SIZE) || [], [sceneEvents, page])
  useEffect(() => {
    if (!sceneEvents) return
    setEv({ list: pageEvents, total: sceneEvents.length })
    setCur(current => pageEvents.find(e => e.id === current?.id) || pageEvents[0] || null)
  }, [sceneEvents, page])
  const pickScene = value => { setScene(value); setPage(1) }
  const onUpdated = e => {
    setCur(e)
    setAllEvents(list => list?.map(y => y.id === e.id ? e : y) || list)
    loadOv()
  }
  const lv = ov?.levels || {}

  return <><div className="grid ai-stage ai-pro-page" style={{ gridTemplateRows: 'auto auto minmax(0,1fr)' }}>
    <HudKpis>
      <HudKpi k="接入摄像头" icon="camera" v={ov ? `${ov.cameras.online}/${ov.cameras.total}` : null}
        sub={ov ? `在线率 ${fmt(ov.cameras.online / Math.max(1, ov.cameras.total) * 100, 1)}%` : '加载中…'} />
      <HudKpi k="识别事件" icon="eye" kind="dual" title={ov ? `近7天：紧急 ${lv[1] || 0} · 重要 ${lv[2] || 0} · 一般 ${lv[3] || 0}` : undefined}
        sv={[{ k: '今日', v: ov?.today, unit: '起', n: 0 }, { k: '近7天', v: ov?.week, unit: '起', n: 0 }]} />
      <HudKpi k="待人工复核" icon="checkSq" v={ov?.pending} n={0} unit="起" sub="AI 识别结果需人工确认"
        glow={ov?.pending ? 'warn' : undefined} color={ov?.pending ? 'var(--hud-warn)' : undefined} />
      <HudKpi k="算法平均准确率" icon="target" kind="gauge" v={avgAcc != null ? avgAcc * 100 : null} n={1} unit="%"
        pct={avgAcc != null ? avgAcc * 100 : 0} ringColor="var(--hud-ok)" sub={`${algos.length} 个算法在线`} />
      <HudKpi k="近7天误报率" icon="shield" v={ov ? fr * 100 : null} n={1} unit="%" sub="误报 ÷ 已复核" />
    </HudKpis>

    <VisionSceneFilter value={scene} onChange={pickScene} events={allEvents} />

    <div className="grid ai-fill" style={{ gridTemplateColumns: '300px minmax(0,1fr) 380px' }}>
      <HudPanel title="识别事件队列" icon="list" ext={<HudTag c="cyan"><span className="num">{sceneEvents?.length ?? 0}</span> 起</HudTag>}>
        <div style={{ marginBottom: 10 }}><HudSeg value={status} onChange={pickStatus} items={STATUS} /></div>
        <div className="ai-scroll">
          {!ev ? <div className="hud-empty">{err || '加载中…'}</div> : !ev.list.length ? <div className="hud-empty">没有符合条件的识别事件</div> :
            <div className="hud-alerts">{ev.list.map(e =>
              <div key={e.id} className={`hud-alert-row click lv${e.level || 4} ai-qrow${cur?.id === e.id ? ' on' : ''}`} onClick={() => setCur(e)} title={e.cameraName}>
                <div className="ai-qrow-b">
                  <div className="h"><i className="ai-dot" style={{ background: ALGO_C[e.algo] || C.t3 }} /><span className="hud-alert-title">{e.algoName}</span>{lvTag(e.level)}{stTag(e.status)}</div>
                  <div className="m"><span>{e.plantName}</span><span className="ell">{e.cameraName}</span><span className="num">{tm(e.createdAt)}</span><span className="num">{Math.round(e.confidence * 100)}%</span></div>
                  <VisionEventLinks event={e} compact />
                </div>
              </div>)}</div>}
        </div>
        {sceneEvents?.length > SIZE && <div className="ai-pager"><Pager page={page} size={SIZE} total={sceneEvents.length} onChange={setPage} /></div>}
      </HudPanel>

      <div className="ai-col">
        <HudPanel ai title={<>视觉算法仓<EngineBadge suffix="视觉 AI" /></>} style={{ flex: '0 1 214px', minHeight: 0, maxHeight: 214 }}
          ext={<>{algo ? <button className="hud-btn ghost sm" onClick={() => pickAlgo('')}><Icon n="x" s={12} />全部算法</button> : <PageAbility nav2="视觉算法" />}
            <button className="hud-btn ghost sm" onClick={()=>setShowCatalog(true)}>完整场景目录</button><HudDeepLink inline to="/biz/config/ai-models">管理视觉算法</HudDeepLink></>}>
          {err && !ov ? <div className="hud-empty">{err}</div> : !ov ? <div className="hud-empty">加载中…</div> : !algos.length ? <div className="hud-empty">暂无接入的视觉算法</div> :
            <div className="ai-algos" style={{ gridTemplateColumns: `repeat(${Math.max(algos.length, 1)},minmax(0,1fr))` }}>
              {algos.map(a => <AlgoCard key={a.code} a={a} on={algo === a.code} onClick={() => pickAlgo(algo === a.code ? '' : a.code)} />)}</div>}
        </HudPanel>
        <EventDetail e={cur} algos={algos} onUpdated={onUpdated} />
      </div>

      <div className="ai-col">
        <HudPanel title="近7天识别趋势" icon="chart" ext="按算法堆叠" flex={1}>
          {trendOpt ? <HudChart option={trendOpt} /> : <div className="hud-empty">{err || '加载中…'}</div>}
        </HudPanel>
        <HudPanel title="各厂事件分布" icon="factory" ext={<span>近7天 · <b className="num">{ov?.byPlant?.length || 0}</b> 座厂</span>} flex={1}>
          <HudRankBar items={ov ? (ov.byPlant || []).map(p => ({ name: p.name, v: p.count })) : null} unit="起" n={0} avg limit={8} empty="近7天无识别事件" />
        </HudPanel>
      </div>
    </div>
  </div>{showCatalog&&<P5Overlay onClose={()=>setShowCatalog(false)}><P5Vision /></P5Overlay>}</>
}

function AlgoCard({ a, on, onClick }) {
  const opt = useMemo(() => ({
    grid: { left: 0, right: 0, top: 4, bottom: 0 }, xAxis: { type: 'category', show: false, data: a.trend.map((_, i) => i) }, yAxis: { type: 'value', show: false },
    tooltip: { show: false },
    series: [{ type: 'bar', data: a.trend, barWidth: '55%', itemStyle: { color: ALGO_C[a.code] || C.primary, opacity: .75, borderRadius: [2, 2, 0, 0] } }],
  }), [a])
  return <div className={'ai-algo' + (on ? ' on' : '')} onClick={onClick} title={`${a.algorithm} · ${a.version}\n${a.scene}`}>
    <div className="h"><b>{a.name}</b><HudTag c={CAT_C[a.category] || 'gray'}>{a.category}</HudTag></div>
    <div className="acc num">{(a.accuracy * 100).toFixed(1)}<small>% 准确率</small></div>
    <div className="g"><div>摄像头<b className="num">{a.online}/{a.cameras}</b></div><div>今日<b className={'num' + (a.today ? ' t-warn' : '')}>{a.today}</b></div><div>误报率<b className="num">{(a.falseRate * 100).toFixed(0)}%</b></div></div>
    <div className="sp">{a.trend?.length ? <HudChart option={opt} /> : null}</div>
  </div>
}

function EventDetail({ e, algos, onUpdated }) {
  const [busy, setBusy] = useState(false)
  const [draft, setDraft] = useState(null)
  const [msg, setMsg] = useState(null)
  useEffect(() => { setDraft(null); setMsg(null) }, [e?.id])
  if (!e) return <HudPanel ai title="事件研判" icon="eye" flex={1}><div className="hud-empty">选择一条识别事件</div></HudPanel>
  const a = algos.find(x => x.code === e.algo)
  // 预警确认：确认属实 / 标记误报（失败时抛出，供 HudAiCard 保持未采纳）
  const review = async st => {
    setBusy(true); setMsg(null)
    try { onUpdated(await aiApi.visionEventUpdate(e.id, { status: st })) } catch (er) { setMsg({ ok: false, t: er.message }); throw er } finally { setBusy(false) }
  }
  const makeDraft = () => setDraft({
    plantId: e.plantId, type: WO_TYPE[e.algo] || '巡检', priority: e.level, status: 'draft', fromAi: true, assignee: e.location === '厂区' ? '安全员' : '管网养护班',
    title: `[视觉AI] ${e.plantName} ${e.cameraName} ${e.algoName}`,
    content: `【识别】${e.algoName}，置信度 ${Math.round(e.confidence * 100)}%，${tm(e.createdAt)}\n【位置】${e.cameraName}\n【建议】${(ADVICE[e.algo] || []).join('；')}\n【说明】AI 生成草稿，需人工确认后派发。`,
  })
  // 一键派单：生成工单草稿并关联事件
  const createWo = async () => {
    setBusy(true); setMsg(null)
    try {
      const wo = await api.workorderCreate(draft)
      onUpdated(await aiApi.visionEventUpdate(e.id, { status: 'workorder', woId: wo.id }))
      setDraft(null); setMsg({ ok: true, t: `已生成工单草稿 ${wo.code}，请到业务系统工单管理确认派发` })
    } catch (er) { setMsg({ ok: false, t: er.message }) } finally { setBusy(false) }
  }
  const done = e.status === 'confirmed' || e.status === 'workorder'
  const canReview = e.status !== 'false' && e.status !== 'workorder'
  return <HudPanel ai title={`事件研判 · #${e.id}`} icon="eye" flex={1} ext={<>{lvTag(e.level)}{stTag(e.status)}</>}>
    <div className="ai-evgrid">
      <div className="ai-evl">
        <Snapshot e={e} />
        <HudKv cols={3} items={[
          { k: '厂站', v: e.plantName }, { k: '位置', v: e.location }, { k: '识别时间', v: tm(e.createdAt) },
          { k: '摄像头', v: e.cameraName }, { k: '算法版本', v: a ? `${a.algorithm} ${a.version}` : null }, { k: '复核人', v: e.reviewer || null },
        ]} />
      </div>
      <div className="ai-evr">
        <Verdict title={`AI 研判 · ${a?.name || e.algoName}`} conclusion={`${e.cameraName} 识别到「${e.algoName}」`} confidence={e.confidence} confLabel="识别置信度"
          basis={[`${a?.algorithm || ''} ${a?.version || ''}，评估准确率 ${a ? (a.accuracy * 100).toFixed(1) : '--'}%`, `${e.plantName} · ${e.location} · ${tm(e.createdAt)}`]}
          advice={ADVICE[e.algo] || []}
          onAdopt={e.status === 'false' ? undefined : () => review('confirmed')} adoptText="确认属实" adopted={done}
          extra={<>
            {canReview && <button className="hud-btn ghost sm" disabled={busy} onClick={() => review('false').catch(() => {})}><Icon n="x" s={13} />标记误报</button>}
            <HudDeepLink inline to="/biz/work/alarms" params={{ id: e.id, plantId: e.plantId }}>预警处置 · 去业务系统办理</HudDeepLink>
          </>} />

        <div className="ai-draft">
          <div className="dh"><Icon n="clipboard" s={14} c="var(--hud-ai)" /><b>处置工单</b><HudTag c="ai">AI 生成 · 需人工确认</HudTag></div>
          {e.woId > 0 ? <div className="ai-wo"><Icon n="check" s={14} c="var(--hud-ok)" />已关联工单 <b className="num">#{e.woId}</b>
            <HudDeepLink inline to="/biz/order/workorders" params={{ id: e.woId, plantId: e.plantId }}>查看工单流转</HudDeepLink></div>
            : e.status === 'false' ? <div className="ai-tip">已标记为误报，无需派单。</div>
              : draft ? <div className="ai-wo draft">
                <div className="dt">{draft.title}</div>
                <div className="dm"><span>{draft.type}</span><span>优先级 <b className="num">{draft.priority}</b></span><span>处理人 {draft.assignee}</span></div>
                <div className="da"><button className="hud-btn ghost sm" onClick={() => setDraft(null)}>取消</button>
                  <button className="hud-btn sm" disabled={busy} onClick={createWo}><Icon n="dispatch" s={13} />确认生成草稿</button></div>
              </div>
                : <div className="da"><span className="ai-tip" style={{ margin: 0 }}>根据识别结果与处置建议预填工单，确认后进入业务系统待办。</span>
                  <button className="hud-btn sm" disabled={busy} onClick={makeDraft}><Icon n="clipboard" s={13} />转工单草稿</button></div>}
          {msg && <div className={msg.ok ? 'ai-okmsg' : 'ai-err'}><Icon n={msg.ok ? 'check' : 'alert'} s={13} />{msg.t}
            {msg.ok && <HudDeepLink inline to="/biz/order/workorders" params={{ plantId: e.plantId }}>去业务系统办理</HudDeepLink>}</div>}
        </div>
      </div>
    </div>
  </HudPanel>
}

// 截图占位：按场景画示意画面 + 识别框（演示数据无真实视频）
function Snapshot({ e }) {
  const bb = (() => { try { return JSON.parse(e.bbox) } catch { return [0.4, 0.3, 0.2, 0.3] } })()
  const W = 440, H = 248, c = ALGO_C[e.algo] || C.aqua
  const [x, y, w, h] = [bb[0] * W, bb[1] * H, bb[2] * W, bb[3] * H]
  const scene = {
    厂区: <g><rect x="0" y="150" width={W} height="98" fill="#0a2240" /><rect x="30" y="70" width="140" height="90" fill="#123a63" stroke="#1d5a8f" /><rect x="40" y="82" width="30" height="20" fill="#1e5fa0" /><rect x="90" y="82" width="30" height="20" fill="#1e5fa0" />
      <ellipse cx="320" cy="170" rx="100" ry="26" fill="#0f3b5e" stroke="#2a6fa8" /><ellipse cx="320" cy="166" rx="86" ry="20" fill="#1a5a7a" /><path d="M0 150 L440 150" stroke="#2a5d8f" /></g>,
    泵站: <g><rect x="0" y="160" width={W} height="88" fill="#0b2442" /><rect x="60" y="60" width="200" height="110" fill="#14385c" stroke="#24639a" /><rect x="120" y="120" width="40" height="50" fill="#0c243e" />
      <rect x="280" y="150" width="120" height="40" fill="#0e3a5a" stroke="#2a6fa8" /><path d="M280 170 q30 -8 60 0 t60 0" stroke={C.aqua} fill="none" opacity=".5" /></g>,
    管网: <g><rect x="0" y="0" width={W} height={H} fill="#13202f" /><path d="M0 200 L440 120" stroke="#3a4b5e" strokeWidth="90" /><path d="M0 200 L440 120" stroke="#c9b458" strokeWidth="2" strokeDasharray="16 14" opacity=".6" />
      <ellipse cx="230" cy="164" rx="26" ry="10" fill="#060a10" stroke="#556" /></g>,
    排口: <g><rect x="0" y="130" width={W} height="118" fill="#0d3350" /><path d="M0 140 q55 -10 110 0 t110 0 t110 0 t110 0" stroke={C.aqua} fill="none" opacity=".4" /><rect x="0" y="40" width={W} height="92" fill="#16283a" />
      <circle cx="210" cy="120" r="22" fill="#05101c" stroke="#4a6a8a" strokeWidth="4" /></g>,
  }[e.location] || null
  return <div className="ai-snap">
    <svg viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none">
      <defs><linearGradient id="skyg" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stopColor="#0a1b33" /><stop offset="1" stopColor="#06101f" /></linearGradient></defs>
      <rect width={W} height={H} fill="url(#skyg)" />{scene}
      {e.algo === 'fire' && <g opacity=".85"><ellipse cx={x + w / 2} cy={y + h * 0.7} rx={w / 3} ry={h / 3} fill={C.orange} /><ellipse cx={x + w / 2} cy={y + h * 0.6} rx={w / 5} ry={h / 4} fill={C.warn} /></g>}
      {(e.algo === 'helmet' || e.algo === 'intrusion') && <g fill="#9bb6cf"><circle cx={x + w / 2} cy={y + h * 0.2} r={Math.min(w, h) * 0.13} /><rect x={x + w * 0.3} y={y + h * 0.33} width={w * 0.4} height={h * 0.62} rx="6" /></g>}
      {e.algo === 'float' && <g fill="#7a6a3a" opacity=".8">{[0, 1, 2, 3, 4].map(i => <ellipse key={i} cx={x + w * (0.15 + i * 0.17)} cy={y + h * (0.4 + (i % 2) * 0.2)} rx={w * 0.09} ry={h * 0.07} />)}</g>}
      {e.algo === 'overflow' && <path d={`M${x} ${y + h * 0.7} q${w / 4} -${h * 0.2} ${w / 2} 0 t${w / 2} 0 V${y + h} H${x}Z`} fill={C.aqua} opacity=".35" />}
      <rect x={x} y={y} width={w} height={h} fill="none" stroke={c} strokeWidth="2" />
      <rect x={x} y={Math.max(0, y - 16)} width={Math.max(84, w)} height="16" fill={c} />
      <text x={x + 4} y={Math.max(0, y - 16) + 12} fontSize="11" fill="#06101f">{e.algoName.replace(/识别|佩戴/g, '')} {Math.round(e.confidence * 100)}%</text>
    </svg>
    <span className="rec num"><i />REC {tm(e.createdAt)}</span><span className="cam">{e.cameraName}</span>
  </div>
}
