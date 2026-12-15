import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { fileURLToPath } from 'node:url'
import path from 'node:path'

const here = path.dirname(fileURLToPath(import.meta.url))
const files = ['textures.js', 'siteKit.js', 'daylightEnv.js', 'index.js']
for (const file of files) { const source = await readFile(path.join(here, file), 'utf8'); assert.ok(source.length > 100, `${file} should exist and contain implementation`); await import(path.join(here, file)) }
const canvasTextureNames = ['concreteWallTex', 'concreteTopTex', 'asphaltRoadTex', 'crosswalkTex', 'parkingLotTex', 'grassTex', 'stoneSlopeTex', 'corrugatedSteelTex', 'solarPanelTex', 'waterRippleTex', 'masonryTex']
const textures = await import('./textures.js')
for (const name of canvasTextureNames) assert.equal(typeof textures[name], 'function', `${name} export`)
assert.equal(typeof textures.disposeRealisticTextures, 'function')
const kit = await import('./siteKit.js')
for (const name of ['buildCampusGroundAndRoads', 'buildCampusGateAndFence', 'buildInstancedTrees', 'buildBlueDosingTanks', 'buildIndustrialHall']) assert.equal(typeof kit[name], 'function', `${name} export`)
const env = await import('./daylightEnv.js')
assert.equal(env.readThemeMode(), 'day')
assert.equal(typeof env.createDaylightBackdrop, 'function'); assert.equal(typeof env.applyThemeLighting, 'function')
const api = await import('./index.js'); assert.equal(typeof api.disposeRealisticObject, 'function')
console.log('realistic module contracts: ok')
