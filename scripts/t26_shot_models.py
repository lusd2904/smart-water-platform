#!/usr/bin/env python3
"""Batch-check and capture T26 procedural industrial models.

Example: python3 scripts/t26_shot_models.py --models v_filter,hyd_sluice_gate
"""
import argparse
import json
import re
import sys
from pathlib import Path
from urllib.parse import urlencode

from playwright.sync_api import sync_playwright

CHROMIUM_ARGS = [
    '--use-angle=swiftshader',
    '--enable-unsafe-swiftshader',
    '--ignore-gpu-blocklist',
]
# Software rendering can emit these benign GPU/WebGL diagnostics.
CONSOLE_NOISE = (
    'GPU stall',
    'ReadPixels',
    'Automatic fallback to software WebGL',
    'WebGL: too many errors',
)
READY_TIMEOUT_MS = 90_000
ANIMATION_SETTLE_MS = 800


def split_csv(value, option):
    values = [item.strip() for item in value.split(',') if item.strip()]
    if not values:
        raise SystemExit(f'{option} must contain at least one value')
    return values


def parse_args():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--base', default='http://127.0.0.1:5199')
    parser.add_argument('--models', default='all', help='all or comma-separated model ids')
    parser.add_argument('--views', default='iso,top', help='comma-separated views')
    parser.add_argument('--status', default='run,fault', help='comma-separated statuses')
    parser.add_argument('--out', default='/tmp/swd/t26_models')
    parser.add_argument('--max-calls', type=int, default=60)
    parser.add_argument('--viewport', default='1280x800', help='WIDTHxHEIGHT')
    args = parser.parse_args()
    match = re.fullmatch(r'(\d+)x(\d+)', args.viewport)
    if not match or int(match.group(1)) <= 0 or int(match.group(2)) <= 0:
        parser.error('--viewport must be positive WIDTHxHEIGHT, for example 1280x800')
    if args.max_calls <= 0:
        parser.error('--max-calls must be greater than zero')
    args.viewport_size = {'width': int(match.group(1)), 'height': int(match.group(2))}
    args.base = args.base.rstrip('/')
    args.views = split_csv(args.views, '--views')
    args.statuses = split_csv(args.status, '--status')
    args.requested_models = None if args.models.strip().lower() == 'all' else split_csv(args.models, '--models')
    return args


def page_url(base, **query):
    return f'{base}/t26-preview.html?{urlencode(query)}'


def collect_page_errors(page, errors):
    def on_console(message):
        if message.type == 'error' and not any(noise in message.text for noise in CONSOLE_NOISE):
            errors.append(message.text[:500])

    def on_pageerror(error):
        errors.append(f'pageerror: {str(error)[:500]}')

    page.on('console', on_console)
    page.on('pageerror', on_pageerror)


def wait_for_result(page, errors):
    try:
        page.wait_for_function('window.__ready || window.__err', timeout=READY_TIMEOUT_MS)
    except Exception as exc:
        errors.append(f'timeout: __ready/__err 未出现 ({str(exc)[:250]})')
    try:
        return page.evaluate('({ready: window.__ready || null, err: window.__err || null})')
    except Exception as exc:
        errors.append(f'无法读取页面状态: {str(exc)[:250]}')
        return {'ready': None, 'err': None}


def model_ids_from_ready(ready):
    models = ready.get('models') if isinstance(ready, dict) else None
    if isinstance(models, dict):
        return list(models.keys())
    if isinstance(models, list):
        return [str(item.get('id') or item.get('type') or item.get('key')) if isinstance(item, dict) else str(item) for item in models]
    raise ValueError('window.__ready.models 缺失或不是数组/对象')


def positive_size(size):
    if isinstance(size, dict):
        dimensions = [size.get('w', size.get('width')), size.get('d', size.get('depth')), size.get('h', size.get('height'))]
    elif isinstance(size, (list, tuple)) and len(size) >= 3:
        dimensions = size[:3]
    else:
        return False
    try:
        return all(float(dimension) > 0 for dimension in dimensions)
    except (TypeError, ValueError):
        return False


def main():
    args = parse_args()
    out_dir = Path(args.out)
    out_dir.mkdir(parents=True, exist_ok=True)
    records = []
    discovery_errors = []

    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(args=CHROMIUM_ARGS)
        if args.requested_models is None:
            page = browser.new_page(viewport=args.viewport_size)
            collect_page_errors(page, discovery_errors)
            try:
                page.goto(f'{args.base}/t26-preview.html', wait_until='domcontentloaded', timeout=30_000)
                state = wait_for_result(page, discovery_errors)
                if state.get('err'):
                    discovery_errors.append(f'window.__err: {state["err"]}')
                models = model_ids_from_ready(state.get('ready'))
                if not models:
                    raise ValueError('window.__ready.models 为空')
            except Exception as exc:
                discovery_errors.append(f'模型清单读取失败: {str(exc)[:500]}')
                models = []
            page.close()
        else:
            models = args.requested_models

        if discovery_errors:
            record = {'phase': 'discovery', 'url': f'{args.base}/t26-preview.html', 'errors': discovery_errors}
            records.append(record)
            print(json.dumps(record, ensure_ascii=False), flush=True)

        for model in models:
            for status in args.statuses:
                for view in args.views:
                    errors = []
                    page = browser.new_page(viewport=args.viewport_size)
                    collect_page_errors(page, errors)
                    url = page_url(args.base, model=model, view=view, status=status)
                    shot = out_dir / f'{model}-{view}-{status}.png'
                    try:
                        page.goto(url, wait_until='domcontentloaded', timeout=30_000)
                    except Exception as exc:
                        errors.append(f'导航失败: {str(exc)[:500]}')
                    state = wait_for_result(page, errors)
                    if state.get('err'):
                        errors.append(f'window.__err: {state["err"]}')
                    ready = state.get('ready')
                    if not isinstance(ready, dict):
                        errors.append('window.__ready 缺失或格式无效')
                        ready = {}

                    calls = ready.get('calls')
                    try:
                        calls = float(calls)
                    except (TypeError, ValueError):
                        calls = None
                        errors.append('ready.calls 缺失或不是数字')
                    if calls is not None and calls <= 0:
                        errors.append('ready.calls 必须大于 0')
                    over_calls = calls is not None and calls > args.max_calls
                    if over_calls:
                        errors.append(f'ready.calls={calls:g} 超过上限 {args.max_calls}')

                    size = ready.get('size')
                    if not positive_size(size):
                        errors.append(f'ready.size 三维尺寸必须均大于 0 (实际: {size!r})')

                    page.wait_for_timeout(ANIMATION_SETTLE_MS)
                    try:
                        page.screenshot(path=str(shot))
                    except Exception as exc:
                        errors.append(f'截图失败: {str(exc)[:500]}')
                    record = {
                        'model': model, 'view': view, 'status': status,
                        'ready': state.get('ready'), 'err': state.get('err'),
                        'errors': errors, 'overDrawCalls': over_calls,
                        'shot': str(shot), 'ok': not errors,
                    }
                    records.append(record)
                    print(json.dumps(record, ensure_ascii=False), flush=True)
                    page.close()
        browser.close()

    summary = {
        'total': sum(1 for record in records if 'model' in record),
        'passed': sum(1 for record in records if record.get('model') and record['ok']),
        'overDrawCalls': sum(1 for record in records if record.get('overDrawCalls')),
        'failed': sum(1 for record in records if record.get('errors')),
        'discoveryErrors': discovery_errors,
        'results': records,
    }
    summary_path = out_dir / 'summary.json'
    summary_path.write_text(json.dumps(summary, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')
    print(json.dumps({**{key: summary[key] for key in ('total', 'passed', 'overDrawCalls', 'failed')}, 'summary': str(summary_path)}, ensure_ascii=False), flush=True)
    return 1 if summary['failed'] else 0


if __name__ == '__main__':
    sys.exit(main())
