// T22-2 设备资产：设备台账（详情含 PHM 研判、BOM 部件寿命、维保记录）、备品备件（出入库登记）、巡检计划（启停、执行记录、异常转工单）、设备 BOM 标准库
// 来源：驾驶舱 污水厂 › 设备运维 的台账与办理部分；驾驶舱侧保留态势、监测与预测性维护研判
import React, { useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { Chart } from '../../components/ui'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Tabs, Loading, Table, Pager, Drawer, Modal, Field,
  Input, Select, PlantSelect, Search, fmtN, fmtT, light, BizIcon } from './kit'

export default function Equip({ sub }) {
  if (sub === 'spares') return <Spares />
  if (sub === 'inspect') return <Inspect />
  if (sub === 'bom') return <Bom />
  return <Ledger />
}

const devStatus = { running: ['运行', 'green'], stopped: ['停机', 'gray'], fault: ['故障', 'red'], maintain: ['检修', 'orange'] }
const stTag = s => { const [n, c] = devStatus[s] || [s || '--', 'gray']; return <Tag c={c}>{n}</Tag> }
const stationName = { plant: '厂内', pump: '泵站', rural: '农污站' }
const healthColor = v => v == null ? undefined : v < 60 ? '#dc2626' : v < 75 ? '#d97706' : '#16a34a'
const yuan = v => '¥ ' + fmtN(v, 2)
const usePlantName = () => {
  const ps = usePlants()
  return useMemo(() => Object.fromEntries(ps.map(p => [p.id, p.shortName || p.name])), [ps])
}

// ---------------------------------------------------------------- 设备台账
function Ledger() {
  const [qs, setQs] = useQS()
  const plantId = qs('plantId'), category = qs('category'), status = qs('status'), stationType = qs('stationType'), kw = qs('kw'), id = qs('id')
  const critical = qs('critical') === '1', low = qs('low') === '1'
  const [page, setPage] = useState(1)
  const sts = useLoad(() => biz.get('/equip/ledger/stats', { plantId }), [plantId])
  const st = useLoad(() => biz.get('/equip/ledger', { plantId, category, status, stationType, keyword: kw, critical, low, page, size: 20 }),
    [plantId, category, status, stationType, kw, critical, low, page])
  const s = sts.data, d = st.data
  const pick = p => { setPage(1); setQs(p) }
  const toggle = (k, v) => pick({ [k]: qs(k) === v ? '' : v })
  return <>
    {s && <div className="biz-stats">
      <Stat k="设备总数" v={s.total} unit="台" onClick={() => pick({ status: '', critical: '', low: '' })} />
      <Stat k="故障" v={s.byStatus?.fault || 0} color={s.byStatus?.fault ? '#dc2626' : undefined} onClick={() => toggle('status', 'fault')} />
      <Stat k="检修中" v={s.byStatus?.maintain || 0} color={s.byStatus?.maintain ? '#d97706' : undefined} onClick={() => toggle('status', 'maintain')} />
      <Stat k="关键设备" v={s.critical} unit={s.criticalFault ? `台 · 故障 ${s.criticalFault}` : '台'} onClick={() => toggle('critical', '1')} />
      <Stat k="健康度低于 60" v={s.low} color={s.low ? '#dc2626' : '#16a34a'} onClick={() => toggle('low', '1')} />
      <Stat k="平均健康度" v={fmtN(s.avgHealth, 1)} color={healthColor(s.avgHealth)} />
      <Stat k="近 30 天维保" v={s.maint30} unit="次" />
    </div>}
    <Card flush title="设备台账" ext={<>
      <PlantSelect value={plantId} onChange={v => pick({ plantId: v })} />
      <Select value={stationType} onChange={v => pick({ stationType: v })} all="全部场所" options={Object.entries(stationName).map(([v, n]) => ({ v, n }))} />
      <Select value={category} onChange={v => pick({ category: v })} all="全部类别" options={(s?.byCategory || []).map(x => x.category).filter(Boolean)} />
      <Select value={status} onChange={v => pick({ status: v })} all="全部状态" options={Object.entries(devStatus).map(([v, [n]]) => ({ v, n }))} />
      <Search value={kw} onChange={v => pick({ kw: v })} placeholder="编码/名称/型号/厂家" />
      {(critical || low) && <Btn sm onClick={() => pick({ critical: '', low: '' })}>清除快捷筛选 ×</Btn>}
    </>}>
      {!d ? <Loading st={st} /> : <>
        <Table rows={d.list} selected={Number(id)} onRow={x => setQs({ id: x.id })} rowClass={x => x.status === 'fault' && 'biz-row-over'} columns={[
          { k: 'code', t: '编码' },
          { k: 'name', t: '名称', r: x => <>{x.critical && <Tag c="purple">关键</Tag>} {x.name}</> },
          { k: 'plantName', t: '厂站' }, { k: 'stationType', t: '场所', r: x => stationName[x.stationType] || x.stationType },
          { k: 'category', t: '类别' }, { k: 'model', t: '型号' }, { k: 'maker', t: '厂家' },
          { k: 'powerKw', t: '功率', num: true, r: x => `${fmtN(x.powerKw, 1)} kW` }, { k: 'installYear', t: '投运' },
          { k: 'status', t: '状态', r: x => stTag(x.status) },
          { k: 'health', t: '健康度', num: true, r: x => <b style={{ color: healthColor(x.health) }}>{fmtN(x.health, 1)}</b> },
          { k: 'runHours', t: '累计运行', num: true, r: x => `${fmtN(x.runHours, 0)} h` },
        ]} />
        <Pager page={page} size={20} total={d.total} onChange={setPage} />
      </>}
    </Card>
    {id && <DeviceDrawer id={id} onClose={() => setQs({ id: '' })} />}
  </>
}

const phmLv = { normal: ['良好', 'green'], attention: ['关注', 'blue'], warning: ['预警', 'orange'], danger: ['危险', 'red'] }
const maintColor = { 巡检: 'blue', 保养: 'green', 维修: 'orange', 大修: 'red' }

function DeviceDrawer({ id, onClose }) {
  const nav = useNavigate()
  const st = useLoad(() => biz.get(`/equip/devices/${id}`), [id])
  const bom = useLoad(() => biz.get(`/equip/devices/${id}/bom`), [id])
  const d = st.data, dv = d?.device, phm = d?.phm
  const [ln, lc] = phmLv[phm?.level] || ['--', 'gray']
  return <Drawer title={dv ? `${dv.name}（${dv.code}）` : '设备详情'} width={860} onClose={onClose}
    footer={dv && <Btn kind="pri" onClick={() => nav(`/biz/equip/spares?plantId=${dv.plantId}&deviceCat=${encodeURIComponent(dv.category || '')}`)}>查看本类备件 ›</Btn>}>
    {!d ? <Loading st={st} /> : <>
      <dl className="biz-desc">
        <div><dt>厂站</dt><dd>{dv.plantName}</dd></div>
        <div><dt>状态</dt><dd>{stTag(dv.status)} {dv.critical && <Tag c="purple">关键设备</Tag>}</dd></div>
        <div><dt>类别</dt><dd>{dv.category || '--'}</dd></div>
        <div><dt>场所</dt><dd>{stationName[dv.stationType] || dv.stationType || '--'}</dd></div>
        <div><dt>型号</dt><dd>{dv.model || '--'}</dd></div>
        <div><dt>厂家</dt><dd>{dv.maker || '--'}</dd></div>
        <div><dt>功率</dt><dd>{fmtN(dv.powerKw, 1)} kW</dd></div>
        <div><dt>投运年份</dt><dd>{dv.installYear || '--'}</dd></div>
        <div><dt>健康度</dt><dd><b style={{ color: healthColor(dv.health) }}>{fmtN(dv.health, 1)}</b></dd></div>
        <div><dt>累计运行</dt><dd>{fmtN(dv.runHours, 0)} h</dd></div>
      </dl>
      {phm && <>
        <h4 style={{ margin: '16px 0 8px' }}>PHM 健康研判 <Tag c={lc}>{ln}</Tag></h4>
        <div className={'biz-alert' + (phm.level === 'danger' ? ' biz-err' : '')}>{phm.conclusion || '--'}</div>
        {!!phm.advice?.length && <ul style={{ margin: '8px 0', paddingLeft: 20 }}>{phm.advice.map(a => <li key={a}>{a}</li>)}</ul>}
        {phm.method && <div className="biz-muted">研判方法：{phm.method}</div>}
      </>}
      <h4 style={{ margin: '16px 0 8px' }}>部件寿命（BOM）{bom.data?.dueCount > 0 && <Tag c="red">{bom.data.dueCount} 项临近更换</Tag>}</h4>
      {!bom.data ? <Loading st={bom} /> : <>
        <Table rowKey="i" rows={(bom.data.items || []).map((x, i) => ({ ...x, i }))} empty="该类设备暂无标准 BOM" columns={[
          { k: 'name', t: '部件', r: x => <>{x.due && <Tag c="red">待更换</Tag>} {x.item?.partName}</> },
          { k: 'spec', t: '规格', r: x => x.item?.spec },
          { k: 'qty', t: '用量', num: true, r: x => `${fmtN(x.item?.qty)} ${x.item?.unit || ''}` },
          { k: 'life', t: '更换周期', num: true, r: x => x.item?.lifeHours ? `${fmtN(x.item.lifeHours, 0)} h` : '按状态' },
          { k: 'used', t: '已运行', num: true, r: x => x.item?.lifeHours ? `${fmtN(x.usedHours, 0)} h` : '--' },
          { k: 'remain', t: '剩余寿命', num: true, r: x => x.item?.lifeHours ? <span className={x.due ? 'biz-over' : ''}>{fmtN(x.remainHours, 0)} h（{fmtN(x.remainPct, 1)}%）</span> : '--' },
          { k: 'spare', t: '对应备件', r: x => x.spare?.id
            ? <span className={x.spare.stock < x.spare.safeStock ? 'biz-over' : ''}>{x.spare.code} · 库存 {fmtN(x.spare.stock)} {x.spare.unit}{x.spare.location ? ` · ${x.spare.location}` : ''}</span>
            : <span className="biz-muted">未建备件档案</span> },
        ]} />
        {bom.data.method && <div className="biz-muted" style={{ marginTop: 6 }}>{bom.data.method}</div>}
      </>}
      <h4 style={{ margin: '16px 0 8px' }}>维保记录</h4>
      <Table rows={d.maint} empty="暂无维保记录" columns={[
        { k: 'doneAt', t: '完成时间', r: m => fmtT(m.doneAt) },
        { k: 'kind', t: '类型', r: m => <Tag c={maintColor[m.kind] || 'gray'}>{m.kind}</Tag> },
        { k: 'content', t: '内容' }, { k: 'operator', t: '执行人' },
        { k: 'cost', t: '费用', num: true, r: m => m.cost ? yuan(m.cost) : '--' },
      ]} />
    </>}
  </Drawer>
}

// ---------------------------------------------------------------- 备品备件
function Spares() {
  const { can } = useBiz()
  const pn = usePlantName()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId'), category = qs('category'), deviceCat = qs('deviceCat'), kw = qs('kw'), low = qs('low') === '1'
  const [page, setPage] = useState(1)
  const [txn, setTxn] = useState(null)
  const [flow, setFlow] = useState(null)
  const sts = useLoad(() => biz.get('/equip/spares/stats', { plantId }), [plantId])
  const st = useLoad(() => biz.get('/equip/spares', { plantId, category, deviceCat, keyword: kw, low, page, size: 20 }), [plantId, category, deviceCat, kw, low, page])
  const s = sts.data, d = st.data
  const pick = p => { setPage(1); setQs(p) }
  const reload = () => { st.reload(); sts.reload() }
  const isLow = p => p.stock < p.safeStock
  return <>
    {s && <div className="biz-stats">
      <Stat k="备件品类" v={s.kinds} />
      <Stat k="库存金额" v={fmtN(s.value, 0)} unit="元" />
      <Stat k="低于安全库存" v={s.low} color={s.low ? '#dc2626' : '#16a34a'} onClick={() => pick({ low: low ? '' : '1' })} />
      <Stat k="零库存" v={s.zero} color={s.zero ? '#dc2626' : undefined} />
      <Stat k="近 30 天入库" v={s.in30} unit="笔" />
      <Stat k="近 30 天领用" v={s.out30} unit="笔" />
    </div>}
    <Card flush title="备品备件台账" ext={<>
      <PlantSelect value={plantId} onChange={v => pick({ plantId: v })} />
      <Select value={category} onChange={v => pick({ category: v })} all="全部类别" options={(s?.byCategory || []).map(x => x.category).filter(Boolean)} />
      {deviceCat && <Btn sm onClick={() => pick({ deviceCat: '' })}>适用设备：{deviceCat} ×</Btn>}
      <Search value={kw} onChange={v => pick({ kw: v })} placeholder="编码/名称/规格" />
      <Btn kind={low ? 'pri' : undefined} onClick={() => pick({ low: low ? '' : '1' })}>只看预警</Btn>
    </>}>
      {!d ? <Loading st={st} /> : <>
        <Table rows={d.list} rowClass={p => isLow(p) && 'biz-row-over'} columns={[
          { k: 'code', t: '编码' },
          { k: 'name', t: '名称', r: p => <>{isLow(p) && <Tag c="red">{p.stock <= 0 ? '缺货' : '预警'}</Tag>} {p.name}</> },
          { k: 'spec', t: '规格' }, { k: 'category', t: '类别' }, { k: 'deviceCat', t: '适用设备' },
          { k: 'plant', t: '厂站', r: p => pn[p.plantId] || '--' },
          { k: 'stock', t: '库存', num: true, r: p => <span className={isLow(p) ? 'biz-over' : ''}>{fmtN(p.stock)} {p.unit}</span> },
          { k: 'safeStock', t: '安全库存', num: true, r: p => `${fmtN(p.safeStock)} ${p.unit}` },
          { k: 'price', t: '单价', num: true, r: p => yuan(p.price) }, { k: 'location', t: '库位' },
          { k: 'supplier', t: '供应商' }, { k: 'leadDays', t: '采购周期', num: true, r: p => p.leadDays ? `${p.leadDays} 天` : '--' },
          { k: 'op', t: '操作', r: p => <span style={{ display: 'flex', gap: 4 }}>
            <Btn sm kind="link" onClick={() => setFlow(p)}>流水</Btn>
            {can('equip.spare.txn') && <><Btn sm kind="link" onClick={() => setTxn({ p, kind: 'in' })}>入库</Btn>
              <Btn sm kind="link" disabled={p.stock <= 0} onClick={() => setTxn({ p, kind: 'out' })}>领用</Btn></>}</span> },
        ]} />
        <Pager page={page} size={20} total={d.total} onChange={setPage} />
      </>}
    </Card>
    {s?.lowList?.length > 0 && !low && <Card title="补货提醒" ext={<span className="biz-muted">低于安全库存的备件，请按采购周期提前申请（物资采购 › 采购申请）</span>}>
      <Table rows={s.lowList.slice(0, 10)} columns={[
        { k: 'code', t: '编码' }, { k: 'name', t: '名称' }, { k: 'plant', t: '厂站', r: p => pn[p.plantId] || '--' },
        { k: 'stock', t: '库存', num: true, r: p => <span className="biz-over">{fmtN(p.stock)} {p.unit}</span> },
        { k: 'safeStock', t: '安全库存', num: true, r: p => `${fmtN(p.safeStock)} ${p.unit}` },
        { k: 'leadDays', t: '采购周期', num: true, r: p => p.leadDays ? `${p.leadDays} 天` : '--' },
      ]} />
    </Card>}
    {txn && <SpareTxnDlg {...txn} onClose={() => setTxn(null)} onDone={() => { setTxn(null); reload() }} />}
    {flow && <SpareFlow p={flow} onClose={() => setFlow(null)} />}
  </>
}

function SpareTxnDlg({ p, kind, onClose, onDone }) {
  const [f, setF] = useState({ qty: '', deviceId: '', remark: '' })
  const [run, busy] = useAct()
  const devs = useLoad(() => kind === 'out' ? biz.get('/equip/ledger', { plantId: p.plantId, size: 200 }) : Promise.resolve(null), [p.id, kind])
  const all = devs.data?.list || []
  const same = all.filter(x => x.category === p.deviceCat)
  const opts = (same.length ? same : all).map(x => ({ v: String(x.id), n: `${x.code} ${x.name}` }))
  const qty = Number(f.qty)
  const submit = () => {
    if (!(qty > 0)) return window.alert('数量须大于 0')
    if (kind === 'out' && qty > p.stock) return window.alert(`领用数量不能超过当前库存 ${p.stock} ${p.unit}`)
    run(() => biz.post(`/equip/spares/${p.id}/txn`, { kind, qty, deviceId: Number(f.deviceId || 0), remark: f.remark.trim() }), kind === 'in' ? '入库已登记' : '领用已登记')
      .then(r => r && onDone())
  }
  return <Modal title={`${kind === 'in' ? '备件入库' : '备件领用'}：${p.name}`} width={480} onClose={onClose}
    footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>确定</Btn></>}>
    <div className="biz-alert">当前库存 {fmtN(p.stock)} {p.unit}，安全库存 {fmtN(p.safeStock)} {p.unit}</div>
    <div className="biz-form biz-one">
      <Field label={`数量（${p.unit}）`} req><Input type="number" min="0" value={f.qty} onChange={v => setF(x => ({ ...x, qty: v }))} /></Field>
      {kind === 'out' && <Field label="领用设备" hint={same.length ? `仅列出「${p.deviceCat}」类设备` : '本厂站设备'}>
        <Select value={f.deviceId} onChange={v => setF(x => ({ ...x, deviceId: v }))} all="不关联设备" options={opts} /></Field>}
      <Field label={kind === 'in' ? '来源说明' : '领用说明'}><Input value={f.remark} maxLength={200} onChange={v => setF(x => ({ ...x, remark: v }))} /></Field>
      {qty > 0 && <div className="biz-muted">变动后库存：{fmtN(kind === 'in' ? p.stock + qty : p.stock - qty)} {p.unit}</div>}
    </div>
  </Modal>
}

function SpareFlow({ p, onClose }) {
  const st = useLoad(() => biz.get(`/equip/spares/${p.id}/txns`), [p.id])
  return <Drawer title={`出入库流水：${p.name}（${p.code}）`} width={720} onClose={onClose}>
    {!st.data ? <Loading st={st} /> : <>
      <div className="biz-muted" style={{ marginBottom: 8 }}>最近 100 条</div>
      <Table rows={st.data.list} empty="暂无出入库记录" columns={[
        { k: 'ts', t: '时间', r: x => fmtT(x.ts) },
        { k: 'kind', t: '类型', r: x => x.kind === 'in' ? <Tag c="green">入库</Tag> : <Tag c="orange">领用</Tag> },
        { k: 'qty', t: '数量', num: true, r: x => `${fmtN(x.qty)} ${p.unit}` },
        { k: 'deviceId', t: '领用设备', r: x => x.deviceId ? `#${x.deviceId}` : '--' },
        { k: 'operator', t: '经办人' }, { k: 'remark', t: '说明' },
      ]} />
    </>}
  </Drawer>
}

// ---------------------------------------------------------------- 巡检计划
const recColor = { done: ['已完成', 'green'], abnormal: ['有异常', 'red'], missed: ['漏检', 'orange'], doing: ['进行中', 'blue'] }
const recTag = s => { const [n, c] = recColor[s] || [s, 'gray']; return <Tag c={c}>{n}</Tag> }

function Inspect() {
  const [qs, setQs] = useQS()
  const tab = qs('tab') || 'plans', plantId = qs('plantId')
  const sts = useLoad(() => biz.get('/equip/inspect/stats', { plantId, days: 14 }), [plantId])
  const s = sts.data
  const chart = s?.byDay?.length ? light({
    tooltip: { trigger: 'axis' }, legend: { data: ['完成', '异常', '漏检', '进行中'] },
    xAxis: { type: 'category', data: s.byDay.map(x => String(x.date).slice(5)) }, yAxis: { type: 'value', minInterval: 1 },
    series: [['完成', 'done', '#52c41a'], ['异常', 'abnormal', '#f5222d'], ['漏检', 'missed', '#faad14'], ['进行中', 'doing', '#1677ff']]
      .map(([name, k, color]) => ({ name, type: 'bar', stack: 'a', barMaxWidth: 22, itemStyle: { color }, data: s.byDay.map(x => x[k] || 0) })),
  }) : null
  return <>
    {s && <div className="biz-stats">
      <Stat k="巡检计划" v={s.plans} unit={`个 · 启用 ${s.enabled ?? '--'}`} onClick={() => setQs({ tab: 'plans' })} />
      <Stat k={`近 ${s.days} 天应检`} v={s.total} unit="次" />
      <Stat k="完成率" v={fmtN(s.rate, 1)} unit="%" color={s.rate < 90 ? '#d97706' : '#16a34a'} />
      <Stat k="漏检" v={s.missed} color={s.missed ? '#d97706' : undefined} onClick={() => setQs({ tab: 'records', status: 'missed' })} />
      <Stat k="发现异常" v={s.abnormal} unit={`次 · 问题 ${s.issues ?? 0} 项`} color={s.abnormal ? '#dc2626' : undefined} onClick={() => setQs({ tab: 'records', status: 'abnormal' })} />
      <Stat k="异常未转工单" v={s.unhandled} color={s.unhandled ? '#dc2626' : '#16a34a'} onClick={() => setQs({ tab: 'records', status: 'abnormal' })} />
    </div>}
    {chart && <Card title={`近 ${s.days} 天巡检执行`}><div className="biz-chart" style={{ height: 220 }}><Chart option={chart} /></div></Card>}
    <Tabs value={tab} onChange={k => setQs({ tab: k, status: '', planId: '' })} items={[{ k: 'plans', n: '巡检计划' }, { k: 'records', n: '执行记录', c: s?.unhandled }]} />
    {tab === 'records' ? <Records onChanged={sts.reload} /> : <Plans onChanged={sts.reload} />}
  </>
}

function Plans({ onChanged }) {
  const { can } = useBiz()
  const pn = usePlantName()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId')
  const st = useLoad(() => biz.get('/equip/inspect/plans', { plantId }), [plantId])
  const [run, busy] = useAct()
  const toggle = p => {
    const to = p.status === 'enabled' ? 'paused' : 'enabled'
    if (to === 'paused' && !window.confirm(`暂停「${p.name}」后将不再按周期生成巡检任务，确定？`)) return
    run(() => biz.post(`/equip/inspect/plans/${p.id}/status`, { status: to }), to === 'paused' ? '计划已暂停' : '计划已启用').then(r => r && (st.reload(), onChanged()))
  }
  const rows = (st.data || []).map(x => ({ ...x.plan, count14: x.count14, missed14: x.missed14, abnormal14: x.abnormal14, rate14: x.rate14 }))
  return <Card flush title="巡检计划" ext={<PlantSelect value={plantId} onChange={v => setQs({ plantId: v })} />}>
    {!st.data ? <Loading st={st} /> : <Table rows={rows} rowClass={p => p.status !== 'enabled' && 'biz-muted'} columns={[
      { k: 'code', t: '编号' }, { k: 'name', t: '计划名称' }, { k: 'kind', t: '类型' },
      { k: 'plant', t: '厂站', r: p => pn[p.plantId] || '--' },
      { k: 'route', t: '巡检路线', r: p => <span title={p.items}>{p.route}</span> },
      { k: 'cycle', t: '周期' }, { k: 'points', t: '点位', num: true }, { k: 'team', t: '班组' }, { k: 'owner', t: '负责人' },
      { k: 'count14', t: '近 14 天', num: true, r: p => <a onClick={() => setQs({ tab: 'records', planId: p.id, status: '' })}>{p.count14} 次</a> },
      { k: 'rate14', t: '完成率', num: true, r: p => <span className={p.rate14 < 90 ? 'biz-over' : ''}>{fmtN(p.rate14, 1)}%</span> },
      { k: 'abn', t: '漏检/异常', num: true, r: p => `${p.missed14 || 0} / ${p.abnormal14 || 0}` },
      { k: 'nextAt', t: '下次', r: p => p.status === 'enabled' ? fmtT(p.nextAt) : '--' },
      { k: 'status', t: '状态', r: p => p.status === 'enabled' ? <Tag c="green">启用</Tag> : <Tag c="gray">已暂停</Tag> },
      { k: 'op', t: '操作', r: p => can('equip.inspect.edit') && <Btn sm kind={p.status === 'enabled' ? 'link' : 'link'} disabled={busy} onClick={() => toggle(p)}>{p.status === 'enabled' ? '暂停' : '启用'}</Btn> },
    ]} />}
  </Card>
}

function Records({ onChanged }) {
  const { can } = useBiz()
  const nav = useNavigate()
  const pn = usePlantName()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId'), status = qs('status'), planId = qs('planId')
  const [page, setPage] = useState(1)
  const st = useLoad(() => biz.get('/equip/inspect/records', { plantId, planId, status, page, size: 20 }), [plantId, planId, status, page])
  const [run, busy] = useAct()
  const d = st.data
  const pick = p => { setPage(1); setQs(p) }
  const toWO = r => window.confirm(`将「${r.planName}」${fmtT(r.startAt)} 的巡检异常转为维修工单？`) &&
    run(() => biz.post(`/equip/inspect/records/${r.id}/workorder`)).then(w => {
      if (!w) return
      st.reload(); onChanged()
      if (w.id && window.confirm(`已生成工单 ${w.code || ''}，是否前往工单中心查看？`)) nav(`/biz/order/workorders?id=${w.id}`)
    })
  return <Card flush title="巡检执行记录" ext={<>
    <PlantSelect value={plantId} onChange={v => pick({ plantId: v })} />
    <Select value={status} onChange={v => pick({ status: v })} all="全部结果" options={Object.entries(recColor).map(([v, [n]]) => ({ v, n }))} />
    {planId && <Btn sm onClick={() => pick({ planId: '' })}>清除计划筛选 ×</Btn>}
  </>}>
    {!d ? <Loading st={st} /> : <>
      <Table rows={d.list} rowClass={r => r.status === 'abnormal' && !r.workOrderId && 'biz-row-over'} columns={[
        { k: 'startAt', t: '开始时间', r: r => fmtT(r.startAt) }, { k: 'planName', t: '巡检计划' },
        { k: 'plant', t: '厂站', r: r => pn[r.plantId] || '--' }, { k: 'executor', t: '执行人' },
        { k: 'checked', t: '已检/点位', num: true, r: r => `${r.checked} / ${r.points}` },
        { k: 'abnormal', t: '异常项', num: true, r: r => r.abnormal ? <span className="biz-over">{r.abnormal}</span> : 0 },
        { k: 'status', t: '结果', r: r => recTag(r.status) },
        { k: 'findings', t: '发现问题', r: r => r.findings || '--' },
        { k: 'wo', t: '工单', r: r => r.workOrderId
          ? <a onClick={() => nav(`/biz/order/workorders?id=${r.workOrderId}`)}>已转工单<BizIcon n="chevRight" s={12} style={{ verticalAlign: '-2px' }} /></a>
          : r.status === 'abnormal' && can('equip.inspect.towo') ? <Btn sm kind="link" disabled={busy} onClick={() => toWO(r)}>转工单</Btn> : '--' },
      ]} />
      <Pager page={page} size={20} total={d.total} onChange={setPage} />
    </>}
  </Card>
}

// ---------------------------------------------------------------- 设备 BOM 标准库
function Bom() {
  const [qs, setQs] = useQS()
  const cat = qs('cat')
  const st = useLoad(() => biz.get('/equip/bom', { deviceCat: cat }), [cat])
  const d = st.data
  const cats = d?.categories || []
  const items = d?.items || []
  const total = items.reduce((s, x) => s + (x.qty || 0) * (x.price || 0), 0)
  return <div className="biz-grid2" style={{ gridTemplateColumns: 'minmax(320px, 2fr) 3fr' }}>
    <Card flush title="设备类别" ext={<span className="biz-muted">集团级标准库</span>}>
      {!d ? <Loading st={st} /> : <Table rowKey="deviceCat" rows={cats} selected={cat} onRow={c => setQs({ cat: c.deviceCat })} columns={[
        { k: 'deviceCat', t: '设备类别' }, { k: 'items', t: '部件数', num: true },
        { k: 'value', t: '一套金额', num: true, r: c => yuan(c.value) }, { k: 'devices', t: '在用台数', num: true },
      ]} />}
    </Card>
    <Card flush title={cat ? `${cat} · 标准 BOM` : '标准 BOM'} ext={cat && <span className="biz-muted">合计 {yuan(total)}</span>}>
      {!cat ? <div className="biz-empty">在左侧选择设备类别查看部件清单</div> : !d ? <Loading st={st} /> : <>
        <Table rows={items} empty="该类别暂无部件" columns={[
          { k: 'partName', t: '部件' }, { k: 'spec', t: '规格' }, { k: 'partCat', t: '部件类别' },
          { k: 'qty', t: '用量', num: true, r: x => `${fmtN(x.qty)} ${x.unit || ''}` },
          { k: 'lifeHours', t: '更换周期', num: true, r: x => x.lifeHours ? `${fmtN(x.lifeHours, 0)} h` : '按状态更换' },
          { k: 'price', t: '单价', num: true, r: x => yuan(x.price) },
          { k: 'amt', t: '小计', num: true, r: x => yuan((x.qty || 0) * (x.price || 0)) },
        ]} />
        {d.method && <div className="biz-muted" style={{ padding: '8px 12px' }}>{d.method}</div>}
      </>}
    </Card>
  </div>
}
