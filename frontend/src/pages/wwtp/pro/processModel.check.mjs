import assert from 'node:assert/strict'
import { number, positive, loadKg, removalProfile, sludgeBalance, vibrationZone, rulCurve } from './processModel.js'

const close = (actual, expected) => assert.ok(Math.abs(actual - expected) < 1e-8)
assert.equal(number(null), null)
assert.equal(number(''), null)
assert.equal(number(NaN), null)
assert.equal(number(-120), -120) // Negative ORP remains a valid instrument value.
assert.equal(positive(-1), null)
assert.equal(loadKg(null, 300), null)
assert.equal(loadKg(1000, 300), 300) // m³/h × mg/L / 1000 = kg/h.
assert.equal(loadKg(0, 300), 0)

const profiles = removalProfile({ cod_in: 400, cod_out: 40, nh3_in: 0, nh3_out: 1, tn_in: 10, tn_out: 12 })
assert.deepEqual([profiles[0].rates[0], profiles[0].rates[3]], [0, 90])
assert.ok(profiles[0].concentrations[1] > profiles[0].concentrations[2])
assert.ok(profiles[1].rates.every(v => v === null))
assert.equal(profiles[2].rates[3], -20) // Do not hide deterioration with a 0% clamp.
assert.ok(profiles[3].concentrations.every(v => v === null))

assert.equal(sludgeBalance({}), null)
const b = sludgeBalance({ sludge: 100, power: 100000, pv_gen: 3000 })
close(b.wet, b.filtrate + b.cake)
close(b.ds, b.destroyed + b.residualDs)
close(b.fuel, b.electricity + b.heat + b.losses)
close(b.residualCake * .2, b.residualDs)
close(b.selfSupply, (b.electricity + 3000) / 100000 * 100)
assert.equal(sludgeBalance({ sludge: 100, power: 100000 }).selfSupply, null)
assert.equal(sludgeBalance({ sludge: 100, power: 0, pv_gen: 0 }).selfSupply, null)
assert.equal(sludgeBalance({ sludge: 100, power: 1, pv_gen: 0 }).selfSupply, 100)
const haul = sludgeBalance({ sludge: 100, power: 1000, pv_gen: 0 }, false)
assert.equal(haul.biogas, 0)
assert.equal(haul.residualCake, 100)
assert.equal(haul.selfSupply, 0)
assert.equal(sludgeBalance({ sludge: 0 }).wet, 0)

assert.equal(vibrationZone(null), null)
assert.equal(vibrationZone(-1), null)
for (const [value, zone] of [[0, 'A'], [2.3, 'B'], [4.5, 'C'], [7.1, 'D'], [12, 'D']]) assert.equal(vibrationZone(value).code, zone)
assert.deepEqual(rulCurve({ hasData: false, current: 4, slopePerDay: .1 }), [])
assert.deepEqual(rulCurve({ hasData: true, current: 4, slopePerDay: 0 }), [])
assert.deepEqual(rulCurve({ hasData: true, current: 4, slopePerDay: -.1 }), [])
assert.deepEqual(rulCurve({ hasData: true, current: 8, slopePerDay: .1 }), [[0, 0]])
const curve = rulCurve({ hasData: true, current: 4, slopePerDay: .1, tripThreshold: 8 })
close(curve[0][1], 40)
close(curve.at(-1)[1], 0)
assert.ok(curve.every((p, i) => !i || p[1] <= curve[i - 1][1]))
const long = rulCurve({ hasData: true, current: 1, slopePerDay: .001 })
assert.equal(long.at(-1)[0], 365)
assert.ok(long.at(-1)[1] > 0) // 365 days is a display horizon, not end of life.
process.stdout.write('T27-7 calculation checks passed: units, nulls, mass/energy balance, zones and RUL\n')
