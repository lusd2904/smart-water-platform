// 供水调度（T23 C4：C 范式）：5 KPI + 主画布（全域 24h 实际 + 未来 24h 需水预测 / 水厂负荷 / 单厂实际与预测）+ 右侧 AI 调度指挥卡
// 「下发调度指令」集中在指挥卡内：采纳 AI 建议 → 二次确认 → 起草调度指令草稿（真实写库，按角色控制），状态反馈
// T22-3：审核下发/驳回/执行/完成在业务系统「工单任务 › 调度指令台账」(/biz/order/dispatch)，此处指令列表只读 + 深链
import React, { useMemo, useState } from 'react'
import { Chart, Pager, fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudBar, HudTag, HudAlertList } from '../../components/hud'
import { useApi } from '../../api'
import { supApi } from './api'
import {
  SupKpi, SupSeg, SupAi, SupRole, usePerm, useSupToast, supStatusTag, supLoadColor, SUP_C,
  SUP_LEGEND, supGrad, supTimeAxis, supValAxis, supLine, supLimit, supTs,
} from './common'

export const SUP_DISP_ST = { draft: ['gray', '草稿·待审核'], issued: ['blue', '已下发'], executing: ['orange', '执行中'], done: ['green', '已完成'], rejected: ['red', '已驳回'] }
const DISP_LV = { draft: 3, issued: 2, executing: 2, rejected: 1 }
const loadCls = v => v > 100 ? 'danger' : v > 75 ? 'warn' : 'ok'
const PRESS_MIN = 0.28

export default function Dispatch() {
  const [ver, setVer] = useState(0)
  const ov = useApi(() => supApi.dispatch(), [])
  const perm = usePerm(supApi.perm)
  const caps = perm.caps || {}
  const d = ov.data
  const plants = d?.plants || []
  const sugs = d?.suggestions || []
  const [sel, setSel] = useState(null)
  const cur = plants.find(p => p.id === sel) || plants[0]
  const [st, setSt] = useState('')
  const [page, setPage] = useState(1)
  const orders = useApi(() => supApi.dispOrders({ page, size: 6, status: st }), [page, st, ver])
  const [busy, setBusy] = useState(false)
  const [ask, setAsk] = useState(null)
  const [drafted, setDrafted] = useState({})
  const [toast, say] = useSupToast()

  const total = d?.total || []
  const tsA = total.filter(x => x.actual != null).map(x => x.ts)
  const tsF = total.filter(x => x.forecast != null).map(x => x.ts)
  const sum = (arr, f) => arr.reduce((a, b) => a + (f(b) || 0), 0)
  const capH = sum(plants, p => p.capH)
  const fPeak = Math.max(0, ...total.map(x => x.forecast || 0))
  const peakRate = capH ? fPeak / capH * 100 : null
  const pumps = sum(plants, p => p.pumps), pumpsOn = sum(plants, p => p.pumpsOn)
  const minP = plants.reduce((a, p) => (!a || p.minPress < a.minPress ? p : a), null)

  // 采纳 AI 建议 → 起草调度指令（二次确认后提交，写入后需集团审核下发）
  const draft = (s, i) => {
    if (busy) return
    setBusy(true)
    supApi.dispCreate({ reason: s.conclusion, fromAi: true, targets: s.targets.map(t => ({ type: t.type, id: t.id, command: t.command })) })
      .then(r => { say(`已起草调度指令 ${(r || []).map(o => o.code).join('、')}，待集团审核下发`); setDrafted(x => ({ ...x, [i]: (r || []).map(o => o.code).join('、') || true })); setSt(''); setPage(1); setVer(v => v + 1) })
      .catch(e => say('起草失败：' + e.message, true)).finally(() => { setBusy(false); setAsk(null) })
  }

  const totalO = useMemo(() => d && {
    grid: { left: 56, right: 20, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis', valueFormatter: v => v == null ? '--' : fmt(v, 0) + ' m³/h' },
    xAxis: supTimeAxis('{dd}日{HH}时'), yAxis: supValAxis('m³/h'),
    series: [
      supLine('实际出水', total.filter(x => x.actual != null).map(x => [x.ts, x.actual]), SUP_C.aqua, { areaStyle: { color: supGrad('45,212,191', 0.28) } }),
      supLine('需水预测', total.filter(x => x.forecast != null).map(x => [x.ts, x.forecast]), SUP_C.warn, { lineStyle: { color: SUP_C.warn, type: 'dashed', width: 2 },
        markLine: { ...supLimit(capH, '总设计能力 ' + fmt(capH, 0), SUP_C.orange), data: [{ yAxis: capH }] } }),
    ],
  }, [d])

  const plantO = useMemo(() => cur && {
    grid: { left: 52, right: 20, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis', valueFormatter: v => v == null ? '--' : fmt(v, 0) + ' m³/h' },
    xAxis: supTimeAxis('{dd}日{HH}时'), yAxis: supValAxis('m³/h'),
    series: [
      supLine('实际', (cur.actual || []).map((v, i) => [tsA[i], v]), SUP_C.primary, { areaStyle: { color: supGrad('56,189,248', 0.25) } }),
      supLine('预测', (cur.forecast || []).map((v, i) => [tsF[i], v]), SUP_C.warn, { lineStyle: { color: SUP_C.warn, type: 'dashed', width: 2 },
        markLine: supLimit(cur.capH, '设计能力 ' + fmt(cur.capH, 0), SUP_C.orange) }),
    ],
  }, [cur?.id, d])

  const loading = (q, t = '加载中…') => <div className={q.error ? 'hud-empty' : 'loading'}>{q.error || t}</div>
  const orderItems = orders.data && (orders.data.list || []).map(r => ({
    id: r.id, lv: DISP_LV[r.status] || 4, status: r.status,
    tag: r.fromAi ? <HudTag c="ai">AI</HudTag> : <HudTag c="cyan">人工</HudTag>,
    title: `${r.code} · ${r.targetName} · ${r.command || ''}`, time: supTs(r.createdAt),
  }))
  const pc = peakRate != null ? supLoadColor(peakRate) : undefined
  const lowP = minP && minP.minPress < PRESS_MIN

  const op = (s, i) => {
    if (drafted[i]) return <><HudTag c="green">已起草 · 待审核</HudTag><span className="sup-mute sup-ell" style={{ maxWidth: 180 }} title={String(drafted[i])}>{drafted[i] === true ? '' : drafted[i]}</span></>
    if (!caps.dispCreate) return <span className="sup-hint">当前角色（{perm.levelName || '--'}）不可起草，需区域级及以上</span>
    if (ask === i) return <>
      <button className="hud-btn ai sm" disabled={busy} onClick={() => draft(s, i)}>{busy ? '提交中…' : '确认生成调度指令草稿'}</button>
      <button className="hud-btn ghost sm" disabled={busy} onClick={() => setAsk(null)}>取消</button>
    </>
    return <button className="hud-btn ai sm" disabled={busy} onClick={() => setAsk(i)}>采纳 · 下发调度指令</button>
  }

  return <div className="sup-ce">
    {toast}
    <HudKpis>
      <SupKpi k="总设计能力" icon="factory" v={d ? fmt(capH, 0) : null} unit="m³/h" sub={`${plants.length} 座水厂`} />
      <SupKpi k="未来 24h 高峰" icon="trendUp" v={d ? fmt(fPeak, 0) : null} unit="m³/h" c={pc} sub="需水预测峰值" />
      <HudKpi kind="gauge" k="高峰负荷率" icon="gauge" v={peakRate} unit="%" n={1} pct={peakRate} ringColor={pc} color={pc} sub="预测高峰 / 总设计能力"
        glow={peakRate == null || peakRate <= 75 ? undefined : peakRate > 100 ? 'danger' : 'warn'} />
      <SupKpi k="送水泵运行" icon="pump" v={d ? `${pumpsOn}/${pumps}` : null} unit="台" sub={pumps ? `运行率 ${fmt(pumpsOn / pumps * 100, 0)}%` : ''} />
      <SupKpi k="最不利压力" icon="gauge" v={minP ? fmt(minP.minPress, 3) : null} unit="MPa" c={minP ? (lowP ? SUP_C.danger : SUP_C.ok) : undefined}
        sub={minP ? `${minP.minPressDma || ''} ${minP.minPressAt || ''}` : ''} glow={lowP ? 'danger' : undefined} />
    </HudKpis>

    <div className="sup-grid" style={{ gridTemplateColumns: 'minmax(0,1fr) minmax(0,1fr) 460px', gridTemplateRows: 'minmax(0,1fr) minmax(0,1fr)' }}>
      <HudPanel title="全域出水：近 24h 实际 + 未来 24h 需水预测" icon="activity" style={{ gridColumn: 'span 2' }} bodyStyle={{ padding: '6px 8px' }}>
        {totalO ? (total.length ? <Chart option={totalO} /> : <div className="hud-empty">暂无数据</div>) : loading(ov)}
      </HudPanel>

      <div className="sup-col" style={{ gridRow: 'span 2' }}>
        <HudPanel title="AI 调度指挥" ai flex={1.25} ext={<span className="sup-ext">{d ? `${sugs.length} 条 · 起草后需人工审核` : ''}</span>}>
          {!d ? loading(ov, '研判中…') : !sugs.length ? <div className="hud-empty">供需平衡，暂无调度建议</div>
            : sugs.map((s, i) => <SupAi key={i} ai={s} style={{ marginBottom: 8 }}
              extra={<>{op(s, i)}<span className="sup-mute sup-ell" style={{ maxWidth: 200 }} title={(s.targets || []).map(t => `${t.name}：${t.command}`).join('\n')}>
                {(s.targets || []).map(t => t.name).join('、')}</span></>} />)}
        </HudPanel>
        <HudPanel title="调度指令（只读）" icon="dispatch" flex={1}
          ext={<SupSeg value={st} onChange={v => { setSt(v); setPage(1) }} options={[['', '全部'], ['draft', '待审核'], ['issued', '已下发'], ['executing', '执行中'], ['done', '已完成']]} />}>
          {orders.error ? <div className="hud-empty">{orders.error}</div> : <>
            <HudAlertList items={orderItems} empty="暂无调度指令" act={a => supStatusTag(SUP_DISP_ST, a.status)}
              deep={{ to: '/biz/order/dispatch', params: { status: st }, text: '去业务系统审核下发调度指令' }} />
            {orders.data?.total > 6 && <Pager page={page} size={6} total={orders.data.total} onChange={setPage} />}
          </>}
        </HudPanel>
      </div>

      <HudPanel title="水厂负荷与高峰预测" icon="factory" ext={<SupRole perm={perm} />}>
        {!d ? loading(ov) : !plants.length ? <div className="hud-empty">暂无水厂</div>
          : <div className="sup-cards" style={{ gridTemplateColumns: 'repeat(2,minmax(0,1fr))' }}>
            {plants.map(p => <div key={p.id} className={'sup-card' + (cur?.id === p.id ? ' on' : '')} onClick={() => setSel(p.id)}>
              <div className="t"><b title={p.name}>{p.name}</b><span className="sup-mute">设计 {fmt(p.capH, 0)} m³/h</span></div>
              <HudBar v={p.peakRate} max={100} unit="%" n={0} c={loadCls(p.peakRate)} />
              <div className="d">高峰 <b className="num" style={{ color: supLoadColor(p.peakRate) }}>{fmt(p.peak, 0)}</b> @{p.peakAt} · 泵 {p.pumpsOn}/{p.pumps} · 清水池 {fmt(p.tank, 0)}%</div>
              <div className="d">出厂 {fmt(p.press, 3)} MPa · 最不利 <span style={{ color: p.minPress < PRESS_MIN ? SUP_C.danger : undefined }}>{fmt(p.minPress, 3)}</span> {p.minPressDma} {p.minPressAt}</div>
            </div>)}
          </div>}
      </HudPanel>
      <HudPanel title={cur ? `${cur.name} · 实际与预测` : '水厂实际与预测'} icon="chart" bodyStyle={{ padding: '6px 8px' }}
        ext={cur && <span className="sup-ext">预测高峰 {cur.peakAt} · {fmt(cur.peak, 0)} m³/h</span>}>
        {plantO ? <Chart option={plantO} /> : d ? <div className="hud-empty">暂无水厂</div> : loading(ov)}
      </HudPanel>
    </div>
  </div>
}
