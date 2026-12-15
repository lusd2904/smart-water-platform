import React, { useEffect, useState } from 'react'
import { PLAYBOOKS, normalizeRecord } from './dutyState'
import WaterCycleGuide from './WaterCycleGuide'
import HandoverBrief from './HandoverBrief'
import './subpro.css'

function loadDraft(key, operator) {
  let stored
  try { stored = JSON.parse(localStorage.getItem(key)) } catch { /* 新会话或本机存储不可用 */ }
  const records = Object.fromEntries(PLAYBOOKS.map(p => [p.id, normalizeRecord(stored?.records?.[p.id])]))
  const fields = { shift: '夜班 → 早班', from: operator, to: '' }
  Object.keys(fields).forEach(k => { if (typeof stored?.fields?.[k] === 'string') fields[k] = stored.fields[k] })
  return { playId: PLAYBOOKS.some(p => p.id === stored?.playId) ? stored.playId : 'burst', records, fields }
}

export default function DutyWorkbench({ scope, operator, organization }) {
  const storageKey = 'sw-ai-duty-v1:' + scope
  const [draft, setDraft] = useState(() => loadDraft(storageKey, operator))
  const [saveError, setSaveError] = useState(false)
  useEffect(() => {
    try { localStorage.setItem(storageKey, JSON.stringify(draft)); setSaveError(false) } catch { setSaveError(true) }
  }, [draft, storageKey])
  const play = PLAYBOOKS.find(p => p.id === draft.playId)
  const record = draft.records[play.id]
  const updateRecord = patch => setDraft(d => ({ ...d, records: { ...d.records, [play.id]: { ...d.records[play.id], ...patch } } }))
  const updateHandover = patch => {
    if ('actions' in patch || 'followUp' in patch) updateRecord(patch)
    else setDraft(d => ({ ...d, fields: { ...d.fields, ...patch } }))
  }
  return <div className="subp-workbench">
    <WaterCycleGuide play={play} record={record} onSelect={playId => setDraft(d => ({ ...d, playId }))} onChange={updateRecord} />
    <HandoverBrief play={play} record={record} fields={{ ...draft.fields, actions: record.actions, followUp: record.followUp }} organization={organization} onChange={updateHandover} saveError={saveError} />
  </div>
}
