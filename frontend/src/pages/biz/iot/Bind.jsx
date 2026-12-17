import React, { useMemo, useState } from 'react'
import { http } from '../../../api'
import { useLoad, useQS, useBiz, Card, Btn, Tag, Loading, Table, Pager, Drawer, Field, Input, Select, Search, toast } from '../kit'
import { loadAll, checkPlant, unboundAlarmPoints } from './diagnostics'

const TARGETS = [{ v: 'monitor', n: '监测点' }, { v: 'device', n: '设备读数' }, { v: 'metric', n: '厂级指标' }]
const AGGS = [{ v: 'last', n: '最新' }, { v: 'avg', n: '平均' }, { v: 'sum', n: '求和' }, { v: 'integral', n: '积分' }]
const empty = { iotCode: '', propCode: '', productKey: '', target: 'monitor', targetId: '', targetCode: '', agg: 'last' }

export default function Bind() {
  const bizCtx = useBiz()
  const can = bizCtx?.can?.('iot.bind.edit')
  const [qs, setQs] = useQS()
  const device = qs('device')
  const target = qs('target')
  const kw = qs('kw')
  const alarmFilter = qs('alarm')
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
  const refresh = () => { list.reload(); diagnostics.reload() }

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
      {diagnostics.error && <div role="alert" style={{ color: '#b45309', marginTop: 8 }}>核验数据加载失败：{diagnostics.error} <Btn sm onClick={diagnostics.reload}>重试核验</Btn></div>}
    </Card>
    <Card flush title="点位映射" ext={<>
      <Search value={device} onChange={v => pick({ device: v })} placeholder="设备码" />
      <Select value={target} onChange={v => pick({ target: v })} all="全部目标" options={TARGETS} />
      <Search value={kw} onChange={v => pick({ kw: v })} placeholder="属性或目标编码" />
      {can && <Btn sm kind="pri" icon="plus" onClick={() => setEdit({ ...empty })}>新增映射</Btn>}
      <Btn sm icon="refresh" onClick={refresh}>刷新</Btn>
    </>}>
      {!rows ? <Loading st={list} /> : <>
        <Table rows={rows.list} empty="暂无映射" columns={[
          { k: 'iotCode', t: '设备', r: r => <span className="iot-cell-clip" title={r.iotCode}>{r.iotCode}</span> },
          { k: 'propCode', t: '属性', r: r => <span className="iot-cell-clip" title={r.propCode}>{r.propCode}</span> },
          { k: 'plantName', t: '厂站', r: r => r.plantName || '--' },
          { k: 'plantCheck', t: '同厂站归属核验', r: r => {
            const check = diagnosticData ? checkPlant(r, diagnosticData.points, diagnosticData.devices) : { label: '待核验', color: 'orange' }
            return <Tag c={check.color}>{check.label}</Tag>
          } },
          { k: 'target', t: '目标', r: r => TARGETS.find(x => x.v === r.target)?.n || r.target },
          { k: 'targetCode', t: '目标编码', r: r => <span className="iot-cell-clip" title={r.targetCode}>{r.targetCode}</span> },
          { k: 'targetId', t: '目标 ID', num: true },
          { k: 'agg', t: '聚合', r: r => AGGS.find(x => x.v === r.agg)?.n || r.agg },
          ...(can ? [{ k: 'op', t: '操作', r: r => <span onClick={e => e.stopPropagation()}>
            <Btn sm kind="link" onClick={() => setEdit({ ...r, targetId: String(r.targetId ?? '') })}>编辑</Btn>
            <Btn sm kind="link" onClick={() => remove(r)}>删除</Btn>
          </span> }] : []),
        ]} />
        <Pager page={page} size={20} total={rows.total} onChange={setPage} />
      </>}
    </Card>
    <Card title="告警点绑定排查" ext={<Select value={alarmFilter} onChange={v => setQs({ alarm: v })} all="全部配置阈值告警点" options={[{ v: 'unbound', n: '无绑定告警点' }]} />}>
      <p className="biz-muted">按当前组织阈值大于 0 的监测点排查采集映射，非实时告警事件；跨厂站或目标 ID / 编码不符的映射不计为有效绑定。{diagnosticData && <> 待补绑定 {missing.length} 处。</>}</p>
      {!diagnosticData ? diagnostics.error ? <div className="biz-muted">核验未完成，请重试后查看排查结果。</div> : <Loading st={diagnostics} /> : <Table rows={alarmPoints} maxH={320} empty={alarmFilter === 'unbound' ? '当前范围无缺失绑定的阈值告警点' : '当前范围无配置阈值的告警点'} columns={[
        { k: 'code', t: '监测点编码' }, { k: 'name', t: '点位' }, { k: 'plantId', t: '厂站 ID' },
        { k: 'limit', t: '告警阈值', r: p => p.limit + ' ' + (p.unit || '') },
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
