// 信息公开：按厂配置对外公开的出水指标与更新频次，按启用项快照发布 / 撤回，发布记录追溯
// 公众端 /open/quality 只展示“生效中”记录对应厂站的已启用指标
import React, { useEffect, useState } from 'react'
import { Panel, DataTable, Pager, fmt } from '../../components/ui'
import { useApi } from '../../api'
import { papi } from './api'
import { Kpi, Field, STag, REC_ST, useToast, usePrompt, slicePage, tsFmt } from './common'
import './public.css'

const MX_SIZE = 10, REC_SIZE = 9
const FREQ_S = { hourly: '每小时', daily: '每日' }
const over = v => v && v.value != null && v.limit > 0 && v.value > v.limit

export default function Disclose() {
  const [ver, setVer] = useState(0)
  const meta = useApi(() => papi.meta(), [])
  const items = useApi(() => papi.discloseItems(), [ver])
  const [recPlant, setRecPlant] = useState('')
  const recs = useApi(() => papi.discloseRecords(recPlant ? { plantId: recPlant } : {}), [recPlant, ver])
  const [q, setQ] = useState('')
  const [page, setPage] = useState(1), [rpage, setRpage] = useState(1)
  const [saving, setSaving] = useState('')
  const [sel, setSel] = useState(null)
  const [toast, say] = useToast()
  const [prompt, ask] = usePrompt()
  const k = items.data?.kpi
  const metrics = meta.data?.metrics || []
  const plants = (items.data?.plants || []).filter(p => !q || p.plant.name.includes(q) || (p.plant.district || '').includes(q)).map(p => ({ ...p, id: p.plant.id }))
  const recList = recs.data?.list

  useEffect(() => setPage(1), [q])
  useEffect(() => setRpage(1), [recPlant])
  // 选中记录随列表刷新同步（发布/撤回后状态变化）
  useEffect(() => {
    if (!recList) return
    setSel(s => (s && recList.find(r => r.id === s.id)) || recList[0] || null)
  }, [recList])

  const save = (p, code, patch) => {
    const cur = p.items[code]
    const key = p.plant.id + code
    setSaving(key)
    papi.discloseItemSave({ plantId: p.plant.id, metricCode: code, enabled: cur.enabled, freq: cur.freq, ...patch })
      .then(() => setVer(v => v + 1)).catch(e => say(e.message, true)).finally(() => setSaving(''))
  }
  const publish = p => ask({
    title: `发布水质信息 · ${p.plant.name}`, label: '发布说明', max: 100, placeholder: '可空，默认“例行发布”', okText: '发布',
    text: `将按当前启用的 ${p.enabled} 项指标快照发布；该厂上一条生效记录自动标记为“已更新”，公众端即时生效。`,
    onOk: v => papi.disclosePublish(p.plant.id, v).then(() => { setRecPlant(''); setVer(x => x + 1); say(`${p.plant.name} 已发布`) }),
  })
  const revoke = r => ask({
    title: `撤回发布 · ${r.plantName}`, label: '撤回原因', min: 2, max: 100, danger: true, okText: '撤回',
    text: `撤回 ${tsFmt(r.publishedAt, 'full')} 的发布记录后，公众端将不再展示该厂水质数据，直至重新发布。`,
    onOk: v => papi.discloseRevoke(r.id, v).then(() => { setVer(x => x + 1); say('已撤回') }),
  })

  const mxCols = [
    { k: 'plant', t: '厂站', w: 190, r: p => <div style={{ lineHeight: '18px' }}><span className="pub-ell" style={{ maxWidth: 180, display: 'block' }} title={p.plant.name}>{p.plant.name}</span>
      <span className="muted pub-ell" style={{ fontSize: 11, maxWidth: 180, display: 'block' }}>{p.plant.district || '--'} · {p.plant.standard || '--'}</span></div> },
    ...metrics.map(m => ({ k: m.code, t: `${m.name}（≤${m.limit}）`, w: 168, r: p => {
      const it = p.items[m.code] || { enabled: false, freq: 'daily' }
      const v = p.values?.find(x => x.code === m.code)
      const busy = saving === p.plant.id + m.code
      return <div className={'pub-mx' + (it.enabled ? '' : ' off')}>
        <label className="l"><input type="checkbox" checked={it.enabled} disabled={busy} onChange={e => save(p, m.code, { enabled: e.target.checked })} />
          <select className="pub-sel" value={it.freq} disabled={busy} onChange={e => save(p, m.code, { freq: e.target.value })}>
            {Object.keys(FREQ_S).map(f => <option key={f} value={f}>{FREQ_S[f]}</option>)}</select></label>
        <span className={'val' + (over(v) ? ' over' : '')}>{v?.value != null ? fmt(v.value, 2) : '--'} {m.unit}{over(v) ? ' 超限' : ''}</span>
      </div>
    } })),
    { k: 'enabled', t: '启用', w: 56, r: p => <span className="num">{p.enabled} / {metrics.length}</span> },
    { k: 'public', t: '公开状态', w: 150, r: p => <div style={{ lineHeight: '18px' }}>
      {p.last ? <STag map={REC_ST} s={p.last.status} /> : <span className="muted">未发布</span>}
      <span className="num muted" style={{ display: 'block', fontSize: 11 }}>{p.last ? tsFmt(p.last.publishedAt) : '--'}</span></div> },
    { k: 'op', t: '操作', w: 72, r: p => <button className="btn sm" disabled={!p.enabled} title={p.enabled ? '' : '请先启用公开指标'} onClick={e => { e.stopPropagation(); publish(p) }}>发布</button> },
  ]

  const recCols = [
    { k: 'publishedAt', t: '发布时间', w: 86, r: r => <span className="num">{tsFmt(r.publishedAt)}</span> },
    { k: 'plantName', t: '厂站', r: r => <span className="pub-ell" style={{ maxWidth: 150 }} title={r.plantName}>{r.plantName}</span> },
    { k: 'metrics', t: '指标', w: 60, r: r => <span className="num" title={r.metricNames.join('、')}>{r.metricNames.length} 项</span> },
    { k: 'status', t: '状态', w: 76, r: r => <STag map={REC_ST} s={r.status} /> },
    { k: 'op', t: '操作', w: 60, r: r => r.status === 'published' ? <button className="btn sm danger" onClick={e => { e.stopPropagation(); revoke(r) }}>撤回</button> : <span className="muted">--</span> },
  ]

  return <div className="pub-grid" style={{ gridTemplateColumns: '1fr 620px' }}>
    {toast}{prompt}
    <div className="pub-col">
      <div className="pub-kpis" style={{ gridTemplateColumns: 'repeat(5,1fr)' }}>
        <Kpi k="管辖厂站" v={k?.plants} unit="座" sub="可配置公开项的厂站" />
        <Kpi k="对外公开厂站" v={k?.publicPlants} unit="座" c="#2ee6a6" sub={k ? `公开率 ${k.plants ? Math.round(k.publicPlants / k.plants * 100) : 0}%` : ''} />
        <Kpi k="已启用公开项" v={k?.enabledItems} unit="项" c="#3ff2ff" sub={k ? `共 ${k.plants * metrics.length} 项可配置` : ''} />
        <Kpi k="近30天发布" v={k?.published30} unit="次" c="#ffc53d" sub="含已更新、已撤回" />
        <Kpi k="最近发布" v={k ? tsFmt(k.lastAt) : null} sub={k?.lastAt ? tsFmt(k.lastAt, 'date') : '尚未发布'} />
      </div>
      <Panel title="公开项配置" style={{ flex: 1 }} bodyStyle={{ display: 'flex', flexDirection: 'column', overflow: 'hidden' }}
        ext={<span className="pub-tip">勾选即对外公开，“每小时”取最新实时值，“每日”取昨日日均值；配置变更后需重新发布才对公众生效</span>}>
        <div className="pub-tools">
          <input className="ipt" style={{ width: 260 }} maxLength={30} placeholder="厂站名称 / 行政区" value={q} onChange={e => setQ(e.target.value.trim())} />
          <span className="sp" />
          <span className="pub-tip"><span style={{ color: 'var(--red)' }}>红色</span>为当前值超出排放限值</span>
        </div>
        <div className="pub-tb mx">{items.error ? <div className="empty">{items.error}</div>
          : <DataTable columns={mxCols} rows={items.data && slicePage(plants, page, MX_SIZE)} />}</div>
        {items.data && <Pager page={page} size={MX_SIZE} total={plants.length} onChange={setPage} />}
      </Panel>
    </div>

    <div className="pub-col">
      <Panel title="发布记录" style={{ height: 470, flex: 'none' }} bodyStyle={{ display: 'flex', flexDirection: 'column', overflow: 'hidden' }}
        ext={<select className="pub-sel" style={{ maxWidth: 220 }} value={recPlant} onChange={e => setRecPlant(e.target.value)}>
          <option value="">全部厂站</option>{(items.data?.plants || []).map(p => <option key={p.plant.id} value={p.plant.id}>{p.plant.name}</option>)}</select>}>
        <div className="pub-tb">{recs.error ? <div className="empty">{recs.error}</div>
          : <DataTable columns={recCols} rows={recList && slicePage(recList, rpage, REC_SIZE)} onRow={setSel} selected={sel?.id} />}</div>
        {recList && <Pager page={rpage} size={REC_SIZE} total={recList.length} onChange={setRpage} />}
      </Panel>
      <Panel title="发布详情" style={{ flex: 1 }} bodyStyle={{ overflow: 'hidden' }}>
        {!sel ? <div className="empty">暂无发布记录</div> : <>
          <div className="pub-head"><STag map={REC_ST} s={sel.status} /><span className="pub-ell" style={{ flex: 1 }} title={sel.plantName}>{sel.plantName}</span></div>
          <div className="pub-fields">
            <Field label="发布时间"><span className="num">{tsFmt(sel.publishedAt, 'full')}</span></Field>
            <Field label="发布人">{sel.operator || '--'}</Field>
            <Field label="发布说明" title={sel.note}>{sel.note || '--'}</Field>
            <Field label="公开指标" title={sel.metricNames.join('、')}>{sel.metricNames.join('、') || '--'}</Field>
            {sel.status === 'revoked' && <>
              <Field label="撤回时间"><span className="num">{tsFmt(sel.revokedAt, 'full')}</span></Field>
              <Field label="撤回原因" title={sel.revokeReason}>{sel.revokeReason || '--'}</Field></>}
          </div>
          <div className="pub-sub">发布时数值快照</div>
          <div className="pub-cards">{(sel.values || []).slice(0, 4).map(v => <div key={v.code} className={'pub-card' + (v.value == null ? ' na' : over(v) ? ' bad' : '')}>
            <div className="n"><span>{v.name}</span><span>限值 ≤ {v.limit} {v.unit}</span></div>
            <div className="v">{v.value != null ? fmt(v.value, 2) : '暂无数据'}{v.value != null && <small>{v.unit}</small>}</div>
            <div className="l">{FREQ_S[v.freq] || '--'}更新 · {v.value == null ? '--' : over(v) ? '超出限值' : '达标'}</div>
          </div>)}</div>
        </>}
      </Panel>
    </div>
  </div>
}
