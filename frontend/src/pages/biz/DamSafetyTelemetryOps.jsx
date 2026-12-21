import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, PlantSelect, Tabs, Table, Card, Stat,
  FilterBar, Tag, Btn, Modal, Field, Input, Select, Area, Check, fmtT, fmtN, toast,
} from './kit'

const BASE = '/t79-dam-telemetry'

const STATUS_LABEL = {
  正常监测: '正常监测',
  红警锁定: '红警锁定',
  停用: '停用',
  红警待核: '红警待核',
  已销警: '已销警',
  待双签: '待双签',
  已锁定: '已锁定',
}

const STATUS_TONE = {
  正常监测: 'green',
  红警锁定: 'red',
  停用: 'gray',
  红警待核: 'red',
  已销警: 'green',
  待双签: 'purple',
  已锁定: 'blue',
}

const METRIC_OPTIONS = [
  { v: '渗压', n: '渗压（kPa）' },
  { v: '水平位移', n: '水平位移（mm）' },
  { v: '沉降', n: '沉降（mm）' },
  { v: '渗流量', n: '渗流量（L/s）' },
]

const showStatus = v => STATUS_LABEL[v] || '其他状态'
const parseReqNum = v => (String(v ?? '').trim() === '' ? NaN : Number(v))

function currentQuarter() {
  const d = new Date()
  const q = Math.floor(d.getMonth() / 3) + 1
  return `${d.getFullYear()}-Q${q}`
}

export default function DamSafetyTelemetryOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('sensors')
  const [modal, setModal] = useState('')
  const [closeTarget, setCloseTarget] = useState(null)
  const [closeNote, setCloseNote] = useState('')
  const [run, busy] = useAct()

  const [form, setForm] = useState({
    plantId: '',
    sensorCode: '',
    sensorName: '',
    metricType: '渗压',
    warnThreshold: '80',
    redThreshold: '100',
    sensorId: '',
    readingNo: '',
    value: '',
    isManualCheck: false,
    quarter: currentQuarter(),
    archiveNo: '',
  })

  const setField = (k, v) => setForm(prev => ({ ...prev, [k]: v }))

  const sensorsSt = useLoad(() => biz.get(`${BASE}/sensors`, { plantId }), [plantId])
  const readingsSt = useLoad(() => biz.get(`${BASE}/readings`, { plantId }), [plantId])
  const alarmsSt = useLoad(() => biz.get(`${BASE}/alarms`, { plantId }), [plantId])
  const archivesSt = useLoad(() => biz.get(`${BASE}/archives`, { plantId }), [plantId])

  const sensors = sensorsSt.data?.list || []
  const readings = readingsSt.data?.list || []
  const alarms = alarmsSt.data?.list || []
  const archives = archivesSt.data?.list || []

  const sensorMap = useMemo(() => {
    const m = new Map()
    sensors.forEach(s => m.set(Number(s.id), s))
    return m
  }, [sensors])

  const reloadAll = () => {
    sensorsSt.reload()
    readingsSt.reload()
    alarmsSt.reload()
    archivesSt.reload()
  }

  const openModal = kind => {
    const defaultPlant = String(plantId || plants[0]?.id || '')
    const scopedSensors = sensors.filter(s => !defaultPlant || Number(s.plantId) === Number(defaultPlant))
    setForm({
      plantId: defaultPlant,
      sensorCode: '',
      sensorName: '',
      metricType: '渗压',
      warnThreshold: '80',
      redThreshold: '100',
      sensorId: scopedSensors[0] ? String(scopedSensors[0].id) : '',
      readingNo: '',
      value: '',
      isManualCheck: false,
      quarter: currentQuarter(),
      archiveNo: '',
    })
    setModal(kind)
  }

  useEffect(() => {
    if (modal && !form.plantId && plants.length > 0) {
      const defPlant = String(plantId || plants[0]?.id || '')
      if (!defPlant) return
      const scoped = sensors.filter(s => Number(s.plantId) === Number(defPlant))
      setForm(prev => ({
        ...prev,
        plantId: defPlant,
        sensorId: prev.sensorId || (scoped[0] ? String(scoped[0].id) : ''),
      }))
    }
  }, [modal, form.plantId, plants, plantId, sensors])

  const sensorOptions = useMemo(() => {
    const scoped = sensors.filter(s => !form.plantId || Number(s.plantId) === Number(form.plantId))
    return scoped.map(s => ({
      v: String(s.id),
      n: `${s.sensorName}（${s.sensorCode} · ${showStatus(s.status)}）`,
    }))
  }, [sensors, form.plantId])

  const sensorLabel = id => {
    const s = sensorMap.get(Number(id))
    return s ? `${s.sensorName}（${s.sensorCode}）` : `#${id || '--'}`
  }

  const handleSubmit = async () => {
    const p = Number(form.plantId)
    if (!p) {
      toast.err('请先选择归属厂站')
      return
    }
    let ok
    if (modal === 'sensor') {
      const warn = parseReqNum(form.warnThreshold)
      const red = parseReqNum(form.redThreshold)
      if (!form.sensorCode.trim() || !form.sensorName.trim()) {
        toast.err('请填写测点编码与测点名称')
        return
      }
      if (!Number.isFinite(warn) || !Number.isFinite(red) || red <= warn) {
        toast.err('预警阈值与红警阈值均不能为空且红警阈值必须严格大于预警阈值')
        return
      }
      ok = await run(() => biz.post(`${BASE}/sensors`, {
        plantId: p,
        sensorCode: form.sensorCode.trim(),
        sensorName: form.sensorName.trim(),
        metricType: form.metricType,
        warnThreshold: warn,
        redThreshold: red,
      }), '大坝监测测点已登记')
    } else if (modal === 'reading') {
      const sid = Number(form.sensorId)
      const val = parseReqNum(form.value)
      if (!sid) {
        toast.err('请选择关联监测测点')
        return
      }
      if (!form.readingNo.trim()) {
        toast.err('请填写读数单号')
        return
      }
      if (!Number.isFinite(val)) {
        toast.err('请填写有效的实测数值')
        return
      }
      ok = await run(() => biz.post(`${BASE}/readings`, {
        plantId: p,
        sensorId: sid,
        readingNo: form.readingNo.trim(),
        value: val,
        isManualCheck: !!form.isManualCheck,
      }), form.isManualCheck ? '人工复测读数已提交' : '监测读数已录入')
    } else if (modal === 'archive') {
      if (!form.quarter.trim() || !form.archiveNo.trim()) {
        toast.err('请填写归档季度与归档编号')
        return
      }
      ok = await run(() => biz.post(`${BASE}/archives`, {
        plantId: p,
        quarter: form.quarter.trim(),
        archiveNo: form.archiveNo.trim(),
      }), '季度安全归档草单已创建')
    }
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const openCloseModal = row => {
    setCloseTarget(row)
    setCloseNote('')
  }

  const handleCloseAlarm = async () => {
    if (!closeTarget) return
    const ok = await run(
      () => biz.put(`${BASE}/alarms/${closeTarget.id}/close`, { closeNote: closeNote.trim() }),
      '红警复测核验通过，异人双签销警成功',
    )
    if (ok) {
      setCloseTarget(null)
      setCloseNote('')
      reloadAll()
    }
  }

  const handleLockArchive = async row => {
    const ok = await run(
      () => biz.put(`${BASE}/archives/${row.id}/lock`, {}),
      '季度安全归档异人双签锁定成功',
    )
    if (ok) reloadAll()
  }

  const stats = {
    totalSensors: sensors.length,
    lockedSensors: sensors.filter(s => s.status === '红警锁定').length,
    openAlarms: alarms.filter(a => a.status === '红警待核').length,
    manualReadings: readings.filter(r => r.isManualCheck).length,
    pendingArchives: archives.filter(a => a.status === '待双签').length,
  }

  const sensorCols = [
    { k: 'sensorCode', t: '测点编码' },
    { k: 'sensorName', t: '测点名称' },
    { k: 'metricType', t: '监测指标', r: r => <Tag c="blue">{r.metricType || '未分类'}</Tag> },
    { k: 'warnThreshold', t: '预警阈值', num: true, r: r => fmtN(r.warnThreshold, 2) },
    { k: 'redThreshold', t: '红警阈值', num: true, r: r => fmtN(r.redThreshold, 2) },
    { k: 'lastAlarmAt', t: '最近红警时间', r: r => fmtT(r.lastAlarmAt) },
    { k: 'status', t: '测点状态', r: r => <Tag c={STATUS_TONE[r.status] || 'gray'}>{showStatus(r.status)}</Tag> },
  ]

  const readingCols = [
    { k: 'readingNo', t: '读数单号' },
    { k: 'sensorId', t: '监测测点', r: r => sensorLabel(r.sensorId) },
    { k: 'value', t: '实测数值', num: true, r: r => fmtN(r.value, 2) },
    { k: 'isManualCheck', t: '采集方式', r: r => <Tag c={r.isManualCheck ? 'purple' : 'blue'}>{r.isManualCheck ? '人工复测' : '自动遥测'}</Tag> },
    { k: 'passed', t: '阈值判定', r: r => <Tag c={r.passed ? 'green' : 'red'}>{r.passed ? '未超红线' : '超红线锁点'}</Tag> },
    { k: 'measuredAt', t: '采集时间', r: r => fmtT(r.measuredAt) },
    { k: 'operator', t: '操作人' },
  ]

  const alarmCols = [
    { k: 'alarmNo', t: '红警单号' },
    { k: 'sensorId', t: '告警测点', r: r => sensorLabel(r.sensorId) },
    { k: 'readingId', t: '触发读数ID', num: true },
    { k: 'peakValue', t: '超限峰值', num: true, r: r => fmtN(r.peakValue, 2) },
    { k: 'creator', t: '告警触发人' },
    { k: 'reviewer', t: '销警复核人', r: r => r.reviewer || '--' },
    { k: 'closeNote', t: '销警说明', r: r => r.closeNote || '--' },
    { k: 'status', t: '告警状态', r: r => <Tag c={STATUS_TONE[r.status] || 'gray'}>{showStatus(r.status)}</Tag> },
    {
      k: 'op',
      t: '销警操作',
      r: r => r.status === '红警待核' ? (
        <Btn sm kind="ok" loading={busy} onClick={() => openCloseModal(r)}>复测销警</Btn>
      ) : fmtT(r.closedAt),
    },
  ]

  const archiveCols = [
    { k: 'archiveNo', t: '归档编号' },
    { k: 'quarter', t: '归档季度' },
    { k: 'readingCount', t: '季度读数数', num: true },
    {
      k: 'openAlarmCount',
      t: '未销警红警',
      num: true,
      r: r => <Tag c={Number(r.openAlarmCount) > 0 ? 'red' : 'green'}>{Number(r.openAlarmCount) || 0}</Tag>,
    },
    { k: 'creator', t: '归档发起人' },
    { k: 'approver', t: '双签审批人', r: r => r.approver || '--' },
    { k: 'status', t: '归档状态', r: r => <Tag c={STATUS_TONE[r.status] || 'gray'}>{showStatus(r.status)}</Tag> },
    {
      k: 'op',
      t: '归档操作',
      r: r => r.status === '待双签' ? (
        <Btn sm kind="ok" loading={busy} onClick={() => handleLockArchive(r)}>双签锁定</Btn>
      ) : fmtT(r.lockedAt),
    },
  ]

  const activeState = { sensors: sensorsSt, readings: readingsSt, alarms: alarmsSt, archives: archivesSt }[tab]
  const activeRows = { sensors, readings, alarms, archives }[tab]
  const activeCols = { sensors: sensorCols, readings: readingCols, alarms: alarmCols, archives: archiveCols }[tab]

  const tabCreateKind = { sensors: 'sensor', readings: 'reading', alarms: 'reading', archives: 'archive' }[tab]
  const modalMeta = {
    sensor: { title: '登记大坝安全监测测点', action: '新增监测测点' },
    reading: { title: '录入监测读数 / 人工复测', action: '录入监测读数' },
    archive: { title: '发起季度安全监测归档', action: '发起季度归档' },
  }

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">水库大坝安全监测与红警复测销警</h2>
          <p className="biz-muted">测点预警/红警阈值管控、超红线自动锁点生警、锁后人工合格复测异人双签销警与无未销警季度归档锁定</p>
        </div>
        <Btn kind="pri" onClick={() => openModal(tabCreateKind)}>+ {modalMeta[tabCreateKind].action}</Btn>
      </div>

      <FilterBar right={<Btn sm kind="soft" onClick={reloadAll}>刷新数据</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <div className="biz-stats">
        <Stat k="监测测点总数" v={stats.totalSensors} unit="个" tone="blue" />
        <Stat k="红警锁定测点" v={stats.lockedSensors} unit="个" color={stats.lockedSensors > 0 ? '#ef4444' : undefined} tone="red" />
        <Stat k="红警待核告警" v={stats.openAlarms} unit="条" color={stats.openAlarms > 0 ? '#d97706' : undefined} tone="orange" />
        <Stat k="人工复测记录" v={stats.manualReadings} unit="次" tone="aqua" />
        <Stat k="待双签归档" v={stats.pendingArchives} unit="份" tone="purple" />
      </div>

      <Card title="大坝安全监测运营台账">
        {activeState.error && <div className="biz-alert biz-err">{activeState.error}</div>}
        <Tabs
          items={[
            { k: 'sensors', n: '监测测点台账', c: sensors.length },
            { k: 'readings', n: '监测与复测读数', c: readings.length },
            { k: 'alarms', n: '超限红警销警', c: stats.openAlarms },
            { k: 'archives', n: '季度安全归档', c: stats.pendingArchives },
          ]}
          value={tab}
          onChange={setTab}
        />
        <Table columns={activeCols} rows={activeRows} loading={activeState.loading} empty="当前筛选范围暂无大坝监测记录" />
      </Card>

      {modal && (
        <Modal
          title={modalMeta[modal].title}
          onClose={() => setModal('')}
          footer={(
            <>
              <Btn kind="soft" onClick={() => setModal('')}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={handleSubmit}>确认提交</Btn>
            </>
          )}
        >
          <Field label="归属厂站" req>
            <PlantSelect
              all="请选择归属厂站"
              plants={plants}
              value={form.plantId}
              onChange={v => setForm(prev => ({ ...prev, plantId: v, sensorId: '' }))}
            />
          </Field>

          {modal === 'sensor' && (
            <>
              <Field label="测点编码" req>
                <Input placeholder="例如 DT-SNS-001" value={form.sensorCode} onChange={v => setField('sensorCode', v)} />
              </Field>
              <Field label="测点名称" req>
                <Input placeholder="输入大坝监测断面与测点名称" value={form.sensorName} onChange={v => setField('sensorName', v)} />
              </Field>
              <Field label="监测指标类型" req>
                <Select value={form.metricType} onChange={v => setField('metricType', v)} options={METRIC_OPTIONS} />
              </Field>
              <Field label="预警阈值" req>
                <Input type="number" step="0.01" value={form.warnThreshold} onChange={v => setField('warnThreshold', v)} />
              </Field>
              <Field label="红警阈值" req hint="红警阈值必须严格大于预警阈值，读数超过红警阈值将自动锁点生警">
                <Input type="number" step="0.01" value={form.redThreshold} onChange={v => setField('redThreshold', v)} />
              </Field>
            </>
          )}

          {modal === 'reading' && (
            <>
              <Field label="关联监测测点" req>
                <Select
                  all="请选择监测测点"
                  value={form.sensorId}
                  onChange={v => setField('sensorId', v)}
                  options={sensorOptions}
                />
              </Field>
              <Field label="读数单号" req>
                <Input placeholder="例如 DT-RD-2026-001" value={form.readingNo} onChange={v => setField('readingNo', v)} />
              </Field>
              <Field label="实测数值" req hint="采集时间与是否超红线由服务端实时判定，超限自动锁定测点">
                <Input type="number" step="0.01" placeholder="输入实测监测数值" value={form.value} onChange={v => setField('value', v)} />
              </Field>
              <Field label="复测属性">
                <Check checked={form.isManualCheck} onChange={v => setField('isManualCheck', v)}>
                  本次为现场人工复测读数（仅锁后人工合格复测可用于红警销警）
                </Check>
              </Field>
            </>
          )}

          {modal === 'archive' && (
            <>
              <Field label="归档季度" req hint="格式为 YYYY-Q1 至 YYYY-Q4，如 2026-Q4">
                <Input placeholder="例如 2026-Q4" value={form.quarter} onChange={v => setField('quarter', v)} />
              </Field>
              <Field label="归档编号" req hint="同厂站同季度仅允许生成一份归档；存在未销警红警时禁止双签锁定">
                <Input placeholder="例如 DT-ARC-2026-Q4" value={form.archiveNo} onChange={v => setField('archiveNo', v)} />
              </Field>
            </>
          )}
        </Modal>
      )}

      {closeTarget && (
        <Modal
          title={`异人双签销警 · ${closeTarget.alarmNo}`}
          onClose={() => setCloseTarget(null)}
          footer={(
            <>
              <Btn kind="soft" onClick={() => setCloseTarget(null)}>取消</Btn>
              <Btn kind="ok" loading={busy} onClick={handleCloseAlarm}>确认双签销警</Btn>
            </>
          )}
        >
          <div className="biz-muted" style={{ marginBottom: 12 }}>
            告警测点：{sensorLabel(closeTarget.sensorId)} · 超限峰值：{fmtN(closeTarget.peakValue, 2)} · 告警触发人：{closeTarget.creator || '--'}
          </div>
          <Field label="销警复核说明" hint="服务端将核验锁后人工合格复测记录，且复核人须不同于告警触发人与人工复测操作人">
            <Area
              rows={3}
              placeholder="填写现场人工复测核验结论及恢复监测意见"
              value={closeNote}
              onChange={setCloseNote}
            />
          </Field>
        </Modal>
      )}
    </div>
  )
}
