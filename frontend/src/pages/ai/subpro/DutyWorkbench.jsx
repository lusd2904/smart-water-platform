import React, { useState } from 'react'
import { PLAYBOOKS } from './dutyState'
import WaterCycleGuide from './WaterCycleGuide'
import HandoverBrief from './HandoverBrief'
import './subpro.css'

export default function DutyWorkbench({ operator, organization }) {
  const [playId, setPlayId] = useState('burst')
  const play = PLAYBOOKS.find(p => p.id === playId) || PLAYBOOKS[0]
  return <div className="subp-workbench">
    <WaterCycleGuide play={play} onSelect={setPlayId} />
    <HandoverBrief play={play} operator={operator} organization={organization} />
  </div>
}
