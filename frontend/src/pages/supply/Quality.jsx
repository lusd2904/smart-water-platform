// 水质保障：出厂/管网/末梢三级监测点（GB 5749-2022 余氯·浊度·pH）、综合与分项合格率、近 24h 合格率、下级单位末梢余氯、超标点 48h 曲线
import React, { useMemo, useState } from 'react'
import L from 'leaflet'
import { Panel, Chart, DataTable, Tag, fmt } from '../../components/ui'
import { useApi } from '../../api'
import { supApi } from './api'
import {
  useSupMap, SupMap, supIcon, supTip, useSupLayer, useSupFit, SupKpi, SupSeg, SupRate, SupRole, usePerm, supRateColor,
  SUP_LEGEND, supGrad, supTimeAxis, supCatAxis, supValAxis, supLine, supBar, supLimit,
} from './common'

const KIND = { factory: ['blue', '出厂水'], network: ['green', '管网水'], tap: ['gray', '末梢水'] }
const KIND_SIZE = { factory: 13, network: 10, tap: 8 }

export default function Quality() {
  const ov = useApi(() => supApi.quality(), [])
  const perm = usePerm(supApi.perm)
  const d = ov.data
  const k = d?.kpi || {}
  const lim = d?.limits || {}
  const all = d?.list || []
  const [kind, setKind] = useState('')
  const [onlyBad, setOnlyBad] = useState(false)
  const [sel, setSel] = useState(null)
  const [metric, setMetric] = useState('cl')
  const list = useMemo(() => all.filter(p => (!kind || p.kind === kind) && (!onlyBad || p.issues?.length)), [all, kind, onlyBad])
  const cur = all.find(p => p.id === sel) || list[0] || all[0]
  const ser = useApi(() => cur ? supApi.qpSeries(cur.id) : Promise.resolve(null), [cur?.id])
  const [ref, map] = useSupMap({ zoom: 10 })

  useSupLayer(map, g => {
    all.forEach(p => {
      if (kind && p.kind !== kind) return
      const on = cur?.id === p.id
      const bad = p.issues?.length
      const m = L.marker([p.lat, p.lng], { icon: supIcon((bad ? 'bad' : 'ok') + (on ? ' sel' : ''), on ? 14 : KIND_SIZE[p.kind] || 9), zIndexOffset: on ? 1000 : bad ? 500 : 0 })
      supTip(m, `<b>${p.name}</b>（${KIND[p.kind]?.[1] || p.kind}）<br/>余氯 ${fmt(p.cl, 2)} · 浊度 ${fmt(p.turb, 2)} NTU · pH ${fmt(p.ph, 2)}`
        + (bad ? `<br/><span style="color:#ff4d4f">${p.issues.join('、')}</span>` : ''))
      m.on('click', () => setSel(p.id)).addTo(g)
    })
  }, [d, cur?.id, kind])
  useSupFit(map, all.map(p => [p.lat, p.lng]), d && 'ok')

  const passO = useMemo(() => d && {
    grid: { left: 40, right: 14, top: 22, bottom: 22 }, tooltip: { trigger: 'axis', valueFormatter: v => fmt(v, 1) + '%' }, legend: { show: false },
    xAxis: supTimeAxis(), yAxis: supValAxis('%', { max: 100 }),
    series: [supLine('综合合格率', d.pass.map(r => [r.ts, r.rate]), '#2ee6a6', { areaStyle: { color: supGrad('46,230,166', 0.25) } })],
  }, [d])

  const unitO = useMemo(() => d && {
    grid: { left: 76, right: 46, top: 8, bottom: 20 }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: supValAxis('', { scale: false }),
    yAxis: { ...supCatAxis(d.byUnit.map(x => x.name)), inverse: true },
    series: [supBar('末梢平均余氯', d.byUnit.map(x => ({ value: x.tapCl, itemStyle: { color: x.tapCl < lim.clTap ? '#ff4d4f' : x.tapCl < lim.clTap * 2 ? '#ffc53d' : '#2ee6a6' } })), '#2ee6a6',
      { barMaxWidth: 12, label: { show: true, position: 'right', color: '#cfe8ff', fontSize: 11, formatter: p => fmt(p.value, 2) }, markLine: supLimit(lim.clTap, '下限 ' + lim.clTap) })],
  }, [d])

  const serO = useMemo(() => {
    const s = ser.data
    if (!s) return null
    const x = s.series
    const base = { grid: { left: 48, right: 50, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' }, xAxis: supTimeAxis('{dd}日{HH}时') }
    if (metric === 'ph') return { ...base,
      yAxis: supValAxis('pH', { min: 6, max: 9, scale: false }),
      series: [supLine('pH', x.map(r => [r.ts, r.ph]), '#b37feb', { markLine: { ...supLimit(6.5, '6.5'), data: [{ yAxis: 6.5 }, { yAxis: 8.5 }], label: { color: '#ff4d4f', fontSize: 11, position: 'insideEndTop' } } })] }
    return { ...base,
      yAxis: [supValAxis('余氯 mg/L'), supValAxis('浊度 NTU', { position: 'right', splitLine: { show: false } })],
      series: [
        supLine('余氯', x.map(r => [r.ts, r.cl]), '#2ee6a6', { areaStyle: { color: supGrad('46,230,166', 0.2) }, markLine: supLimit(s.clMin, '余氯下限 ' + s.clMin) }),
        supLine('浊度', x.map(r => [r.ts, r.turb]), '#ffc53d', { yAxisIndex: 1, markLine: supLimit(s.turbMax, '浊度上限 ' + s.turbMax, '#ff8a3d') }),
      ] }
  }, [ser.data, metric])

  const cols = [
    { k: 'name', t: '监测点', r: r => <span className="sup-ell" style={{ maxWidth: 140 }} title={`${r.code} · ${r.unit}`}>{r.name}</span> },
    { k: 'kind', t: '类型', w: 58, r: r => <Tag c={KIND[r.kind]?.[0]}>{KIND[r.kind]?.[1] || r.kind}</Tag> },
    { k: 'cl', t: '余氯', w: 48, r: r => <span className="num" style={{ color: r.cl < r.clMin ? '#ff4d4f' : undefined }}>{fmt(r.cl, 2)}</span> },
    { k: 'turb', t: '浊度', w: 48, r: r => <span className="num" style={{ color: r.turb > lim.turb ? '#ff4d4f' : undefined }}>{fmt(r.turb, 2)}</span> },
    { k: 'ph', t: 'pH', w: 44, r: r => <span className="num" style={{ color: r.ph < lim.phMin || r.ph > lim.phMax ? '#ff4d4f' : undefined }}>{fmt(r.ph, 2)}</span> },
    { k: 'issues', t: '判定', r: r => r.issues?.length ? <span className="sup-tags">{r.issues.map(x => <Tag key={x} c="red">{x}</Tag>)}</span> : <Tag c="green">合格</Tag> },
  ]

  const grp = d?.groupBy || '下级单位'
  return <div className="sup-grid" style={{ gridTemplateColumns: '430px 1fr 580px' }}>
    <div className="sup-col">
      <Panel title="水质合格率" ext={<SupRole perm={perm} />} style={{ flex: 'none' }}>
        <div className="sup-kpis" style={{ gridTemplateColumns: 'repeat(3,1fr)' }}>
          <SupKpi k="监测点" v={k.points} unit="个" sub="出厂 / 管网 / 末梢" />
          <SupKpi k="综合合格率" v={fmt(k.rate, 1)} unit="%" c={supRateColor(k.rate)} sub="GB 5749-2022" />
          <SupKpi k="当前超标" v={k.over} unit="点" c={k.over ? '#ff4d4f' : '#2ee6a6'} />
          <SupKpi k="余氯合格率" v={fmt(k.clRate, 1)} unit="%" c={supRateColor(k.clRate)} sub={`出厂≥${lim.clFactory ?? '--'} 末梢≥${lim.clTap ?? '--'}`} />
          <SupKpi k="浊度合格率" v={fmt(k.turbRate, 1)} unit="%" c={supRateColor(k.turbRate)} sub={`≤ ${lim.turb ?? '--'} NTU`} />
          <SupKpi k="pH 合格率" v={fmt(k.phRate, 1)} unit="%" c={supRateColor(k.phRate)} sub={`${lim.phMin ?? '--'} ~ ${lim.phMax ?? '--'}`} />
        </div>
      </Panel>
      <Panel title="分类合格率" style={{ flex: 'none' }} bodyStyle={{ padding: '8px 12px' }}>
        {!d ? <div className={ov.error ? 'empty' : 'loading'}>{ov.error || '加载中…'}</div>
          : d.byKind.map(x => <SupRate key={x.kind} n={x.name} v={x.rate} c={supRateColor(x.rate)} text={`${x.ok}/${x.n} · ${fmt(x.rate, 1)}%`} />)}
      </Panel>
      <Panel title="近 24h 综合合格率" style={{ flex: 1 }} bodyStyle={{ padding: '6px 8px' }}>
        {passO ? <Chart option={passO} /> : <div className="loading">加载中…</div>}
      </Panel>
      <Panel title={`按${grp}末梢平均余氯`} style={{ flex: 1 }} bodyStyle={{ padding: '6px 8px' }} ext={<span className="sup-ext">mg/L</span>}>
        {unitO ? <Chart option={unitO} /> : <div className="loading">加载中…</div>}
      </Panel>
    </div>

    <div className="sup-col">
      <Panel title="水质监测点分布" style={{ flex: 1 }} bodyStyle={{ padding: 0 }}
        ext={<SupSeg value={kind} onChange={setKind} options={[['', '全部'], ['factory', '出厂'], ['network', '管网'], ['tap', '末梢']]} />}>
        <SupMap mref={ref}>
          <div className="sup-ovl bl"><div className="row">
            <span className="sup-lg"><i style={{ background: '#2ee6a6' }} />合格</span>
            <span className="sup-lg"><i style={{ background: '#ff4d4f' }} />超标</span>
            <span className="sup-mute">点位大小：出厂 &gt; 管网 &gt; 末梢</span>
          </div></div>
        </SupMap>
      </Panel>
    </div>

    <div className="sup-col">
      <Panel title="监测点判定" style={{ flex: 1.1 }}
        ext={<SupSeg value={onlyBad ? 'bad' : 'all'} onChange={v => setOnlyBad(v === 'bad')} options={[['all', '全部'], ['bad', `仅超标${k.over ? ' ' + k.over : ''}`]]} />}>
        <div className="sup-tb"><DataTable columns={cols} rows={d ? list : undefined} onRow={r => setSel(r.id)} selected={cur?.id} /></div>
      </Panel>
      <Panel title={cur ? `${cur.name} · 近 48h` : '监测曲线'} style={{ flex: 1 }} bodyStyle={{ padding: '6px 8px' }}
        ext={<SupSeg value={metric} onChange={setMetric} options={[['cl', '余氯 / 浊度'], ['ph', 'pH']]} />}>
        {serO ? <Chart option={serO} /> : <div className={ser.error ? 'empty' : 'loading'}>{ser.error || (cur ? '加载中…' : '暂无监测点')}</div>}
      </Panel>
    </div>
  </div>
}
