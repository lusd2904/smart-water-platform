import React from 'react'
import { HudDeepLink } from '../../../components/hud'

// The existing factory picker restores sw_wwtp_plant rather than a query param.
export default function PlantDrill({ plantId, children = '厂站孪生' }) {
  return <span onClickCapture={() => localStorage.setItem('sw_wwtp_plant', String(plantId))}>
    <HudDeepLink inline to="/wwtp/twin" params={{ plantId }}>{children}</HudDeepLink>
  </span>
}
