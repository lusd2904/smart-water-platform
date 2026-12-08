import React, { useEffect, useMemo, useState } from 'react'
import { api } from '../../api'
import { Chart, Panel, Tag, fmt } from '../../components/ui'
import { aiApi } from './api'
import { DslView, EngineBadge, ResultTable, chartOption, exportCSV, limitMap, rangeText, CHART_LABEL } from './common'
import './ai.css'

const kindOf = n => (n.match(/【(.+?)】/) || [])[1]

export default function Report() {
  const [list, setList] = useState(null)
  const [cur, setCur] = useState(null)
  const [run, setRun] = useState(null)
  const [loading, setLoading] = useState(false)
  const [err, setErr] = useState('')
  const [defs, setDefs] = useState([])
  const [plants, setPlants] = useState([])
  const limits = useMemo(() => limitMap(defs), [defs])

  const load = async pick => {
    const l = await api.reports()
    setList(l)
    const t = pick ? l.find(x => x.id === pick) : l.find(x => x.creator === '系统预置') || l[0]
    if (t) exec(t)
  }
  useEffect(() => {
    api.metricDefs().then(setDefs).catch(() => {})
    api.plants().then(setPlants).catch(() => {})
    aiApi.reportInit().catch(() => {}).finally(() => load().catch(e => setErr(e.message)))
    // eslint-disable-next-line
  }, [])

  const exec = async t => {
    setCur(t); setLoading(true); setErr('')
    try { setRun(await aiApi.reportExec(t.id)) } catch (e) { setRun(null); setErr(e.message) } finally { setLoading(false) }
  }
  const del = async (t, e) => {
    e.stopPropagation()
    if (!window.confirm(`删除报表模板「${t.name}」？`)) return
    try { await aiApi.reportDelete(t.id); load() } catch (er) { alert(er.message) }
  }
  const init = async () => { const r = await aiApi.reportInit(); await load(); if (!r.created) alert('示例模板已存在') }

  const q = useMemo(() => { try { return cur ? JSON.parse(cur.dsl) : null } catch { return null } }, [cur])
  const result = run?.result
  const opt = useMemo(() => chartOption(result, limits, result?.query?.chart === 'table' ? 'bar' : undefined), [result, limits])
  // 达标判断（有限值的指标）
  const limitCols = (result?.columns || []).filter(c => limits[c.key])
  const compliance = limitCols.length && result ? result.rows.map(r => ({ dim: r.dim, over: limitCols.filter(c => r[c.key] > limits[c.key]).map(c => c.name) })) : null

  return <div className="grid" style={{ gridTemplateColumns: '400px 1fr' }}>
    <Panel title="报表模板" ext={<><span>{list?.length ?? 0} 个</span><button className="btn ghost" onClick={init}>初始化示例模板</button></>}>
      {!list ? <div className="loading">加载中…</div> : list.map(t => {
        const k = kindOf(t.name)
        let tq = {}; try { tq = JSON.parse(t.dsl) } catch { /* noop */ }
        return <div key={t.id} className={'ai-tpl' + (cur?.id === t.id ? ' on' : '')} onClick={() => exec(t)}>
          <div className="h">{k && <span className={'kd ' + k}>{k}</span>}<b>{t.name.replace(/【.+?】/, '')}</b>
            {t.creator !== '系统预置' && <span className="del" onClick={e => del(t, e)}>删除</span>}</div>
          <div className="p">{t.prompt}</div>
          <div className="m"><span>{rangeText(tq.timeRange)}</span><span>{CHART_LABEL[tq.chart] || ''}</span><span>{t.creator}</span></div>
        </div>
      })}
      <div className="muted" style={{ fontSize: 12, marginTop: 8, lineHeight: 1.7 }}>在“智能问数”中对任一回答点击“保存为报表”，即可沉淀为模板。模板保存的是查询口径而非 SQL，运行时按当前组织视角与数据权限重新取数，相对时间自动滚动。</div>
    </Panel>

    <div className="grid" style={{ gridTemplateRows: 'auto 1fr 300px', minHeight: 0 }}>
      <Panel title={<>{cur ? cur.name : '报表'}<EngineBadge suffix="报表解读" /></>} ext={cur && <>
        <button className="btn ghost" onClick={() => exec(cur)}>↻ 重新运行</button>
        <button className="btn" disabled={!result} onClick={() => exportCSV(result, cur.name.replace(/【.+?】/, ''))}>导出 CSV</button></>}>
        {cur && <div className="ai-rep-h">
          <div style={{ flex: 1 }}><div className="ai-sub" style={{ marginTop: 0 }}>AI 报表解读</div>
            <div className="ai-ans">{loading ? '运行中…' : err ? <span style={{ color: 'var(--red)' }}>{err}</span> : run?.answer}</div>
            <div className="muted" style={{ fontSize: 12, marginTop: 6 }}>依据：右侧查询口径（语义层指标 + 当前数据权限），运行时按相对时间重新取数</div></div>
          <div style={{ width: 620 }}><DslView q={q} defs={defs} plants={plants} scopeCount={plants.length} /></div>
        </div>}
      </Panel>
      <Panel title="报表图表" ext={result && <span>{result.rows.length} 行 · {rangeText(result.query.timeRange)}</span>}>
        {result?.rows?.length ? (opt ? <Chart option={opt} /> : <ResultTable result={result} limits={limits} />) : <div className="empty">{loading ? '运行中…' : '暂无数据'}</div>}
      </Panel>
      <Panel title="报表数据" ext={compliance && <span>达标 <b className="num" style={{ color: 'var(--green)' }}>{compliance.filter(c => !c.over.length).length}</b> / {compliance.length} 座</span>}>
        {result && (compliance
          ? <ComplianceTable result={result} limits={limits} compliance={compliance} />
          : <ResultTable result={result} limits={limits} />)}
      </Panel>
    </div>
  </div>
}

function ComplianceTable({ result, limits, compliance }) {
  const cols = result.columns
  return <table className="tb"><thead><tr>{cols.map(c => <th key={c.key}>{c.unit ? `${c.name}(${c.unit})` : c.name}{limits[c.key] ? <span className="muted"> ≤{limits[c.key]}</span> : null}</th>)}<th>达标情况</th></tr></thead>
    <tbody>{result.rows.map((r, i) => <tr key={i}>{cols.map(c => <td key={c.key}>{c.key === 'dim' ? r.dim :
      <span className="num" style={limits[c.key] && r[c.key] > limits[c.key] ? { color: 'var(--red)' } : null}>{fmt(r[c.key], 3)}
        {limits[c.key] ? <span className="muted" style={{ marginLeft: 6, fontSize: 11 }}>{Math.round(r[c.key] / limits[c.key] * 100)}%</span> : null}</span>}</td>)}
      <td>{compliance[i].over.length ? <Tag c="red">超标：{compliance[i].over.join('、')}</Tag> : <Tag c="green">全部达标</Tag>}</td></tr>)}</tbody></table>
}
