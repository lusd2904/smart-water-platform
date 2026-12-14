#!/usr/bin/env python3
"""T26 全板块宏观/微观 3D 多账号双分辨率截图验收。口令只读取 SW_SMOKE_PASSWORD。"""
import argparse
import asyncio
import html
import json
import math
import os
import re
import struct
import sys
import time
import unicodedata
import zlib
from pathlib import Path

CHROMIUM_ARGS = ['--use-angle=swiftshader', '--enable-unsafe-swiftshader', '--ignore-gpu-blocklist']
NOISE = ('GPU stall', 'ReadPixels', 'Automatic fallback to software WebGL', 'WebGL: too many errors')
ERROR_TEXT_PATTERN = re.compile(
    r'is not defined|is not a function|Cannot read prop|undefined is not|TypeError|ReferenceError|'
    r'渲染失败|加载失败|场景异常|WebGL.*(失败|不支持)', re.I)
EVALUATE_TIMEOUT_MS = 2000
CLOSE_TIMEOUT_SECONDS = 2
# SwiftShader thresholds: opening stalls warn above 500 ms and fail at 1000 ms;
# steady state samples run every 1 s, with at least 8 samples and a 150 ms limit.
OPEN_STALL_WARN_MS = 500
OPEN_STALL_FAIL_MS = 1000
STEADY_RESPONSIVE_THRESHOLD_MS = 150
STEADY_SAMPLE_COUNT = 8
STEADY_SAMPLE_INTERVAL_SECONDS = 1
RESPONSIVE_SAMPLE_SECONDS = STEADY_SAMPLE_COUNT * STEADY_SAMPLE_INTERVAL_SECONDS


class MainThreadUnresponsive(TimeoutError):
    def __init__(self, timeout_ms, samples=None):
        super().__init__(f'主线程无响应 >{timeout_ms / 1000:g}s')
        self.samples = samples or []
        self.phase = None


async def evaluate_with_timeout(page, expression, timeout=EVALUATE_TIMEOUT_MS, *args):
    """Bound the entire driver round trip, including a renderer's queued execution."""
    try:
        return await asyncio.wait_for(page.evaluate(expression, *args), timeout=max(1, timeout) / 1000)
    except asyncio.TimeoutError:
        raise MainThreadUnresponsive(timeout) from None


async def close_resource(resource, **kwargs):
    """Disposal must also be bounded when a renderer or the driver is stuck."""
    if resource is None:
        return True
    try:
        await asyncio.wait_for(resource.close(**kwargs), timeout=CLOSE_TIMEOUT_SECONDS)
        return True
    except Exception:
        return False


async def screenshot_with_timeout(page, timeout, **kwargs):
    try:
        return await asyncio.wait_for(page.screenshot(timeout=timeout, **kwargs), timeout=timeout / 1000)
    except Exception as error:
        if isinstance(error, asyncio.TimeoutError) or type(error).__name__ == 'TimeoutError':
            raise MainThreadUnresponsive(timeout) from None
        raise


async def ui_login(page, base, username, password):
    """Same UI login flow as demo_record, with the supplied environment secret."""
    await page.goto(f'{base}/login', wait_until='domcontentloaded')
    inputs = page.locator('.lg-ipt input')
    await inputs.nth(0).wait_for(state='visible', timeout=15000)
    await inputs.nth(0).fill(username)
    await inputs.nth(1).fill(password)
    await asyncio.sleep(0.1)
    await page.locator('button.lg-submit').click()
    await asyncio.wait_for(page.wait_for_function("() => location.pathname === '/'", timeout=20000), timeout=21)
    await asyncio.sleep(1.2)

ROUTES = [
    ('/cockpit/overview', None), ('/cockpit/region', None),
    ('/cockpit/city-twin', ['城市水务 3D 沙盘']),
    ('/supply/overview', None), ('/supply/source', ['制水生产', '三维水厂孪生']),
    ('/supply/leak', ['DMA 水力 3D']), ('/supply/secondary', ['泵房室内 3D 孪生']),
    ('/supply/quality', ['全流程水质 3D']),
    ('/supply/dispatch', None), ('/supply/rural-supply', ['水站 3D 透视']),
    ('/drainage/network', ['地下管网 3D 透视']), ('/drainage/twin', ['地下管网 3D 透视']),
    ('/drainage/dispatch', ['厂站网河 3D 沙盘']), ('/drainage/pump', ['站内 3D 剖面孪生']),
    ('/drainage/flood', ['下凹立交 3D 实景']),
    ('/drainage/outfall', ['排口河道 3D 断面']),
    ('/hydro/reservoir', ['水库大坝 3D 枢纽']), ('/hydro/levee', ['堤防渗压剖切 3D']),
    ('/hydro/flood', ['水闸生态泄流 3D']),
    ('/hydro/rain', ['IDW 三维等雨量场']),
    ('/hydro/project', ['大坝安全 3D 监测']),
    ('/drainage/rural', ['一体化农污站 3D 透视']),
]
PNG_SIGNATURE = b'\x89PNG\r\n\x1a\n'


def safe_text(value, secret='', limit=400):
    text = str(value)
    if secret:
        text = text.replace(secret, '[redacted]')
    text = re.sub(r'(?i)bearer\s+[A-Za-z0-9._~+/=-]+', 'Bearer [redacted]', text)
    text = re.sub(r'(?i)(password|passwd|dsn|token|secret|authorization)(\s*[:=]\s*|\s+)[^\s,;]+', '[credential redacted]', text)
    text = re.sub(r'(?i)password|passwd|dsn|token|secret|authorization', '[credential]', text)
    return text[:limit] if limit is not None else text


def attach_listeners(page, errors, password):
    def console_error(message):
        if message.type != 'error' or any(noise.lower() in message.text.lower() for noise in NOISE):
            return
        errors.append(safe_text('console.error: ' + message.text, password))

    def page_error(error):
        name = getattr(error, 'name', '')
        text = f'{name}: {error}' if name else str(error)
        if any(noise.lower() in text.lower() for noise in NOISE):
            return
        errors.append(safe_text('pageerror: ' + text, password))

    page.on('console', console_error)
    page.on('pageerror', page_error)


def decode_png_samples(raw, max_samples=40000):
    """Decode 8-bit Chromium PNGs and return a bounded grid of RGB samples."""
    if not raw.startswith(PNG_SIGNATURE):
        return None
    pos, width, height, depth, color = 8, 0, 0, 0, 0
    packed = bytearray()
    while pos + 12 <= len(raw):
        length = struct.unpack('>I', raw[pos:pos + 4])[0]
        kind, data = raw[pos + 4:pos + 8], raw[pos + 8:pos + 8 + length]
        pos += length + 12
        if kind == b'IHDR':
            width, height, depth, color, compression, filtering, interlace = struct.unpack('>IIBBBBB', data)
            if depth != 8 or color not in (2, 6) or interlace != 0 or compression or filtering:
                return None
        elif kind == b'IDAT':
            packed.extend(data)
        elif kind == b'IEND':
            break
    channels = {2: 3, 6: 4}.get(color)
    if not width or not height or not channels:
        return None
    decoded = zlib.decompress(packed)
    stride, bpp = width * channels, channels
    prior = bytearray(stride)
    pixels, offset = [], 0
    step = max(1, math.ceil(math.sqrt((width * height) / max_samples)))
    for y in range(height):
        method = decoded[offset]
        scan = bytearray(decoded[offset + 1:offset + 1 + stride])
        offset += stride + 1
        for i in range(stride):
            left = scan[i - bpp] if i >= bpp else 0
            above = prior[i]
            upper_left = prior[i - bpp] if i >= bpp else 0
            if method == 1:
                scan[i] = (scan[i] + left) & 255
            elif method == 2:
                scan[i] = (scan[i] + above) & 255
            elif method == 3:
                scan[i] = (scan[i] + (left + above) // 2) & 255
            elif method == 4:
                p = left + above - upper_left
                pa, pb, pc = abs(p - left), abs(p - above), abs(p - upper_left)
                pred = left if pa <= pb and pa <= pc else above if pb <= pc else upper_left
                scan[i] = (scan[i] + pred) & 255
            elif method != 0:
                return None
        if y % step == 0:
            for x in range(0, width, step):
                pixels.append(tuple(scan[x * channels:x * channels + 3]))
        prior = scan
    return {'width': width, 'height': height, 'pixels': pixels}


def png_content_stats(path):
    """Decode common Chromium PNG formats to reject black or flat screenshots."""
    decoded = decode_png_samples(Path(path).read_bytes())
    if decoded is None:
        return {'valid_png': False, 'nonuniform': False, 'nonblack': False}
    pixels = decoded['pixels']
    return {'valid_png': True, 'nonuniform': len(set(pixels)) > 1,
            'nonblack': any(max(pixel) > 8 for pixel in pixels),
            'width': decoded['width'], 'height': decoded['height']}


def stage_canvas_dark_stats(raw):
    """Detect canvas crops that are almost entirely black or one flat base color."""
    decoded = decode_png_samples(raw)
    if decoded is None or not decoded['pixels']:
        return {'available': False, 'dark': False, 'black_ratio': 0.0, 'flat_ratio': 0.0}
    pixels = decoded['pixels']
    black_count = sum(1 for pixel in pixels if max(pixel) <= 12)
    buckets = {}
    for pixel in pixels:
        bucket = tuple(channel // 16 for channel in pixel)
        buckets.setdefault(bucket, []).append(pixel)
    dominant = max(buckets.values(), key=len)
    center = tuple(sum(pixel[i] for pixel in dominant) / len(dominant) for i in range(3))
    flat_count = sum(1 for pixel in pixels if max(abs(pixel[i] - center[i]) for i in range(3)) <= 12)
    black_ratio, flat_ratio = black_count / len(pixels), flat_count / len(pixels)
    return {'available': True, 'dark': black_ratio >= 0.95 or flat_ratio >= 0.95,
            'black_ratio': round(black_ratio, 4), 'flat_ratio': round(flat_ratio, 4),
            'sample_count': len(pixels), 'width': decoded['width'], 'height': decoded['height']}


METRICS_JS = """() => {
 const canvases = [...document.querySelectorAll('canvas')].filter(c => {
   const r = c.getBoundingClientRect(), s = getComputedStyle(c);
   return r.width > 0 && r.height > 0 && s.visibility !== 'hidden' && s.display !== 'none';
 });
 const large = canvases.map(c => ({width:c.width,height:c.height})).filter(c=>c.width>100&&c.height>100);
 const visible = e => { const r=e.getBoundingClientRect(), s=getComputedStyle(e);
  return r.width>0&&r.height>0&&s.visibility!=='hidden'&&s.display!=='none'&&s.opacity!=='0'; };
 const loading = [...document.querySelectorAll('.tw3-loading,.t3-loading,.m3d-loading'),
  ...document.querySelectorAll('body *')].filter((e,i,a) => a.indexOf(e)===i && visible(e) &&
   (e.matches('.tw3-loading,.t3-loading,.m3d-loading') ||
    (e.textContent||'').includes('加载中')));
 return {scrollHeight:document.documentElement.scrollHeight,innerHeight:window.innerHeight,
  noPageScroll:document.documentElement.scrollHeight <= window.innerHeight + 4,
  noLoadingStuck:loading.length===0,visibleLoadingCount:loading.length,
  canvasCount:canvases.length,largeCanvasCount:large.length,
  maxCanvas:large.reduce((a,c)=>c.width*c.height>a.width*a.height?c:a,{width:0,height:0})};
}"""

CANVAS_COVERAGE_JS = """() => {
 const visible = e => { const r=e.getBoundingClientRect(), s=getComputedStyle(e);
  return r.width>0&&r.height>0&&r.right>0&&r.bottom>0&&r.left<innerWidth&&r.top<innerHeight&&
   s.visibility!=='hidden'&&s.display!=='none'&&s.opacity!=='0'&&
   (!e.checkVisibility||e.checkVisibility({opacityProperty:true,visibilityProperty:true,contentVisibilityAuto:true})); };
 const canvases=[...document.querySelectorAll('canvas')].filter(visible);
 canvases.sort((a,b)=>{const ar=a.getBoundingClientRect(),br=b.getBoundingClientRect();return br.width*br.height-ar.width*ar.height;});
 const canvas=canvases[0];
 if(!canvas)return {available:false,ratio:0,canvas:{width:0,height:0},container:{width:0,height:0},containerType:'none'};
 const cr=canvas.getBoundingClientRect();
 let fixed=null, panel=null, node=canvas.parentElement;
 while(node){
  const r=node.getBoundingClientRect(), pos=getComputedStyle(node).position;
  if(pos==='fixed'){fixed={width:r.width,height:r.height};break;}
  if(!panel&&node.matches('.hud-panel,.panel')&&r.width>cr.width&&r.height>cr.height)
   panel={width:r.width,height:r.height};
  node=node.parentElement;
 }
 const container=fixed||panel;
 return {available:true,
  canvas:{width:cr.width,height:cr.height},container:container||{width:0,height:0},
  containerType:fixed?'fixed':panel?'panel':'none',fixedAncestorExists:!!fixed,
  intrinsic:{width:canvas.width,height:canvas.height},
  rect:{x:cr.x,y:cr.y,width:cr.width,height:cr.height}};
}"""

READY_FOR_3D_JS = """() => {
 const visible=e=>{const r=e.getBoundingClientRect(),s=getComputedStyle(e);
  return r.width>0&&r.height>0&&s.visibility!=='hidden'&&s.display!=='none'&&s.opacity!=='0';};
 const canvas=[...document.querySelectorAll('canvas')].some(e=>visible(e)&&e.width>100&&e.height>100);
 const loading=[...document.querySelectorAll('.tw3-loading,.t3-loading,.m3d-loading')].some(visible);
 let textLoading=false;
 if(!loading){const walker=document.createTreeWalker(document.body,NodeFilter.SHOW_TEXT);let node;
  while((node=walker.nextNode()))if((node.nodeValue||'').includes('加载中')&&visible(node.parentElement)){textLoading=true;break;}}
 return {canvas,loading:loading||textLoading};
}"""

ARM_LONG_TASK_OBSERVER_JS = """() => {
 const tasks=[]; let observer=null, clickAt=null;
 const append=entries=>{for(const entry of entries)tasks.push({startTime:entry.startTime,durationMs:entry.duration,name:entry.name});};
 window.__t26LongTaskAfterOpen={tasks,supported:false,clickAt:null};
 document.addEventListener('click',()=>{clickAt=performance.now();window.__t26LongTaskAfterOpen.clickAt=clickAt;},{capture:true,once:true});
 try{observer=new PerformanceObserver(list=>append(list.getEntries()));observer.observe({type:'longtask',buffered:true});window.__t26LongTaskAfterOpen.supported=true;window.__t26LongTaskAfterOpen.observer=observer;}catch(error){window.__t26LongTaskAfterOpen.error=String(error);}
 return {supported:window.__t26LongTaskAfterOpen.supported};
}"""

FINISH_LONG_TASK_OBSERVATION_JS = """() => new Promise(resolve => {
 const state=window.__t26LongTaskAfterOpen;
 if(!state)return resolve({supported:false,tasks:[],observationMs:0});
 const startedAt=performance.now(), finish=()=>{const observer=state.observer;if(observer){append(observer.takeRecords());observer.disconnect();}resolve({supported:state.supported,tasks:state.tasks||[],observationMs:state.clickAt==null?performance.now()-startedAt:performance.now()-state.clickAt,error:state.error||null});};
 const append=entries=>{for(const entry of entries)state.tasks.push({startTime:entry.startTime,durationMs:entry.duration,name:entry.name});};
 if(state.clickAt==null)return finish();
 const wait=()=>{const remaining=state.clickAt+10000-performance.now();if(remaining<=0)finish();else setTimeout(wait,Math.min(250,remaining));};wait();
})"""

CONTROL_DIAGNOSTICS_JS = r"""() => {
 const visible=e=>{const r=e.getBoundingClientRect(),s=getComputedStyle(e);
  return r.width>0&&r.height>0&&r.right>0&&r.bottom>0&&r.left<innerWidth&&r.top<innerHeight&&
   s.visibility!=='hidden'&&s.display!=='none'&&s.opacity!=='0'&&
   (!e.checkVisibility||e.checkVisibility({opacityProperty:true,visibilityProperty:true,contentVisibilityAuto:true}));};
 const describe=e=>{if(!e)return null;const text=(e.innerText||e.getAttribute('aria-label')||'').replace(/\s+/g,' ').trim();
  return {tag:e.tagName,className:String(e.className||''),text:text.slice(0,160),zIndex:getComputedStyle(e).zIndex};};
 return [...document.querySelectorAll('button,[role=button],[role=tab],.sup-seg button,.sup-seg span,.hud-seg button,.hud-seg span')]
  .map(e=>{const r=e.getBoundingClientRect(),top=
   r.width>0&&r.height>0?document.elementFromPoint(Math.max(0,Math.min(innerWidth-1,r.left+r.width/2)),
   Math.max(0,Math.min(innerHeight-1,r.top+r.height/2))):null;
   return {tag:e.tagName,className:String(e.className||''),text:(e.innerText||e.getAttribute('aria-label')||'').replace(/\s+/g,' ').trim().slice(0,160),
    visible:visible(e),ariaPressed:e.getAttribute('aria-pressed'),ariaSelected:e.getAttribute('aria-selected'),
    blockedBy:top&&top!==e&&!e.contains(top)?describe(top):null};})
  .filter(x=>x.text).slice(0,300);
}"""

ERROR_TEXT_JS = r"""patternSource => {
 const pattern=new RegExp(patternSource,'i');
 const visible=e=>{const r=e.getBoundingClientRect(),s=getComputedStyle(e);
  return r.width>0&&r.height>0&&r.right>0&&r.bottom>0&&r.left<innerWidth&&r.top<innerHeight&&
   s.visibility!=='hidden'&&s.display!=='none'&&s.opacity!=='0'&&
   (!e.checkVisibility||e.checkVisibility({opacityProperty:true,visibilityProperty:true,contentVisibilityAuto:true}));};
 const cache=new WeakMap();
 const renderedText=e=>{
  if(cache.has(e))return cache.get(e);
  if(e.matches('script,style,noscript')||!visible(e))return '';
  const parts=[];
  for(const n of e.childNodes){
   if(n.nodeType===Node.TEXT_NODE){
    const range=document.createRange();range.selectNodeContents(n);
    if([...range.getClientRects()].some(r=>r.width>0&&r.height>0&&r.right>0&&r.bottom>0&&r.left<innerWidth&&r.top<innerHeight))
     parts.push(n.textContent);
   }else if(n.nodeType===Node.ELEMENT_NODE)parts.push(renderedText(n));
  }
  const text=parts.join(' ').replace(/\s+/g,' ').trim();cache.set(e,text);return text;
 };
 const matches=[];
 for(const e of document.querySelectorAll('body *')){
  if(e.matches('script,style,noscript')||!visible(e))continue;
  const text=renderedText(e);
  const match=pattern.exec(text);
  // Prefer the smallest visible element so unrelated HUD text is not reported.
  if(match&&![...e.children].some(child=>pattern.test(renderedText(child)))){
   if(!matches.includes(text))matches.push(text);}
  if(matches.length>=10)break;
 }
 return matches;
}"""


def normalized_control_text(value):
    """Drop leading emoji and numeric label prefixes without changing labels such as ``3D``."""
    text = re.sub(r'[\s\u200d\ufe0e\ufe0f]+', '', value or '')
    while text:
        char = text[0]
        if char.isalnum() or unicodedata.category(char).startswith('L'):
            break
        text = text[1:]
    text = re.sub(r'^(?:[\(（]?\d{1,2}[\)）.、．]|[①②③④⑤⑥⑦⑧⑨⑩⑪⑫⑬⑭⑮⑯⑰⑱⑲⑳㉑㉒㉓㉔㉕㉖㉗㉘㉙㉚])', '', text)
    return text.casefold()


def control_is_active(class_name='', aria_pressed=None, aria_selected=None):
    classes = set(str(class_name or '').split())
    return 'on' in classes or str(aria_pressed).lower() == 'true' or str(aria_selected).lower() == 'true'


async def control_diagnostics(page, label, password=''):
    try:
        entries = await evaluate_with_timeout(page, CONTROL_DIAGNOSTICS_JS, EVALUATE_TIMEOUT_MS)
    except Exception:
        return []
    if not isinstance(entries, list):
        return []
    expected = normalized_control_text(label)
    candidates = []
    for entry in entries:
        if not isinstance(entry, dict):
            continue
        text = safe_text(entry.get('text', ''), password)
        if not text:
            continue
        blocker = entry.get('blockedBy')
        blocked_by = ''
        if isinstance(blocker, dict):
            blocked_by = ' '.join(str(part) for part in (
                blocker.get('tag'), blocker.get('className'), blocker.get('text'),
                'z-index=' + str(blocker.get('zIndex'))) if part)
        candidate = {
            'text': text,
            'normalized': normalized_control_text(text),
            'visible': bool(entry.get('visible')),
            'active': control_is_active(entry.get('className'), entry.get('ariaPressed'), entry.get('ariaSelected')),
            'blockedBy': safe_text(blocked_by, password) if blocked_by else None,
        }
        candidates.append(candidate)
    candidates.sort(key=lambda item: (item['normalized'] != expected, not item['visible'], item['text']))
    return candidates[:10]


async def click_matching_control(page, label, timeout, password=''):
    try:
        return await asyncio.wait_for(_click_matching_control(page, label, timeout, password),
                                      (timeout + EVALUATE_TIMEOUT_MS) / 1000)
    except asyncio.TimeoutError:
        # A missing control is different from a page whose renderer stopped responding.
        await evaluate_with_timeout(page, '() => 1')
        return {'status': 'not_found', 'matched': None, 'diagnostics': []}


async def _click_matching_control(page, label, timeout, password):
    expected = normalized_control_text(label)
    controls = page.locator('button, [role=button], [role=tab], .sup-seg button, .sup-seg span, .hud-seg button, .hud-seg span')
    deadline = time.monotonic() + max(0, timeout) / 1000
    matched_seen, click_error, click_elapsed, click_attempted = None, None, None, False

    def budget(limit):
        return max(1, min(limit, int((deadline - time.monotonic()) * 1000)))

    async def click_candidate(control):
        nonlocal matched_seen, click_error, click_elapsed, click_attempted
        click_started = None
        try:
            if time.monotonic() >= deadline:
                return None
            text = (await control.inner_text(timeout=budget(300)) or '').strip()
            if not text:
                text = (await control.get_attribute('aria-label', timeout=budget(300)) or '').strip()
            if normalized_control_text(text) != expected:
                return None
            matched_seen = safe_text(text, password)
            if not await control.is_visible():
                return None
            class_name = await control.get_attribute('class', timeout=budget(200)) or ''
            aria_pressed = await control.get_attribute('aria-pressed', timeout=budget(200))
            aria_selected = await control.get_attribute('aria-selected', timeout=budget(200))
            if control_is_active(class_name, aria_pressed, aria_selected):
                return {'status': 'already_active', 'matched': matched_seen}
            if time.monotonic() >= deadline:
                return None
            await control.scroll_into_view_if_needed(timeout=budget(1000))
            if time.monotonic() >= deadline:
                return None
            click_started = time.monotonic()
            click_attempted = True
            await control.click(timeout=budget(2000))
            return {'status': 'clicked', 'matched': matched_seen,
                    'openSampleMs': round((time.monotonic() - click_started) * 1000, 3)}
        except Exception as error:
            if matched_seen:
                click_error = safe_text(f'{type(error).__name__}: {error}', password)
            click_elapsed = round((time.monotonic() - click_started) * 1000, 3) if click_started else None
            return None

    while time.monotonic() < deadline:
        try:
            for index in range(min(await controls.count(), 300)):
                if time.monotonic() >= deadline:
                    break
                result = await click_candidate(controls.nth(index))
                if result:
                    return result
        except Exception:
            pass
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            break
        await asyncio.sleep(min(0.5, remaining))
    diagnostics = await control_diagnostics(page, label, password)
    exact = next((item for item in diagnostics if item['normalized'] == expected), None)
    if exact:
        matched_seen = matched_seen or exact['text']
        if exact['active'] and exact['visible']:
            return {'status': 'already_active', 'matched': matched_seen, 'diagnostics': diagnostics}
    return {'status': 'click_failed' if click_attempted else 'not_found', 'matched': matched_seen,
            'clickError': click_error, 'clickAttempted': click_attempted,
            'openSampleMs': click_elapsed, 'diagnostics': diagnostics}


def scene_ready(metrics):
    return metrics.get('canvasCount', 0) > 0 and metrics.get('noLoadingStuck', False)


def reconcile_micro(micro, metrics):
    if micro.get('status') in ('clicked', 'not_ready', 'no_visible_canvas'):
        ready = scene_ready(metrics)
        if micro['status'] == 'clicked' or ready:
            micro['status'] = 'clicked' if metrics.get('canvasCount', 0) else 'no_visible_canvas'
        micro['noLoadingStuck'] = metrics.get('noLoadingStuck', False)
        micro['readyAtScreenshot'] = ready
    return micro


async def wait_for_3d_ready(page, timeout, open_samples=None):
    deadline = time.monotonic() + max(0, timeout) / 1000
    metrics = {}
    while time.monotonic() < deadline:
        remaining = deadline - time.monotonic()
        if remaining < 0.05:
            break
        try:
            before = time.monotonic()
            metrics = await asyncio.wait_for(
                evaluate_with_timeout(page, READY_FOR_3D_JS, min(EVALUATE_TIMEOUT_MS, int(remaining * 1000))),
                timeout=remaining)
        except asyncio.TimeoutError as error:
            if isinstance(error, MainThreadUnresponsive):
                error.samples = list(open_samples or [])
                error.samples.append(round((time.monotonic() - before) * 1000, 3))
                error.phase = 'openStall'
                raise
            break
        if open_samples is not None:
            open_samples.append(round((time.monotonic() - before) * 1000, 3))
        if metrics.get('canvas') and not metrics.get('loading'):
            return True
        await asyncio.sleep(min(0.25, max(0, deadline - time.monotonic())))
    return False


async def micro_switch(page, route, patterns, timeout, password=''):
    if not patterns:
        return {'status': 'not_applicable', 'openSamplesMs': []}
    matched, already_active, click_recovered, open_samples = [], [], [], []
    for label in patterns:
        try:
            result = await click_matching_control(page, label, timeout, password)
        except MainThreadUnresponsive as error:
            error.samples = list(open_samples)
            error.phase = 'openStall'
            raise
        if result.get('openSampleMs') is not None:
            open_samples.append(result['openSampleMs'])
        if result['status'] not in ('clicked', 'already_active'):
            try:
                metrics = await evaluate_with_timeout(page, METRICS_JS)
            except Exception:
                metrics = {}
            ready = scene_ready(metrics)
            diagnostics = result.get('diagnostics') or await control_diagnostics(page, label, password)
            exact_still_present = any(x['normalized'] == normalized_control_text(label) for x in diagnostics)
            if (result['status'] == 'click_failed' and result.get('clickAttempted')
                    and ready and not exact_still_present):
                # The exact control existed and its click changed the route's conditional UI to the ready 3D stage.
                matched.append(result['matched'])
                click_recovered.append({'control': result['matched'], 'clickError': result.get('clickError')})
                continue
            reason = ('控件未找到，但 3D 已显示' if ready else '未找到精确匹配的控件')
            if result['status'] == 'click_failed':
                obstruction = next((x.get('blockedBy') for x in diagnostics
                                    if x['normalized'] == normalized_control_text(label) and x.get('blockedBy')), None)
                reason = '匹配控件点击失败' + (f'，被「{obstruction}」遮挡' if obstruction else '')
                if result.get('clickError'):
                    reason += f'：{result["clickError"]}'
            status = 'no_matching_control' if result['status'] == 'not_found' else result['status']
            return {'status': status, 'reason': reason, 'matched': matched,
                    'alreadyActive': already_active, 'clickRecovered': click_recovered,
                    'sceneReadyOnFailure': ready,
                    'candidates': diagnostics[:10], 'openSamplesMs': open_samples}
        matched.append(result['matched'])
        if result['status'] == 'already_active':
            already_active.append(result['matched'])
    ready = await wait_for_3d_ready(page, timeout, open_samples)
    return {'status': 'clicked' if ready else 'not_ready',
            'reason': '' if ready else '匹配控件后，3D 场景未在等待时限内就绪',
            'matched': matched, 'alreadyActive': already_active, 'clickRecovered': click_recovered,
            'readyBeforeScreenshot': ready, 'openSamplesMs': open_samples}


def long_task_after_open_check(observation):
    if not observation.get('supported'):
        return {'status': 'not_applicable', 'reason': '浏览器不支持 longtask PerformanceObserver',
                'longTasks': observation.get('tasks', []), 'observationMs': observation.get('observationMs', 0)}
    tasks = observation.get('tasks', [])
    maximum = max((float(task.get('durationMs', 0)) for task in tasks), default=0)
    if maximum > 1000:
        status = 'fail'
    elif maximum > 600:
        status = 'warn'
    else:
        status = 'pass'
    reason = (f"3D 按钮点击后观察 {observation.get('observationMs', 0):.0f}ms，"
              f'longtask 最大 {maximum:.1f}ms；warn > 600ms，fail > 1000ms（{len(tasks)} 项）')
    return {'status': status, 'reason': safe_text(reason), 'maxDurationMs': maximum,
            'longTasks': tasks, 'observationMs': observation.get('observationMs', 0)}


async def observe_long_tasks_after_open(page, timeout, password=''):
    try:
        observation = await asyncio.wait_for(page.evaluate(FINISH_LONG_TASK_OBSERVATION_JS),
                                             timeout=max(20, timeout / 1000 + 15))
        return long_task_after_open_check(observation or {})
    except Exception as error:
        return {'status': 'not_applicable', 'reason': safe_text(f'longtask 观察失败：{error}', password),
                'longTasks': [], 'observationMs': 0}


def open_stall_check(samples):
    maximum = max(samples, default=0)
    if not samples:
        return 'not_applicable', '未切入 3D，未测量首开卡顿'
    if maximum >= OPEN_STALL_FAIL_MS:
        status = 'fail'
    elif maximum > OPEN_STALL_WARN_MS:
        status = 'warn'
    else:
        status = 'pass'
    return status, (f'3D 首开往返延迟最大 {maximum:.1f}ms；warn > {OPEN_STALL_WARN_MS}ms，'
                    f'fail > {OPEN_STALL_FAIL_MS}ms（{len(samples)} 次采样）')


def responsiveness_check(samples):
    maximum = max(samples, default=0)
    return len(samples) >= STEADY_SAMPLE_COUNT and maximum <= STEADY_RESPONSIVE_THRESHOLD_MS, (
        f'主线程稳态往返延迟最大 {maximum:.1f}ms，要求 ≤ {STEADY_RESPONSIVE_THRESHOLD_MS}ms，'
        f'至少 {STEADY_SAMPLE_COUNT} 次采样（当前 {len(samples)} 次）')


async def sample_main_thread(page):
    samples = []
    for tick in range(STEADY_SAMPLE_COUNT):
        if tick:
            await asyncio.sleep(STEADY_SAMPLE_INTERVAL_SECONDS)
        before = time.monotonic()
        try:
            await evaluate_with_timeout(page, '() => 1')
        except MainThreadUnresponsive as error:
            error.samples = samples
            error.samples.append(round((time.monotonic() - before) * 1000, 3))
            error.phase = 'mainThreadResponsive'
            raise
        samples.append(round((time.monotonic() - before) * 1000, 3))
    return samples


def canvas_coverage_metrics(coverage):
    """Use CSS rectangle dimensions, not WebGL drawing-buffer resolution."""
    canvas, container = coverage.get('canvas', {}), coverage.get('container', {})
    canvas_area = max(0, canvas.get('width', 0)) * max(0, canvas.get('height', 0))
    container_area = max(0, container.get('width', 0)) * max(0, container.get('height', 0))
    fixed = coverage.get('fixedAncestorExists', coverage.get('containerType') == 'fixed')
    return {**coverage, 'ratio': canvas_area / container_area if container_area else 0,
            'threshold': 0.85 if fixed else 0.6}


def canvas_coverage_check(coverage):
    coverage = canvas_coverage_metrics(coverage)
    if not coverage.get('available'):
        return False, '未找到可见 canvas，覆盖率为 0'
    threshold = coverage['threshold']
    ratio = coverage.get('ratio', 0)
    canvas = coverage.get('canvas', {})
    container = coverage.get('container', {})
    reason = (f"canvas {canvas.get('width', 0):.0f}x{canvas.get('height', 0):.0f} / "
              f"{coverage.get('containerType', 'none')} 容器 "
              f"{container.get('width', 0):.0f}x{container.get('height', 0):.0f} = {ratio:.3f}，"
              f'要求 ≥ {threshold:.2f}')
    return ratio >= threshold, reason


def add_check(checks, name, passed, reason):
    checks[name] = {'status': 'pass' if passed else 'fail', 'reason': safe_text(reason)}


def add_status_check(checks, name, status, reason):
    checks[name] = {'status': status, 'reason': safe_text(reason)}


def failed_check_reasons(checks):
    return [f'{name}: {check["reason"]}' for name, check in checks.items() if check['status'] == 'fail']


def visible_check_reasons(checks):
    return [f'{name}: {check["reason"]}' + (' [warn]' if check['status'] == 'warn' else '')
            for name, check in checks.items() if check['status'] in ('fail', 'warn')]


async def canvas_screenshot_clip(coverage, page):
    rect = coverage.get('rect')
    if not rect:
        return None
    viewport = await evaluate_with_timeout(page, '() => ({width: innerWidth, height: innerHeight})')
    x1, y1 = max(0, rect['x']), max(0, rect['y'])
    x2 = min(viewport['width'], rect['x'] + rect['width'])
    y2 = min(viewport['height'], rect['y'] + rect['height'])
    if x2 <= x1 or y2 <= y1:
        return None
    return {'x': x1, 'y': y1, 'width': x2 - x1, 'height': y2 - y1}


async def no_error_text_check(page, password):
    found = []
    for text in await evaluate_with_timeout(page, ERROR_TEXT_JS, EVALUATE_TIMEOUT_MS, ERROR_TEXT_PATTERN.pattern):
        # Redact the whole message before taking a window, even when a secret crosses its edge.
        text = safe_text(text, password, limit=None)
        match = ERROR_TEXT_PATTERN.search(text)
        start = max(0, match.start() - 30) if match else 0
        snippet = text[start:start + 120]
        if snippet not in found:
            found.append(snippet)
    return found


def runtime_page_errors(errors):
    return [error for error in errors if error.startswith('pageerror:') and
            re.search(r'\b(?:ReferenceError|TypeError)\b', error, re.I)]


def update_error_checks(shot, errors):
    checks = shot['checks']
    add_check(checks, 'pageErrors', not errors,
              '；'.join(errors) if errors else '未发现非噪声 console.error / pageerror')
    checks['pageErrors']['runtimeErrors'] = [error[:120] for error in runtime_page_errors(errors)]
    shot['status'] = ('fail' if failed_check_reasons(checks) else
                      'warn' if any(check['status'] == 'warn' for check in checks.values()) else 'pass')


async def screenshot_checks(page, state, micro, metrics, png, strict, password, timeout):
    checks = {}
    add_check(checks, 'validPng', png.get('valid_png'), 'PNG 解码成功' if png.get('valid_png') else 'PNG 无效或无法解码')
    add_check(checks, 'nonuniform', png.get('nonuniform'), '截图存在颜色变化' if png.get('nonuniform') else '整页截图颜色单一')
    add_check(checks, 'nonblack', png.get('nonblack'), '截图存在非黑色像素' if png.get('nonblack') else '整页截图全黑')
    add_check(checks, 'noPageScroll', metrics['noPageScroll'],
              f"页面高度 {metrics['scrollHeight']} / 视口高度 {metrics['innerHeight']}，允许溢出 ≤ 4px")
    is_micro = state == 'micro'
    if is_micro:
        reconcile_micro(micro, metrics)
    switched = not is_micro or micro['status'] == 'clicked'
    add_check(checks, 'microSwitch', switched,
              ('宏观态，无需切换' if not is_micro else
               '控件已就绪：' + ' → '.join(micro.get('matched', [])) if switched else
               '3D 切换失败：' + (micro.get('reason') or micro['status'])))
    add_check(checks, 'visibleCanvas', not is_micro or metrics.get('canvasCount', 0) > 0,
              '宏观态，无需检查 3D canvas' if not is_micro else
              '截图时存在可见 canvas' if metrics.get('canvasCount', 0) else '截图时未找到可见 canvas')
    no_loading_stuck = not is_micro or metrics['noLoadingStuck']
    add_check(checks, 'noLoadingStuck', no_loading_stuck,
              '宏观态，无需检查 3D 加载' if not is_micro else
              '3D 加载完成' if no_loading_stuck else '截图时仍存在可见 3D 加载提示')
    if not strict:
        for name in ('noErrorText', 'canvasCoverage', 'stageCanvasDark'):
            add_check(checks, name, True, '--no-strict，未执行此检查')
        return checks
    try:
        found = await no_error_text_check(page, password)
        add_check(checks, 'noErrorText', not found,
                  '可见错误文字：' + '；'.join(found) if found else '未发现匹配的可见错误文字')
        checks['noErrorText']['matches'] = found
    except MainThreadUnresponsive as error:
        error.partial_checks = checks
        raise
    except Exception as error:
        add_check(checks, 'noErrorText', False, safe_text(f'可见错误文字扫描失败：{error}', password))
    if not is_micro:
        for name in ('canvasCoverage', 'stageCanvasDark'):
            add_check(checks, name, True, '宏观态，无需检查 3D canvas')
        return checks
    try:
        coverage = canvas_coverage_metrics(await evaluate_with_timeout(page, CANVAS_COVERAGE_JS))
        metrics['canvasCoverage'] = coverage
        add_check(checks, 'canvasCoverage', *canvas_coverage_check(coverage))
        clip = await canvas_screenshot_clip(coverage, page)
    except MainThreadUnresponsive as error:
        error.partial_checks = checks
        raise
    except Exception as error:
        reason = safe_text(f'canvas 几何信息获取失败：{error}', password)
        add_check(checks, 'canvasCoverage', False, reason)
        add_check(checks, 'stageCanvasDark', False, reason)
        return checks
    if clip is None:
        add_check(checks, 'stageCanvasDark', False, '未找到可截图的 canvas 可见区域')
        return checks
    try:
        # Capture the composited pixels; WebGL readback can be empty without preserveDrawingBuffer.
        raw = await screenshot_with_timeout(page, timeout, clip=clip)
        stats = await asyncio.to_thread(stage_canvas_dark_stats, raw)
        metrics['stageCanvasDark'] = stats
        passed = stats['available'] and not stats['dark']
        reason = (f"canvas 近黑像素 {stats['black_ratio']:.1%}，近纯底色 {stats['flat_ratio']:.1%}，要求均 < 95%"
                  if stats['available'] else 'canvas 截图采样失败')
        add_check(checks, 'stageCanvasDark', passed, reason)
    except MainThreadUnresponsive as error:
        error.partial_checks = checks
        raise
    except Exception as error:
        add_check(checks, 'stageCanvasDark', False, safe_text(f'canvas 截图采样失败：{error}', password))
    return checks


def record_route_failure(item, error, password):
    item['status'] = 'fail'
    item['error'] = safe_text(f'{type(error).__name__}: {error}', password)
    if isinstance(error, MainThreadUnresponsive):
        if item['screenshots'] and getattr(error, 'partial_checks', None):
            item['screenshots'][-1]['checks'].update(error.partial_checks)
        if error.phase == 'openStall':
            status, reason = open_stall_check(error.samples)
            add_status_check(item['checks'], 'openStall', 'fail', f'{reason}；{error}')
            item['checks']['openStall']['openSamplesMs'] = error.samples
            add_check(item['checks'], 'mainThreadResponsive', False, str(error))
            if item['screenshots']:
                add_status_check(item['screenshots'][-1]['checks'], 'openStall', 'fail', f'{reason}；{error}')
                item['screenshots'][-1]['checks']['openStall']['openSamplesMs'] = error.samples
                item['screenshots'][-1].get('micro', {})['openSamplesMs'] = error.samples
                add_check(item['screenshots'][-1]['checks'], 'mainThreadResponsive', False, str(error))
        else:
            add_check(item['checks'], 'mainThreadResponsive', False, str(error))
            item['checks']['mainThreadResponsive']['steadySamplesMs'] = error.samples
            if item['screenshots']:
                add_check(item['screenshots'][-1]['checks'], 'mainThreadResponsive', False, str(error))
                item['screenshots'][-1]['checks']['mainThreadResponsive']['steadySamplesMs'] = error.samples
                item['screenshots'][-1].get('micro', {})['steadySamplesMs'] = error.samples
    add_check(item['checks'], 'routeCompleted', False, item['error'])


async def verify_route(context, args, item, patterns, password):
    """Every user/viewport/route gets its own page in the authenticated context."""
    page, closed = None, True
    try:
        page = await context.new_page()
        await page.set_viewport_size(item['viewport'])
        attach_listeners(page, item['errors'], password)
        await page.goto(args.base.rstrip('/') + item['route'], wait_until='domcontentloaded', timeout=args.timeout)
        await asyncio.sleep(min(0.7, args.timeout / 1000))
        if '/login' in page.url:
            raise RuntimeError('route redirected to login')
        states = ('macro',) if args.skip_micro or not patterns else ('macro', 'micro')
        for state in states:
            micro = {'status': 'not_requested'}
            shot = {'state': state, 'metrics': {}, 'png': {}, 'micro': micro, 'checks': {}, 'status': 'fail'}
            item['screenshots'].append(shot)
            samples = []
            if state == 'micro':
                try:
                    await evaluate_with_timeout(page, ARM_LONG_TASK_OBSERVER_JS)
                except Exception:
                    pass
                micro = await micro_switch(page, item['route'], patterns, args.timeout, password)
                micro.setdefault('steadySamplesMs', [])
                long_task_check = await observe_long_tasks_after_open(page, args.timeout, password)
                micro['longTaskAfterOpen'] = long_task_check
                shot['checks']['longTaskAfterOpen'] = {**long_task_check}
                item['checks']['longTaskAfterOpen'] = {**long_task_check}
                shot['micro'] = micro
                open_status, open_reason = open_stall_check(micro.get('openSamplesMs', []))
                add_status_check(shot['checks'], 'openStall', open_status, open_reason)
                shot['checks']['openStall']['openSamplesMs'] = micro.get('openSamplesMs', [])
                if micro['status'] == 'clicked' and micro.get('readyBeforeScreenshot'):
                    samples = await sample_main_thread(page)
                    micro['steadySamplesMs'] = samples
            if state == 'micro' and samples:
                add_check(shot['checks'], 'mainThreadResponsive', *responsiveness_check(samples))
                shot['checks']['mainThreadResponsive']['steadySamplesMs'] = samples
            else:
                add_status_check(shot['checks'], 'mainThreadResponsive', 'not_applicable',
                                 '宏观态，无需稳态采样' if state == 'macro' else '未就绪的 3D 场景不执行稳态采样')
            if max(micro.get('openSamplesMs', []), default=0) > EVALUATE_TIMEOUT_MS:
                add_check(shot['checks'], 'mainThreadResponsive', False,
                          f'主线程无响应 >{EVALUATE_TIMEOUT_MS / 1000:g}s，首开往返延迟超时')
                shot['checks']['mainThreadResponsive']['steadySamplesMs'] = samples
            viewport = item['viewport']
            safe_route = item['route'].strip('/').replace('/', '_')
            shot_path = os.path.join(args.out, f'{item["user"]}_{viewport["width"]}x{viewport["height"]}_{safe_route}_{state}.png')
            await screenshot_with_timeout(page, args.timeout, path=shot_path, full_page=False)
            shot['path'] = shot_path
            # Re-read after capture: an early readiness result must not override the captured state.
            metrics = await evaluate_with_timeout(page, METRICS_JS)
            png = await asyncio.to_thread(png_content_stats, shot_path)
            shot.update(metrics=metrics, png=png)
            shot['checks'].update(await screenshot_checks(page, state, micro, metrics, png, args.strict, password, args.timeout))
            update_error_checks(shot, item['errors'])
            if shot['status'] == 'fail':
                item['status'] = 'fail'
    except asyncio.CancelledError:
        record_route_failure(item, TimeoutError('运行或路由总时长超过限制'), password)
        if item['screenshots']:
            item['screenshots'][-1]['checks'].update(item['checks'])
        raise
    except Exception as error:
        record_route_failure(item, error, password)
    finally:
        closed = await close_resource(page, run_before_unload=False)
        if not closed:
            item['status'] = 'fail'
            add_check(item['checks'], 'pageClosed', False, '页面关闭超时或失败，重建 context 并重新登录')
        if item['screenshots']:
            last_shot = item['screenshots'][-1]
            last_shot['checks'].update(item['checks'])
            update_error_checks(last_shot, item['errors'])
        if item['errors']:
            item['status'] = 'fail'
    return closed


async def authenticated_context(browser, args, user, password):
    context, page = await browser.new_context(), None
    context.set_default_timeout(args.timeout)
    try:
        page = await context.new_page()
        await ui_login(page, args.base, user, password)
        nav_routes = set(await evaluate_with_timeout(page,
            "() => [...document.querySelectorAll('a[href]')].map(e => new URL(e.href, location.href).pathname)"))
        if not await close_resource(page, run_before_unload=False):
            raise RuntimeError('登录页面关闭失败')
        return context, nav_routes
    except BaseException:
        await close_resource(context)
        raise


async def verify_user(browser, args, report, selected, password, user):
    context = None
    try:
        for viewport in report['viewports']:
            for route, patterns in selected:
                item = {'user': user, 'route': route, 'viewport': viewport, 'status': 'pass',
                        'screenshots': [], 'errors': [], 'checks': {}}
                report['results'].append(item)
                if context is None:
                    try:
                        context, nav_routes = await asyncio.wait_for(
                            authenticated_context(browser, args, user, password), timeout=60)
                    except asyncio.CancelledError:
                        record_route_failure(item, TimeoutError('运行总时长超过限制，登录被取消'), password)
                        raise
                    except Exception as error:
                        record_route_failure(item, error, password)
                        continue
                if user in ('jinhu', 'banzu') and route not in nav_routes:
                    item.update(status='skipped_role', reason='导航未开放此路由')
                    continue
                route_seconds = (8 + len(patterns or [])) * args.timeout / 1000 + RESPONSIVE_SAMPLE_SECONDS + 10
                try:
                    closed = await asyncio.wait_for(
                        verify_route(context, args, item, patterns, password), timeout=route_seconds)
                except asyncio.TimeoutError:
                    closed = False
                    record_route_failure(item, TimeoutError(f'单路由总时长超过 {route_seconds:g}s'), password)
                    if item['screenshots']:
                        item['screenshots'][-1]['checks'].update(item['checks'])
                if not closed:
                    await close_resource(context)
                    context = None
    finally:
        await close_resource(context)


async def run_browser(args, report, selected, password):
    from playwright.async_api import async_playwright

    playwright, browser = None, None
    try:
        playwright = await async_playwright().start()
        browser = await playwright.chromium.launch(args=CHROMIUM_ARGS)
        for user in report['users']:
            await verify_user(browser, args, report, selected, password, user)
    finally:
        await close_resource(browser)
        if playwright is not None:
            try:
                await asyncio.wait_for(playwright.stop(), timeout=CLOSE_TIMEOUT_SECONDS)
            except Exception:
                pass


async def run_with_deadline(args, report, selected, password):
    try:
        await asyncio.wait_for(run_browser(args, report, selected, password), timeout=args.total_timeout)
    except Exception as error:
        if isinstance(error, asyncio.TimeoutError):
            error = TimeoutError(f'整次运行总时长超过 {args.total_timeout:g}s')
        report['error'] = safe_text(f'{type(error).__name__}: {error}', password)
        report['results'].append({'user': 'run', 'route': 'run', 'status': 'fail',
                                  'error': report['error'], 'screenshots': [], 'checks': {}})


def make_gallery(report, out_dir):
    cards = []
    for result in report['results']:
        for shot in result.get('screenshots', []):
            rel = os.path.relpath(shot['path'], out_dir) if shot.get('path') else None
            image = f'<img src="{html.escape(rel)}">' if rel else ''
            reasons = ''.join(f'<li>{html.escape(reason)}</li>'
                              for reason in visible_check_reasons(shot.get('checks', {})))
            cards.append(
                f'<article class="{html.escape(shot["status"])}">{image}'
                f'<h3>{html.escape(result["user"])} · {html.escape(result["route"])} · {html.escape(shot["state"])}</h3>'
                f'<p>{html.escape(shot["status"])} · canvas {shot.get("metrics", {}).get("canvasCount", 0)} · '
                f'PNG varied={shot.get("png", {}).get("nonuniform", False)}</p>'
                f'<ul class="reasons">{reasons}</ul></article>'
            )
        if result['status'] == 'fail' and not result.get('screenshots'):
            reason = result.get('error') or '；'.join(result.get('errors', [])) or '验收失败'
            cards.append(f'<article class="fail"><h3>{html.escape(result["user"])} · '
                         f'{html.escape(result["route"])}</h3><p class="reasons">{html.escape(reason)}</p></article>')
    doc = ('<!doctype html><meta charset="utf-8"><title>T26 3D Verify Gallery</title>'
           '<style>body{font:14px sans-serif;background:#10151e;color:#e5edf8;margin:24px}'
           'main{display:grid;grid-template-columns:repeat(auto-fit,minmax(320px,1fr));gap:16px}'
           'article{background:#1b2431;padding:12px;border:2px solid #64748b}article.fail{border-color:#ef4444}'
           'article.warn{border-color:#eab308}'
           '.reasons{color:#fca5a5;overflow-wrap:anywhere}ul.reasons{padding-left:20px}ul.reasons:empty{display:none}'
           'article.skipped_role{border-color:#eab308}img{width:100%;aspect-ratio:16/9;object-fit:contain;background:#000}'
           'h3{margin:8px 0}p{color:#b7c4d5}</style><h1>T26 全板块 3D 验收</h1><main>' + ''.join(cards) + '</main>')
    Path(out_dir, 'gallery.html').write_text(doc, encoding='utf-8')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--base', default='http://localhost:8088')
    parser.add_argument('--users', default='jituan,quyu,jinhu,banzu')
    parser.add_argument('--vps', default='1920x1080,1440x900')
    parser.add_argument('--out', default='/tmp/swd/t26_shots')
    parser.add_argument('--routes', help='逗号分隔的路由子集')
    parser.add_argument('--skip-micro', action='store_true', help='只验收宏观页面')
    parser.add_argument('--timeout', type=int, default=15000, help='页面等待毫秒')
    parser.add_argument('--total-timeout', type=int, default=3600, help='整次运行最长秒数（默认 3600）')
    strict = parser.add_mutually_exclusive_group()
    strict.add_argument('--strict', dest='strict', action='store_true', help='启用三项严格检查（默认）')
    strict.add_argument('--no-strict', dest='strict', action='store_false', help='只执行既有检查')
    parser.set_defaults(strict=True)
    args = parser.parse_args()
    if args.timeout <= 0 or args.total_timeout <= 0:
        print('--timeout 和 --total-timeout 必须大于 0')
        return 2
    password = os.environ.get('SW_SMOKE_PASSWORD')
    if not password:
        print('请先设置环境变量 SW_SMOKE_PASSWORD')
        return 2
    try:
        viewports = []
        for item in args.vps.split(','):
            width, height = (int(v) for v in item.lower().split('x', 1))
            if width <= 0 or height <= 0:
                raise ValueError
            viewports.append({'width': width, 'height': height})
    except ValueError:
        print('--vps 格式应为宽x高,宽x高')
        return 2
    route_filter = {x.strip() for x in args.routes.split(',')} if args.routes else None
    selected = [route for route in ROUTES if route_filter is None or route[0] in route_filter]
    if args.routes and not selected:
        print('--routes 未匹配内置路由')
        return 2
    os.makedirs(args.out, exist_ok=True)
    report = {'base': safe_text(args.base, password), 'users': [x.strip() for x in args.users.split(',') if x.strip()],
              'viewports': viewports, 'routes_total': len(selected), 'strict': args.strict,
              'total_timeout_seconds': args.total_timeout, 'results': []}
    asyncio.run(run_with_deadline(args, report, selected, password))
    failures = sum(1 for item in report['results'] if item['status'] == 'fail')
    Path(args.out, 'report.json').write_text(json.dumps(report, ensure_ascii=False, indent=2), encoding='utf-8')
    make_gallery(report, args.out)
    for item in report['results']:
        viewport = item.get('viewport', {})
        dimensions = f" {viewport['width']}x{viewport['height']}" if viewport else ''
        if item['status'] == 'fail':
            failed_shots = [shot for shot in item['screenshots'] if shot['status'] == 'fail']
            reason = '；'.join(f"{shot['state']}: " + '；'.join(failed_check_reasons(shot['checks']))
                              for shot in failed_shots)
            reason = reason or item.get('error') or '；'.join(item.get('errors', []))
            line = safe_text(f"失败 {item['route']} [{item['user']}{dimensions}]: {reason}", password, limit=None)
            print(' '.join(line.split()))
        for shot in item.get('screenshots', []):
            warnings = [reason for reason in visible_check_reasons(shot.get('checks', {}))
                        if '[warn]' in reason]
            if warnings:
                line = safe_text(f"警告 {item['route']} {shot['state']} [{item['user']}{dimensions}]: " + '；'.join(warnings),
                                 password, limit=None)
                print(' '.join(line.split()))
    print(f"验收完成：{len(report['results'])} 项，失败 {failures}；报告 {os.path.join(args.out, 'report.json')}")
    return 1 if failures else 0


async def self_test_cases():
    """Offline regression checks; never import Playwright or read service credentials."""
    from tempfile import TemporaryDirectory
    from types import SimpleNamespace
    from unittest.mock import patch

    for text in ('engine is not defined', 'x IS NOT A FUNCTION', 'Cannot read properties of null',
                 'undefined is not an object', 'TypeError', 'ReferenceError', '渲染失败', '加载失败',
                 '场景异常', 'WebGL 初始化失败', 'WebGL 不支持'):
        assert ERROR_TEXT_PATTERN.search(text), text
    for text in ('场景加载完成', 'WebGL 初始化成功', 'canvas 已就绪'):
        assert not ERROR_TEXT_PATTERN.search(text), text
    assert 'fake-bearer' not in safe_text('Authorization: Bearer fake-bearer')
    assert '[credential redacted]' in safe_text('password=hunter2 passwd=word dsn=db token=abc secret=xyz')
    for prefix in ('3.', '3、', '3．', '(3)', '（3）', '①'):
        assert normalized_control_text(prefix + ' 制水生产') == normalized_control_text('制水生产')
    assert normalized_control_text('3D') == '3d'
    assert normalized_control_text('3D 孪生') == '3d孪生'
    assert control_is_active('sup-8pill on')
    assert control_is_active('', 'true', None) and control_is_active('', None, 'true')
    assert not control_is_active('sup-8pill', 'false', 'false')

    def coverage(width, height, fixed=True, container_width=1000, container_height=1000):
        return {'available': True, 'fixedAncestorExists': fixed, 'containerType': 'fixed' if fixed else 'panel',
                'canvas': {'width': width, 'height': height},
                'container': {'width': container_width, 'height': container_height},
                'rect': {'x': 0, 'y': 0, 'width': width, 'height': height}}

    assert canvas_coverage_check(coverage(1000, 850))[0]
    assert not canvas_coverage_check(coverage(1000, 849))[0]
    assert canvas_coverage_check(coverage(1000, 600, fixed=False))[0]
    assert not canvas_coverage_check(coverage(1000, 599, fixed=False))[0]
    broken_stage = coverage(1884, 520, container_width=1888, container_height=890)
    passed, reason = canvas_coverage_check(broken_stage)
    assert not passed and '1884x520' in reason and '1888x890' in reason
    assert abs(canvas_coverage_metrics(broken_stage)['ratio'] - 0.5830325652) < 0.000001
    assert not canvas_coverage_check({'available': False})[0]
    assert not canvas_coverage_check(coverage(100, 100, container_width=0))[0]

    def png_bytes(pixels, width=100):
        def chunk(kind, data):
            return struct.pack('>I', len(data)) + kind + data + struct.pack('>I', zlib.crc32(kind + data))
        height = len(pixels) // width
        rows = b''.join(b'\0' + bytes(channel for pixel in pixels[y * width:(y + 1) * width] for channel in pixel)
                        for y in range(height))
        return (PNG_SIGNATURE + chunk(b'IHDR', struct.pack('>IIBBBBB', width, height, 8, 2, 0, 0, 0)) +
                chunk(b'IDAT', zlib.compress(rows)) + chunk(b'IEND', b''))

    assert stage_canvas_dark_stats(png_bytes([(0, 0, 0)] * 9500 + [(220, 100, 50)] * 500))['dark']
    assert not stage_canvas_dark_stats(png_bytes([(0, 0, 0)] * 9499 + [(220, 100, 50)] * 501))['dark']
    flat = png_bytes([(22, 38, 58)] * 9500 + [(220, 100, 50)] * 500)
    assert stage_canvas_dark_stats(flat)['dark']
    assert not stage_canvas_dark_stats(b'not a png')['available']

    class ProbePage:
        def __init__(self):
            self.calls = []
            self.events = {}

        def on(self, event, callback):
            self.events[event] = callback

        async def evaluate(self, script, *args):
            self.calls.append(script)
            if script == ERROR_TEXT_JS:
                return ['prefix ' * 100 + 'fake-secret engine is not defined ' + 'x' * 200]
            if script == CANVAS_COVERAGE_JS:
                return broken_stage
            return {'width': 1920, 'height': 1080}

        async def screenshot(self, **kwargs):
            self.calls.append(kwargs)
            return flat

    page = ProbePage()
    found = await no_error_text_check(page, 'fake-secret')
    assert len(found[0]) <= 120 and 'engine is not defined' in found[0] and 'fake-secret' not in found[0]
    errors = []
    attach_listeners(page, errors, 'fake-secret')
    page.events['console'](SimpleNamespace(type='error', text='ReadPixels GPU stall'))
    page.events['pageerror'](RuntimeError('WebGL: too many errors'))
    assert not errors
    page.events['pageerror'](SimpleNamespace(name='ReferenceError'))
    page.events['pageerror'](TypeError('fake-secret TypeError token=dummy'))
    assert len(runtime_page_errors(errors)) == 2
    assert 'fake-secret' not in ' '.join(errors) and 'dummy' not in ' '.join(errors)

    metrics = {'noPageScroll': True, 'scrollHeight': 1080, 'innerHeight': 1080,
               'noLoadingStuck': True, 'canvasCount': 1}
    png = {'valid_png': True, 'nonuniform': True, 'nonblack': True}
    micro = {'status': 'clicked', 'matched': ['🕳️ 地下管网 3D 透视'], 'noLoadingStuck': True}
    checks = await screenshot_checks(page, 'micro', micro, metrics, png, True, 'fake-secret', 15000)
    assert all(checks[name]['status'] == 'fail' for name in ('noErrorText', 'canvasCoverage', 'stageCanvasDark'))
    calls = len(page.calls)
    legacy = await screenshot_checks(page, 'micro', micro, metrics, png, False, '', 15000)
    assert len(page.calls) == calls and not failed_check_reasons(legacy)
    shot = {'checks': legacy}
    update_error_checks(shot, errors)
    assert shot['status'] == 'fail' and shot['checks']['pageErrors']['runtimeErrors']

    class DelayedControls:
        def __init__(self, page, enabled):
            self.page, self.enabled = page, enabled

        async def count(self):
            return int(self.enabled and self.page.elapsed >= self.page.ready_at)

        def nth(self, index):
            return self.page

    class DelayedPage:
        def __init__(self, legacy=False, ready_at=6, text='🕳️ 地下管网 3D 透视', active=False):
            self.elapsed, self.ready_at, self.legacy = 0, ready_at, legacy
            self.scrolled, self.clicked = False, False
            self.text = text
            self.active = active

        def locator(self, selector):
            return DelayedControls(self, True)

        async def sleep(self, seconds):
            self.elapsed += seconds

        async def evaluate(self, script, *args):
            if script == READY_FOR_3D_JS:
                return {'canvas': self.elapsed >= self.ready_at, 'loading': self.elapsed < self.ready_at}
            if script == METRICS_JS:
                return {'canvasCount': 1, 'noLoadingStuck': True}
            if script == CONTROL_DIAGNOSTICS_JS:
                return ([{'text': self.text, 'className': 'on' if self.active else '',
                          'ariaPressed': 'true' if self.active else 'false', 'visible': True}]
                        if self.elapsed >= self.ready_at else [])
            raise AssertionError(script)

        async def is_visible(self):
            return True

        async def inner_text(self, timeout):
            return self.text

        async def get_attribute(self, name, timeout):
            return {'class': 'on' if self.active else '',
                    'aria-pressed': 'true' if self.active else 'false',
                    'aria-selected': 'false'}.get(name)

        async def scroll_into_view_if_needed(self, timeout):
            self.scrolled = True

        async def click(self, timeout):
            assert self.scrolled
            self.clicked = True

    for legacy_scan in (False, True):
        delayed = DelayedPage(legacy=legacy_scan)
        with (patch.dict(globals(), time=SimpleNamespace(monotonic=lambda: delayed.elapsed)),
              patch.object(asyncio, 'sleep', delayed.sleep)):
            result = await click_matching_control(delayed, '地下管网 3D 透视', 15000)
        assert result['status'] == 'clicked' and result['matched'] == '🕳️ 地下管网 3D 透视'
        assert delayed.clicked and delayed.elapsed == 6
    delayed = DelayedPage(ready_at=20)
    with (patch.dict(globals(), time=SimpleNamespace(monotonic=lambda: delayed.elapsed)),
          patch.object(asyncio, 'sleep', delayed.sleep)):
        assert (await click_matching_control(delayed, '地下管网 3D 透视', 1000))['status'] == 'not_found'
    assert delayed.elapsed == 1

    for label, actual in (('泵房室内 3D 孪生', '  🏗️  泵房室内 3D 孪生  '),
                          ('地下管网 3D 透视', '🕳️ 地下管网 3D 透视')):
        assert normalized_control_text(actual) == normalized_control_text(label)
        assert normalized_control_text(actual + '帮助') != normalized_control_text(label)
        candidate = DelayedPage(ready_at=0, text=actual)
        result = await click_matching_control(candidate, label, 1000)
        assert result['status'] == 'clicked' and result['matched'] == actual.strip()
        assert candidate.scrolled and candidate.clicked
    active = DelayedPage(ready_at=0, text='3.制水生产', active=True)
    with (patch.dict(globals(), time=SimpleNamespace(monotonic=lambda: active.elapsed)),
          patch.object(asyncio, 'sleep', active.sleep)):
        result = await click_matching_control(active, '制水生产', 1000)
    assert result['status'] == 'already_active' and not active.clicked
    with (patch.dict(globals(), time=SimpleNamespace(monotonic=lambda: active.elapsed)),
          patch.object(asyncio, 'sleep', active.sleep)):
        already = await micro_switch(active, '/supply/source', ['制水生产'], 1000)
    assert already['status'] == 'clicked' and already['alreadyActive'] == ['3.制水生产']
    assert not active.clicked and already['readyBeforeScreenshot']

    class TransitioningPage(DelayedPage):
        async def click(self, timeout):
            self.clicked = True
            self.text = '返回城市地图'
            raise TimeoutError('click wait expired after state transition')

    transitioning = TransitioningPage(ready_at=0)
    with (patch.dict(globals(), time=SimpleNamespace(monotonic=lambda: transitioning.elapsed)),
          patch.object(asyncio, 'sleep', transitioning.sleep)):
        recovered = await micro_switch(transitioning, '/supply/secondary', ['地下管网 3D 透视'], 1000)
    assert recovered['status'] == 'clicked' and recovered['matched']
    assert recovered['readyBeforeScreenshot'] and transitioning.clicked
    candidate = DelayedPage(ready_at=0, text='打开地下管网 3D 透视帮助')
    with (patch.dict(globals(), time=SimpleNamespace(monotonic=lambda: candidate.elapsed)),
          patch.object(asyncio, 'sleep', candidate.sleep)):
        assert (await click_matching_control(candidate, '地下管网 3D 透视', 1000))['status'] == 'not_found'
    assert not candidate.clicked

    class MissingReadyPage:
        def locator(self, selector):
            return DelayedControls(self, False)

        async def evaluate(self, script, *args):
            if script == METRICS_JS:
                return {'canvasCount': 1, 'noLoadingStuck': True}
            if script == CONTROL_DIAGNOSTICS_JS:
                return [{'text': '返回城市地图', 'className': 'on', 'visible': True,
                         'blockedBy': {'tag': 'DIV', 'text': '供水三维安全舞台'}}]
            raise AssertionError(script)

    missing = await micro_switch(MissingReadyPage(), '/supply/secondary', ['泵房室内 3D 孪生'], 1)
    assert missing['status'] == 'no_matching_control'
    assert missing['reason'] == '控件未找到，但 3D 已显示'
    assert missing['candidates'][0]['normalized'] == normalized_control_text('返回城市地图')
    assert '供水三维安全舞台' in missing['candidates'][0]['blockedBy']

    class Clock:
        def __init__(self):
            self.elapsed = 0

        def monotonic(self):
            return self.elapsed

        async def sleep(self, seconds):
            self.elapsed += max(0, seconds)

    clock = Clock()

    class DelayedScene:
        async def evaluate(self, script):
            assert script == READY_FOR_3D_JS
            ready = clock.elapsed >= 6
            return {'canvas': ready, 'loading': not ready}

    with patch.dict(globals(), time=clock), patch.object(asyncio, 'sleep', clock.sleep):
        assert await wait_for_3d_ready(DelayedScene(), 15000)
        assert clock.elapsed == 6
        clock.elapsed = 0
        assert not await wait_for_3d_ready(DelayedScene(), 1000)
        assert clock.elapsed == 1
    late_micro = {'status': 'no_visible_canvas', 'matched': ['🕳️ 地下管网 3D 透视'], 'noLoadingStuck': False}
    final_metrics = {**metrics, 'maxCanvas': {'width': 1886, 'height': 888}, 'visibleLoadingCount': 0}
    reconciled = await screenshot_checks(page, 'micro', late_micro, final_metrics, png, False, '', 1000)
    assert late_micro['status'] == 'clicked' and late_micro['noLoadingStuck']
    assert all(reconciled[name]['status'] == 'pass' for name in ('microSwitch', 'visibleCanvas', 'noLoadingStuck'))
    assert not scene_ready({**final_metrics, 'canvasCount': 0})
    assert not scene_ready({**final_metrics, 'noLoadingStuck': False})

    assert open_stall_check([500])[0] == 'pass'
    assert open_stall_check([500.1])[0] == 'warn'
    assert open_stall_check([1000])[0] == 'fail'
    assert open_stall_check([1000.1])[0] == 'fail'
    assert open_stall_check([])[0] == 'not_applicable'
    assert responsiveness_check([100] * STEADY_SAMPLE_COUNT)[0]
    assert not responsiveness_check([150.1] * STEADY_SAMPLE_COUNT)[0]
    assert not responsiveness_check([100] * (STEADY_SAMPLE_COUNT - 1))[0]
    assert not responsiveness_check([])[0]
    clock.elapsed = 0

    class LatencyPage:
        def __init__(self, latency):
            self.latency, self.calls = latency, 0

        async def evaluate(self, script):
            assert script == '() => 1'
            clock.elapsed += self.latency
            self.calls += 1
            return 1

    with patch.dict(globals(), time=clock), patch.object(asyncio, 'sleep', clock.sleep):
        responsive = LatencyPage(0.01)
        samples = await sample_main_thread(responsive)
        assert len(samples) == STEADY_SAMPLE_COUNT and responsiveness_check(samples)[0]
        assert 7 <= clock.elapsed < 8
        clock.elapsed = 0
        slow = LatencyPage(0.6)
        assert not responsiveness_check(await sample_main_thread(slow))[0]

    class GrowingLatencyPage:
        def __init__(self):
            self.delays = iter((0.3, 1.2, 4.7))

        async def evaluate(self, script):
            delay = next(self.delays)
            clock.elapsed += min(delay, EVALUATE_TIMEOUT_MS / 1000)
            if delay * 1000 > EVALUATE_TIMEOUT_MS:
                raise MainThreadUnresponsive(EVALUATE_TIMEOUT_MS)
            return 1

    clock.elapsed = 0
    with patch.dict(globals(), time=clock), patch.object(asyncio, 'sleep', clock.sleep):
        try:
            await sample_main_thread(GrowingLatencyPage())
            raise AssertionError('increasing main-thread latency must fail')
        except MainThreadUnresponsive as error:
            assert error.samples == [300, 1200, 2000]
            assert error.phase == 'mainThreadResponsive' and not responsiveness_check(error.samples)[0]

    class StuckPage:
        def __init__(self):
            self.cancelled = 0

        async def hang(self):
            try:
                await asyncio.Future()
            finally:
                self.cancelled += 1

        async def evaluate(self, script):
            return await self.hang()

        async def screenshot(self, **kwargs):
            return await self.hang()

        async def close(self, **kwargs):
            return await self.hang()

    stuck = StuckPage()
    for operation in (evaluate_with_timeout(stuck, '() => 1', 5), screenshot_with_timeout(stuck, 5)):
        try:
            await operation
            raise AssertionError('hung renderer did not time out')
        except MainThreadUnresponsive as error:
            assert str(error) == '主线程无响应 >0.005s'
    with patch.dict(globals(), CLOSE_TIMEOUT_SECONDS=0.005):
        assert not await close_resource(stuck)
    assert stuck.cancelled == 3

    with TemporaryDirectory(prefix='t26_isolation_') as directory:
        class RoutePage(ProbePage):
            url = 'http://fixture/route'

            def __init__(self, hang=False, close_fail=False):
                super().__init__()
                self.hang, self.close_fail, self.closed = hang, close_fail, False

            async def set_viewport_size(self, viewport):
                self.viewport = viewport

            async def goto(self, url, **kwargs):
                self.url = url

            async def evaluate(self, script, *args):
                if self.hang:
                    raise MainThreadUnresponsive(2000)
                assert script == METRICS_JS
                return metrics

            async def screenshot(self, **kwargs):
                Path(kwargs['path']).write_bytes(flat)
                return flat

            async def close(self, **kwargs):
                if self.close_fail:
                    raise RuntimeError('fixture close failed')
                self.closed = True

        class RouteContext:
            def __init__(self, broken=False):
                self.broken, self.pages, self.closed = broken, [], False

            async def new_page(self):
                page = RoutePage(hang=self.broken, close_fail=self.broken)
                self.pages.append(page)
                return page

            async def close(self):
                self.closed = True

        contexts = []

        async def fake_login(browser, args, user, password):
            context = RouteContext(broken=not contexts)
            contexts.append(context)
            return context, set()

        async def no_sleep(seconds):
            pass

        fixture_args = SimpleNamespace(base='http://fixture', out=directory, timeout=1000,
                                       skip_micro=True, strict=False)
        isolation = {'users': ['fixture'], 'viewports': [{'width': 1920, 'height': 1080}], 'results': []}
        routes = [('/drainage/pump', None), ('/hydro/reservoir', None), ('/hydro/levee', None)]
        with patch.dict(globals(), authenticated_context=fake_login), patch.object(asyncio, 'sleep', no_sleep):
            await verify_user(None, fixture_args, isolation, routes, '', 'fixture')
        assert len(contexts) == 2 and all(context.closed for context in contexts)
        assert [len(context.pages) for context in contexts] == [1, 2]
        assert all(page.closed for page in contexts[1].pages)
        first, second, third = isolation['results']
        assert first['checks']['mainThreadResponsive']['status'] == 'fail'
        assert first['checks']['mainThreadResponsive']['reason'] == '主线程无响应 >2s'
        assert second['status'] == third['status'] == 'pass'
        assert first['screenshots'][0]['checks']['mainThreadResponsive']['status'] == 'fail'
        make_gallery(isolation, directory)
        gallery_html = Path(directory, 'gallery.html').read_text()
        assert '主线程无响应 &gt;2s' in gallery_html
        warn_report = {'results': [{'user': 'fixture', 'route': '/supply/leak', 'status': 'pass',
                                   'screenshots': [{'state': 'micro', 'path': None, 'status': 'warn',
                                                    'checks': {'openStall': {'status': 'warn',
                                                        'reason': '首开 600ms [warn]'}}}]}]}
        make_gallery(warn_report, directory)
        warning_html = Path(directory, 'gallery.html').read_text()
        assert '<article class="warn">' in warning_html and '首开 600ms [warn]' in warning_html

    deadline_cancelled = []

    async def stuck_run(*args):
        try:
            await asyncio.Future()
        finally:
            deadline_cancelled.append(True)

    limited = {'results': []}
    with patch.dict(globals(), run_browser=stuck_run):
        await run_with_deadline(SimpleNamespace(total_timeout=0.005), limited, [], '')
    assert deadline_cancelled and limited['results'][0]['status'] == 'fail'
    assert '整次运行总时长超过 0.005s' in limited['error']

    with TemporaryDirectory(prefix='t26_self_test_') as directory:
        path = Path(directory, 'fixture.png')
        path.write_bytes(flat)
        assert png_content_stats(path)['nonuniform'] and png_content_stats(path)['nonblack']
        report = {'results': [{'user': 'fixture', 'route': '/drainage/pump', 'status': 'fail',
                               'screenshots': [{'state': 'micro', 'path': str(path), 'status': 'fail', 'checks': checks}]}]}
        make_gallery(report, directory)
        gallery = Path(directory, 'gallery.html').read_text(encoding='utf-8')
        assert '<article class="fail">' in gallery and 'canvasCoverage' in gallery and 'engine is not defined' in gallery
        assert 'fake-secret' not in json.dumps(report)
    print('self-test: 严格检查、脱敏、路由隔离与恢复、首开/稳态采样、序号与激活控件、诊断信息、总时长保护及画廊通过')
    return 0


def self_test():
    from unittest.mock import patch
    import builtins

    original_import = builtins.__import__

    def offline_import(name, *args, **kwargs):
        if name == 'playwright' or name.startswith('playwright.'):
            raise AssertionError('self-test must not import Playwright')
        return original_import(name, *args, **kwargs)

    def no_environment(environ, key, default=None):
        if key == 'SW_SMOKE_PASSWORD':
            raise AssertionError('self-test must not read credentials from the environment')
        return default

    with (patch.object(builtins, '__import__', offline_import),
          patch.object(os, 'getenv', lambda key, default=None: no_environment(None, key, default)),
          patch.object(os._Environ, 'get', no_environment)):
        return asyncio.run(self_test_cases(), debug=False)


if __name__ == '__main__':
    if '--self-test' in sys.argv:
        sys.exit(self_test())
    sys.exit(main())
