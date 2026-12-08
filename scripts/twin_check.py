#!/usr/bin/env python3
"""T16 三维孪生页自查：铭牌重叠/引线、全景构图铺满度、管线越界、draw call、预警列表滚动、console 报错 + 1920×1080 截图。

仅访问本地 Docker 部署（默认 http://localhost:8088）。
用法：python3 scripts/twin_check.py [--base http://localhost:8088] [--shot-dir /tmp/swd/t16]
"""
import argparse
import json
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from playwright.sync_api import sync_playwright  # noqa: E402
from demo_record import CHROMIUM_ARGS, VIEWPORT, attach_listeners, ui_login, wait_twin3d_plant  # noqa: E402

METRICS_JS = r"""() => {
  const w = window.__twin3d, host = w.host, r0 = host.getBoundingClientRect()
  const sc = r0.width / (host.clientWidth || 1)
  // 1. 铭牌
  const labs = [...host.parentElement.querySelectorAll('.t3-label')].filter(e => e.style.display !== 'none')
  const boxes = labs.map(e => { const b = e.querySelector('.t3-label-box').getBoundingClientRect()
    return { x: b.left, y: b.top, w: b.width, h: b.height, unit: e.classList.contains('t3-lb-unit'),
      compact: e.classList.contains('is-compact'), stem: parseFloat(e.querySelector('.t3-label-stem').style.height) || 0 } })
  let overlap = 0
  for (let i = 0; i < boxes.length; i++) for (let j = i + 1; j < boxes.length; j++) {
    const a = boxes[i], b = boxes[j]
    if (a.x < b.x + b.w - 1 && a.x + a.w - 1 > b.x && a.y < b.y + b.h - 1 && a.y + a.h - 1 > b.y) overlap++
  }
  const units = boxes.filter(b => b.unit)
  // 2. 构图：模型群包围盒角点投影到画布的覆盖比例
  const V = w.camera.position.constructor
  let mnx = 1e9, mxx = -1e9, mny = 1e9, mxy = -1e9
  for (const it of w.items) {
    const b = it.box
    for (const x of [b.min.x, b.max.x]) for (const y of [b.min.y, b.max.y]) for (const z of [b.min.z, b.max.z]) {
      const p = new V(x, y, z).project(w.camera)
      mnx = Math.min(mnx, p.x); mxx = Math.max(mxx, p.x); mny = Math.min(mny, p.y); mxy = Math.max(mxy, p.y)
    }
  }
  // 3. 管线越界
  const B3 = w.items[0].box.constructor, fb = new B3().setFromObject(w.flow.group), L = w.L.bounds
  const pipeOut = +Math.max(0, L.x0 - fb.min.x, fb.max.x - L.x1, L.z0 - fb.min.z, fb.max.z - L.z1).toFixed(1)
  const info = w.renderer.info
  return {
    calls: info.render.calls, tris: info.render.triangles, geos: info.memory.geometries,
    labels: boxes.length, unitLabels: `${units.length}/${w.unitLabels.size}`, compact: units.filter(b => b.compact).length,
    overlap, maxStem: Math.max(0, ...boxes.map(b => b.stem)),
    fillX: +((mxx - mnx) / 2).toFixed(2), fillY: +((mxy - mny) / 2).toFixed(2),
    ndc: [mnx, mxx, mny, mxy].map(v => +v.toFixed(2)), pipeOut,
    shadowAuto: w.renderer.shadowMap.autoUpdate, pixelRatio: w.renderer.getPixelRatio(), lowGpu: w.lowGpu,
  }
}"""

PAGE_JS = r"""() => {
  const l = document.querySelector('.ww-alarm-list')
  const panels = [...document.querySelectorAll('.panel')].filter(p => p.textContent.includes('当前预警'))
  return { alarmList: !!l, alarmScroll: l ? l.scrollHeight > l.clientHeight : null, alarmItems: l ? l.children.length : 0,
    alarmPanels: panels.length, threeLoaded: !!window.__twin3d }
}"""


def hover_check(page):
    """悬停第一个单元铭牌所在单元：该铭牌应退出紧凑态（展开参数行）"""
    return page.evaluate("""() => {
      const w = window.__twin3d
      const it = w.items.find(x => x.unitId != null && !x.aux); if (!it) return null
      w.setHover({ unitId: it.unitId, item: it }); w.updateLabelLod()
      const lb = w.unitLabels.get(it.unitId)
      const r = { unit: it.unit?.name || it.name, expanded: !lb.wrap.classList.contains('is-compact') }
      w.setHover(null); w.updateLabelLod(); return r
    }""")


def check_plant(page, short, tag, shot_dir, results, acc):
    stat = wait_twin3d_plant(page, short)
    page.wait_for_timeout(1500)
    m = page.evaluate(METRICS_JS)
    shot = os.path.join(shot_dir, f't16-{acc}-{tag}.png')
    page.screenshot(path=shot)
    hv = hover_check(page)
    results.append({'account': acc, 'plant': stat['shortName'], 'process': stat['process'], 'items': stat['items'],
                    'frameMs': stat['frameMs'], **m, 'hover': hv, 'shot': shot})


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--base', default='http://localhost:8088')
    ap.add_argument('--shot-dir', default='/tmp/swd/t16')
    a = ap.parse_args()
    os.makedirs(a.shot_dir, exist_ok=True)
    errs, results, pages = [], [], []
    with sync_playwright() as p:
        browser = p.chromium.launch(args=CHROMIUM_ARGS)
        for acc in ('jituan', 'quyu', 'jinhu', 'admin'):
            ctx = browser.new_context(viewport=VIEWPORT)
            page = ctx.new_page()
            attach_listeners(page, errs)
            ui_login(page, a.base, acc, slow_pause=100)
            page.goto(f'{a.base}/wwtp/twin', wait_until='domcontentloaded')
            if acc == 'jituan':
                for short, tag in [('金湖厂', 'aao'), ('阳澄厂', 'mbr'), ('东湖厂', 'ifas'), ('太湖湾厂', 'ags')]:
                    btn = page.locator('.ww-seg button', has_text=short)
                    btn.wait_for(state='visible', timeout=15000)
                    btn.click()
                    check_plant(page, short, tag, a.shot_dir, results, acc)
            else:
                check_plant(page, None, 'default', a.shot_dir, results, acc)
            pages.append({'account': acc, **page.evaluate(PAGE_JS)})
            ctx.close()
        browser.close()
    for r in results:
        print(json.dumps(r, ensure_ascii=False))
    for r in pages:
        print(json.dumps(r, ensure_ascii=False))
    print('ERRORS', len(errs))
    for e in errs[:20]:
        print('  ', e)


if __name__ == '__main__':
    main()
