// T29-B4：设备定期维保计划（到期触发工单 + 完工自动回写 MaintRecord）、主厂站/管网设备故障报修、设备完好率与 MTBF/MTTR 统计
import React, { useEffect, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Tabs, Loading, Table, Pager, Modal, Field,
  Input, Area, Select, Check, PlantSelect, fmtN, fmtT, woStatusColor,
} from './kit'

const sevColor = { 紧急: 'red', 重要: 'orange', 一般: 'gray' }

function planDueMeta(p) {
  if (p.status !== 'enabled') {
    return { state: 'paused', diffDays: null, label: '已暂停', tagColor: 'gray', accent: '#cbd5e1', bg: '#f8fafc', border: '#e2e8f0', pct: 0 }
  }
  const dueStr = p.nextDueAt ? String(p.nextDueAt).slice(0, 10) : ''
  const dueMs = /^\d{4}-\d{2}-\d{2}$/.test(dueStr) ? Date.parse(dueStr + 'T00:00:00') : Date.parse(p.nextDueAt || '')
  const todayStr = new Date().toISOString().slice(0, 10)
  const todayMs = Date.parse(todayStr + 'T00:00:00')
  const diffDays = Number.isFinite(dueMs) ? Math.round((dueMs - todayMs) / 86400000) : null
  const cycle = Math.max(1, Number(p.cycleDays) || 30)

  if (p.overdue || (diffDays != null && diffDays < 0)) {
    const overDays = diffDays != null && diffDays < 0 ? Math.abs(diffDays) : null
    return {
      state: 'overdue',
      diffDays,
      label: overDays != null ? `已逾期 ${overDays} 天` : '已逾期',
      tagColor: 'red',
      accent: '#dc2626',
      bg: '#fef2f2',
      border: '#fecaca',
      pct: 100,
    }
  }
  if (p.dueSoon || (diffDays != null && diffDays <= 7)) {
    const pct = diffDays != null ? Math.min(98, Math.max(70, Math.round(((cycle - diffDays) / cycle) * 100))) : 85
    return {
      state: 'dueSoon',
      diffDays,
      label: diffDays === 0 ? '今日到期' : diffDays != null ? `临期 · 剩 ${diffDays} 天` : '临期',
      tagColor: 'orange',
      accent: '#f59e0b',
      bg: '#fffbeb',
      border: '#fde68a',
      pct,
    }
  }
  const pct = diffDays != null ? Math.min(92, Math.max(8, Math.round(((cycle - Math.min(cycle, diffDays)) / cycle) * 100))) : 25
  return {
    state: 'normal',
    diffDays,
    label: diffDays != null ? `剩 ${diffDays} 天` : '周期内',
    tagColor: 'green',
    accent: '#10b981',
    bg: '#f0fdf4',
    border: '#bbf7d0',
    pct,
  }
}

export default function MaintPlanPanel() {
  const [qs, setQs] = useQS()
  const subTab = ['plans', 'faults', 'records'].includes(qs('mtab')) ? qs('mtab') : 'plans'
  const plantId = qs('plantId')
  const availSt = useLoad(() => biz.get('/report/ops/devices/availability', { plantId }), [plantId])
  const av = availSt.data

  return <>
    {av && <div className="biz-stats">
      <Stat k="设备完好率" icon="checkCircle" tone={av.availabilityPct != null && av.availabilityPct < 95 ? 'red' : 'green'}
        v={av.availabilityPct == null ? '缺测' : fmtN(av.availabilityPct, 1)} unit={av.availabilityPct == null ? '' : '%'}
        color={av.availabilityPct != null && av.availabilityPct < 95 ? '#dc2626' : '#16a34a'}
        sub={`在册 ${av.total ?? 0} 台 · 故障 ${av.fault ?? 0} · 维保 ${av.maintain ?? 0}`} />
      <Stat k="MTBF (平均无故障)" icon="activity" tone="blue"
        v={av.mtbfHours == null ? '暂无故障折算' : fmtN(av.mtbfHours, 1)} unit={av.mtbfHours == null ? '' : 'h'}
        sub={`实测累计运行 ÷ 维修次数 (${av.repairCount ?? 0})`} />
      <Stat k="MTTR (平均修复)" icon="clock" tone="orange"
        v={av.mttrHours == null ? '缺测' : fmtN(av.mttrHours, 2)} unit={av.mttrHours == null ? '' : 'h'}
        sub={`已闭环报修 ${av.resolvedFaultCount ?? 0} 单`} />
      <Stat k="未闭环故障单" icon="alert" tone={av.openFaultOrders ? 'red' : 'green'}
        v={av.openFaultOrders ?? 0} unit="单" color={av.openFaultOrders ? '#dc2626' : '#16a34a'}
        sub="点击查看故障报修台账" onClick={() => setQs({ mtab: 'faults' })} />
    </div>}

    <Tabs value={subTab} onChange={k => setQs({ mtab: k })} items={[
      { k: 'plans', n: '定期维保计划' },
      { k: 'faults', n: '主厂/管网设备故障报修', c: av?.openFaultOrders },
      { k: 'records', n: '维保执行回写台账' },
    ]} />

    {subTab === 'plans' && <MaintPlansTab onChanged={availSt.reload} />}
    {subTab === 'faults' && <DeviceFaultsTab onChanged={availSt.reload} />}
    {subTab === 'records' && <MaintRecordsTab />}
  </>
}

function MaintPlansTab({ onChanged }) {
  const go = useNavigate()
  const { can } = useBiz()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId'), due = qs('due') === '1'
  const [page, setPage] = useState(1)
  const [adding, setAdding] = useState(false)
  const [completing, setCompleting] = useState(null)
  const st = useLoad(() => biz.get('/report/ops/maint/plans', { plantId, due, page, size: 20 }), [plantId, due, page])
  const [run, busy] = useAct()
  const d = st.data

  const toggle = p => {
    const to = p.status === 'enabled' ? 'paused' : 'enabled'
    run(() => biz.post(`/report/ops/maint/plans/${p.id}/status`, { status: to }), to === 'paused' ? '维保计划已暂停' : '维保计划已启用')
      .then(r => { if (r) { st.reload(); onChanged() } })
  }
  const trigger = p => {
    if (!window.confirm(`确定为「${p.deviceName}」触发定期维保工单？`)) return
    run(() => biz.post(`/report/ops/maint/plans/${p.id}/trigger`, {}), '已触发维保工单')
      .then(w => { if (w) { st.reload(); onChanged() } })
  }

  const overdueN = d?.stats?.overdue || 0
  const dueSoonN = d?.stats?.dueSoon || 0
  const activeWoN = d?.stats?.activeOrder || 0

  return <>
    {d?.stats && (overdueN > 0 || dueSoonN > 0) && (
      <div className={'biz-alert ' + (overdueN > 0 ? 'biz-err' : 'biz-warn')}
        style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 10 }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
          <b>维保到期高亮预警：</b>
          {overdueN > 0 && <Tag c="red" dot>已逾期 {overdueN} 项</Tag>}
          {dueSoonN > 0 && <Tag c="orange" dot>7 天内临期 {dueSoonN} 项</Tag>}
          {activeWoN > 0 && <Tag c="blue">已派维保单 {activeWoN} 项</Tag>}
          <span>请优先触发逾期/临期设备维保工单或完成回写。</span>
        </div>
        <Btn sm kind={due ? undefined : 'pri'} onClick={() => { setPage(1); setQs({ due: due ? '' : '1' }) }}>
          {due ? '显示全部计划' : `聚焦逾期/临期 (${overdueN + dueSoonN})`}
        </Btn>
      </div>
    )}
    <Card flush title="设备定期维保计划" ext={<>
      <PlantSelect value={plantId} onChange={v => { setPage(1); setQs({ plantId: v }) }} />
      <Btn kind={due ? 'pri' : undefined} onClick={() => { setPage(1); setQs({ due: due ? '' : '1' }) }}>
        仅看逾期/7天到期 {d?.stats ? `(${overdueN + dueSoonN})` : ''}
      </Btn>
      {can('equip.inspect.edit') && <Btn kind="pri" onClick={() => setAdding(true)}>+ 新建维保计划</Btn>}
    </>}>
      {!d ? <Loading st={st} /> : <>
        <Table rows={d.list} rowClass={p => p.overdue ? 'biz-row-over' : p.status !== 'enabled' ? 'biz-muted' : undefined} empty="暂无定期维保计划" columns={[
          { k: 'code', t: '计划编号', r: p => {
            const dm = planDueMeta(p)
            return <div style={{ borderLeft: `3px solid ${dm.accent}`, paddingLeft: 8, fontWeight: 600 }}>{p.code}</div>
          } },
          { k: 'plantName', t: '厂站' },
          { k: 'device', t: '设备', r: p => <>{p.deviceName}<div className="biz-muted" style={{ fontSize: 12 }}>{p.deviceCode}</div></> },
          { k: 'title', t: '维保项目', r: p => {
            const dm = planDueMeta(p)
            return <div>
              <span style={{ fontWeight: dm.state === 'overdue' || dm.state === 'dueSoon' ? 600 : 400 }}>{p.title}</span>
              {dm.state === 'overdue' && <span style={{ marginLeft: 6 }}><Tag c="red">紧急待办</Tag></span>}
              {dm.state === 'dueSoon' && <span style={{ marginLeft: 6 }}><Tag c="orange">即将到期</Tag></span>}
            </div>
          } },
          { k: 'kind', t: '类型', w: 74, r: p => <Tag c={p.kind === '大修' ? 'red' : p.kind === '维修' ? 'orange' : p.kind === '保养' ? 'green' : 'blue'}>{p.kind}</Tag> },
          { k: 'cycleDays', t: '周期', num: true, r: p => `${p.cycleDays} 天` },
          { k: 'nextDueAt', t: '下次到期 / 预警倒计时', r: p => {
            const dm = planDueMeta(p)
            return (
              <div style={{
                minWidth: 165, padding: '4px 8px', borderRadius: 7,
                background: dm.state === 'overdue' || dm.state === 'dueSoon' ? dm.bg : 'transparent',
                border: dm.state === 'overdue' || dm.state === 'dueSoon' ? `1px solid ${dm.border}` : 'none',
              }}>
                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6 }}>
                  <span style={{ fontVariantNumeric: 'tabular-nums', fontWeight: dm.state === 'overdue' || dm.state === 'dueSoon' ? 600 : 400 }}>
                    {fmtT(p.nextDueAt).slice(0, 10)}
                  </span>
                  <Tag c={dm.tagColor} dot={dm.state === 'overdue' || dm.state === 'dueSoon'}>{dm.label}</Tag>
                </div>
                {p.status === 'enabled' && (
                  <div style={{ height: 4, borderRadius: 99, background: '#e2e8f0', overflow: 'hidden', marginTop: 4 }}>
                    <div style={{ width: `${dm.pct}%`, height: '100%', background: dm.accent }} />
                  </div>
                )}
              </div>
            )
          } },
          { k: 'wo', t: '关联维保工单', r: p => p.activeOrderId
            ? <a onClick={() => go(`/biz/order/workorders?id=${p.activeOrderId}`)}>{p.woCode || `#${p.activeOrderId}`} <Tag c={woStatusColor[p.woStatus] || 'gray'}>{p.woStatusName || p.woStatus}</Tag></a>
            : <span className="biz-muted">未触发</span> },
          { k: 'status', t: '状态', w: 80, r: p => p.status === 'enabled' ? <Tag c="green">启用</Tag> : <Tag c="gray">暂停</Tag> },
          { k: 'op', t: '操作', r: p => <span style={{ display: 'flex', gap: 6 }}>
            {can('order.create') && p.status === 'enabled' && !p.activeOrderId &&
              <Btn sm kind="pri" disabled={busy} onClick={() => trigger(p)}>触发工单</Btn>}
            {can('order.handle') && !p.activeOrderId &&
              <Btn sm kind="ok" disabled={busy} onClick={() => setCompleting(p)}>完工回写</Btn>}
            {can('equip.inspect.edit') &&
              <Btn sm kind="link" disabled={busy} onClick={() => toggle(p)}>{p.status === 'enabled' ? '暂停' : '启用'}</Btn>}
          </span> },
        ]} />
        <Pager page={page} size={20} total={d.total} onChange={setPage} />
      </>}
    </Card>
    <div className="biz-muted" style={{ marginTop: 8 }}>说明：红标为已逾期计划，橙标为 7 天内临期计划；触发的维保工单在工单中心流转至「已结案」后，系统将自动回写设备维保台账（MaintRecord）并顺延下一周期到期日。</div>
    {adding && <MaintPlanModal onClose={() => setAdding(false)} onDone={() => { setAdding(false); st.reload(); onChanged() }} />}
    {completing && <MaintCompleteModal plan={completing} onClose={() => setCompleting(null)} onDone={() => { setCompleting(null); st.reload(); onChanged() }} />}
  </>
}

function MaintPlanModal({ onClose, onDone }) {
  const plants = usePlants()
  const [f, setF] = useState({ plantId: '', deviceId: '', kind: '保养', title: '', cycleDays: '30', content: '', owner: '', nextDueAt: '' })
  const [run, busy] = useAct()
  useEffect(() => { if (!f.plantId && plants[0]) setF(x => ({ ...x, plantId: String(plants[0].id) })) }, [plants])
  const devSt = useLoad(() => f.plantId ? biz.get('/report/ops/devices', { plantId: f.plantId }) : Promise.resolve([]), [f.plantId])
  const devs = devSt.data || []

  const submit = () => {
    const cyc = Number(f.cycleDays)
    if (!f.plantId || !f.deviceId || !f.title.trim() || !(cyc > 0)) {
      return window.alert('请选择厂站、设备并填写计划名称与有效周期天数')
    }
    run(() => biz.post('/report/ops/maint/plans', {
      plantId: Number(f.plantId), deviceId: Number(f.deviceId), kind: f.kind,
      title: f.title.trim(), cycleDays: cyc, content: f.content.trim(), owner: f.owner.trim(), nextDueAt: f.nextDueAt,
    }), '维保计划已新建').then(r => r && onDone())
  }

  return <Modal title="新建设备定期维保计划" width={600} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>保存</Btn></>}>
    <div className="biz-form">
      <Field label="厂站" req><PlantSelect plants={plants} all={false} value={f.plantId} onChange={v => setF(x => ({ ...x, plantId: v, deviceId: '' }))} /></Field>
      <Field label="关联设备" req>
        <Select value={f.deviceId} onChange={v => setF(x => ({ ...x, deviceId: v }))} all="请选择设备"
          options={devs.map(d => ({ v: String(d.id), n: `${d.code} ${d.name} (${d.category})` }))} />
      </Field>
      <Field label="维保类型" req><Select value={f.kind} onChange={v => setF(x => ({ ...x, kind: v }))} options={['保养', '巡检', '维修', '大修']} /></Field>
      <Field label="维保周期（天）" req><Input type="number" min="1" value={f.cycleDays} onChange={v => setF(x => ({ ...x, cycleDays: v }))} /></Field>
      <Field label="计划名称" req full><Input value={f.title} placeholder="如：1#鼓风机润滑及滤棉更换" onChange={v => setF(x => ({ ...x, title: v }))} /></Field>
      <Field label="负责人"><Input value={f.owner} placeholder="默认当前操作人" onChange={v => setF(x => ({ ...x, owner: v }))} /></Field>
      <Field label="首次到期日期"><Input type="date" value={f.nextDueAt} onChange={v => setF(x => ({ ...x, nextDueAt: v }))} /></Field>
      <Field label="维保作业标准与内容" full><Area value={f.content} onChange={v => setF(x => ({ ...x, content: v }))} placeholder="列出点检/润滑/更换/测试要求" /></Field>
    </div>
  </Modal>
}

function MaintCompleteModal({ plan, onClose, onDone }) {
  const [f, setF] = useState({ operator: plan.owner || '', cost: '0', content: plan.content || '' })
  const [run, busy] = useAct()
  const submit = () => {
    const cost = Number(f.cost || 0)
    if (!Number.isFinite(cost) || cost < 0) return window.alert('费用不能为负')
    run(() => biz.post(`/report/ops/maint/plans/${plan.id}/complete`, {
      operator: f.operator.trim(), cost, content: f.content.trim(),
    }), '维保记录已回写并顺延下次到期时间').then(r => r && onDone())
  }
  return <Modal title={`维保完工回写：${plan.deviceName}`} width={480} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="ok" disabled={busy} onClick={submit}>确认回写台账</Btn></>}>
    <div className="biz-alert">计划：{plan.title}（每 {plan.cycleDays} 天）</div>
    <div className="biz-form biz-one">
      <Field label="执行人"><Input value={f.operator} onChange={v => setF(x => ({ ...x, operator: v }))} /></Field>
      <Field label="维保费用（元）"><Input type="number" min="0" step="any" value={f.cost} onChange={v => setF(x => ({ ...x, cost: v }))} /></Field>
      <Field label="完工内容说明"><Area value={f.content} onChange={v => setF(x => ({ ...x, content: v }))} /></Field>
    </div>
  </Modal>
}

function DeviceFaultsTab({ onChanged }) {
  const go = useNavigate()
  const { can } = useBiz()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId')
  const [page, setPage] = useState(1)
  const [adding, setAdding] = useState(false)
  const st = useLoad(() => biz.get('/report/ops/faults', { plantId, page, size: 20 }), [plantId, page])
  const [run, busy] = useAct()
  const d = st.data

  const syncMaint = x => run(() => biz.post(`/report/ops/faults/${x.id}/sync`, {}), '已同步写入设备维保记录')
    .then(r => { if (r) { st.reload(); onChanged() } })

  return <>
    <Card flush title="主厂站/管网设备故障报修（联动维修工单）" ext={<>
      <PlantSelect value={plantId} onChange={v => { setPage(1); setQs({ plantId: v }) }} />
      {can('order.create') && <Btn kind="pri" onClick={() => setAdding(true)}>+ 设备故障报修</Btn>}
    </>}>
      {!d ? <Loading st={st} /> : <>
        <Table rows={d.list} rowClass={x => !x.maintSynced && x.faultSeverity === '紧急' && 'biz-row-over'} empty="暂无主厂设备报修记录" columns={[
          { k: 'reportedAt', t: '报修时间', r: x => fmtT(x.reportedAt) },
          { k: 'plantName', t: '厂站' },
          { k: 'device', t: '故障设备', r: x => <>{x.deviceName}<div className="biz-muted" style={{ fontSize: 12 }}>{x.deviceCode} · {x.stationType || 'plant'}</div></> },
          { k: 'faultSeverity', t: '级别', w: 70, r: x => <Tag c={sevColor[x.faultSeverity] || 'gray'}>{x.faultSeverity}</Tag> },
          { k: 'faultSymptom', t: '故障现象' },
          { k: 'wo', t: '维修工单', r: x => <a onClick={() => go(`/biz/order/workorders?id=${x.workOrderId}`)}>{x.woCode} <Tag c={woStatusColor[x.woStatus] || 'gray'}>{x.woStatusName || x.woStatus}</Tag></a> },
          { k: 'maintSynced', t: '维保回写', r: x => x.maintSynced ? <Tag c="green">已同步 #{x.maintRecordId}</Tag> : <Tag c="gray">待工单结案</Tag> },
          { k: 'op', t: '操作', r: x => !x.maintSynced && x.woStatus === 'done' && can('order.handle')
            ? <Btn sm kind="ok" disabled={busy} onClick={() => syncMaint(x)}>同步维保</Btn> : '--' },
        ]} />
        <Pager page={page} size={20} total={d.total} onChange={setPage} />
      </>}
    </Card>
    {adding && <DeviceFaultModal onClose={() => setAdding(false)} onDone={() => { setAdding(false); st.reload(); onChanged() }} />}
  </>
}

function DeviceFaultModal({ onClose, onDone }) {
  const plants = usePlants()
  const [f, setF] = useState({ plantId: '', deviceId: '', severity: '重要', symptom: '', assignee: '', setFault: true })
  const [run, busy] = useAct()
  useEffect(() => { if (!f.plantId && plants[0]) setF(x => ({ ...x, plantId: String(plants[0].id) })) }, [plants])
  const devSt = useLoad(() => f.plantId ? biz.get('/report/ops/devices', { plantId: f.plantId }) : Promise.resolve([]), [f.plantId])
  const devs = devSt.data || []

  const submit = () => {
    if (!f.plantId || !f.deviceId || !f.symptom.trim()) return window.alert('请选择设备并填写故障现象')
    run(() => biz.post('/report/ops/faults', {
      plantId: Number(f.plantId), deviceId: Number(f.deviceId), severity: f.severity,
      symptom: f.symptom.trim(), assignee: f.assignee.trim(), setFault: f.setFault,
    }), '故障报修已登记并生成维修工单').then(r => r && onDone())
  }

  return <Modal title="主厂站/管网设备故障报修" width={580} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>提交报修单</Btn></>}>
    <div className="biz-form">
      <Field label="厂站" req><PlantSelect plants={plants} all={false} value={f.plantId} onChange={v => setF(x => ({ ...x, plantId: v, deviceId: '' }))} /></Field>
      <Field label="故障设备" req>
        <Select value={f.deviceId} onChange={v => setF(x => ({ ...x, deviceId: v }))} all="请选择设备"
          options={devs.map(d => ({ v: String(d.id), n: `${d.code} ${d.name} (${d.status})` }))} />
      </Field>
      <Field label="严重程度" req><Select value={f.severity} onChange={v => setF(x => ({ ...x, severity: v }))} options={['紧急', '重要', '一般']} /></Field>
      <Field label="指派维修人"><Input value={f.assignee} placeholder="选填，空则待接单" onChange={v => setF(x => ({ ...x, assignee: v }))} /></Field>
      <Field label="故障现象描述" req full><Area value={f.symptom} onChange={v => setF(x => ({ ...x, symptom: v }))} placeholder="请描述异常报警、电流/振动/温度波动或停机现象" /></Field>
      <Field full><Check checked={f.setFault} onChange={v => setF(x => ({ ...x, setFault: v }))}>同步将设备台账状态标记为「故障」(工单结案后自动恢复运行状态)</Check></Field>
    </div>
  </Modal>
}

function MaintRecordsTab() {
  const [qs, setQs] = useQS()
  const plantId = qs('plantId')
  const [page, setPage] = useState(1)
  const st = useLoad(() => biz.get('/report/ops/maint/records', { plantId, page, size: 20 }), [plantId, page])
  const d = st.data
  return <Card flush title="设备维保执行台账（MaintRecord）" ext={<PlantSelect value={plantId} onChange={v => { setPage(1); setQs({ plantId: v }) }} />}>
    {!d ? <Loading st={st} /> : <>
      <Table rows={d.list} empty="暂无设备维保台账记录" columns={[
        { k: 'doneAt', t: '完成时间', r: x => fmtT(x.doneAt) },
        { k: 'plantName', t: '厂站' },
        { k: 'device', t: '设备', r: x => <>{x.deviceName || `#${x.deviceId}`}<div className="biz-muted" style={{ fontSize: 12 }}>{x.deviceCode}</div></> },
        { k: 'kind', t: '类型', w: 70, r: x => <Tag c={x.kind === '维修' || x.kind === '大修' ? 'orange' : 'green'}>{x.kind}</Tag> },
        { k: 'content', t: '维保/维修内容' },
        { k: 'operator', t: '执行人' },
        { k: 'cost', t: '费用', num: true, r: x => x.cost ? `${fmtN(x.cost, 2)} 元` : '--' },
      ]} />
      <Pager page={page} size={20} total={d.total} onChange={setPage} />
    </>}
  </Card>
}
