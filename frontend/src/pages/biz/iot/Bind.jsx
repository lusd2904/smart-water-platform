import React, { useMemo, useState } from 'react'
import { http } from '../../../api'
import { useLoad, useQS, useBiz, Card, Btn, Tag, Loading, Table, Pager, Drawer, Field, Input, Select, Search, toast, today } from '../kit'
import { exportCsv, NUM_STYLE } from '../ReportMonthly'
import { loadAll, checkPlant, unboundAlarmPoints } from './diagnostics'

const TARGETS = [{ v: 'monitor', n: '监测点' }, { v: 'device', n: '设备读数' }, { v: 'metric', n: '厂级指标' }]
const AGGS = [{ v: 'last', n: '最新' }, { v: 'avg', n: '平均' }, { v: 'sum', n: '求和' }, { v: 'integral', n: '积分' }]
const empty = { iotCode: '', propCode: '', productKey: '', target: 'monitor', targetId: '', targetCode: '', agg: 'last' }
const csvVal = v => (v == null || v === '' ? '--' : v)
const checkStatusText = check => (check.color === 'red' ? '异常' : check.color === 'orange' ? '待核验' : '正常')
const matchesBindFilter = (r, { device, target, kw }) => {
  if (device && String(r.iotCode || '') !== device.trim()) return false
  if (target && r.target !== target) return false
  if (kw) {
    const q = kw.trim().toLowerCase()
    if (![r.iotCode, r.propCode, r.targetCode].some(v => String(v || '').toLowerCase().includes(q))) return false
  }
  return true
}

export default function Bind() {
  const bizCtx = useBiz()
  const can = bizCtx?.can?.('iot.bind.edit')
  const [qs, setQs] = useQS()
  const device = qs('device')
  const target = qs('target')
  const kw = qs('kw')
  const alarmFilter = qs('alarm')
  const issueFilter = qs('issue')
  const [page, setPage] = useState(1)
  const [edit, setEdit] = useState(null)
  const [saving, setSaving] = useState(false)
  const list = useLoad(() => http.get('/iot/binds', { params: { device, target, keyword: kw, page, size: 20 } }), [device, target, kw, page])
  const diagnostics = useLoad(async () => {
    const [bindings, points, devices] = await Promise.all([loadAll('/iot/binds'), loadAll('/monitor/points', 500), loadAll('/devices', 500)])
    return { bindings, points, devices }
  }, [])
  const pick = p => { setPage(1); setQs(p) }
  const rows = list.data
  const diagnosticData = diagnostics.loading || diagnostics.error ? null : diagnostics.data
  const missing = useMemo(() => diagnosticData ? unboundAlarmPoints(diagnosticData.points, diagnosticData.bindings) : [], [diagnosticData])
  const missingIds = useMemo(() => new Set(missing.map(p => p.id)), [missing])
  const alarmPoints = alarmFilter === 'unbound' ? missing : (diagnosticData?.points || []).filter(p => Number(p.limit) > 0)

  const scopedBindings = useMemo(() => {
    if (!diagnosticData) return []
    return diagnosticData.bindings
      .filter(r => matchesBindFilter(r, { device, target, kw }))
      .map(r => ({ ...r, _check: checkPlant(r, diagnosticData.points, diagnosticData.devices) }))
  }, [diagnosticData, device, target, kw])

  const issueCounts = useMemo(() => {
    let abnormal = 0, pending = 0
    for (const r of scopedBindings) {
      if (r._check.color === 'red') abnormal += 1
      else if (r._check.color === 'orange') pending += 1
    }
    return { total: scopedBindings.length, abnormal, pending, issue: abnormal + pending }
  }, [scopedBindings])

  const filteredIssueBindings = useMemo(() => {
    if (!issueFilter) return scopedBindings
    if (issueFilter === 'abnormal') return scopedBindings.filter(r => r._check.color === 'red')
    if (issueFilter === 'pending') return scopedBindings.filter(r => r._check.color === 'orange')
    return scopedBindings.filter(r => r._check.color !== 'green')
  }, [scopedBindings, issueFilter])

  const visibleBindRows = useMemo(() => {
    if (!issueFilter) return rows?.list || []
    if (!diagnosticData) return []
    const start = (page - 1) * 20
    return filteredIssueBindings.slice(start, start + 20)
  }, [issueFilter, rows, diagnosticData, filteredIssueBindings, page])

  const visibleBindTotal = issueFilter ? filteredIssueBindings.length : (rows?.total ?? 0)
  const refresh = () => { list.reload(); diagnostics.reload() }

  const exportBindsCsv = () => {
    const sourceRows = diagnosticData ? filteredIssueBindings : (rows?.list || []).map(r => ({
      ...r,
      _check: { label: '待核验', color: 'orange' },
    }))
    if (!sourceRows.length) return
    exportCsv(
      `设备点位绑定与映射校验清单_${today()}.csv`,
      ['设备码', '属性码', '产品键', '所属厂站', '厂站ID', '核验结论', '同厂站归属核验', '目标类型', '目标编码', '目标ID', '聚合方式'],
      sourceRows.map(r => {
        const chk = r._check || (diagnosticData ? checkPlant(r, diagnosticData.points, diagnosticData.devices) : { label: '待核验', color: 'orange' })
        return [
          csvVal(r.iotCode),
          csvVal(r.propCode),
          csvVal(r.productKey),
          csvVal(r.plantName),
          csvVal(r.plantId),
          checkStatusText(chk),
          csvVal(chk.label),
          TARGETS.find(x => x.v === r.target)?.n || csvVal(r.target),
          csvVal(r.targetCode),
          csvVal(r.targetId),
          AGGS.find(x => x.v === r.agg)?.n || csvVal(r.agg),
        ]
      }),
    )
    toast.ok(`已导出 ${sourceRows.length} 条点位映射校验记录`)
  }

  const exportAlarmPointsCsv = () => {
    if (!alarmPoints.length) return
    exportCsv(
      `告警点绑定排查清单_${alarmFilter === 'unbound' ? '未绑定' : '全部阈值告警点'}_${today()}.csv`,
      ['监测点编码', '点位名称', '厂站ID', '告警阈值', '单位', '绑定状态'],
      alarmPoints.map(p => [
        csvVal(p.code),
        csvVal(p.name),
        csvVal(p.plantId),
        p.limit ?? '--',
        csvVal(p.unit),
        missingIds.has(p.id) ? '无有效绑定' : '已有同厂站绑定',
      ]),
    )
    toast.ok(`已导出 ${alarmPoints.length} 条告警点排查记录`)
  }

  const save = async () => {
    const body = {
      iotCode: edit.iotCode.trim(),
      propCode: edit.propCode.trim(),
      productKey: edit.productKey.trim(),
      target: edit.target,
      targetId: Number(edit.targetId) || 0,
      targetCode: edit.targetCode.trim(),
      agg: edit.agg || 'last',
    }
    setSaving(true)
    try {
      if (edit.id) await http.put(`/iot/binds/${edit.id}`, body)
      else await http.post('/iot/binds', body)
      toast.ok(edit.id ? '映射已更新' : '映射已新增')
      setEdit(null)
      list.reload()
      diagnostics.reload()
    } catch (e) {
      toast.err(e.message || '保存失败')
    } finally {
      setSaving(false)
    }
  }
  const remove = async row => {
    if (!window.confirm(`删除 ${row.iotCode} / ${row.propCode} 的映射？`)) return
    try {
      await http.delete(`/iot/binds/${row.id}`)
      toast.ok('映射已删除')
      list.reload()
      diagnostics.reload()
    } catch (e) {
      toast.err(e.message || '删除失败')
    }
  }

  return <>
    <Card title="同厂站归属核验提醒" ext={<Tag c="orange">保存前核对设备与目标厂站</Tag>}>
      <p className="biz-muted" style={{ margin: 0 }}>设备与目标须归属同一厂站；监测点编码须与目标 ID 对应，厂级指标的目标 ID 须为设备所属厂站。缺少目标或无访问权限时显示待核验；归属核验不代表数据质量通过。</p>
      {diagnosticData && <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6, marginTop: 10 }}>
        <button type="button" className={'biz-chip-f' + (!issueFilter && alarmFilter !== 'unbound' ? ' biz-on' : '')} onClick={() => pick({ issue: '', alarm: '' })}>
          全部映射 <b style={NUM_STYLE}>{issueCounts.total}</b>
        </button>
        <button type="button" className={'biz-chip-f' + (issueFilter === 'issue' ? ' biz-on' : '')} onClick={() => pick({ issue: issueFilter === 'issue' ? '' : 'issue' })}>
          异常/待核验 <b style={NUM_STYLE}>{issueCounts.issue}</b>
        </button>
        <button type="button" className={'biz-chip-f' + (issueFilter === 'abnormal' ? ' biz-on' : '')} onClick={() => pick({ issue: issueFilter === 'abnormal' ? '' : 'abnormal' })}>
          跨厂站/编码异常 <b style={NUM_STYLE}>{issueCounts.abnormal}</b>
        </button>
        <button type="button" className={'biz-chip-f' + (issueFilter === 'pending' ? ' biz-on' : '')} onClick={() => pick({ issue: issueFilter === 'pending' ? '' : 'pending' })}>
          待核验 <b style={NUM_STYLE}>{issueCounts.pending}</b>
        </button>
        <button type="button" className={'biz-chip-f' + (alarmFilter === 'unbound' ? ' biz-on' : '')} onClick={() => setQs({ alarm: alarmFilter === 'unbound' ? '' : 'unbound' })}>
          未绑定告警点 <b style={NUM_STYLE}>{missing.length}</b>
        </button>
      </div>}
      {diagnostics.error && <div role="alert" style={{ color: '#b45309', marginTop: 8 }}>核验数据加载失败：{diagnostics.error} <Btn sm onClick={diagnostics.reload}>重试核验</Btn></div>}
    </Card>
    <Card flush title="点位映射" ext={<>
      <Search value={device} onChange={v => pick({ device: v })} placeholder="设备码" />
      <Select value={target} onChange={v => pick({ target: v })} all="全部目标" options={TARGETS} />
      <Select value={issueFilter} onChange={v => pick({ issue: v })} all="全部核验状态" options={[
        { v: 'issue', n: '异常及待核验' },
        { v: 'abnormal', n: '仅跨厂站/编码异常' },
        { v: 'pending', n: '仅待核验' },
      ]} />
      <Search value={kw} onChange={v => pick({ kw: v })} placeholder="属性或目标编码" />
      <Btn sm icon="file" disabled={!(diagnosticData ? filteredIssueBindings.length : rows?.list?.length)} onClick={exportBindsCsv}>导出 CSV</Btn>
      {can && <Btn sm kind="pri" icon="plus" onClick={() => setEdit({ ...empty })}>新增映射</Btn>}
      <Btn sm icon="refresh" onClick={refresh}>刷新</Btn>
    </>}>
      {issueFilter && !diagnosticData ? <Loading st={diagnostics} /> : !rows && !issueFilter ? <Loading st={list} /> : <>
        <Table rows={visibleBindRows} empty={issueFilter ? '当前筛选下无异常或待核验映射' : '暂无映射'} columns={[
          { k: 'iotCode', t: '设备', r: r => <span className="iot-cell-clip" style={NUM_STYLE} title={r.iotCode}>{r.iotCode}</span> },
          { k: 'propCode', t: '属性', r: r => <span className="iot-cell-clip" style={NUM_STYLE} title={r.propCode}>{r.propCode}</span> },
          { k: 'plantName', t: '厂站', r: r => r.plantName || '--' },
          { k: 'plantCheck', t: '同厂站归属核验', r: r => {
            const check = r._check || (diagnosticData ? checkPlant(r, diagnosticData.points, diagnosticData.devices) : { label: '待核验', color: 'orange' })
            return <Tag c={check.color}>{check.label}</Tag>
          } },
          { k: 'target', t: '目标', r: r => TARGETS.find(x => x.v === r.target)?.n || r.target },
          { k: 'targetCode', t: '目标编码', r: r => <span className="iot-cell-clip" style={NUM_STYLE} title={r.targetCode}>{r.targetCode}</span> },
          { k: 'targetId', t: '目标 ID', num: true },
          { k: 'agg', t: '聚合', r: r => AGGS.find(x => x.v === r.agg)?.n || r.agg },
          ...(can ? [{ k: 'op', t: '操作', r: r => <span onClick={e => e.stopPropagation()}>
            <Btn sm kind="link" onClick={() => setEdit({ ...r, targetId: String(r.targetId ?? '') })}>编辑</Btn>
            <Btn sm kind="link" onClick={() => remove(r)}>删除</Btn>
          </span> }] : []),
        ]} />
        <Pager page={page} size={20} total={visibleBindTotal} onChange={setPage} />
      </>}
    </Card>
    <Card title="告警点绑定排查" ext={<>
      <Select value={alarmFilter} onChange={v => setQs({ alarm: v })} all="全部配置阈值告警点" options={[{ v: 'unbound', n: '无绑定告警点' }]} />
      <Btn sm icon="file" disabled={!alarmPoints.length} onClick={exportAlarmPointsCsv}>导出 CSV</Btn>
    </>}>
      <p className="biz-muted">按当前组织阈值大于 0 的监测点排查采集映射，非实时告警事件；跨厂站或目标 ID / 编码不符的映射不计为有效绑定。{diagnosticData && <> 待补绑定 <b style={NUM_STYLE}>{missing.length}</b> 处。</>}</p>
      {!diagnosticData ? diagnostics.error ? <div className="biz-muted">核验未完成，请重试后查看排查结果。</div> : <Loading st={diagnostics} /> : <Table rows={alarmPoints} maxH={320} empty={alarmFilter === 'unbound' ? '当前范围无缺失绑定的阈值告警点' : '当前范围无配置阈值的告警点'} columns={[
        { k: 'code', t: '监测点编码', r: p => <span style={NUM_STYLE}>{p.code}</span> }, { k: 'name', t: '点位' }, { k: 'plantId', t: '厂站 ID', num: true },
        { k: 'limit', t: '告警阈值', num: true, r: p => <span style={NUM_STYLE}>{p.limit + ' ' + (p.unit || '')}</span> },
        { k: 'binding', t: '绑定状态', r: p => <Tag c={missingIds.has(p.id) ? 'orange' : 'green'}>{missingIds.has(p.id) ? '无有效绑定' : '已有同厂站绑定'}</Tag> },
        ...(can ? [{ k: 'op', t: '操作', r: p => <Btn sm kind="link" onClick={() => setEdit({ ...empty, targetId: String(p.id), targetCode: p.code })}>补充映射</Btn> }] : []),
      ]} />}
    </Card>
    {edit && <Drawer title={edit.id ? '编辑映射' : '新增映射'} onClose={() => setEdit(null)} footer={<>
      <Btn onClick={() => setEdit(null)}>取消</Btn>
      <Btn kind="pri" loading={saving} onClick={save}>保存</Btn>
    </>}>
      <p className="biz-muted">同厂站归属核验：监测点 ID 与编码须对应；设备读数填写目标设备 ID 和读数属性码；厂级指标的目标 ID 填厂站 ID。保存后刷新核验状态。</p>
      <Field label="设备码" req><Input value={edit.iotCode} onChange={v => setEdit(s => ({ ...s, iotCode: v }))} /></Field>
      <Field label="属性码" req><Input value={edit.propCode} onChange={v => setEdit(s => ({ ...s, propCode: v }))} /></Field>
      <Field label="产品键" hint="留空则沿用设备的产品"><Input value={edit.productKey} onChange={v => setEdit(s => ({ ...s, productKey: v }))} /></Field>
      <Field label="目标类型" req><Select value={edit.target} onChange={v => setEdit(s => ({ ...s, target: v }))} options={TARGETS} /></Field>
      <Field label="目标 ID"><Input value={edit.targetId} onChange={v => setEdit(s => ({ ...s, targetId: v }))} /></Field>
      <Field label="目标编码" req><Input value={edit.targetCode} onChange={v => setEdit(s => ({ ...s, targetCode: v }))} /></Field>
      <Field label="聚合"><Select value={edit.agg} onChange={v => setEdit(s => ({ ...s, agg: v }))} options={AGGS} /></Field>
    </Drawer>}
  </>
}
