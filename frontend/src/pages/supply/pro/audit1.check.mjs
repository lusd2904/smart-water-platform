import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'

const file = path => readFile(new URL(path, import.meta.url), 'utf8')
const [overview, source, dispatch, secondary, twin] = await Promise.all([
  file('../Overview.jsx'), file('../Source.jsx'), file('../Dispatch.jsx'),
  file('../Secondary.jsx'), file('../sec3d/Secondary3D.jsx'),
])

assert.ok(overview.includes('v={cjj.rblPct != null ? fmt(cjj.rblPct, 2) : null}'), 'missing CJJ RBL must remain missing')
assert.ok(!overview.includes('v={cjj.rblPct != null ? fmt(cjj.rblPct, 2) : fmt(k.nrw, 1)}'), 'NRW must not be used as the RBL fallback')
assert.ok(source.includes('待核验化验') && source.includes('!gb.hasLabData && !gb.testedCount'), 'missing lab samples need an explicit pending state')
assert.ok(source.includes("gb.hasLabData || gb.testedCount > 0 ? '全项达标"), 'full compliance requires test samples')
assert.ok(!dispatch.includes('em.plans[0]') && !dispatch.includes('plants[0]'), 'draft generation must not hard-code the first plan or plant')
assert.ok(secondary.includes('<Secondary3D pumphouse={cur} tank={curTank} dataMeta={d?.dataMeta} security={{ points: ['), 'security points must reach Secondary3D')
assert.ok(twin.includes("value == null ? '未知/未接入'"), 'missing security measurements must render as unknown')
assert.ok(twin.includes("['水浸', securityText(state.floodAlarm)]"), 'flood state must render unknown when absent')
assert.ok(twin.includes("['烟感', securityText(state.smokeAlarm)]"), 'smoke state must render unknown when absent')
console.log('T26-FIX-20a static checks passed')
