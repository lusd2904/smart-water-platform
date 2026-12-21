import React,{useState} from 'react'
import {biz,useLoad,useAct,usePlants,Card,Stat,Tabs,Table,Modal,Field,Input,Select,Btn,FilterBar,PlantSelect,toast} from './kit'
const base='/t61-eam-pro/'
const tabs=[{"k": "stocks", "n": "备件智能补货", "fields": [["name", "备件名称"], ["code", "备件编号"], ["onHand", "库存", "number"], ["dailyUse", "日均消耗", "number"], ["leadDays", "采购周期", "number"], ["safetyDays", "安全天数", "number"]]}, {"k": "vmi", "n": "寄售结算", "fields": [["supplier", "供应商"], ["item", "物料"]]}, {"k": "bids", "n": "电子招采", "fields": [["title", "项目名称"], ["supplierId", "供应商", "supplier"], ["applicant", "申请人"], ["techScore", "技术分", "number"], ["bizScore", "商务分", "number"], ["techWeight", "技术权重", "number"], ["bizWeight", "商务权重", "number"]]}, {"k": "suppliers", "n": "供应商准入", "fields": [["name", "供应商名称"], ["creditCode", "信用代码"], ["category", "供应类别"], ["status", "准入阶段", "status"]]}]
const extra={cbm:[['health','健康指数'],['rulHours','预计剩余寿命（小时）'],['status','状态'],['workOrder','检修单']],stocks:[['safetyStock','安全库存'],['reorderPoint','再订货点'],['suggested','建议补货']],vmi:[['consumed','真实消耗'],['settled','已结算'],['status','状态']],bids:[['totalScore','综合得分'],['status','状态']],suppliers:[['blacklisted','黑名单']],scrap:[['netResidual','净残值'],['status','状态']]}
const actions={cbm:[['work-order','派发检修',[['workOrder','检修任务单号']]]],vmi:[['consume','登记消耗',[['consumed','本次真实领用消耗','number']]],['settle','发起结算',[['quantity','本次结算数量','number']]]],bids:[['award','异人定标',[['applicant','原申请人'],['approver','审批人']]]],suppliers:[['admission','准入与年审',[['status','准入阶段','status']]],['blacklist','黑名单管理',[['blacklisted','黑名单状态','blacklist']]]]}
export default function ScmVmiBiddingOps(){
 const [tab,setTab]=useState(tabs[0].k),[plantId,setPlantId]=useState(''),[modal,setModal]=useState(null),[form,setForm]=useState({})
 const plants=usePlants(),[run,busy]=useAct()
 const st=useLoad(()=>biz.get(base+tab,{plantId}),[tab,plantId])
 const suppliers=useLoad(()=>biz.get(base+'suppliers',{plantId}),[plantId])
 const rows=st.data?.list||[],current=tabs.find(t=>t.k===tab)
 const open=(action,row)=>{setForm({plantId:plantId||row?.plantId||plants[0]?.id||'',techWeight:60,bizWeight:40,stage:'采购',status:'待准入',applicant:row?.applicant||'',blacklisted:true});setModal({action,row,fields:action? action[2]:current.fields})}
 const save=()=>run(async()=>{
  if(!Number(form.plantId)){toast.err('请选择厂站');return}
  const data={plantId:Number(form.plantId)}
  for(const [key,,type] of modal.fields){const v=form[key];data[key]=type==='number'?(v==null||v===''?null:Number(v)):type==='supplier'?Number(v):type==='blacklist'?v===true||v==='true':v||''}
  if(modal.fields.some(([key,,type])=>type==='number'&&data[key]===null&&tab!=='cbm')){toast.err('请完整填写数值字段');return}
  if(modal.row)await biz.put(base+tab+'/'+modal.row.id+'/'+modal.action[0],data)
  else await biz.post(base+tab,data)
  toast.ok('业务记录已保存');setModal(null);st.reload();suppliers.reload()
 })
 const cols=[...current.fields,...(extra[tab]||[])].map(([k,t])=>({k,t,r:r=>r[k]==null?'--':typeof r[k]==='boolean'?(r[k]?'已列入':'正常'):r[k]}))
 if(actions[tab])cols.push({k:'op',t:'办理',r:r=><div style={{display:'flex',gap:8}}>{actions[tab].map(a=><Btn key={a[0]} sm onClick={()=>open(a,r)}>{a[1]}</Btn>)}</div>})
 return <><header className="biz-page-hd"><h2 className="biz-page-t">智能补货、VMI 与集团电子招采</h2></header><Tabs value={tab} onChange={setTab} items={tabs}/>
 <div className="biz-stats"><Stat k="当前记录" v={st.data?rows.length:'--'}/><Stat k="待补货 / 待结算" v={st.data?rows.filter(r=>r.suggested>0||r.status==='待结算').length:'--'}/><Stat k="黑名单 / 待定标" v={st.data?rows.filter(r=>r.blacklisted||r.status==='待定标'||r.status==='待准入').length:'--'}/></div>
 <Card title={current.n} ext={<Btn kind="pri" onClick={()=>open(null)}>新增记录</Btn>}><FilterBar><PlantSelect value={plantId} onChange={setPlantId} plants={plants}/><Btn onClick={st.reload}>刷新</Btn></FilterBar>{st.error&&<div role="alert">{st.error}</div>}{tab==='cbm'&&<p>缺测不推断；健康指数基于振动、温度、铁谱规则评分，剩余寿命为线性估算，供检修参考。</p>}{tab==='lcc'&&<p>采购、转固、维保、大修、报废分别归集；报废双签时自动计算净残值（采购、转固、大修入账价值扣除累计折旧及报废成本；维保单独计入 LCC）。</p>}{tab==='lcc'&&<div className="biz-stats">{Object.entries(st.data?.stages||{}).map(([k,v])=><Stat key={k} k={k+'成本'} v={v} unit="元"/>)}<Stat k="生命周期成本合计" v={st.data?.totalCost??'--'} unit="元"/></div>}<Table rows={rows} columns={cols} loading={st.loading}/></Card>
 {modal&&<Modal title={modal.action?.[1]||'新增记录'} onClose={()=>setModal(null)} footer={<><Btn onClick={()=>setModal(null)}>取消</Btn><Btn kind="pri" loading={busy} onClick={save}>提交</Btn></>}>
 {!modal.row&&<Field label="厂站" req><PlantSelect value={String(form.plantId)} onChange={v=>setForm({...form,plantId:v})} plants={plants} all={false}/></Field>}
 {modal.fields.map(([k,label,type])=><Field key={k} label={label}>{['stage','status','supplier','blacklist'].includes(type)?<Select value={String(form[k]??'')} onChange={v=>setForm({...form,[k]:v})} all="请选择" options={type==='stage'?['采购','转固','维保','大修','报废']:type==='status'?['待准入','准入有效','待年审','已退出']:type==='blacklist'?[{v:'true',n:'列入黑名单'},{v:'false',n:'移出黑名单'}]:(suppliers.data?.list||[]).filter(r=>!r.blacklisted&&r.plantId===Number(form.plantId)).map(r=>({v:String(r.id),n:r.name}))}/>:<Input type={type==='number'?'number':'text'} value={form[k]??''} onChange={v=>setForm({...form,[k]:v})}/>}</Field>)}</Modal>}</>
}
