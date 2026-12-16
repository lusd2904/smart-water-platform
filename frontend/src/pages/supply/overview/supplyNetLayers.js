import { fc, pointFeature } from '../../../components/map3d/layers'
import { t29supfReadingText } from '../t29supf'

export const t29n02DiameterWidth = diameter => diameter >= 1200 ? 5 : diameter >= 800 ? 4 : diameter >= 400 ? 3 : diameter >= 200 ? 2 : 1.4
export const t29n02PipeFeatures = pipes => fc((pipes || []).filter(p => p.path?.length > 1).map(p => ({
  type: 'Feature', id: p.id || p.code,
  geometry: { type: 'LineString', coordinates: p.path },
  properties: { ftype: 'pipe', id: p.id || p.code, code: p.code, kind: p.pressZone || p.kind, level: p.level, d: p.diameter || 200, diameter: p.diameter, material: p.material, pressZone: p.pressZone, dmaId: p.dmaId, name: p.name, trunk: !!p.isTrunk, leakRisk: p.leakRisk, risk: p.leakRisk == null ? null : p.leakRisk >= 0.1 ? 'high' : null, flowText: t29supfReadingText(p.readings?.flowM3h, 1, 'm³/h'), pressText: t29supfReadingText(p.readings?.pressMPa, 3, 'MPa') },
})))
export const t29n02FacilityFeatures = (facilities, zoom = 10) => fc((facilities || []).filter(p => p.lng && p.lat && (p.kind === 'dma_meter' ? zoom >= 10.5 : ['hydrant', 'pressure_monitor', 'valve_well', 'flow_meter'].includes(p.kind) ? zoom >= 12 : true)).map(p => pointFeature(p.lng, p.lat, {
  name: p.name, info: p.kind + (p.diameter ? ' · DN' + p.diameter : '') + (p.pressZone ? ' · ' + p.pressZone : ''),
  kind: p.kind, color: ({ valve_well: '#a78bfa', hydrant: '#fb923c', pressure_monitor: '#38bdf8', dma_meter: '#facc15', flow_meter: '#fbbf24', quality_monitor: '#60a5fa' })[p.kind] || '#c4b5fd', r: p.kind === 'dma_meter' ? 5 : 3.5,
})))
