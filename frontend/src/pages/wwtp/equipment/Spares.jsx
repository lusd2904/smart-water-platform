import React, { useEffect, useMemo, useState } from 'react'
import { api } from '../../../api'
import { useApp } from '../../../ctx'
import { DataTable, Pager, fmt } from '../../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudChart, HudTag, HudDropdown, HudDeepLink, Icon } from '../../../components/hud'
import { Loading, Empty } from '../shared/hud'
import { eqApi, tfmt, dfmt } from './api'

// 备品备件（E 范式，驾驶舱只读）：4 张 KPI + 2 行卡片（分类库存 / 安全库存预警 / 台账 / 详情 / 出入库流水）；领用出库、采购入库深链业务系统办理
const CAT_C = { 密封件: 'blue', 轴承: 'orange', 易损件: 'yellow', 电气: 'red', 仪表耗材: 'green', '膜/灯管': 'blue', 润滑油品: 'gray' }

function StockBar({ s }) {
  const r = s.safeStock ? s.stock / s.safeStock : 1
  const c = s.stock === 0 ? '#f87171' : r < 1 ? '#fbbf24' : '#34d399'
  return <span className="eq-stock"><i><b style={{ width: `${Math.min(100, r * 50)}%`, background: c }} /><em /></i>
    <span className="num" style={{ color: c }}>{fmt(s.stock, 0)}</span><small>/{fmt(s.safeStock, 0)} {s.unit}</small></span>
}

// 厂站筛选（多厂时显示玻璃下拉，单厂不显示）
export function PlantSelect({ plants, value, onChange }) {
  if (!plants || plants.length <= 1) return null
  return <HudDropdown icon="factory" value={value} items={[{ k: '', t: '全部厂站' }, ...plants.map(p => ({ k: p.id, t: p.shortName || p.name }))]}
    onChange={k => onChange(k)} menuWidth={200} />
}

export default function Spares() {
  const { ver } = useApp()
  const [plants, setPlants] = useState(null)
  const [pf, setPf] = useState('')
  const [stats, setStats] = useState(null)
  const [f, setF] = useState({ category: '', keyword: '', low: '' })
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [list, setList] = useState({ list: null, total: 0 })
  const [sel, setSel] = useState(null)
  const [tx, setTx] = useState(null)
  const size = 17

  useEffect(() => { api.plants().then(ps => setPlants(ps.sort((a, b) => a.id - b.id))).catch(() => setPlants([])) }, [ver])
  const pname = useMemo(() => Object.fromEntries((plants || []).map(p => [p.id, p.shortName])), [plants])
  useEffect(() => { setStats(null); eqApi.spareStats(pf ? { plantId: pf } : {}).then(setStats).catch(() => setStats({ byCategory: [], lowList: [], recent: [] })) }, [pf, ver])
  useEffect(() => {
    setList(l => ({ ...l, list: null }))
    const p = { page, size }; if (pf) p.plantId = pf
    Object.entries(f).forEach(([k, v]) => { if (v) p[k] = v })
    eqApi.spares(p).then(setList).catch(() => setList({ list: [], total: 0 }))
  }, [pf, f, page, ver])
  useEffect(() => {
    if (!sel) { setTx(null); return }
    setTx(null); eqApi.spareTxns(sel.id).then(r => { setTx(r.list); setSel(r.part) }).catch(() => setTx([]))
    // eslint-disable-next-line
  }, [sel?.id])
  const setFilter = (k, v) => { setPage(1); setF(o => ({ ...o, [k]: v })) }

  const catOpt = useMemo(() => stats?.byCategory?.length ? {
    grid: { left: 70, right: 56, top: 6, bottom: 20 }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' }, valueFormatter: v => fmt(v, 2) + ' 万元' },
    xAxis: { type: 'value' }, yAxis: { type: 'category', data: stats.byCategory.map(c => c.category).reverse() },
    series: [{ type: 'bar', barWidth: 12, data: stats.byCategory.map(c => +(c.value / 10000).toFixed(2)).reverse(), label: { show: true, position: 'right', color: '#cbd5e1', fontFamily: 'var(--font-num)', formatter: p => p.value + '万' },
      itemStyle: { borderRadius: [0, 3, 3, 0], color: { type: 'linear', x: 0, y: 0, x2: 1, y2: 0, colorStops: [{ offset: 0, color: 'rgba(56,189,248,.25)' }, { offset: 1, color: '#38bdf8' }] } } }],
  } : null, [stats])

  const ok = stats && stats.kinds != null
  const txRows = sel ? tx : stats?.recent

  return <div className="ww-e eq-sp">
    <HudKpis style={{ gridColumn: '1/-1' }}>
      <HudKpi k="备件品类" icon="box" v={stats?.kinds} n={0} unit="项" sub={pf ? `厂站：${pname[pf] || pf}` : '全部厂站'} />
      <HudKpi k="库存金额" icon="money" v={ok ? stats.value / 10000 : null} n={1} unit="万元" color="var(--hud-primary)" />
      <HudKpi k="库存预警" icon="alert" kind="dual" sv={[
        { k: '低于安全库存', v: stats?.low, n: 0, unit: '项', color: 'var(--hud-warn)' },
        { k: '零库存', v: stats?.zero, n: 0, unit: '项', color: 'var(--hud-danger)' },
      ]} />
      <HudKpi k="近 30 天出入库" icon="refresh" kind="dual" sv={[
        { k: '入库', v: ok ? stats.in30 / 10000 : null, n: 1, unit: '万元', color: 'var(--hud-ok)' },
        { k: '领用', v: ok ? stats.out30 / 10000 : null, n: 1, unit: '万元', color: 'var(--hud-orange)' },
      ]} />
    </HudKpis>

    <HudPanel className="eq-l1" title="分类库存金额" icon="chart">
      {!stats ? <div className="hud-skel" style={{ flex: 1 }} /> : catOpt ? <HudChart option={catOpt} /> : <Empty text="暂无备件分类" />}
    </HudPanel>
    <HudPanel className="eq-l2" title="安全库存预警" icon="alert" ext={<span>库存 / 安全库存 由低到高</span>} bodyStyle={{ display: 'flex', flexDirection: 'column' }}>
      {!stats ? <Loading /> : !stats.lowList?.length ? <Empty text="库存充足" /> :
        <div className="ww-scroll eq-rank">{stats.lowList.map(s => <div key={s.id} className="it" onClick={() => setSel(s)}>
          <HudTag c={s.stock === 0 ? 'red' : 'amber'}>{s.stock === 0 ? '缺货' : '不足'}</HudTag>
          <div style={{ minWidth: 0 }}><div className="nm">{s.name} <span className="t-muted">{s.spec}</span></div>
            <div className="sub">{pname[s.plantId]} · 适用{s.deviceCat} · 采购周期 {s.leadDays} 天</div></div>
          <div className="hv num" style={{ fontSize: 16, color: s.stock === 0 ? 'var(--hud-danger)' : 'var(--hud-warn)' }}>{fmt(s.stock, 0)}<small>/{fmt(s.safeStock, 0)}</small></div>
        </div>)}</div>}
    </HudPanel>

    <HudPanel className="eq-mid" title="备件台账" icon="list" ext={<span>点击行查看详情与流水</span>} bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 8, padding: '8px 12px' }}>
      <div className="eq-bar">
        <PlantSelect plants={plants} value={pf} onChange={v => { setPage(1); setSel(null); setPf(v) }} />
        <HudDropdown value={f.category} items={[{ k: '', t: '全部分类' }, ...(stats?.byCategory || []).map(c => ({ k: c.category, t: c.category, r: c.kinds }))]}
          onChange={k => setFilter('category', k)} menuWidth={180} />
        <button className={'hud-pill' + (f.low ? ' active' : '')} onClick={() => setFilter('low', f.low ? '' : '1')}>
          <Icon n={f.low ? 'checkSq' : 'alert'} s={14} />仅低于安全库存</button>
        <input className="eq-ipt" style={{ width: 180, marginLeft: 'auto' }} placeholder="名称 / 编码 / 规格" value={kw} onChange={e => setKw(e.target.value)} onKeyDown={e => e.key === 'Enter' && setFilter('keyword', kw.trim())} />
        <button className="hud-btn sm" onClick={() => setFilter('keyword', kw.trim())}><Icon n="search" s={13} />查询</button>
      </div>
      <div className="ww-scroll">
        <DataTable rows={list.list} onRow={setSel} selected={sel?.id} columns={[
          { k: 'code', t: '编码', w: 80, r: s => <span className="num" style={{ color: 'var(--hud-primary)' }}>{s.code}</span> },
          { k: 'name', t: '名称 / 规格', r: s => <span>{s.name} <span className="t-muted">{s.spec}</span></span> },
          { k: 'category', t: '分类', w: 76, r: s => <HudTag c={CAT_C[s.category] || 'gray'}>{s.category}</HudTag> },
          { k: 'deviceCat', t: '适用设备', w: 76 },
          { k: 'plantId', t: '厂站', w: 70, r: s => pname[s.plantId] || s.plantId },
          { k: 'stock', t: '库存 / 安全库存', w: 170, r: s => <StockBar s={s} /> },
          { k: 'price', t: '单价(元)', w: 76, r: s => <span className="num">{fmt(s.price, 0)}</span> },
          { k: 'location', t: '库位', w: 66, r: s => <span className="num">{s.location}</span> },
        ]} />
        {list.list && !list.list.length && <Empty text="没有符合条件的备件" />}
      </div>
      <Pager page={page} size={size} total={list.total} onChange={setPage} />
    </HudPanel>

    <HudPanel className="eq-r1" title="备件详情" icon="box">
      {!sel ? <Empty text="在台账或预警列表中选择一个备件" /> : <div className="eq-det">
        <div className="hd"><b>{sel.name}</b><span className="t-muted">{sel.spec}</span><HudTag c={CAT_C[sel.category] || 'gray'}>{sel.category}</HudTag></div>
        <div className="kv">
          <div><span>编码</span><b className="num">{sel.code}</b></div><div><span>厂站</span><b>{pname[sel.plantId]}</b></div>
          <div><span>适用设备</span><b>{sel.deviceCat}</b></div><div><span>库位</span><b className="num">{sel.location}</b></div>
          <div><span>供应商</span><b>{sel.supplier}</b></div><div><span>采购周期</span><b>{sel.leadDays} 天</b></div>
          <div><span>最近入库</span><b className="num">{dfmt(sel.lastIn)}</b></div><div><span>最近领用</span><b className="num">{dfmt(sel.lastOut)}</b></div>
        </div>
        <div className="big"><StockBar s={sel} /><span className="t-muted">库存金额 ¥{fmt(sel.stock * sel.price, 0)}</span></div>
        {sel.stock < sel.safeStock && <div className="eq-warn"><Icon n="alert" s={14} />低于安全库存，建议补货 {fmt(sel.safeStock * 2 - sel.stock, 0)} {sel.unit}（采购周期 {sel.leadDays} 天）</div>}
        <div className="ft"><span className="t-muted">领用出库、采购入库请到业务系统办理</span>
          <HudDeepLink inline to="/biz/equip/spares" params={{ id: sel.id, plantId: sel.plantId }} style={{ marginLeft: 'auto' }} /></div>
      </div>}
    </HudPanel>
    <HudPanel className="eq-r2" title={sel ? `出入库流水 · ${sel.name}` : '最近出入库'} icon="clock" bodyStyle={{ display: 'flex', flexDirection: 'column', padding: '6px 10px' }}>
      {!txRows ? <Loading /> : !txRows.length ? <Empty text="暂无出入库记录" /> : <div className="ww-scroll"><DataTable rows={txRows} columns={[
        { k: 'ts', t: '时间', w: 96, r: t => <span className="num">{tfmt(t.ts)}</span> },
        ...(sel ? [] : [{ k: 'partName', t: '备件', r: t => <span title={t.partName}>{t.partName}</span> }]),
        { k: 'kind', t: '类型', w: 44, r: t => <HudTag c={t.kind === 'in' ? 'green' : 'orange'}>{t.kind === 'in' ? '入库' : '出库'}</HudTag> },
        { k: 'qty', t: '数量', w: 40, r: t => <span className="num">{fmt(t.qty, 0)}</span> },
        ...(sel ? [{ k: 'remark', t: '说明', r: t => <span title={t.remark}>{t.remark}</span> }] : []),
        { k: 'operator', t: '经办', w: 70 },
      ]} /></div>}
    </HudPanel>
  </div>
}
