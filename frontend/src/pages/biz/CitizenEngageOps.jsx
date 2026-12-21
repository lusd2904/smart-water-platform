import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, Card, Stat, Tag, Btn, Tabs, Table, Pager,
  Modal, Field, Input, Area, Select, PlantSelect, FilterBar, toast,
} from './kit'

const ROOT = '/t61-citizen'
const TABS = [
  { k: 'outages', n: '施工停水公告' }, { k: 'subscriptions', n: '消息订阅' },
  { k: 'bills', n: '电子账单' }, { k: 'payments', n: '缴费单据' },
  { k: 'hearing-opinions', n: '调价听证' }, { k: 'points', n: '节水积分' },
]
const STATUS = {
  已发布: ['orange', '已发布'], 已结束: ['gray', '已结束'], 草稿: ['gray', '草稿'],
  已订阅: ['green', '已订阅'], 已退订: ['gray', '已退订'],
  待缴: ['orange', '待缴费'], 已缴: ['green', '已缴费'],
  支付中: ['blue', '支付中'], 成功: ['green', '支付成功'], 失败: ['red', '支付失败'],
  待答复: ['orange', '待答复'], 已答复: ['green', '已答复归档'],
}
const TITLES = {
  outage: '发布施工停水公告', bill: '登记电子账单', end: '结束停水公告',
  cancel: '退订消息', pay: '创建在线缴费单', callback: '模拟渠道状态回写',
  reply: '官方答复归档', redeem: '节水积分核销兑换', settle: '核算账期节水积分',
}
const stateTag = row => {
  const [color, text] = STATUS[row.status] || ['gray', '状态待核实']
  return <Tag c={color}>{text}</Tag>
}
const numberText = value => value == null ? '--' : Number(value).toLocaleString('zh-CN', { maximumFractionDigits: 2 })

export default function CitizenEngageOps() {
  const [tab, setTab] = useState('outages')
  const [plantId, setPlantId] = useState('')
  const [page, setPage] = useState(1)
  const [modal, setModal] = useState(null)
  const [form, setForm] = useState({})
  const [run, busy] = useAct()
  const plants = usePlants()
  const st = useLoad(() => biz.get(ROOT + '/' + tab, { plantId }), [tab, plantId])
  const redemptionSt = useLoad(() => tab === 'points' ? biz.get(ROOT + '/redemptions', { plantId }) : Promise.resolve(null), [tab, plantId])
  const rows = st.data?.list || []
  const plantNames = useMemo(() => new Map(plants.map(x => [Number(x.id), x.shortName || x.name])), [plants])
  const activeCount = useMemo(() => rows.filter(x => ['已发布', '已订阅', '待缴', '待答复', '支付中'].includes(x.status)).length, [rows])
  const pointTotal = useMemo(() => rows.reduce((sum, row) => sum + Number(row.balance || 0), 0), [rows])
  useEffect(() => setPage(1), [tab, plantId])
  const set = (key, value) => setForm(current => ({ ...current, [key]: value }))
  const open = (type, row) => {
    setForm({ plantId: String(row?.plantId || plantId || plants[0]?.id || ''), channel: '微信', status: '成功', reply: '', item: '', points: '' })
    setModal({ type, row })
  }
  const close = () => { if (!busy) { setModal(null); setForm({}) } }
  const reload = () => { st.reload(); redemptionSt.reload() }
  const submit = async () => {
    const { type, row } = modal
    if (['outage', 'bill'].includes(type) && !Number(form.plantId)) { toast.err('请选择受理厂站'); return }
    if (type === 'reply' && !form.reply?.trim()) { toast.err('请填写官方答复'); return }
    if (type === 'redeem' && (!form.item?.trim() || !Number.isInteger(Number(form.points)) || Number(form.points) <= 0)) { toast.err('请填写兑换物品与正整数积分'); return }
    if (type === 'outage' && (!form.title?.trim() || !form.areas?.trim() || !form.startsAt || !form.endsAt || !form.longitude || !form.latitude)) { toast.err('请完整填写公告、时间、片区与地图坐标'); return }
    if (type === 'bill' && (!form.accountNo?.trim() || !form.period || !form.phone || form.amount === '' || form.usageM3 === '' || form.amount == null || form.usageM3 == null)) { toast.err('请完整填写户号、账期、手机、用水量和金额'); return }
    const result = await run(async () => {
      switch (type) {
        case 'outage': return biz.post(ROOT + '/outages', { ...form, plantId: Number(form.plantId), longitude: Number(form.longitude), latitude: Number(form.latitude), startsAt: new Date(form.startsAt).toISOString(), endsAt: new Date(form.endsAt).toISOString() })
        case 'bill': return biz.post(ROOT + '/bills', { ...form, plantId: Number(form.plantId), amount: Number(form.amount), usageM3: Number(form.usageM3) })
        case 'end': return biz.put(ROOT + '/outages/' + row.id + '/end')
        case 'cancel': return biz.put(ROOT + '/subscriptions/' + row.id + '/cancel')
        case 'pay': return biz.post(ROOT + '/payments', { accountNo: row.accountNo, period: row.period, channel: form.channel, idempotencyKey: 'citizen-' + row.id + '-' + row.period })
        case 'callback': return biz.put(ROOT + '/payments/' + row.id + '/status', { status: form.status })
        case 'reply': return biz.post(ROOT + '/hearing-opinions/' + row.id + '/reply', { reply: form.reply.trim() })
        case 'settle': return biz.post(ROOT + '/bills/' + row.id + '/points')
        case 'redeem': return biz.post(ROOT + '/redemptions', { plantId: Number(row.plantId), accountNo: row.accountNo, item: form.item.trim(), points: Number(form.points) })
        default: throw new Error('当前操作不可用')
      }
    })
    if (result) { toast.ok(TITLES[type] + '成功'); setModal(null); setForm({}); reload() }
  }
  const plantColumn = { k: 'plantId', t: '受理厂站', r: x => plantNames.get(Number(x.plantId)) || '厂站待核实' }
  let columns = []
  if (tab === 'outages') columns = [
    { k: 'title', t: '公告标题' }, plantColumn, { k: 'areas', t: '影响片区' },
    { k: 'coordinate', t: '地图坐标', r: x => numberText(x.longitude) + '，' + numberText(x.latitude) },
    { k: 'startsAt', t: '开始时间' }, { k: 'endsAt', t: '结束时间' }, { k: 'waterPoints', t: '应急送水点' },
    { k: 'status', t: '状态', r: stateTag },
    { k: 'op', t: '操作', r: x => x.status === '已发布' ? <Btn sm disabled={busy} onClick={() => open('end', x)}>结束公告</Btn> : '已结束' },
  ]
  if (tab === 'subscriptions') columns = [plantColumn, { k: 'channel', t: '接收渠道' }, { k: 'contactMask', t: '脱敏联系方式' }, { k: 'topics', t: '订阅内容' }, { k: 'status', t: '状态', r: stateTag }, { k: 'op', t: '操作', r: x => x.status === '已订阅' ? <Btn sm onClick={() => open('cancel', x)}>办理退订</Btn> : '已退订' }]
  if (tab === 'bills') columns = [
    plantColumn, { k: 'accountNo', t: '户号' }, { k: 'period', t: '账期' }, { k: 'phoneMask', t: '预留手机' },
    { k: 'usageM3', t: '用水量（吨）', num: true, r: x => numberText(x.usageM3) }, { k: 'amount', t: '应缴金额（元）', num: true, r: x => numberText(x.amount) }, { k: 'status', t: '状态', r: stateTag },
    { k: 'op', t: '业务办理', r: x => <>{x.status !== '已缴' && <Btn sm onClick={() => open('pay', x)}>创建缴费单</Btn>}<Btn sm disabled={x.pointsSettled} onClick={() => open('settle', x)}>{x.pointsSettled ? '积分已核算' : '核算节水积分'}</Btn></> },
  ]
  if (tab === 'payments') columns = [plantColumn, { k: 'accountNo', t: '户号' }, { k: 'period', t: '账期' }, { k: 'channel', t: '支付渠道' }, { k: 'amount', t: '金额（元）', num: true, r: x => numberText(x.amount) }, { k: 'status', t: '状态', r: stateTag }, { k: 'op', t: '模拟操作', r: x => x.status === '成功' ? '已入账锁定' : <Btn sm onClick={() => open('callback', x)}>渠道状态回写</Btn> }]
  if (tab === 'hearing-opinions') columns = [plantColumn, { k: 'hearing', t: '听证主题' }, { k: 'nameMask', t: '市民称谓' }, { k: 'opinion', t: '公众意见' }, { k: 'reply', t: '官方答复', r: x => x.reply || '--' }, { k: 'status', t: '状态', r: stateTag }, { k: 'op', t: '操作', r: x => x.status === '已答复' ? '已归档' : <Btn sm onClick={() => open('reply', x)}>答复归档</Btn> }]
  if (tab === 'points') columns = [plantColumn, { k: 'accountNo', t: '户号' }, { k: 'balance', t: '积分余额', num: true }, { k: 'savedM3', t: '累计节水（吨）', num: true, r: x => numberText(x.savedM3) }, { k: 'op', t: '操作', r: x => <Btn sm disabled={x.balance <= 0} onClick={() => open('redeem', x)}>核销兑换</Btn> }]
  const title = TABS.find(x => x.k === tab)?.n
  const statReady = st.data && !st.error && !st.loading
  return <>
    <div className="biz-page-hd"><div><h2 className="biz-page-t">市民互动与用水服务</h2><div className="biz-page-s">停水与水质消息订阅 · 地图公告 · 电子账单与模拟缴费 · 听证答复归档 · 节水积分</div></div></div>
    <Tabs value={tab} onChange={setTab} items={TABS} />
    <div className="biz-stats"><Stat k="当前记录" v={statReady ? rows.length : '--'} /><Stat k={tab === 'points' ? '可用积分合计' : '待办理记录'} v={statReady ? tab === 'points' ? pointTotal : activeCount : '--'} /></div>
    <Card title={title}>
      <FilterBar right={<><Btn disabled={st.loading} onClick={reload}>刷新</Btn>{['outages', 'bills'].includes(tab) && <Btn kind="pri" onClick={() => open(tab === 'outages' ? 'outage' : 'bill')}>新增{tab === 'outages' ? '公告' : '账单'}</Btn>}</>}><PlantSelect value={plantId} plants={plants} onChange={setPlantId} /></FilterBar>
      {st.error && <div className="biz-alert biz-err">{st.error}</div>}
      <Table columns={columns} rows={rows.slice((page - 1) * 10, page * 10)} loading={st.loading} empty="当前厂站暂无业务记录" />
      <Pager page={page} size={10} total={rows.length} onChange={setPage} />
    </Card>
    {tab === 'points' && <Card title="积分核销档案">{redemptionSt.error && <div className="biz-alert biz-err">{redemptionSt.error}</div>}<Table rows={redemptionSt.data?.list || []} loading={redemptionSt.loading} columns={[plantColumn, { k: 'accountNo', t: '户号' }, { k: 'item', t: '兑换物品' }, { k: 'points', t: '核销积分', num: true }, { k: 'createdAt', t: '核销时间' }]} /></Card>}
    {modal && <Modal title={TITLES[modal.type]} onClose={close} footer={<><Btn disabled={busy} onClick={close}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>确认提交</Btn></>}>
      {['outage', 'bill'].includes(modal.type) && <div className="biz-form-grid"><Field label="受理厂站" req><PlantSelect value={form.plantId} plants={plants} all="请选择厂站" onChange={v => set('plantId', v)} /></Field>
        {modal.type === 'outage' ? <>
          <Field label="公告标题" req><Input maxLength={128} value={form.title} onChange={v => set('title', v)} /></Field>
          <Field label="影响片区" req full><Input maxLength={512} value={form.areas} onChange={v => set('areas', v)} /></Field>
          <Field label="开始时间" req><Input type="datetime-local" value={form.startsAt} onChange={v => set('startsAt', v)} /></Field><Field label="结束时间" req><Input type="datetime-local" value={form.endsAt} onChange={v => set('endsAt', v)} /></Field>
          <Field label="经度" req><Input type="number" min={-180} max={180} step="0.000001" value={form.longitude} onChange={v => set('longitude', v)} /></Field><Field label="纬度" req><Input type="number" min={-90} max={90} step="0.000001" value={form.latitude} onChange={v => set('latitude', v)} /></Field>
          <Field label="应急送水点" full><Area maxLength={2000} value={form.waterPoints} onChange={v => set('waterPoints', v)} placeholder="填写送水点位置与服务时段" /></Field>
        </> : <>
          <Field label="户号" req><Input maxLength={48} value={form.accountNo} onChange={v => set('accountNo', v)} /></Field><Field label="账期" req><Input type="month" value={form.period} onChange={v => set('period', v)} /></Field>
          <Field label="预留手机号" req hint="提交后仅保存掩码与核验哈希"><Input type="tel" maxLength={11} value={form.phone} onChange={v => set('phone', v)} /></Field>
          <Field label="用水量（吨）" req><Input type="number" min={0} step="0.01" value={form.usageM3} onChange={v => set('usageM3', v)} /></Field><Field label="应缴金额（元）" req><Input type="number" min={0} step="0.01" value={form.amount} onChange={v => set('amount', v)} /></Field>
        </>}
      </div>}
      {modal.type === 'reply' && <><p>{modal.row.hearing}：{modal.row.opinion}</p><Field label="官方答复" req><Area maxLength={2000} value={form.reply} onChange={v => set('reply', v)} /></Field></>}
      {modal.type === 'pay' && <><p>户号 {modal.row.accountNo}，账期 {modal.row.period}，应缴 {numberText(modal.row.amount)} 元。</p><Field label="支付渠道"><Select value={form.channel} onChange={v => set('channel', v)} options={['微信', '支付宝']} /></Field></>}
      {modal.type === 'callback' && <><p>此操作模拟{modal.row.channel}支付结果回写，成功后锁定账单。</p><Field label="支付结果"><Select value={form.status} onChange={v => set('status', v)} options={['成功', '失败', '支付中']} /></Field></>}
      {modal.type === 'redeem' && <><p>户号 {modal.row.accountNo}，可用积分 {modal.row.balance}。</p><Field label="兑换物品" req><Input maxLength={128} value={form.item} onChange={v => set('item', v)} /></Field><Field label="核销积分" req><Input type="number" min={1} max={modal.row.balance} step={1} value={form.points} onChange={v => set('points', v)} /></Field></>}
      {modal.type === 'settle' && <p>按本账期低于第一阶梯 20 吨限额的节水量计算，每节水 1 吨积 10 分，同一账期仅核算一次。</p>}
      {modal.type === 'end' && <p>确认结束“{modal.row.title}”？结束后将从公众施工停水地图撤下。</p>}
      {modal.type === 'cancel' && <p>确认退订 {modal.row.contactMask} 的{modal.row.channel}消息？</p>}
    </Modal>}
  </>
}
