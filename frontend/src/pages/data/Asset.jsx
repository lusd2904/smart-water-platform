// 数据资产：资产目录（分层/主题/搜索）、ODS→DWD→DWS→ADS 分层统计、主题域、安全分级、热点资产、选中资产的血缘图
import React, { useEffect, useMemo, useState } from 'react'
import { Panel, Chart, DataTable, Pager, fmt } from '../../components/ui'
import { dataApi } from './api'
import { useData, Kpi, Kpis, Sel, Box, pieOpt, barOpt, grad, big, tsLabel, LAYER_COLOR, LAYER_DESC, SEC_COLOR } from './common'
import './data.css'

const SIZE = 8
const LAYERS = ['ODS', 'DWD', 'DWS', 'ADS']
const TOPICS = ['水质', '设备', '能耗', '安全', '运营', '气象']
const layerTag = l => <span className="dp-layer" style={{ background: LAYER_COLOR[l] || '#8aa' }}>{l}</span>

function lineageOpt(lg) {
  // 按分层排列：x 为层，y 为层内序号
  const byLayer = {}
  lg.nodes.forEach(n => { (byLayer[n.layer] = byLayer[n.layer] || []).push(n) })
  const data = lg.nodes.map(n => {
    const arr = byLayer[n.layer], i = arr.indexOf(n)
    const self = n.dir === 'self'
    return {
      name: n.code, x: LAYERS.indexOf(n.layer) * 260, y: (i - (arr.length - 1) / 2) * 62, label: n.name, layer: n.layer,
      symbol: 'roundRect', symbolSize: self ? [150, 34] : [136, 28],
      itemStyle: { color: self ? 'rgba(63,242,255,.28)' : 'rgba(0,60,140,.55)', borderColor: self ? '#3ff2ff' : LAYER_COLOR[n.layer], borderWidth: self ? 2 : 1, shadowBlur: self ? 14 : 0, shadowColor: '#3ff2ff' },
    }
  })
  return {
    tooltip: { formatter: p => p.dataType === 'node' ? `${p.data.layer} · ${p.data.label}<br/>${p.data.name}` : `${p.data.source} → ${p.data.target}` },
    series: [{
      type: 'graph', layout: 'none', roam: true, data, edgeSymbol: ['none', 'arrow'], edgeSymbolSize: 7,
      label: { show: true, color: '#e3f3ff', fontSize: 11, formatter: p => p.data.label.length > 10 ? p.data.label.slice(0, 10) + '…' : p.data.label },
      lineStyle: { color: 'rgba(63,242,255,.55)', width: 1.2, curveness: 0.15 },
      links: lg.edges.map(e => ({ source: e.from, target: e.to })),
    }],
  }
}

export default function Asset() {
  const ov = useData(() => dataApi.assetOverview())
  const [f, setF] = useState({ layer: '', topic: '', keyword: '' })
  const [page, setPage] = useState(1)
  const [sel, setSel] = useState(null)
  const list = useData(() => dataApi.assets({ ...f, page, size: SIZE }), [f.layer, f.topic, f.keyword, page])
  useEffect(() => { if (!sel && list.data?.list?.length) setSel(list.data.list.find(x => x.layer === 'DWS') || list.data.list[0]) }, [list.data])
  const lg = useData(() => sel ? dataApi.lineage(sel.id) : Promise.resolve(null), [sel?.id])
  const set = (k, v) => { setF(x => ({ ...x, [k]: v })); setPage(1) }
  const lgOpt = useMemo(() => lg.data && lineageOpt(lg.data), [lg.data])
  const d = ov.data

  const cols = [
    { k: 'layer', t: '分层', w: '10%', r: r => layerTag(r.layer) },
    { k: 'name', t: '资产名称', w: '28%', r: r => <span title={r.name}>{r.name}</span> },
    { k: 'table', t: '物理表', w: '22%', r: r => <span className="dp-code" title={r.table}>{r.table}</span> },
    { k: 'topic', t: '主题', w: '8%' },
    { k: 'rows', t: '记录数', w: '11%', r: r => <span className="num">{big(r.rows)}</span> },
    { k: 'plantName', t: '厂站', w: '11%' },
    { k: 'owner', t: '负责', w: '10%' },
  ]

  return <div className="dp-grid" style={{ gridTemplateColumns: '1fr 1.45fr 1fr' }}>
    <div className="dp-col">
      <Panel title="资产概况" style={{ height: 232, flex: 'none' }} className="dp-nos">
        {d ? <Kpis cols={3}>
          <Kpi k="数据资产" v={fmt(d.kpi.assets, 0)} unit="项" />
          <Kpi k="记录总量" v={big(d.kpi.rows)} unit="条" />
          <Kpi k="存储量" v={fmt(d.kpi.sizeGb, 1)} unit="GB" />
          <Kpi k="字段数" v={fmt(d.kpi.fields, 0)} unit="个" />
          <Kpi k="主题域" v={d.kpi.topics} unit="个" />
          <Kpi k="覆盖厂站" v={d.kpi.plants} unit="座" />
        </Kpis> : <div className="loading">加载中…</div>}
      </Panel>
      <Panel title="数据分层" style={{ height: 330, flex: 'none' }}>
        <Box s={ov}>{d => <Chart option={{
          ...barOpt(d.byLayer.map(x => `${x.k}\n${LAYER_DESC[x.k] || ''}`), [], {}),
          legend: { textStyle: { color: '#9cc9f0' }, top: 0, right: 10, itemWidth: 12, itemHeight: 8 },
          grid: { left: 40, right: 46, top: 32, bottom: 40 },
          yAxis: [{ type: 'value', name: '项', nameTextStyle: { color: '#7fb0dd' } }, { type: 'value', name: 'GB', nameTextStyle: { color: '#7fb0dd' }, splitLine: { show: false } }],
          series: [
            { name: '资产数', type: 'bar', barMaxWidth: 22, data: d.byLayer.map(x => ({ value: x.n, itemStyle: { color: grad(LAYER_COLOR[x.k], 'rgba(0,60,140,.2)') } })) },
            { name: '存储(GB)', type: 'line', yAxisIndex: 1, data: d.byLayer.map(x => x.v), symbolSize: 6, lineStyle: { color: '#ffc53d' }, itemStyle: { color: '#ffc53d' } },
          ],
        }} />}</Box>
      </Panel>
      <Panel title="主题域分布" style={{ flex: 1 }}>
        <Box s={ov}>{d => <Chart option={pieOpt(d.byTopic.map(x => ({ name: x.k, value: x.n })), { unit: ' 项' })} />}</Box>
      </Panel>
    </div>

    <div className="dp-col">
      <Panel title="资产目录" style={{ flex: 1 }} bodyStyle={{ display: 'flex', flexDirection: 'column', overflow: 'hidden' }}>
        <div className="dp-bar-tools">
          <span className="lb">分层</span><Sel value={f.layer} onChange={v => set('layer', v)} options={LAYERS.map(l => [l, `${l} ${LAYER_DESC[l]}`])} />
          <span className="lb">主题</span><Sel value={f.topic} onChange={v => set('topic', v)} options={TOPICS} />
          <input className="dp-inp" placeholder="资产名 / 表名" value={f.keyword} onChange={e => set('keyword', e.target.value)} />
          <span className="sp" /><span className="dp-tip">点击行查看血缘</span>
        </div>
        <div className="dp-tb"><DataTable columns={cols} rows={list.data?.list || (list.error ? [] : null)} onRow={setSel} selected={sel?.id} /></div>
        <Pager page={page} size={SIZE} total={list.data?.total || 0} onChange={setPage} />
      </Panel>
      <Panel title={sel ? `数据血缘 · ${sel.name}` : '数据血缘'} ext={sel && <span>{sel.plantName} · {sel.table}</span>} style={{ height: 390, flex: 'none' }} className="dp-nos">
        {!sel ? <div className="empty">选择资产查看血缘</div> : !lg.data ? <div className="loading">加载中…</div>
          : lg.data.nodes.length <= 1 ? <div className="empty">该资产无上下游</div> : <Chart option={lgOpt} />}
      </Panel>
    </div>

    <div className="dp-col">
      <Panel title="热点资产 TOP8（记录数）" style={{ flex: 1 }}>
        <Box s={ov}>{d => <div className="dp-list">{d.hot.map((a, i) => <div key={a.id} className={'dp-li click' + (sel?.id === a.id ? ' on' : '')} onClick={() => setSel(a)}>
          <span className={'no' + (i < 3 ? ' top' : '')}>{i + 1}</span>
          <div className="m"><b title={a.name}>{a.name}</b><span>{a.plantName} · {a.table} · 更新 {tsLabel(a.updatedAt)}</span></div>
          <div className="r">{big(a.rows)}<small>{layerTag(a.layer)}</small></div>
        </div>)}</div>}</Box>
      </Panel>
      <Panel title="安全分级" style={{ height: 270, flex: 'none' }}>
        <Box s={ov}>{d => <Chart option={pieOpt(d.bySecurity.map(x => ({ name: x.k, value: x.n, itemStyle: { color: SEC_COLOR[x.k] } })), { unit: ' 项' })} />}</Box>
      </Panel>
    </div>
  </div>
}
