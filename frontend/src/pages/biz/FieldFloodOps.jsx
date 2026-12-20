// T42-03 移动外勤巡检清疏留痕 + 防汛移动泵车物资领还 + 汛后灾情自动复盘
// 严格遵循 kit.jsx 契约，所有写接口仅使用 POST / PUT。
import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, useBiz, useQS, usePlants, Card, Stat, Tag, Btn, Tabs, Table,
  Drawer, Modal, Field, Input, Area, Select, FilterBar, Search, PlantSelect,
  BizChart, BizIcon, toast, fmtN, fmtT,
} from './kit'

function sortFocusTop(list, focusId) {
  if (!focusId || !Array.isArray(list) || !list.length) return list || []
  const hit = list.filter(x => Number(x?.id) === focusId)
  if (!hit.length) return list
  return [...hit, ...list.filter(x => Number(x?.id) !== focusId)]
}

function FocusBadge({ id, focusId }) {
  return focusId > 0 && Number(id) === focusId ? <Tag c="blue" dot>当前定位</Tag> : null
}

const PATROL_TYPES = ['管网巡检', '高压冲洗', '淤泥清疏', '应急排查']
const EQUIP_CATS = ['移动泵车', '发电照明车', '便携排水泵', '防汛挡水板', '救生沙袋']

const PATROL_STATUS = {
  in_progress: ['blue', '作业中'],
  completed: ['orange', '已完工'],
  dispatched: ['green', '已派修工单'],
}

const ASSET_STATUS = {
  standby: ['green', '在库待命'],
  partial_out: ['orange', '部分出库'],
  all_out: ['red', '全部借出'],
  maint: ['gray', '检修维护'],
}

const LOAN_STATUS = {
  borrowed: ['red', '借出中'],
  partial_returned: ['orange', '部分归还'],
  returned: ['green', '已全额归还'],
}

const REVIEW_STATUS = {
  draft: ['orange', '草稿待审阅'],
  archived: ['green', '已归档'],
}

const SAMPLE_TRACK = JSON.stringify([
  { lng: 120.5853, lat: 31.3125, ts: '08:15', note: '起点下井检查' },
  { lng: 120.5881, lat: 31.3112, ts: '08:42', note: '主干管淤积清理' },
  { lng: 120.5914, lat: 31.3098, ts: '09:20', note: '吸污清疏作业' },
  { lng: 120.5946, lat: 31.3084, ts: '10:05', note: '发现检查井破损隐患' },
], null, 2)

function toNum(v) {
  if (v == null || v === '') return 0
  const n = Number(v)
  return Number.isFinite(n) ? n : 0
}

function pad2(n) {
  return String(n).padStart(2, '0')
}

function fmtLocalInput(d) {
  return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}T${pad2(d.getHours())}:${pad2(d.getMinutes())}`
}

function parseTrackPoints(raw) {
  if (!raw) return []
  try {
    const arr = JSON.parse(raw)
    return Array.isArray(arr) ? arr : []
  } catch {
    return []
  }
}

export default function FieldFloodOps() {
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('safety.hazard.handle') || can('safety.hazard.accept')
  const canApprove = can('safety.hazard.accept') || can('safety.levee.close')
  const [qs, setQs] = useQS()
  const rawTab = qs('tab')
  const tab = rawTab === 'flood' || rawTab === 'review' ? rawTab : 'patrol'
  const focusId = Number(qs('id')) || null
  const [plantId, setPlantId] = useState('')
  const plants = usePlants()
  const plantMap = useMemo(
    () => Object.fromEntries(plants.map(p => [String(p.id), p.shortName || p.name])),
    [plants]
  )

  const overview = useLoad(() => biz.get('/t42-field/overview', { plantId }), [plantId])
  const ov = overview.data

  const refreshAll = () => {
    overview.reload()
  }

  return (
    <>
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">外勤巡检清疏、防汛泵车领还与灾后复盘</h2>
          <div className="biz-page-s">管网外勤清疏轨迹留痕派修 · 防汛移动装备原子扣减/回补台账 · 汛后多源数据真实聚合复盘</div>
        </div>
        <span className="biz-sp" />
        <PlantSelect value={plantId} onChange={v => setPlantId(v)} />
        <Btn sm icon="refresh" loading={overview.loading} onClick={refreshAll}>刷新总览</Btn>
      </div>

      {focusId > 0 && (
        <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, marginBottom: 12, background: '#eff6ff', borderColor: '#bfdbfe', color: '#1e3a8a' }}>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
            <BizIcon n="pin" s={15} c="#1677ff" />
            当前定位单据 <b>#{focusId}</b>
          </span>
          <Btn sm icon="x" onClick={() => setQs({ id: '' })}>清除定位</Btn>
        </div>
      )}

      <div className="biz-stats">
        <Stat
          k="外勤巡检清疏"
          v={ov ? fmtN(ov.patrolTotal, 0) : null}
          unit="单"
          icon="route"
          tone="blue"
          sub={ov ? `累计里程 ${fmtN(ov.patrolDistanceKm, 1)} km · 清淤 ${fmtN(ov.patrolDesiltM3, 1)} m³` : undefined}
          onClick={() => setQs({ tab: 'patrol' })}
        />
        <Stat
          k="防汛可用 / 总储备"
          v={ov ? `${fmtN(ov.equipAvailQty, 0)} / ${fmtN(ov.equipTotalQty, 0)}` : null}
          unit="台件"
          icon="pump"
          tone="aqua"
          sub={ov ? `当前在外借出 ${fmtN(ov.equipOutQty, 0)} 台/件` : undefined}
          onClick={() => setQs({ tab: 'flood' })}
        />
        <Stat
          k="在借未还流水"
          v={ov ? fmtN(ov.activeLoanCount, 0) : null}
          unit="笔"
          icon="box"
          tone={ov && ov.activeLoanCount > 0 ? 'orange' : 'green'}
          color={ov && ov.activeLoanCount > 0 ? '#d97706' : undefined}
          sub={ov ? `累计出动领用 ${fmtN(ov.loanTotal, 0)} 批次` : undefined}
          onClick={() => setQs({ tab: 'flood' })}
        />
        <Stat
          k="汛后复盘报告"
          v={ov ? fmtN(ov.reviewTotal, 0) : null}
          unit="份"
          icon="file"
          tone="purple"
          sub={ov ? `已归档 ${fmtN(ov.archivedReviews, 0)} 份` : undefined}
          onClick={() => setQs({ tab: 'review' })}
        />
      </div>

      <Tabs
        value={tab}
        onChange={next => setQs({ tab: next })}
        items={[
          { k: 'patrol', n: '管网外勤巡检与清疏留痕', icon: 'route', c: ov?.patrolTotal ? ov.patrolTotal : null },
          { k: 'flood', n: '防汛移动泵车与物资领还', icon: 'pump', c: ov?.activeLoanCount ? ov.activeLoanCount : null },
          { k: 'review', n: '汛后灾情自动复盘报告', icon: 'file', c: ov?.reviewTotal ? ov.reviewTotal : null },
        ]}
      />

      {tab === 'patrol' && (
        <PatrolTab plantId={plantId} plantMap={plantMap} onChanged={refreshAll} canEdit={canEdit} focusId={focusId} />
      )}
      {tab === 'flood' && (
        <FloodEquipTab plantId={plantId} plantMap={plantMap} onChanged={refreshAll} canEdit={canEdit} focusId={focusId} />
      )}
      {tab === 'review' && (
        <FloodReviewTab plantId={plantId} plantMap={plantMap} onChanged={refreshAll} canApprove={canApprove} focusId={focusId} />
      )}
    </>
  )
}

// ---------------------------------------------------------------- Tab 1：管网外勤巡检与清疏留痕

function TrackPreviewSvg({ points }) {
  if (!points.length) {
    return <div className="biz-muted" style={{ padding: '14px 0', fontSize: 12 }}>暂无经纬度轨迹点记录</div>
  }
  const coords = points
    .map((pt, idx) => ({
      idx: idx + 1,
      lng: Number(pt.lng),
      lat: Number(pt.lat),
      ts: pt.ts || pt.time || '',
      note: pt.note || pt.desc || '',
    }))
    .filter(pt => Number.isFinite(pt.lng) && Number.isFinite(pt.lat))

  if (!coords.length) {
    return <div className="biz-muted" style={{ padding: '14px 0', fontSize: 12 }}>轨迹点未包含有效 lng/lat 坐标</div>
  }

  const w = 520
  const h = 150
  const pad = 24
  const lngs = coords.map(c => c.lng)
  const lats = coords.map(c => c.lat)
  const minLng = Math.min(...lngs)
  const maxLng = Math.max(...lngs)
  const minLat = Math.min(...lats)
  const maxLat = Math.max(...lats)
  const dLng = maxLng - minLng
  const dLat = maxLat - minLat
  const spanLng = dLng > 0 ? dLng : 0.002
  const spanLat = dLat > 0 ? dLat : 0.002

  const projected = coords.map((c, i) => {
    const x = coords.length === 1 ? w / 2 : pad + ((c.lng - minLng) / spanLng) * (w - pad * 2)
    const y = coords.length === 1 ? h / 2 : h - pad - ((c.lat - minLat) / spanLat) * (h - pad * 2)
    return { ...c, x, y, isLast: i === coords.length - 1 }
  })
  const polyline = projected.map(p => `${p.x.toFixed(1)},${p.y.toFixed(1)}`).join(' ')

  return (
    <div style={{ background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: 10, padding: 10 }}>
      <svg viewBox={`0 0 ${w} ${h}`} style={{ width: '100%', height: 150, display: 'block' }}>
        <polyline
          points={polyline}
          fill="none"
          stroke="#1677ff"
          strokeWidth="2.5"
          strokeLinecap="round"
          strokeLinejoin="round"
          strokeDasharray="5 3"
        />
        {projected.map((p, i) => (
          <g key={p.idx}>
            <circle
              cx={p.x}
              cy={p.y}
              r={i === 0 || p.isLast ? 7 : 5}
              fill={i === 0 ? '#10b981' : p.isLast ? '#ef4444' : '#1677ff'}
              stroke="#fff"
              strokeWidth="2"
            />
            <text x={p.x} y={p.y - 10} textAnchor="middle" fontSize="10" fill="#334155" fontWeight="600">
              P{p.idx}{p.ts ? ` (${p.ts})` : ''}
            </text>
          </g>
        ))}
      </svg>
      <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 11, color: '#64748b', marginTop: 4 }}>
        <span>起点：{projected[0].lng.toFixed(4)}, {projected[0].lat.toFixed(4)}</span>
        <span>共 {projected.length} 个打卡轨迹点</span>
        <span>终点：{projected[projected.length - 1].lng.toFixed(4)}, {projected[projected.length - 1].lat.toFixed(4)}</span>
      </div>
    </div>
  )
}

function PatrolTab({ plantId, plantMap, onChanged, canEdit, focusId }) {
  const [patrolType, setPatrolType] = useState('')
  const [status, setStatus] = useState('')
  const [kw, setKw] = useState('')
  const [createOpen, setCreateOpen] = useState(false)
  const [detailRow, setDetailRow] = useState(null)
  const [run, busy] = useAct()

  const q = useLoad(
    () => biz.get('/t42-field/patrols', { plantId, patrolType, status, kw, size: 50 }),
    [plantId, patrolType, status, kw]
  )
  const rows = q.data?.list || []

  const totalDist = useMemo(() => rows.reduce((s, r) => s + toNum(r.distanceKm), 0), [rows])
  const totalDesilt = useMemo(() => rows.reduce((s, r) => s + toNum(r.desiltM3), 0), [rows])
  const pendingDefects = useMemo(
    () => rows.filter(r => toNum(r.defectFound) > 0 && !r.workOrderId).length,
    [rows]
  )

  const reloadBoth = () => {
    q.reload()
    onChanged()
  }

  const dispatchWO = row => {
    if (busy) return
    run(async () => {
      const res = await biz.post(`/t42-field/patrols/${row.id}/to-wo`, {})
      toast.ok(`已派发维修工单 ${res?.workOrder?.code || ''}`)
      if (detailRow && detailRow.id === row.id && res?.patrol) {
        setDetailRow(res.patrol)
      }
      reloadBoth()
      return res
    })
  }

  const completePatrol = row => {
    if (busy) return
    run(async () => {
      const updated = await biz.put(`/t42-field/patrols/${row.id}`, { status: 'completed' })
      if (detailRow && detailRow.id === row.id) {
        setDetailRow(updated)
      }
      reloadBoth()
      return updated
    }, '巡检作业已完工留痕')
  }

  return (
    <>
      <Card
        title="外勤巡检与清疏车轨迹留痕"
        sub="记录移动巡检/清疏作业轨迹、里程及清淤方量；发现异常可一键派发维修工单（零异常或已派单服务端 400 拦截）"
        icon="route"
        ext={canEdit ? <Btn kind="pri" icon="plus" onClick={() => setCreateOpen(true)}>登记巡检/清疏</Btn> : null}
      >
        <FilterBar right={
          <>
            <span className="biz-muted" style={{ fontSize: 12 }}>
              本页里程 <b>{fmtN(totalDist, 1)}</b> km · 清淤 <b>{fmtN(totalDesilt, 1)}</b> m³ · 待派异常 <b>{pendingDefects}</b> 单
            </span>
            <Btn sm icon="refresh" onClick={q.reload}>刷新</Btn>
          </>
        }>
          <Select
            value={patrolType}
            onChange={setPatrolType}
            all="全部作业类型"
            options={PATROL_TYPES.map(v => ({ v, n: v }))}
          />
          <Select
            value={status}
            onChange={setStatus}
            all="全部状态"
            options={[
              { v: 'in_progress', n: '作业中' },
              { v: 'completed', n: '已完工' },
              { v: 'dispatched', n: '已派修工单' },
            ]}
          />
          <Search value={kw} onChange={setKw} placeholder="单号/班组/车牌/片区" />
        </FilterBar>

        {q.error && !q.data && <div className="biz-alert biz-err">加载巡检留痕失败：{q.error}</div>}

        <Table
          loading={q.loading}
          rows={sortFocusTop(rows, focusId)}
          rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
          onRow={r => setDetailRow(r)}
          empty="暂无外勤巡检清疏记录，可点击右上角「登记巡检/清疏」"
          columns={[
            { k: 'patrolCode', t: '巡检单号', w: 190, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.patrolCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
            { k: 'plantId', t: '所属厂站', w: 110, r: r => plantMap[String(r.plantId)] || `厂站 #${r.plantId}` },
            { k: 'teamName', t: '班组 / 车牌', w: 150, r: r => <div><b>{r.teamName}</b><div className="biz-muted" style={{ fontSize: 11 }}>{r.vehiclePlate || '步行巡检'} · {r.operator}</div></div> },
            { k: 'patrolType', t: '作业类型', w: 96, r: r => <Tag c="blue">{r.patrolType}</Tag> },
            { k: 'zoneName', t: '作业片区 / 管段' },
            { k: 'distanceKm', t: '里程 km', w: 88, num: true, r: r => fmtN(r.distanceKm, 2) },
            { k: 'desiltM3', t: '清淤 m³', w: 88, num: true, r: r => fmtN(r.desiltM3, 2) },
            {
              k: 'defectFound',
              t: '发现异常',
              w: 84,
              num: true,
              r: r => toNum(r.defectFound) > 0 ? <Tag c="red">{r.defectFound} 处</Tag> : <Tag c="gray">0</Tag>,
            },
            {
              k: 'workOrderCode',
              t: '关联维修工单',
              w: 130,
              r: r => r.workOrderCode ? <Tag c="green">{r.workOrderCode}</Tag> : <span className="biz-muted">--</span>,
            },
            {
              k: 'status',
              t: '状态',
              w: 100,
              r: r => {
                const st = PATROL_STATUS[r.status] || ['gray', r.status]
                return <Tag c={st[0]} dot>{st[1]}</Tag>
              },
            },
            {
              k: 'op',
              t: '操作',
              w: 210,
              r: r => (
                <span style={{ display: 'inline-flex', gap: 6 }} onClick={e => e.stopPropagation()}>
                  <Btn sm icon="eye" onClick={() => setDetailRow(r)}>轨迹</Btn>
                  {canEdit && r.status === 'in_progress' && (
                    <Btn sm kind="soft" loading={busy} onClick={() => completePatrol(r)}>完工</Btn>
                  )}
                  {canEdit && !r.workOrderId && (
                    <Btn
                      sm
                      kind={toNum(r.defectFound) > 0 ? 'pri' : 'soft'}
                      loading={busy}
                      onClick={() => dispatchWO(r)}
                      title={toNum(r.defectFound) > 0 ? '一键创建维修工单' : '未发现异常不可派修'}
                    >
                      派修工单
                    </Btn>
                  )}
                </span>
              ),
            },
          ]}
        />
      </Card>

      {createOpen && (
        <CreatePatrolModal
          defaultPlantId={plantId}
          onClose={() => setCreateOpen(false)}
          onDone={() => {
            setCreateOpen(false)
            reloadBoth()
          }}
        />
      )}

      {detailRow && (
        <PatrolDrawer
          row={detailRow}
          plantName={plantMap[String(detailRow.plantId)] || `厂站 #${detailRow.plantId}`}
          busy={busy}
          canEdit={canEdit}
          onClose={() => setDetailRow(null)}
          onComplete={() => completePatrol(detailRow)}
          onDispatch={() => dispatchWO(detailRow)}
        />
      )}
    </>
  )
}

function CreatePatrolModal({ defaultPlantId, onClose, onDone }) {
  const plants = usePlants()
  const [form, setForm] = useState({
    plantId: defaultPlantId || (plants[0] ? String(plants[0].id) : ''),
    teamName: '',
    patrolType: '淤泥清疏',
    vehiclePlate: '',
    zoneName: '',
    distanceKm: '4.5',
    desiltM3: '12.0',
    defectFound: '1',
    operator: '',
    status: 'completed',
    trackJson: SAMPLE_TRACK,
    summary: '',
  })
  const [errMsg, setErrMsg] = useState('')
  const [run, busy] = useAct()
  const set = (k, v) => setForm(s => ({ ...s, [k]: v }))

  const submit = () => {
    setErrMsg('')
    run(async () => {
      const pid = form.plantId ? Number(form.plantId) : (plants[0] ? plants[0].id : 0)
      const res = await biz.post('/t42-field/patrols', {
        plantId: pid,
        teamName: form.teamName.trim(),
        patrolType: form.patrolType,
        vehiclePlate: form.vehiclePlate.trim(),
        zoneName: form.zoneName.trim(),
        distanceKm: toNum(form.distanceKm),
        desiltM3: toNum(form.desiltM3),
        defectFound: Math.trunc(toNum(form.defectFound)),
        operator: form.operator.trim(),
        status: form.status,
        trackJson: form.trackJson.trim(),
        summary: form.summary.trim(),
      })
      onDone(res)
      return res
    }, '外勤巡检清疏记录已登记').catch(e => {
      setErrMsg(e.message)
    })
  }

  return (
    <Modal
      title="登记外勤巡检与清疏轨迹"
      onClose={onClose}
      width={660}
      dirty
      footer={
        <>
          <Btn onClick={onClose}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submit}>保存留痕</Btn>
        </>
      }
    >
      {errMsg && <div className="biz-alert biz-err" style={{ marginBottom: 10 }}>{errMsg}</div>}
      <div className="biz-form">
        <Field label="所属厂站 / 片区" req>
          <PlantSelect value={form.plantId} onChange={v => set('plantId', v)} all={false} plants={plants} />
        </Field>
        <Field label="作业类型" req>
          <Select value={form.patrolType} onChange={v => set('patrolType', v)} options={PATROL_TYPES.map(v => ({ v, n: v }))} />
        </Field>
        <Field label="作业班组" req>
          <Input value={form.teamName} onChange={v => set('teamName', v)} placeholder="如：姑苏清疏一队" />
        </Field>
        <Field label="清疏/巡检车牌">
          <Input value={form.vehiclePlate} onChange={v => set('vehiclePlate', v)} placeholder="如：苏E·8821D" />
        </Field>
        <Field label="作业片区 / 管段" req full>
          <Input value={form.zoneName} onChange={v => set('zoneName', v)} placeholder="如：护城河西线 DN800 雨水主干管" />
        </Field>
        <Field label="巡检里程 (km)">
          <Input type="number" step="0.1" value={form.distanceKm} onChange={v => set('distanceKm', v)} />
        </Field>
        <Field label="清淤方量 (m³)">
          <Input type="number" step="0.1" value={form.desiltM3} onChange={v => set('desiltM3', v)} />
        </Field>
        <Field label="发现异常数">
          <Input type="number" min="0" value={form.defectFound} onChange={v => set('defectFound', v)} />
        </Field>
        <Field label="作业人员">
          <Input value={form.operator} onChange={v => set('operator', v)} placeholder="留空取当前登录人" />
        </Field>
        <Field label="作业状态">
          <Select
            value={form.status}
            onChange={v => set('status', v)}
            options={[{ v: 'completed', n: '已完工' }, { v: 'in_progress', n: '作业中' }]}
          />
        </Field>
        <Field
          label="轨迹坐标数组 (JSON)"
          full
          hint="支持经纬度 lng/lat 与时间戳 ts、现场备注 note"
        >
          <div style={{ marginBottom: 6 }}>
            <Btn sm kind="soft" onClick={() => set('trackJson', SAMPLE_TRACK)}>填入标准轨迹模板</Btn>
          </div>
          <Area rows={4} value={form.trackJson} onChange={v => set('trackJson', v)} style={{ fontFamily: 'monospace', fontSize: 12 }} />
        </Field>
        <Field label="现场情况摘要" full>
          <Area rows={2} value={form.summary} onChange={v => set('summary', v)} placeholder="记录清淤成效、堵塞位置及需派修隐患描述" />
        </Field>
      </div>
    </Modal>
  )
}

function PatrolDrawer({ row, plantName, busy, canEdit, onClose, onComplete, onDispatch }) {
  const points = useMemo(() => parseTrackPoints(row.trackJson), [row.trackJson])
  const st = PATROL_STATUS[row.status] || ['gray', row.status]

  return (
    <Drawer
      title={`轨迹留痕详情 · ${row.patrolCode}`}
      sub={`${plantName} · ${row.teamName}（${row.vehiclePlate || '步行'}）`}
      onClose={onClose}
      width={620}
      footer={
        <>
          <Btn onClick={onClose}>关闭</Btn>
          {canEdit && row.status === 'in_progress' && (
            <Btn kind="soft" loading={busy} onClick={onComplete}>标记完工</Btn>
          )}
          {canEdit && !row.workOrderId && (
            <Btn kind="pri" loading={busy} onClick={onDispatch}>
              {toNum(row.defectFound) > 0 ? '异常一键派修工单' : '尝试派修（无异常将拦截）'}
            </Btn>
          )}
        </>
      }
    >
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 10, marginBottom: 14 }}>
        <Stat k="状态" v={st[1]} />
        <Stat k="巡检里程" v={fmtN(row.distanceKm, 2)} unit="km" />
        <Stat k="清淤方量" v={fmtN(row.desiltM3, 2)} unit="m³" />
        <Stat k="发现异常" v={fmtN(row.defectFound, 0)} unit="处" color={toNum(row.defectFound) > 0 ? '#dc2626' : undefined} />
      </div>

      <div style={{ marginBottom: 14, padding: 12, borderRadius: 8, border: '1px solid #e2e8f0', background: '#fff' }}>
        <div style={{ fontSize: 13, fontWeight: 600, marginBottom: 6 }}>作业基本信息</div>
        <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 8, fontSize: 13 }}>
          <div><span className="biz-muted">作业片区：</span>{row.zoneName}</div>
          <div><span className="biz-muted">作业类型：</span>{row.patrolType}</div>
          <div><span className="biz-muted">带队人员：</span>{row.operator || '--'}</div>
          <div><span className="biz-muted">关联工单：</span>{row.workOrderCode ? <Tag c="green">{row.workOrderCode}</Tag> : '未派修'}</div>
          <div><span className="biz-muted">开始时间：</span>{fmtT(row.startedAt)}</div>
          <div><span className="biz-muted">完工时间：</span>{fmtT(row.endedAt)}</div>
        </div>
        {row.summary && (
          <div style={{ marginTop: 8, paddingTop: 8, borderTop: '1px dashed #e2e8f0', fontSize: 13 }}>
            <span className="biz-muted">现场摘要：</span>{row.summary}
          </div>
        )}
      </div>

      <div style={{ fontSize: 13, fontWeight: 600, marginBottom: 8 }}>外勤轨迹路径示意图与节点明细</div>
      <TrackPreviewSvg points={points} />

      {points.length > 0 && (
        <div style={{ marginTop: 12 }}>
          <Table
            rows={points.map((pt, i) => ({
              id: i + 1,
              seq: `P${i + 1}`,
              coord: `${pt.lng ?? '--'}, ${pt.lat ?? '--'}`,
              ts: pt.ts || pt.time || '--',
              note: pt.note || pt.desc || '--',
            }))}
            columns={[
              { k: 'seq', t: '点位', w: 60 },
              { k: 'ts', t: '时刻', w: 90 },
              { k: 'coord', t: '经纬度坐标', w: 170 },
              { k: 'note', t: '轨迹留痕备注' },
            ]}
          />
        </div>
      )}
    </Drawer>
  )
}

// ---------------------------------------------------------------- Tab 2：防汛移动泵车与物资领还

function FloodEquipTab({ plantId, plantMap, onChanged, canEdit, focusId }) {
  const [catFilter, setCatFilter] = useState('')
  const [loanStatus, setLoanStatus] = useState('')
  const [kw, setKw] = useState('')
  const [createAssetOpen, setCreateAssetOpen] = useState(false)
  const [borrowAsset, setBorrowAsset] = useState(null)
  const [returnLoan, setReturnLoan] = useState(null)
  const [run, busy] = useAct()

  const assetsQ = useLoad(
    () => biz.get('/t42-field/assets', { plantId, category: catFilter, kw, size: 50 }),
    [plantId, catFilter, kw]
  )
  const loansQ = useLoad(
    () => biz.get('/t42-field/loans', { plantId, status: loanStatus, kw, size: 50 }),
    [plantId, loanStatus, kw]
  )

  const assets = assetsQ.data?.list || []
  const loans = loansQ.data?.list || []

  const reloadAll = () => {
    assetsQ.reload()
    loansQ.reload()
    onChanged()
  }

  const chartOption = useMemo(() => {
    if (!assets.length) return null
    const names = assets.map(a => a.equipName.length > 10 ? a.equipName.slice(0, 10) + '…' : a.equipName)
    return {
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      legend: { data: ['在库可用数量', '已借出在途数量'] },
      grid: { left: 48, right: 20, top: 34, bottom: 38 },
      xAxis: { type: 'category', data: names, axisLabel: { interval: 0, rotate: assets.length > 4 ? 14 : 0 } },
      yAxis: { type: 'value', name: '台 / 件' },
      series: [
        {
          name: '在库可用数量',
          type: 'bar',
          stack: 'qty',
          barMaxWidth: 36,
          itemStyle: { color: '#10b981', borderRadius: [0, 0, 0, 0] },
          data: assets.map(a => toNum(a.availQty)),
        },
        {
          name: '已借出在途数量',
          type: 'bar',
          stack: 'qty',
          barMaxWidth: 36,
          itemStyle: { color: '#f59e0b', borderRadius: [4, 4, 0, 0] },
          data: assets.map(a => Math.max(0, toNum(a.totalQty) - toNum(a.availQty))),
        },
      ],
    }
  }, [assets])

  const toggleMaint = row => {
    const nextStatus = row.status === 'maint' ? 'standby' : 'maint'
    run(
      () => biz.put(`/t42-field/assets/${row.id}`, { status: nextStatus }),
      nextStatus === 'maint' ? '已置为检修维护状态' : '已恢复在库待命状态'
    ).then(ok => {
      if (ok) reloadAll()
    })
  }

  return (
    <>
      <Card
        title="防汛移动装备与物资库存可视化"
        sub="实时呈现移动泵车、发电照明车、挡水板等装备可用与在借分布"
        icon="chart"
        ext={canEdit ? <Btn kind="pri" icon="plus" onClick={() => setCreateAssetOpen(true)}>新增防汛装备</Btn> : null}
      >
        <BizChart option={chartOption} height={240} />
      </Card>

      <Card
        title="防汛移动泵车与应急物资台账"
        sub="点击「领用出库」在单个数据库事务内校验可用库存并原子扣减；库存不足服务端直接返回 400 拦截"
        icon="pump"
        style={{ marginTop: 14 }}
      >
        <FilterBar right={<Btn sm icon="refresh" onClick={reloadAll}>刷新台账</Btn>}>
          <Select
            value={catFilter}
            onChange={setCatFilter}
            all="全部类别"
            options={EQUIP_CATS.map(v => ({ v, n: v }))}
          />
          <Search value={kw} onChange={setKw} placeholder="编码/装备名称/库房点位" />
        </FilterBar>

        {assetsQ.error && !assetsQ.data && <div className="biz-alert biz-err">加载装备台账失败：{assetsQ.error}</div>}

        <Table
          loading={assetsQ.loading}
          rows={sortFocusTop(assets, focusId)}
          rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
          empty="暂无防汛移动装备台账"
          columns={[
            { k: 'assetCode', t: '资产编码', w: 180, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.assetCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
            { k: 'equipName', t: '装备 / 物资名称', r: r => <div><b>{r.equipName}</b><div className="biz-muted" style={{ fontSize: 11 }}>{r.specModel || '--'}</div></div> },
            { k: 'category', t: '类别', w: 100, r: r => <Tag c="blue">{r.category}</Tag> },
            {
              k: 'availQty',
              t: '可用 / 总数（可视化占用）',
              w: 220,
              r: r => {
                const total = Math.max(1, toNum(r.totalQty))
                const avail = toNum(r.availQty)
                const out = Math.max(0, total - avail)
                const pct = Math.min(100, Math.round((avail / total) * 100))
                const barColor = avail <= 0 ? '#ef4444' : avail < total ? '#f59e0b' : '#10b981'
                return (
                  <div>
                    <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12, marginBottom: 3 }}>
                      <span>可用 <b style={{ color: barColor }}>{avail}</b> / {r.totalQty} {r.unit}</span>
                      <span className="biz-muted">已借 {out}</span>
                    </div>
                    <div style={{ height: 6, background: '#e2e8f0', borderRadius: 4, overflow: 'hidden' }}>
                      <div style={{ width: `${pct}%`, height: '100%', background: barColor, transition: 'width .2s' }} />
                    </div>
                  </div>
                )
              },
            },
            { k: 'depotLocation', t: '存放库房 / 车位', w: 180 },
            {
              k: 'status',
              t: '状态',
              w: 100,
              r: r => {
                const st = ASSET_STATUS[r.status] || ['gray', r.status]
                return <Tag c={st[0]} dot>{st[1]}</Tag>
              },
            },
            {
              k: 'op',
              t: '操作',
              w: 170,
              r: r => canEdit ? (
                <span style={{ display: 'inline-flex', gap: 6 }}>
                  <Btn sm kind="pri" onClick={() => setBorrowAsset(r)}>一键领用</Btn>
                  <Btn sm kind="soft" loading={busy} onClick={() => toggleMaint(r)}>
                    {r.status === 'maint' ? '恢复待命' : '转检修'}
                  </Btn>
                </span>
              ) : <span className="biz-muted">只读</span>,
            },
          ]}
        />
      </Card>

      <Card
        title="防汛装备领用与归还流水"
        sub="支持部分归还与全额结清；超待还数量或对已结清流水重复归还，服务端均返回 400 硬拦截"
        icon="box"
        style={{ marginTop: 14 }}
      >
        <FilterBar right={<Btn sm icon="refresh" onClick={loansQ.reload}>刷新流水</Btn>}>
          <Select
            value={loanStatus}
            onChange={setLoanStatus}
            all="全部流水状态"
            options={[
              { v: 'borrowed', n: '借出中' },
              { v: 'partial_returned', n: '部分归还' },
              { v: 'returned', n: '已全额归还' },
            ]}
          />
        </FilterBar>

        {loansQ.error && !loansQ.data && <div className="biz-alert biz-err">加载领还流水失败：{loansQ.error}</div>}

        <Table
          loading={loansQ.loading}
          rows={sortFocusTop(loans, focusId)}
          rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
          empty="暂无防汛装备领用与归还流水"
          columns={[
            { k: 'loanCode', t: '领用单号', w: 180, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.loanCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
            { k: 'assetName', t: '装备 / 物资名称', w: 190 },
            { k: 'eventName', t: '汛情场次' },
            {
              k: 'borrowedQty',
              t: '借 / 还 / 待还',
              w: 130,
              num: true,
              r: r => {
                const rem = Math.max(0, toNum(r.borrowedQty) - toNum(r.returnedQty))
                return (
                  <span>
                    <b>{r.borrowedQty}</b> / {r.returnedQty} / <b style={{ color: rem > 0 ? '#dc2626' : '#10b981' }}>{rem}</b>
                  </span>
                )
              },
            },
            { k: 'borrower', t: '领用人 / 电话', w: 150, r: r => <div>{r.borrower}<div className="biz-muted" style={{ fontSize: 11 }}>{r.borrowerPhone || '--'}</div></div> },
            { k: 'targetSpot', t: '布防抢险点位', w: 160 },
            { k: 'borrowedAt', t: '领用时间', w: 135, r: r => fmtT(r.borrowedAt) },
            {
              k: 'status',
              t: '状态',
              w: 105,
              r: r => {
                const st = LOAN_STATUS[r.status] || ['gray', r.status]
                return <Tag c={st[0]} dot>{st[1]}</Tag>
              },
            },
            {
              k: 'op',
              t: '操作',
              w: 110,
              r: r => canEdit ? (
                <Btn
                  sm
                  kind={r.status === 'returned' ? 'soft' : 'ok'}
                  onClick={() => setReturnLoan(r)}
                >
                  {r.status === 'returned' ? '归还核验' : '办理归还'}
                </Btn>
              ) : <span className="biz-muted">只读</span>,
            },
          ]}
        />
      </Card>

      {createAssetOpen && (
        <CreateAssetModal
          defaultPlantId={plantId}
          onClose={() => setCreateAssetOpen(false)}
          onDone={() => {
            setCreateAssetOpen(false)
            reloadAll()
          }}
        />
      )}

      {borrowAsset && (
        <BorrowModal
          asset={borrowAsset}
          plantName={plantMap[String(borrowAsset.plantId)] || `厂站 #${borrowAsset.plantId}`}
          onClose={() => setBorrowAsset(null)}
          onDone={() => {
            setBorrowAsset(null)
            reloadAll()
          }}
        />
      )}

      {returnLoan && (
        <ReturnModal
          loan={returnLoan}
          onClose={() => setReturnLoan(null)}
          onDone={() => {
            setReturnLoan(null)
            reloadAll()
          }}
        />
      )}
    </>
  )
}

function CreateAssetModal({ defaultPlantId, onClose, onDone }) {
  const plants = usePlants()
  const [form, setForm] = useState({
    plantId: defaultPlantId || (plants[0] ? String(plants[0].id) : ''),
    equipName: '',
    category: '移动泵车',
    specModel: '',
    totalQty: '2',
    unit: '台',
    depotLocation: '',
  })
  const [errMsg, setErrMsg] = useState('')
  const [run, busy] = useAct()
  const set = (k, v) => setForm(s => ({ ...s, [k]: v }))

  const submit = () => {
    setErrMsg('')
    run(async () => {
      const pid = form.plantId ? Number(form.plantId) : (plants[0] ? plants[0].id : 0)
      const res = await biz.post('/t42-field/assets', {
        plantId: pid,
        equipName: form.equipName.trim(),
        category: form.category,
        specModel: form.specModel.trim(),
        totalQty: Math.trunc(toNum(form.totalQty)),
        unit: form.unit.trim() || '台',
        depotLocation: form.depotLocation.trim(),
      })
      onDone(res)
      return res
    }, '防汛装备已入账').catch(e => {
      setErrMsg(e.message)
    })
  }

  return (
    <Modal
      title="新增防汛移动装备与物资台账"
      onClose={onClose}
      width={560}
      dirty
      footer={
        <>
          <Btn onClick={onClose}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submit}>保存入账</Btn>
        </>
      }
    >
      {errMsg && <div className="biz-alert biz-err" style={{ marginBottom: 10 }}>{errMsg}</div>}
      <div className="biz-form">
        <Field label="管理厂站" req>
          <PlantSelect value={form.plantId} onChange={v => set('plantId', v)} all={false} plants={plants} />
        </Field>
        <Field label="装备类别" req>
          <Select value={form.category} onChange={v => set('category', v)} options={EQUIP_CATS.map(v => ({ v, n: v }))} />
        </Field>
        <Field label="装备 / 物资名称" req full>
          <Input value={form.equipName} onChange={v => set('equipName', v)} placeholder="如：龙吸水大流量移动泵车 (4000m³/h)" />
        </Field>
        <Field label="规格型号">
          <Input value={form.specModel} onChange={v => set('specModel', v)} placeholder="如：4000m³/h · 扬程15m" />
        </Field>
        <Field label="配备总数" req>
          <Input type="number" min="1" value={form.totalQty} onChange={v => set('totalQty', v)} />
        </Field>
        <Field label="计量单位">
          <Input value={form.unit} onChange={v => set('unit', v)} placeholder="台 / 辆 / 块 / 袋" />
        </Field>
        <Field label="存放库房 / 备勤点位" full>
          <Input value={form.depotLocation} onChange={v => set('depotLocation', v)} placeholder="如：城西防汛总库 3 号车位" />
        </Field>
      </div>
    </Modal>
  )
}

function BorrowModal({ asset, plantName, onClose, onDone }) {
  const [form, setForm] = useState({
    qty: '1',
    eventName: '强降雨应急防汛排涝',
    borrower: '',
    borrowerPhone: '',
    targetSpot: '',
    dispatchNote: '',
  })
  const [errMsg, setErrMsg] = useState('')
  const [busy, setBusy] = useState(false)
  const set = (k, v) => setForm(s => ({ ...s, [k]: v }))

  const submit = async () => {
    if (busy) return
    setErrMsg('')
    setBusy(true)
    try {
      const res = await biz.post('/t42-field/loans', {
        assetId: asset.id,
        qty: Math.trunc(toNum(form.qty)),
        eventName: form.eventName.trim(),
        borrower: form.borrower.trim(),
        borrowerPhone: form.borrowerPhone.trim(),
        targetSpot: form.targetSpot.trim(),
        dispatchNote: form.dispatchNote.trim(),
      })
      toast.ok('防汛装备领用出库成功，库存已原子扣减')
      onDone(res)
    } catch (e) {
      setErrMsg(e.message)
      toast.err(e.message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <Modal
      title={`防汛物资领用出库 · ${asset.equipName}`}
      onClose={onClose}
      width={560}
      dirty
      footer={
        <>
          <Btn onClick={onClose}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submit}>确认领用出库</Btn>
        </>
      }
    >
      <div className="biz-alert" style={{ marginBottom: 12 }}>
        <span>
          所属：{plantName} · 当前可用库存：<b>{asset.availQty}</b> / {asset.totalQty} {asset.unit}（若请求超出可用量，服务端将返回 HTTP 400 拦截）
        </span>
      </div>
      {errMsg && <div className="biz-alert biz-err" style={{ marginBottom: 12 }}>出库被拦截：{errMsg}</div>}

      <div className="biz-form">
        <Field label={`领用数量 (${asset.unit})`} req>
          <Input type="number" min="1" value={form.qty} onChange={v => set('qty', v)} />
        </Field>
        <Field label="汛情场次名称" req>
          <Input value={form.eventName} onChange={v => set('eventName', v)} />
        </Field>
        <Field label="领用人" req>
          <Input value={form.borrower} onChange={v => set('borrower', v)} placeholder="如：陈强（抢险一队）" />
        </Field>
        <Field label="联系电话">
          <Input value={form.borrowerPhone} onChange={v => set('borrowerPhone', v)} placeholder="138..." />
        </Field>
        <Field label="布防 / 抢险点位" req full>
          <Input value={form.targetSpot} onChange={v => set('targetSpot', v)} placeholder="如：桐泾路下穿立交积水点" />
        </Field>
        <Field label="调度出库说明" full>
          <Area rows={2} value={form.dispatchNote} onChange={v => set('dispatchNote', v)} placeholder="调度指令摘要或使用注意事项" />
        </Field>
      </div>
    </Modal>
  )
}

function ReturnModal({ loan, onClose, onDone }) {
  const remaining = Math.max(0, toNum(loan.borrowedQty) - toNum(loan.returnedQty))
  const [returnQty, setReturnQty] = useState(String(remaining > 0 ? remaining : 1))
  const [returnNote, setReturnNote] = useState('')
  const [errMsg, setErrMsg] = useState('')
  const [busy, setBusy] = useState(false)

  const submit = async () => {
    if (busy) return
    setErrMsg('')
    setBusy(true)
    try {
      const res = await biz.post(`/t42-field/loans/${loan.id}/return`, {
        returnQty: Math.trunc(toNum(returnQty)),
        returnNote: returnNote.trim(),
      })
      toast.ok('装备归还入库成功，可用库存已原子回补')
      onDone(res)
    } catch (e) {
      setErrMsg(e.message)
      toast.err(e.message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <Modal
      title={`防汛装备归还入库 · ${loan.loanCode}`}
      onClose={onClose}
      width={520}
      dirty
      footer={
        <>
          <Btn onClick={onClose}>取消</Btn>
          <Btn kind="ok" loading={busy} onClick={submit}>确认归还入库</Btn>
        </>
      }
    >
      <div className="biz-alert" style={{ marginBottom: 12 }}>
        <div>装备：<b>{loan.assetName}</b> · 领用人：{loan.borrower}</div>
        <div>已借出 <b>{loan.borrowedQty}</b> · 已归还 <b>{loan.returnedQty}</b> · 剩余待还 <b style={{ color: '#dc2626' }}>{remaining}</b></div>
      </div>
      {errMsg && <div className="biz-alert biz-err" style={{ marginBottom: 12 }}>归还被拦截：{errMsg}</div>}

      <div className="biz-form">
        <Field label="本次归还数量" req full>
          <div style={{ display: 'flex', gap: 8 }}>
            <Input type="number" min="1" value={returnQty} onChange={setReturnQty} />
            {remaining > 0 && (
              <Btn sm kind="soft" onClick={() => setReturnQty(String(remaining))}>全部归还 ({remaining})</Btn>
            )}
          </div>
        </Field>
        <Field label="归还验收备注" full>
          <Area rows={2} value={returnNote} onChange={setReturnNote} placeholder="说明设备运转完好度、燃油补充或消杀入库情况" />
        </Field>
      </div>
    </Modal>
  )
}

// ---------------------------------------------------------------- Tab 3：汛后灾情自动复盘报告

function FloodReviewTab({ plantId, plantMap, onChanged, canApprove, focusId }) {
  const plants = usePlants()
  const nowDate = useMemo(() => new Date(), [])
  const [genForm, setGenForm] = useState(() => {
    const end = new Date(nowDate.getTime())
    const start = new Date(nowDate.getTime() - 72 * 3600 * 1000)
    return {
      plantId: plantId || '',
      eventName: '强降雨防汛应急联合复盘',
      windowStart: fmtLocalInput(start),
      windowEnd: fmtLocalInput(end),
      maxRainMm: '86.5',
    }
  })
  const [statusFilter, setStatusFilter] = useState('')
  const [kw, setKw] = useState('')
  const [selectedReview, setSelectedReview] = useState(null)
  const [run, busy] = useAct()

  const q = useLoad(
    () => biz.get('/t42-field/reviews', { plantId, status: statusFilter, kw, size: 50 }),
    [plantId, statusFilter, kw]
  )
  const rows = q.data?.list || []

  const setPresetWindow = hours => {
    const end = new Date()
    const start = new Date(end.getTime() - hours * 3600 * 1000)
    setGenForm(s => ({
      ...s,
      windowStart: fmtLocalInput(start),
      windowEnd: fmtLocalInput(end),
    }))
  }

  const generateReport = () => {
    run(async () => {
      const pid = genForm.plantId ? Number(genForm.plantId) : (plantId ? Number(plantId) : 0)
      const res = await biz.post('/t42-field/reviews/generate', {
        plantId: pid,
        eventName: genForm.eventName.trim(),
        windowStart: genForm.windowStart,
        windowEnd: genForm.windowEnd,
        maxRainMm: toNum(genForm.maxRainMm),
      })
      q.reload()
      onChanged()
      setSelectedReview(res)
      return res
    }, '汛后灾情自动复盘报告已生成')
  }

  return (
    <>
      <Card
        title="汛后多源数据自动聚合复盘生成器"
        sub="严格按所选起止时间窗真实查询防汛泵车出动、抢险维修工单闭环率、告警、水利调度令及山洪叫应数据"
        icon="spark"
      >
        <div className="biz-form" style={{ marginBottom: 10 }}>
          <Field label="统计范围（厂站）">
            <PlantSelect
              value={genForm.plantId !== '' ? genForm.plantId : plantId}
              onChange={v => setGenForm(s => ({ ...s, plantId: v }))}
              all="全部管辖厂站"
              plants={plants}
            />
          </Field>
          <Field label="汛情场次名称" req>
            <Input value={genForm.eventName} onChange={v => setGenForm(s => ({ ...s, eventName: v }))} placeholder="如：7·15台风暴雨防汛复盘" />
          </Field>
          <Field label="复盘开始时间" req>
            <Input type="datetime-local" value={genForm.windowStart} onChange={v => setGenForm(s => ({ ...s, windowStart: v }))} />
          </Field>
          <Field label="复盘结束时间" req>
            <Input type="datetime-local" value={genForm.windowEnd} onChange={v => setGenForm(s => ({ ...s, windowEnd: v }))} />
          </Field>
          <Field label="过程最大雨量 (mm)">
            <Input type="number" step="0.1" min="0" value={genForm.maxRainMm} onChange={v => setGenForm(s => ({ ...s, maxRainMm: v }))} />
          </Field>
          <Field label="快捷时间窗">
            <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
              <Btn sm kind="soft" onClick={() => setPresetWindow(24)}>近 24 小时</Btn>
              <Btn sm kind="soft" onClick={() => setPresetWindow(72)}>近 3 天</Btn>
              <Btn sm kind="soft" onClick={() => setPresetWindow(168)}>近 7 天</Btn>
              {canApprove && <Btn kind="pri" icon="spark" loading={busy} onClick={generateReport}>一键聚合生成复盘报告</Btn>}
            </div>
          </Field>
        </div>
      </Card>

      <Card
        title="汛后灾情复盘报告台账"
        sub="点击任意复盘报告查看多源聚合柱状图、客观复盘结论与整改归档"
        icon="file"
        style={{ marginTop: 14 }}
      >
        <FilterBar right={<Btn sm icon="refresh" onClick={q.reload}>刷新列表</Btn>}>
          <Select
            value={statusFilter}
            onChange={setStatusFilter}
            all="全部状态"
            options={[{ v: 'draft', n: '草稿待审阅' }, { v: 'archived', n: '已归档' }]}
          />
          <Search value={kw} onChange={setKw} placeholder="报告编号/汛情场次/结论关键字" />
        </FilterBar>

        {q.error && !q.data && <div className="biz-alert biz-err">加载复盘报告失败：{q.error}</div>}

        <Table
          loading={q.loading}
          rows={sortFocusTop(rows, focusId)}
          rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
          onRow={r => setSelectedReview(r)}
          empty="暂无汛后复盘报告，请在上方设定时间窗一键聚合生成"
          columns={[
            { k: 'reviewCode', t: '报告编号', w: 185, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.reviewCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
            { k: 'eventName', t: '汛情场次名称', r: r => <div><b>{r.eventName}</b><div className="biz-muted" style={{ fontSize: 11 }}>{r.plantId ? (plantMap[String(r.plantId)] || `厂站 #${r.plantId}`) : '全网范围'}</div></div> },
            { k: 'windowStart', t: '复盘时间窗', w: 220, r: r => <span style={{ fontSize: 12 }}>{fmtT(r.windowStart)} ~ {fmtT(r.windowEnd)}</span> },
            { k: 'maxRainMm', t: '最大雨量 mm', w: 96, num: true, r: r => fmtN(r.maxRainMm, 1) },
            { k: 'pumpDispatchCnt', t: '泵车出动', w: 80, num: true, r: r => fmtN(r.pumpDispatchCnt, 0) },
            { k: 'hydroOrderCnt', t: '调度令', w: 72, num: true, r: r => fmtN(r.hydroOrderCnt, 0) },
            { k: 'mountainAlertCnt', t: '叫应单', w: 72, num: true, r: r => fmtN(r.mountainAlertCnt, 0) },
            { k: 'workOrderTotal', t: '抢险工单 / 闭环率', w: 130, num: true, r: r => `${fmtN(r.workOrderTotal, 0)} 宗 (${fmtN(r.closedOrderRate, 1)}%)` },
            {
              k: 'status',
              t: '状态',
              w: 100,
              r: r => {
                const st = REVIEW_STATUS[r.status] || ['gray', r.status]
                return <Tag c={st[0]} dot>{st[1]}</Tag>
              },
            },
            {
              k: 'op',
              t: '操作',
              w: 96,
              r: r => <Btn sm icon="eye" onClick={e => { e.stopPropagation(); setSelectedReview(r) }}>审阅</Btn>,
            },
          ]}
        />
      </Card>

      {selectedReview && (
        <ReviewDrawer
          review={selectedReview}
          plantName={selectedReview.plantId ? (plantMap[String(selectedReview.plantId)] || `厂站 #${selectedReview.plantId}`) : '全网管辖范围'}
          canApprove={canApprove}
          onClose={() => setSelectedReview(null)}
          onSaved={updated => {
            setSelectedReview(updated)
            q.reload()
            onChanged()
          }}
        />
      )}
    </>
  )
}

function ReviewDrawer({ review, plantName, canApprove, onClose, onSaved }) {
  const [lessons, setLessons] = useState(review.lessonsSummary || '')
  const [actions, setActions] = useState(review.recommendActions || '')
  const [run, busy] = useAct()
  const archived = review.status === 'archived'
  const readOnly = archived || !canApprove

  const chartOption = useMemo(() => ({
    tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    grid: { left: 46, right: 20, top: 24, bottom: 28 },
    xAxis: { type: 'category', data: ['泵车出动', '防洪调度令', '山洪叫应', '监测告警', '抢险工单'] },
    yAxis: { type: 'value', name: '数量' },
    series: [
      {
        name: '聚合统计数',
        type: 'bar',
        barMaxWidth: 40,
        data: [
          toNum(review.pumpDispatchCnt),
          toNum(review.hydroOrderCnt),
          toNum(review.mountainAlertCnt),
          toNum(review.alarmTotal),
          toNum(review.workOrderTotal),
        ],
      },
    ],
  }), [review])

  const saveReview = nextStatus => {
    run(async () => {
      const updated = await biz.put(`/t42-field/reviews/${review.id}`, {
        lessonsSummary: lessons,
        recommendActions: actions,
        ...(nextStatus ? { status: nextStatus } : {}),
      })
      onSaved(updated)
      return updated
    }, nextStatus === 'archived' ? '汛后复盘报告已确认归档' : '复盘草稿已保存')
  }

  return (
    <Drawer
      title={`汛后灾情复盘审阅 · ${review.reviewCode}`}
      sub={`${plantName} · ${review.eventName}`}
      onClose={onClose}
      width={680}
      dirty={!readOnly && (lessons !== (review.lessonsSummary || '') || actions !== (review.recommendActions || ''))}
      footer={
        <>
          <Btn onClick={onClose}>关闭</Btn>
          {!readOnly && (
            <>
              <Btn kind="soft" loading={busy} onClick={() => saveReview('')}>保存草稿修订</Btn>
              <Btn kind="pri" loading={busy} onClick={() => saveReview('archived')}>确认归档报告</Btn>
            </>
          )}
        </>
      }
    >
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 10, marginBottom: 14 }}>
        <Stat k="最大雨量" v={fmtN(review.maxRainMm, 1)} unit="mm" />
        <Stat k="泵车出动" v={fmtN(review.pumpDispatchCnt, 0)} unit="批" />
        <Stat k="抢险工单" v={fmtN(review.workOrderTotal, 0)} unit="宗" />
        <Stat k="工单闭环率" v={fmtN(review.closedOrderRate, 1)} unit="%" color={toNum(review.closedOrderRate) >= 90 ? '#10b981' : '#d97706'} />
      </div>

      <div style={{ marginBottom: 12, fontSize: 12, color: '#64748b' }}>
        统计时间窗：{fmtT(review.windowStart)} 至 {fmtT(review.windowEnd)} · 调度令 {review.hydroOrderCnt} 份 · 山洪叫应 {review.mountainAlertCnt} 单 · 告警 {review.alarmTotal} 条 · 生成人：{review.author}
      </div>

      <Card title="多源防汛调度与抢险数据聚合对比" style={{ marginBottom: 14 }}>
        <BizChart option={chartOption} height={210} />
      </Card>

      <div className="biz-form">
        <Field label="客观复盘结论与经验总结" full>
          <Area rows={4} value={lessons} onChange={setLessons} disabled={readOnly} />
        </Field>
        <Field label="后续整改与改进建议" full>
          <Area rows={4} value={actions} onChange={setActions} disabled={readOnly} />
        </Field>
      </div>
      {archived && (
        <div className="biz-alert" style={{ marginTop: 10 }}>
          该复盘报告已归档锁定，内容仅供查阅审计，不可再修改。
        </div>
      )}
    </Drawer>
  )
}
