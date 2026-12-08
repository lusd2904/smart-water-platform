// 防汛调度：当前应急响应级别与研判建议、启动/升降级/解除应急响应（真实写库，按角色能力与上下级关系控制）、
// 抢险队伍物资一张图、面雨量实况 + 预报、风险对象、过程记录、各单位预报雨量与风险对象
import React, { useMemo, useState } from 'react'
import L from 'leaflet'
import { Panel, Chart, Tag, Drawer, fmt } from '../../components/ui'
import { useApi } from '../../api'
import { hydApi } from './api'
import {
  useSupMap, SupMap, supIcon, supTip, useSupLayer, useSupFit, SupKpi, SupRole, usePerm, useSupToast, SUP_LEGEND,
  supTimeAxis, supCatAxis, supValAxis, supBar, supTs,
} from '../supply/common'
import { HYD_LV, hydRainColor, hydMarks, hydNowMark, hydNow, hydLoading } from './common'

const ACT = { launch: ['启动', '#ff8a3d'], upgrade: ['升级', '#ff4d4f'], downgrade: ['降级', '#2ee6a6'], lift: ['解除', '#7fa9d0'] }
const SITE = { 抢险队伍: ['hyd-team', '#2fb4ff'], 物资仓库: ['hyd-store', '#ffc53d'], 移动泵车: ['hyd-pump', '#b37feb'] }
const REL = { self: '本级', upper: '上级', lower: '下级' }
const lvName = l => HYD_LV[l]?.[0] || '--'
const lvColor = l => HYD_LV[l]?.[1] || '#2ee6a6'
// 涉及Ⅱ级及以上（level ≤ 2）须集团级（floodHigh），与后端 hydFloodLaunch / hydFloodUpdate 规则一致
const high = (...lvs) => lvs.some(l => l <= 2)

export default function Flood() {
  const [ver, setVer] = useState(0)
  const ov = useApi(() => hydApi.flood(), [ver])
  const perm = usePerm(hydApi.perm)
  const d = ov.data
  const k = d?.kpi || {}
  const v = d?.view || {}
  const sg = d?.suggest
  const sites = d?.sites || []
  const [toast, say] = useSupToast()
  const [busy, setBusy] = useState(false)
  const [lvSel, setLvSel] = useState(null)
  const [reason, setReason] = useState('')
  const [op, setOp] = useState(null) // { row, action, level, reason }
  const [on, setOn] = useState({ 抢险队伍: true, 物资仓库: true, 移动泵车: true })

  const defLv = sg?.level > 0 ? (high(sg.level) && !v.canHigh ? 3 : sg.level) : 4
  const launchLv = lvSel ?? defLv

  const [ref, map] = useSupMap({ zoom: 10 })
  useSupLayer(map, g => {
    sites.filter(s => on[s.kind]).forEach(s => {
      const [cls] = SITE[s.kind] || ['hyd-team']
      supTip(L.marker([s.lat, s.lng], { icon: supIcon(cls, s.kind === '物资仓库' ? 12 : 11) }),
        `<b>${s.name}</b>（${s.kind}）<br/>${s.kind === '抢险队伍' ? '人数' : s.kind === '移动泵车' ? '排水能力' : '储备'} ${fmt(s.qty, 0)} ${s.unit}`).addTo(g)
    })
  }, [d, on])
  useSupFit(map, sites.map(s => [s.lat, s.lng]), d && sites.length && 'ok')

  const done = (msg) => { say(msg); setVer(x => x + 1) }
  const doLaunch = () => {
    setBusy(true)
    hydApi.floodLaunch({ level: Number(launchLv), reason: reason.trim() })
      .then(o => { setReason(''); setLvSel(null); done(`已启动 ${o.orgName} ${lvName(o.level)}应急响应（${o.code}）`) })
      .catch(e => say('启动失败：' + e.message, true)).finally(() => setBusy(false))
  }
  const doOp = () => {
    const { row, action, level } = op
    setBusy(true)
    hydApi.floodUpdate(row.id, { action, level: Number(level), reason: op.reason.trim() })
      .then(o => { setOp(null); done(action === 'lift' ? `已解除 ${o.orgName} ${lvName(o.level)}应急响应` : `${o.orgName} 应急响应 ${lvName(row.level)} → ${lvName(o.level)}`) })
      .catch(e => say('操作失败：' + e.message, true)).finally(() => setBusy(false))
  }

  const trendO = useMemo(() => d && {
    grid: { left: 44, right: 16, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
    xAxis: supTimeAxis('{dd}日{HH}时'), yAxis: supValAxis('mm/h', { scale: false }),
    series: [supBar('面雨量', d.trend.map(r => ({ value: [r.ts, r.rain], itemStyle: { color: r.fc ? 'rgba(179,127,235,.7)' : '#2fb4ff' } })), '#2fb4ff',
      { barMaxWidth: 9, markLine: hydMarks([hydNowMark(hydNow(d.trend))]) })],
  }, [d])

  const unitO = useMemo(() => d && {
    grid: { left: 36, right: 36, top: 28, bottom: 36 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: supCatAxis(d.byUnit.map(x => x.name), { interval: 0, rotate: d.byUnit.length > 5 ? 30 : 0 }),
    yAxis: [supValAxis('mm', { scale: false }), supValAxis('处', { position: 'right', splitLine: { show: false }, scale: false, minInterval: 1 })],
    series: [supBar('预报 24h 均值', d.byUnit.map(x => x.f24 || 0), '#b37feb', { barMaxWidth: 12 }),
      supBar('风险对象', d.byUnit.map(x => x.risk || 0), '#ff8a3d', { barMaxWidth: 12, yAxisIndex: 1 })],
  }, [d])

  const launchHint = v.selfActive ? '本级已有生效的应急响应，可在右侧调整级别或解除'
    : v.type === 'plant' ? '应急响应须在区域或集团视角启动' : '当前角色只读：启动应急响应须区域级及以上'

  const respOps = r => {
    if (r.status !== 'active') return null
    if (!r.canAdjust) return <div className="ops"><span className="sup-mute">{r.rel === 'upper' ? '上级启动，本级执行' : '无调整权限（启动人级别更高或角色只读）'}</span></div>
    if (high(r.level) && !r.canHigh) return <div className="ops"><span className="sup-hint">Ⅱ级及以上须集团级调整</span></div>
    return <div className="ops">
      <button className="btn sup-sm" disabled={busy} onClick={() => setOp({ row: r, action: 'adjust', level: r.level < 4 ? r.level + 1 : 3, reason: '' })}>调整级别</button>
      <button className="btn sup-sm ghost" disabled={busy} onClick={() => setOp({ row: r, action: 'lift', level: r.level, reason: '' })}>解除响应</button>
    </div>
  }

  return <div className="sup-grid" style={{ gridTemplateColumns: '400px 1fr 540px' }}>
    {toast}
    <div className="sup-col">
      <Panel title="当前应急响应" style={{ flex: 'none' }} ext={<SupRole perm={perm} />}>
        {!d && hydLoading(ov)}
        {d && <>
          <div className="hyd-cur">
            <div className="lv" style={{ color: lvColor(k.curLv) }}><span>{k.curLv ? lvName(k.curLv) : '无'}</span></div>
            <div className="tx"><b>{k.curName}</b>
              <span>{v.org} · 本级及上级生效响应取最高级 · 下级生效 {k.lower} 个</span>
              <span>研判建议：<b style={{ display: 'inline', fontSize: 12, color: sg?.level ? lvColor(sg.level) : '#2ee6a6' }}>{sg?.name}</b></span></div>
          </div>
          <div className="hyd-sug">{(sg?.reasons || []).map((x, i) => <div key={i} title={x}>{x}</div>)}
            {sg?.action && <div className="a" title={sg.action}>{sg.action}</div>}</div>
          {v.canLaunch ? <div className="hyd-launch">
            <div className="row"><span>启动级别</span>
              <select className="hyd-in" value={launchLv} onChange={e => setLvSel(Number(e.target.value))}>
                {[4, 3, 2, 1].map(l => <option key={l} value={l} disabled={high(l) && !v.canHigh}>{lvName(l)}{high(l) && !v.canHigh ? '（须集团级）' : ''}</option>)}</select>
              <input className="hyd-in" maxLength={200} placeholder="启动原因（可空，默认按研判）" value={reason} onChange={e => setReason(e.target.value)} />
              <button className="btn sup-sm" disabled={busy} onClick={doLaunch}>{busy ? '提交中…' : '启动响应'}</button></div>
          </div> : <div className="sup-mute" style={{ marginTop: 8 }}>{launchHint}</div>}
        </>}
      </Panel>
      <div className="sup-kpis" style={{ gridTemplateColumns: 'repeat(3,1fr)' }}>
        <SupKpi k="预报 24h 最大" v={fmt(k.f24Max, 1)} unit="mm" c={hydRainColor(k.f24Max)} sub={`均值 ${fmt(k.f24Avg, 1)} mm`} />
        <SupKpi k="实况 24h 最大" v={fmt(k.h24Max, 1)} unit="mm" c={hydRainColor(k.h24Max)} />
        <SupKpi k="水库超汛限" v={k.overLimit} unit="座" c={k.overLimit ? '#ff8a3d' : '#2ee6a6'} />
        <SupKpi k="堤防超警戒" v={k.overWarn} unit="段" c={k.overWarn ? '#ff8a3d' : '#2ee6a6'} />
        <SupKpi k="堤防超保证" v={k.overGuard} unit="段" c={k.overGuard ? '#ff4d4f' : '#2ee6a6'} />
        <SupKpi k="闸站泵站运行" v={k.pumpOn} unit={`/${k.gates ?? '--'}`} c="#3ff2ff" sub={`抽排 ${fmt(k.pumpFlow, 1)} m³/s`} />
      </div>
      <Panel title="风险对象" ext={<span className="sup-ext">超汛限 / 超警戒 · 超出 m</span>} style={{ flex: 1 }}>
        {!d && hydLoading(ov)}
        {d && !d.hot.length && <div className="empty">当前无超汛限、超警戒对象</div>}
        {(d?.hot || []).map((x, i) => <div key={i} className="sup-li" style={{ gridTemplateColumns: '44px 1fr 56px 56px', cursor: 'default' }}>
          <Tag c={x.kind === '水库' ? 'blue' : 'orange'}>{x.kind}</Tag>
          <div className="m"><b title={x.name}>{x.name}</b><span>水位 {fmt(x.v, 2)} m · {x.kind === '水库' ? '汛限' : '警戒'} {fmt(x.ref, 2)} m</span></div>
          <span className="v" style={{ color: x.text === '超保证' ? '#ff4d4f' : '#ff8a3d' }}>+{fmt(x.gap, 2)}</span>
          <span style={{ textAlign: 'right' }}><Tag c={x.text === '超保证' ? 'red' : 'orange'}>{x.text}</Tag></span>
        </div>)}
      </Panel>
    </div>

    <div className="sup-col">
      <Panel title="抢险队伍物资一张图" style={{ flex: 1.4 }} bodyStyle={{ padding: 0 }}>
        <SupMap mref={ref}>
          <div className="sup-ovl tl"><div className="row">
            {Object.entries(SITE).map(([n, [, c]]) => <label key={n}><input type="checkbox" checked={on[n]} onChange={e => setOn(x => ({ ...x, [n]: e.target.checked }))} />
              <span className="sup-lg"><i className="sq" style={{ background: c }} />{n}</span></label>)}
          </div></div>
          <div className="sup-ovl bl"><div className="row">
            {(d?.resources || []).map(x => <span key={x.kind + x.unit} className="sup-lg"><i style={{ background: SITE[x.kind]?.[1] || '#2fb4ff' }} />
              {x.kind} {x.sites} 处 · <b className="num" style={{ color: '#3ff2ff' }}>{fmt(x.qty, 0)}</b> {x.unit}</span>)}
          </div></div>
        </SupMap>
      </Panel>
      <Panel title="面雨量 · 过去 24h 实况与未来 24h 预报" ext={<span className="sup-ext">蓝色实况 · 紫色预报</span>} style={{ flex: 0.75 }} bodyStyle={{ padding: '6px 8px' }}>
        {trendO ? <Chart option={trendO} /> : hydLoading(ov)}
      </Panel>
    </div>

    <div className="sup-col">
      <Panel title="应急响应" ext={<span className="sup-ext">本级 · 上级 · 下级</span>} style={{ flex: 1.2 }}>
        {!d && hydLoading(ov)}
        {d && !d.responses.length && <div className="empty">暂无应急响应记录</div>}
        {(d?.responses || []).map(r => {
          const act = r.status === 'active'
          return <div key={r.id} className={'hyd-resp' + (act ? ' active' : '')}>
            <div className="t"><Tag c={HYD_LV[r.level]?.[2] || 'blue'}>{r.levelName}</Tag><b title={r.orgName}>{r.orgName}</b><Tag c="gray">{REL[r.rel]}</Tag>
              <span className={'st' + (act ? ' active' : '')}>{act ? '生效中' : '已解除'}</span></div>
            <div className="d" title={r.code}>{r.code} · {r.launcher} {supTs(r.createdAt)} 启动{r.liftedAt ? ` · ${r.liftedBy} ${supTs(r.liftedAt)} 解除` : ''}</div>
            {r.reason && <div className="d" title={r.reason}>{r.reason}</div>}
            {respOps(r)}
          </div>
        })}
      </Panel>
      <Panel title="过程记录" style={{ flex: 0.8 }}>
        {!d && hydLoading(ov)}
        {d && !d.logs.length && <div className="empty">暂无记录</div>}
        {(d?.logs || []).map(l => <div key={l.id} className="hyd-log"><em>{supTs(l.at)}</em>
          <div title={`${l.org} ${l.reason}`}><b style={{ color: ACT[l.action]?.[1] }}>{ACT[l.action]?.[0] || l.action}</b>
            {l.org} {l.action === 'launch' ? lvName(l.toLv) : l.action === 'lift' ? lvName(l.fromLv) : `${lvName(l.fromLv)}→${lvName(l.toLv)}`} · {l.by} · {l.reason}</div></div>)}
      </Panel>
      <Panel title={`各${d?.groupBy || '单位'}预报雨量与风险对象`} style={{ flex: 0.75 }} bodyStyle={{ padding: 4 }}>
        {unitO ? <Chart option={unitO} /> : hydLoading(ov)}
      </Panel>
    </div>

    {op && <Drawer title={op.action === 'lift' ? '解除应急响应' : '调整应急响应级别'} width={440} onClose={() => !busy && setOp(null)}>
      <div className="hyd-form">
        <label>响应<input className="hyd-in" disabled value={`${op.row.orgName} · ${op.row.levelName} · ${op.row.code}`} /></label>
        {op.action === 'adjust' && <label>调整为<select className="hyd-in" value={op.level} onChange={e => setOp(o => ({ ...o, level: Number(e.target.value) }))}>
          {[4, 3, 2, 1].filter(l => l !== op.row.level).map(l => <option key={l} value={l} disabled={high(l) && !op.row.canHigh}>
            {lvName(l)}（{l < op.row.level ? '升级' : '降级'}）{high(l) && !op.row.canHigh ? ' 须集团级' : ''}</option>)}</select></label>}
        <label>原因<input className="hyd-in" maxLength={200} placeholder={op.action === 'lift' ? '汛情解除' : '汛情变化'} value={op.reason} onChange={e => setOp(o => ({ ...o, reason: e.target.value }))} /></label>
        <div className="sup-mute">提交后写入应急响应台账并记一条过程记录；上级启动的响应下级不可调整，Ⅱ级及以上须集团级。</div>
        <div className="ft"><button className="btn ghost" disabled={busy} onClick={() => setOp(null)}>取消</button>
          <button className="btn" disabled={busy || (op.action === 'adjust' && op.level === op.row.level)} onClick={doOp}>{busy ? '提交中…' : '确认'}</button></div>
      </div>
    </Drawer>}
  </div>
}
