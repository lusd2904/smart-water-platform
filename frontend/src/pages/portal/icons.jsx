// 图标库：移植自 demo-design/ui/icons.js（线性 64×64 视窗）
import React from 'react'
export const ICON={
cockpit:'<path d="M8 40a24 24 0 0 1 48 0" /><path d="M32 40l12-14"/><circle cx="32" cy="40" r="4"/><path d="M14 46h36"/><path d="M12 30l4 2M20 20l3 4M32 16v5M44 20l-3 4M52 30l-4 2"/>',
water:'<path d="M32 8C24 22 16 30 16 40a16 16 0 0 0 32 0c0-10-8-18-16-32z"/><path d="M24 42a8 8 0 0 0 8 8"/>',
drain:'<rect x="8" y="22" width="48" height="20" rx="10"/><path d="M8 32h48"/><path d="M20 22v20M44 22v20"/><path d="M30 50c0 3 4 3 4 6"/>',
plant:'<rect x="8" y="30" width="20" height="20"/><circle cx="44" cy="40" r="11"/><circle cx="44" cy="40" r="4"/><path d="M12 30V16h8v14M28 40h5"/><path d="M8 54h48"/>',
hydro:'<path d="M6 46c6-6 12-6 18 0s12 6 18 0 12-6 18 0"/><path d="M14 38V18h36v20"/><path d="M22 18v20M32 18v20M42 18v20"/>',
ai:'<rect x="16" y="16" width="32" height="32" rx="4"/><path d="M24 8v8M32 8v8M40 8v8M24 48v8M32 48v8M40 48v8M8 24h8M8 32h8M8 40h8M48 24h8M48 32h8M48 40h8"/><text x="32" y="38" text-anchor="middle" font-size="14" fill="currentColor" stroke="none" font-weight="bold">AI</text>',
twin:'<path d="M32 6l22 12v28L32 58 10 46V18z"/><path d="M10 18l22 12 22-12M32 30v28"/>',
chart:'<path d="M8 54h48M14 46V30M26 46V20M38 46V34M50 46V14"/>',
gear:'<circle cx="32" cy="32" r="8"/><path d="M32 8v8M32 48v8M8 32h8M48 32h8M15 15l6 6M43 43l6 6M15 49l6-6M43 21l6-6"/>',
flask:'<path d="M24 8h16M28 8v16L14 52h36L36 24V8"/><path d="M20 40h24"/>',
tool:'<path d="M40 10a12 12 0 0 0-12 16L10 44l10 10 18-18a12 12 0 0 0 16-12l-8 4-6-6z"/>',
leaf:'<path d="M12 52C12 24 30 12 54 10c-2 24-14 42-42 42z"/><path d="M12 52L36 28"/>',
shield:'<path d="M32 6l22 8v16c0 14-10 24-22 28C20 54 10 44 10 30V14z"/><path d="M22 32l7 7 13-14"/>',
user:'<circle cx="32" cy="22" r="10"/><path d="M12 56c2-12 10-18 20-18s18 6 20 18"/>',
pipe:'<path d="M6 22h30a8 8 0 0 1 8 8v28"/><path d="M6 34h22a4 4 0 0 1 4 4v20"/>',
house:'<path d="M8 30L32 10l24 20"/><path d="M14 26v26h36V26"/><path d="M28 52V38h8v14"/>',
pump:'<circle cx="26" cy="36" r="14"/><path d="M40 36h16M26 22V8h-8M26 36l8-6"/>',
river:'<path d="M6 20c10 0 10 8 20 8s10-8 20-8 10 4 12 4"/><path d="M6 34c10 0 10 8 20 8s10-8 20-8 10 4 12 4"/><path d="M6 48c10 0 10 8 20 8s10-8 20-8 10 4 12 4"/>',
village:'<path d="M6 54h52M10 54V34l10-8 10 8v20M34 54V26l12-10 12 10v28"/>',
rain:'<path d="M18 30a12 12 0 0 1 22-8 9 9 0 0 1 8 16H18a8 8 0 0 1 0-16"/><path d="M22 46l-3 8M32 46l-3 8M42 46l-3 8"/>',
dispatch:'<circle cx="32" cy="32" r="22"/><circle cx="32" cy="32" r="12"/><circle cx="32" cy="32" r="3"/><path d="M32 4v8M32 52v8M4 32h8M52 32h8"/>',
brain:'<path d="M26 10a8 8 0 0 0-8 8 8 8 0 0 0-6 12 8 8 0 0 0 4 12 8 8 0 0 0 10 10V10zM38 10a8 8 0 0 1 8 8 8 8 0 0 1 6 12 8 8 0 0 1-4 12 8 8 0 0 1-10 10V10z"/>',
chat:'<path d="M8 12h48v30H26L14 54V42H8z"/><path d="M18 24h28M18 32h18"/>',
report:'<path d="M14 6h26l10 10v42H14z"/><path d="M40 6v10h10M22 30h20M22 38h20M22 46h12"/>',
layout:'<rect x="8" y="8" width="48" height="48"/><path d="M8 20h48M24 20v36"/>',
eye:'<path d="M4 32s10-18 28-18 28 18 28 18-10 18-28 18S4 32 4 32z"/><circle cx="32" cy="32" r="8"/>',
trend:'<path d="M6 50l16-16 10 10 24-24"/><path d="M44 20h12v12"/>',
robot:'<rect x="14" y="20" width="36" height="28" rx="6"/><circle cx="25" cy="34" r="4"/><circle cx="39" cy="34" r="4"/><path d="M32 10v10M26 48v8M38 48v8"/>',
db:'<ellipse cx="32" cy="14" rx="20" ry="7"/><path d="M12 14v36c0 4 9 7 20 7s20-3 20-7V14M12 32c0 4 9 7 20 7s20-3 20-7"/>'
};
export function Icon({ n, s = 56, style }) {
  return <svg viewBox="0 0 64 64" width={s} height={s} fill="none" stroke="currentColor" strokeWidth="2.6" strokeLinecap="round" strokeLinejoin="round" style={style}
    dangerouslySetInnerHTML={{ __html: ICON[n] || ICON.chart }} />
}
