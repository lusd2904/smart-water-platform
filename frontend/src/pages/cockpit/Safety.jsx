import React, { useMemo, useState } from 'react'
import { useApi } from '../../api'
import { useApp } from '../../ctx'
import { Panel, Chart, Stat, fmt, DataTable, statusTag, Tag, Drawer } from '../../components/ui'
import { Icon } from '../portal/icons'
import { ck } from './api'
import { Seg, Load, AiCard, dstr, mdhm } from './widgets'
import { HZ_LEVEL_C, HZ_STATUS_C, HZ_NEXT, GAS_OK } from './common'
import './cockpit.css'

// 安全监管（详细设计 2.6）：隐患排查闭环 + 有限空间/危险作业票 + 危化品台账 + 有毒气体监测 + 视频 AI 事件
// 数据：/cockpit/safety（表 safety_hazards / safety_permits / safety_chemicals；alarms 中 category=安全 或 source=video；monitor_points kind=gas）
const HZ_FLOW = ['待整改', '整改中', '待验收', '已闭环']
const PERMIT_C = { 待审批: 'yellow', 作业中: 'blue', 已完成: 'green', 已作废: 'gray' }
const LV = { 1: ['red', '一级'], 2: ['orange', '二级'], 3: ['yellow', '三级'] }
const gasOk = p => p.kind !== '有限空间' || (p.gasO2 >= GAS_OK.o2[0] && p.gasO2 <= GAS_OK.o2[1] && p.gasH2S < GAS_OK.h2s && p.gasCH4 < GAS_OK.ch4)

export default function Safety() {
  const { ver } = useApp()
  const [rl, setRl] = useState(0)
  const st = useApi(() => ck.safety(), [ver, rl]), d = st.data
  const [hs, setHs] = useState('open')
  const [cur, setCur] = useState(null)
  const [busy, setBusy] = useState(false)
  const [msg, setMsg] = useState(null)

  const hz = d?.hazards || [], pm = d?.permits || [], ch = d?.chemicals || [], gas = d?.gas || []
  const video = (d?.alarms || []).filter(a => a.source === 'video')
  const now = Date.now()
  const k = useMemo(() => {
    const open = hz.filter(h => h.status !== '已闭环'), overdue = hz.filter(h => h.overdue), major = open.filter(h => h.level === '重大')
    const active = pm.filter(p => p.status === '作业中'), conf7 = pm.filter(p => p.kind === '有限空间' && now - new Date(p.startAt) < 7 * 864e5)
    const highStock = ch.filter(c => c.stock / c.maxStock > 0.9), stale = ch.filter(c => now - new Date(c.checkedAt) > 30 * 864e5)
    const gasOver = gas.filter(g => g.peak24 >= 1), gasWarn = gas.filter(g => g.peak24 >= 0.8 && g.peak24 < 1)
    return { open, overdue, major, active, conf7, highStock, stale, gasOver, gasWarn, closeRate: hz.length ? (hz.length - open.length) / hz.length * 100 : null }
  }, [d])

  const hzRows = useMemo(() => hz.filter(h => hs === 'all' ? true : hs === 'open' ? h.status !== '已闭环' : hs === 'overdue' ? h.overdue : h.status === '已闭环')
    .sort((a, b) => (b.overdue - a.overdue) || ({ 重大: 3, 较大: 2, 一般: 1 }[b.level] - { 重大: 3, 较大: 2, 一般: 1 }[a.level]) || new Date(a.deadline) - new Date(b.deadline)), [d, hs])

  const advance = async (h, to) => {
    setBusy(true); setMsg(null)
    try { const x = await ck.hazardUpdate(h.id, { status: to }); setCur(c => c && c.id === h.id ? { ...c, ...x, plantName: h.plantName, overdue: to !== '已闭环' && c.overdue } : c); setRl(r => r + 1); setMsg(`已流转为「${to}」`) }
    catch (e) { setMsg('操作失败：' + e.message) } finally { setBusy(false) }
  }

  const catOpt = useMemo(() => {
    const cats = [...new Set(hz.map(h => h.category))]
    return {
      grid: { left: 64, right: 14, top: 26, bottom: 8 }, legend: { top: 0, right: 6, textStyle: { color: '#9cc9f0', fontSize: 11 }, itemWidth: 10, itemHeight: 6 },
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } }, xAxis: { type: 'value', show: false, minInterval: 1 },
      yAxis: { type: 'category', inverse: true, data: cats, axisTick: { show: false }, axisLabel: { color: '#cfe8ff', fontSize: 11, interval: 0 } },
      series: [['重大', '#ff4d4f'], ['较大', '#ff8a3d'], ['一般', '#ffc53d']].map(([lv, c]) => ({ name: lv, type: 'bar', stack: 'a', barWidth: 10, itemStyle: { color: c },
        data: cats.map(x => hz.filter(h => h.category === x && h.level === lv).length) })),
    }
  }, [d])
  const plantOpt = useMemo(() => {
    const m = {}; hz.forEach(h => { const x = m[h.plantName] = m[h.plantName] || { n: 0, c: 0, o: 0 }; x.n++; if (h.status === '已闭环') x.c++; if (h.overdue) x.o++ })
    const ps = Object.keys(m)
    return {
      grid: { left: 36, right: 36, top: 28, bottom: 22 }, legend: { top: 0, right: 6, textStyle: { color: '#9cc9f0', fontSize: 11 }, itemWidth: 10, itemHeight: 6 },
      tooltip: { trigger: 'axis' }, xAxis: { type: 'category', data: ps, axisLabel: { fontSize: 11, interval: 0 } },
      yAxis: [{ type: 'value', minInterval: 1 }, { type: 'value', max: 100, splitLine: { show: false }, axisLabel: { formatter: '{value}%' } }],
      series: [
        { name: '未闭环', type: 'bar', stack: 's', barWidth: 14, itemStyle: { color: '#ff8a3d' }, data: ps.map(p => m[p].n - m[p].c) },
        { name: '已闭环', type: 'bar', stack: 's', itemStyle: { color: '#2fb4ff' }, data: ps.map(p => m[p].c) },
        { name: '闭环率', type: 'line', yAxisIndex: 1, symbolSize: 6, lineStyle: { color: '#2ee6a6' }, itemStyle: { color: '#2ee6a6' }, data: ps.map(p => +(m[p].c / m[p].n * 100).toFixed(1)) },
      ],
    }
  }, [d])

  const hzCols = [
    { k: 'level', t: '等级', w: 54, r: h => <Tag c={HZ_LEVEL_C[h.level]}>{h.level}</Tag> },
    { k: 'category', t: '类别', w: 72 },
    { k: 'title', t: '隐患描述', r: h => <span title={h.title}>{h.title}</span> },
    { k: 'plantName', t: '厂站', w: 70 },
    { k: 'location', t: '位置', w: 110 },
    { k: 'finder', t: '发现人', w: 70 },
    { k: 'deadline', t: '整改期限', w: 92, r: h => <span className="num" style={{ color: h.overdue ? '#ff4d4f' : undefined }}>{dstr(h.deadline)}{h.overdue ? ' 逾期' : ''}</span> },
    { k: 'status', t: '状态', w: 70, r: h => <Tag c={HZ_STATUS_C[h.status]}>{h.status}</Tag> },
  ]
  const pmCols = [
    { k: 'code', t: '作业票号', w: 100, r: p => <span className="num">{p.code}</span> },
    { k: 'kind', t: '类型', w: 76, r: p => <Tag c={p.kind === '有限空间' ? 'orange' : 'blue'}>{p.kind}</Tag> },
    { k: 'plantName', t: '厂站', w: 64 },
    { k: 'location', t: '作业位置' },
    { k: 'leader', t: '负责/监护', w: 96, r: p => `${p.leader}/${p.guardian}` },
    { k: 'gas', t: 'O₂ / H₂S / CH₄', w: 130, r: p => p.kind !== '有限空间' ? <span className="muted">—</span> :
      <span className="num" style={{ color: gasOk(p) ? '#2ee6a6' : '#ff4d4f' }}>{p.gasO2}% / {p.gasH2S} / {p.gasCH4}</span> },
    { k: 'startAt', t: '作业时段', w: 118, r: p => <span className="num">{mdhm(p.startAt).slice(0, 8)}–{mdhm(p.endAt).slice(6, 8)}时</span> },
    { k: 'status', t: '状态', w: 64, r: p => <Tag c={PERMIT_C[p.status]}>{p.status}</Tag> },
  ]
  const chCols = [
    { k: 'name', t: '品名' }, { k: 'plantName', t: '厂站', w: 64 },
    { k: 'hazard', t: '危险类别', w: 96 },
    { k: 'stock', t: '库存/上限', w: 150, r: c => { const r = c.stock / c.maxStock * 100; return <div className="ck-cell"><div className="ck-bar"><i style={{ width: Math.min(100, r) + '%', background: r > 90 ? '#ff4d4f' : r > 75 ? '#ffc53d' : '#2ee6a6' }} /></div><span className="num" style={{ whiteSpace: 'nowrap' }}>{fmt(c.stock, 1)}/{c.maxStock}{c.unit}</span></div> } },
    { k: 'keeper', t: '保管人', w: 70 },
    { k: 'checkedAt', t: '最近盘点', w: 92, r: c => <span className="num" style={{ color: now - new Date(c.checkedAt) > 30 * 864e5 ? '#ffc53d' : undefined }}>{dstr(c.checkedAt)}</span> },
  ]
  const ok = st.error ? null : d

  return <div className="grid" style={{ gridTemplateRows: '100px 1fr 1fr' }}>
    <div className="stats" style={{ gridTemplateColumns: 'repeat(8,1fr)' }}>
      <Stat k="隐患总数" v={ok ? hz.length : null} unit="项" d="近60天排查" />
      <Stat k="未闭环隐患" v={ok ? k.open.length : null} unit="项" color="#ff8a3d" d={ok ? `其中重大 ${k.major.length} 项` : ''} />
      <Stat k="逾期未整改" v={ok ? k.overdue.length : null} unit="项" color={k.overdue?.length ? '#ff4d4f' : undefined} d="超过整改期限" />
      <Stat k="隐患闭环率" v={fmt(k.closeRate, 1)} unit="%" color="#2ee6a6" />
      <Stat k="作业中作业票" v={ok ? k.active.length : null} unit="张" d={ok ? `近7天有限空间 ${k.conf7.length} 张` : ''} />
      <Stat k="危化品品种" v={ok ? ch.length : null} unit="项" d={ok ? `近上限 ${k.highStock.length} · 超期未盘点 ${k.stale.length}` : ''} color={k.highStock?.length ? '#ffc53d' : undefined} />
      <Stat k="有毒气体超限" v={ok ? k.gasOver.length : null} unit="点" color={k.gasOver?.length ? '#ff4d4f' : '#2ee6a6'} d={ok ? `近24h · 预警 ${k.gasWarn.length} · 共 ${gas.length} 点` : ''} />
      <Stat k="视频AI事件" v={ok ? video.length : null} unit="起" d="未戴安全帽/闯入/烟火" />
    </div>

    <div className="grid" style={{ gridTemplateColumns: '1fr 400px 470px', minHeight: 0 }}>
      <Panel title="隐患排查闭环" ext={<Seg value={hs} onChange={setHs} options={[['open', '未闭环'], ['overdue', '逾期'], ['closed', '已闭环'], ['all', '全部']]} />}>
        <Load st={st} data={d && hzRows} empty="当前筛选下无隐患"><DataTable columns={hzCols} rows={hzRows} onRow={h => { setMsg(null); setCur(h) }} /></Load>
      </Panel>
      <div className="grid" style={{ gridTemplateRows: '1fr 1fr', minHeight: 0 }}>
        <Panel title="隐患类别 × 等级" bodyStyle={{ overflow: 'hidden', padding: 6 }}><Load st={st} data={d && hz} empty="暂无隐患"><Chart option={catOpt} /></Load></Panel>
        <Panel title="各厂隐患闭环情况" bodyStyle={{ overflow: 'hidden', padding: 6 }}><Load st={st} data={d && hz} empty="暂无隐患"><Chart option={plantOpt} /></Load></Panel>
      </div>
      <Panel title="视频 AI 识别事件" ext={<span>alarms.source = video</span>}>
        <Load st={st} data={d && video} empty="暂无视频 AI 识别事件">
          <div className="ck-vgrid">{video.map(a => <div key={a.id} className="ck-vcard" title={a.content}>
            <div className="shot"><Icon n="eye" s={30} /><span>视频截图占位</span><em className="rec">● REC</em><em className="ts num">{mdhm(a.createdAt)}</em></div>
            <div className="t">{a.title}</div>
            <div className="m"><span>{a.plantName}</span><Tag c={LV[a.level]?.[0]}>{LV[a.level]?.[1]}</Tag>{statusTag(a.status)}</div>
          </div>)}</div>
        </Load>
      </Panel>
    </div>

    <div className="grid" style={{ gridTemplateColumns: '1fr 640px 380px', minHeight: 0 }}>
      <Panel title="有限空间 / 危险作业票" ext={<span>有限空间需 O₂ 19.5–23.5%、H₂S &lt; {GAS_OK.h2s}ppm、CH₄ &lt; {GAS_OK.ch4}%LEL</span>}>
        <Load st={st} data={d && pm} empty="暂无作业票"><DataTable columns={pmCols} rows={pm} /></Load>
      </Panel>
      <Panel title="危化品台账">
        <Load st={st} data={d && ch} empty="暂无危化品"><DataTable columns={chCols} rows={[...ch].sort((a, b) => b.stock / b.maxStock - a.stock / a.maxStock)} /></Load>
      </Panel>
      <Panel title="有毒气体监测（近24h 峰值/限值）" bodyStyle={{ padding: '4px 12px' }}>
        <Load st={st} data={d && gas} empty="暂无气体监测点">
          {gas.slice(0, 30).map(g => { const r = g.peak24 * 100, c = r >= 100 ? '#ff4d4f' : r >= 80 ? '#ffc53d' : '#2ee6a6'
            return <div key={g.id} className="ck-gas"><span className="nm" title={g.name}>{g.name}</span>
              <div className="ck-bar"><i style={{ width: Math.min(100, r) + '%', background: c }} /></div><b className="num" style={{ color: c }}>{fmt(r, 0)}%</b></div> })}
        </Load>
      </Panel>
    </div>

    {cur && <Drawer title={cur.title} onClose={() => setCur(null)} width={500}>
      <div className="ck-f"><span>隐患编号</span><b className="num">{cur.code}</b></div>
      <div className="ck-f"><span>厂站 / 位置</span><b>{cur.plantName} · {cur.location}</b></div>
      <div className="ck-f"><span>类别 / 等级</span><b>{cur.category} <Tag c={HZ_LEVEL_C[cur.level]}>{cur.level}</Tag></b></div>
      <div className="ck-f"><span>发现人 / 整改责任人</span><b>{cur.finder} / {cur.owner}</b></div>
      <div className="ck-f"><span>发现时间</span><b className="num">{mdhm(cur.foundAt)}</b></div>
      <div className="ck-f"><span>整改期限</span><b className="num" style={{ color: cur.overdue ? '#ff4d4f' : undefined }}>{dstr(cur.deadline)}{cur.overdue ? '（已逾期）' : ''}</b></div>
      <div className="ck-f"><span>整改措施</span><b>{cur.measure}</b></div>
      {cur.closedAt && <div className="ck-f"><span>闭环时间</span><b className="num">{mdhm(cur.closedAt)}</b></div>}
      <div className="ck-sub" style={{ marginTop: 14 }}>闭环流程</div>
      <div className="ck-flow">{HZ_FLOW.map((s, i) => <React.Fragment key={s}>{i > 0 && <i />}<span className={HZ_FLOW.indexOf(cur.status) >= i ? 'on' : ''}>{s}</span></React.Fragment>)}</div>
      <div className="flex" style={{ marginTop: 10 }}>
        {HZ_NEXT[cur.status] && <button className="btn" disabled={busy} onClick={() => advance(cur, HZ_NEXT[cur.status])}>流转至「{HZ_NEXT[cur.status]}」</button>}
        {cur.status === '待验收' && <button className="btn ghost" disabled={busy} onClick={() => advance(cur, '整改中')}>验收不通过，退回整改</button>}
        {msg && <span className="ck-note">{msg}</span>}
      </div>
      {cur.status !== '已闭环' && <AiCard title="隐患处置建议" confidence={0.76}
        conclusion={`${cur.level}隐患「${cur.title}」${cur.overdue ? '已逾期，需升级督办' : '应在期限内完成整改'}。`}
        basis={[`类别：${cur.category}，位置：${cur.location}`, `整改期限 ${dstr(cur.deadline)}，当前状态「${cur.status}」`]}
        advice={[cur.measure, cur.category === '有限空间' ? '整改期间该区域作业须先审批作业票、先通风再检测后作业' : '整改完成后拍照上传，由安全员现场验收']} />}
    </Drawer>}
  </div>
}
