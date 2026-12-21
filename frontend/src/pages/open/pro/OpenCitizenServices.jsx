import React, { useEffect, useState } from 'react'

async function request(path, options = {}) {
  const response = await fetch('/api/open/t58' + path, { credentials: 'omit', cache: 'no-store', ...options, headers: options.body ? { 'Content-Type': 'application/json' } : undefined })
  const data = await response.json().catch(() => null)
  if (!response.ok || data?.code !== 0) throw new Error(data?.msg || '服务暂不可用，请稍后重试')
  return data.data
}

const tabs = ['阶梯水价与水费试算', '小区二供洗消公示', '供水报装线上预登记']
const inputClass = 'open-ipt'
const USER_CATEGORY_LABELS = { resident: '居民生活', non_resident: '非居民', special: '特种用水', public_welfare: '公益用水' }

export default function OpenCitizenServices() {
  const [tab, setTab] = useState(0)
  const [plans, setPlans] = useState([])
  const [form, setForm] = useState({ userCategory: 'resident', householdSize: 4 })
  const [calc, setCalc] = useState(null)
  const [keyword, setKeyword] = useState('')
  const [rows, setRows] = useState([])
  const [application, setApplication] = useState({ userCategory: 'resident' })
  const [result, setResult] = useState(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => { request('/tariffs').then(setPlans).catch(e => setError(e.message)) }, [])
  const set = (setter, key, value) => setter(old => ({ ...old, [key]: value }))
  const calculate = async e => { e.preventDefault(); setBusy(true); setError(''); try { setCalc(await request('/tariff-calc', { method: 'POST', body: JSON.stringify({ ...form, planCode: form.planCode || plans[0]?.planCode, volumeM3: Number(form.volumeM3 || 0) }) })) } catch (err) { setError(err.message) } finally { setBusy(false) } }
  const search = async e => { e.preventDefault(); setError(''); try { setRows(await request('/sec-clean?keyword=' + encodeURIComponent(keyword))) } catch (err) { setError(err.message) } }
  const apply = async e => { e.preventDefault(); setBusy(true); setError(''); setResult(null); try { setResult(await request('/install/apply', { method: 'POST', body: JSON.stringify({ ...application, pipeDnMm: Number(application.pipeDnMm), expectedFlowTpd: Number(application.expectedFlowTpd) }) })) } catch (err) { setError(err.message) } finally { setBusy(false) } }
  return <section className="open-sec" aria-label="便民水务服务专区">
    <div className="open-sec-h"><h2>便民水务服务专区</h2></div>
    <div role="tablist" aria-label="便民服务" style={{ display: 'flex', flexWrap: 'wrap', gap: 8, marginBottom: 12 }}>{tabs.map((name, i) => <button key={name} role="tab" aria-selected={tab === i} className="open-btn" onClick={() => { setTab(i); setError('') }}>{name}</button>)}</div>
    {error && <div className="open-note warn" role="alert">{error}</div>}
    {tab === 0 && <div className="open-card"><form className="open-form" onSubmit={calculate}>
      <label className="open-fr"><span>水价方案</span><select className={inputClass} value={form.planCode || plans[0]?.planCode || ''} onChange={e => set(setForm, 'planCode', e.target.value)}>{plans.map(p => <option key={p.planCode} value={p.planCode}>{p.planName}（{USER_CATEGORY_LABELS[p.userCategory] || p.userCategory || '--'}）</option>)}</select></label>
      <label className="open-fr"><span>周期用水量（m³）</span><input className={inputClass} type="number" min="0" step="0.01" required value={form.volumeM3 || ''} onChange={e => set(setForm, 'volumeM3', e.target.value)} /></label>
      <label className="open-fr"><span>家庭人口</span><input className={inputClass} type="number" min="1" max="100" value={form.householdSize} onChange={e => set(setForm, 'householdSize', Number(e.target.value))} /></label>
      <div className="open-fr"><button className="open-btn" disabled={busy || !plans.length}>试算水费</button></div></form>
      {calc && <div style={{ marginTop: 14 }}><p>一阶 {calc.tier1M3} m³ · 二阶 {calc.tier2M3} m³ · 三阶 {calc.tier3M3} m³</p><p>基本水费 ¥{calc.baseWaterFee} · 污水处理费 ¥{calc.sewageFee} · 水资源费 ¥{calc.resourceFee}</p><strong>合计 ¥{calc.totalAmount}</strong></div>}</div>}
    {tab === 1 && <div className="open-card"><form onSubmit={search} className="open-actions"><input className={inputClass} placeholder="输入小区名称或编码" value={keyword} onChange={e => setKeyword(e.target.value)} /><button className="open-btn">查询公示</button></form><div style={{ overflowX: 'auto', marginTop: 12 }}><table style={{ width: '100%', borderCollapse: 'collapse', textAlign: 'left' }}><thead><tr>{['小区', '洗消日期', '浊度（NTU）', '余氯（mg/L）', '菌落结果', '状态'].map(x => <th key={x}>{x}</th>)}</tr></thead><tbody>{rows.map((r, i) => <tr key={r.cleanCode || i}><td>{r.communityName || r.roomCode || '--'}</td><td>{r.cleanDate || '--'}</td><td>{r.rinseTurbidityNtu ?? '--'}</td><td>{r.rinseClMgL ?? '--'}</td><td>{r.coliformPass == null ? '--' : (r.coliformPass ? '合格' : '未合格')}</td><td>{r.cleanStatus === 'qualified' ? '合格' : (r.cleanStatus ? '未合格' : '--')}</td></tr>)}</tbody></table>{!rows.length && <div className="open-empty">暂无洗消公示记录</div>}</div></div>}
    {tab === 2 && <div className="open-card"><form className="open-form" onSubmit={apply}>{[['name','申请人姓名','text'],['phone','联系电话','tel'],['address','工程地址','text'],['pipeDnMm','管径（mm）','number'],['expectedFlowTpd','预计日用水量（吨）','number']].map(([key,label,type]) => <label className="open-fr" key={key}><span>{label}</span><input className={inputClass} required type={type} value={application[key] || ''} onChange={e => set(setApplication,key,e.target.value)} /></label>)}<label className="open-fr"><span>用水性质</span><select className={inputClass} value={application.userCategory} onChange={e => set(setApplication,'userCategory',e.target.value)}><option value="resident">居民生活</option><option value="non_resident">非居民</option><option value="special">特种用水</option><option value="public_welfare">公益用水</option></select></label><div className="open-fr"><button className="open-btn" disabled={busy}>{busy ? '提交中…' : '提交预登记'}</button></div></form>{result && <div role="status" className="open-note" style={{ marginTop: 12 }}>预登记已受理。受理编号：<strong>{result.appCode}</strong>；查询校验手机号后四位：<strong>{result.phone4}</strong>。请复制编号，在上方供水报装进度中查询。</div>}</div>}
  </section>
}
