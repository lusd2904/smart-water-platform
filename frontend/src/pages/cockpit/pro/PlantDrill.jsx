import React from 'react'

export default function PlantDrill({ plantId, onSelect, children = '厂站孪生' }) {
  if (typeof onSelect === 'function') {
    return (
      <button
        type="button"
        className="hud-btn ghost sm"
        style={{ height: 22, padding: '0 8px', fontSize: 11 }}
        onClick={() => onSelect(plantId)}
      >
        {children}
      </button>
    )
  }
  return (
    <span
      className="pro-plant-label"
      style={{
        display: 'inline-flex',
        alignItems: 'center',
        padding: '1px 7px',
        borderRadius: 4,
        border: '1px solid rgba(87,157,205,.25)',
        background: 'rgba(19,60,91,.32)',
        color: '#c8e4fa',
        fontSize: 10,
        lineHeight: 1.5,
      }}
    >
      {children}
    </span>
  )
}
