// 水利局现代化水库运行管理矩阵、河湖“四乱”清理销号与灌区配水计量后台
import React, { useMemo, useState } from 'react'
import { http } from '../../api'
import {
  biz, useLoad, useAct, useQS, useBiz, Card, Stat, Tag, Btn, Tabs, Loading, Table,
  Drawer, Modal, Field, Input, Area, Select, FilterBar, Search, Check, Steps,
  BizChart, BizIcon, toast, fmtN, fmtT,
} from './kit'

const NUM_STYLE = { fontVariantNumeric: 'tabular-nums' }

const SCALE_OPTIONS = ['大(1)', '大(2)', '中型', '小(1)', '小(2)']
const DAM_TYPES = ['均质土坝', '粘土心墙坝', '面板堆石坝', '浆砌石重力坝', '混凝土重力坝', '拱坝']
const SAFETY_CLASSES = ['一类坝', '二类坝', '三类坝']
const SAFETY_COLOR = { 一类坝: 'green', 二类坝: 'orange', 三类坝: 'red' }

const SILUAN_CATS = ['乱占', '乱采', '乱堆', '乱建']
const SILUAN_STATUS = {
  registered: ['gray', '已登记'],
  rectifying: ['orange', '整改中'],
  verified: ['blue', '已核验'],
  closed: ['green', '已销号'],
}
const SILUAN_NEXT = {
  registered: ['rectifying', '启动整改', 'pri'],
  rectifying: ['verified', '提交核验', 'soft'],
  verified: ['closed', '验收销号', 'ok'],
}
const SILUAN_STEPS = [
  { n: '问题登记' },
  { n: '整改实施' },
  { n: '复核核验' },
  { n: '清理销号' },
]

const IRRIG_STATUS = {
  planned: ['gray', '已编计划'],
  supplying: ['blue', '供水计量中'],
  settled: ['green', '已结算'],
}

const fmtScore = v => (v == null || v === '' || Number.isNaN(Number(v)) ? '--' : `${fmtN(v, 1)} 分`)
const fmtNum = (v, digits = 2, unit = '') => (v == null || v === '' || Number.isNaN(Number(v)) ? '--' : `${fmtN(v, digits)}${unit ? ' ' + unit : ''}`)

function siluanStepInfo(status) {
  const idx = { registered: 0, rectifying: 1, verified: 2, closed: 4 }[status]
  return { items: SILUAN_STEPS, cur: idx ?? 0, finished: status === 'closed' }
}

const EMPTY_RES_FORM = {
  resCode: '', resName: '', damType: '均质土坝', scaleLevel: '中型', safetyClass: '一类坝',
  restrictedOperation: false, restrictNote: '', downgradeVerified: false, floodLimitM: '',
  adminOwner: '', techOwner: '', patrolOwner: '',
  matrix4FullScore: '', matrix4SysScore: '', matrix4PredScore: '', matrix4CtrlScore: '', defense3Score: '',
}

const EMPTY_SILUAN_FORM = {
  problemCode: '', riverLakeName: '', category: '乱占', locationDesc: '',
  areaM2: '', rectifyUnit: '', deadlineDays: '15', beforeNote: '',
}

const EMPTY_IRRIG_FORM = {
  planCode: '', canalName: '', reservoirId: '', reservoirName: '',
  quotaWanM3: '', allocatedWanM3: '', meteredWanM3: '', periodLabel: '',
}

export default function HydroMatrixOps() {
  const [qs, setQs] = useQS()
  const { can } = useBiz() || { can: () => true }
  const canOp = can('order.dispatch.edit') || can('safety.levee.close')
  const activeTab = ['matrix', 'siluan', 'irrigation'].includes(qs('tab')) ? qs('tab') : 'matrix'
  const focusId = Number(qs('id')) || null
  const [run, busy] = useAct()

  const overview = useLoad(() => biz.get('/t41-hydro/overview'), [])
  const reservoirs = useLoad(() => biz.get('/t41-hydro/reservoirs'), [])
  const siluans = useLoad(() => biz.get('/t41-hydro/siluans'), [])
  const irrigations = useLoad(() => biz.get('/t41-hydro/irrigations'), [])
  const legacyResSt = useLoad(() => http.get('/hydro/reservoir/overview').catch(() => null), [])

  const reloadAll = () => {
    overview.reload()
    reservoirs.reload()
    siluans.reload()
    irrigations.reload()
    legacyResSt.reload()
  }

  const ov = overview.data
  const resRows = reservoirs.data?.list || []
  const slRows = siluans.data?.list || []
  const irrRows = irrigations.data?.list || []

  const canManage = (ov?.canManage ?? false) && canOp
  const canRegionManage = (ov?.canRegionManage ?? false) && canOp

  return (
    <>
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">水利现代化水库矩阵与河湖灌区管理</h2>
          <div className="biz-page-s">落实“四全、四制、四预、四管”矩阵与“三道防线”要求，强化三类坝限制运用硬门禁与河湖灌区闭环管控</div>
        </div>
        <span className="biz-sp" />
        <Btn sm icon="refresh" loading={overview.loading || reservoirs.loading} onClick={reloadAll}>刷新全盘</Btn>
      </div>

      <div className="biz-stats">
        <Stat k="纳管水库矩阵" v={ov ? ov.reservoirTotal : null} unit="座" icon="layers" tone="blue"
          sub={ov ? `平均矩阵得分 ${fmtScore(ov.avgMatrix4Score)}` : undefined}
          onClick={() => setQs({ tab: 'matrix' })} />
        <Stat k="三类坝 / 限制运用" v={ov ? `${ov.class3DamCount} / ${ov.restrictedCount}` : null} unit="座"
          icon="alert" tone="red" color={ov?.restrictedCount > 0 ? '#dc2626' : undefined}
          sub="未除险验收严禁解除限制运用"
          onClick={() => setQs({ tab: 'matrix' })} />
        <Stat k="三道防线平均达标" v={ov?.avgDefense3Score != null ? fmtN(ov.avgDefense3Score, 1) : null} unit="分"
          icon="shield" tone="green"
          sub="雨水情监测·大坝安全·下游转移"
          onClick={() => setQs({ tab: 'matrix' })} />
        <Stat k="河湖四乱待销号" v={ov ? ov.siluanOpen : null} unit="宗" icon="flag" tone="orange"
          sub={ov ? `累计登记 ${ov.siluanTotal} 宗` : undefined}
          onClick={() => setQs({ tab: 'siluan' })} />
        <Stat k="灌区累计实测供水" v={ov ? fmtN(ov.irrigationMetered, 1) : null} unit="万m³" icon="drop" tone="aqua"
          sub={ov ? `计划配额 ${fmtN(ov.irrigationQuota, 1)} 万m³` : undefined}
          onClick={() => setQs({ tab: 'irrigation' })} />
      </div>

      {ov && ov.restrictedCount > 0 && (
        <div className="biz-alert biz-err" style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
          <BizIcon n="alert" s={16} />
          <span><b>水利部安全门禁提示：</b>当前共有 <b>{ov.restrictedCount}</b> 座水库处于「限制运用」红色管控状态（含三类坝 {ov.class3DamCount} 座）；在未完成除险加固降等验收前，系统强制禁止解除限制运用。</span>
        </div>
      )}

      <Tabs value={activeTab} onChange={tab => setQs({ tab, id: '' })} items={[
        { k: 'matrix', n: '水库矩阵台账', icon: 'layers', c: resRows.length || null },
        { k: 'siluan', n: '河湖四乱销号', icon: 'flag', c: slRows.filter(x => x.status !== 'closed').length || null },
        { k: 'irrigation', n: '灌区配水计量', icon: 'drop', c: irrRows.length || null },
      ]} />

      {focusId && (
        <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}>
          <span>已通过深链定位到记录 <b>#{focusId}</b>，对应表格行已高亮显示。</span>
          <Btn sm onClick={() => setQs({ id: '' })}>清除定位</Btn>
        </div>
      )}

      {activeTab === 'matrix' && (
        <ReservoirMatrixTab
          rows={resRows}
          loading={reservoirs.loading}
          error={reservoirs.error}
          canRegionManage={canRegionManage}
          busy={busy}
          run={run}
          onChanged={reloadAll}
          focusId={focusId}
        />
      )}

      {activeTab === 'siluan' && (
        <SiluanTab
          rows={slRows}
          loading={siluans.loading}
          error={siluans.error}
          canManage={canManage}
          canRegionManage={canRegionManage}
          busy={busy}
          run={run}
          onChanged={reloadAll}
          focusId={focusId}
        />
      )}

      {activeTab === 'irrigation' && (
        <IrrigationTab
          rows={irrRows}
          reservoirs={resRows}
          loading={irrigations.loading}
          error={irrigations.error}
          canManage={canManage}
          canRegionManage={canRegionManage}
          busy={busy}
          run={run}
          onChanged={reloadAll}
          focusId={focusId}
        />
      )}

      <LegacyReservoirPanel st={legacyResSt} />
    </>
  )
}

function LegacyReservoirPanel({ st }) {
  const [expand, setExpand] = useState(false)
  const d = st.data
  const kpi = d?.kpi || {}
  const list = d?.reservoirs || []
  const shown = expand ? list : list.slice(0, 12)
  return (
    <Card
      flush
      style={{ marginTop: 14 }}
      title="既有水库台账联动（只读 · 原驾驶舱 12 座在册水库）"
      sub="数据来源：GET /api/hydro/reservoir/overview（与新建水库矩阵同屏对照，消除信息割裂）"
      icon="wave"
      ext={<>
        {list.length > 12 && <Btn sm onClick={() => setExpand(v => !v)}>{expand ? '收起' : `展开全部 (${list.length})`}</Btn>}
        <Btn sm icon="refresh" onClick={st.reload}>刷新联动</Btn>
      </>}
    >
      <div style={{ padding: '12px 16px 0' }}>
        <div className="biz-stats">
          <Stat k="在册水库总数" v={d ? (kpi.reservoirs ?? '--') : '--'} unit="座" icon="layers" tone="blue" />
          <Stat k="总库容" v={d && kpi.capacity != null ? fmtN(kpi.capacity, 0) : '--'} unit="万m³" icon="drop" tone="aqua" />
          <Stat k="当前蓄水量" v={d && kpi.storage != null ? fmtN(kpi.storage, 0) : '--'} unit="万m³" icon="wave" tone="blue" />
          <Stat k="平均蓄水率" v={d && kpi.rate != null ? fmtN(kpi.rate, 1) : '--'} unit="%" icon="chart" tone="green" />
          <Stat k="超汛限水位" v={d ? (kpi.overLimit ?? '--') : '--'} unit="座" icon="alert" tone={(kpi.overLimit ?? 0) > 0 ? 'red' : 'green'} />
          <Stat k="关联闸泵站" v={d ? (kpi.gates ?? '--') : '--'} unit="座" icon="cpu" tone="gray" />
        </div>
      </div>
      <Table
        rows={shown}
        loading={st.loading}
        empty={d === null ? '暂未获取到既有水库台账（已优雅降级，不影响主业务）' : '暂无既有水库记录'}
        columns={[
          { k: 'code', t: '水库编码', w: 120, r: r => <b>{r.code || '--'}</b> },
          { k: 'name', t: '水库名称', w: 160 },
          { k: 'scale', t: '规模', w: 86, r: r => <Tag c="blue">{r.scale || '--'}</Tag> },
          { k: 'unit', t: '归属单位', w: 125, r: r => r.unit || '--' },
          { k: 'level', t: '当前水位(m)', w: 105, num: true, r: r => fmtNum(r.level, 2) },
          { k: 'floodLimit', t: '汛限水位(m)', w: 105, num: true, r: r => fmtNum(r.floodLimit, 2) },
          { k: 'gap', t: '距汛限(m)', w: 98, num: true, r: r => r.gap == null ? '--' : <b style={{ color: r.gap > 0 ? '#dc2626' : '#047857' }}>{r.gap > 0 ? `+${fmtN(r.gap, 2)}` : fmtN(r.gap, 2)}</b> },
          { k: 'storage', t: '蓄水量(万m³)', w: 112, num: true, r: r => fmtNum(r.storage, 0) },
          { k: 'capacity', t: '库容(万m³)', w: 106, num: true, r: r => fmtNum(r.capacity, 0) },
          { k: 'rate', t: '蓄水率', w: 84, num: true, r: r => r.rate == null ? '--' : `${fmtN(r.rate, 1)}%` },
          { k: 'state', t: '状态', w: 90, r: r => <Tag c={r.state === '超汛限' ? 'red' : r.state === '偏高' ? 'orange' : 'green'} dot>{r.state || '--'}</Tag> },
        ]}
      />
    </Card>
  )
}

// ---------------------------------------------------------------- Tab 1：水库矩阵台账

function ReservoirMatrixTab({ rows, loading, error, canRegionManage, busy, run, onChanged, focusId }) {
  const [safetyFilter, setSafetyFilter] = useState('')
  const [scaleFilter, setScaleFilter] = useState('')
  const [kw, setKw] = useState('')
  const [editing, setEditing] = useState(null) // null | { mode: 'create'|'edit', data: ... }
  const [form, setForm] = useState(EMPTY_RES_FORM)

  const filtered = useMemo(() => {
    const k = kw.trim().toLowerCase()
    return rows.filter(r => {
      if (safetyFilter && r.safetyClass !== safetyFilter) return false
      if (scaleFilter && r.scaleLevel !== scaleFilter) return false
      if (k && ![r.resCode, r.resName, r.adminOwner, r.techOwner, r.patrolOwner].some(s => String(s || '').toLowerCase().includes(k))) return false
      return true
    })
  }, [rows, safetyFilter, scaleFilter, kw])

  const chartOption = useMemo(() => {
    if (!rows.length) return null
    return {
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      legend: { data: ['四全评分', '四制评分', '四预评分', '四管评分', '三道防线'] },
      xAxis: { type: 'category', data: rows.map(r => r.resName) },
      yAxis: { type: 'value', name: '分值', max: 100 },
      series: [
        { name: '四全评分', type: 'bar', data: rows.map(r => r.matrix4FullScore) },
        { name: '四制评分', type: 'bar', data: rows.map(r => r.matrix4SysScore) },
        { name: '四预评分', type: 'bar', data: rows.map(r => r.matrix4PredScore) },
        { name: '四管评分', type: 'bar', data: rows.map(r => r.matrix4CtrlScore) },
        { name: '三道防线', type: 'line', smooth: true, data: rows.map(r => r.defense3Score) },
      ],
    }
  }, [rows])

  const openCreate = () => {
    setForm(EMPTY_RES_FORM)
    setEditing({ mode: 'create' })
  }

  const openEdit = r => {
    setForm({
      resCode: r.resCode || '',
      resName: r.resName || '',
      damType: r.damType || '均质土坝',
      scaleLevel: r.scaleLevel || '中型',
      safetyClass: r.safetyClass || '一类坝',
      restrictedOperation: !!r.restrictedOperation,
      restrictNote: r.restrictNote || '',
      downgradeVerified: !!r.downgradeVerified,
      floodLimitM: r.floodLimitM == null ? '' : String(r.floodLimitM),
      adminOwner: r.adminOwner || '',
      techOwner: r.techOwner || '',
      patrolOwner: r.patrolOwner || '',
      matrix4FullScore: r.matrix4FullScore == null ? '' : String(r.matrix4FullScore),
      matrix4SysScore: r.matrix4SysScore == null ? '' : String(r.matrix4SysScore),
      matrix4PredScore: r.matrix4PredScore == null ? '' : String(r.matrix4PredScore),
      matrix4CtrlScore: r.matrix4CtrlScore == null ? '' : String(r.matrix4CtrlScore),
      defense3Score: r.defense3Score == null ? '' : String(r.defense3Score),
    })
    setEditing({ mode: 'edit', id: r.id, origSafetyClass: r.safetyClass, origRestricted: !!r.restrictedOperation })
  }

  const setField = (k, v) => setForm(prev => {
    const next = { ...prev, [k]: v }
    if (k === 'safetyClass' && v === '三类坝' && !prev.downgradeVerified) {
      next.restrictedOperation = true
    }
    return next
  })

  const parseOptNum = v => {
    if (v === '' || v == null) return undefined
    const n = Number(v)
    return Number.isFinite(n) ? n : undefined
  }

  const submitForm = async () => {
    if (!form.resCode.trim() || !form.resName.trim()) {
      toast.err('水库编码与水库名称不能为空')
      return
    }
    const payload = {
      resCode: form.resCode.trim(),
      resName: form.resName.trim(),
      damType: form.damType.trim(),
      scaleLevel: form.scaleLevel,
      safetyClass: form.safetyClass,
      restrictedOperation: !!form.restrictedOperation,
      restrictNote: form.restrictNote.trim(),
      downgradeVerified: !!form.downgradeVerified,
      floodLimitM: parseOptNum(form.floodLimitM),
      adminOwner: form.adminOwner.trim(),
      techOwner: form.techOwner.trim(),
      patrolOwner: form.patrolOwner.trim(),
      matrix4FullScore: parseOptNum(form.matrix4FullScore),
      matrix4SysScore: parseOptNum(form.matrix4SysScore),
      matrix4PredScore: parseOptNum(form.matrix4PredScore),
      matrix4CtrlScore: parseOptNum(form.matrix4CtrlScore),
      defense3Score: parseOptNum(form.defense3Score),
    }
    const ok = await run(
      () => editing.mode === 'create'
        ? biz.post('/t41-hydro/reservoirs', payload)
        : biz.put(`/t41-hydro/reservoirs/${editing.id}`, payload),
      editing.mode === 'create' ? '水库矩阵档案已新增' : '水库矩阵与安全鉴定信息已更新'
    )
    if (ok) {
      setEditing(null)
      onChanged()
    }
  }

  const class3GateRisk = form.safetyClass === '三类坝' && !form.downgradeVerified && !form.restrictedOperation

  return (
    <>
      <Card title="现代化水库“四全·四制·四预·四管”与“三道防线”全景评估" icon="chart"
        sub="全面展示各水库矩阵建设达标度与三道防线耦合评分">
        {loading && !rows.length ? <Loading /> : <BizChart option={chartOption} height={260} />}
      </Card>

      <FilterBar right={<>
        {canRegionManage && <Btn kind="pri" icon="plus" onClick={openCreate}>新增水库档案</Btn>}
      </>}>
        <Select value={safetyFilter} onChange={setSafetyFilter} all="全部大坝安全分类" options={SAFETY_CLASSES} />
        <Select value={scaleFilter} onChange={setScaleFilter} all="全部工程规模" options={SCALE_OPTIONS} />
        <Search value={kw} onChange={setKw} placeholder="编码/水库名称/责任人" />
      </FilterBar>

      {error && !rows.length ? <div className="biz-alert biz-err">加载失败：{error}</div> : null}

      <Card flush title="一库一档水库矩阵台账" sub="点击「维护矩阵/安全鉴定」可更新三个责任人、四全/四制/四预/四管评分及安全鉴定分类">
        {loading && !rows.length ? <Loading /> : (
          <Table
            rows={filtered}
            selected={focusId}
            rowClass={r => (r.safetyClass === '三类坝' || r.restrictedOperation) ? 'biz-row-over' : undefined}
            empty="暂无水库矩阵台账数据"
            columns={[
              {
                k: 'resName', t: '水库编码 / 名称', w: 190,
                r: r => (
                  <div>
                    <div style={{ fontWeight: 600 }}>{r.resName}</div>
                    <div className="biz-muted" style={{ fontSize: 12, ...NUM_STYLE }}>{r.resCode} · {r.damType}</div>
                  </div>
                ),
              },
              { k: 'scaleLevel', t: '工程规模', w: 85, r: r => <Tag c="blue">{r.scaleLevel}</Tag> },
              {
                k: 'safetyClass', t: '安全鉴定与限制运用门禁', w: 220,
                r: r => (
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                      <Tag c={SAFETY_COLOR[r.safetyClass] || 'gray'} dot>{r.safetyClass}</Tag>
                      {r.restrictedOperation
                        ? <Tag c="red" icon="lock">限制运用中（警戒）</Tag>
                        : <Tag c="green" icon="check">正常运用</Tag>}
                    </div>
                    {r.restrictedOperation && r.restrictNote && (
                      <div style={{ fontSize: 12, color: '#b91c1c' }}>{r.restrictNote}</div>
                    )}
                    {r.downgradeVerified && (
                      <div className="biz-muted" style={{ fontSize: 11 }}>已通过除险加固/降等验收</div>
                    )}
                  </div>
                ),
              },
              {
                k: 'floodLimitM', t: '汛限水位', num: true, w: 96,
                r: r => <span style={NUM_STYLE}>{fmtNum(r.floodLimitM, 2, 'm')}</span>,
              },
              {
                k: 'owners', t: '一库一档“三个责任人”', w: 210,
                r: r => (
                  <div style={{ fontSize: 12, lineHeight: 1.55 }}>
                    <div><b>行政：</b>{r.adminOwner || '--'}</div>
                    <div><b>技术：</b>{r.techOwner || '--'}</div>
                    <div><b>巡查：</b>{r.patrolOwner || '--'}</div>
                  </div>
                ),
              },
              {
                k: 'matrix4', t: '四全 / 四制 / 四预 / 四管', w: 185,
                r: r => (
                  <div style={{ fontSize: 12, lineHeight: 1.6, ...NUM_STYLE }}>
                    <div>四全 <b>{fmtScore(r.matrix4FullScore)}</b> · 四制 <b>{fmtScore(r.matrix4SysScore)}</b></div>
                    <div>四预 <b>{fmtScore(r.matrix4PredScore)}</b> · 四管 <b>{fmtScore(r.matrix4CtrlScore)}</b></div>
                  </div>
                ),
              },
              {
                k: 'defense3Score', t: '三道防线', num: true, w: 95,
                r: r => (
                  <Tag c={r.defense3Score >= 90 ? 'green' : r.defense3Score >= 80 ? 'blue' : 'orange'}>
                    <span style={NUM_STYLE}>{fmtScore(r.defense3Score)}</span>
                  </Tag>
                ),
              },
              {
                k: 'op', t: '操作', w: 130,
                r: r => (
                  <Btn sm kind={r.safetyClass === '三类坝' ? 'danger' : 'soft'} onClick={() => openEdit(r)}>
                    {canRegionManage ? '维护矩阵/鉴定' : '查看档案'}
                  </Btn>
                ),
              },
            ]}
          />
        )}
      </Card>

      {editing && (
        <Drawer
          title={editing.mode === 'create' ? '新增水库矩阵档案' : `维护水库矩阵与安全鉴定：${form.resName}`}
          sub="落实三个责任人、四全/四制/四预/四管评分及三类坝限制运用硬门禁"
          width={680}
          onClose={() => setEditing(null)}
          footer={<>
            <Btn onClick={() => setEditing(null)}>取消</Btn>
            {canRegionManage && <Btn kind="pri" loading={busy} onClick={submitForm}>保存档案</Btn>}
          </>}
        >
          {form.safetyClass === '三类坝' && (
            <div className="biz-alert biz-err">
              <b>三类坝病险库硬门禁：</b>安全鉴定为「三类坝」时，系统自动强制开启限制运用；若未勾选「已完成除险加固/降等验收」，尝试解除限制运用将被服务端直接拦截（HTTP 400）。
            </div>
          )}
          {class3GateRisk && (
            <div className="biz-alert biz-warn">
              当前处于未降等验收的三类坝状态下试图取消限制运用，提交时将触发水利部硬门禁拦截。
            </div>
          )}
          <fieldset disabled={!canRegionManage || busy} style={{ border: 0, padding: 0, margin: 0 }}>
            <div className="biz-form">
              <Field label="水库编码" req>
                <Input disabled={editing.mode === 'edit'} value={form.resCode} onChange={v => setField('resCode', v)} placeholder="如 RES-SZ-005" />
              </Field>
              <Field label="水库名称" req>
                <Input value={form.resName} onChange={v => setField('resName', v)} placeholder="如 太湖西山备用水库" />
              </Field>
              <Field label="大坝坝型">
                <Select value={form.damType} onChange={v => setField('damType', v)} options={DAM_TYPES} />
              </Field>
              <Field label="工程规模">
                <Select value={form.scaleLevel} onChange={v => setField('scaleLevel', v)} options={SCALE_OPTIONS} />
              </Field>
              <Field label="安全鉴定分类" req>
                <Select value={form.safetyClass} onChange={v => setField('safetyClass', v)} options={SAFETY_CLASSES} />
              </Field>
              <Field label="汛限水位 (m)">
                <Input type="number" step="0.01" value={form.floodLimitM} onChange={v => setField('floodLimitM', v)} placeholder="如 28.50" />
              </Field>
              <Field label="行政责任人">
                <Input value={form.adminOwner} onChange={v => setField('adminOwner', v)} placeholder="姓名及职务" />
              </Field>
              <Field label="技术责任人">
                <Input value={form.techOwner} onChange={v => setField('techOwner', v)} placeholder="姓名及职称" />
              </Field>
              <Field label="巡查责任人">
                <Input value={form.patrolOwner} onChange={v => setField('patrolOwner', v)} placeholder="一线巡查责任人" />
              </Field>
              <Field label="三道防线达标分 (0~100)">
                <Input type="number" min="0" max="100" step="0.1" value={form.defense3Score} onChange={v => setField('defense3Score', v)} />
              </Field>
              <Field label="四全评分 (0~100)">
                <Input type="number" min="0" max="100" step="0.1" value={form.matrix4FullScore} onChange={v => setField('matrix4FullScore', v)} />
              </Field>
              <Field label="四制评分 (0~100)">
                <Input type="number" min="0" max="100" step="0.1" value={form.matrix4SysScore} onChange={v => setField('matrix4SysScore', v)} />
              </Field>
              <Field label="四预评分 (0~100)">
                <Input type="number" min="0" max="100" step="0.1" value={form.matrix4PredScore} onChange={v => setField('matrix4PredScore', v)} />
              </Field>
              <Field label="四管评分 (0~100)">
                <Input type="number" min="0" max="100" step="0.1" value={form.matrix4CtrlScore} onChange={v => setField('matrix4CtrlScore', v)} />
              </Field>
              <Field label="安全运行管控" full>
                <div style={{ display: 'flex', gap: 18, flexWrap: 'wrap', padding: '6px 0' }}>
                  <Check checked={form.restrictedOperation} onChange={v => setField('restrictedOperation', v)}>
                    <span style={{ color: form.restrictedOperation ? '#dc2626' : undefined, fontWeight: form.restrictedOperation ? 600 : 400 }}>
                      限制运用状态（降水位/控蓄运行）
                    </span>
                  </Check>
                  <Check checked={form.downgradeVerified} onChange={v => setField('downgradeVerified', v)}>
                    已完成除险加固或降等验收
                  </Check>
                </div>
              </Field>
              <Field label="限制运用或验收说明" full>
                <Area value={form.restrictNote} onChange={v => setField('restrictNote', v)} placeholder="填写病险库限制运用水位要求或除险加固竣工验收结论" />
              </Field>
            </div>
          </fieldset>
        </Drawer>
      )}
    </>
  )
}

// ---------------------------------------------------------------- Tab 2：河湖“四乱”清理销号

function SiluanTab({ rows, loading, error, canManage, canRegionManage, busy, run, onChanged, focusId }) {
  const [catFilter, setCatFilter] = useState('')
  const [statusFilter, setStatusFilter] = useState('')
  const [kw, setKw] = useState('')
  const [createOpen, setCreateOpen] = useState(false)
  const [form, setForm] = useState(EMPTY_SILUAN_FORM)
  const [detail, setDetail] = useState(null)
  const [afterNote, setAfterNote] = useState('')

  const filtered = useMemo(() => {
    const k = kw.trim().toLowerCase()
    return rows.filter(r => {
      if (catFilter && r.category !== catFilter) return false
      if (statusFilter && r.status !== statusFilter) return false
      if (k && ![r.problemCode, r.riverLakeName, r.locationDesc, r.rectifyUnit].some(s => String(s || '').toLowerCase().includes(k))) return false
      return true
    })
  }, [rows, catFilter, statusFilter, kw])

  const submitCreate = async () => {
    if (!form.riverLakeName.trim() || !form.locationDesc.trim()) {
      toast.err('河湖名称与具体位置描述不能为空')
      return
    }
    const ok = await run(
      () => biz.post('/t41-hydro/siluans', {
        problemCode: form.problemCode.trim(),
        riverLakeName: form.riverLakeName.trim(),
        category: form.category,
        locationDesc: form.locationDesc.trim(),
        areaM2: form.areaM2 === '' ? 0 : Number(form.areaM2),
        rectifyUnit: form.rectifyUnit.trim(),
        deadlineDays: form.deadlineDays === '' ? 15 : Number(form.deadlineDays),
        beforeNote: form.beforeNote.trim(),
      }),
      '河湖四乱问题已登记'
    )
    if (ok) {
      setCreateOpen(false)
      setForm(EMPTY_SILUAN_FORM)
      onChanged()
    }
  }

  const advance = async (item, toStatus, noteText) => {
    const ok = await run(
      () => biz.put(`/t41-hydro/siluans/${item.id}/transition`, {
        toStatus,
        afterNote: (noteText ?? afterNote).trim(),
      }),
      `四乱问题已推进至「${SILUAN_STATUS[toStatus]?.[1] || toStatus}」`
    )
    if (ok) {
      setDetail(null)
      onChanged()
    }
  }

  return (
    <>
      <FilterBar right={<>
        {canManage && <Btn kind="pri" icon="plus" onClick={() => setCreateOpen(true)}>登记四乱问题</Btn>}
      </>}>
        <Select value={catFilter} onChange={setCatFilter} all="全部四乱类别" options={SILUAN_CATS} />
        <Select value={statusFilter} onChange={setStatusFilter} all="全部销号状态" options={[
          { v: 'registered', n: '已登记' },
          { v: 'rectifying', n: '整改中' },
          { v: 'verified', n: '已核验' },
          { v: 'closed', n: '已销号' },
        ]} />
        <Search value={kw} onChange={setKw} placeholder="编号/河湖名/位置/责任单位" />
      </FilterBar>

      {error && !rows.length ? <div className="biz-alert biz-err">加载失败：{error}</div> : null}

      <Card flush title="河湖“四乱”（乱占·乱采·乱堆·乱建）清理销号台账" sub="严格执行登记 → 整改 → 复核核验 → 销号闭环">
        {loading && !rows.length ? <Loading /> : (
          <Table
            rows={filtered}
            selected={focusId}
            onRow={r => { setDetail(r); setAfterNote(r.afterNote || '') }}
            empty="暂无河湖四乱台账记录"
            columns={[
              { k: 'problemCode', t: '问题编号', w: 155, r: r => <b style={NUM_STYLE}>{r.problemCode}</b> },
              { k: 'riverLakeName', t: '河湖名称', w: 140 },
              { k: 'category', t: '四乱类别', w: 86, r: r => <Tag c="red" dot>{r.category}</Tag> },
              {
                k: 'locationDesc', t: '位置与涉及面积',
                r: r => (
                  <div>
                    <div>{r.locationDesc}</div>
                    <div className="biz-muted" style={{ fontSize: 12 }}>
                      占地/影响：{fmtNum(r.areaM2, 1, 'm²')} · 责任单位：{r.rectifyUnit || '--'}
                    </div>
                  </div>
                ),
              },
              { k: 'deadlineAt', t: '整改期限', w: 145, r: r => <span style={NUM_STYLE}>{fmtT(r.deadlineAt)}</span> },
              {
                k: 'status', t: '销号状态', w: 100,
                r: r => <Tag c={SILUAN_STATUS[r.status]?.[0] || 'gray'} dot>{SILUAN_STATUS[r.status]?.[1] || r.status}</Tag>,
              },
              {
                k: 'op', t: '操作', w: 150,
                r: r => {
                  const next = SILUAN_NEXT[r.status]
                  const allowBtn = next && ((next[0] === 'rectifying' && canManage) || (next[0] !== 'rectifying' && canRegionManage))
                  return (
                    <span style={{ display: 'flex', gap: 6 }} onClick={e => e.stopPropagation()}>
                      <Btn sm onClick={() => { setDetail(r); setAfterNote(r.afterNote || '') }}>详情</Btn>
                      {allowBtn && next[0] === 'rectifying' && (
                        <Btn sm kind={next[2]} disabled={busy} onClick={() => advance(r, next[0], '')}>{next[1]}</Btn>
                      )}
                    </span>
                  )
                },
              },
            ]}
          />
        )}
      </Card>

      {createOpen && (
        <Modal title="登记河湖“四乱”问题" onClose={() => setCreateOpen(false)} width={600} footer={<>
          <Btn onClick={() => setCreateOpen(false)}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submitCreate}>提交登记</Btn>
        </>}>
          <div className="biz-form">
            <Field label="河湖名称" req>
              <Input value={form.riverLakeName} onChange={v => setForm(f => ({ ...f, riverLakeName: v }))} placeholder="如 胥江干流" />
            </Field>
            <Field label="四乱类别" req>
              <Select value={form.category} onChange={v => setForm(f => ({ ...f, category: v }))} options={SILUAN_CATS} />
            </Field>
            <Field label="具体桩号/位置" req full>
              <Input value={form.locationDesc} onChange={v => setForm(f => ({ ...f, locationDesc: v }))} placeholder="如 K12+300 左岸护堤地内" />
            </Field>
            <Field label="涉及面积 (m²)">
              <Input type="number" step="0.1" value={form.areaM2} onChange={v => setForm(f => ({ ...f, areaM2: v }))} />
            </Field>
            <Field label="整改期限 (天)">
              <Input type="number" min="1" value={form.deadlineDays} onChange={v => setForm(f => ({ ...f, deadlineDays: v }))} />
            </Field>
            <Field label="整改责任单位" full>
              <Input value={form.rectifyUnit} onChange={v => setForm(f => ({ ...f, rectifyUnit: v }))} placeholder="如 属地镇街河长办" />
            </Field>
            <Field label="清理前现场情况" full>
              <Area value={form.beforeNote} onChange={v => setForm(f => ({ ...f, beforeNote: v }))} placeholder="描述占河违建、堆物、采砂或涉河阻水情况" />
            </Field>
          </div>
        </Modal>
      )}

      {detail && (
        <Drawer title={`四乱销号详情：${detail.problemCode}`} sub={`${detail.riverLakeName} · ${detail.category}`} width={620}
          onClose={() => setDetail(null)}
          footer={<>
            <Btn onClick={() => setDetail(null)}>关闭</Btn>
            {SILUAN_NEXT[detail.status] && ((SILUAN_NEXT[detail.status][0] === 'rectifying' && canManage) || (SILUAN_NEXT[detail.status][0] !== 'rectifying' && canRegionManage)) && (
              <Btn kind={SILUAN_NEXT[detail.status][2]} loading={busy} onClick={() => advance(detail, SILUAN_NEXT[detail.status][0])}>
                {SILUAN_NEXT[detail.status][1]}
              </Btn>
            )}
          </>}>
          <Steps {...siluanStepInfo(detail.status)} />
          <dl className="biz-desc">
            <div><dt>问题编号</dt><dd><b>{detail.problemCode}</b></dd></div>
            <div><dt>四乱类别</dt><dd><Tag c="red" dot>{detail.category}</Tag></dd></div>
            <div><dt>河湖名称</dt><dd>{detail.riverLakeName}</dd></div>
            <div><dt>涉及面积</dt><dd>{fmtNum(detail.areaM2, 1, 'm²')}</dd></div>
            <div><dt>责任单位</dt><dd>{detail.rectifyUnit || '--'}</dd></div>
            <div><dt>整改期限</dt><dd>{fmtT(detail.deadlineAt)}</dd></div>
            <div className="biz-full"><dt>位置描述</dt><dd>{detail.locationDesc}</dd></div>
            <div className="biz-full"><dt>清理前情况</dt><dd>{detail.beforeNote || '--'}</dd></div>
            <div className="biz-full"><dt>清理后核查</dt><dd>{detail.afterNote || '--'}</dd></div>
          </dl>
          {(detail.status === 'rectifying' || detail.status === 'verified') && canRegionManage && (
            <Field label="清理后复核与销号核查说明" req hint="核验与销号阶段须填写现场复核结论">
              <Area value={afterNote} onChange={setAfterNote} placeholder="填写清运、拆除或复绿验收结果" />
            </Field>
          )}
        </Drawer>
      )}
    </>
  )
}

// ---------------------------------------------------------------- Tab 3：灌区配水计量

function IrrigationTab({ rows, reservoirs, loading, error, canManage, canRegionManage, busy, run, onChanged, focusId }) {
  const [statusFilter, setStatusFilter] = useState('')
  const [kw, setKw] = useState('')
  const [createOpen, setCreateOpen] = useState(false)
  const [form, setForm] = useState(EMPTY_IRRIG_FORM)
  const [editing, setEditing] = useState(null)
  const [editForm, setEditForm] = useState({ allocatedWanM3: '', meteredWanM3: '', status: 'supplying' })

  const filtered = useMemo(() => {
    const k = kw.trim().toLowerCase()
    return rows.filter(r => {
      if (statusFilter && r.status !== statusFilter) return false
      if (k && ![r.planCode, r.canalName, r.reservoirName, r.periodLabel].some(s => String(s || '').toLowerCase().includes(k))) return false
      return true
    })
  }, [rows, statusFilter, kw])

  const submitCreate = async () => {
    if (!form.canalName.trim() || !form.periodLabel.trim()) {
      toast.err('干渠/灌片名称与配水周期不能为空')
      return
    }
    const ok = await run(
      () => biz.post('/t41-hydro/irrigations', {
        planCode: form.planCode.trim(),
        canalName: form.canalName.trim(),
        reservoirId: form.reservoirId ? Number(form.reservoirId) : 0,
        reservoirName: form.reservoirName.trim(),
        quotaWanM3: form.quotaWanM3 === '' ? 0 : Number(form.quotaWanM3),
        allocatedWanM3: form.allocatedWanM3 === '' ? 0 : Number(form.allocatedWanM3),
        meteredWanM3: form.meteredWanM3 === '' ? 0 : Number(form.meteredWanM3),
        periodLabel: form.periodLabel.trim(),
      }),
      '灌区配水计划已创建'
    )
    if (ok) {
      setCreateOpen(false)
      setForm(EMPTY_IRRIG_FORM)
      onChanged()
    }
  }

  const submitEdit = async () => {
    const ok = await run(
      () => biz.put(`/t41-hydro/irrigations/${editing.id}`, {
        allocatedWanM3: editForm.allocatedWanM3 === '' ? undefined : Number(editForm.allocatedWanM3),
        meteredWanM3: editForm.meteredWanM3 === '' ? undefined : Number(editForm.meteredWanM3),
        status: editForm.status,
      }),
      '灌区计量数据已更新'
    )
    if (ok) {
      setEditing(null)
      onChanged()
    }
  }

  return (
    <>
      <FilterBar right={<>
        {canRegionManage && <Btn kind="pri" icon="plus" onClick={() => setCreateOpen(true)}>新增配水计划</Btn>}
      </>}>
        <Select value={statusFilter} onChange={setStatusFilter} all="全部状态" options={[
          { v: 'planned', n: '已编计划' },
          { v: 'supplying', n: '供水计量中' },
          { v: 'settled', n: '已结算' },
        ]} />
        <Search value={kw} onChange={setKw} placeholder="计划号/干渠/水源水库" />
      </FilterBar>

      {error && !rows.length ? <div className="biz-alert biz-err">加载失败：{error}</div> : null}

      <Card flush title="灌区配水计划与计量调度台账" sub="定额配水下达、干渠实测计量与渠系利用系数动态核算">
        {loading && !rows.length ? <Loading /> : (
          <Table
            rows={filtered}
            selected={focusId}
            empty="暂无灌区配水计划"
            columns={[
              { k: 'planCode', t: '计划编号', w: 165, r: r => <b style={NUM_STYLE}>{r.planCode}</b> },
              { k: 'canalName', t: '干渠 / 灌片名称', w: 160 },
              { k: 'reservoirName', t: '供水水源水库', w: 155, r: r => r.reservoirName || '--' },
              { k: 'periodLabel', t: '灌溉周期', w: 155 },
              { k: 'quotaWanM3', t: '计划配额 (万m³)', num: true, w: 120, r: r => <span style={NUM_STYLE}>{fmtNum(r.quotaWanM3, 2)}</span> },
              { k: 'allocatedWanM3', t: '实际下达 (万m³)', num: true, w: 120, r: r => <span style={NUM_STYLE}>{fmtNum(r.allocatedWanM3, 2)}</span> },
              { k: 'meteredWanM3', t: '实测计量 (万m³)', num: true, w: 120, r: r => <span style={NUM_STYLE}>{fmtNum(r.meteredWanM3, 2)}</span> },
              {
                k: 'efficiencyPct', t: '利用系数', num: true, w: 95,
                r: r => <Tag c={r.efficiencyPct >= 88 ? 'green' : r.efficiencyPct > 0 ? 'blue' : 'gray'}>{r.efficiencyPct > 0 ? `${fmtN(r.efficiencyPct, 1)}%` : '--'}</Tag>,
              },
              {
                k: 'status', t: '状态', w: 105,
                r: r => <Tag c={IRRIG_STATUS[r.status]?.[0] || 'gray'} dot>{IRRIG_STATUS[r.status]?.[1] || r.status}</Tag>,
              },
              {
                k: 'op', t: '操作', w: 110,
                r: r => canManage ? (
                  <Btn sm kind="soft" onClick={() => {
                    setEditing(r)
                    setEditForm({
                      allocatedWanM3: r.allocatedWanM3 == null ? '' : String(r.allocatedWanM3),
                      meteredWanM3: r.meteredWanM3 == null ? '' : String(r.meteredWanM3),
                      status: r.status || 'planned',
                    })
                  }}>计量更新</Btn>
                ) : '--',
              },
            ]}
          />
        )}
      </Card>

      {createOpen && (
        <Modal title="新增灌区配水计划" onClose={() => setCreateOpen(false)} width={560} footer={<>
          <Btn onClick={() => setCreateOpen(false)}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submitCreate}>创建计划</Btn>
        </>}>
          <div className="biz-form">
            <Field label="干渠 / 灌片名称" req>
              <Input value={form.canalName} onChange={v => setForm(f => ({ ...f, canalName: v }))} placeholder="如 东干渠灌区" />
            </Field>
            <Field label="配水周期" req>
              <Input value={form.periodLabel} onChange={v => setForm(f => ({ ...f, periodLabel: v }))} placeholder="如 2026年冬春保灌" />
            </Field>
            <Field label="供水水源水库" full>
              <Select all="选择水库（可选）" value={form.reservoirId} onChange={v => setForm(f => ({ ...f, reservoirId: v }))}
                options={reservoirs.map(r => ({ v: String(r.id), n: `${r.resName}（${r.resCode}）` }))} />
            </Field>
            <Field label="核定配额 (万m³)">
              <Input type="number" step="0.1" value={form.quotaWanM3} onChange={v => setForm(f => ({ ...f, quotaWanM3: v }))} />
            </Field>
            <Field label="下达水量 (万m³)">
              <Input type="number" step="0.1" value={form.allocatedWanM3} onChange={v => setForm(f => ({ ...f, allocatedWanM3: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {editing && (
        <Modal title={`计量与状态更新：${editing.planCode}`} onClose={() => setEditing(null)} width={480} footer={<>
          <Btn onClick={() => setEditing(null)}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submitEdit}>保存更新</Btn>
        </>}>
          <div className="biz-form biz-one">
            <Field label="实际下达水量 (万m³)">
              <Input type="number" step="0.1" value={editForm.allocatedWanM3} onChange={v => setEditForm(f => ({ ...f, allocatedWanM3: v }))} />
            </Field>
            <Field label="实测计量水量 (万m³)" hint="系统将按实测计量/实际下达自动核算渠系利用系数">
              <Input type="number" step="0.1" value={editForm.meteredWanM3} onChange={v => setEditForm(f => ({ ...f, meteredWanM3: v }))} />
            </Field>
            <Field label="调度阶段">
              <Select value={editForm.status} onChange={v => setEditForm(f => ({ ...f, status: v }))} options={[
                { v: 'planned', n: '已编计划' },
                { v: 'supplying', n: '供水计量中' },
                { v: 'settled', n: '已结算' },
              ]} />
            </Field>
          </div>
        </Modal>
      )}
    </>
  )
}
