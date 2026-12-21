import React, { useEffect, useRef, useState } from 'react'
import { http } from '../../../api'
import { useLoad, useQS, useBiz, usePlants, Card, Tag, Btn, Tabs, Loading, Empty, Table, Pager, Drawer, Select, Search, BizChart, fmtN, fmtT, Field, Input, toast } from '../kit'
import { rateColor, pct, offlineText } from './format'
import F4Shadow from './F4Shadow'

const csvCell = value => {
  const text = String(value == null ? '' : value)
  return /[",\r\n]/.test(text) ? '"' + text.replaceAll('"', '""') + '"' : text
}
const download = (blob, filename) => {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  a.click()
  URL.revokeObjectURL(url)
}

export default function Device() {
  const [qs, setQs] = useQS()
  const product = qs('product'), online = qs('online'), kw = qs('kw'), code = qs('code')
  const [page, setPage] = useState(1)
  const prods = useLoad(() => http.get('/iot/products'), [])
  const plants = usePlants()
  const canEdit = !!useBiz()?.can?.('iot.bind.edit')
  const [edit, setEdit] = useState(null), [credentials, setCredentials] = useState(null)
  const [saving, setSaving] = useState(false), [csvBusy, setCsvBusy] = useState(false)
  const fileInput = useRef(null)
  const list = useLoad(() => http.get('/iot/devices', { params: { product, online, keyword: kw, page, size: 20 } }), [product, online, kw, page])
  const detail = useLoad(() => code ? http.get('/iot/devices/' + encodeURIComponent(code), { params: { n: 30 } }) : Promise.resolve(null), [code])
  const rows = list.data, d = detail.data
  const pick = values => { setPage(1); setQs(values) }
  const productOptions = (prods.data?.list || []).map(p => ({ v: p.key, n: p.name || p.key }))
  const plantOptions = (plants || []).map(p => ({ v: String(p.id), n: p.name || '厂站 ' + p.id }))

  const startCreate = () => setEdit({ mode: 'create', iotCode: '', name: '', productKey: productOptions[0]?.v || '', plantId: plantOptions[0]?.v || '', targetType: '', targetId: '', lng: '', lat: '', battery: 'false', credential: '' })
  const startEdit = row => setEdit({ mode: 'edit', iotCode: row.iotCode, name: row.name || '', productKey: row.productKey || '', plantId: String(row.plantId || ''), targetType: row.targetType || '', targetId: String(row.targetId || ''), lng: String(row.lng ?? ''), lat: String(row.lat ?? ''), battery: String(!!row.battery) })
  const saveDevice = async () => {
    if (!edit?.name.trim() || !edit.productKey || !edit.plantId || (edit.mode === 'create' && (!edit.iotCode.trim() || !edit.credential))) return toast.err('请填写设备码、名称、产品、厂站和注册凭据')
    const body = { iotCode: edit.iotCode.trim(), name: edit.name.trim(), productKey: edit.productKey, plantId: Number(edit.plantId), targetType: edit.targetType.trim(), targetId: Number(edit.targetId) || 0, lng: Number(edit.lng) || 0, lat: Number(edit.lat) || 0, battery: edit.battery === 'true' }
    if (edit.mode === 'create') body.secret = edit.credential
    setSaving(true)
    try {
      if (edit.mode === 'create') await http.post('/biz/iot/devices', body)
      else await http.put('/biz/iot/devices/' + encodeURIComponent(edit.iotCode), body)
      toast.ok(edit.mode === 'create' ? '设备已注册' : '设备信息已保存')
      setEdit(null); list.reload(); detail.reload()
    } catch (e) { toast.err(e.message || '设备信息保存失败') } finally { setSaving(false) }
  }
  const removeDevice = async row => {
    if (!window.confirm('注销设备 ' + row.iotCode + '？请先解除所有物联映射。')) return
    try { await http.delete('/biz/iot/devices/' + encodeURIComponent(row.iotCode)); toast.ok('设备已注销'); if (code === row.iotCode) setQs({ code: '' }); list.reload() }
    catch (e) { toast.err(e.message || '设备注销失败') }
  }
  const exportCSV = async () => {
    setCsvBusy(true)
    try {
      const result = await http.get('/biz/iot/devices/export', { params: { format: 'json' } })
      download(new Blob(['\ufeff', result.csv], { type: 'text/csv;charset=utf-8' }), 'iot-devices.csv')
    } catch (e) { toast.err(e.message || 'CSV 导出失败') } finally { setCsvBusy(false) }
  }
  const importCSV = async event => {
    const file = event.target.files?.[0]
    event.target.value = ''
    if (!file) return
    if (file.size > 1024 * 1024) return toast.err('单次 CSV 文件最大 1 MiB')
    setCsvBusy(true)
    try {
      const result = await http.post('/biz/iot/devices/import', await file.text(), { headers: { 'Content-Type': 'text/csv' } })
      setCredentials(result.credentials || [])
      toast.ok('已导入 ' + result.imported + ' 台设备；请保存本次生成的凭据清单')
      list.reload()
    } catch (e) { toast.err(e.message || 'CSV 导入失败') } finally { setCsvBusy(false) }
  }
  const downloadCredentials = () => {
    const lines = [['iotCode', 'credential'], ...(credentials || []).map(x => [x.iotCode, x.secret])].map(row => row.map(csvCell).join(','))
    download(new Blob(['\ufeff', lines.join('\r\n')], { type: 'text/csv;charset=utf-8' }), 'iot-device-credentials.csv')
  }

  return <>
    <Card flush title="设备" ext={<>
      <Select value={product} onChange={v => pick({ product: v })} all="全部产品" options={productOptions} />
      <Select value={online} onChange={v => pick({ online: v })} all="全部状态" options={[{ v: 'online', n: '在线' }, { v: 'offline', n: '离线' }]} />
      <Search value={kw} onChange={v => pick({ kw: v })} placeholder="设备码或名称" />
      {canEdit && <>
        <Btn sm onClick={exportCSV} loading={csvBusy}>导出 CSV</Btn>
        <Btn sm onClick={() => fileInput.current?.click()} loading={csvBusy}>导入 CSV</Btn>
        <Btn sm kind="pri" onClick={startCreate}>注册设备</Btn>
      </>}
      <Btn sm icon="refresh" onClick={list.reload}>刷新</Btn>
    </>}>
      <input ref={fileInput} type="file" accept=".csv,text/csv" hidden onChange={importCSV} />
      {!rows ? <Loading st={list} /> : <>
        <Table rows={rows.list} rowKey="iotCode" onRow={r => setQs({ code: r.iotCode })} selected={code} empty="没有符合条件的设备" columns={[
          { k: 'iotCode', t: '设备码', r: r => <span className="iot-cell-clip" title={r.iotCode}>{r.iotCode}</span> }, { k: 'name', t: '名称', r: r => <span className="iot-cell-clip" title={r.name}>{r.name}</span> }, { k: 'productName', t: '产品', r: r => <span className="iot-cell-clip" title={r.productName || r.productKey}>{r.productName || r.productKey}</span> },
          { k: 'plantName', t: '厂站', r: r => <span className="iot-cell-clip" title={r.plantName || '--'}>{r.plantName || '--'}</span> }, { k: 'online', t: '状态', r: r => <Tag c={r.online ? 'green' : 'red'}>{r.online ? '在线' : '离线'}</Tag> },
          { k: 'lastSeen', t: '最后上报', r: r => fmtT(r.lastSeen, true) }, { k: 'arrivalRate', t: '到报率', num: true, r: r => <span style={{ color: rateColor(r.arrivalRate) }}>{pct(r.arrivalRate)}%</span> },
          { k: 'validRate', t: '有效率', num: true, r: r => pct(r.validRate) + '%' },
          ...(canEdit ? [{ k: 'op', t: '维护', r: r => <span onClick={e => e.stopPropagation()}><Btn sm kind="link" onClick={() => startEdit(r)}>编辑</Btn><Btn sm kind="link" onClick={() => removeDevice(r)}>注销</Btn></span> }] : []),
        ]} />
        <Pager page={page} size={20} total={rows.total} onChange={setPage} />
      </>}
    </Card>
    {code && <DeviceDrawer key={code} code={code} d={d} detail={detail} canEdit={canEdit} onClose={() => setQs({ code: '' })} />}
    {edit && <Drawer title={edit.mode === 'create' ? '注册物联网设备' : '维护物联网设备'} sub={edit.mode === 'edit' ? edit.iotCode : '注册后产品键不可更改'} onClose={() => setEdit(null)} footer={<><Btn onClick={() => setEdit(null)}>取消</Btn><Btn kind="pri" loading={saving} onClick={saveDevice}>保存</Btn></>}>
      {edit.mode === 'create' && <Field label="设备码" req><Input value={edit.iotCode} onChange={v => setEdit(s => ({ ...s, iotCode: v }))} maxLength={40} /></Field>}
      <Field label="设备名称" req><Input value={edit.name} onChange={v => setEdit(s => ({ ...s, name: v }))} maxLength={96} /></Field>
      <Field label="产品" req><Select disabled={edit.mode === 'edit'} value={edit.productKey} onChange={v => setEdit(s => ({ ...s, productKey: v }))} options={productOptions} /></Field>
      <Field label="厂站" req><Select disabled={edit.mode === 'edit'} value={edit.plantId} onChange={v => setEdit(s => ({ ...s, plantId: v }))} options={plantOptions} /></Field>
      {edit.mode === 'create' && <Field label="注册凭据" req hint="服务端仅保存凭据摘要。"><Input type="password" autoComplete="new-password" value={edit.credential} onChange={v => setEdit(s => ({ ...s, credential: v }))} maxLength={256} /></Field>}
      <div className="biz-grid2"><Field label="目标类型"><Input value={edit.targetType} onChange={v => setEdit(s => ({ ...s, targetType: v }))} maxLength={16} /></Field><Field label="目标 ID"><Input type="number" min="0" value={edit.targetId} onChange={v => setEdit(s => ({ ...s, targetId: v }))} /></Field><Field label="经度"><Input type="number" value={edit.lng} onChange={v => setEdit(s => ({ ...s, lng: v }))} /></Field><Field label="纬度"><Input type="number" value={edit.lat} onChange={v => setEdit(s => ({ ...s, lat: v }))} /></Field></div>
      <Field label="电池供电"><Select value={edit.battery} onChange={v => setEdit(s => ({ ...s, battery: v }))} options={[{ v: 'false', n: '否' }, { v: 'true', n: '是' }]} /></Field>
    </Drawer>}
    {credentials && <Drawer title="本次导入凭据" sub="凭据仅本次返回，请先保存" width={760} onClose={() => setCredentials(null)} footer={<><Btn onClick={() => setCredentials(null)}>关闭</Btn><Btn kind="pri" onClick={downloadCredentials}>下载凭据 CSV</Btn></>}>
      <p className="biz-muted">设备台账导出文件不含凭据。请下载凭据 CSV 并安全交付设备。</p><Table rows={credentials} rowKey="iotCode" empty="没有凭据记录" columns={[{ k: 'iotCode', t: '设备码', r: r => <span className="iot-cell-clip" title={r.iotCode}>{r.iotCode}</span> }, { k: 'secret', t: '本次凭据', r: r => <code className="iot-secret" title="凭据仅本次返回，请安全保存">{r.secret}</code> }]} />
    </Drawer>}
  </>
}

function DeviceDrawer({ code, d, detail, canEdit, onClose }) {
  const [tab, setTab] = useState('overview')
  const [delivery, setDelivery] = useState(null)
  const saved = result => { setDelivery(result); detail.reload() }
  const hours = d?.hours || []
  return <Drawer title={d?.device?.name || code} sub={code} width={860} onClose={onClose}>
    <Tabs value={tab} onChange={setTab} items={[{ k: 'overview', n: '概况' }, { k: 'shadow', n: '影子与阈值' }]} />
    {tab === 'shadow' ? <>
      {d?.iotEnabled === false && <p role="status" className="biz-muted">未接入，不可下发；期望配置只保存到影子，不模拟完成。</p>}
      {d && <ShadowDiff reported={d.shadow?.reported || {}} desired={d.shadow?.desired || {}} />}
      <F4Shadow key={d?.shadow?.version || 0} code={code} />
      {delivery && <p role={delivery.deliveryStatus === 'failed' ? 'alert' : 'status'} style={delivery.deliveryStatus === 'failed' ? { color: '#b45309' } : undefined}>期望配置已保存；{delivery.deliveryMessage}。</p>}
      {canEdit && d && <DesiredConfig code={code} desired={d.shadow?.desired} sampleSec={d.device?.sampleSec} enabled={d.iotEnabled === true} onSaved={saved} />}
    </> : !d ? <Loading st={detail} /> : <>
      {d.iotEnabled === false && <p role="status" className="biz-muted">未接入，不可下发；期望配置只保存到影子，不模拟完成。</p>}
      <div className="biz-muted" style={{ marginBottom: 8 }}>{d.device.plantName || '未挂厂站'} · {d.device.productName || d.device.productKey} · {d.device.online ? '在线' : '离线 ' + offlineText(d.device.offlineSec)} · 最后上报 {fmtT(d.device.lastSeen, true)}</div>
      <Card title="近 24 小时">{hours.length ? <BizChart height={240} option={{ animation: false, legend: { top: 0, right: 8 }, grid: { left: 54, right: 24, top: 36, bottom: 32, containLabel: true }, xAxis: { type: 'category', data: hours.map(h => String(h.hour).slice(11, 16)) }, yAxis: { type: 'value', max: 100, axisLabel: { formatter: '{value}%' } }, series: [{ name: '在线率', type: 'line', smooth: true, showSymbol: false, data: hours.map(h => h.onlineRate) }, { name: '到报率', type: 'line', smooth: true, showSymbol: false, data: hours.map(h => h.arrivalRate) }, { name: '有效率', type: 'line', smooth: true, showSymbol: false, data: hours.map(h => h.validRate) }] }} /> : <Empty text="暂无小时曲线" />}</Card>
      <div className="biz-grid2" style={{ marginTop: 12 }}><Card title="影子 · 上报"><pre className="biz-muted" style={{ whiteSpace: 'pre-wrap', fontSize: 12 }}>{JSON.stringify(d.shadow?.reported || {}, null, 2)}</pre></Card><Card title="影子 · 期望"><pre className="biz-muted" style={{ whiteSpace: 'pre-wrap', fontSize: 12 }}>{JSON.stringify(d.shadow?.desired || {}, null, 2)}</pre></Card></div>
      <Card flush title="最近报文" style={{ marginTop: 12 }}><Table rows={d.readings || []} rowKey="ts" empty="暂无读数" columns={[{ k: 'ts', t: '时间', r: r => fmtT(r.ts, true) }, { k: 'prop', t: '属性', r: r => <span className="iot-cell-clip" title={r.prop}>{r.prop}</span> }, { k: 'target', t: '目标', r: r => <span className="iot-cell-clip" title={r.target}>{r.target}</span> }, { k: 'code', t: '编码', r: r => <span className="iot-cell-clip" title={r.code}>{r.code}</span> }, { k: 'value', t: '值', num: true, r: r => fmtN(r.value, 3) }, { k: 'q', t: '质量', num: true, r: r => r.q === 0 ? <Tag c="green">有效</Tag> : <Tag c="orange">{r.q}</Tag> }]} /></Card>
    </>}
  </Drawer>
}

function ShadowDiff({ reported, desired }) {
  const keys = [...new Set([...Object.keys(reported || {}), ...Object.keys(desired || {})])].sort()
  const rows = keys.map(key => {
    const hasReported = Object.prototype.hasOwnProperty.call(reported || {}, key)
    const hasDesired = Object.prototype.hasOwnProperty.call(desired || {}, key)
    const same = hasReported && hasDesired && JSON.stringify(reported[key]) === JSON.stringify(desired[key])
    return { key, reported: hasReported ? reported[key] : null, desired: hasDesired ? desired[key] : null, status: same ? '一致' : !hasReported ? '仅期望' : !hasDesired ? '仅上报' : '待下发同步' }
  })
  return <Card title="上报 vs 期望属性 Diff 对比" style={{ marginTop: 12 }}><Table rows={rows} rowKey="key" empty="暂无影子属性" columns={[{ k: 'key', t: '属性' }, { k: 'reported', t: '上报值', r: r => r.reported == null ? '--' : JSON.stringify(r.reported) }, { k: 'desired', t: '期望值', r: r => r.desired == null ? '--' : JSON.stringify(r.desired) }, { k: 'status', t: '对比状态', r: r => <Tag c={r.status === '一致' ? 'green' : 'orange'}>{r.status}</Tag> }]} /></Card>
}

function DesiredConfig({ code, desired, sampleSec, enabled, onSaved }) {
  const binds = useLoad(async () => {
    const rows = []
    for (let page = 1; page <= 200; page++) {
      const data = await http.get('/iot/binds', { params: { device: code, target: 'monitor', page, size: 100 } })
      if (!Array.isArray(data.list) || !Number.isFinite(Number(data.total))) throw new Error('绑定数据格式不完整')
      rows.push(...data.list)
      if (rows.length >= Number(data.total)) return rows
      if (!data.list.length) throw new Error('绑定数据分页不完整')
    }
    throw new Error('绑定数量超过加载上限')
  }, [code])
  const [limits, setLimits] = useState(desired?.alarmLimit || {})
  const [period, setPeriod] = useState(String(desired?.sampleSec ?? sampleSec ?? ''))
  const [saving, setSaving] = useState(false)
  useEffect(() => {
    setLimits(desired?.alarmLimit || {})
    setPeriod(String(desired?.sampleSec ?? sampleSec ?? ''))
  }, [desired, sampleSec])
  const rows = binds.data || []
  const submit = async patch => {
    setSaving(true)
    try {
      const result = await http.put('/iot/devices/' + encodeURIComponent(code) + '/desired', patch)
      if (result.deliveryStatus === 'failed') toast.err('配置已保存；' + result.deliveryMessage)
      else toast.ok('配置已保存；' + result.deliveryMessage)
      onSaved(result)
    } catch (e) { toast.err(e.message || '期望配置保存失败') } finally { setSaving(false) }
  }
  const savePeriod = () => {
    const value = Number(period)
    if (!period.trim() || !Number.isInteger(value) || value < 1 || value > 86400) return toast.err('采集周期需为 1 到 86400 秒')
    submit({ sampleSec: value })
  }
  const save = async row => {
    const input = limits[row.propCode]
    const value = Number(input)
    if (input == null || String(input).trim() === '' || !Number.isFinite(value) || value < 0) return toast.err('请明确填写阈值，0 表示关闭告警')
    await submit({ alarmLimit: { [row.propCode]: value } })
  }
  return <Card title="期望配置与报警阈值" style={{ marginTop: 12 }}>
    <Field label="设备期望采集周期（秒）" hint="设备回报匹配版本后才代表已应用；物模型默认周期在产品页维护。"><Input type="number" min="1" max="86400" value={period} onChange={setPeriod} /></Field>
    <Btn sm kind="pri" loading={saving} onClick={savePeriod}>{enabled ? '保存并下发周期' : '保存周期（未接入，不可下发）'}</Btn>
    <p className="biz-muted">阈值写入设备影子并同步到同厂站监测点；0 表示关闭告警。物联网通道未启用时只保存配置，不会模拟下发。</p>
    {!binds.data ? <Loading st={binds} /> : rows.length === 0 ? <Empty text="该设备没有绑定监测点" /> : <Table rows={rows} rowKey={r => r.id || r.propCode + r.targetCode} columns={[
      { k: 'propCode', t: '物模型属性' }, { k: 'targetCode', t: '监测点' },
      { k: 'limit', t: '当前阈值', r: r => { const v = limits[r.propCode]; return v == null ? '未设置' : String(v) } },
      { k: 'value', t: '新阈值（0 关闭）', r: r => <Input type="number" min="0" value={limits[r.propCode] ?? ''} onChange={v => setLimits(s => ({ ...s, [r.propCode]: v }))} /> },
      { k: 'op', t: '操作', r: r => <Btn sm kind="pri" loading={saving} onClick={() => save(r)}>{enabled ? '保存并下发' : '保存（不可下发）'}</Btn> },
    ]} />}
  </Card>
}
