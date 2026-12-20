// T50-01：获得用水极速报装全生命周期工程管理、二次供水产权统管移交与泵房六维安防 / 五步洗消闭环
import React, { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, BizIcon, Card, Stat, Tag, Btn, Tabs,
  Table, Pager, Drawer, Modal, Field, Input, Area, Select, Check, PlantSelect, Search,
  FilterBar, BizChart, Steps, AttachPanel, Loading, toast, fmtN, fmtT, today,
} from './kit'
import { exportCsv } from './ReportMonthly'

const SupplyMeterSecOps = lazy(() => import('./SupplyMeterSecOps'))

const NUM_STYLE = { fontVariantNumeric: 'tabular-nums' }
const PAGE_SIZE = 15

const PROJ_TYPE_META = {
  micro_3d: { name: '小微企业3日免外线', color: 'green', sla: 3 },
  std_5d: { name: '一般工商5工作日', color: 'blue', sla: 5 },
  major_10d: { name: '大型小区工业园10日', color: 'purple', sla: 10 },
}

const PROJ_STAGE_META = {
  accepted: ['gray', '受理登记'],
  surveyed: ['blue', '联合踏勘'],
  quoted: ['purple', '方案预算'],
  constructing: ['orange', '施工接入'],
  tested: ['aqua', '试压消毒'],
  connected: ['green', '装表通水'],
  rejected: ['red', '已退回终止'],
}

const SLA_STATUS_META = {
  on_time: ['green', '按期推进'],
  warn: ['orange', '临期预警'],
  overdue: ['red', '超期督办'],
}

const STAGE_STEPS = [
  { key: 'accepted', n: '受理登记', sub: '红线外0收费' },
  { key: 'surveyed', n: '联合踏勘', sub: '定位接驳桩号' },
  { key: 'quoted', n: '方案预算', sub: '审勘分离核定' },
  { key: 'constructing', n: '施工接入', sub: '管网铺设连接' },
  { key: 'tested', n: '试压消毒', sub: '≥0.9MPa/24h' },
  { key: 'connected', n: '装表通水', sub: '生成CIS户号' },
]

const HANDOVER_TYPE_META = {
  new_build: ['blue', '新建统建统管'],
  old_retrofit: ['orange', '老旧小区改造移交'],
  entrusted: ['purple', '委托专业运维'],
}

const HANDOVER_STAGE_META = {
  applying: ['gray', '移交申报'],
  rectifying: ['orange', '隐患整改'],
  accepted: ['blue', '验收移交'],
  operating: ['green', '统管运行'],
}

const CLEAN_STATUS_META = {
  in_progress: ['blue', '洗消作业中'],
  qualified: ['green', '复检合格'],
  failed: ['red', '复检不合格'],
}

const SEC_DIM_LIST = [
  { key: 'access', label: '智能门禁', icon: 'lock', desc: '人脸识别与远程授权记录' },
  { key: 'video', label: '高清视频', icon: 'video', desc: '泵房全景与水箱人孔监控' },
  { key: 'flood', label: '地面水浸', icon: 'wave', desc: '泵房集水井与液位联动预警' },
  { key: 'smoke', label: '消防烟感', icon: 'alert', desc: '控制柜温升与烟雾自动探测' },
  { key: 'chlorine', label: '在线余氯', icon: 'flask', desc: 'GB 5749 末梢 0.3~2.0 mg/L' },
  { key: 'turbidity', label: '在线浊度', icon: 'drop', desc: '饮用水标准限值 ≤ 1.0 NTU' },
]

const SEC_STATE_META = {
  normal: { label: '运行正常', tag: 'green', bg: '#ecfdf5', bd: '#a7f3d0', fg: '#047857', dot: '#10b981' },
  warn: { label: '指标预警', tag: 'orange', bg: '#fffbeb', bd: '#fde68a', fg: '#b45309', dot: '#f59e0b' },
  fault: { label: '异常告警', tag: 'red', bg: '#fef2f2', bd: '#fecaca', fg: '#b91c1c', dot: '#ef4444' },
}

const DISTRICT_OPTS = ['姑苏区', '相城区', '吴中区', '高新区', '工业园区', '吴江区']

const DN_OPTS = [25, 32, 40, 50, 80, 100, 150, 200, 250, 300]

function showN(v, digits = 2) {
  if (v == null || v === '' || Number.isNaN(Number(v))) return '--'
  return fmtN(Number(v), digits)
}

function showPct(v, digits = 1) {
  if (v == null || v === '' || Number.isNaN(Number(v))) return '--'
  return `${fmtN(Number(v), digits)}%`
}

function parseJsonObj(raw) {
  if (!raw) return {}
  try {
    const o = typeof raw === 'string' ? JSON.parse(raw) : raw
    return o && typeof o === 'object' ? o : {}
  } catch {
    return {}
  }
}

function stageIndex(stage) {
  const idx = STAGE_STEPS.findIndex(s => s.key === stage)
  return idx < 0 ? 0 : idx
}

export default function SupplyInstallSecOps() {
  const [qs, setQs] = useQS()
  const rawTab = qs('tab')
  const tab = ['installs', 'sec-rooms', 'clean-logs', 'meter-sec'].includes(rawTab) ? rawTab : 'installs'
  const rawFocusId = Number(qs('id'))
  const focusId = Number.isFinite(rawFocusId) && rawFocusId > 0 ? rawFocusId : 0
  const topPlantId = qs('plantId')
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('report.daily.edit') || can('order.dispatch.edit')

  const ov = useLoad(() => biz.get('/t50-supply-eng/overview', { plantId: topPlantId }), [topPlantId])
  const d = ov.data

  const stageChartOpt = useMemo(() => {
    const stages = d?.installStageSeries || []
    if (!stages.length) return null
    return {
      legend: { data: ['报装工程数(项)'], top: 0, left: 'center' },
      grid: { left: 50, right: 24, top: 48, bottom: 38 },
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      xAxis: {
        type: 'category',
        data: stages.map(x => x.name),
        axisLabel: { interval: 0, fontSize: 11 },
      },
      yAxis: { type: 'value', name: '项', minInterval: 1, min: 0 },
      series: [{
        name: '报装工程数(项)',
        type: 'bar',
        barMaxWidth: 34,
        data: stages.map(x => ({
          value: x.count ?? 0,
          itemStyle: {
            borderRadius: [4, 4, 0, 0],
            color: x.stage === 'connected' ? '#10b981'
              : x.stage === 'rejected' ? '#ef4444'
                : x.stage === 'tested' ? '#0ea5e9'
                  : x.stage === 'constructing' ? '#f59e0b'
                    : '#1677ff',
          },
        })),
        label: { show: true, position: 'top', fontSize: 11, color: '#334155' },
      }],
    }
  }, [d?.installStageSeries])

  const slaTypeChartOpt = useMemo(() => {
    const types = d?.installSlaByType || []
    if (!types.length) return null
    return {
      legend: { data: ['在办及完结总数', '按期数', 'SLA达标率(%)'], top: 0, left: 'center' },
      grid: { left: 48, right: 54, top: 50, bottom: 40 },
      tooltip: { trigger: 'axis' },
      xAxis: {
        type: 'category',
        data: types.map(x => `${x.name}\n(≤${x.slaLimit}日)`),
        axisLabel: { interval: 0, fontSize: 11, lineHeight: 15 },
      },
      yAxis: [
        { type: 'value', name: '项', minInterval: 1, min: 0 },
        { type: 'value', name: '达标率(%)', min: 0, max: 100 },
      ],
      series: [
        { name: '在办及完结总数', type: 'bar', barMaxWidth: 26, itemStyle: { color: '#93c5fd', borderRadius: [4, 4, 0, 0] }, data: types.map(x => x.total ?? 0) },
        { name: '按期数', type: 'bar', barMaxWidth: 26, itemStyle: { color: '#1677ff', borderRadius: [4, 4, 0, 0] }, data: types.map(x => x.onTime ?? 0) },
        { name: 'SLA达标率(%)', type: 'line', yAxisIndex: 1, smooth: true, symbolSize: 8, itemStyle: { color: '#10b981' }, data: types.map(x => x.ratePct ?? null) },
      ],
    }
  }, [d?.installSlaByType])

  const secChartOpt = useMemo(() => {
    const list = d?.secRoomSeries || []
    if (!list.length) return null
    return {
      legend: { data: ['距下次强制清洗(天)', '夜间降压节电率(%)'], top: 0, left: 'center' },
      grid: { left: 54, right: 56, top: 50, bottom: 48 },
      tooltip: { trigger: 'axis' },
      xAxis: {
        type: 'category',
        data: list.map(x => x.name),
        axisLabel: { interval: 0, fontSize: 10, rotate: 22 },
      },
      yAxis: [
        { type: 'value', name: '倒计时(天)' },
        { type: 'value', name: '节电率(%)', min: 0, max: 30 },
      ],
      series: [
        {
          name: '距下次强制清洗(天)',
          type: 'bar',
          barMaxWidth: 24,
          data: list.map(x => ({
            value: x.daysRemaining ?? 0,
            itemStyle: {
              borderRadius: [4, 4, 0, 0],
              color: x.overdue ? '#ef4444' : (x.daysRemaining != null && x.daysRemaining <= 30) ? '#f59e0b' : '#0ea5e9',
            },
          })),
        },
        {
          name: '夜间降压节电率(%)',
          type: 'line',
          yAxisIndex: 1,
          smooth: true,
          symbolSize: 7,
          itemStyle: { color: '#10b981' },
          data: list.map(x => x.energySavePct ?? null),
        },
      ],
    }
  }, [d?.secRoomSeries])

  const pressureCompareOpt = useMemo(() => {
    const list = d?.secRoomSeries || []
    if (!list.length) return null
    return {
      legend: { data: ['白天恒压设定(MPa)', '夜间低谷降压(MPa)'], top: 0, left: 'center' },
      grid: { left: 56, right: 24, top: 50, bottom: 48 },
      tooltip: { trigger: 'axis' },
      xAxis: {
        type: 'category',
        data: list.map(x => x.name),
        axisLabel: { interval: 0, fontSize: 10, rotate: 22 },
      },
      yAxis: { type: 'value', name: 'MPa', min: 0.3, max: 0.7 },
      series: [
        { name: '白天恒压设定(MPa)', type: 'line', smooth: true, itemStyle: { color: '#1677ff' }, data: list.map(x => x.targetPressureMpa ?? null) },
        { name: '夜间低谷降压(MPa)', type: 'line', smooth: true, areaStyle: { color: 'rgba(16,185,129,0.12)' }, itemStyle: { color: '#10b981' }, data: list.map(x => x.nightPressureMpa ?? null) },
      ],
    }
  }, [d?.secRoomSeries])

  return <>
    <style>{`
      .t50-print-sheet { display: none; }
      @media print {
        body * { visibility: hidden !important; }
        #t50-install-print-sheet, #t50-install-print-sheet * { visibility: visible !important; }
        #t50-install-print-sheet {
          display: block !important;
          position: fixed !important;
          left: 0 !important;
          top: 0 !important;
          width: 100% !important;
          background: #fff !important;
          padding: 24px 32px !important;
          z-index: 99999 !important;
          color: #0f172a !important;
        }
      }
      .t50-sec-grid {
        display: grid;
        grid-template-columns: repeat(3, minmax(0, 1fr));
        gap: 10px;
      }
      .t50-sec-tile {
        border: 1px solid #e2e8f0;
        border-radius: 10px;
        padding: 10px 12px;
        display: flex;
        flex-direction: column;
        gap: 4px;
      }
      .t50-kpi-row {
        display: grid;
        grid-template-columns: repeat(6, minmax(0, 1fr));
        gap: 12px;
        margin-bottom: 14px;
      }
      .t50-chart-2 {
        display: grid;
        grid-template-columns: repeat(2, minmax(0, 1fr));
        gap: 14px;
        margin-bottom: 14px;
      }
      .t50-gate-grid {
        display: grid;
        grid-template-columns: repeat(2, minmax(0, 1fr));
        gap: 10px;
      }
      @media (max-width: 1280px) {
        .t50-kpi-row { grid-template-columns: repeat(3, minmax(0, 1fr)); }
        .t50-chart-2 { grid-template-columns: 1fr; }
      }
    `}</style>

    <div className="t50-kpi-row">
      <Stat k="报装极速达标率" v={d ? showPct(d.installSlaRatePct, 1) : '--'} icon="zap" tone="green"
        sub={d ? `共 ${d.installTotal} 项 · 在办 ${d.installActive} 项` : '3/5/10工作日考核'} onClick={() => setQs({ tab: 'installs' })} />
      <Stat k="累计装表通水" v={d?.installConnected ?? '--'} unit="户" icon="drop" tone="blue"
        sub="红线外接入费依法为 0 元" onClick={() => setQs({ tab: 'installs' })} />
      <Stat k="二供统管泵房" v={d?.secRoomTotal ?? '--'} unit="座" icon="building" tone="aqua"
        sub="覆盖新建/老旧改造/委托运维" onClick={() => setQs({ tab: 'sec-rooms' })} />
      <Stat k="洗消超期预警" v={d?.secOverdueClean ?? '--'} unit="座" icon="alert"
        tone={d?.secOverdueClean > 0 ? 'red' : 'green'}
        color={d?.secOverdueClean > 0 ? '#dc2626' : '#047857'}
        sub={d ? `30日内临期 ${d.secSoonClean} 座（180天周期）` : '强制半年洗消周期'} onClick={() => setQs({ tab: 'sec-rooms' })} />
      <Stat k="夜间降压节电率" v={d ? showPct(d.secAvgEnergySave, 2) : '--'} icon="trendDown" tone="purple"
        sub="低谷降压0.05~0.10MPa控漏" onClick={() => setQs({ tab: 'sec-rooms' })} />
      <Stat k="五步洗消复检" v={d ? `${d.secCleanQualified}/${d.secCleanTotal}` : '--'} unit="合格" icon="flask" tone="orange"
        sub={d?.secCleanFailed > 0 ? `历史不合格留痕 ${d.secCleanFailed} 条` : '第三方 CMA 全项复检'} onClick={() => setQs({ tab: 'clean-logs' })} />
    </div>

    {tab !== 'meter-sec' && (
      <div className="t50-chart-2">
        <Card
          title={tab === 'installs' ? '报装 7 阶段分布漏斗' : '二供泵房 180 天洗消倒计时与节电率'}
          icon={tab === 'installs' ? 'chart' : 'clock'}
          sub={tab === 'installs' ? '全生命周期实时流转态势' : '红=已超期，橙=30日内临期，青=正常'}
        >
          <BizChart option={tab === 'installs' ? stageChartOpt : secChartOpt} height={260} />
        </Card>
        <Card
          title={tab === 'installs' ? '3/5/10 工作日极速报装 SLA 达标对比' : '泵房白天恒压 vs 夜间低谷降压对比'}
          icon={tab === 'installs' ? 'target' : 'gauge'}
          sub={tab === 'installs' ? '国办函〔2020〕129号营商环境改革考核' : '精准压差控制兼顾高峰保压与低谷减漏'}
        >
          <BizChart option={tab === 'installs' ? slaTypeChartOpt : pressureCompareOpt} height={260} />
        </Card>
      </div>
    )}

    {focusId > 0 && tab !== 'meter-sec' && (
      <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, marginBottom: 12, background: '#eff6ff', borderColor: '#bfdbfe', color: '#1e3a8a' }}>
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          <BizIcon n="pin" s={15} c="#1677ff" />
          正在定位待办单据 <b>#{focusId}</b>
        </span>
        <Btn sm onClick={() => setQs({ id: '' })}>清除定位</Btn>
      </div>
    )}

    <Tabs
      value={tab}
      onChange={t => setQs({ tab: t })}
      items={[
        { k: 'installs', n: '获得用水极速报装全链', icon: 'route', c: d?.installActive },
        { k: 'sec-rooms', n: '二次供水产权统管与六维安防', icon: 'shield', c: d?.secOverdueClean },
        { k: 'clean-logs', n: '水箱五步洗消与CMA复检', icon: 'flask', c: d?.secCleanTotal },
        { k: 'meter-sec', n: '大表强检与二供历史归档', icon: 'gauge' },
      ]}
    />

    {tab === 'installs' && <InstallsTab topPlantId={topPlantId} focusId={focusId} canEdit={canEdit} onChanged={ov.reload} />}
    {tab === 'sec-rooms' && <SecRoomsTab topPlantId={topPlantId} focusId={focusId} canEdit={canEdit} onChanged={ov.reload} />}
    {tab === 'clean-logs' && <CleanOverviewTab topPlantId={topPlantId} onOpenRoom={() => setQs({ tab: 'sec-rooms' })} />}
    {tab === 'meter-sec' && <Suspense fallback={<Loading />}><SupplyMeterSecOps embedded /></Suspense>}
  </>
}

// ---------------------------------------------------------------- Tab 1：获得用水极速报装全生命周期

function InstallsTab({ topPlantId, focusId, canEdit, onChanged }) {
  const plants = usePlants()
  const [stage, setStage] = useState('')
  const [projectType, setProjectType] = useState('')
  const [slaStatus, setSlaStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [openCreate, setOpenCreate] = useState(false)
  const [detailId, setDetailId] = useState(null)
  const openedRef = useRef('')
  const [advModal, setAdvModal] = useState(null) // { row, action }
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t50-supply-eng/installs', { plantId: topPlantId, stage, projectType, slaStatus, kw, page, size: PAGE_SIZE }),
    [topPlantId, stage, projectType, slaStatus, kw, page],
  )
  const rows = st.data?.list || []

  useEffect(() => {
    if (!focusId || st.loading) return
    const key = `installs:${focusId}`
    if (openedRef.current === key) return
    openedRef.current = key
    setDetailId(focusId)
  }, [focusId, st.loading])

  const detailSt = useLoad(
    () => detailId ? biz.get(`/t50-supply-eng/installs/${detailId}/detail`) : Promise.resolve(null),
    [detailId],
  )
  const dt = detailSt.data?.project
  const dtGates = detailSt.data?.gates || []
  const syncedAccount = detailSt.data?.syncedAccount
  const syncedMeter = detailSt.data?.syncedMeter

  const [createForm, setCreateForm] = useState({
    plantId: topPlantId || '',
    applicantOrg: '',
    projectName: '',
    projectType: 'micro_3d',
    designDn: '50',
    dailyDemandM3: '40',
    surveyCoord: '',
    redlineOutsideFee: '0',
    insideBudgetWan: '1.8',
    note: '',
  })

  const [advForm, setAdvForm] = useState({
    surveyCoord: '',
    surveyorName: '顾建华',
    approverName: '周志远',
    redlineOutsideFee: '0',
    insideBudgetWan: '',
    paidFlag: true,
    pressureTestMpa: '0.96',
    disinfectClMgL: '24',
    disinfectHours: '24',
    elapsedDays: '',
    rejectReason: '',
    note: '',
  })

  const openAdvance = (row, action) => {
    setAdvForm({
      surveyCoord: row.surveyCoord || '',
      surveyorName: row.surveyorName || '顾建华',
      approverName: row.approverName || (row.surveyorName === '周志远' ? '陈明磊' : '周志远'),
      redlineOutsideFee: '0',
      insideBudgetWan: row.insideBudgetWan != null ? String(row.insideBudgetWan) : '2.5',
      paidFlag: true,
      pressureTestMpa: row.pressureTestMpa >= 0.9 ? String(row.pressureTestMpa) : '0.96',
      disinfectClMgL: row.disinfectClMgL >= 20 ? String(row.disinfectClMgL) : '24',
      disinfectHours: row.disinfectHours >= 24 ? String(row.disinfectHours) : '25',
      elapsedDays: row.elapsedDays != null ? String(row.elapsedDays) : '',
      rejectReason: '',
      note: '',
    })
    setAdvModal({ row, action })
  }

  const submitCreate = () => {
    const pid = Number(createForm.plantId || topPlantId || plants[0]?.id)
    if (!pid) return toast.err('请选择所属供水厂站')
    const outsideFee = Number(createForm.redlineOutsideFee)
    if (!Number.isNaN(outsideFee) && outsideFee > 0) {
      return toast.err('依据国办函〔2020〕129号，建筑区划红线外接入工程严禁向用户收费！')
    }
    if (!createForm.applicantOrg.trim() || !createForm.projectName.trim()) {
      return toast.err('请填写申报单位与工程名称')
    }
    run(() => biz.post('/t50-supply-eng/installs', {
      plantId: pid,
      applicantOrg: createForm.applicantOrg.trim(),
      projectName: createForm.projectName.trim(),
      projectType: createForm.projectType,
      designDn: Number(createForm.designDn),
      dailyDemandM3: Number(createForm.dailyDemandM3),
      surveyCoord: createForm.surveyCoord.trim(),
      redlineOutsideFee: outsideFee,
      insideBudgetWan: Number(createForm.insideBudgetWan),
      note: createForm.note.trim(),
    }), '报装工程受理成功，红线外费用依法核定为 0 元').then(res => {
      if (res) {
        setOpenCreate(false)
        setCreateForm(f => ({ ...f, applicantOrg: '', projectName: '', surveyCoord: '', note: '', redlineOutsideFee: '0' }))
        st.reload()
        onChanged()
      }
    })
  }

  const submitAdvance = () => {
    if (!advModal) return
    const { row, action } = advModal
    const payload = {
      action,
      surveyCoord: advForm.surveyCoord.trim(),
      surveyorName: advForm.surveyorName.trim(),
      approverName: advForm.approverName.trim(),
      redlineOutsideFee: Number(advForm.redlineOutsideFee),
      insideBudgetWan: Number(advForm.insideBudgetWan),
      paidFlag: advForm.paidFlag,
      pressureTestMpa: Number(advForm.pressureTestMpa),
      disinfectClMgL: Number(advForm.disinfectClMgL),
      disinfectHours: Number(advForm.disinfectHours),
      rejectReason: advForm.rejectReason.trim(),
      note: advForm.note.trim(),
    }
    if (advForm.elapsedDays !== '') {
      payload.elapsedDays = Number(advForm.elapsedDays)
    }
    const labelMap = {
      survey: '联合踏勘已完成',
      quote: '方案预算已核定（审勘分离通过）',
      start: '工程已开工接入',
      'test-accept': '试压与消毒验收合格',
      connect: '装表通水完成，已自动生成 CIS 户号',
      reject: '工程已退回终止',
    }
    run(() => biz.post(`/t50-supply-eng/installs/${row.id}/advance`, payload), labelMap[action] || '流转成功').then(res => {
      if (res) {
        setAdvModal(null)
        st.reload()
        if (detailId === row.id) detailSt.reload()
        onChanged()
      }
    })
  }

  const doExport = () => {
    exportCsv('供水极速报装全生命周期台账.csv',
      ['工程编号', '厂站', '申报单位', '工程名称', '类型', 'SLA(工作日)', '已耗时(天)', '口径(DN)', '红线外收费(元)', '红线内概算(万元)', '阶段', '试压(MPa)', '消毒氯(mg/L)', '浸泡(h)', 'CIS户号', '水表编码'],
      rows.map(r => [
        r.projCode, r.plantName, r.applicantOrg, r.projectName, r.projectTypeName || r.projectType,
        r.slaWorkdays, r.elapsedDays, r.designDn, r.redlineOutsideFee, r.insideBudgetWan,
        PROJ_STAGE_META[r.stage]?.[1] || r.stage, r.pressureTestMpa, r.disinfectClMgL, r.disinfectHours,
        r.linkedAccountNo, r.linkedMeterCode,
      ]))
  }

  const nextActionBtn = (r, stopProp) => {
    if (!canEdit) return null
    const wrap = fn => e => { if (stopProp) e.stopPropagation(); fn() }
    if (r.stage === 'accepted') return <Btn sm kind="soft" icon="pin" onClick={wrap(() => openAdvance(r, 'survey'))}>踏勘</Btn>
    if (r.stage === 'surveyed') return <Btn sm kind="soft" icon="money" onClick={wrap(() => openAdvance(r, 'quote'))}>核价</Btn>
    if (r.stage === 'quoted') return <Btn sm kind="soft" icon="wrench" onClick={wrap(() => openAdvance(r, 'start'))}>开工</Btn>
    if (r.stage === 'constructing') return <Btn sm kind="soft" icon="flask" onClick={wrap(() => openAdvance(r, 'test-accept'))}>试压消毒</Btn>
    if (r.stage === 'tested') return <Btn sm kind="ok" icon="drop" onClick={wrap(() => openAdvance(r, 'connect'))}>装表通水</Btn>
    return null
  }

  const cols = [
    { k: 'projCode', t: '工程编号', w: 148 },
    { k: 'applicantOrg', t: '申报单位 / 工程名称', r: r => (
      <div>
        <div style={{ fontWeight: 600, color: '#0f172a' }}>{r.projectName}</div>
        <div className="biz-muted" style={{ fontSize: 12 }}>{r.applicantOrg} · {r.plantName || '--'}</div>
      </div>
    ) },
    { k: 'projectType', t: '报装类别', w: 148, r: r => (
      <Tag c={PROJ_TYPE_META[r.projectType]?.color || 'blue'}>{r.projectTypeName || r.projectType}</Tag>
    ) },
    { k: 'designDn', t: '口径', w: 74, num: true, r: r => <span style={NUM_STYLE}>DN{r.designDn}</span> },
    { k: 'redlineOutsideFee', t: '红线外收费', w: 96, num: true, r: r => (
      <Tag c={r.redlineOutsideFee === 0 ? 'green' : 'red'}>{r.redlineOutsideFee === 0 ? '0 元免收' : `${r.redlineOutsideFee} 元`}</Tag>
    ) },
    { k: 'sla', t: '耗时 / SLA', w: 112, num: true, r: r => (
      <span style={NUM_STYLE}>
        {showN(r.elapsedDays, 1)} / {r.slaWorkdays}d
      </span>
    ) },
    { k: 'slaStatus', t: '考核态', w: 92, r: r => <Tag c={SLA_STATUS_META[r.slaStatus]?.[0] || 'gray'} dot>{SLA_STATUS_META[r.slaStatus]?.[1] || r.slaStatus}</Tag> },
    { k: 'stage', t: '工程阶段', w: 100, r: r => <Tag c={PROJ_STAGE_META[r.stage]?.[0] || 'gray'}>{PROJ_STAGE_META[r.stage]?.[1] || r.stage}</Tag> },
    { k: 'linkedAccountNo', t: 'CIS户号', w: 140, r: r => r.linkedAccountNo ? <span style={{ ...NUM_STYLE, color: '#047857', fontWeight: 600 }}>{r.linkedAccountNo}</span> : <span className="biz-muted">待通水生成</span> },
    { k: 'op', t: '操作', w: 170, fixed: 'right', r: r => (
      <div style={{ display: 'inline-flex', gap: 6 }} onClick={e => e.stopPropagation()}>
        <Btn sm icon="eye" onClick={() => setDetailId(r.id)}>全链</Btn>
        {nextActionBtn(r, true)}
      </div>
    ) },
  ]

  const advTitleMap = {
    survey: '联合踏勘与桩号定位',
    quote: '核定方案预算（审勘分离 & 红线外0收费）',
    start: '工程开工与接入交底',
    'test-accept': '竣工试压与消毒验收门禁（≥0.9MPa / 20mg·L / 24h）',
    connect: '装表通水与 CIS 自动建档闭环',
    reject: '退回终止报装申请',
  }

  return <Card title="获得用水报装接水全生命周期台账" icon="route" sub="严格执行国办函〔2020〕129号红线外接入零费用硬红线与审勘分离制度" flush>
    <FilterBar
      right={<>
        <Btn icon="refresh" onClick={st.reload}>刷新</Btn>
        <Btn icon="file" onClick={doExport}>导出CSV</Btn>
        {canEdit && <Btn kind="pri" icon="plus" onClick={() => setOpenCreate(true)}>受理新报装</Btn>}
      </>}
    >
      <Select value={projectType} onChange={v => { setProjectType(v); setPage(1) }} all="全部类型"
        options={[
          { v: 'micro_3d', n: '小微企业3日免外线' },
          { v: 'std_5d', n: '一般工商5工作日' },
          { v: 'major_10d', n: '大型小区工业园10日' },
        ]} />
      <Select value={stage} onChange={v => { setStage(v); setPage(1) }} all="全部阶段"
        options={Object.entries(PROJ_STAGE_META).map(([v, m]) => ({ v, n: m[1] }))} />
      <Select value={slaStatus} onChange={v => { setSlaStatus(v); setPage(1) }} all="全部SLA态"
        options={Object.entries(SLA_STATUS_META).map(([v, m]) => ({ v, n: m[1] }))} />
      <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="编号/单位/工程/户号" />
    </FilterBar>

    <Table columns={cols} rows={rows} loading={st.loading} selected={focusId > 0 ? focusId : null} onRow={r => setDetailId(r.id)} empty="暂无报装工程数据" />
    <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />

    {openCreate && (
      <Modal title="受理获得用水极速报装新工程" width={680} onClose={() => setOpenCreate(false)}
        footer={<><Btn onClick={() => setOpenCreate(false)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitCreate}>确认受理并立项</Btn></>}
      >
        <div className="biz-alert biz-ok" style={{ marginBottom: 12 }}>
          <strong>营商环境硬红线：</strong>依据国办函〔2020〕129号，建筑区划红线外接入工程费用依法必须为 <b>0 元</b>，系统将自动拦截任何大于 0 的红线外收费填报。
        </div>
        <div className="biz-form">
          <Field label="所属供水厂站" req><PlantSelect bizType="water_supply" plants={plants} value={createForm.plantId || topPlantId || String(plants[0]?.id || '')} onChange={v => setCreateForm(f => ({ ...f, plantId: v }))} all={false} /></Field>
          <Field label="报装工程类型" req hint="SLA时限由服务端按类型强制核定 3/5/10 工作日">
            <Select value={createForm.projectType} onChange={v => setCreateForm(f => ({ ...f, projectType: v }))}
              options={[
                { v: 'micro_3d', n: '小微企业3工作日免外线' },
                { v: 'std_5d', n: '一般工商5工作日' },
                { v: 'major_10d', n: '大型小区工业园10工作日' },
              ]} />
          </Field>
          <Field label="申报单位" req><Input value={createForm.applicantOrg} onChange={v => setCreateForm(f => ({ ...f, applicantOrg: v }))} placeholder="如：苏州姑苏精密制造有限公司" /></Field>
          <Field label="工程名称" req><Input value={createForm.projectName} onChange={v => setCreateForm(f => ({ ...f, projectName: v }))} placeholder="如：平江路厂房DN80接水工程" /></Field>
          <Field label="报装口径 (DN)" req>
            <Select value={createForm.designDn} onChange={v => setCreateForm(f => ({ ...f, designDn: v }))}
              options={DN_OPTS.map(x => ({ v: String(x), n: `DN${x}` }))} />
          </Field>
          <Field label="预计日均用水量 (m³/d)" req><Input type="number" value={createForm.dailyDemandM3} onChange={v => setCreateForm(f => ({ ...f, dailyDemandM3: v }))} /></Field>
          <Field label="红线外接入费用 (元)" req hint="依法强制 0 元，填正数将被拦截 400">
            <Input type="number" bad={Number(createForm.redlineOutsideFee) > 0} value={createForm.redlineOutsideFee} onChange={v => setCreateForm(f => ({ ...f, redlineOutsideFee: v }))} />
          </Field>
          <Field label="红线内工程概算 (万元)"><Input type="number" step="0.1" value={createForm.insideBudgetWan} onChange={v => setCreateForm(f => ({ ...f, insideBudgetWan: v }))} /></Field>
          <Field label="初步踏勘接驳坐标/桩号" full><Input value={createForm.surveyCoord} onChange={v => setCreateForm(f => ({ ...f, surveyCoord: v }))} placeholder="如：干将东路K2+350北侧市政DN400主管" /></Field>
          <Field label="备注说明" full><Area rows={2} value={createForm.note} onChange={v => setCreateForm(f => ({ ...f, note: v }))} placeholder="补充免外线条件、涉路协同或双回路需求" /></Field>
        </div>
      </Modal>
    )}

    {advModal && (
      <Modal title={advTitleMap[advModal.action] || '推进报装节点'} width={620} onClose={() => setAdvModal(null)}
        footer={<><Btn onClick={() => setAdvModal(null)}>取消</Btn><Btn kind={advModal.action === 'reject' ? 'danger' : 'pri'} loading={busy} onClick={submitAdvance}>确认提交</Btn></>}
      >
        <div className="biz-muted" style={{ marginBottom: 12 }}>
          当前工程：<b>{advModal.row.projCode}</b> · {advModal.row.projectName}（当前阶段：{PROJ_STAGE_META[advModal.row.stage]?.[1]}）
        </div>
        <div className="biz-form">
          {advModal.action === 'survey' && <>
            <Field label="踏勘接驳坐标与管网桩号" req full><Input value={advForm.surveyCoord} onChange={v => setAdvForm(f => ({ ...f, surveyCoord: v }))} placeholder="必填：接驳坐标、主管口径与桩号" /></Field>
            <Field label="联合踏勘责任人" req><Input value={advForm.surveyorName} onChange={v => setAdvForm(f => ({ ...f, surveyorName: v }))} /></Field>
            <Field label="累计耗时 (工作日)"><Input type="number" step="0.1" value={advForm.elapsedDays} onChange={v => setAdvForm(f => ({ ...f, elapsedDays: v }))} /></Field>
          </>}
          {advModal.action === 'quote' && <>
            <Field label="预算审核人" req hint={`不得与踏勘人（${advModal.row.surveyorName || '--'}）同人`}>
              <Input value={advForm.approverName} onChange={v => setAdvForm(f => ({ ...f, approverName: v }))} />
            </Field>
            <Field label="红线外接入收费 (元)" req hint="硬红线：依法必须为 0">
              <Input type="number" bad={Number(advForm.redlineOutsideFee) > 0} value={advForm.redlineOutsideFee} onChange={v => setAdvForm(f => ({ ...f, redlineOutsideFee: v }))} />
            </Field>
            <Field label="红线内工程概算 (万元)"><Input type="number" step="0.1" value={advForm.insideBudgetWan} onChange={v => setAdvForm(f => ({ ...f, insideBudgetWan: v }))} /></Field>
            <Field label="累计耗时 (工作日)"><Input type="number" step="0.1" value={advForm.elapsedDays} onChange={v => setAdvForm(f => ({ ...f, elapsedDays: v }))} /></Field>
          </>}
          {advModal.action === 'start' && <>
            <Field label="红线内费用交底状态" full>
              <Check checked={advForm.paidFlag} onChange={v => setAdvForm(f => ({ ...f, paidFlag: v }))}>已确认红线内施工交底（小微免外线工程可零预付开工）</Check>
            </Field>
            <Field label="累计耗时 (工作日)"><Input type="number" step="0.1" value={advForm.elapsedDays} onChange={v => setAdvForm(f => ({ ...f, elapsedDays: v }))} /></Field>
          </>}
          {advModal.action === 'test-accept' && <>
            <Field label="水压试验压力 (MPa)" req hint="硬门禁：须 ≥ 0.90 MPa（保压30min无渗漏）">
              <Input type="number" step="0.01" bad={Number(advForm.pressureTestMpa) < 0.9} value={advForm.pressureTestMpa} onChange={v => setAdvForm(f => ({ ...f, pressureTestMpa: v }))} />
            </Field>
            <Field label="冲洗消毒游离氯 (mg/L)" req hint="硬门禁：须 ≥ 20.0 mg/L">
              <Input type="number" step="0.5" bad={Number(advForm.disinfectClMgL) < 20} value={advForm.disinfectClMgL} onChange={v => setAdvForm(f => ({ ...f, disinfectClMgL: v }))} />
            </Field>
            <Field label="消毒浸泡时长 (小时)" req hint="硬门禁：须 ≥ 24 h">
              <Input type="number" step="0.5" bad={Number(advForm.disinfectHours) < 24} value={advForm.disinfectHours} onChange={v => setAdvForm(f => ({ ...f, disinfectHours: v }))} />
            </Field>
            <Field label="累计耗时 (工作日)"><Input type="number" step="0.1" value={advForm.elapsedDays} onChange={v => setAdvForm(f => ({ ...f, elapsedDays: v }))} /></Field>
          </>}
          {advModal.action === 'connect' && (
            <div className="biz-alert biz-ok" style={{ gridColumn: '1 / -1' }}>
              已通过竣工试压（<b>{showN(advModal.row.pressureTestMpa, 2)} MPa</b>）与消毒验收（<b>{showN(advModal.row.disinfectClMgL, 1)} mg/L × {showN(advModal.row.disinfectHours, 1)}h</b>）。确认后系统将在事务内自动生成唯一 <b>CIS 户号</b> 与 <b>远传水表编码</b> 并完成通水闭环。
            </div>
          )}
          {advModal.action === 'reject' && (
            <Field label="退回终止原因" req full><Area rows={3} value={advForm.rejectReason} onChange={v => setAdvForm(f => ({ ...f, rejectReason: v }))} placeholder="请填写一次性告知补正依据或终止原因" /></Field>
          )}
          <Field label="流转备注" full><Area rows={2} value={advForm.note} onChange={v => setAdvForm(f => ({ ...f, note: v }))} placeholder="选填：记录现场照片编号或协同意见" /></Field>
        </div>
      </Modal>
    )}

    {detailId && (
      <Drawer
        title={dt ? `报装全生命周期档案 · ${dt.projCode}` : '报装工程详情'}
        sub={dt ? `${dt.applicantOrg} · ${dt.projectName}` : ''}
        width={820}
        onClose={() => setDetailId(null)}
        ext={dt && <Btn sm icon="file" onClick={() => window.print()}>打印验收及通水确认单</Btn>}
        footer={dt && <>
          {canEdit && dt.stage !== 'connected' && dt.stage !== 'rejected' && (
            <Btn kind="danger" icon="xCircle" onClick={() => openAdvance(dt, 'reject')}>退回终止</Btn>
          )}
          <span className="biz-sp" />
          {nextActionBtn(dt, false)}
          <Btn onClick={() => setDetailId(null)}>关闭</Btn>
        </>}
      >
        {!dt ? <div className="biz-muted">加载中…</div> : <>
          <div style={{ marginBottom: 16 }}>
            <Steps
              items={STAGE_STEPS}
              cur={dt.stage === 'rejected' ? 0 : stageIndex(dt.stage)}
              finished={dt.stage === 'connected'}
            />
            {dt.stage === 'rejected' && (
              <div className="biz-alert biz-err" style={{ marginTop: 10 }}>
                <strong>已退回终止：</strong>{dt.rejectReason || '未提供退回原因'}
              </div>
            )}
          </div>

          <div style={{ background: '#ecfdf5', border: '1px solid #a7f3d0', borderRadius: 10, padding: '12px 14px', marginBottom: 14, display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <div>
              <div style={{ fontWeight: 700, color: '#065f46', marginBottom: 2 }}>
                <BizIcon n="shield" s={15} style={{ verticalAlign: -2, marginRight: 6 }} />
                营商环境红线外 0 收费核验卡（国办函〔2020〕129号）
              </div>
              <div style={{ fontSize: 12, color: '#047857' }}>建筑区划红线外接入工程费用依法强制清零；红线内工程概算 {showN(dt.insideBudgetWan, 2)} 万元</div>
            </div>
            <Tag c="green" dot>红线外实收 ¥0.00</Tag>
          </div>

          {(dt.linkedAccountNo || syncedAccount) ? (
            <div style={{ background: '#eff6ff', border: '1px solid #bfdbfe', borderRadius: 10, padding: '12px 14px', marginBottom: 14, display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 12 }}>
              <div>
                <div style={{ fontWeight: 700, color: '#1e3a8a', display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                  <BizIcon n="checkCircle" s={15} />
                  装表通水自动建档成功（已同步营销营业 CIS 系统）
                  <Tag c="green" dot>已落户营业户档</Tag>
                </div>
                <div style={{ fontSize: 12, color: '#1d4ed8', marginTop: 4 }}>
                  通水时间：{fmtT(dt.connectedAt)} · 审勘核验：{dt.surveyorName || '--'} / {dt.approverName || '--'}
                  {syncedAccount?.customerName ? ` · 户名：${syncedAccount.customerName}` : ''}
                </div>
              </div>
              <div style={{ textAlign: 'right', ...NUM_STYLE }}>
                <div style={{ fontSize: 14, fontWeight: 700, color: '#1d4ed8' }}>{syncedAccount?.accountCode || dt.linkedAccountNo}</div>
                <div style={{ fontSize: 12, color: '#475569' }}>
                  水表号：{syncedMeter?.meterCode || dt.linkedMeterCode || '--'}
                  {syncedMeter?.meterDnMm ? `（DN${syncedMeter.meterDnMm}）` : ''}
                </div>
              </div>
            </div>
          ) : (
            <div style={{ background: '#f8fafc', border: '1px dashed #cbd5e1', borderRadius: 10, padding: '10px 14px', marginBottom: 14, display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <span style={{ fontSize: 13, color: '#475569', display: 'inline-flex', alignItems: 'center', gap: 6 }}>
                <BizIcon n="info" s={15} c="#64748b" />
                装表通水后自动落户营业户档
              </span>
              <Tag c="gray">待通水建档</Tag>
            </div>
          )}

          <Card title="基础工程与 SLA 考核信息" icon="clipboard" style={{ marginBottom: 14 }}>
            <div className="biz-kv" style={{ display: 'grid', gridTemplateColumns: 'repeat(3, 1fr)', gap: '10px 16px', fontSize: 13 }}>
              <div><span className="biz-muted">工程类型：</span><b>{dt.projectTypeName}</b></div>
              <div><span className="biz-muted">SLA 时限：</span><b style={NUM_STYLE}>{dt.slaWorkdays} 工作日</b></div>
              <div><span className="biz-muted">当前耗时：</span><b style={NUM_STYLE}>{showN(dt.elapsedDays, 1)} 天</b> <Tag c={SLA_STATUS_META[dt.slaStatus]?.[0] || 'gray'}>{SLA_STATUS_META[dt.slaStatus]?.[1]}</Tag></div>
              <div><span className="biz-muted">报装口径：</span><b style={NUM_STYLE}>DN{dt.designDn}</b></div>
              <div><span className="biz-muted">日均用水：</span><b style={NUM_STYLE}>{showN(dt.dailyDemandM3, 1)} m³/d</b></div>
              <div><span className="biz-muted">所属水厂：</span><b>{dt.plantName || '--'}</b></div>
              <div><span className="biz-muted">踏勘人员：</span><b>{dt.surveyorName || '待指派'}</b></div>
              <div><span className="biz-muted">预算审核：</span><b>{dt.approverName || '待审核'}</b></div>
              <div><span className="biz-muted">缴费交底：</span><b>{dt.paidFlag ? '已交底确认' : '待确认'}</b></div>
              <div style={{ gridColumn: '1 / -1' }}><span className="biz-muted">接驳坐标桩号：</span><b>{dt.surveyCoord || '--'}</b></div>
              <div style={{ gridColumn: '1 / -1' }}><span className="biz-muted">工程备注：</span><span>{dt.note || '--'}</span></div>
            </div>
          </Card>

          <Card title="试压与 20mg/L·24h 消毒验收门禁核验" icon="flask">
            <div className="t50-gate-grid">
              {dtGates.map((g, i) => (
                <div key={i} style={{
                  border: `1px solid ${g.pass ? '#a7f3d0' : '#fecaca'}`,
                  background: g.pass ? '#f0fdf4' : '#fef2f2',
                  borderRadius: 8,
                  padding: '10px 12px',
                }}>
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 4 }}>
                    <b style={{ fontSize: 13 }}>{g.name}</b>
                    <Tag c={g.pass ? 'green' : 'red'}>{g.pass ? '达标' : '待达标'}</Tag>
                  </div>
                  <div style={{ fontSize: 12, color: '#475569' }}>标准：{g.standard}</div>
                  <div style={{ fontSize: 13, fontWeight: 700, color: g.pass ? '#047857' : '#b91c1c', marginTop: 2, ...NUM_STYLE }}>实测：{g.actual}</div>
                </div>
              ))}
            </div>
          </Card>

          <div style={{ marginTop: 14 }}>
            <AttachPanel bizType="install_project" bizId={dt.id} plantId={dt.plantId} canEdit={canEdit} title="佐证附件与影像留档" />
          </div>

          {/* 专用打印区域：《供水报装竣工验收及通水确认单》 */}
          <div id="t50-install-print-sheet" className="t50-print-sheet">
            <h2 style={{ textAlign: 'center', margin: '0 0 6px', fontSize: 20 }}>苏州水务集团《供水报装竣工验收及通水确认单》</h2>
            <p style={{ textAlign: 'center', margin: '0 0 18px', fontSize: 12, color: '#475569' }}>
              工程编号：{dt.projCode}　｜　依据文件：国办函〔2020〕129号　｜　打印日期：{today()}
            </p>
            <table style={{ width: '100%', borderCollapse: 'collapse', fontSize: 13, marginBottom: 16 }}>
              <tbody>
                <tr>
                  <td style={{ border: '1px solid #334155', padding: 8, width: '20%', background: '#f8fafc' }}><b>申报单位</b></td>
                  <td style={{ border: '1px solid #334155', padding: 8, width: '30%' }}>{dt.applicantOrg}</td>
                  <td style={{ border: '1px solid #334155', padding: 8, width: '20%', background: '#f8fafc' }}><b>工程名称</b></td>
                  <td style={{ border: '1px solid #334155', padding: 8, width: '30%' }}>{dt.projectName}</td>
                </tr>
                <tr>
                  <td style={{ border: '1px solid #334155', padding: 8, background: '#f8fafc' }}><b>报装类型/时限</b></td>
                  <td style={{ border: '1px solid #334155', padding: 8 }}>{dt.projectTypeName}（{dt.slaWorkdays} 工作日）</td>
                  <td style={{ border: '1px solid #334155', padding: 8, background: '#f8fafc' }}><b>报装口径/日水量</b></td>
                  <td style={{ border: '1px solid #334155', padding: 8 }}>DN{dt.designDn} / {showN(dt.dailyDemandM3, 1)} m³/d</td>
                </tr>
                <tr>
                  <td style={{ border: '1px solid #334155', padding: 8, background: '#f8fafc' }}><b>红线外接入收费</b></td>
                  <td style={{ border: '1px solid #334155', padding: 8 }}><b>¥0.00 元（依法全免）</b></td>
                  <td style={{ border: '1px solid #334155', padding: 8, background: '#f8fafc' }}><b>红线内工程概算</b></td>
                  <td style={{ border: '1px solid #334155', padding: 8 }}>{showN(dt.insideBudgetWan, 2)} 万元</td>
                </tr>
                <tr>
                  <td style={{ border: '1px solid #334155', padding: 8, background: '#f8fafc' }}><b>水压试验压力</b></td>
                  <td style={{ border: '1px solid #334155', padding: 8 }}>{showN(dt.pressureTestMpa, 2)} MPa（≥0.90 MPa 合格）</td>
                  <td style={{ border: '1px solid #334155', padding: 8, background: '#f8fafc' }}><b>冲洗消毒指标</b></td>
                  <td style={{ border: '1px solid #334155', padding: 8 }}>{showN(dt.disinfectClMgL, 1)} mg/L · 浸泡 {showN(dt.disinfectHours, 1)} h</td>
                </tr>
                <tr>
                  <td style={{ border: '1px solid #334155', padding: 8, background: '#f8fafc' }}><b>CIS 立户户号</b></td>
                  <td style={{ border: '1px solid #334155', padding: 8 }}>{dt.linkedAccountNo || '待通水生成'}</td>
                  <td style={{ border: '1px solid #334155', padding: 8, background: '#f8fafc' }}><b>安装水表编码</b></td>
                  <td style={{ border: '1px solid #334155', padding: 8 }}>{dt.linkedMeterCode || '待安装'}</td>
                </tr>
              </tbody>
            </table>
            <div style={{ display: 'flex', justifyContent: 'space-between', marginTop: 32, fontSize: 13 }}>
              <span>联合踏勘人：{dt.surveyorName || '＿＿＿＿＿'}</span>
              <span>预算审核人：{dt.approverName || '＿＿＿＿＿'}</span>
              <span>用户确认签章：＿＿＿＿＿＿＿</span>
            </div>
          </div>
        </>}
      </Drawer>
    )}
  </Card>
}

// ---------------------------------------------------------------- Tab 2：二次供水产权统管与六维安防

function SecRoomsTab({ topPlantId, focusId, canEdit, onChanged }) {
  const plants = usePlants()
  const [district, setDistrict] = useState('')
  const [handoverType, setHandoverType] = useState('')
  const [handoverStage, setHandoverStage] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [openCreate, setOpenCreate] = useState(false)
  const [detailId, setDetailId] = useState(null)
  const openedRef = useRef('')
  const [cleanModalRoom, setCleanModalRoom] = useState(null)
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t50-supply-eng/sec-rooms', { plantId: topPlantId, district, handoverType, handoverStage, kw, page, size: PAGE_SIZE }),
    [topPlantId, district, handoverType, handoverStage, kw, page],
  )
  const rows = st.data?.list || []

  useEffect(() => {
    if (!focusId || st.loading) return
    const key = `sec-rooms:${focusId}`
    if (openedRef.current === key) return
    openedRef.current = key
    setDetailId(focusId)
  }, [focusId, st.loading])

  const detailSt = useLoad(
    () => detailId ? biz.get(`/t50-supply-eng/sec-rooms/${detailId}/detail`) : Promise.resolve(null),
    [detailId],
  )
  const rm = detailSt.data?.room
  const sec = detailSt.data?.security || {}
  const cleanRecords = detailSt.data?.cleanRecords || []

  const [createForm, setCreateForm] = useState({
    plantId: topPlantId || '',
    communityName: '',
    districtName: '姑苏区',
    developerOrHoa: '',
    handoverType: 'old_retrofit',
    designHouseholds: '800',
    supplyZones: '低区1-5F / 高区6-18F',
    pumpUnitSpec: '3用1备 无负压+箱式叠压',
    tankCount: '2',
    tankVolM3: '120',
    handoverFundWan: '165',
    targetPressureMpa: '0.54',
    nightPressureMpa: '0.46',
    handoverStage: 'applying',
    maintLeader: '李建强',
    note: '',
  })

  const [cleanForm, setCleanForm] = useState({
    cleanDate: today(),
    drainConfirmed: true,
    scrubConfirmed: true,
    soakClMgL: '60',
    soakMinutes: '35',
    rinseTurbidityNtu: '0.18',
    rinseClMgL: '0.52',
    coliformPass: true,
    labReportNo: '',
    executorName: '李建强',
    verifierName: '陈明磊',
    note: '',
    recordIfFailed: false,
  })

  const submitCreate = () => {
    const pid = Number(createForm.plantId || topPlantId || plants[0]?.id)
    if (!pid) return toast.err('请选择所属供水厂站')
    if (!createForm.communityName.trim()) return toast.err('请输入小区名称')
    run(() => biz.post('/t50-supply-eng/sec-rooms', {
      plantId: pid,
      communityName: createForm.communityName.trim(),
      districtName: createForm.districtName,
      developerOrHoa: createForm.developerOrHoa.trim(),
      handoverType: createForm.handoverType,
      designHouseholds: Number(createForm.designHouseholds),
      supplyZones: createForm.supplyZones.trim(),
      pumpUnitSpec: createForm.pumpUnitSpec.trim(),
      tankCount: Number(createForm.tankCount),
      tankVolM3: Number(createForm.tankVolM3),
      handoverFundWan: Number(createForm.handoverFundWan),
      targetPressureMpa: Number(createForm.targetPressureMpa),
      nightPressureMpa: Number(createForm.nightPressureMpa),
      handoverStage: createForm.handoverStage,
      maintLeader: createForm.maintLeader.trim(),
      note: createForm.note.trim(),
    }), '二供泵房统管移交档案已登记').then(res => {
      if (res) {
        setOpenCreate(false)
        setCreateForm(f => ({ ...f, communityName: '', developerOrHoa: '', note: '' }))
        st.reload()
        onChanged()
      }
    })
  }

  const submitClean = () => {
    if (!cleanModalRoom) return
    run(() => biz.post(`/t50-supply-eng/sec-rooms/${cleanModalRoom.id}/clean`, {
      cleanDate: cleanForm.cleanDate,
      drainConfirmed: cleanForm.drainConfirmed,
      scrubConfirmed: cleanForm.scrubConfirmed,
      soakClMgL: Number(cleanForm.soakClMgL),
      soakMinutes: Number(cleanForm.soakMinutes),
      rinseTurbidityNtu: Number(cleanForm.rinseTurbidityNtu),
      rinseClMgL: Number(cleanForm.rinseClMgL),
      coliformPass: cleanForm.coliformPass,
      labReportNo: cleanForm.labReportNo.trim(),
      executorName: cleanForm.executorName.trim(),
      verifierName: cleanForm.verifierName.trim(),
      note: cleanForm.note.trim(),
      recordIfFailed: cleanForm.recordIfFailed,
    }), cleanForm.recordIfFailed ? '洗消复检记录已提交（若不合格主表周期不变）' : '五步洗消合格，已自动刷新 180 天周期').then(res => {
      if (res) {
        setCleanModalRoom(null)
        st.reload()
        if (detailId === cleanModalRoom.id) detailSt.reload()
        onChanged()
      }
    })
  }

  const secDotMini = raw => {
    const s = parseJsonObj(raw)
    const warns = SEC_DIM_LIST.filter(dim => s[dim.key] && s[dim.key] !== 'normal').length
    return warns === 0
      ? <Tag c="green" dot>6/6 正常</Tag>
      : <Tag c="orange" dot>{6 - warns}/6 正常 · {warns} 预警</Tag>
  }

  const cols = [
    { k: 'roomCode', t: '泵房编码', w: 112 },
    { k: 'communityName', t: '小区 / 区域', r: r => (
      <div>
        <div style={{ fontWeight: 600, color: '#0f172a' }}>{r.communityName}</div>
        <div className="biz-muted" style={{ fontSize: 12 }}>{r.districtName} · {r.developerOrHoa || '--'}</div>
      </div>
    ) },
    { k: 'handoverType', t: '移交模式', w: 132, r: r => <Tag c={HANDOVER_TYPE_META[r.handoverType]?.[0] || 'blue'}>{r.handoverTypeName}</Tag> },
    { k: 'pressure', t: '昼/夜恒压 (MPa)', w: 126, num: true, r: r => (
      <span style={NUM_STYLE}>{showN(r.targetPressureMpa, 2)} / <b style={{ color: '#047857' }}>{showN(r.nightPressureMpa, 2)}</b></span>
    ) },
    { k: 'energySavePct', t: '降压节电', w: 86, num: true, r: r => <span style={{ ...NUM_STYLE, color: '#7c3aed', fontWeight: 600 }}>{showPct(r.energySavePct, 1)}</span> },
    { k: 'sec', t: '六维安防', w: 128, r: r => secDotMini(r.securityJson) },
    { k: 'nextCleanDueDate', t: '下次强制清洗', w: 146, r: r => (
      <div>
        <div style={{ ...NUM_STYLE, fontSize: 12, fontWeight: 600, color: r.cleanOverdue ? '#dc2626' : '#334155' }}>{r.nextCleanDueDate || '--'}</div>
        <div style={{ fontSize: 11, color: r.cleanOverdue ? '#dc2626' : r.cleanDaysRemaining <= 30 ? '#d97706' : '#64748b' }}>
          {r.cleanOverdue ? `已超期 ${Math.abs(r.cleanDaysRemaining)} 天` : `剩余 ${r.cleanDaysRemaining} 天`}
        </div>
      </div>
    ) },
    { k: 'handoverStage', t: '阶段', w: 92, r: r => <Tag c={HANDOVER_STAGE_META[r.handoverStage]?.[0] || 'gray'}>{HANDOVER_STAGE_META[r.handoverStage]?.[1]}</Tag> },
    { k: 'op', t: '操作', w: 158, fixed: 'right', r: r => (
      <div style={{ display: 'inline-flex', gap: 6 }} onClick={e => e.stopPropagation()}>
        <Btn sm icon="eye" onClick={() => setDetailId(r.id)}>全景</Btn>
        {canEdit && <Btn sm kind="soft" icon="flask" onClick={() => {
          setCleanForm(f => ({ ...f, cleanDate: today(), labReportNo: `CMA-3205-${today().replaceAll('-', '').slice(2)}01`, executorName: r.maintLeader || '李建强', recordIfFailed: false }))
          setCleanModalRoom(r)
        }}>洗消</Btn>}
      </div>
    ) },
  ]

  return <Card title="二次供水产权统管移交与泵房六维安防台账" icon="shield" sub="执行每半年 180 天强制水箱清洗消毒与夜间低谷变频降压控漏节能" flush>
    <FilterBar
      right={<>
        <Btn icon="refresh" onClick={st.reload}>刷新</Btn>
        {canEdit && <Btn kind="pri" icon="plus" onClick={() => setOpenCreate(true)}>登记移交泵房</Btn>}
      </>}
    >
      <Select value={district} onChange={v => { setDistrict(v); setPage(1) }} all="全部区县" options={DISTRICT_OPTS} />
      <Select value={handoverType} onChange={v => { setHandoverType(v); setPage(1) }} all="全部移交模式"
        options={Object.entries(HANDOVER_TYPE_META).map(([v, m]) => ({ v, n: m[1] }))} />
      <Select value={handoverStage} onChange={v => { setHandoverStage(v); setPage(1) }} all="全部阶段"
        options={Object.entries(HANDOVER_STAGE_META).map(([v, m]) => ({ v, n: m[1] }))} />
      <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="编码/小区/业委会" />
    </FilterBar>

    <Table columns={cols} rows={rows} loading={st.loading} selected={focusId > 0 ? focusId : null} onRow={r => setDetailId(r.id)} empty="暂无二供泵房档案" />
    <Pager page={page} size={PAGE_SIZE} total={st.data?.total} onChange={setPage} />

    {openCreate && (
      <Modal title="登记二次供水泵房产权移交档案" width={680} onClose={() => setOpenCreate(false)}
        footer={<><Btn onClick={() => setOpenCreate(false)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitCreate}>确认登记</Btn></>}
      >
        <div className="biz-form">
          <Field label="所属供水厂站" req><PlantSelect bizType="water_supply" plants={plants} value={createForm.plantId || topPlantId || String(plants[0]?.id || '')} onChange={v => setCreateForm(f => ({ ...f, plantId: v }))} all={false} /></Field>
          <Field label="小区名称" req><Input value={createForm.communityName} onChange={v => setCreateForm(f => ({ ...f, communityName: v }))} placeholder="如：姑苏清风华庭" /></Field>
          <Field label="所属区县"><Select value={createForm.districtName} onChange={v => setCreateForm(f => ({ ...f, districtName: v }))} options={DISTRICT_OPTS} /></Field>
          <Field label="移交模式" req><Select value={createForm.handoverType} onChange={v => setCreateForm(f => ({ ...f, handoverType: v }))} options={Object.entries(HANDOVER_TYPE_META).map(([v, m]) => ({ v, n: m[1] }))} /></Field>
          <Field label="移交方(开发商/业委会)"><Input value={createForm.developerOrHoa} onChange={v => setCreateForm(f => ({ ...f, developerOrHoa: v }))} /></Field>
          <Field label="设计户数"><Input type="number" value={createForm.designHouseholds} onChange={v => setCreateForm(f => ({ ...f, designHouseholds: v }))} /></Field>
          <Field label="白天恒压设定 (MPa)"><Input type="number" step="0.01" value={createForm.targetPressureMpa} onChange={v => setCreateForm(f => ({ ...f, targetPressureMpa: v }))} /></Field>
          <Field label="夜间低谷降压 (MPa)" hint="典型比白天低 0.05~0.10 MPa"><Input type="number" step="0.01" value={createForm.nightPressureMpa} onChange={v => setCreateForm(f => ({ ...f, nightPressureMpa: v }))} /></Field>
          <Field label="水箱个数"><Input type="number" value={createForm.tankCount} onChange={v => setCreateForm(f => ({ ...f, tankCount: v }))} /></Field>
          <Field label="总有效容积 (m³)"><Input type="number" value={createForm.tankVolM3} onChange={v => setCreateForm(f => ({ ...f, tankVolM3: v }))} /></Field>
          <Field label="改造移交资金 (万元)"><Input type="number" step="0.1" value={createForm.handoverFundWan} onChange={v => setCreateForm(f => ({ ...f, handoverFundWan: v }))} /></Field>
          <Field label="管护负责人"><Input value={createForm.maintLeader} onChange={v => setCreateForm(f => ({ ...f, maintLeader: v }))} /></Field>
          <Field label="供水分区说明" full><Input value={createForm.supplyZones} onChange={v => setCreateForm(f => ({ ...f, supplyZones: v }))} /></Field>
          <Field label="水泵机组配置" full><Input value={createForm.pumpUnitSpec} onChange={v => setCreateForm(f => ({ ...f, pumpUnitSpec: v }))} /></Field>
        </div>
      </Modal>
    )}

    {cleanModalRoom && (
      <Modal title={`登记五步清洗消毒与 CMA 复检 · ${cleanModalRoom.communityName}`} width={650} onClose={() => setCleanModalRoom(null)}
        footer={<><Btn onClick={() => setCleanModalRoom(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submitClean}>提交复检结论</Btn></>}
      >
        <div className="biz-alert biz-warn" style={{ marginBottom: 12 }}>
          五步标准：<b>①彻底放空 → ②内壁刷洗 → ③≥50mg/L氯液浸泡≥30min → ④清水冲洗至浊度≤1.0NTU、余氯0.3~2.0mg/L → ⑤总大肠菌群未检出</b>。合格后自动刷新主表 180 天洗消周期！
        </div>
        <div className="biz-form">
          <Field label="清洗消毒日期" req><Input type="date" value={cleanForm.cleanDate} onChange={v => setCleanForm(f => ({ ...f, cleanDate: v }))} /></Field>
          <Field label="第三方 CMA 检测报告号"><Input value={cleanForm.labReportNo} onChange={v => setCleanForm(f => ({ ...f, labReportNo: v }))} placeholder="如：CMA-3205-260520" /></Field>
          <Field label="前置工艺确认" full>
            <div style={{ display: 'flex', gap: 18, flexWrap: 'wrap' }}>
              <Check checked={cleanForm.drainConfirmed} onChange={v => setCleanForm(f => ({ ...f, drainConfirmed: v }))}>① 水箱已彻底放空</Check>
              <Check checked={cleanForm.scrubConfirmed} onChange={v => setCleanForm(f => ({ ...f, scrubConfirmed: v }))}>② 内壁已高压刷洗</Check>
              <Check checked={cleanForm.coliformPass} onChange={v => setCleanForm(f => ({ ...f, coliformPass: v }))}>⑤ 总大肠菌群未检出</Check>
            </div>
          </Field>
          <Field label="消毒液浓度 (mg/L)" req hint="硬门禁：≥ 50 mg/L">
            <Input type="number" step="1" bad={Number(cleanForm.soakClMgL) < 50} value={cleanForm.soakClMgL} onChange={v => setCleanForm(f => ({ ...f, soakClMgL: v }))} />
          </Field>
          <Field label="浸泡时长 (分钟)" req hint="硬门禁：≥ 30 min">
            <Input type="number" bad={Number(cleanForm.soakMinutes) < 30} value={cleanForm.soakMinutes} onChange={v => setCleanForm(f => ({ ...f, soakMinutes: v }))} />
          </Field>
          <Field label="冲洗后浊度 (NTU)" req hint="≤ 1.0 NTU">
            <Input type="number" step="0.01" bad={Number(cleanForm.rinseTurbidityNtu) > 1} value={cleanForm.rinseTurbidityNtu} onChange={v => setCleanForm(f => ({ ...f, rinseTurbidityNtu: v }))} />
          </Field>
          <Field label="冲洗后游离氯 (mg/L)" req hint="0.3 ~ 2.0 mg/L">
            <Input type="number" step="0.01" bad={Number(cleanForm.rinseClMgL) < 0.3 || Number(cleanForm.rinseClMgL) > 2} value={cleanForm.rinseClMgL} onChange={v => setCleanForm(f => ({ ...f, rinseClMgL: v }))} />
          </Field>
          <Field label="洗消执行人"><Input value={cleanForm.executorName} onChange={v => setCleanForm(f => ({ ...f, executorName: v }))} /></Field>
          <Field label="复核验收人"><Input value={cleanForm.verifierName} onChange={v => setCleanForm(f => ({ ...f, verifierName: v }))} /></Field>
          <Field label="异常留痕选项" full>
            <Check checked={cleanForm.recordIfFailed} onChange={v => setCleanForm(f => ({ ...f, recordIfFailed: v }))}>若检测不合格仍写入“复检不合格”留痕档案（严禁恢复供水且不刷新周期）</Check>
          </Field>
          <Field label="备注" full><Area rows={2} value={cleanForm.note} onChange={v => setCleanForm(f => ({ ...f, note: v }))} /></Field>
        </div>
      </Modal>
    )}

    {detailId && (
      <Drawer
        title={rm ? `二供泵房全景档案 · ${rm.communityName}` : '二供泵房详情'}
        sub={rm ? `${rm.roomCode} · ${rm.districtName} · ${rm.developerOrHoa || ''}` : ''}
        width={820}
        onClose={() => setDetailId(null)}
        ext={rm && canEdit && <Btn sm kind="pri" icon="flask" onClick={() => {
          setCleanForm(f => ({ ...f, cleanDate: today(), labReportNo: `CMA-3205-${today().replaceAll('-', '').slice(2)}02`, executorName: rm.maintLeader || '李建强', recordIfFailed: false }))
          setCleanModalRoom(rm)
        }}>登记五步清洗消毒</Btn>}
      >
        {!rm ? <div className="biz-muted">加载中…</div> : <>
          <Card title="泵房六维安防实时指示灯矩阵" icon="shield" sub="门禁 / 视频 / 水浸 / 烟感 / 余氯 / 浊度全天候在线感知" style={{ marginBottom: 14 }}>
            <div className="t50-sec-grid">
              {SEC_DIM_LIST.map(dim => {
                const stKey = sec[dim.key] || 'normal'
                const m = SEC_STATE_META[stKey] || SEC_STATE_META.normal
                const extra = dim.key === 'chlorine' ? sec.clVal : dim.key === 'turbidity' ? sec.turbVal : ''
                return (
                  <div key={dim.key} className="t50-sec-tile" style={{ background: m.bg, borderColor: m.bd }}>
                    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                      <span style={{ fontWeight: 600, fontSize: 13, color: '#0f172a', display: 'inline-flex', alignItems: 'center', gap: 6 }}>
                        <BizIcon n={dim.icon} s={14} c={m.fg} />{dim.label}
                      </span>
                      <span style={{ display: 'inline-flex', alignItems: 'center', gap: 5, fontSize: 11, fontWeight: 600, color: m.fg }}>
                        <i style={{ width: 8, height: 8, borderRadius: '50%', background: m.dot, display: 'inline-block' }} />
                        {m.label}
                      </span>
                    </div>
                    <div style={{ fontSize: 12, color: '#475569' }}>{extra ? `当前实测：${extra}` : dim.desc}</div>
                  </div>
                )
              })}
            </div>
          </Card>

          <Card title="白天恒压 vs 夜间低谷降压对比与能耗成效" icon="gauge" style={{ marginBottom: 14 }}>
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, 1fr)', gap: 10 }}>
              <div style={{ background: '#eff6ff', borderRadius: 8, padding: 12 }}>
                <div className="biz-muted" style={{ fontSize: 12 }}>白天恒压设定</div>
                <div style={{ fontSize: 20, fontWeight: 700, color: '#1d4ed8', ...NUM_STYLE }}>{showN(rm.targetPressureMpa, 2)} <small style={{ fontSize: 12 }}>MPa</small></div>
              </div>
              <div style={{ background: '#ecfdf5', borderRadius: 8, padding: 12 }}>
                <div className="biz-muted" style={{ fontSize: 12 }}>夜间低谷降压</div>
                <div style={{ fontSize: 20, fontWeight: 700, color: '#047857', ...NUM_STYLE }}>{showN(rm.nightPressureMpa, 2)} <small style={{ fontSize: 12 }}>MPa</small></div>
              </div>
              <div style={{ background: '#f5f3ff', borderRadius: 8, padding: 12 }}>
                <div className="biz-muted" style={{ fontSize: 12 }}>夜间降压节电率</div>
                <div style={{ fontSize: 20, fontWeight: 700, color: '#6d28d9', ...NUM_STYLE }}>{showPct(rm.energySavePct, 2)}</div>
              </div>
              <div style={{ background: rm.cleanOverdue ? '#fef2f2' : '#f0f9ff', borderRadius: 8, padding: 12 }}>
                <div className="biz-muted" style={{ fontSize: 12 }}>距下次强制清洗</div>
                <div style={{ fontSize: 20, fontWeight: 700, color: rm.cleanOverdue ? '#dc2626' : '#0369a1', ...NUM_STYLE }}>
                  {rm.cleanOverdue ? `超${Math.abs(rm.cleanDaysRemaining)}` : rm.cleanDaysRemaining} <small style={{ fontSize: 12 }}>天</small>
                </div>
              </div>
            </div>
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(2, 1fr)', gap: '8px 16px', marginTop: 12, fontSize: 13 }}>
              <div><span className="biz-muted">水泵机组：</span><b>{rm.pumpUnitSpec || '--'}</b></div>
              <div><span className="biz-muted">供水分区：</span><b>{rm.supplyZones || '--'}</b></div>
              <div><span className="biz-muted">水箱规模：</span><b>{rm.tankCount} 座 · {showN(rm.tankVolM3, 1)} m³</b></div>
              <div><span className="biz-muted">设计户数：</span><b>{rm.designHouseholds} 户</b></div>
              <div><span className="biz-muted">移交资金：</span><b>{showN(rm.handoverFundWan, 2)} 万元</b></div>
              <div><span className="biz-muted">上次/下次清洗：</span><b>{rm.lastCleanDate} → {rm.nextCleanDueDate}</b></div>
            </div>
          </Card>

          <Card title={`历次五步洗消与 CMA 复检记录（${cleanRecords.length} 条）`} icon="flask" flush>
            <Table
              rows={cleanRecords}
              empty="暂无洗消记录"
              columns={[
                { k: 'cleanCode', t: '记录编号', w: 128 },
                { k: 'cleanDate', t: '清洗日期', w: 96 },
                { k: 'soak', t: '浓度 / 浸泡', w: 118, num: true, r: c => <span style={NUM_STYLE}>{showN(c.soakClMgL, 1)}mg/L · {c.soakMinutes}m</span> },
                { k: 'rinse', t: '浊度 / 余氯', w: 118, num: true, r: c => <span style={NUM_STYLE}>{showN(c.rinseTurbidityNtu, 2)} / {showN(c.rinseClMgL, 2)}</span> },
                { k: 'coliformPass', t: '大肠菌群', w: 80, r: c => <Tag c={c.coliformPass ? 'green' : 'red'}>{c.coliformPass ? '未检出' : '不合格'}</Tag> },
                { k: 'labReportNo', t: 'CMA报告号', w: 132 },
                { k: 'cleanStatus', t: '结论', w: 92, r: c => <Tag c={CLEAN_STATUS_META[c.cleanStatus]?.[0] || 'gray'}>{CLEAN_STATUS_META[c.cleanStatus]?.[1]}</Tag> },
              ]}
            />
          </Card>

          <div style={{ marginTop: 14 }}>
            <AttachPanel bizType="sec_clean" bizId={rm.id} plantId={rm.plantId} canEdit={canEdit} title="佐证附件与影像留档" />
          </div>
        </>}
      </Drawer>
    )}
  </Card>
}

// ---------------------------------------------------------------- Tab 3：水箱五步洗消汇总与规范看板

function CleanOverviewTab({ topPlantId, onOpenRoom }) {
  const st = useLoad(() => biz.get('/t50-supply-eng/sec-rooms', { plantId: topPlantId, page: 1, size: 50 }), [topPlantId])
  const rooms = st.data?.list || []
  const overdueRooms = rooms.filter(r => r.cleanOverdue)
  const soonRooms = rooms.filter(r => !r.cleanOverdue && r.cleanDaysRemaining <= 30)

  const cols = [
    { k: 'roomCode', t: '泵房编码', w: 116 },
    { k: 'communityName', t: '小区名称', w: 160 },
    { k: 'districtName', t: '区县', w: 92 },
    { k: 'tankVolM3', t: '水箱容积(m³)', w: 110, num: true, r: r => <span style={NUM_STYLE}>{showN(r.tankVolM3, 1)}</span> },
    { k: 'lastCleanDate', t: '上次清洗日期', w: 112 },
    { k: 'nextCleanDueDate', t: '强制到期日期', w: 112 },
    { k: 'status', t: '周期健康状态', w: 140, r: r => (
      r.cleanOverdue
        ? <Tag c="red" dot>超期 {Math.abs(r.cleanDaysRemaining)} 天</Tag>
        : r.cleanDaysRemaining <= 30
          ? <Tag c="orange" dot>临期余 {r.cleanDaysRemaining} 天</Tag>
          : <Tag c="green" dot>正常余 {r.cleanDaysRemaining} 天</Tag>
    ) },
    { k: 'cleanCount', t: '累计洗消', w: 90, num: true, r: r => <span style={NUM_STYLE}>{r.cleanCount} 次</span> },
    { k: 'maintLeader', t: '责任班长', w: 96 },
  ]

  return <Card title="二次供水水箱五步洗消合规监管看板" icon="flask" sub="每半年（180天）强制执行一次放空、刷洗、消毒浸泡、清水冲洗与 CMA 第三方水质复检" flush
    ext={<Btn sm kind="pri" icon="shield" onClick={onOpenRoom}>前往泵房登记洗消</Btn>}
  >
    <div style={{ padding: '12px 16px', display: 'grid', gridTemplateColumns: 'repeat(3, 1fr)', gap: 12, borderBottom: '1px solid #eef2f6' }}>
      <div style={{ background: '#fef2f2', border: '1px solid #fecaca', borderRadius: 8, padding: 12 }}>
        <div style={{ fontSize: 12, color: '#991b1b' }}>超期未洗消（严禁延时）</div>
        <div style={{ fontSize: 22, fontWeight: 700, color: '#dc2626', ...NUM_STYLE }}>{overdueRooms.length} <small style={{ fontSize: 12 }}>座泵房</small></div>
      </div>
      <div style={{ background: '#fffbeb', border: '1px solid #fde68a', borderRadius: 8, padding: 12 }}>
        <div style={{ fontSize: 12, color: '#92400e' }}>30日内临期预警</div>
        <div style={{ fontSize: 22, fontWeight: 700, color: '#d97706', ...NUM_STYLE }}>{soonRooms.length} <small style={{ fontSize: 12 }}>座泵房</small></div>
      </div>
      <div style={{ background: '#ecfdf5', border: '1px solid #a7f3d0', borderRadius: 8, padding: 12 }}>
        <div style={{ fontSize: 12, color: '#065f46' }}>五步消毒硬指标</div>
        <div style={{ fontSize: 13, fontWeight: 700, color: '#047857', marginTop: 4 }}>游离氯 ≥50mg/L · 浸泡 ≥30min · 浊度 ≤1.0NTU</div>
      </div>
    </div>
    <Table columns={cols} rows={rooms} loading={st.loading} empty="暂无水箱洗消计划数据" />
  </Card>
}
