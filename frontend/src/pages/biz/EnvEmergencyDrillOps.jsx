import React, { useState } from 'react'
import { biz, useLoad, usePlants, PlantSelect, FilterBar, Table, Btn, Modal, Field, Empty, toast } from './kit'
const root = '/t70-env-drill'
const names = { plans: '预案备案', drills: '演练评估', defects: '隐患销号', revisions: '预案修订' }
const blank = p => ({ plantId: p || '', planId: '', drillId: '', planCode: '', planName: '', scenarioType: '原水污染', filingNo: '', reviewDueAt: '', drillNo: '', topic: '', participants: '', commander: '', organizer: '', defectDesc: '', severity: '一般', ownerName: '', versionNo: '', summary: '' })
const val = x => x == null || x === '' ? '—' : String(x)
export default function EnvEmergencyDrillOps(){
 const plants=usePlants(),[tab,setTab]=useState('plans'),[plantId,setPlantId]=useState(''),[form,setForm]=useState(null),[active,setActive]=useState(null),[score,setScore]=useState(''),[action,setAction]=useState(''),[busy,setBusy]=useState(false)
 const load=useLoad(()=>biz.get(root+'/'+tab,{plantId}),[tab,plantId]),rows=load.data?.list||[]
 const cols={
 plans:[{k:'planCode',t:'预案编号'},{k:'planName',t:'预案名称'},{k:'scenarioType',t:'场景类型'},{k:'filingNo',t:'备案编号'},{k:'reviewDueAt',t:'复审期限',r:x=>val(x.reviewDueAt?.slice?.(0,10))},{k:'status',t:'状态'}],
 drills:[{k:'drillNo',t:'演练编号'},{k:'topic',t:'主题'},{k:'participants',t:'参加人员'},{k:'organizer',t:'组织人'},{k:'score',t:'评分'},{k:'status',t:'状态'},{k:'op',t:'操作',r:x=>x.status==='已归档'?'—':<Btn kind="ok" sm onClick={()=>{setActive(x);setScore('')}}>评估归档</Btn>}],
 defects:[{k:'defectDesc',t:'隐患描述'},{k:'severity',t:'等级'},{k:'ownerName',t:'责任人'},{k:'rectifyAction',t:'整改措施'},{k:'status',t:'状态'},{k:'op',t:'操作',r:x=>x.status==='已销号'?'—':<Btn kind="ok" sm onClick={()=>{setActive(x);setAction('')}}>核验销号</Btn>}],
 revisions:[{k:'versionNo',t:'版本'},{k:'summary',t:'修订摘要'},{k:'drafter',t:'起草人'},{k:'status',t:'状态'},{k:'op',t:'操作',r:x=>x.status!=='待审批'?'—':<Btn kind="pri" sm onClick={()=>setActive(x)}>批准生效</Btn>}]
 }
 const submit=async()=>{if(form===null)return;setBusy(true);try{const v={...form,plantId:Number(form.plantId),planId:Number(form.planId||0),drillId:Number(form.drillId||0),reviewDueAt:form.reviewDueAt||null};await biz.post(root+'/'+tab,v);toast.ok('保存成功');setForm(null);load.reload()}catch(e){toast.err(e.message||'保存失败')}finally{setBusy(false)}}
 const run=async()=>{if(!active)return;setBusy(true);try{if(tab==='drills')await biz.put(root+'/drills/'+active.id+'/archive',{score:Number(score)});if(tab==='defects')await biz.put(root+'/defects/'+active.id+'/close',{rectifyAction:action});if(tab==='revisions')await biz.put(root+'/revisions/'+active.id+'/approve',{});toast.ok('操作成功');setActive(null);load.reload()}catch(e){toast.err(e.message||'操作失败')}finally{setBusy(false)}}
 const input=(label,key,type='text')=><Field label={label}><input type={type} value={form?.[key]||''} onChange={e=>setForm({...form,[key]:e.target.value})}/></Field>
 return <div className="biz-page"><div className="biz-page-hd"><h2>突发水环境预案备案与演练评估归档</h2></div>
 <div className="biz-tabs">{Object.entries(names).map(([k,n])=><button key={k} className={'biz-tab'+(tab===k?' biz-on':'')} onClick={()=>{setTab(k);setActive(null)}}>{n}</button>)}</div>
 <FilterBar right={<Btn kind="pri" onClick={()=>setForm(blank(plantId||String(plants[0]?.id||'')))}>+ 新建</Btn>}><PlantSelect value={plantId} onChange={setPlantId} plants={plants}/></FilterBar><Table columns={cols[tab]} rows={rows} loading={load.loading} empty={<Empty text="暂无记录"/>}/>
 {form!==null&&<Modal title={'新增'+names[tab]} onClose={()=>setForm(null)} footer={<><Btn kind="soft" onClick={()=>setForm(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={submit}>保存</Btn></>}>
 <Field label="厂站" req><PlantSelect all={false} value={form.plantId||String(plants[0]?.id||'')} onChange={v=>setForm({...form,plantId:v})} plants={plants}/></Field>
 {tab==='plans'&&<>{input('预案编号','planCode')}{input('预案名称','planName')}{input('备案编号','filingNo')}{input('复审期限','reviewDueAt','date')}<Field label="场景类型"><select value={form.scenarioType} onChange={e=>setForm({...form,scenarioType:e.target.value})}>{['原水污染','危化品泄漏','尾水超标','汛期溢流'].map(x=><option key={x}>{x}</option>)}</select></Field></>}
 {tab==='drills'&&<>{input('预案编号','planId','number')}{input('演练编号','drillNo')}{input('演练主题','topic')}{input('参加人员','participants')}{input('指挥人','commander')}{input('组织人','organizer')}</>}
 {tab==='defects'&&<>{input('演练编号','drillId','number')}{input('隐患描述','defectDesc')}{input('责任人','ownerName')}</>}
 {tab==='revisions'&&<>{input('预案编号','planId','number')}{input('版本号','versionNo')}{input('修订摘要','summary')}</>}
 </Modal>}
 {active&&<Modal title={tab==='drills'?'演练评估归档':tab==='defects'?'隐患核验销号':'批准预案修订'} onClose={()=>setActive(null)} footer={<><Btn kind="soft" onClick={()=>setActive(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={run}>确认</Btn></>}>
 {tab==='drills'&&<Field label="评分"><input type="number" min="0" max="100" value={score} onChange={e=>setScore(e.target.value)}/></Field>}{tab==='defects'&&<Field label="整改措施"><textarea value={action} onChange={e=>setAction(e.target.value)}/></Field>}{tab==='revisions'&&<p>确认批准修订：{val(active.versionNo)}？</p>}
 </Modal>}</div>
}
