// 二次供水：泵房运行状态一张图、加压模式构成、下级单位运行分布、泵房异常清单（故障/离线/门禁/余氯/水箱清洗逾期）、单泵房 24h 压力/液位/余氯
import React, { useMemo, useState } from 'react'
import L from 'leaflet'
import { Panel, Chart, DataTable, Tag, fmt } from '../../components/ui'
import { useApi } from '../../api'
import { supApi } from './api'
import {
  useSupMap, SupMap, supIcon, supTip, useSupLayer, useSupFit, SupKpi, SupSeg, SupField, SupRole, usePerm, supStatusTag, supRateColor,
  SUP_LEGEND, supGrad, supTimeAxis, supCatAxis, supValAxis, supLine, supBar, supLimit, supPie,
} from './common'

export const SUP_PH_ST = { running: ['green', '运行'], standby: ['gray', '备用'], fault: ['red', '故障'], offline: ['yellow', '离线'] }
const ST_COLOR = { running: '#2ee6a6', standby: '#7a9ab8', fault: '#ff4d4f', offline: '#ffc53d' }
const FILTERS = [['all', '全部'], ['issue', '有异常'], ['fault', '故障'], ['offline', '离线']]

export default function Secondary() {
  const ov = useApi(() => supApi.secondary(), [])
  const perm = usePerm(supApi.perm)
  const d = ov.data
  const k = d?.kpi || {}
  const all = d?.list || []
  const [flt, setFlt] = useState('issue')
  const [sel, setSel] = useState(null)
  const [metric, setMetric] = useState('press')
  const list = useMemo(() => all.filter(p => flt === 'all' ? true : flt === 'issue' ? p.issues?.length : p.status === flt), [all, flt])
  const cur = all.find(p => p.id === sel) || list[0] || all[0]
  const ser = useApi(() => cur ? supApi.phSeries(cur.id) : Promise.resolve(null), [cur?.id])
  const [ref, map] = useSupMap({ zoom: 10 })

  useSupLayer(map, g => {
    all.forEach(p => {
      const on = cur?.id === p.id
      const m = L.marker([p.lat, p.lng], { icon: supIcon(p.status + (on ? ' sel' : ''), on ? 14 : p.status === 'fault' ? 12 : 9), zIndexOffset: on ? 1000 : p.status === 'fault' ? 500 : 0 })
      supTip(m, `<b>${p.name}</b><br/>${SUP_PH_ST[p.status]?.[1] || p.status} · ${p.mode} · ${fmt(p.households, 0)} 户<br/>出水 ${fmt(p.outP, 3)} MPa · 液位 ${fmt(p.tank, 0)}% · 余氯 ${fmt(p.cl, 2)}`
        + (p.issues?.length ? `<br/><span style="color:#ffc53d">${p.issues.join('、')}</span>` : ''))
      m.on('click', () => setSel(p.id)).addTo(g)
    })
  }, [d, cur?.id])
  useSupFit(map, all.map(p => [p.lat, p.lng]), d && 'ok')

  const modeO = useMemo(() => d && supPie(d.modes, { colors: ['#3ff2ff', '#2fb4ff', '#b37feb'], center: ['30%', '52%'], radius: ['46%', '70%'] }), [d])

  const unitO = useMemo(() => d && {
    grid: { left: 76, right: 14, top: 28, bottom: 20 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: supValAxis('', { scale: false, minInterval: 1 }),
    yAxis: { ...supCatAxis(d.byUnit.map(x => x.name)), inverse: true },
    series: ['running', 'standby', 'offline', 'fault'].map(s => supBar(SUP_PH_ST[s][1], d.byUnit.map(x => x[s]), ST_COLOR[s], { stack: 'a', barMaxWidth: 12 })),
  }, [d])

  const serO = useMemo(() => {
    const s = ser.data
    if (!s) return null
    const x = s.series
    const base = { grid: { left: 48, right: 46, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' }, xAxis: supTimeAxis() }
    if (metric === 'press') return { ...base,
      yAxis: supValAxis('MPa'),
      series: [
        supLine('出水压力', x.map(r => [r.ts, r.outP]), '#3ff2ff', { areaStyle: { color: supGrad('63,242,255', 0.25) }, markLine: supLimit(s.pumphouse.setP, '设定 ' + fmt(s.pumphouse.setP, 2), '#2ee6a6') }),
        supLine('进水压力', x.map(r => [r.ts, r.inP]), '#2fb4ff', { lineStyle: { color: '#2fb4ff', width: 1.5, type: 'dashed' } }),
      ] }
    return { ...base,
      yAxis: [supValAxis('液位 %', { min: 0, max: 100, scale: false }), supValAxis('余氯 mg/L', { position: 'right', splitLine: { show: false } })],
      series: [
        supLine('水箱液位', x.map(r => [r.ts, r.tank]), '#b37feb', { areaStyle: { color: supGrad('179,127,235', 0.25) } }),
        supLine('余氯', x.map(r => [r.ts, r.cl]), '#2ee6a6', { yAxisIndex: 1, markLine: supLimit(0.05, '末梢下限 0.05') }),
      ] }
  }, [ser.data, metric])

  const cols = [
    { k: 'name', t: '泵房', r: r => <span className="sup-ell" style={{ maxWidth: 140 }} title={`${r.code} · ${r.unit}`}>{r.name}</span> },
    { k: 'status', t: '状态', w: 52, r: r => supStatusTag(SUP_PH_ST, r.status) },
    { k: 'outP', t: '出水 MPa', w: 66, r: r => <span className="num" style={{ color: r.status !== 'offline' && r.outP < r.setP - 0.03 ? '#ffc53d' : undefined }}>{r.status === 'offline' ? '--' : fmt(r.outP, 3)}</span> },
    { k: 'tank', t: '液位', w: 44, r: r => <span className="num">{r.status === 'offline' ? '--' : fmt(r.tank, 0) + '%'}</span> },
    { k: 'cl', t: '余氯', w: 44, r: r => <span className="num" style={{ color: r.status !== 'offline' && r.cl < 0.05 ? '#ff4d4f' : undefined }}>{r.status === 'offline' ? '--' : fmt(r.cl, 2)}</span> },
    { k: 'issues', t: '异常', r: r => r.issues?.length ? <span className="sup-tags">{r.issues.map(x => <Tag key={x} c={x === '泵组故障' ? 'red' : 'orange'}>{x}</Tag>)}</span> : <Tag c="green">正常</Tag> },
  ]

  const grp = d?.groupBy || '下级单位'
  return <div className="sup-grid" style={{ gridTemplateColumns: '430px 1fr 590px' }}>
    <div className="sup-col">
      <Panel title="泵房概况" ext={<SupRole perm={perm} />} style={{ flex: 'none' }}>
        <div className="sup-kpis" style={{ gridTemplateColumns: 'repeat(3,1fr)' }}>
          <SupKpi k="泵房总数" v={k.total} unit="座" sub={`服务 ${fmt((k.households || 0) / 1e4, 2)} 万户`} />
          <SupKpi k="运行" v={k.running} unit="座" c="#2ee6a6" sub={`备用 ${k.standby ?? '--'} 座`} />
          <SupKpi k="在线率" v={fmt(k.online, 1)} unit="%" c={supRateColor(k.online)} />
          <SupKpi k="泵组故障" v={k.fault} unit="座" c={k.fault ? '#ff4d4f' : '#2ee6a6'} />
          <SupKpi k="通讯离线" v={k.offline} unit="座" c={k.offline ? '#ffc53d' : '#2ee6a6'} />
          <SupKpi k="门禁开启" v={k.door} unit="处" c={k.door ? '#ff8a3d' : '#2ee6a6'} />
          <SupKpi k="余氯偏低" v={k.lowCl} unit="座" c={k.lowCl ? '#ffc53d' : '#2ee6a6'} sub="< 0.05 mg/L" />
          <SupKpi k="清洗逾期" v={k.overdue} unit="座" c={k.overdue ? '#ffc53d' : '#2ee6a6'} sub="水箱半年一洗" />
          <SupKpi k="当前角色" v={perm.levelName || '--'} sub={perm.org} />
        </div>
      </Panel>
      <Panel title="加压模式构成" style={{ flex: 0.8 }} bodyStyle={{ padding: 4 }}>
        {modeO ? <Chart option={modeO} /> : <div className={ov.error ? 'empty' : 'loading'}>{ov.error || '加载中…'}</div>}
      </Panel>
      <Panel title={`按${grp}运行状态`} style={{ flex: 1 }} bodyStyle={{ padding: '6px 8px' }}>
        {unitO ? <Chart option={unitO} /> : <div className="loading">加载中…</div>}
      </Panel>
    </div>

    <div className="sup-col">
      <Panel title="二次供水泵房分布" ext={<span className="sup-ext">点击点位查看泵房运行</span>} style={{ flex: 1 }} bodyStyle={{ padding: 0 }}>
        <SupMap mref={ref}>
          <div className="sup-ovl bl"><div className="row">
            {Object.keys(SUP_PH_ST).map(s => <span key={s} className="sup-lg"><i style={{ background: ST_COLOR[s] }} />{SUP_PH_ST[s][1]} {k[s] ?? ''}</span>)}
          </div></div>
        </SupMap>
      </Panel>
    </div>

    <div className="sup-col">
      <Panel title="泵房运行清单" style={{ flex: 1.15 }} ext={<SupSeg value={flt} onChange={setFlt} options={FILTERS} />}>
        <div className="sup-tb"><DataTable columns={cols} rows={d ? list : undefined} onRow={r => setSel(r.id)} selected={cur?.id} /></div>
      </Panel>
      <Panel title={cur ? `${cur.name} · 近 24h` : '泵房运行曲线'} style={{ flex: 1 }}
        ext={<SupSeg value={metric} onChange={setMetric} options={[['press', '进出水压力'], ['tank', '液位 / 余氯']]} />}>
        {!cur ? <div className="empty">暂无泵房</div> : <div className="sup-split" style={{ gridTemplateColumns: '190px 1fr' }}>
          <div style={{ overflow: 'auto' }}>
            <SupField label="编号">{cur.code}</SupField>
            <SupField label="所属">{cur.unit}</SupField>
            <SupField label="状态">{supStatusTag(SUP_PH_ST, cur.status)}</SupField>
            <SupField label="加压模式">{cur.mode}</SupField>
            <SupField label="服务户数">{fmt(cur.households, 0)} 户</SupField>
            <SupField label="设定压力">{fmt(cur.setP, 2)} MPa</SupField>
            <SupField label="门禁">{cur.door === 'open' ? <span style={{ color: '#ff8a3d' }}>开启</span> : '关闭'}</SupField>
            <SupField label="水箱清洗">{cur.lastClean}（{cur.cleanDays} 天）</SupField>
          </div>
          <div>{serO ? <Chart option={serO} /> : <div className={ser.error ? 'empty' : 'loading'}>{ser.error || '加载中…'}</div>}</div>
        </div>}
      </Panel>
    </div>
  </div>
}
