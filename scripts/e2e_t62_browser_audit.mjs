#!/usr/bin/env node
import path from 'node:path';
import { createRequire } from 'node:module';
import os from 'node:os';
import fs from 'node:fs';
const routes = ['/biz/work/command-hub','/biz/report/lims-cma','/biz/report/lab-accr','/biz/order/shift-dispatch','/biz/supply/hydraulic-dq','/biz/supply/water-quality-deep','/biz/supply/burst-dma-takeover','/biz/supply/water-loss-pmz','/biz/supply/source-protect','/biz/supply/desalination','/biz/supply/direct-drink','/biz/supply/smart-valve','/biz/supply/sec-water','/biz/supply/booster-ops','/biz/supply/water-audit','/biz/supply/supply-chem','/biz/supply/pipe-disinf','/biz/cis/einvoice-clearing','/biz/cis/key-customer','/biz/cis/smart-meter','/biz/cis/water-tariff','/biz/cis/meter-verify','/biz/cis/water-install','/biz/cis/water-theft','/biz/cis/cis-credit','/biz/cis/cis-invoice','/biz/wwtp/mpc-shock','/biz/wwtp/reclaim-net','/biz/wwtp/odor-env','/biz/wwtp/biosolids','/biz/wwtp/ind-sewage','/biz/wwtp/lab-waste','/biz/wwtp/carbon-chem','/biz/wwtp/sludge-gas','/biz/wwtp/wwtp-energy','/biz/wwtp/mbr-maint','/biz/drainage/gas-cso','/biz/drainage/sponge-carbon','/biz/drainage/dredge-sludge','/biz/drainage/sponge-flood','/biz/drainage/pipe-rehab','/biz/drainage/rain-storage','/biz/drainage/misconnect','/biz/drainage/drain-silt','/biz/drainage/rain-outfall','/biz/hydro/three-lines','/biz/hydro/water-right','/biz/hydro/basin-enforce','/biz/hydro/eco-dispatch-rural','/biz/hydro/hydro-gate','/biz/hydro/algae-eco','/biz/hydro/groundwater','/biz/hydro/flood-reservoir','/biz/hydro/river-sand','/biz/hydro/levee-ops','/biz/hydro/hydro-power','/biz/hydro/dam-telemetry','/biz/hydro/hydro-drought','/biz/hydro/canal-quota','/biz/rural/county-manage','/biz/rural/rural-wq','/biz/rural/rural-sewage','/biz/rural/rural-pipe','/biz/rural/rural-meter','/biz/rural/rural-tank','/biz/rural/rural-fee','/biz/rural/rural-source','/biz/safety/site-hse-std','/biz/safety/emergency-cmd','/biz/safety/water-safety','/biz/safety/env-drill','/biz/safety/occ-health','/biz/safety/contractor-hse','/biz/safety/hse-fire','/biz/safety/env-discharge','/biz/equip/cbm-lcc','/biz/equip/smart-fleet','/biz/equip/pump-health','/biz/equip/spare-parts','/biz/equip/equip-calib','/biz/equip/eam-lease','/biz/equip/eam-warranty','/biz/material/pipe-asset','/biz/material/chem-stock','/biz/material/supplier-perf','/biz/assess/hr-talent','/biz/assess/rd-innov','/biz/assess/org-training','/biz/public/citizen-engage','/biz/public/water-public','/biz/public/hotline-ops','/biz/public/citizen-open','/biz/public/ai-voice','/biz/project/pipeline-ops','/biz/project/proj-settle','/biz/project/proj-bid','/biz/finance/treasury-site','/biz/finance/group-audit','/biz/finance/energy-vpp','/biz/finance/esg-carbon','/biz/finance/cap-finance','/biz/finance/contract-law','/biz/finance/fixed-asset','/biz/finance/water-insure','/biz/finance/budget-cap','/biz/finance/ppp-avail','/biz/data/data-asset-openapi','/biz/data/data-privacy','/biz/data/data-ops','/biz/data/bim-twin','/biz/data/iot-firmware','/biz/data/open-api','/biz/data/data-arch','/biz/data/data-export','/biz/config/ai-model-edge-kg','/biz/config/ai-govern','/biz/config/knowledge-base','/biz/config/ai-agent','/biz/iot/scada-ctrl','/biz/system/security-compliance','/biz/system/auth-seal','/biz/system/priv-grant','/biz/system/microservices','/sys/supply','/sys/drainage','/sys/hydro','/open/service'];
if (process.argv.includes('--dry-run')) { console.log('待巡检路由（' + routes.length + ' 个）：'); routes.forEach((r, i) => console.log(String(i + 1).padStart(2, '0') + '. ' + r)); process.exit(0); }
const baseURL = (process.env.BASE_URL || 'http://127.0.0.1:8088').replace(/\/$/, '');
const modulePath = process.env.PLAYWRIGHT_MODULE || '/Users/lusd/smart-finance-platform/ruoyi-fastapi-frontend/node_modules/playwright';
const require = createRequire(import.meta.url);
let chromium;
try { ({ chromium } = require(modulePath)); } catch (e) { console.error('无法加载 Playwright 模块 ' + modulePath + ': ' + e.message); process.exit(2); }
function findChrome() {
  if (process.env.CHROME_EXEC) return process.env.CHROME_EXEC;
  try { return fs.readdirSync(path.join(os.homedir(), 'Library/Caches/ms-playwright')).filter(n => /^chromium_headless_shell-/.test(n)).sort((a,b) => b.localeCompare(a, undefined, {numeric:true})).map(n => path.join(os.homedir(), 'Library/Caches/ms-playwright', n, 'chrome-headless-shell-mac-arm64/chrome-headless-shell')).find(fs.existsSync); } catch { return undefined; }
}
const routesResult = [];
let browser;
try {
  const exe = findChrome();
  browser = await chromium.launch({headless:true, ...(exe ? {executablePath:exe} : {})});
  const context = await browser.newContext();
  const page = await context.newPage();
  await page.goto(baseURL + '/login', {waitUntil:'domcontentloaded', timeout:30000});
  await page.locator('input[autocomplete="username"]').fill(process.env.SW_USER || 'admin');
  await page.locator('input[autocomplete="current-password"]').fill(process.env.SW_PASS || 'Sw@2026');
  await page.locator('form.lg-card button.lg-submit').click();
  await page.waitForURL(url => !url.pathname.endsWith('/login'), {timeout:20000});
  const cookies = await context.cookies();
  if (!cookies.some(c => c.name && c.value)) throw new Error('登录成功后未发现会话 Cookie');
  console.log('登录成功，已建立 Cookie 会话（' + cookies.length + ' 个 Cookie）');
  for (const route of routes) {
    const started = Date.now(), errors = [];
    const onPageError = e => errors.push('pageerror: ' + e.message);
    const onConsole = m => { const t=m.text(); if(m.type()==='error' && !/favicon(?:\.ico)?[^\n]*404/i.test(t)) errors.push('console.error: '+t); };
    const onResponse = r => { const u=new URL(r.url()); if(r.status()>=400 && u.pathname.startsWith('/api/')) errors.push('API HTTP '+r.status()+': '+u.pathname); };
    page.on('pageerror',onPageError); page.on('console',onConsole); page.on('response',onResponse);
    try {
      await page.goto(baseURL + route, {waitUntil:'domcontentloaded',timeout:30000});
      try { await page.waitForLoadState('networkidle',{timeout:2500}); } catch { await page.waitForTimeout(400); }
      if(route==='/open/service') {
        const initial=await page.locator('body').innerText();
        if(!initial.includes('停水公告') || !initial.includes('便民服务')) errors.push('公众门户缺少停水公告或便民服务文案');
        const before=await page.evaluate(()=>localStorage.getItem('sw_open_a11y'));
        await page.getByRole('button',{name:'切换长辈关怀与无障碍模式'}).click();
        const after=await page.evaluate(()=>localStorage.getItem('sw_open_a11y'));
        if(after!=='1' || after===before) errors.push('无障碍模式未切换：前='+before+'，后='+after);
      }
      const body=await page.locator('body').innerText();
      if(body.trim().length<=30) errors.push('正文过短（'+body.trim().length+' 字符），疑似白屏');
      if(/\bNaN\b/.test(body)) errors.push('正文包含 NaN');
      if(body.includes('[object Object]')) errors.push('正文包含 [object Object]');
      if(/\bundefined\b/.test(body)) errors.push('正文包含裸 undefined');
    } catch(e) { errors.push('巡检异常: '+e.message); }
    finally { page.off('pageerror',onPageError); page.off('console',onConsole); page.off('response',onResponse); }
    const rec = {route,elapsed:Date.now()-started,errors};
    routesResult.push(rec);
    console.log('[' + routesResult.length + '/' + routes.length + '] ' + route + ' | ' + rec.elapsed + 'ms | ' + (errors.length ? '失败' : '通过'));
  }
} catch(e) { routesResult.push({route:'登录/浏览器初始化',elapsed:0,errors:[e.message]}); }
finally { if(browser) await browser.close(); }
console.log('\n全站浏览器巡检汇总'); console.log('路由 | 耗时 | 状态 | 异常明细');
for(const r of routesResult) console.log(r.route+' | '+r.elapsed+'ms | '+(r.errors.length?'失败':'通过')+' | '+(r.errors.length?r.errors.join('；'):'无'));
const failed=routesResult.filter(r=>r.errors.length).length; console.log('合计 '+routesResult.length+' 项，失败 '+failed+' 项'); process.exit(failed?1:0);
