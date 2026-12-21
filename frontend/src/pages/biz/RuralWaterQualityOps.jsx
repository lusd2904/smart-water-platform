import React, { useState } from 'react'
import { Area, Btn, Card, Field, FilterBar, Input, Modal, PlantSelect, Select, Table, Tag, useAct, useLoad, usePlants, biz } from './kit'
const base = '/t70-rural-wq'
const tabs = [{ k: 'works', n: '农村水厂' }, { k: 'samples', n: '消毒抽检' }, { k: 'trucks', n: '应急送水' }, { k: 'restores', n: '复供双签' }]
const blank = { plantId: '', worksId: '', worksCode: '', townName: '', villageName: '', scaleType: '千人以上', designM3Day: '', coveredPop: '', disinfectMode: '次氯酸钠连续投加', samplePoint: '', residualChlorine: '', turbidityNtu: '', coliformMpn: '', orderNo: '', affectedPop: '', truckPlate: '', waterTon: '', rectifyMeasure: '', reviewNo: '', retestSampleId: '' }
const val = x => x == null || x === '' ? '—' : x
const dt = x => x ? String(x).replace('T', ' ').slice(0, 19) : '—'
export default function RuralWaterQualityOps() {
  const [tab, setTab] = useState('works'), [plantId, setPlantId] = useState(''), [form, setForm] = useState(null)
  const [run, busy] = useAct(), plants = usePlants()
  const { data, loading, reload } = useLoad(() => biz.get(base + '/' + tab, plantId ? { plantId } : {}), [tab, plantId])
  const rows = data?.list || []
  const worksData = useLoad(() => biz.get(base + '/works', plantId ? { plantId } : {}), [plantId])
  const works = worksData.data?.list || []
  const set = (k, v) => setForm(f => (f ? { ...f, [k]: v, ...(k === 'plantId' ? { worksId: '' } : {}) } : f))
  const create = () => {
    const pid = plantId || String(plants[0]?.id || '')
    const firstWorks = works.find(w => String(w.plantId) === String(pid))
    setForm({ ...blank, plantId: pid, worksId: firstWorks ? String(firstWorks.id) : '' })
  }
  const save = async () => {
    if (!form) return
    const ok = await run(async () => {
      const body = { ...form, plantId: Number(form.plantId), worksId: Number(form.worksId), designM3Day: Number(form.designM3Day || 0), coveredPop: Number(form.coveredPop || 0), residualChlorine: Number(form.residualChlorine || 0), turbidityNtu: Number(form.turbidityNtu || 0), coliformMpn: Number(form.coliformMpn || 0), affectedPop: Number(form.affectedPop || 0), waterTon: Number(form.waterTon || 0), retestSampleId: Number(form.retestSampleId || 0) }
      await biz.post(base + '/' + tab, body)
    }, '保存成功')
    if (ok) { setForm(null); reload(); worksData.reload() }
  }
  const action = async (r) => {
    const ok = await run(() => biz.put(base + '/' + (tab === 'trucks' ? 'trucks/' : 'restores/') + r.id + (tab === 'trucks' ? '/receive' : '/approve'), {}), '操作成功')
    if (ok) { reload(); worksData.reload() }
  }
  const columns = {
    works: [{ k: 'worksCode', t: '水厂编号' }, { k: 'townName', t: '乡镇' }, { k: 'villageName', t: '村庄' }, { k: 'scaleType', t: '规模' }, { k: 'designM3Day', t: '设计供水（吨/日）', num: true }, { k: 'coveredPop', t: '服务人口', num: true }, { k: 'disinfectMode', t: '消毒方式' }, { k: 'status', t: '运行状态', r: r => <Tag c={r.status === '正常供水' ? 'green' : 'red'}>{val(r.status)}</Tag> }],
    samples: [{ k: 'samplePoint', t: '采样点' }, { k: 'worksId', t: '水厂编号' }, { k: 'residualChlorine', t: '余氯（mg/L）', num: true }, { k: 'turbidityNtu', t: '浊度（NTU）', num: true }, { k: 'coliformMpn', t: '菌群（MPN）', num: true }, { k: 'analyst', t: '化验员' }, { k: 'sampledAt', t: '采样时间', r: r => dt(r.sampledAt) }, { k: 'passed', t: '结论', r: r => <Tag c={r.passed ? 'green' : 'red'}>{r.passed ? '合格' : '超标'}</Tag> }],
    trucks: [{ k: 'orderNo', t: '送水单号' }, { k: 'worksId', t: '水厂编号' }, { k: 'affectedPop', t: '受影响人口', num: true }, { k: 'truckPlate', t: '车辆' }, { k: 'waterTon', t: '送水量（吨）', num: true }, { k: 'dispatcher', t: '调度人' }, { k: 'receiver', t: '签收人' }, { k: 'status', t: '状态' }, { k: 'op', t: '操作', r: r => r.status === '已派车' ? <Btn kind="pri" sm onClick={() => action(r)}>签收</Btn> : '—' }],
    restores: [{ k: 'reviewNo', t: '复供申请单' }, { k: 'worksId', t: '水厂编号' }, { k: 'rectifyMeasure', t: '整改措施' }, { k: 'applicant', t: '申请人' }, { k: 'retestSampleId', t: '复检记录' }, { k: 'approver', t: '批准人' }, { k: 'status', t: '状态' }, { k: 'approvedAt', t: '批准时间', r: r => dt(r.approvedAt) }, { k: 'op', t: '操作', r: r => r.status === '待复核' ? <Btn kind="pri" sm onClick={() => action(r)}>批准复供</Btn> : '—' }],
  }[tab]
  const title = { works: '登记水厂', samples: '录入消毒抽检', trucks: '创建应急送水单', restores: '提交复供申请' }[tab]
  return <div className="biz-page"><div className="biz-page-hd"><h2>农村水厂消毒监管、应急送水与复供双签</h2></div>
    <Card><div className="biz-tabs">{tabs.map(x => <button type="button" key={x.k} className={'biz-tab' + (tab === x.k ? ' biz-on' : '')} onClick={() => setTab(x.k)}>{x.n}</button>)}</div>
      <FilterBar right={<><Btn onClick={() => { reload(); worksData.reload() }}>刷新</Btn><Btn kind="pri" onClick={create}>+ 新建</Btn></>}><PlantSelect plants={plants} value={plantId} onChange={setPlantId} /></FilterBar>
      <Table columns={columns} rows={rows} loading={loading} empty="暂无记录" />
    </Card>
    {form !== null && <Modal title={title} onClose={() => setForm(null)} width={680} footer={<><Btn onClick={() => setForm(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>保存</Btn></>}>
      {form && <div className="biz-form-grid"><Field label="所属厂站" req><PlantSelect all={false} value={form.plantId} onChange={v => set('plantId', v)} plants={plants} /></Field>
        {tab !== 'works' && <Field label="农村水厂" req><Select value={form.worksId} onChange={v => set('worksId', v)} all="请选择农村水厂" options={works.filter(w => String(w.plantId) === String(form.plantId)).map(w => ({ v: String(w.id), n: (w.villageName || '—') + ' · ' + (w.worksCode || '—') + '（' + (w.status || '—') + '）' }))} /></Field>}
        {tab === 'works' && <><Field label="水厂编号" req><Input value={form.worksCode} onChange={v => set('worksCode', v)} /></Field><Field label="乡镇"><Input value={form.townName} onChange={v => set('townName', v)} /></Field><Field label="村庄"><Input value={form.villageName} onChange={v => set('villageName', v)} /></Field><Field label="规模"><Select value={form.scaleType} onChange={v => set('scaleType', v)} options={['千吨万人', '千人以上', '千人以下']} /></Field><Field label="设计供水量（吨/日）"><Input type="number" value={form.designM3Day} onChange={v => set('designM3Day', v)} /></Field><Field label="服务人口"><Input type="number" value={form.coveredPop} onChange={v => set('coveredPop', v)} /></Field><Field label="消毒方式"><Input value={form.disinfectMode} onChange={v => set('disinfectMode', v)} /></Field></>}
        {tab === 'samples' && <><Field label="采样点" req><Input value={form.samplePoint} onChange={v => set('samplePoint', v)} /></Field><Field label="余氯（mg/L）"><Input type="number" value={form.residualChlorine} onChange={v => set('residualChlorine', v)} /></Field><Field label="浊度（NTU）"><Input type="number" value={form.turbidityNtu} onChange={v => set('turbidityNtu', v)} /></Field><Field label="菌群（MPN）"><Input type="number" value={form.coliformMpn} onChange={v => set('coliformMpn', v)} /></Field></>}
        {tab === 'trucks' && <><Field label="送水单号" req><Input value={form.orderNo} onChange={v => set('orderNo', v)} /></Field><Field label="受影响人口"><Input type="number" value={form.affectedPop} onChange={v => set('affectedPop', v)} /></Field><Field label="车辆牌号"><Input value={form.truckPlate} onChange={v => set('truckPlate', v)} /></Field><Field label="送水量（吨）" req><Input type="number" value={form.waterTon} onChange={v => set('waterTon', v)} /></Field></>}
        {tab === 'restores' && <><Field label="申请单号" req><Input value={form.reviewNo} onChange={v => set('reviewNo', v)} /></Field><Field label="整改措施" full req><Area value={form.rectifyMeasure} onChange={v => set('rectifyMeasure', v)} rows={4} /></Field><Field label="复检记录编号（可选）"><Input type="number" value={form.retestSampleId} onChange={v => set('retestSampleId', v)} placeholder="留空则采用最新合格复检" /></Field></>}
      </div>}
    </Modal>}
  </div>
}
