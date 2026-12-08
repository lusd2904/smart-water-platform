// 堤防河湖：堤段水位对比警戒/保证、堤防一张图、单段水位过程（72h + 预报 24h）、险情上报 → 处置 → 销号（真实写库，按角色能力控制）
import React, { useMemo, useState } from 'react'
import L from 'leaflet'
import { Panel, Chart, DataTable, Pager, Tag, Drawer, fmt } from '../../components/ui'
import { useApi } from '../../api'
import { hydApi } from './api'
import {
  useSupMap, SupMap, supTip, useSupLayer, useSupFit, SupKpi, SupSeg, SupRole, SupOps, usePerm, useSupToast, supStatusTag, SUP_LEGEND,
  supTimeAxis, supCatAxis, supValAxis, supLine, supBar, supPie, supTs,
} from '../supply/common'
import { HYD_STATE_C, hydStateTag, hydMarks, hydNowMark, hydNow, hydLoading } from './common'

export const HYD_HAZ_ST = { reported: ['yellow', '已上报'], handling: ['orange', '处置中'], closed: ['gray', '已销号'] }
const NEXT = {
  reported: [['handling', '开始处置', 'hazHandle']],
  handling: [['closed', '销号', 'hazClose']],
}
const GRADE_C = { 一般: 'blue', 较大: 'orange', 重大: 'red' }
const KIND_C = ['#2fb4ff', '#3ff2ff', '#ffc53d', '#ff8a3d', '#b37feb', '#ff4d4f']

export default function Levee() {
  const [ver, setVer] = useState(0)
  const ov = useApi(() => hydApi.levee(), [ver])
  const perm = usePerm(hydApi.perm)
  const caps = perm.caps || {}
  const d = ov.data
  const k = d?.kpi || {}
  const ls = d?.levees || []
  const [sel, setSel] = useState(null)
  const cur = ls.find(x => x.id === sel) || ls[0]
  const ser = useApi(() => cur ? hydApi.leveeSeries(cur.id) : Promise.resolve(null), [cur?.id, ver])
  const [st, setSt] = useState('open')
  const [page, setPage] = useState(1)
  const hz = useApi(() => hydApi.hazards({ page, size: 8, status: st }), [page, st, ver])
  const [busy, setBusy] = useState(false)
  const [form, setForm] = useState(null)
  const [toast, say] = useSupToast()

  const [ref, map] = useSupMap({ zoom: 10 })
  useSupLayer(map, g => {
    ls.forEach(l => {
      const c = HYD_STATE_C[l.state] || '#2ee6a6'
      const on = l.id === cur?.id
      if (on) L.polyline([[l.lat, l.lng], [l.lat2, l.lng2]], { color: '#fff', weight: 10, opacity: 0.35 }).addTo(g)
      const p = L.polyline([[l.lat, l.lng], [l.lat2, l.lng2]], { color: c, weight: on ? 6 : 4, opacity: 0.95 })
      supTip(p, `<b>${l.name}</b>（${l.grade} 级 · ${fmt(l.lengthKm, 1)} km）· ${l.state}<br/>水位 ${fmt(l.level, 2)} m · 警戒 ${fmt(l.warn, 2)} · 保证 ${fmt(l.guard, 2)}<br/>险工险段 ${l.riskPoints} 处 · 未销号险情 ${l.open} 起 · 最近巡查 ${l.lastPatrol}`)
      p.on('click', () => setSel(l.id)).addTo(g)
      if (l.open > 0) L.circleMarker([(l.lat + l.lat2) / 2, (l.lng + l.lng2) / 2], { radius: 5, color: '#ff4d4f', weight: 2, fillColor: '#ff4d4f', fillOpacity: 0.8, interactive: false }).addTo(g)
    })
  }, [d, cur?.id])
  useSupFit(map, ls.flatMap(l => [[l.lat, l.lng], [l.lat2, l.lng2]]), d && 'ok')

  const move = (o, s) => {
    setBusy(true)
    hydApi.hazUpdate(o.id, s).then(r => { say(`${r.code} → ${HYD_HAZ_ST[r.status]?.[1]}`); setVer(v => v + 1) })
      .catch(e => say(e.message, true)).finally(() => setBusy(false))
  }
  const openForm = () => setForm({ leveeId: cur?.id, kind: '渗水', grade: '一般', location: '', remark: '' })
  const submit = () => {
    setBusy(true)
    hydApi.hazCreate({ ...form, leveeId: Number(form.leveeId) })
      .then(o => { say(`已上报险情 ${o.code}（${o.leveeName}），待处置`); setForm(null); setSt('open'); setPage(1); setVer(v => v + 1) })
      .catch(e => say('上报失败：' + e.message, true)).finally(() => setBusy(false))
  }

  const serO = useMemo(() => {
    const s = ser.data
    if (!s) return null
    const l = s.levee
    return {
      grid: { left: 48, right: 46, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
      xAxis: supTimeAxis('{dd}日{HH}时'),
      yAxis: [supValAxis('水位 m', { min: v => Math.floor((Math.min(v.min, l.baseLv) - 0.2) * 10) / 10, max: v => Math.ceil((Math.max(v.max, l.guard) + 0.15) * 10) / 10 }),
        supValAxis('雨量 mm', { position: 'right', splitLine: { show: false }, scale: false, inverse: true, max: v => Math.max(10, Math.ceil(v.max * 2.5)) })],
      series: [
        supLine('河湖水位', s.series.map(x => [x.ts, x.level]), '#3ff2ff', {
          markLine: hydMarks([['yAxis', l.warn, '警戒 ' + fmt(l.warn, 2), '#ffc53d'], ['yAxis', l.guard, '保证 ' + fmt(l.guard, 2), '#ff4d4f'], hydNowMark(hydNow(s.series))]),
        }),
        supBar('雨量', s.series.map(x => [x.ts, x.rain]), 'rgba(47,180,255,.55)', { yAxisIndex: 1, barMaxWidth: 5 }),
      ],
    }
  }, [ser.data])

  const kindO = useMemo(() => d && supPie((d.kinds || []).map(x => ({ name: x.k, value: x.n })), { center: ['30%', '52%'], radius: ['42%', '68%'], colors: KIND_C }), [d])
  const dailyO = useMemo(() => d && {
    grid: { left: 30, right: 8, top: 16, bottom: 22 }, tooltip: { trigger: 'axis' }, legend: { show: false },
    xAxis: supCatAxis(d.daily.map(x => x.date)), yAxis: supValAxis('', { scale: false, minInterval: 1 }),
    series: [supBar('发现险情', d.daily.map(x => x.n), '#ff8a3d', { barMaxWidth: 8 })],
  }, [d])

  const cols = [
    { k: 'code', t: '险情编号', w: 122, r: r => <span className="num" title={`上报 ${r.reporter} ${supTs(r.createdAt)}`}>{r.code}</span> },
    { k: 'leveeName', t: '堤段 / 桩号', r: r => <span className="sup-ell" style={{ maxWidth: 120 }} title={`${r.leveeName} ${r.location}\n${r.remark}`}>{r.leveeName} {r.location}</span> },
    { k: 'kind', t: '类型', w: 46, r: r => <Tag c={r.kind === '管涌' || r.kind === '滑坡' || r.kind === '漫溢' ? 'red' : 'orange'}>{r.kind}</Tag> },
    { k: 'grade', t: '等级', w: 46, r: r => <Tag c={GRADE_C[r.grade] || 'blue'}>{r.grade}</Tag> },
    { k: 'status', t: '状态', w: 64, r: r => <span title={r.lastBy ? `${r.lastBy} ${supTs(r.lastAt)}` : ''}>{supStatusTag(HYD_HAZ_ST, r.status)}</span> },
    { k: 'op', t: '操作', w: 76, r: r => <SupOps row={r} next={NEXT} caps={caps} onMove={move} busy={busy} /> },
  ]

  return <div className="sup-grid" style={{ gridTemplateColumns: '410px 1fr 580px' }}>
    {toast}
    <div className="sup-col">
      <div className="sup-kpis" style={{ gridTemplateColumns: 'repeat(3,1fr)' }}>
        <SupKpi k="堤防" v={k.levees} unit="段" sub={`堤线 ${fmt(k.length, 1)} km`} />
        <SupKpi k="超警戒" v={k.overWarn} unit="段" c={k.overWarn ? '#ff8a3d' : '#2ee6a6'} />
        <SupKpi k="超保证" v={k.overGuard} unit="段" c={k.overGuard ? '#ff4d4f' : '#2ee6a6'} />
        <SupKpi k="未销号险情" v={k.open} unit="起" c={k.open ? '#ffc53d' : '#2ee6a6'} sub={`险工险段 ${k.risk ?? '--'} 处`} />
        <SupKpi k="巡查超期" v={k.overdue} unit="段" c={k.overdue ? '#ffc53d' : '#2ee6a6'} sub="超过 7 天未巡查" />
        <SupKpi k="当前角色" v={perm.levelName || '--'} sub={perm.org} />
      </div>
      <Panel title="堤段水位（距警戒）" ext={<span className="sup-ext">水位 m · 距警戒 m</span>} style={{ flex: 1 }}>
        {!d && hydLoading(ov)}
        {ls.map(l => <div key={l.id} className={'sup-li' + (cur?.id === l.id ? ' on' : '')} style={{ gridTemplateColumns: '1fr 50px 50px 58px' }} onClick={() => setSel(l.id)}>
          <div className="m"><b title={l.code}>{l.name}</b><span>{l.unit} · {l.grade} 级 · 巡查 {l.patrolDays} 天前{l.open ? ` · 险情 ${l.open}` : ''}</span></div>
          <span className="v" style={{ color: HYD_STATE_C[l.state], fontSize: 14 }}>{fmt(l.level, 2)}</span>
          <span className="v" style={{ color: l.gap > 0 ? '#ff8a3d' : '#7fa9d0' }}>{l.gap > 0 ? '+' : ''}{fmt(l.gap, 2)}</span>
          <span style={{ textAlign: 'right' }}>{hydStateTag(l.state)}</span>
        </div>)}
      </Panel>
    </div>

    <div className="sup-col">
      <Panel title="堤防河湖一张图" style={{ flex: 1.35 }} bodyStyle={{ padding: 0 }} ext={<SupRole perm={perm} />}>
        <SupMap mref={ref}>
          <div className="sup-ovl bl"><div className="row">
            <span className="sup-lg"><i className="ln" style={{ background: '#2ee6a6' }} />正常</span>
            <span className="sup-lg"><i className="ln" style={{ background: '#ffc53d' }} />接近警戒</span>
            <span className="sup-lg"><i className="ln" style={{ background: '#ff8a3d' }} />超警戒</span>
            <span className="sup-lg"><i className="ln" style={{ background: '#ff4d4f' }} />超保证</span>
            <span className="sup-lg"><i style={{ background: '#ff4d4f' }} />有未销号险情</span></div></div>
        </SupMap>
      </Panel>
      <Panel title={cur ? `${cur.name} · 水位过程（72h + 预报 24h）` : '水位过程'} style={{ flex: 0.85 }} bodyStyle={{ padding: '6px 8px' }}
        ext={ser.data && <span className="sup-ext">{ser.data.levee.river} · 堤顶 {fmt(ser.data.levee.crest, 2)} m · 测站 {ser.data.station || '--'}</span>}>
        {serO ? <Chart option={serO} /> : hydLoading(ser)}
      </Panel>
    </div>

    <div className="sup-col">
      <Panel title="险情处置" style={{ flex: 1.4 }}
        ext={<>
          {caps.hazReport ? <button className="btn sup-sm" disabled={busy || !ls.length} onClick={openForm}>上报险情</button> : <span className="sup-hint" title={(perm.rules || []).join('\n')}>只读</span>}
          <SupSeg value={st} onChange={v => { setSt(v); setPage(1) }} options={[['open', '未销号'], ['reported', '已上报'], ['handling', '处置中'], ['closed', '已销号'], ['', '全部']]} />
        </>}>
        {hz.error && <div className="empty">{hz.error}</div>}
        <div className="sup-tb"><DataTable columns={cols} rows={hz.data?.list} /></div>
        {hz.data && <Pager page={page} size={8} total={hz.data.total} onChange={setPage} />}
      </Panel>
      <div className="sup-row" style={{ gridTemplateColumns: '1fr 1fr', flex: 0.7 }}>
        <Panel title="险情类型" bodyStyle={{ padding: 4 }}>{kindO ? <Chart option={kindO} /> : hydLoading(ov)}</Panel>
        <Panel title="近 30 日险情发现" bodyStyle={{ padding: 4 }}>{dailyO ? <Chart option={dailyO} /> : hydLoading(ov)}</Panel>
      </div>
    </div>

    {form && <Drawer title="上报堤防险情" width={440} onClose={() => !busy && setForm(null)}>
      <div className="hyd-form">
        <label>堤段<select className="hyd-in" value={form.leveeId || ''} onChange={e => setForm(f => ({ ...f, leveeId: e.target.value }))}>
          {ls.map(l => <option key={l.id} value={l.id}>{l.name}（{l.unit}）</option>)}</select></label>
        <label>险情类型<select className="hyd-in" value={form.kind} onChange={e => setForm(f => ({ ...f, kind: e.target.value }))}>
          {(d?.hazKinds || []).map(x => <option key={x}>{x}</option>)}</select></label>
        <label>险情等级<select className="hyd-in" value={form.grade} onChange={e => setForm(f => ({ ...f, grade: e.target.value }))}>
          {(d?.hazGrades || []).map(x => <option key={x}>{x}</option>)}</select></label>
        <label>桩号位置<input className="hyd-in" maxLength={32} placeholder="如 K3+250 迎水坡" value={form.location} onChange={e => setForm(f => ({ ...f, location: e.target.value }))} /></label>
        <label>情况描述<input className="hyd-in" maxLength={200} placeholder="巡堤查险发现" value={form.remark} onChange={e => setForm(f => ({ ...f, remark: e.target.value }))} /></label>
        <div className="sup-mute">上报后写入险情台账（状态：已上报），并刷新该堤段最近巡查日期；厂站级开始处置，区域级及以上销号。</div>
        <div className="ft"><button className="btn ghost" disabled={busy} onClick={() => setForm(null)}>取消</button>
          <button className="btn" disabled={busy || !form.leveeId} onClick={submit}>{busy ? '提交中…' : '确认上报'}</button></div>
      </div>
    </Drawer>}
  </div>
}
