// T41-07 供水重型后台：大口径水表周期强检与在用监控 + 二供水箱半年清洗消毒与 GB 5749 复检闭环
import React, { useMemo, useState } from 'react'
import { http } from '../../api'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Tabs, Loading, Table, Pager, Modal, Field,
  Input, Select, Check, PlantSelect, Search, BizChart, toast, fmtN, fmtT, today,
} from './kit'

const PAGE_SIZE = 20

const METER_TYPES = ['电磁', '超声', '远传机械']
const METER_STATUS = {
  active: ['green', '正常在用'],
  due_verify: ['red', '到期/超期强检'],
  calibrating: ['orange', '送检校准中'],
  replaced: ['gray', '已更换停用'],
}

const CLEAN_STATUS = {
  scheduled: ['orange', '计划待清洗'],
  cleaning: ['blue', '清洗消毒中'],
  pending_lab: ['purple', '待GB5749复检'],
  closed: ['green', '已复检结案'],
}

function numOrNull(v) {
  if (v === '' || v == null) return null
  const n = Number(v)
  return Number.isFinite(n) ? n : null
}

function fmtDate(v) {
  if (!v || /^0001-/.test(String(v))) return '--'
  const s = fmtT(v)
  return s === '--' ? '--' : s.slice(0, 10)
}

const SEC_STATUS = {
  running: ['green', '运行中'],
  standby: ['blue', '备用'],
  fault: ['red', '故障'],
  offline: ['gray', '离线'],
}

export default function SupplyMeterSecOps({ embedded = false } = {}) {
  const [qs, setQs] = useQS()
  const { can } = useBiz() || { can: () => true }
  const canHandle = can('order.leak.handle') || can('order.dispatch.edit')
  const tabKey = embedded ? 'subTab' : 'tab'
  const tab = qs(tabKey) === 'tank' ? 'tank' : 'meter'
  const focusId = Number(qs('id')) || null
  const secSt = useLoad(() => http.get('/supply/secondary/overview').catch(() => null), [])

  return <>
    {!embedded && (
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">供水大口径表务强检与二供水箱清洗</h2>
          <div className="biz-page-s">大口径结算水表周期强制检定与示值偏差监控 · 二次供水蓄水设施半年清洗消毒与 GB 5749 复检结案门禁 · 联动既有二供泵房/水箱台账</div>
        </div>
      </div>
    )}

    <Tabs
      value={tab}
      onChange={k => setQs({ [tabKey]: k, id: '' })}
      items={[
        { k: 'meter', n: '大口径水表强检管理', icon: 'gauge' },
        { k: 'tank', n: '二供水箱半年清洗与 GB 5749 复检', icon: 'shield' },
      ]}
    />

    {focusId && (
      <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}>
        <span>已通过深链定位到记录 <b>#{focusId}</b>，对应表格行已高亮显示。</span>
        <Btn sm onClick={() => setQs({ id: '' })}>清除定位</Btn>
      </div>
    )}

    {tab === 'meter'
      ? <BigMeterTab canHandle={canHandle} focusId={focusId} />
      : <TankCleanTab canHandle={canHandle} focusId={focusId} />}

    <LegacySecondaryPanel st={secSt} />
  </>
}

function LegacySecondaryPanel({ st }) {
  const [expand, setExpand] = useState(false)
  const d = st.data
  const kpi = d?.kpi || {}
  const list = d?.list || []
  const shown = expand ? list : list.slice(0, 8)
  return (
    <Card
      flush
      style={{ marginTop: 14 }}
      title="存量二次供水泵房与水箱台账联动（只读）"
      sub="数据来源：GET /api/supply/secondary/overview（消除表务核检与存量泵房台账两张皮）"
      icon="home"
      ext={<>
        {list.length > 8 && <Btn sm onClick={() => setExpand(v => !v)}>{expand ? '收起列表' : `展开全部 (${list.length})`}</Btn>}
        <Btn sm icon="refresh" onClick={st.reload}>刷新联动</Btn>
      </>}
    >
      <div style={{ padding: '12px 16px 0' }}>
        <div className="biz-stats">
          <Stat k="二供泵房总数" v={d ? (kpi.total ?? '--') : '--'} unit="座" icon="home" tone="blue" />
          <Stat k="覆盖居民户数" v={d && kpi.households != null ? fmtN(kpi.households, 0) : '--'} unit="户" icon="users" tone="aqua" />
          <Stat k="在线运行 / 故障" v={d ? `${kpi.running ?? '--'} / ${kpi.fault ?? '--'}` : '--'} unit="座" icon="activity" tone={(kpi.fault ?? 0) > 0 ? 'red' : 'green'} />
          <Stat k="清洗超期" v={d ? (kpi.overdue ?? '--') : '--'} unit="座" icon="alert" tone={(kpi.overdue ?? 0) > 0 ? 'orange' : 'green'} />
          <Stat k="余氯偏低 / 门禁告警" v={d ? `${kpi.lowCl ?? '--'} / ${kpi.door ?? '--'}` : '--'} unit="座" icon="shield" tone={((kpi.lowCl ?? 0) > 0 || (kpi.door ?? 0) > 0) ? 'red' : 'gray'} />
        </div>
      </div>
      <Table
        rows={shown}
        loading={st.loading}
        empty={d === null ? '暂未获取到存量二供泵房概览（已优雅降级，不影响主业务）' : '暂无存量二供泵房记录'}
        columns={[
          { k: 'code', t: '泵房编号', w: 120, r: r => <b>{r.code || '--'}</b> },
          { k: 'name', t: '泵房名称', w: 170 },
          { k: 'mode', t: '供水模式', w: 105, r: r => r.mode || '--' },
          { k: 'households', t: '服务户数', w: 92, num: true, r: r => r.households == null ? '--' : fmtN(r.households, 0) },
          { k: 'tank', t: '水箱液位(%)', w: 104, num: true, r: r => r.tank == null ? '--' : fmtN(r.tank, 1) },
          { k: 'cl', t: '余氯(mg/L)', w: 98, num: true, r: r => r.cl == null ? '--' : fmtN(r.cl, 2) },
          { k: 'turb', t: '浊度(NTU)', w: 98, num: true, r: r => r.turb == null ? '--' : fmtN(r.turb, 2) },
          { k: 'lastClean', t: '上次清洗', w: 112, r: r => r.lastClean || '--' },
          { k: 'cleanDays', t: '距今(天)', w: 90, num: true, r: r => r.cleanDays == null ? '--' : r.cleanDays },
          { k: 'status', t: '状态', w: 88, r: r => r.status ? <Tag c={SEC_STATUS[r.status]?.[0] || 'gray'} dot>{SEC_STATUS[r.status]?.[1] || r.status}</Tag> : <span className="biz-muted">--</span> },
        ]}
      />
    </Card>
  )
}

// ---------------------------------------------------------------- Tab 1：大口径水表强检管理
function BigMeterTab({ canHandle, focusId }) {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [meterType, setMeterType] = useState('')
  const [status, setStatus] = useState('')
  const [dueOnly, setDueOnly] = useState(false)
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [editing, setEditing] = useState(null)
  const [verifying, setVerifying] = useState(null)
  const [replacing, setReplacing] = useState(null)
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t41-supply/big-meters', { plantId, meterType, status, dueOnly, kw, page, size: PAGE_SIZE }),
    [plantId, meterType, status, dueOnly, kw, page],
  )
  const rows = st.data?.list || []
  const total = st.data?.total ?? 0
  const sum = st.data?.summary || {}

  const chartOpt = useMemo(() => {
    const measured = rows.filter(r => r.deviationPct != null)
    if (!measured.length) return null
    const items = measured.slice(0, 12)
    return {
      tooltip: { trigger: 'axis' },
      legend: { data: ['强检示值偏差(%)'] },
      grid: { left: 50, right: 24, top: 36, bottom: 38, containLabel: true },
      xAxis: { type: 'category', data: items.map(x => x.meterCode), axisLabel: { rotate: items.length > 6 ? 18 : 0 } },
      yAxis: { type: 'value', name: '%', axisLabel: { formatter: '{value}%' } },
      series: [{
        name: '强检示值偏差(%)',
        type: 'bar',
        barMaxWidth: 22,
        data: items.map(x => ({
          value: x.deviationPct,
          itemStyle: { color: Math.abs(x.deviationPct) > 2.0 ? '#ef4444' : '#1677ff' },
        })),
        markLine: {
          symbol: 'none',
          data: [
            { yAxis: 2.0, name: '+2.0% 允差上限', lineStyle: { color: '#f59e0b', type: 'dashed' }, label: { formatter: '+2.0% 允差' } },
            { yAxis: -2.0, name: '-2.0% 允差下限', lineStyle: { color: '#f59e0b', type: 'dashed' }, label: { formatter: '-2.0% 允差' } },
          ],
        },
      }],
    }
  }, [rows])

  const openCreate = () => {
    setEditing({
      id: null,
      plantId: plantId || (plants[0] ? String(plants[0].id) : ''),
      meterCode: '',
      userName: '',
      dnMm: '200',
      meterType: '电磁',
      lastVerifyAt: today(),
      verifyCycleYears: '2',
      deviationPct: '',
      remark: '',
    })
  }

  const openEdit = r => {
    setEditing({
      id: r.id,
      plantId: String(r.plantId),
      meterCode: r.meterCode,
      userName: r.userName,
      dnMm: String(r.dnMm),
      meterType: r.meterType,
      lastVerifyAt: fmtDate(r.lastVerifyAt) === '--' ? '' : fmtDate(r.lastVerifyAt),
      verifyCycleYears: String(r.verifyCycleYears),
      deviationPct: r.deviationPct == null ? '' : String(r.deviationPct),
      remark: r.remark || '',
    })
  }

  const cols = [
    { k: 'meterCode', t: '水表编号', w: 130, r: r => <b>{r.meterCode}</b> },
    { k: 'userName', t: '用水户 / 厂站', r: r => <div><b>{r.userName}</b><div className="biz-muted" style={{ fontSize: 12 }}>{r.plantName || `厂站#${r.plantId}`}</div></div> },
    { k: 'dnMm', t: '口径 / 类型', r: r => <span>DN{r.dnMm} · <Tag c="blue">{r.meterType}</Tag></span> },
    { k: 'lastVerifyAt', t: '上次强检', w: 110, r: r => fmtDate(r.lastVerifyAt) },
    { k: 'nextVerifyAt', t: '下次强检到期', w: 170, r: r => {
      const dt = fmtDate(r.nextVerifyAt)
      if (r.status === 'replaced') return <span className="biz-muted">{dt}</span>
      const d = r.daysToVerify
      return <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
        <span>{dt}</span>
        {d != null && d < 0 && <Tag c="red">超期 {Math.abs(d)} 天</Tag>}
        {d != null && d >= 0 && d <= 30 && <Tag c="orange">剩 {d} 天</Tag>}
      </div>
    } },
    { k: 'verifyCycleYears', t: '周期', w: 68, num: true, r: r => `${r.verifyCycleYears} 年` },
    { k: 'deviationPct', t: '示值偏差', w: 100, num: true, r: r => {
      if (r.deviationPct == null) return <span className="biz-muted">--</span>
      const over = Math.abs(r.deviationPct) > 2.0
      return <b style={{ color: over ? '#dc2626' : '#047857' }}>{r.deviationPct > 0 ? `+${fmtN(r.deviationPct, 2)}` : fmtN(r.deviationPct, 2)}%</b>
    } },
    { k: 'status', t: '状态', w: 126, r: r => <Tag c={METER_STATUS[r.status]?.[0] || 'gray'} dot>{METER_STATUS[r.status]?.[1] || r.status}</Tag> },
    { k: 'op', t: '操作', fixed: 'right', r: r => canHandle ? <div style={{ display: 'flex', gap: 6 }}>
      {r.status !== 'replaced' && <>
        <Btn sm kind="pri" onClick={() => setVerifying(r)}>登记强检</Btn>
        <Btn sm kind="soft" onClick={() => setReplacing(r)}>更换水表</Btn>
      </>}
      <Btn sm onClick={() => openEdit(r)}>编辑</Btn>
    </div> : <span className="biz-muted">只读</span> },
  ]

  return <>
    <div className="biz-stats">
      <Stat k="在册大口径水表" icon="gauge" tone="blue" v={sum.total ?? 0} unit="只" sub={`正常在用 ${sum.activeCount ?? 0} 只`} />
      <Stat k="30日临期/超期预警" icon="clock" tone={(sum.dueSoonCount ?? 0) > 0 ? 'orange' : 'green'}
        v={sum.dueSoonCount ?? 0} unit="只" onClick={() => { setDueOnly(true); setPage(1) }} sub="点击过滤待强检表计" />
      <Stat k="已超期未检" icon="alert" tone={(sum.overdueCount ?? 0) > 0 ? 'red' : 'green'}
        v={sum.overdueCount ?? 0} unit="只" color={(sum.overdueCount ?? 0) > 0 ? '#dc2626' : undefined}
        onClick={() => { setStatus('due_verify'); setPage(1) }} />
      <Stat k="已更换归档" icon="refresh" tone="gray" v={sum.replacedCount ?? 0} unit="只" onClick={() => { setStatus('replaced'); setPage(1) }} />
    </div>

    {chartOpt && <Card title="大口径水表强检示值偏差监控（±2.0% 允差参考）" icon="chart">
      <BizChart option={chartOpt} height={220} />
    </Card>}

    <Card title="大口径水表强检台账" icon="db" ext={<>
      <Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>
      {canHandle && <Btn sm kind="pri" icon="plus" onClick={openCreate}>新增大口径水表</Btn>}
    </>}>
      <div className="biz-bar biz-filter">
        <PlantSelect value={plantId} onChange={v => { setPlantId(v); setPage(1) }} />
        <Select value={meterType} onChange={v => { setMeterType(v); setPage(1) }} all="全部表型" options={METER_TYPES} />
        <Select value={status} onChange={v => { setStatus(v); setPage(1) }} all="全部状态"
          options={Object.entries(METER_STATUS).map(([k, [, n]]) => ({ v: k, n }))} />
        <Check checked={dueOnly} onChange={v => { setDueOnly(v); setPage(1) }}>仅看临期/超期</Check>
        <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="表号 / 用水户" />
        {(plantId || meterType || status || dueOnly || kw) && <Btn sm onClick={() => { setPlantId(''); setMeterType(''); setStatus(''); setDueOnly(false); setKw(''); setPage(1) }}>清除</Btn>}
      </div>
      {st.loading && !rows.length ? <Loading st={st} /> : <>
        <Table columns={cols} rows={rows} selected={focusId} empty="暂无大口径水表台账" emptyAct={canHandle ? <Btn sm kind="pri" onClick={openCreate}>新增大口径水表</Btn> : undefined} />
        <Pager page={page} size={PAGE_SIZE} total={total} onChange={setPage} />
      </>}
    </Card>

    {editing && <MeterEditModal
      init={editing}
      plants={plants}
      busy={busy}
      onClose={() => setEditing(null)}
      onSave={payload => {
        const req = editing.id
          ? biz.put(`/t41-supply/big-meters/${editing.id}`, payload)
          : biz.post('/t41-supply/big-meters', payload)
        run(() => req, editing.id ? '水表信息已更新' : '大口径水表已入账')
          .then(res => { if (res) { setEditing(null); st.reload() } })
      }}
    />}

    {verifying && <MeterVerifyModal
      item={verifying}
      busy={busy}
      onClose={() => setVerifying(null)}
      onSave={payload => run(() => biz.post(`/t41-supply/big-meters/${verifying.id}/verify`, payload), '强检结果已登记')
        .then(res => { if (res) { setVerifying(null); st.reload() } })}
    />}

    {replacing && <MeterReplaceModal
      item={replacing}
      busy={busy}
      onClose={() => setReplacing(null)}
      onSave={payload => run(() => biz.post(`/t41-supply/big-meters/${replacing.id}/replace`, payload), '水表更换记录已保存')
        .then(res => { if (res) { setReplacing(null); st.reload() } })}
    />}
  </>
}

function MeterEditModal({ init, plants, busy, onClose, onSave }) {
  const [f, setF] = useState(init)
  const set = (k, v) => setF(x => ({ ...x, [k]: v }))
  const submit = () => {
    if (!f.meterCode.trim() || !f.userName.trim() || Number(f.dnMm) <= 0) {
      toast.err('请填写水表编号、用水户名称与有效口径 DN')
      return
    }
    const dev = numOrNull(f.deviationPct)
    onSave({
      plantId: Number(f.plantId),
      meterCode: f.meterCode.trim(),
      userName: f.userName.trim(),
      dnMm: Number(f.dnMm),
      meterType: f.meterType,
      lastVerifyAt: f.lastVerifyAt,
      verifyCycleYears: Number(f.verifyCycleYears),
      ...(dev != null ? { deviationPct: dev } : {}),
      remark: f.remark.trim(),
    })
  }
  return <Modal title={f.id ? `编辑大口径水表：${f.meterCode}` : '新增大口径水表'} onClose={onClose} width={580} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={submit}>保存</Btn>
  </>}>
    <div className="biz-form">
      <Field label="所属厂站" req><PlantSelect value={f.plantId} onChange={v => set('plantId', v)} all={false} plants={plants} /></Field>
      <Field label="水表编号" req><Input value={f.meterCode} disabled={!!f.id} onChange={v => set('meterCode', v)} placeholder="如 T41-BM-001" /></Field>
      <Field label="用水户名称" req full><Input value={f.userName} onChange={v => set('userName', v)} placeholder="如 苏州市中心医院" /></Field>
      <Field label="口径 DN (mm)" req><Input type="number" value={f.dnMm} onChange={v => set('dnMm', v)} /></Field>
      <Field label="水表类型" req><Select value={f.meterType} onChange={v => set('meterType', v)} options={METER_TYPES} /></Field>
      <Field label="上次强检日期"><Input type="date" value={f.lastVerifyAt} onChange={v => set('lastVerifyAt', v)} /></Field>
      <Field label="强检周期 (年)" req><Input type="number" min="1" max="10" value={f.verifyCycleYears} onChange={v => set('verifyCycleYears', v)} /></Field>
      <Field label="当前示值偏差 (%)" hint="未检定可留空"><Input type="number" step="0.01" value={f.deviationPct} onChange={v => set('deviationPct', v)} /></Field>
      <Field label="备注"><Input value={f.remark} onChange={v => set('remark', v)} /></Field>
    </div>
  </Modal>
}

function MeterVerifyModal({ item, busy, onClose, onSave }) {
  const [dev, setDev] = useState(item.deviationPct != null ? String(item.deviationPct) : '')
  const [verifyAt, setVerifyAt] = useState(today())
  const [cycle, setCycle] = useState(String(item.verifyCycleYears || 2))
  const [verifiedBy, setVerifiedBy] = useState(item.verifiedBy || '')
  const [remark, setRemark] = useState('')

  const devNum = numOrNull(dev)
  const submit = () => {
    if (devNum == null) {
      toast.err('请输入有效的检定示值偏差 (%)')
      return
    }
    onSave({
      deviationPct: devNum,
      verifyAt,
      verifyCycleYears: Number(cycle),
      verifiedBy: verifiedBy.trim(),
      remark: remark.trim(),
    })
  }
  return <Modal title={`登记周期强检结果：${item.meterCode}`} onClose={onClose} width={500} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={submit}>保存强检记录</Btn>
  </>}>
    {devNum != null && Math.abs(devNum) > 2.0 && (
      <div className="biz-alert biz-warn">提示：当前示值偏差超出 ±2.0% 常用允差范围，建议检定后评估更换新表。</div>
    )}
    <div className="biz-form">
      <Field label="检定示值偏差 (%)" req><Input type="number" step="0.01" value={dev} onChange={setDev} placeholder="如 -0.45 或 1.20" /></Field>
      <Field label="检定日期" req><Input type="date" value={verifyAt} onChange={setVerifyAt} /></Field>
      <Field label="强检周期 (年)" req><Input type="number" min="1" max="10" value={cycle} onChange={setCycle} /></Field>
      <Field label="检定机构/人员"><Input value={verifiedBy} onChange={setVerifiedBy} placeholder="如 市计量院" /></Field>
      <Field label="检定结论备注" full><Input value={remark} onChange={setRemark} placeholder="选填" /></Field>
    </div>
  </Modal>
}

function MeterReplaceModal({ item, busy, onClose, onSave }) {
  const [reason, setReason] = useState('超期/偏差超限更换新表')
  const [newMeterCode, setNewMeterCode] = useState('')
  const [newMeterType, setNewMeterType] = useState(item.meterType || '超声')

  const submit = () => {
    onSave({
      reason: reason.trim(),
      newMeterCode: newMeterCode.trim(),
      newMeterType,
    })
  }
  return <Modal title={`更换大口径水表：${item.meterCode}`} onClose={onClose} width={500} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={submit}>确认更换</Btn>
  </>}>
    <div className="biz-form biz-one">
      <Field label="更换原因" req><Input value={reason} onChange={setReason} /></Field>
      <Field label="新水表编号（选填，填写则同步自动建档）"><Input value={newMeterCode} onChange={setNewMeterCode} placeholder="如 T41-BM-NEW01" /></Field>
      <Field label="新水表类型"><Select value={newMeterType} onChange={setNewMeterType} options={METER_TYPES} /></Field>
    </div>
  </Modal>
}

// ---------------------------------------------------------------- Tab 2：二供水箱半年清洗消毒与 GB 5749 复检
function TankCleanTab({ canHandle, focusId }) {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [status, setStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [creating, setCreating] = useState(false)
  const [labModal, setLabModal] = useState(null) // { mode: 'lab'|'close', item }
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t41-supply/tank-cleans', { plantId, status, kw, page, size: PAGE_SIZE }),
    [plantId, status, kw, page],
  )
  const rows = st.data?.list || []
  const total = st.data?.total ?? 0
  const counts = st.data?.counts || {}
  const dueSoonCount = st.data?.dueSoonCount ?? 0

  const startClean = item => {
    run(() => biz.post(`/t41-supply/tank-cleans/${item.id}/start`, {}), '已开始二供水箱清洗消毒').then(r => r && st.reload())
  }
  const finishClean = item => {
    run(() => biz.post(`/t41-supply/tank-cleans/${item.id}/finish-clean`, {}), '已转入待 GB 5749 水质复检状态').then(r => r && st.reload())
  }

  const cols = [
    { k: 'pumpRoomName', t: '泵房 / 水箱编号', r: r => <div><b>{r.pumpRoomName}</b><div className="biz-muted" style={{ fontSize: 12 }}>{r.tankCode} · {r.volumeM3} m³ · {r.plantName || `厂站#${r.plantId}`}</div></div> },
    { k: 'cleanCompany', t: '清洗单位 / 消毒方式', r: r => <div><div>{r.cleanCompany || '--'}</div><div className="biz-muted" style={{ fontSize: 12 }}>{r.disinfectMethod}</div></div> },
    { k: 'dates', t: '上次 / 下次清洗日期', r: r => <div style={{ fontSize: 12.5 }}>
      <div>上次：{fmtDate(r.lastCleanAt)}</div>
      <div className="biz-muted">下次：{fmtDate(r.nextCleanAt)}</div>
    </div> },
    { k: 'lab', t: 'GB 5749 复检指标', r: r => <div style={{ fontSize: 12.5 }}>
      <div>浊度：{r.turbidityNtu == null ? '--' : <b style={{ color: r.turbidityNtu <= 1.0 ? '#047857' : '#dc2626' }}>{fmtN(r.turbidityNtu, 2)} NTU</b>} · 余氯：{r.freeChlorineMgL == null ? '--' : <b style={{ color: r.freeChlorineMgL >= 0.05 ? '#047857' : '#dc2626' }}>{fmtN(r.freeChlorineMgL, 2)} mg/L</b>}</div>
      <div style={{ marginTop: 3 }}>
        微生物：{r.labTestedAt ? (r.microbialPass ? <Tag c="green">合格</Tag> : <Tag c="red">不合格</Tag>) : <span className="biz-muted">未检</span>}
        {' · '}
        综合：{r.labTestedAt ? (r.labPass ? <Tag c="green">复检通过</Tag> : <Tag c="red">复检未过</Tag>) : <span className="biz-muted">待复检</span>}
      </div>
    </div> },
    { k: 'status', t: '状态', w: 120, r: r => <Tag c={CLEAN_STATUS[r.status]?.[0] || 'gray'} dot>{CLEAN_STATUS[r.status]?.[1] || r.status}</Tag> },
    { k: 'op', t: '操作', fixed: 'right', r: r => canHandle ? <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
      {r.status === 'scheduled' && <Btn sm kind="pri" disabled={busy} onClick={() => startClean(r)}>开始清洗</Btn>}
      {r.status === 'cleaning' && <Btn sm kind="soft" disabled={busy} onClick={() => finishClean(r)}>完成清洗</Btn>}
      {r.status !== 'closed' && <>
        <Btn sm kind="soft" onClick={() => setLabModal({ mode: 'lab', item: r })}>复检录入</Btn>
        <Btn sm kind="ok" onClick={() => setLabModal({ mode: 'close', item: r })}>验收结案</Btn>
      </>}
    </div> : <span className="biz-muted">只读</span> },
  ]

  return <>
    <div className="biz-stats">
      <Stat k="计划待清洗" icon="clock" tone="orange" v={counts.scheduled ?? 0} unit="座" sub={`15天内临期 ${dueSoonCount} 座`} onClick={() => { setStatus('scheduled'); setPage(1) }} />
      <Stat k="清洗消毒中" icon="refresh" tone="blue" v={counts.cleaning ?? 0} unit="座" onClick={() => { setStatus('cleaning'); setPage(1) }} />
      <Stat k="待 GB 5749 复检" icon="flask" tone="purple" v={counts.pending_lab ?? 0} unit="座" onClick={() => { setStatus('pending_lab'); setPage(1) }} />
      <Stat k="已复检结案" icon="checkCircle" tone="green" v={counts.closed ?? 0} unit="座" onClick={() => { setStatus('closed'); setPage(1) }} />
    </div>

    <div className="biz-alert biz-warn">
      <b>二供水箱清洗结案硬门禁：</b>每半年清洗消毒完成后，必须录入合格的 <b>GB 5749-2022 复检</b>（浑浊度 ≤ 1.0 NTU、末梢余氯 ≥ 0.05 mg/L、微生物未检出合格），否则系统返回 HTTP 400 禁止验收结案。
    </div>

    <Card title="二供水箱半年清洗消毒台账" icon="shield" ext={<>
      <Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>
      {canHandle && <Btn sm kind="pri" icon="plus" onClick={() => setCreating(true)}>新增清洗计划</Btn>}
    </>}>
      <div className="biz-bar biz-filter">
        <PlantSelect value={plantId} onChange={v => { setPlantId(v); setPage(1) }} />
        {[['', '全部'], ['scheduled', '计划中'], ['cleaning', '清洗中'], ['pending_lab', '待复检'], ['closed', '已结案']].map(([k, n]) => (
          <button key={k || 'all'} type="button" className={'biz-chip-f' + (status === k ? ' biz-on' : '')}
            onClick={() => { setStatus(k); setPage(1) }}>
            {n}{k && counts[k] != null ? <b>{counts[k]}</b> : null}
          </button>
        ))}
        <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="泵房 / 水箱编号 / 单位" />
      </div>
      {st.loading && !rows.length ? <Loading st={st} /> : <>
        <Table columns={cols} rows={rows} selected={focusId} empty="暂无二供水箱清洗记录" emptyAct={canHandle ? <Btn sm kind="pri" onClick={() => setCreating(true)}>新增清洗计划</Btn> : undefined} />
        <Pager page={page} size={PAGE_SIZE} total={total} onChange={setPage} />
      </>}
    </Card>

    {creating && <TankCreateModal
      plants={plants}
      defaultPlantId={plantId}
      busy={busy}
      onClose={() => setCreating(false)}
      onSave={payload => run(() => biz.post('/t41-supply/tank-cleans', payload), '二供水箱清洗计划已创建')
        .then(res => { if (res) { setCreating(false); st.reload() } })}
    />}

    {labModal && <TankLabModal
      mode={labModal.mode}
      item={labModal.item}
      busy={busy}
      onClose={() => setLabModal(null)}
      onSubmit={(endpoint, payload, okMsg) => run(() => biz.post(endpoint, payload), okMsg)
        .then(res => { if (res) { setLabModal(null); st.reload() } })}
    />}
  </>
}

function TankCreateModal({ plants, defaultPlantId, busy, onClose, onSave }) {
  const [f, setF] = useState({
    plantId: defaultPlantId || (plants[0] ? String(plants[0].id) : ''),
    pumpRoomName: '',
    tankCode: '',
    volumeM3: '100',
    cleanCompany: '',
    disinfectMethod: '高压冲洗+次氯酸钠浸泡消毒',
    nextCleanAt: today(),
  })
  const set = (k, v) => setF(x => ({ ...x, [k]: v }))
  const submit = () => {
    if (!f.pumpRoomName.trim() || !f.tankCode.trim() || Number(f.volumeM3) <= 0) {
      toast.err('请填写泵房名称、水箱编号与有效容积')
      return
    }
    onSave({
      plantId: Number(f.plantId),
      pumpRoomName: f.pumpRoomName.trim(),
      tankCode: f.tankCode.trim(),
      volumeM3: Number(f.volumeM3),
      cleanCompany: f.cleanCompany.trim(),
      disinfectMethod: f.disinfectMethod.trim(),
      nextCleanAt: f.nextCleanAt,
    })
  }
  return <Modal title="新增二供水箱半年清洗计划" onClose={onClose} width={560} footer={<>
    <Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" loading={busy} onClick={submit}>保存计划</Btn>
  </>}>
    <div className="biz-form">
      <Field label="所属厂站" req><PlantSelect value={f.plantId} onChange={v => set('plantId', v)} all={false} plants={plants} /></Field>
      <Field label="水箱编号" req><Input value={f.tankCode} onChange={v => set('tankCode', v)} placeholder="如 T41-TK-001" /></Field>
      <Field label="二供泵房名称" req full><Input value={f.pumpRoomName} onChange={v => set('pumpRoomName', v)} placeholder="如 东方雅苑二供泵房" /></Field>
      <Field label="水箱容积 (m³)" req><Input type="number" step="1" value={f.volumeM3} onChange={v => set('volumeM3', v)} /></Field>
      <Field label="计划清洗日期"><Input type="date" value={f.nextCleanAt} onChange={v => set('nextCleanAt', v)} /></Field>
      <Field label="清洗维保单位"><Input value={f.cleanCompany} onChange={v => set('cleanCompany', v)} placeholder="如 苏水洁净维保公司" /></Field>
      <Field label="消毒方式"><Input value={f.disinfectMethod} onChange={v => set('disinfectMethod', v)} /></Field>
    </div>
  </Modal>
}

function TankLabModal({ mode, item, busy, onClose, onSubmit }) {
  const [turb, setTurb] = useState(item.turbidityNtu != null ? String(item.turbidityNtu) : '')
  const [cl, setCl] = useState(item.freeChlorineMgL != null ? String(item.freeChlorineMgL) : '')
  const [microbial, setMicrobial] = useState(!!item.microbialPass)
  const [reportNo, setReportNo] = useState(item.labReportNo || '')
  const [note, setNote] = useState(item.note || '')

  const turbNum = numOrNull(turb)
  const clNum = numOrNull(cl)
  const pass = turbNum != null && turbNum >= 0 && turbNum <= 1.0 && clNum != null && clNum >= 0.05 && microbial

  const handleSubmit = () => {
    const payload = { microbialPass: microbial }
    if (turbNum != null) payload.turbidityNtu = turbNum
    if (clNum != null) payload.freeChlorineMgL = clNum
    if (reportNo.trim()) payload.labReportNo = reportNo.trim()
    if (note.trim()) payload.note = note.trim()

    if (mode === 'lab') {
      if (turbNum == null || clNum == null) {
        toast.err('请填写水箱复检浊度与游离余氯实测值')
        return
      }
      onSubmit(`/t41-supply/tank-cleans/${item.id}/lab`, payload, '已保存 GB 5749 复检记录')
      return
    }
    onSubmit(`/t41-supply/tank-cleans/${item.id}/close`, payload, 'GB 5749 复检合格，已验收结案并顺延半年清洗周期')
  }

  return <Modal
    title={mode === 'lab' ? `录入 GB 5749 复检：${item.pumpRoomName}` : `水箱清洗验收结案：${item.pumpRoomName}`}
    onClose={onClose}
    width={540}
    footer={<>
      <Btn onClick={onClose}>取消</Btn>
      <Btn kind={mode === 'lab' ? 'pri' : 'ok'} loading={busy} onClick={handleSubmit}>
        {mode === 'lab' ? '保存复检结果' : '确认验收结案'}
      </Btn>
    </>}
  >
    <div className={'biz-alert ' + (pass ? '' : 'biz-err')}>
      {pass
        ? '已满足 GB 5749-2022 复检结案标准：浊度 ≤ 1.0 NTU、余氯 ≥ 0.05 mg/L 且微生物合格。'
        : '当前未满足 GB 5749 结案准入要求（需浊度 ≤ 1.0 NTU + 余氯 ≥ 0.05 mg/L + 微生物合格），直接结案将被服务端拦截。'}
    </div>
    <div className="biz-form biz-one">
      <Field label="水箱复检浑浊度 (NTU)" req hint="GB 5749-2022 限值 ≤ 1.0 NTU">
        <Input type="number" step="0.01" bad={turbNum != null && turbNum > 1.0} value={turb} onChange={setTurb} placeholder="实测 NTU（未测留空）" />
      </Field>
      <Field label="水箱/末梢游离余氯 (mg/L)" req hint="GB 5749-2022 限值 ≥ 0.05 mg/L">
        <Input type="number" step="0.01" bad={clNum != null && clNum < 0.05} value={cl} onChange={setCl} placeholder="实测 mg/L（未测留空）" />
      </Field>
      <Field label="微生物复检合格" req>
        <Check checked={microbial} onChange={setMicrobial}>菌落总数（≤100 CFU/mL）与总大肠菌群（未检出）全部合格</Check>
      </Field>
      <Field label="CMA 检测报告编号"><Input value={reportNo} onChange={setReportNo} placeholder="如 LAB-2026-0812" /></Field>
      <Field label="复检备注"><Input value={note} onChange={setNote} placeholder="选填" /></Field>
    </div>
  </Modal>
}
