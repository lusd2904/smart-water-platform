import React, { useEffect, useMemo, useState } from 'react'
import { oapi } from '../api'

const TABS = ['停水地图', '消息订阅', '电子账单', '调价听证', '节水积分']
const emptySub = { plantId: '', channel: '短信', contact: '', topics: '停水公告,水质动态' }
const emptyHearing = { plantId: '', hearing: '居民生活用水价格调整听证', name: '', opinion: '' }

function Field({ label, children, hint }) { return <label className="open-fr"><span>{label}</span>{children}{hint && <small className="open-form-hint">{hint}</small>}</label> }
function Message({ text, good }) { return text ? <div className={'open-note' + (good ? '' : ' warn')} role="status">{text}</div> : null }
function PlantSelect({ value, onChange, plants }) {
  return <select className="open-ipt" value={value} onChange={e => onChange(e.target.value)}>
    <option value="">请选择厂站</option>{plants.map(p => <option key={p.id} value={p.id}>{p.name}</option>)}
  </select>
}

export default function OpenCitizenPlus() {
  const [tab, setTab] = useState(0)
  const [outages, setOutages] = useState([])
  const [metaPlants, setMetaPlants] = useState([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [keyword, setKeyword] = useState('')
  const [sub, setSub] = useState(emptySub)
  const [subMode, setSubMode] = useState('subscribe')
  const [subMsg, setSubMsg] = useState('')
  const [hearing, setHearing] = useState(emptyHearing)
  const [hearingMsg, setHearingMsg] = useState('')
  const [bill, setBill] = useState(null)
  const [billForm, setBillForm] = useState({ accountNo: '', phone4: '' })
  const [billMsg, setBillMsg] = useState('')
  const [payMsg, setPayMsg] = useState('')
  const [busy, setBusy] = useState(false)

  const load = () => {
    setLoading(true)
    Promise.all([oapi.t61Outages(), oapi.meta().catch(() => null)])
      .then(([rows, meta]) => {
        setOutages(Array.isArray(rows) ? rows : [])
        setMetaPlants(Array.isArray(meta?.plants) ? meta.plants : [])
      })
      .catch(e => setError(e.message))
      .finally(() => setLoading(false))
  }
  useEffect(load, [])
  const plants = useMemo(() => {
    const map = new Map()
    metaPlants.forEach(p => { if (p?.id) map.set(p.id, { id: p.id, name: p.shortName || p.name || ('厂站 ' + p.id) }) })
    outages.forEach(x => { if (x.plantId && !map.has(x.plantId)) map.set(x.plantId, { id: x.plantId, name: '厂站 ' + x.plantId }) })
    return Array.from(map.values())
  }, [outages, metaPlants])
  const list = outages.filter(x => !keyword.trim() || String(x.areas || '').includes(keyword.trim()) || String(x.title || '').includes(keyword.trim()))
  const setSubField = (key, value) => setSub(v => ({ ...v, [key]: value }))
  const setHearingField = (key, value) => setHearing(v => ({ ...v, [key]: value }))

  const submitSub = async e => {
    e.preventDefault(); setSubMsg('')
    if (!sub.plantId || !sub.contact.trim()) return setSubMsg('请选择厂站并填写联系方式')
    setBusy(true)
    try { const r = subMode === 'subscribe' ? await oapi.t61Subscribe({ ...sub, plantId: Number(sub.plantId) }) : await oapi.t61Unsubscribe({ plantId: Number(sub.plantId), channel: sub.channel, contact: sub.contact }); setSubMsg(r.status || (subMode === 'subscribe' ? '订阅成功' : '退订成功')) } catch (e2) { setSubMsg(e2.message) } finally { setBusy(false) }
  }
  const submitHearing = async e => {
    e.preventDefault(); setHearingMsg('')
    if (!hearing.plantId || !hearing.name.trim() || hearing.opinion.trim().length < 5) return setHearingMsg('请完善厂站、称谓和意见内容（至少 5 个字）')
    setBusy(true)
    try { const r = await oapi.t61Hearing({ ...hearing, plantId: Number(hearing.plantId), name: hearing.name.trim(), opinion: hearing.opinion.trim() }); setHearingMsg(r.status || '意见已提交，感谢您的参与'); setHearing(v => ({ ...v, name: '', opinion: '' })) } catch (e2) { setHearingMsg(e2.message) } finally { setBusy(false) }
  }
  const queryBill = async e => {
    e.preventDefault(); setBillMsg(''); setBill(null)
    if (!billForm.accountNo.trim() || !/^\d{4}$/.test(billForm.phone4)) return setBillMsg('请输入户号和预留手机后 4 位')
    setBusy(true)
    try { setBill(await oapi.t61Bill(billForm.accountNo.trim(), billForm.phone4)) } catch (e2) { setBillMsg(e2.message) } finally { setBusy(false) }
  }
  const filteredTitle = loading ? '停水公告加载中…' : (list.length ? '施工停水公告' : '暂无匹配的停水公告')
  return <section className="open-citizen-plus">
    <div className="open-sec-h"><h2>便民互动</h2><span className="open-muted">停水提醒、消息订阅、电子账单、调价听证与节水积分</span></div>
    <div className="open-service-tabs" role="tablist" aria-label="便民互动服务">
      {TABS.map((name, i) => <button key={name} className={tab === i ? 'on' : ''} role="tab" aria-selected={tab === i} onClick={() => setTab(i)}>{name}</button>)}
    </div>
    {error && <Message text={error} />}
    {tab === 0 && <div className="open-grid open-g2 open-service-layout"><div className="open-card"><div className="open-card-h"><h3>{filteredTitle}</h3><span className="sp" /><button className="open-btn ghost sm" onClick={load}>刷新</button></div><input className="open-ipt" value={keyword} maxLength={40} placeholder="按片区或公告标题筛选" onChange={e => setKeyword(e.target.value)} />{list.map(x => <article className="open-outage-card" key={x.id}><div className="open-card-h"><b>{x.title}</b><span className="open-tag blue">{x.status}</span></div><div className="open-kv"><span>影响片区</span><span>{x.areas || '--'}</span></div><div className="open-kv"><span>施工时间</span><span>{x.startsAt} 至 {x.endsAt}</span></div><div className="open-kv"><span>坐标</span><span>{x.latitude}, {x.longitude}</span></div><div className="open-kv"><span>应急送水点</span><span>{x.waterPoints || '请关注现场指引'}</span></div></article>)}</div><div className="open-card open-service-aside"><h3>停水期间温馨提示</h3><p>请提前储水，关闭用水器具阀门；如需帮助，请联系属地供水服务热线。</p><div className="open-note">公告中的经纬度用于现场定位，具体施工安排以最新公告为准。</div></div></div>}
    {tab === 1 && <div className="open-card"><div className="open-seg"><button className={subMode === 'subscribe' ? 'on' : ''} onClick={() => setSubMode('subscribe')}>订阅消息</button><button className={subMode === 'cancel' ? 'on' : ''} onClick={() => setSubMode('cancel')}>退订消息</button></div><form className="open-form open-service-form" onSubmit={submitSub}><Field label="厂站" hint="厂站来源于公开停水公告"><PlantSelect value={sub.plantId} onChange={v => setSubField('plantId', v)} plants={plants} /></Field><Field label="消息渠道"><select className="open-ipt" value={sub.channel} onChange={e => setSubField('channel', e.target.value)}><option>短信</option><option>微信</option><option>邮件</option></select></Field><Field label="联系方式" hint="短信填手机号，微信填账号，邮件填邮箱"><input className="open-ipt" value={sub.contact} maxLength={128} onChange={e => setSubField('contact', e.target.value)} /></Field>{subMode === 'subscribe' && <Field label="订阅主题"><input className="open-ipt" value={sub.topics} maxLength={128} onChange={e => setSubField('topics', e.target.value)} /></Field>}<div className="open-actions"><button className="open-btn" disabled={busy}>{busy ? '提交中…' : subMode === 'subscribe' ? '确认订阅' : '确认退订'}</button></div></form><Message text={subMsg} good={subMsg === '已订阅' || subMsg === '已退订'} /></div>}
    {tab === 2 && <div className="open-card"><h3>电子账单安全查询</h3><p className="open-tip">使用户号与预留手机后 4 位核验身份，查询结果仅展示脱敏信息。</p><form className="open-form open-service-form" onSubmit={queryBill}><Field label="户号"><input className="open-ipt" value={billForm.accountNo} maxLength={48} onChange={e => setBillForm(v => ({ ...v, accountNo: e.target.value }))} /></Field><Field label="预留手机后 4 位"><input className="open-ipt" inputMode="numeric" maxLength={4} value={billForm.phone4} onChange={e => setBillForm(v => ({ ...v, phone4: e.target.value.replace(/\D/g, '') }))} /></Field><div className="open-actions"><button className="open-btn" disabled={busy}>{busy ? '核验中…' : '查询账单'}</button></div></form><Message text={billMsg} />{bill && <div className="open-bill-result"><div className="open-kv"><span>账期</span><b>{bill.bill.period}</b></div><div className="open-kv"><span>户号</span><b>{bill.bill.accountNo}</b></div><div className="open-kv"><span>预留手机</span><b>{bill.bill.phoneMask}</b></div><div className="open-kv"><span>用水量</span><b>{bill.bill.usageM3} m³</b></div><div className="open-kv"><span>应缴金额</span><b>¥ {bill.bill.amount}</b></div><div className="open-kv"><span>账单状态</span><b>{bill.bill.status}</b></div><div className="open-payment-entry"><b>在线试缴 / 模拟支付核验</b><span>仅用于核对支付渠道，不扣款、不改变账单状态。</span><button className="open-btn ghost sm" onClick={() => setPayMsg('已进入微信在线试缴核验流程（本次不会扣款）')}>微信核验</button><button className="open-btn ghost sm" onClick={() => setPayMsg('已进入支付宝在线试缴核验流程（本次不会扣款）')}>支付宝核验</button>{payMsg && <span className="open-ok">{payMsg}</span>}</div></div>}</div>}
    {tab === 3 && <div className="open-card"><h3>水价调价听证公众意见</h3><form className="open-form open-service-form" onSubmit={submitHearing}><Field label="厂站"><PlantSelect value={hearing.plantId} onChange={v => setHearingField('plantId', v)} plants={plants} /></Field><Field label="听证主题"><input className="open-ipt" value={hearing.hearing} maxLength={128} onChange={e => setHearingField('hearing', e.target.value)} /></Field><Field label="脱敏称谓"><input className="open-ipt" placeholder="如：张先生" value={hearing.name} maxLength={32} onChange={e => setHearingField('name', e.target.value)} /></Field><Field label="意见内容"><textarea className="open-ipt" value={hearing.opinion} maxLength={2000} onChange={e => setHearingField('opinion', e.target.value)} /></Field><div className="open-actions"><button className="open-btn" disabled={busy}>{busy ? '提交中…' : '提交公众意见'}</button></div></form><Message text={hearingMsg} good={hearingMsg === '意见已提交，感谢您的参与'} /></div>}
    {tab === 4 && <div className="open-card"><h3>节水积分查询</h3><p className="open-tip">节水积分与电子账单一并核验，查询成功后展示当前账户积分余额。</p><form className="open-form open-service-form" onSubmit={queryBill}><Field label="户号"><input className="open-ipt" value={billForm.accountNo} maxLength={48} onChange={e => setBillForm(v => ({ ...v, accountNo: e.target.value }))} /></Field><Field label="预留手机后 4 位"><input className="open-ipt" inputMode="numeric" maxLength={4} value={billForm.phone4} onChange={e => setBillForm(v => ({ ...v, phone4: e.target.value.replace(/\D/g, '') }))} /></Field><div className="open-actions"><button className="open-btn" disabled={busy}>{busy ? '查询中…' : '查询积分'}</button></div></form><Message text={billMsg} />{bill && <div className="open-points-card"><strong>{bill.points ?? 0}</strong><span>当前节水积分</span><small>积分随账单服务统一核验展示</small></div>}</div>}
  </section>
}
