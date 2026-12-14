#!/usr/bin/env python3
"""T26 全板块宏观/微观 3D 多账号双分辨率截图验收。口令只读取 SW_SMOKE_PASSWORD。"""
import argparse
import html
import json
import math
import os
import re
import struct
import sys
import time
import zlib
from pathlib import Path

CHROMIUM_ARGS = ['--use-angle=swiftshader', '--enable-unsafe-swiftshader', '--ignore-gpu-blocklist']
NOISE = ('GPU stall', 'ReadPixels', 'Automatic fallback to software WebGL', 'WebGL: too many errors')
ERROR_TEXT_PATTERN = re.compile(
    r'is not defined|is not a function|Cannot read prop|undefined is not|TypeError|ReferenceError|'
    r'渲染失败|加载失败|场景异常|WebGL.*(失败|不支持)', re.I)


def ui_login(page, base, username, password):
    """Same UI login flow as demo_record, with the supplied environment secret."""
    page.goto(f'{base}/login', wait_until='domcontentloaded')
    inputs = page.locator('.lg-ipt input')
    inputs.nth(0).wait_for(state='visible', timeout=15000)
    inputs.nth(0).fill(username)
    inputs.nth(1).fill(password)
    page.wait_for_timeout(100)
    page.locator('button.lg-submit').click()
    page.wait_for_function("() => location.pathname === '/'", timeout=20000)
    page.wait_for_timeout(1200)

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
    text = re.sub(r'(?i)(password|token|authorization)(\s*[:=]\s*|\s+bearer\s+)[^\s,;]+', '[credential redacted]', text)
    text = re.sub(r'(?i)password|token|authorization', '[credential]', text)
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

WAIT_FOR_3D_LOADING_TO_CLEAR_JS = """() => {
 const visible = e => { const r=e.getBoundingClientRect(), s=getComputedStyle(e);
  return r.width>0&&r.height>0&&s.visibility!=='hidden'&&s.display!=='none'&&s.opacity!=='0'; };
 return ![...document.querySelectorAll('.tw3-loading,.t3-loading,.m3d-loading'),
  ...document.querySelectorAll('body *')].some((e,i,a) => a.indexOf(e)===i && visible(e) &&
   (e.matches('.tw3-loading,.t3-loading,.m3d-loading') ||
    (e.textContent||'').includes('加载中')));
}"""


def click_matching_control(page, label, timeout, password=''):
    regex = re.compile(re.escape(label), re.I)
    controls = page.locator('button, [role=button], [role=tab], .sup-seg button, .sup-seg span, .hud-seg button, .hud-seg span')
    deadline = time.monotonic() + max(0, timeout) / 1000
    preferred = (page.get_by_role('button', name=label, exact=True),
                 page.get_by_text(label, exact=True),
                 page.get_by_role('button', name=regex))

    def budget(limit):
        return max(1, min(limit, int((deadline - time.monotonic()) * 1000)))

    def click_candidate(control):
        try:
            if time.monotonic() >= deadline or not control.is_visible():
                return None
            text = (control.inner_text(timeout=budget(300)) or '').strip()
            if not text:
                text = (control.get_attribute('aria-label', timeout=budget(300)) or '').strip()
            if time.monotonic() >= deadline:
                return None
            control.scroll_into_view_if_needed(timeout=budget(1000))
            if time.monotonic() >= deadline:
                return None
            control.click(timeout=budget(2000))
            return safe_text(text or label, password)
        except Exception:
            return None

    while time.monotonic() < deadline:
        for locator in preferred:
            try:
                for index in range(min(locator.count(), 50)):
                    if time.monotonic() >= deadline:
                        return None
                    actual = click_candidate(locator.nth(index))
                    if actual:
                        return actual
            except Exception:
                pass
        try:
            for index in range(min(controls.count(), 300)):
                if time.monotonic() >= deadline:
                    return None
                control = controls.nth(index)
                try:
                    if control.is_visible() and regex.search((control.inner_text(timeout=budget(300)) or '').strip()):
                        actual = click_candidate(control)
                        if actual:
                            return actual
                except Exception:
                    continue
        except Exception:
            pass
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            return None
        page.wait_for_timeout(min(500, max(1, int(remaining * 1000))))
    return None


def micro_switch(page, route, patterns, timeout, password=''):
    from playwright.sync_api import TimeoutError as PlaywrightTimeoutError

    if not patterns:
        return {'status': 'not_applicable'}
    clicked = []
    for label in patterns:
        actual = click_matching_control(page, label, timeout, password)
        if not actual:
            return {'status': 'no_matching_control', 'matched': clicked}
        clicked.append(actual)
    try:
        page.locator('canvas:visible').first.wait_for(state='visible', timeout=min(timeout, 5000))
    except PlaywrightTimeoutError:
        return {'status': 'no_visible_canvas', 'matched': clicked, 'noLoadingStuck': False}
    no_loading_stuck = True
    try:
        page.wait_for_function(WAIT_FOR_3D_LOADING_TO_CLEAR_JS, timeout=min(timeout, 12000))
    except PlaywrightTimeoutError:
        no_loading_stuck = False
    if no_loading_stuck:
        page.wait_for_timeout(1200)
    return {'status': 'clicked', 'matched': clicked, 'noLoadingStuck': no_loading_stuck}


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


def failed_check_reasons(checks):
    return [f'{name}: {check["reason"]}' for name, check in checks.items() if check['status'] == 'fail']


def canvas_screenshot_clip(coverage, page):
    rect = coverage.get('rect')
    if not rect:
        return None
    viewport = page.evaluate('() => ({width: innerWidth, height: innerHeight})')
    x1, y1 = max(0, rect['x']), max(0, rect['y'])
    x2 = min(viewport['width'], rect['x'] + rect['width'])
    y2 = min(viewport['height'], rect['y'] + rect['height'])
    if x2 <= x1 or y2 <= y1:
        return None
    return {'x': x1, 'y': y1, 'width': x2 - x1, 'height': y2 - y1}


def no_error_text_check(page, password):
    found = []
    for text in page.evaluate(ERROR_TEXT_JS, ERROR_TEXT_PATTERN.pattern):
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
    shot['status'] = 'fail' if failed_check_reasons(checks) else 'pass'


def screenshot_checks(page, state, micro, metrics, png, strict, password, timeout):
    checks = {}
    add_check(checks, 'validPng', png.get('valid_png'), 'PNG 解码成功' if png.get('valid_png') else 'PNG 无效或无法解码')
    add_check(checks, 'nonuniform', png.get('nonuniform'), '截图存在颜色变化' if png.get('nonuniform') else '整页截图颜色单一')
    add_check(checks, 'nonblack', png.get('nonblack'), '截图存在非黑色像素' if png.get('nonblack') else '整页截图全黑')
    add_check(checks, 'noPageScroll', metrics['noPageScroll'],
              f"页面高度 {metrics['scrollHeight']} / 视口高度 {metrics['innerHeight']}，允许溢出 ≤ 4px")
    is_micro = state == 'micro'
    switched = not is_micro or micro['status'] == 'clicked'
    add_check(checks, 'microSwitch', switched,
              ('宏观态，无需切换' if not is_micro else
               '已点击：' + ' → '.join(micro.get('matched', [])) if switched else
               '3D 切换失败：' + micro['status']))
    no_loading_stuck = not is_micro or (micro.get('noLoadingStuck') and metrics['noLoadingStuck'])
    add_check(checks, 'noLoadingStuck', no_loading_stuck,
              '宏观态，无需检查 3D 加载' if not is_micro else
              '3D 加载完成' if no_loading_stuck else '3D 加载未完成或可见 canvas 未出现')
    if not strict:
        for name in ('noErrorText', 'canvasCoverage', 'stageCanvasDark'):
            add_check(checks, name, True, '--no-strict，未执行此检查')
        return checks
    try:
        found = no_error_text_check(page, password)
        add_check(checks, 'noErrorText', not found,
                  '可见错误文字：' + '；'.join(found) if found else '未发现匹配的可见错误文字')
        checks['noErrorText']['matches'] = found
    except Exception as error:
        add_check(checks, 'noErrorText', False, safe_text(f'可见错误文字扫描失败：{error}', password))
    if not is_micro:
        for name in ('canvasCoverage', 'stageCanvasDark'):
            add_check(checks, name, True, '宏观态，无需检查 3D canvas')
        return checks
    try:
        coverage = canvas_coverage_metrics(page.evaluate(CANVAS_COVERAGE_JS))
        metrics['canvasCoverage'] = coverage
        add_check(checks, 'canvasCoverage', *canvas_coverage_check(coverage))
        clip = canvas_screenshot_clip(coverage, page)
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
        stats = stage_canvas_dark_stats(page.screenshot(clip=clip, timeout=timeout))
        metrics['stageCanvasDark'] = stats
        passed = stats['available'] and not stats['dark']
        reason = (f"canvas 近黑像素 {stats['black_ratio']:.1%}，近纯底色 {stats['flat_ratio']:.1%}，要求均 < 95%"
                  if stats['available'] else 'canvas 截图采样失败')
        add_check(checks, 'stageCanvasDark', passed, reason)
    except Exception as error:
        add_check(checks, 'stageCanvasDark', False, safe_text(f'canvas 截图采样失败：{error}', password))
    return checks


def make_gallery(report, out_dir):
    cards = []
    for result in report['results']:
        for shot in result.get('screenshots', []):
            rel = os.path.relpath(shot['path'], out_dir)
            reasons = ''.join(f'<li>{html.escape(reason)}</li>'
                              for reason in failed_check_reasons(shot.get('checks', {})))
            cards.append(
                f'<article class="{html.escape(shot["status"])}"><img src="{html.escape(rel)}">'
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
    strict = parser.add_mutually_exclusive_group()
    strict.add_argument('--strict', dest='strict', action='store_true', help='启用三项严格检查（默认）')
    strict.add_argument('--no-strict', dest='strict', action='store_false', help='只执行既有检查')
    parser.set_defaults(strict=True)
    args = parser.parse_args()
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
    from playwright.sync_api import sync_playwright

    os.makedirs(args.out, exist_ok=True)
    report = {'base': safe_text(args.base, password), 'users': [x.strip() for x in args.users.split(',') if x.strip()],
              'viewports': viewports, 'routes_total': len(selected), 'strict': args.strict, 'results': []}
    failures = 0
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(args=CHROMIUM_ARGS)
        for user in report['users']:
            context = browser.new_context()
            page = context.new_page()
            errors = []
            attach_listeners(page, errors, password)
            try:
                ui_login(page, args.base, user, password)
                nav_routes = set(page.locator('a[href]').evaluate_all(
                    "els => els.map(e => new URL(e.href, location.href).pathname)"))
            except Exception as error:
                report['results'].append({'user': user, 'route': 'login', 'status': 'fail',
                                          'error': safe_text(type(error).__name__, password), 'screenshots': []})
                failures += 1
                context.close()
                continue
            for viewport in viewports:
                page.set_viewport_size(viewport)
                for route, patterns in selected:
                    item = {'user': user, 'route': route, 'viewport': viewport, 'status': 'pass', 'screenshots': [], 'errors': []}
                    errors_before = len(errors)
                    if user in ('jinhu', 'banzu') and route not in nav_routes:
                        item['status'] = 'skipped_role'
                        item['reason'] = '导航未开放此路由'
                        report['results'].append(item)
                        continue
                    try:
                        page.goto(args.base.rstrip('/') + route, wait_until='domcontentloaded', timeout=args.timeout)
                        page.wait_for_timeout(min(700, args.timeout))
                        if '/login' in page.url:
                            raise RuntimeError('route redirected to login')
                        states = ('macro',) if args.skip_micro or not patterns else ('macro', 'micro')
                        for state in states:
                            micro = {'status': 'not_requested'}
                            if state == 'micro':
                                micro = micro_switch(page, route, patterns, args.timeout, password)
                            metrics = page.evaluate(METRICS_JS)
                            safe_route = route.strip('/').replace('/', '_')
                            shot_path = os.path.join(args.out, f'{user}_{viewport["width"]}x{viewport["height"]}_{safe_route}_{state}.png')
                            page.screenshot(path=shot_path, full_page=False, timeout=args.timeout)
                            png = png_content_stats(shot_path)
                            checks = screenshot_checks(page, state, micro, metrics, png, args.strict, password, args.timeout)
                            shot = {'state': state, 'path': shot_path, 'metrics': metrics, 'png': png,
                                    'micro': micro, 'checks': checks}
                            update_error_checks(shot, errors[errors_before:])
                            item['screenshots'].append(shot)
                            if shot['status'] == 'fail':
                                item['status'] = 'fail'
                        item['errors'] = errors[errors_before:]
                        if item['errors']:
                            item['status'] = 'fail'
                    except Exception as error:
                        item['status'] = 'fail'
                        item['error'] = safe_text(type(error).__name__ + ': ' + str(error), password)
                        item['errors'] = errors[errors_before:]
                    if item['screenshots']:
                        last_shot = item['screenshots'][-1]
                        update_error_checks(last_shot, item['errors'])
                        if item.get('error'):
                            add_check(last_shot['checks'], 'routeCompleted', False, item['error'])
                            last_shot['status'] = 'fail'
                    if item['status'] == 'fail':
                        failures += 1
                    report['results'].append(item)
            context.close()
        browser.close()
    Path(args.out, 'report.json').write_text(json.dumps(report, ensure_ascii=False, indent=2), encoding='utf-8')
    make_gallery(report, args.out)
    for item in report['results']:
        if item['status'] != 'fail':
            continue
        failed_shots = [shot for shot in item['screenshots'] if shot['status'] == 'fail']
        reason = '；'.join(f"{shot['state']}: " + '；'.join(failed_check_reasons(shot['checks']))
                          for shot in failed_shots)
        reason = reason or item.get('error') or '；'.join(item.get('errors', []))
        viewport = item.get('viewport', {})
        dimensions = f" {viewport['width']}x{viewport['height']}" if viewport else ''
        line = safe_text(f"失败 {item['route']} [{item['user']}{dimensions}]: {reason}", password, limit=None)
        print(' '.join(line.split()))
    print(f"验收完成：{len(report['results'])} 项，失败 {failures}；报告 {os.path.join(args.out, 'report.json')}")
    return 1 if failures else 0


def self_test():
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

        def evaluate(self, script, *args):
            self.calls.append(script)
            if script == ERROR_TEXT_JS:
                return ['prefix ' * 100 + 'fake-secret engine is not defined ' + 'x' * 200]
            if script == CANVAS_COVERAGE_JS:
                return broken_stage
            return {'width': 1920, 'height': 1080}

        def screenshot(self, **kwargs):
            self.calls.append(kwargs)
            return flat

    page = ProbePage()
    found = no_error_text_check(page, 'fake-secret')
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

    metrics = {'noPageScroll': True, 'scrollHeight': 1080, 'innerHeight': 1080, 'noLoadingStuck': True}
    png = {'valid_png': True, 'nonuniform': True, 'nonblack': True}
    micro = {'status': 'clicked', 'matched': ['🕳️ 地下管网 3D 透视'], 'noLoadingStuck': True}
    checks = screenshot_checks(page, 'micro', micro, metrics, png, True, 'fake-secret', 15000)
    assert all(checks[name]['status'] == 'fail' for name in ('noErrorText', 'canvasCoverage', 'stageCanvasDark'))
    calls = len(page.calls)
    legacy = screenshot_checks(page, 'micro', micro, metrics, png, False, '', 15000)
    assert len(page.calls) == calls and not failed_check_reasons(legacy)
    shot = {'checks': legacy}
    update_error_checks(shot, errors)
    assert shot['status'] == 'fail' and shot['checks']['pageErrors']['runtimeErrors']

    class DelayedControls:
        def __init__(self, page, enabled):
            self.page, self.enabled = page, enabled

        def count(self):
            return int(self.enabled and self.page.elapsed >= self.page.ready_at)

        def nth(self, index):
            return self.page

    class DelayedPage:
        def __init__(self, legacy=False, ready_at=6):
            self.elapsed, self.ready_at, self.legacy = 0, ready_at, legacy
            self.scrolled, self.clicked = False, False

        def locator(self, selector):
            return DelayedControls(self, True)

        def get_by_role(self, role, name, exact=False):
            return DelayedControls(self, not self.legacy and not exact)

        def get_by_text(self, text, exact=False):
            return DelayedControls(self, False)

        def wait_for_timeout(self, milliseconds):
            self.elapsed += milliseconds / 1000

        def is_visible(self):
            return True

        def inner_text(self, timeout):
            return '🕳️ 地下管网 3D 透视'

        def scroll_into_view_if_needed(self, timeout):
            self.scrolled = True

        def click(self, timeout):
            assert self.scrolled
            self.clicked = True

    for legacy_scan in (False, True):
        delayed = DelayedPage(legacy=legacy_scan)
        with patch.object(time, 'monotonic', lambda: delayed.elapsed):
            assert click_matching_control(delayed, '地下管网 3D 透视', 15000) == '🕳️ 地下管网 3D 透视'
        assert delayed.clicked and delayed.elapsed == 6
    delayed = DelayedPage(ready_at=20)
    with patch.object(time, 'monotonic', lambda: delayed.elapsed):
        assert click_matching_control(delayed, '地下管网 3D 透视', 1000) is None
    assert delayed.elapsed == 1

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
    print('self-test: 错误正则、脱敏、运行时错误、覆盖率边界、黑屏采样、异步重试及画廊检查通过')
    return 0


if __name__ == '__main__':
    if '--self-test' in sys.argv:
        sys.exit(self_test())
    sys.exit(main())
