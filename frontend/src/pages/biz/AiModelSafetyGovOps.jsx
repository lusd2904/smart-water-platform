import React, { useCallback, useEffect, useMemo, useState } from 'react'
import { biz, usePlants, useAct, PlantSelect, FilterBar, Btn, Card, Table, Modal, Field, Input, Select, Empty } from './kit'

const base='/t71-ai-govern', empty='—'
const modelForm={plantId:'',modelCode:'',modelName:'',scenario:'精准曝气',versionNo:'',filingNo:''}
const evalForm={plantId:'',modelId:'',evalNo:'',mapePct:'',recallPct:'',redTeamPassed:false}
const rolloutForm={plantId:'',modelId:'',decisionNo:'',trafficPct:10}
const breakerForm={plantId:'',modelId:'',eventNo:'',driftMetric:'',reason:''}
const val=v=>v===null||v===undefined||v===''?empty:v
export default function AiModelSafetyGovOps(){
 const plants=usePlants(),[plantId,setPlantId]=useState(''),[tab,setTab]=useState('models'),[form,setForm]=useState(null),[run,busy]=useAct()
 const [models,setModels]=useState([]),[evals,setEvals]=useState([]),[rollouts,setRollouts]=useState([]),[breaks,setBreaks]=useState([])
 const refresh=useCallback(async()=>{const q=plantId?{plantId}:{};const r=await Promise.all(['models','evals','rollouts','circuit-breaks'].map(p=>biz.get(base+'/'+p,q)));setModels(r[0]?.list||[]);setEvals(r[1]?.list||[]);setRollouts(r[2]?.list||[]);setBreaks(r[3]?.list||[])},[plantId])
 useEffect(()=>{refresh()},[refresh])
 const modelOptions=useMemo(()=>models.filter(m=>!form||Number(form.value.plantId)===m.plantId).map(m=>({v:String(m.id),n:m.modelName+' · '+m.versionNo})),[models,form])
 const create=kind=>{const seed=kind==='models'?modelForm:kind==='evals'?evalForm:kind==='rollouts'?rolloutForm:breakerForm;setForm({kind,value:{...seed,plantId:plantId||String(plants[0]?.id||'')}})}
 const setValue=(k,v)=>setForm(f=>f?{...f,value:{...f.value,[k]:v}}:f)
 const save=async()=>{if(!form)return;const x=form.value;const body=form.kind==='models'?{plantId:Number(x.plantId),modelCode:x.modelCode,modelName:x.modelName,scenario:x.scenario,versionNo:x.versionNo,filingNo:x.filingNo}:form.kind==='evals'?{plantId:Number(x.plantId),modelId:Number(x.modelId),evalNo:x.evalNo,mapePct:Number(x.mapePct),recallPct:Number(x.recallPct),redTeamPassed:!!x.redTeamPassed}:form.kind==='rollouts'?{plantId:Number(x.plantId),modelId:Number(x.modelId),decisionNo:x.decisionNo,trafficPct:Number(x.trafficPct)}:{plantId:Number(x.plantId),modelId:Number(x.modelId),eventNo:x.eventNo,driftMetric:Number(x.driftMetric),reason:x.reason};const ok=await run(()=>biz.post(base+'/'+form.kind,body),'已保存');if(ok){setForm(null);await refresh()}}
 const approve=async id=>{const ok=await run(()=>biz.put(base+'/rollouts/'+id+'/approve',{}),'发布已生效');if(ok)await refresh()}
 const titles={models:'模型备案',evals:'离线回测门禁',rollouts:'灰度发布', 'circuit-breaks':'异常熔断'}
 const data={models,evals,rollouts,'circuit-breaks':breaks}[tab]||[]
 let columns=tab==='models'?[{k:'modelCode',t:'备案编码'},{k:'modelName',t:'模型名称'},{k:'scenario',t:'应用场景'},{k:'versionNo',t:'版本'},{k:'filingNo',t:'备案号'},{k:'status',t:'状态'},{k:'op',t:'操作'}]:tab==='evals'?[{k:'evalNo',t:'评测编号'},{k:'modelId',t:'模型ID'},{k:'mapePct',t:'MAPE %'},{k:'recallPct',t:'召回率 %'},{k:'redTeamPassed',t:'红队测试'},{k:'passed',t:'门禁结论'},{k:'evaluator',t:'评测人'}]:tab==='rollouts'?[{k:'decisionNo',t:'发布单号'},{k:'modelId',t:'模型ID'},{k:'trafficPct',t:'流量 %'},{k:'applicant',t:'申请人'},{k:'approver',t:'审批人'},{k:'status',t:'状态'},{k:'op',t:'操作'}]:[{k:'eventNo',t:'事件编号'},{k:'modelId',t:'模型ID'},{k:'driftMetric',t:'漂移指标'},{k:'reason',t:'触发原因'},{k:'rollbackVersion',t:'回滚版本'},{k:'status',t:'状态'},{k:'operator',t:'操作人'}]
 const rows=tab==='models'?models.map(x=>({...x,op:<Btn sm kind="pri" onClick={()=>{setTab('evals');setForm({kind:'evals',value:{...evalForm,plantId:String(x.plantId),modelId:String(x.id)}})}}>提交回测</Btn>})):tab==='evals'?evals.map(x=>({...x,passed:x.passed?'通过':'未通过',redTeamPassed:x.redTeamPassed?'通过':'未通过'})):tab==='rollouts'?rollouts.map(x=>({...x,op:x.status==='待审批'?<Btn sm kind="pri" disabled={busy} onClick={()=>approve(x.id)}>审批放量</Btn>:val(x.status)})):breaks
 const field=(label,key,props={})=><Field label={label}><Input value={form?.value?.[key]??''} onChange={v=>setValue(key,v)} {...props}/></Field>
 return <div><div className="biz-page-hd"><h2>水务AI模型备案、评测门禁与熔断回滚</h2></div>
 <FilterBar right={<><Btn onClick={refresh}>刷新</Btn><Btn kind="pri" onClick={()=>create(tab)}>新增</Btn></>}><PlantSelect plants={plants} value={plantId} onChange={setPlantId}/><Select value={tab} onChange={setTab} options={Object.entries(titles).map(([v,n])=>({v,n}))}/></FilterBar>
 <Card title={titles[tab]}><Table columns={columns} rows={rows}/>{!rows.length&&<Empty text="暂无记录"/>}</Card>
 {form&&<Modal title={'新增'+(titles[form.kind]||'记录')} onClose={()=>setForm(null)} footer={<><Btn onClick={()=>setForm(null)}>取消</Btn><Btn kind="pri" disabled={busy} onClick={save}>保存</Btn></>}>
 <Field label="厂站" req><PlantSelect all={false} plants={plants} value={form.value.plantId} onChange={v=>setForm(f=>f?{...f,value:{...f.value,plantId:v,modelId:''}}:f)}/></Field>
 {form.kind==='models'?<>{field('备案编码','modelCode')}{field('模型名称','modelName')}<Field label="应用场景"><Select value={form.value.scenario} onChange={v=>setValue('scenario',v)} options={['精准曝气','漏损定位','需水预测','智能客服']}/></Field>{field('版本','versionNo')}{field('备案号','filingNo')}</>:<>
 <Field label="关联模型" req><Select value={form.value.modelId} onChange={v=>setValue('modelId',v)} options={modelOptions}/></Field>
 {form.kind==='evals'?<>{field('评测编号','evalNo')}{field('MAPE %','mapePct',{type:'number'})}{field('召回率 %','recallPct',{type:'number'})}<Field label="红队测试"><Select value={String(form.value.redTeamPassed)} onChange={v=>setValue('redTeamPassed',v==='true')} options={[{v:'true',n:'通过'},{v:'false',n:'未通过'}]}/></Field></>:form.kind==='rollouts'?<>{field('发布单号','decisionNo')}{field('放量比例 %','trafficPct',{type:'number',min:1,max:100})}</>:<>{field('事件编号','eventNo')}{field('漂移指标','driftMetric',{type:'number'})}{field('触发原因','reason')}</>}</>}
 </Modal>}</div>
}
