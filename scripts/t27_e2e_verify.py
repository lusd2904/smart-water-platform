#!/usr/bin/env python3
"""T27 三账号 × 双分辨率：全站渲染、防遮挡及 A/B/C 示范链巡检（免 Docker）。

先在宿主机启动平台，或用 --base 指向已运行的平台；脚本不启动或修改服务。
依赖：python3 -m pip install playwright；python3 -m playwright install chromium。
设置 SW_SMOKE_PASSWORD 后运行 python3 scripts/t27_e2e_verify.py；
也可 --creds /path/to/creds.json，文件格式为 {"用户名": "口令"}。
默认账号 jituan/quyu/jinhu；独立口令可用 SW_SMOKE_PASSWORD_<大写用户名>。
--help 不读取凭据、不导入 Playwright、不连接平台。
退出码：0 全通过，1 巡检失败，2 配置错误。截图及报告默认 /tmp/swd/t27_e2e。
仅在各链起点使用 goto；其余必须真实点击，不注入链接或补写查询参数。
缺失功能、权限不足、上下文丢失均记失败，不计作跳过或成功。
"""
import argparse
import asyncio
import hashlib
import json
import os
import re
import sys
import time
from datetime import datetime, timezone
from pathlib import Path
from urllib.parse import parse_qs, urljoin, urlsplit

# Reuse T26's UI authentication and bounded renderer/screenshot conventions.
from t26_3d_verify import (
    CHROMIUM_ARGS, ERROR_TEXT_JS, ERROR_TEXT_PATTERN, NOISE, close_resource,
    evaluate_with_timeout, png_content_stats, safe_text, screenshot_with_timeout, ui_login,
)

USERS = ('jituan', 'quyu', 'jinhu')
VIEWPORTS = ({'width': 1920, 'height': 1080}, {'width': 1440, 'height': 900})
DOMAINS = ('cockpit', 'supply', 'drainage', 'wwtp', 'hydro', 'ai')
# Local module registries add new routes automatically. This fallback also works
# without frontend sources. Explicit aliases below document legacy redirects.
ROUTES = (
    '/portal', '/',
    '/cockpit/overview', '/cockpit/region', '/cockpit/city-twin', '/cockpit/benchmark',
    '/cockpit/business', '/cockpit/project', '/cockpit/safety',
    '/supply/overview', '/supply/source', '/supply/source?view=plant', '/supply/raw',
    '/supply/leak', '/supply/leak?view=network', '/supply/secondary',
    '/supply/quality', '/supply/dispatch', '/supply/rural-supply',
    '/drainage/twin', '/drainage/network', '/drainage/pump', '/drainage/outfall',
    '/drainage/rural', '/drainage/flood', '/drainage/dispatch',
    '/wwtp/twin', '/wwtp/production', '/wwtp/control', '/wwtp/quality',
    '/wwtp/equipment', '/wwtp/sludge', '/wwtp/safety', '/wwtp/staff',
    '/hydro/rain', '/hydro/reservoir', '/hydro/levee', '/hydro/flood', '/hydro/project',
    '/ai/ask', '/ai/agent', '/ai/vision', '/ai/predict', '/ai/assistant',
    '/biz/archive', '/biz/archive/household', '/biz/work/home', '/biz/work/alarms',
    '/biz/order/leak', '/biz/order/dispatch', '/biz/order/workorders',
    '/biz/equip/ledger', '/biz/safety/hazards', '/biz/report/lab',
    '/biz/data/quality', '/biz/iot/overview', '/biz/config/ai-models',
)
ALIASES = {
    '/portal': ('/',), '/wwtp/staff': ('/biz/assess/staff',),
    '/biz/archive': ('/biz/archive/household',),
}
SELECTORS = {
    'EightMapsBar': '.sup-8bar,[data-testid="eight-maps-bar"],[data-component="EightMapsBar"]',
    'WaterChainBar': '.water-chain-bar,.water-chain,.water-chainbar,.wc-bar,[data-testid="water-chain-bar"],[data-component="WaterChainBar"]',
    'mapLegend': '.map-legend,.m3d-legend,.tw3-legend,.t3-legend,.ck-legend,.dma3d-legend,.f3d-legend,.underground-net3d__legend,[data-testid="map-legend"],[aria-label="地图图例"]',
    'hud': '.hud-col.l,.hud-col.r,.hud-left,.hud-right,.t3-side,[data-testid="hud-left"],[data-testid="hud-right"]',
}
ERROR_PATTERN = ERROR_TEXT_PATTERN.pattern + r'|页面不存在|当前角色无.*权限|请求失败|查询失败|该模块属于后续期次'
CONTEXT_KEYS = ('entityType', 'entityId', 'from')
CONTROLS = 'a[href],button,[role="button"],[role="tab"],.hud-seg span,.sup-seg span,.hud-chip'
# Generic 二维流程 is deliberately not accepted as proof of a P&ID diagram.
FEATURES = {
    'hgl': (r'HGL|水力坡线|水头曲线', '.hgl-profile,.hgl-chart,.hgl-section,[data-testid="hgl-profile"],[data-testid="hgl-chart"]'),
    'pid': (r'P\s*&\s*ID|工艺仪表', '.pid-diagram,.pid-stage,[data-testid="pid-diagram"],[aria-label*="P&ID"]'),
    'profile': (r'纵断面|纵剖面', '.network-profile,.pipe-profile,.longitudinal-profile,[data-testid="network-profile"],[aria-label*="纵断面"]'),
    'mixed': (r'混接|旱天出流|晴天出流', '.cross-connect,.mixed-connection,[data-testid="cross-connect"]'),
}
# Exact target routes; labels support real React buttons without href attributes.
CHAINS = {
    'A': (
        ('集团', '/cockpit/overview', r'集团|驾驶舱总览', None),
        ('供水漏损', '/supply/leak', r'管网漏损|漏损与五级分区|漏损', None),
        ('供水总览 HGL', '/supply/overview', r'综合一张图|供水总览|总览.*HGL', 'hgl'),
        ('AI 研判', '/ai/agent', r'智能体研判|AI.*研判', None),
        ('供水调度', '/supply/dispatch', r'供水调度|调度', None),
        ('漏损工单', '/biz/order/leak', r'漏损工单|去业务系统.*工单', None),
    ),
    'B': (
        ('水雨情', '/hydro/rain', r'水雨情|雨情', None),
        ('防汛排涝', '/drainage/flood', r'防汛排涝|防汛', None),
        ('一体化调度', '/drainage/dispatch', r'一体化调度|调度', None),
        ('污水孪生 P&ID', '/wwtp/twin', r'污水.*孪生|孪生总览|污水厂', 'pid'),
        ('排口', '/drainage/outfall', r'排口河道|排口', None),
    ),
    'C': (
        ('排口混接', '/drainage/outfall', r'排口', 'mixed'),
        ('管网纵断面', '/drainage/network', r'管网|纵断面', 'profile'),
        ('AI 问诊', '/ai/assistant', r'AI\s*问诊|AI\s*助手|问诊', None),
        ('排水户档案', '/biz/archive/household', r'排水户档案|档案.*办理', None),
    ),
}

# CSS DOMRects account for ScreenFit scaling. Legacy swatches resolve to their
# map legend container; ECharts' own chart legends are not map overlays.
GEOMETRY_JS = r"""selectors => {
 const visible=e=>{const r=e.getBoundingClientRect(),s=getComputedStyle(e);
  return r.width>0&&r.height>0&&s.display!=='none'&&s.visibility!=='hidden'&&s.opacity!=='0'&&
   (!e.checkVisibility||e.checkVisibility({opacityProperty:true,visibilityProperty:true,contentVisibilityAuto:true}));};
 const query=s=>[...document.querySelectorAll(s)].filter(visible);
 const outermost=xs=>[...new Set(xs)].filter(e=>!xs.some(p=>p!==e&&p.contains(e)));
 const nodes={};for(const [kind,sel] of Object.entries(selectors))nodes[kind]=outermost(query(sel));
 const legacy=query('.sup-lg,.drh-lg').map(e=>e.closest('.sup-a-float,.sup-ovl,.drh-float')||e.parentElement);
 nodes.mapLegend=outermost([...nodes.mapLegend,...legacy].filter(visible));
 const rect=e=>{const r=e.getBoundingClientRect();return {x:r.x,y:r.y,right:r.right,bottom:r.bottom,width:r.width,height:r.height};};
 const describe=e=>({tag:e.tagName,className:e.getAttribute('class')||'',
  text:(e.innerText||e.getAttribute('aria-label')||'').replace(/\s+/g,' ').trim().slice(0,120),rect:rect(e)});
 const result={groups:{},pairs:[],overlaps:[],clipped:[],missing:[]};
 for(const [kind,els] of Object.entries(nodes)){
  result.groups[kind]=els.map(describe);
  for(const e of els){const r=rect(e);if(r.x<0||r.y<0||r.right>innerWidth+0.01||r.bottom>innerHeight+0.01)
   result.clipped.push({kind,...describe(e)});}
 }
 const groups=Object.keys(nodes);
 // Compare all different groups, including EightMapsBar vs WaterChainBar and
 // bars vs legends. Nested content in an embedded HUD map is containment.
 for(let i=0;i<groups.length;i++)for(let j=i+1;j<groups.length;j++){
  for(const a of nodes[groups[i]])for(const b of nodes[groups[j]]){
   if(a===b||a.contains(b)||b.contains(a))continue;
   const ar=rect(a),br=rect(b),width=Math.max(0,Math.min(ar.right,br.right)-Math.max(ar.x,br.x)),
    height=Math.max(0,Math.min(ar.bottom,br.bottom)-Math.max(ar.y,br.y));
   const pair={a:{kind:groups[i],...describe(a)},b:{kind:groups[j],...describe(b)},area:width*height};
   result.pairs.push(pair);if(pair.area>0)result.overlaps.push(pair);
  }
 }
 if(location.pathname.startsWith('/supply/')&&!nodes.EightMapsBar.length)result.missing.push('EightMapsBar');
 const hasStage=!!document.querySelector('.hud-stage,.sup-stage,.hud-stage-bg');
 if(hasStage&&!nodes.mapLegend.length)result.missing.push('mapLegend');
 if(hasStage&&!nodes.hud.length)result.missing.push('left/right HUD');
 if(hasStage&&!nodes.WaterChainBar.length)result.missing.push('WaterChainBar');
 result.maxOverlapArea=Math.max(0,...result.pairs.map(p=>p.area));
 return result;
}"""
READY_JS = r"""() => {
 const visible=e=>{const r=e.getBoundingClientRect(),s=getComputedStyle(e);return r.width>0&&r.height>0&&s.display!=='none'&&s.visibility!=='hidden'&&s.opacity!=='0';};
 const root=document.querySelector('.pt,.portal,.biz-main,.page');
 const loading=[...document.querySelectorAll('.loading,.biz-loading,.tw-loading,.tw3-loading,.t3-loading')].some(visible);
 return !!root&&visible(root)&&!loading&&((root.innerText||'').trim().length>0||!!root.querySelector('canvas,svg'));
}"""


def clean(value, secrets):
    """Redact before truncating/serialization, including nested diagnostics."""
    if isinstance(value, dict):
        return {key: clean(val, secrets) for key, val in value.items()}
    if isinstance(value, (list, tuple)):
        return [clean(val, secrets) for val in value]
    if isinstance(value, str):
        for secret in sorted(set(secrets), key=len, reverse=True):
            if secret:
                value = value.replace(secret, '[redacted]')
        return safe_text(value, limit=None)
    return value


def credentials(args):
    data = {}
    if args.creds:
        try:
            data = json.loads(Path(args.creds).read_text(encoding='utf-8'))
        except (OSError, ValueError):
            raise ValueError('--creds 无法读取为 JSON 对象') from None
        if not isinstance(data, dict):
            raise ValueError('--creds 须为 {用户名: 口令} JSON 对象')
    result = {}
    for user in args.users:
        password = data.get(user) or os.environ.get('SW_SMOKE_PASSWORD_' + user.upper()) or os.environ.get('SW_SMOKE_PASSWORD')
        if not isinstance(password, str) or not password.strip():
            raise ValueError(f'账号 {user} 缺少口令，请使用环境变量或 --creds')
        result[user] = password
    return result


def all_routes():
    routes = list(ROUTES)
    root = Path(__file__).resolve().parent.parent / 'frontend/src/pages'
    for domain in DOMAINS:
        file = root / domain / 'index.js'
        if file.is_file():
            routes.extend(re.findall(r"['\"](/" + domain + r"/[^'\"]+)['\"]\s*:", file.read_text(encoding='utf-8')))
    return list(dict.fromkeys(routes))


def route_matches(actual, expected):
    current, target = urlsplit(actual), urlsplit(expected)
    if current.path not in (target.path,) + ALIASES.get(target.path, ()):
        return False
    actual_q = parse_qs(current.query, keep_blank_values=True)
    return all(actual_q.get(k) == v for k, v in parse_qs(target.query, keep_blank_values=True).items())


def context_check(before, after, href=None):
    previous = parse_qs(urlsplit(before).query, keep_blank_values=True)
    current = parse_qs(urlsplit(after).query, keep_blank_values=True)
    context = {k: current.get(k, [''])[0] for k in CONTEXT_KEYS}
    failures = [f'{key} 缺失、空值或重复' for key in CONTEXT_KEYS
                if len(current.get(key, [])) != 1 or not context[key].strip()]
    for key in ('entityType', 'entityId'):
        if previous.get(key) and current.get(key) != previous[key]:
            failures.append(f'{key} 在链路中丢失或改变')
    if context['from']:
        source = urlsplit(before)
        allowed = {source.path, source.path + ('?' + source.query if source.query else '')}
        allowed.update(previous.get('from', []))
        if context['from'] not in allowed:
            failures.append('from 既非来源路由也非继承的链路来源')
    if href:
        for key, values in parse_qs(urlsplit(href).query, keep_blank_values=True).items():
            if current.get(key) != values:
                failures.append(f'点击链接中的 {key} 未透传')
    return {'status': 'fail' if failures else 'pass', 'values': context, 'failures': failures}


def fail(item, reason):
    item.setdefault('failures', []).append(str(reason))
    item['status'] = 'fail'


async def ready(page, args):
    await page.wait_for_function(READY_JS, timeout=args.timeout)
    await evaluate_with_timeout(page, '() => document.fonts.ready.then(() => true)', args.timeout)
    await asyncio.sleep(args.settle_ms / 1000)


async def snapshot(page, args, item, label):
    """Full-page screenshot and two geometry observations across layout frames."""
    item['url'] = page.url
    item['geometry'] = []
    for _ in range(2):
        geometry = await evaluate_with_timeout(page, GEOMETRY_JS, args.timeout, args.selectors)
        item['geometry'].append(geometry)
        if geometry['overlaps'] or geometry['clipped'] or geometry['missing']:
            fail(item, f"DOM 防遮挡：重叠 {len(geometry['overlaps'])}，越界 {len(geometry['clipped'])}，缺失 {geometry['missing']}")
        await asyncio.sleep(0.2)
    matches = await evaluate_with_timeout(page, ERROR_TEXT_JS, args.timeout, ERROR_PATTERN)
    item['visibleErrors'] = matches
    if matches:
        fail(item, '可见页面错误')
    suffix = hashlib.sha256(label.encode('utf-8')).hexdigest()[:10]
    image_path = args.out / (re.sub(r'[^\w.-]+', '_', label)[:160] + '_' + suffix + '.png')
    await screenshot_with_timeout(page, args.timeout, path=str(image_path), full_page=True)
    item['screenshot'] = str(image_path)
    item['png'] = await asyncio.to_thread(png_content_stats, image_path)
    if not all(item['png'].get(k) for k in ('valid_png', 'nonuniform', 'nonblack')):
        fail(item, '截图无效、全黑或纯色')


def attach_errors(page, errors, secrets, phase):
    def console(message):
        if message.type == 'error':
            errors.append(clean({'kind': 'console.error', 'phase': phase['name'], 'message': message.text,
                                 'swiftshaderNoise': any(n.lower() in message.text.lower() for n in NOISE)}, secrets))

    def pageerror(error):
        errors.append(clean({'kind': 'pageerror', 'phase': phase['name'], 'message': str(error)}, secrets))

    # Every console.error counts. Even known GPU noise is retained for the zero-error check.
    page.on('console', console)
    page.on('pageerror', pageerror)


async def visible_first(locator):
    for index in range(min(await locator.count(), 300)):
        candidate = locator.nth(index)
        if await candidate.is_visible():
            return candidate
    return None


async def feature(page, key, args):
    pattern, proof = FEATURES[key]
    marker = await visible_first(page.locator(proof))
    result = {'feature': key, 'proofSelector': proof, 'status': 'pass'}
    if marker is None:
        control = await visible_first(page.locator(CONTROLS).filter(has_text=re.compile(pattern, re.I)))
        if control is None:
            raise RuntimeError(f'找不到 {key} 功能控件或可见渲染结果')
        result['clicked'] = await control.inner_text()
        await control.click(timeout=args.timeout)
        await page.wait_for_function(
            "s => [...document.querySelectorAll(s)].some(e => {const r=e.getBoundingClientRect();return r.width>0&&r.height>0&&getComputedStyle(e).visibility!=='hidden';})",
            arg=proof, timeout=args.timeout)
        await ready(page, args)
    else:
        result['alreadyVisible'] = True
    return result


async def click_transition(page, target, label_pattern, args):
    """Prefer entity-bearing links; otherwise click a bounded real button label.

    force=True is never used: an obstructed control must fail the inspection.
    """
    candidates = []
    anchors = page.locator('a[href],[data-to],[data-href]')
    for index in range(min(await anchors.count(), 500)):
        node = anchors.nth(index)
        href = await node.get_attribute('href') or await node.get_attribute('data-to') or await node.get_attribute('data-href')
        if not href:
            continue
        absolute = urljoin(page.url, href)
        if urlsplit(absolute).netloc != urlsplit(page.url).netloc or not route_matches(absolute, target):
            continue
        if await node.is_visible():
            q = parse_qs(urlsplit(absolute).query)
            candidates.append((sum(bool(q.get(k)) for k in CONTEXT_KEYS), node, absolute))
    if candidates:
        _, node, href = max(candidates, key=lambda entry: entry[0])
    else:
        href = None
        nodes = page.locator(CONTROLS).filter(has_text=re.compile(label_pattern, re.I))
        node = None
        for index in range(min(await nodes.count(), 300)):
            possible = nodes.nth(index)
            if await possible.is_visible() and len((await possible.inner_text()).strip()) <= 90:
                node = possible
                break
        if node is None:
            raise RuntimeError(f'未找到指向 {target} 的可见业务链接/按钮')
    before = page.url
    text = await node.inner_text()
    await node.click(timeout=args.timeout)
    deadline = time.monotonic() + args.timeout / 1000
    while not route_matches(page.url, target) and time.monotonic() < deadline:
        await asyncio.sleep(0.1)
    if not route_matches(page.url, target) or page.url == before:
        raise RuntimeError(f'点击后路由未切换到 {target}；实际 {urlsplit(page.url).path}')
    await ready(page, args)
    return {'method': 'click', 'text': text, 'href': href, 'before': before, 'after': page.url}


async def verify_route(context, args, route, prefix, secrets):
    item = {'kind': 'page', 'route': route, 'status': 'pass', 'errors': []}
    page = await context.new_page()
    attach_errors(page, item['errors'], secrets, {'name': route})
    try:
        response = await page.goto(args.base + route, wait_until='domcontentloaded', timeout=args.timeout)
        if response and response.status >= 400:
            fail(item, f'HTTP {response.status}')
        await ready(page, args)
        if not route_matches(page.url, route):
            fail(item, f'路由错误：{urlsplit(page.url).path}')
        item['aliasUsed'] = urlsplit(page.url).path != urlsplit(route).path
        await snapshot(page, args, item, prefix + '_' + route)
    except asyncio.CancelledError:
        fail(item, '路由或整次运行超时')
        raise
    except Exception as error:
        fail(item, error)
    finally:
        if not await close_resource(page, run_before_unload=False):
            fail(item, '页面关闭失败')
        item['consoleErrorCount'] = sum(e['kind'] == 'console.error' for e in item['errors'])
        item['pageErrorCount'] = sum(e['kind'] == 'pageerror' for e in item['errors'])
        if item['errors']:
            fail(item, 'console.error / pageerror 必须为 0')
    return clean(item, secrets)


async def verify_chain(context, args, key, prefix, secrets):
    chain = {'kind': 'chain', 'name': key, 'status': 'pass', 'steps': [], 'errors': []}
    page = await context.new_page()
    phase = {'name': 'start'}
    attach_errors(page, chain['errors'], secrets, phase)
    blocked = False
    try:
        for index, (name, route, pattern, required_feature) in enumerate(CHAINS[key]):
            step = {'name': name, 'expectedRoute': route, 'status': 'pass'}
            chain['steps'].append(step)
            phase['name'] = name
            if blocked:
                fail(step, '前一步路由未走通，后续步骤阻塞')
                continue
            try:
                if index == 0:
                    await page.goto(args.base + route, wait_until='domcontentloaded', timeout=args.timeout)
                    await ready(page, args)
                    step['transition'] = {'method': 'start', 'after': page.url}
                else:
                    step['transition'] = await click_transition(page, route, pattern, args)
                if not route_matches(page.url, route):
                    raise RuntimeError(f'路由异常：期望 {route}，实际 {urlsplit(page.url).path}')
            except Exception as error:
                fail(step, error)
                step['actualUrl'] = page.url
                step['context'] = context_check(page.url, page.url)
                try:
                    await snapshot(page, args, step, f'{prefix}_chain_{key}_{index}_blocked')
                except Exception as capture_error:
                    fail(step, capture_error)
                blocked = True
                continue
            if index:
                movement = step['transition']
                step['context'] = context_check(movement['before'], movement['after'], movement['href'])
                if step['context']['status'] == 'fail':
                    fail(step, '；'.join(step['context']['failures']))
            # Continue gathering downstream evidence after feature/context failures.
            if required_feature:
                before_feature = page.url
                try:
                    step['feature'] = await feature(page, required_feature, args)
                    if not route_matches(page.url, route):
                        fail(step, '功能控件改变了预期业务路由')
                    if index or parse_qs(urlsplit(before_feature).query).get('entityId'):
                        step['featureContext'] = context_check(before_feature, page.url)
                        if step['featureContext']['status'] == 'fail':
                            fail(step, '功能切换丢失上下文：' + '；'.join(step['featureContext']['failures']))
                except Exception as error:
                    fail(step, error)
            try:
                await snapshot(page, args, step, f'{prefix}_chain_{key}_{index}_{name}')
            except Exception as error:
                fail(step, error)
        if any(step['status'] == 'fail' for step in chain['steps']):
            fail(chain, '至少一个业务步骤未通过')
    except asyncio.CancelledError:
        fail(chain, '链路或整次运行超时')
        raise
    finally:
        if not await close_resource(page, run_before_unload=False):
            fail(chain, '页面关闭失败')
        if chain['errors']:
            fail(chain, 'console.error / pageerror 必须为 0')
        chain['consoleErrorCount'] = sum(e['kind'] == 'console.error' for e in chain['errors'])
        chain['pageErrorCount'] = sum(e['kind'] == 'pageerror' for e in chain['errors'])
    return clean(chain, secrets)


def write_report(args, report, secrets):
    # Save after each result: a renderer timeout must not discard prior evidence.
    temporary = args.out / 'report.json.tmp'
    temporary.write_text(json.dumps(clean(report, secrets), ensure_ascii=False, indent=2), encoding='utf-8')
    temporary.replace(args.out / 'report.json')


async def run(args, creds, report):
    from playwright.async_api import async_playwright
    secrets = list(creds.values())
    async with async_playwright() as playwright:
        browser = await playwright.chromium.launch(args=CHROMIUM_ARGS, headless=not args.headed)
        try:
            for user, password in creds.items():
                for viewport in VIEWPORTS:
                    record = {'user': user, 'viewport': viewport, 'status': 'pass', 'results': []}
                    report['results'].append(record)
                    context = await browser.new_context(viewport=viewport, device_scale_factor=1)
                    context.set_default_timeout(args.timeout)
                    prefix = f'{user}_{viewport["width"]}x{viewport["height"]}'
                    try:
                        login_page = await context.new_page()
                        errors = []
                        attach_errors(login_page, errors, secrets, {'name': 'login'})
                        try:
                            await asyncio.wait_for(ui_login(login_page, args.base, user, password), args.timeout / 1000 + 30)
                            await ready(login_page, args)
                            if errors:
                                record['loginErrors'] = errors
                                raise RuntimeError('登录阶段 console.error / pageerror 必须为 0')
                        finally:
                            await close_resource(login_page, run_before_unload=False)
                        for route in args.routes:
                            item = await verify_route(context, args, route, prefix, secrets)
                            record['results'].append(item)
                            if item['status'] == 'fail':
                                record['status'] = 'fail'
                            write_report(args, report, secrets)
                        for key in CHAINS:
                            item = await verify_chain(context, args, key, prefix, secrets)
                            record['results'].append(item)
                            if item['status'] == 'fail':
                                record['status'] = 'fail'
                            write_report(args, report, secrets)
                    except asyncio.CancelledError:
                        fail(record, '整次巡检超时，当前组合未完成')
                        raise
                    except Exception as error:
                        fail(record, error)
                    finally:
                        if not await close_resource(context):
                            fail(record, '认证 context 关闭失败')
                        write_report(args, report, secrets)
        finally:
            await close_resource(browser)


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument('--base', default='http://localhost:8088', help='已运行的宿主机/远端平台地址')
    parser.add_argument('--users', default=','.join(USERS), help='三个用户名，逗号分隔')
    parser.add_argument('--creds', help='外部 JSON 凭据文件路径（不将口令放在命令行）')
    parser.add_argument('--out', type=Path, default=Path('/tmp/swd/t27_e2e'), help='截图与 report.json 目录')
    parser.add_argument('--routes', help='逗号分隔的路由子集；三条示范链仍全部执行；报告标记部分巡检')
    parser.add_argument('--timeout', type=int, default=15000, help='每项浏览器操作超时毫秒')
    parser.add_argument('--total-timeout', type=int, default=3600, help='整次运行超时秒')
    parser.add_argument('--settle-ms', type=int, default=1000, help='就绪后等待布局/异步渲染的毫秒数')
    parser.add_argument('--headed', action='store_true', help='显示 Chromium 窗口')
    parser.add_argument('--selectors', type=Path, help='可选 JSON：覆盖 EightMapsBar/WaterChainBar/mapLegend/hud CSS 选择器')
    args = parser.parse_args()
    args.users = [part.strip() for part in args.users.split(',') if part.strip()]
    if len(args.users) != 3 or len(set(args.users)) != 3 or any(not re.fullmatch(r'[A-Za-z0-9_-]+', u) for u in args.users):
        parser.error('--users 必须是三个不同的合法用户名')
    if args.timeout <= 0 or args.total_timeout <= 0 or args.settle_ms < 0:
        parser.error('--timeout/--total-timeout 必须大于 0，--settle-ms 不得小于 0')
    base = urlsplit(args.base)
    if base.scheme not in ('http', 'https') or not base.netloc or base.username or base.password or base.query or base.fragment:
        parser.error('--base 必须是无凭据、查询参数及 fragment 的 HTTP(S) 地址')
    args.base = args.base.rstrip('/')
    args.out = args.out.expanduser().resolve()
    subset = args.routes is not None
    args.routes = [r.strip() for r in args.routes.split(',')] if subset else all_routes()
    if any(not r.startswith('/') or r.startswith('//') or urlsplit(r).scheme or urlsplit(r).fragment for r in args.routes):
        parser.error('--routes 必须是站内绝对路径')
    selector_path = args.selectors
    args.selectors = dict(SELECTORS)
    try:
        if selector_path:
            overrides = json.loads(selector_path.read_text(encoding='utf-8'))
            if not isinstance(overrides, dict) or any(k not in SELECTORS or not isinstance(v, str) or not v.strip() for k, v in overrides.items()):
                raise ValueError('--selectors 只能包含非空的四组 CSS 选择器')
            args.selectors.update(overrides)
        creds = credentials(args)
    except (OSError, ValueError):
        print('配置错误：请检查环境变量、凭据 JSON 及选择器 JSON（内容不回显）', file=sys.stderr)
        return 2
    report = {'schema': 'T27-40', 'startedAt': datetime.now(timezone.utc).isoformat(),
              'base': args.base, 'users': args.users, 'viewports': VIEWPORTS, 'routes': args.routes,
              'partial': subset, 'selectors': args.selectors,
              'consolePolicy': 'all console.error and pageerror must be zero, including GPU noise',
              'status': 'running', 'results': []}
    secrets = list(creds.values())
    try:
        args.out.mkdir(parents=True, exist_ok=True)
        # wait_for must be constructed inside the running event loop (Python 3.11+).
        async def bounded_run():
            await asyncio.wait_for(run(args, creds, report), timeout=args.total_timeout)
        asyncio.run(bounded_run())
    except KeyboardInterrupt:
        report['error'] = '用户中断，巡检未完成'
    except Exception as error:
        report['error'] = clean(f'{type(error).__name__}: {error}', secrets)
    expected = len(args.users) * len(VIEWPORTS)
    complete = len(report['results']) == expected and all(len(r['results']) == len(args.routes) + len(CHAINS) for r in report['results'])
    failed = sum(r['status'] == 'fail' for r in report['results'])
    report['status'] = 'fail' if report.get('error') or failed or not complete else 'pass'
    report['complete'] = complete
    report['finishedAt'] = datetime.now(timezone.utc).isoformat()
    try:
        write_report(args, report, secrets)
    except OSError:
        print('报告目录不可写，无法保存验收结果', file=sys.stderr)
        return 2
    print(f"T27 {report['status']}：完成 {len(report['results'])}/{expected} 个账号视口组合，失败 {failed}；报告 {args.out / 'report.json'}")
    return 0 if report['status'] == 'pass' else 1


if __name__ == '__main__':
    raise SystemExit(main())
