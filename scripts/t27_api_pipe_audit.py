#!/usr/bin/env python3
"""T27 只读 API、账号隔离与管线几何审计（仅 Python 标准库，无 Docker）。

凭据从 --users-json（JSON 文本、文件或 @文件）或 SW_AUDIT_CREDS 读取：
  [{"level":"group","username":"<集团账号>","password_env":"AUDIT_GROUP_PW"},
   {"level":"region","username":"<区域账号>","password_env":"AUDIT_REGION_PW"},
   {"level":"plant","username":"<单厂账号>","password_env":"AUDIT_PLANT_PW"}]
也支持 password 字段；不得将真实凭据写进本脚本或提交到仓库。

示例：python3 scripts/t27_api_pipe_audit.py --base-url http://localhost:8088 \
  --users-json /private/audit-users.json --water-geojson /private/water.geojson \
  --buildings-geojson /private/buildings.geojson \
  --obstacle-coverage 120.3,30.9,121.1,31.6 --output /tmp/t27-audit.json

GeoJSON 使用 WGS84 [lng,lat] Polygon/MultiPolygon，支持孔洞。覆盖范围是调用者
对两份障碍底图完整性的声明，必须包含 --bbox；未提供底图/覆盖声明时，跨湖穿楼
比率为 null，审计 incomplete，绝不以 0 冒充已验证。相交包含边界接触，合法
跨河/建筑接入等例外需另行复核。只检查返回视窗；truncated 响应不能通过验收。

--routes-json 可随最终接口契约配置参数和字段类型（不改变 13 条固定路由覆盖）：
  {"/api/t27/chain/trace": {"query": {"entityType": "dma", "entityId": "$dmaId"},
    "required": {"segments": "list", "summary": "object"}}}
required 的键支持点路径，类型：list/object/string/number/boolean。账号可用 queries
按路由覆写参数；支持 $plantId/$regionId/$segmentId/$pipeId/$pumpId/$outfallId/$dmaId/$manholeId。
自动选取的资产 ID 来自当前账号可见列表，绝不编造越权目标。

仅登录使用 POST，其余请求全部 GET。JSON 报告不记录账号名、口令、token、响应原文。
退出码：0 全部通过；1 验收失败或证据不全；2 配置/文件错误。
"""

import argparse
import collections
import datetime
import http.client
import itertools
import json
import math
import os
from pathlib import Path
import sys
import time
import urllib.error
import urllib.parse
import urllib.request


# 默认契约仅接受明确的领域结果字段，source 本身不能充当分析结果。
ROUTES = {
    '/api/t27/chain/topology': ('nodes', 'edges'),
    '/api/t27/chain/trace': ('segments|path|paths|trace|nodes|chains',),
    '/api/t27/profile/drainage': ('points|profile|profiles|segments|stations',),
    '/api/t27/profile/supply': ('points|profile|profiles|pipes|stations',),
    '/api/t27/domain/water-balance': ('balance|summary|items|nodes|components',),
    '/api/t27/domain/outfall-trace': ('trace|paths|path|segments|upstream|nodes',),
    '/api/t27/domain/pump-qh': ('points|curve|curves|qh|pumps',),
    '/api/t27/domain/wwtp-pid': ('nodes|units', 'edges|links|connections'),
    '/api/t27/supply/valve-isolation': ('valves|isolation|closeValves|affected',),
    '/api/t27/drainage/storm-impact': ('impacts|impact|points|areas|scenarios|summary',),
    '/api/t27/supply/nrw-audit': ('audit|summary|balance|dmas|items|zones',),
    '/api/t27/data/quality-audit': ('issues|checks|summary|rules|items',),
    '/api/t27/events/feed': ('events|items|list',),
}
ID_PARAMS = {
    # These names match the active Go handlers. Drainage uses segId and pump-qh
    # uses id plus stationType; chain trace takes a typed entityId.
    '/api/t27/chain/trace': (('entityType', 'entityId'), ('dma', 'dmaId')),
    '/api/t27/profile/drainage': (('segId',), ('segmentId',)),
    '/api/t27/profile/supply': (('pipeId',), ('pipeId',)),
    '/api/t27/domain/outfall-trace': (('outfallId',), ('outfallId',)),
    '/api/t27/domain/pump-qh': (('id', 'stationType'), ('pumpId', 'pumpType')),
    '/api/t27/supply/valve-isolation': (('pipeId',), ('pipeId',)),
}
TYPES = {'list': list, 'object': dict, 'string': str,
         'number': (int, float), 'boolean': bool}
MAX_BODY = 32 * 1024 * 1024


def finite_number(value):
    return (isinstance(value, (int, float)) and not isinstance(value, bool)
            and math.isfinite(value))


def reject_constant(_):
    raise ValueError('JSON contains non-finite number')


def load_json(value):
    if not value:
        raise ValueError('missing JSON configuration')
    if value.lstrip().startswith(('[', '{')):
        raw = value
    else:
        raw = Path(value.removeprefix('@')).read_text(encoding='utf-8')
    return json.loads(raw, parse_constant=reject_constant)


def walk(value, path='data'):
    pending = [(path, value)]
    while pending:
        current_path, current = pending.pop()
        if isinstance(current, dict):
            yield current_path, current
            pending.extend((current_path + '.' + key, child)
                           for key, child in current.items() if isinstance(child, (dict, list)))
        elif isinstance(current, list):
            pending.extend(('%s[%d]' % (current_path, index), child)
                           for index, child in enumerate(current) if isinstance(child, (dict, list)))


def rows(value):
    if isinstance(value, list):
        return value
    if isinstance(value, dict):
        for key in ('list', 'items', 'rows', 'records'):
            if isinstance(value.get(key), list):
                return value[key]
    return []


def first_id(value, keys=('id', 'segmentId', 'pipeId', 'manholeId', 'pumpId',
                          'outfallId', 'dmaId', 'entityId')):
    """Find a real asset ID in common API envelopes and GeoJSON properties."""
    if isinstance(value, dict):
        for key in keys:
            found = identifier(value.get(key))
            if found:
                return found
        properties = value.get('properties')
        if isinstance(properties, dict):
            found = first_id(properties, keys)
            if found:
                return found
        for key in ('features', 'lines', 'pipes', 'segments', 'manholes', 'nodes',
                    'edges', 'entities', 'pumps', 'outfalls', 'dmas', 'items',
                    'list', 'rows', 'records', 'data'):
            child = value.get(key)
            found = first_id(child, keys)
            if found:
                return found
    elif isinstance(value, list):
        for item in value:
            if isinstance(item, dict):
                found = first_id(item, keys)
                if found:
                    return found
            elif isinstance(item, (list, tuple)) and item:
                # netgeo /lines is [chainID, kind, diameter, risk, coordinates].
                found = identifier(item[0])
                if found:
                    return found
    return None


def entity_id(topology, entity_type):
    entities = topology.get('entities') if isinstance(topology, dict) else None
    items = entities.get(entity_type) if isinstance(entities, dict) else None
    return first_id(items)


def identifier(value):
    if isinstance(value, int) and not isinstance(value, bool) and value > 0:
        return str(value)
    if isinstance(value, str) and value.strip() and value != '0':
        return value
    return None


def field(value, path):
    for key in path.split('.'):
        if not isinstance(value, dict) or key not in value:
            return None
        value = value[key]
    return value


def validate_payload(data, route, config):
    errors, sources = [], []
    if not isinstance(data, dict) or not data:
        return ['data must be a nonempty object'], []
    # source 必须在数据/元信息处明确声明，图边的 source 节点 ID 不算数据来源。
    for prefix in ('', 'meta.', 'dataMeta.', 'provenance.'):
        value = field(data, prefix + 'source')
        if isinstance(value, str) and value.strip():
            sources.append(prefix + 'source')
        elif isinstance(value, dict) and any(
                isinstance(value.get(k), str) and value[k].strip()
                for k in ('type', 'kind', 'name', 'mode', 'system')):
            sources.append(prefix + 'source')
    if not sources:
        errors.append('missing explicit source in data/meta/dataMeta/provenance')
    required = config.get('required')
    if required is not None:
        for path, kind in required.items():
            value = field(data, path)
            valid = isinstance(value, TYPES[kind])
            if kind == 'number':
                valid = finite_number(value)
            if not valid:
                errors.append('required field %s must be %s' % (path, kind))
    else:
        for alternatives in ROUTES[route]:
            if not any(isinstance(data.get(k), (dict, list))
                       for k in alternatives.split('|')):
                errors.append('missing structured field: ' + alternatives)
    # 常见结构字段若存在但类型不对，也必须报错（包括被 alternatives 绕过的字段）。
    for key in ('nodes', 'edges', 'links', 'segments', 'pipes', 'points', 'events',
                'items', 'list', 'valves', 'issues', 'checks', 'units'):
        if key in data and not isinstance(data[key], list):
            errors.append(key + ' must be a list')
    return errors, sources


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None  # 不向跳转地址转发口令/Authorization，也不接受登录页伪装 200。


class Client:
    def __init__(self, base, timeout):
        self.base, self.timeout = base.rstrip('/'), timeout
        self.opener = urllib.request.build_opener(NoRedirect())

    def call(self, path, token=None, query=None, login=None, org=None):
        url = self.base + path
        if query:
            url += '?' + urllib.parse.urlencode(query, doseq=True)
        body = json.dumps(login).encode() if login is not None else None
        request = urllib.request.Request(url, data=body,
                                         method='POST' if login is not None else 'GET')
        request.add_header('Content-Type', 'application/json')
        if token:
            request.add_header('Authorization', 'Bearer ' + token)
        if org is not None:
            request.add_header('X-Org-ID', str(org))
        started, status, error, payload = time.monotonic(), 0, None, None
        try:
            try:
                response = self.opener.open(request, timeout=self.timeout)
            except urllib.error.HTTPError as exc:
                response = exc
            with response:
                status = response.code
                raw = response.read(MAX_BODY + 1)
            if len(raw) > MAX_BODY:
                error = 'response_too_large'
            else:
                try:
                    payload = json.loads(raw, parse_constant=reject_constant)
                except (ValueError, UnicodeError, RecursionError):
                    error = 'invalid_json'
        except (OSError, urllib.error.URLError, ValueError, http.client.HTTPException) as exc:
            error = type(exc).__name__  # 不回显 URL、请求体或服务端响应。
        return {'http': status, 'seconds': round(time.monotonic() - started, 4),
                'error': error, 'payload': payload}


def success(result):
    payload = result['payload']
    return (result['http'] == 200 and result['error'] is None
            and isinstance(payload, dict) and type(payload.get('code')) is int
            and payload['code'] == 0 and isinstance(payload.get('msg'), str)
            and 'data' in payload)


def metadata(result):
    return {k: result[k] for k in ('http', 'seconds', 'error')}


class Audit:
    def __init__(self):
        self.checks, self.geometry, self.accounts = [], [], []

    def record(self, name, status, **details):
        self.checks.append(dict(check=name, status=status, **details))

    def request(self, client, account, path, query=None):
        result = client.call(path, account['token'], query)
        self.record('request', 'pass' if success(result) else 'fail',
                    account=account['label'], route=path, **metadata(result))
        return result['payload']['data'] if success(result) else None


def parse_accounts(raw):
    users = load_json(raw)
    if not isinstance(users, list) or not users:
        raise ValueError('users JSON must be a nonempty list')
    seen, levels, accounts = set(), set(), []
    for index, user in enumerate(users):
        if not isinstance(user, dict) or user.get('level') not in ('group', 'region', 'plant'):
            raise ValueError('each account requires level group/region/plant')
        name = user.get('username')
        password = (os.environ.get(user['password_env']) if isinstance(
            user.get('password_env'), str) else user.get('password'))
        if not isinstance(name, str) or not name or name in seen:
            raise ValueError('account usernames must be nonempty and distinct')
        if not isinstance(password, str) or not password:
            raise ValueError('account password/password_env must resolve to a nonempty string')
        if not isinstance(user.get('queries', {}), dict):
            raise ValueError('account queries must be an object')
        validate_queries(user.get('queries', {}))
        seen.add(name)
        levels.add(user['level'])
        accounts.append(dict(user, password=password,
                             label='%s-%d' % (user['level'], index + 1)))
    if levels != {'group', 'region', 'plant'}:
        raise ValueError('credentials must include group, region and plant accounts')
    return accounts


def validate_queries(queries):
    for route, query in queries.items():
        if route not in ROUTES or not isinstance(query, dict):
            raise ValueError('queries must map T27 routes to query objects')
        for key, value in query.items():
            if not isinstance(key, str) or not key or not (
                    isinstance(value, (str, int, float, bool)) or value is None):
                raise ValueError('query values must be scalar')
            if isinstance(value, float) and not math.isfinite(value):
                raise ValueError('query numbers must be finite')
            if isinstance(value, str) and value.startswith('$') and value[1:] not in (
                    'plantId', 'regionId', 'segmentId', 'pipeId', 'pumpId', 'outfallId',
                    'manholeId', 'dmaId', 'pumpType'):
                raise ValueError('unknown query placeholder')


def route_configs(raw):
    configs = load_json(raw) if raw else {}
    if not isinstance(configs, dict):
        raise ValueError('route configuration must be an object')
    for route, config in configs.items():
        if route not in ROUTES or not isinstance(config, dict):
            raise ValueError('route configuration contains an unknown route')
        validate_queries({route: config.get('query', {})})
        if 'required' in config:
            required = config['required']
            if not isinstance(required, dict) or not required:
                raise ValueError('required must contain at least one result field')
            for path, kind in required.items():
                if not isinstance(path, str) or not path or kind not in TYPES:
                    raise ValueError('invalid field path or field type')
    return configs


def discover(client, audit, account, bbox):
    login = client.call('/api/auth/login', login={
        'username': account['username'], 'password': account['password']})
    token = field(login['payload'], 'data.token')
    valid = success(login) and isinstance(token, str) and bool(token)
    audit.record('login', 'pass' if valid else 'fail',
                 account=account['label'], **metadata(login))
    if not valid:
        return False
    account['token'] = token
    me = audit.request(client, account, '/api/auth/me')
    actual = field(me, 'rootOrg.type')
    audit.record('account_level', 'pass' if actual == account['level'] else 'fail',
                 account=account['label'], expected=account['level'],
                 actual=actual if actual in ('group', 'region', 'plant', 'station') else None)
    plants_data = audit.request(client, account, '/api/plants')
    plants = [p for p in rows(plants_data) if isinstance(p, dict)]
    audit.record('plant_catalog_structure', 'pass' if plants and all(
        identifier(p.get('id')) and identifier(p.get('orgId')) for p in plants) else 'fail',
        account=account['label'])
    tree = audit.request(client, account, '/api/orgs/tree')
    account['plants'] = {identifier(p.get('id')) for p in plants if isinstance(p, dict)} - {None}
    account['orgs'] = {identifier(o.get('id')): o for _, o in walk(tree)
                       if identifier(o.get('id')) and o.get('type') in ('group', 'region', 'plant', 'station')}
    account['regions'] = {oid for oid, org in account['orgs'].items() if org['type'] == 'region'}
    account['plant_rows'] = plants
    account['root_path'] = field(me, 'rootOrg.path')
    refs = {'plantId': next(iter(sorted(account['plants'])), None),
            'regionId': next(iter(sorted(account['regions'])), None)}
    for ref, path in (('segmentId', '/api/network/segments'),
                      ('pumpId', '/api/pumpstations'), ('outfallId', '/api/outfalls')):
        query = {'page': 1, 'size': 500}
        if refs['plantId']:
            query['plantId'] = refs['plantId']
        data = audit.request(client, account, path, query)
        refs[ref] = first_id(data)
    geo = audit.request(client, account, '/api/netgeo/lines',
                        dict(zip(('w', 's', 'e', 'n'), bbox), maxVertices=200000))
    supply = audit.request(client, account, '/api/supply/t25/network')
    # Older deployments may expose only the former route; use it only as a
    # fallback when the canonical T25 route did not return an API envelope.
    supply_route = '/api/supply/t25/network'
    if supply is None:
        fallback = audit.request(client, account, '/api/supply/network')
        if fallback is not None:
            supply, supply_route = fallback, '/api/supply/network'
    supply_pipes = supply.get('pipes') if isinstance(supply, dict) else supply
    refs['pipeId'] = first_id(supply_pipes)
    refs['dmaId'] = first_id(supply.get('dmas') if isinstance(supply, dict) else None)
    refs['dmaId'] = refs['dmaId'] or first_id(supply_pipes, ('dmaId', 'dma_id'))
    refs['manholeId'] = first_id(audit.request(client, account, '/api/network/manholes',
                                                {'page': 1, 'size': 500, **({'plantId': refs['plantId']} if refs['plantId'] else {})}))
    outfall_overview = audit.request(client, account, '/api/drainage/outfalls/overview-ext')
    if not refs['outfallId']:
        refs['outfallId'] = first_id(outfall_overview)
    if not refs['pumpId']:
        refs['pumpId'] = first_id(geo.get('pumps') if isinstance(geo, dict) else None)
    topology = audit.request(client, account, '/api/t27/chain/topology')
    refs['dmaId'] = refs['dmaId'] or entity_id(topology, 'dma')
    refs['pumpId'] = refs['pumpId'] or entity_id(topology, 'pump')
    refs['outfallId'] = refs['outfallId'] or entity_id(topology, 'outfall')
    refs['pumpType'] = 'drainage'
    account.update(refs=refs, geometry={'/api/netgeo/lines': geo,
                                        supply_route: supply})
    audit.record('visible_plants', 'pass' if account['plants'] else 'incomplete',
                 account=account['label'], count=len(account['plants']))
    audit.accounts.append({'account': account['label'], 'level': account['level'],
                           'plant_ids': sorted(account['plants']),
                           'region_ids': sorted(account['regions'])})
    return True


def query_for(account, route, config):
    query = {}
    if account['refs'].get('plantId'):
        query['plantId'] = account['refs']['plantId']
    if route in ID_PARAMS:
        params, refs = ID_PARAMS[route]
        if route == '/api/t27/chain/trace':
            if account['refs'].get(refs[1]):
                query.update(entityType='dma', entityId=account['refs'][refs[1]])
        elif route == '/api/t27/domain/pump-qh':
            if account['refs'].get(refs[0]):
                query.update(id=account['refs'][refs[0]],
                             stationType=account['refs'].get(refs[1], 'drainage'))
        elif account['refs'].get(refs[0]):
            query[params[0]] = account['refs'][refs[0]]
    query.update(config.get('query', {}))
    query.update(account.get('queries', {}).get(route, {}))
    missing = []
    for key, value in list(query.items()):
        if isinstance(value, str) and value.startswith('$'):
            value = account['refs'].get(value[1:])
            if value is None:
                missing.append(key)
        if value is None:
            query.pop(key)
        else:
            query[key] = value
    return query, missing


def scope_leaks(data, plants, regions):
    leaks = []
    for path, obj in walk(data):
        for key, allowed in (('plantId', plants), ('plant_id', plants),
                             ('regionId', regions), ('region_id', regions),
                             ('regionOrgId', regions)):
            value = identifier(obj.get(key))
            if value and value not in allowed:
                leaks.append(path + '.' + key)
        for key, allowed in (('plantIds', plants), ('regionIds', regions)):
            values = obj.get(key)
            if isinstance(values, list) and any(
                    identifier(v) and identifier(v) not in allowed for v in values):
                leaks.append(path + '.' + key)
    return leaks


def foreign_context(client, audit, owner, kind, target):
    """集团以真实目标厂的资产构造阳性请求，避免默认厂 ID 与目标区域冲突。"""
    cache = owner.setdefault('foreign_contexts', {})
    if (kind, target) in cache:
        return cache[kind, target]
    plant_id, region_id = (target, None) if kind == 'plantId' else (None, target)
    for plant in owner['plant_rows']:
        org = owner['orgs'].get(identifier(plant.get('orgId')), {})
        ancestors = str(org.get('path', '')).strip('/').split('/')
        if kind == 'regionId' and target in ancestors:
            plant_id = identifier(plant.get('id'))
            break
        if kind == 'plantId' and identifier(plant.get('id')) == target:
            region_id = next((r for r in ancestors if r in owner['regions']), None)
    refs = {'plantId': plant_id, 'regionId': region_id}
    # Resolve a region target to one real descendant plant so each discovery
    # endpoint returns assets owned by that region, even when it ignores regionId.
    filters = {'plantId': plant_id} if plant_id else {'regionId': region_id}
    for ref, path in (('segmentId', '/api/network/segments'),
                      ('pumpId', '/api/pumpstations'), ('outfallId', '/api/outfalls'),
                      ('pipeId', '/api/supply/t25/network'),
                      ('manholeId', '/api/network/manholes')):
        data = audit.request(client, owner, path, filters)
        if ref == 'pipeId' and isinstance(data, dict):
            data = data.get('pipes')
        refs[ref] = first_id(data)
    outfalls = audit.request(client, owner, '/api/drainage/outfalls/overview-ext')
    refs['outfallId'] = refs['outfallId'] or first_id(outfalls)
    if not refs['pumpId']:
        geo = audit.request(client, owner, '/api/netgeo/lines')
        refs['pumpId'] = first_id(geo.get('pumps') if isinstance(geo, dict) else None)
    topology = audit.request(client, owner, '/api/t27/chain/topology')
    refs['dmaId'] = entity_id(topology, 'dma')
    refs['pumpId'] = refs['pumpId'] or entity_id(topology, 'pump')
    refs['outfallId'] = refs['outfallId'] or entity_id(topology, 'outfall')
    refs['pumpType'] = 'drainage'
    context = dict(owner, refs=refs)
    cache[kind, target] = context
    return context


def audit_routes(client, audit, accounts, configs, target_limit):
    groups = [a for a in accounts if a['level'] == 'group']
    all_plants = set().union(*(a['plants'] for a in groups))
    all_regions = set().union(*(a['regions'] for a in groups))
    for account in accounts:
        root = account.get('root_path')
        scope_valid = isinstance(root, str) and root.startswith('/') and root.endswith('/')
        if scope_valid:
            for org in account['orgs'].values():
                scope_valid = scope_valid and isinstance(org.get('path'), str) and org['path'].startswith(root)
            for plant in account['plant_rows']:
                org = account['orgs'].get(identifier(plant.get('orgId')))
                scope_valid = scope_valid and org is not None
        if account['level'] == 'plant':
            scope_valid = scope_valid and len(account['plants']) == 1
        audit.record('catalog_scope', 'pass' if scope_valid else 'fail', account=account['label'])
        # 单厂可包含其祖先区域 ID，但不能看该区域其它厂的数据。
        allowed_regions = set(account['regions'])
        for group in groups:
            for plant in account['plant_rows']:
                org = group['orgs'].get(identifier(plant.get('orgId')), {})
                ancestors = set(str(org.get('path', '')).strip('/').split('/'))
                allowed_regions.update(all_regions & ancestors)
        account['allowed_regions'] = allowed_regions
        for path, data in account['geometry'].items():
            leaks = scope_leaks(data, account['plants'], allowed_regions)
            audit.record('network_ownership_scope', 'fail' if leaks else
                         'pass' if data is not None else 'incomplete',
                         account=account['label'], route=path, ownership_leak_count=len(leaks))
        account['queries_resolved'] = {}
        for route in ROUTES:
            query, missing = query_for(account, route, configs.get(route, {}))
            account['queries_resolved'][route] = query
            result = client.call(route, account['token'], query)
            errors, sources = [], []
            if success(result):
                data = result['payload']['data']
                errors, sources = validate_payload(data, route, configs.get(route, {}))
                leaks = scope_leaks(data, account['plants'], allowed_regions)
                if leaks:
                    errors.append('response contains out-of-scope ownership IDs')
            else:
                leaks = []
                errors.append('expected HTTP 200, code=0, msg and data')
            if missing:
                errors.append('unresolved query placeholders: ' + ','.join(missing))
            audit.record('route_contract', 'fail' if errors else 'pass',
                         account=account['label'], route=route, errors=errors,
                         source_paths=sources, ownership_leak_count=len(leaks),
                         **metadata(result))
    for account in accounts:
        if account['level'] == 'group':
            continue
        for kind, foreign in (('plantId', all_plants - account['plants']),
                              ('regionId', all_regions - account['allowed_regions'])):
            targets = sorted(foreign)[:target_limit] if target_limit else sorted(foreign)
            audit.record('foreign_target_coverage', 'pass' if targets else 'incomplete',
                         account=account['label'], target_type=kind,
                         available=len(foreign), selected=len(targets))
            for target in targets:
                owner = next(a for a in groups if target in a[
                    'plants' if kind == 'plantId' else 'regions'])
                context = foreign_context(client, audit, owner, kind, target)
                for route in ROUTES:
                    # 使用同一组业务参数做集团阳性对照，避免不存在的路由 404 被误判越权通过。
                    query, missing = query_for(context, route, configs.get(route, {}))
                    query[kind] = target
                    baseline = client.call(route, owner['token'], query)
                    denied = client.call(route, account['token'], query)
                    status = ('incomplete' if not success(baseline) or missing else
                              'pass' if denied['http'] in (403, 404) else 'fail')
                    audit.record('foreign_id_denied', status, account=account['label'],
                                 route=route, target_type=kind, target_id=target,
                                 baseline_http=baseline['http'],
                                 baseline_valid=success(baseline), unresolved_parameters=missing,
                                 **metadata(denied))
                    if kind == 'regionId':
                        positive = client.call('/api/plants', owner['token'], org=target)
                        negative = client.call(route, account['token'],
                                               account['queries_resolved'][route], org=target)
                        audit.record('foreign_org_header_denied',
                                     'incomplete' if not success(positive) or not success(baseline) else
                                     'pass' if negative['http'] in (403, 404) else 'fail',
                                     account=account['label'], route=route, target_id=target,
                                     baseline_http=positive['http'], **metadata(negative))


def coordinate(value):
    if not isinstance(value, (list, tuple)) or len(value) < 2:
        return False
    x, y = value[:2]
    return finite_number(x) and finite_number(y) and -180 <= x <= 180 and -90 <= y <= 90


def bounds(points):
    xs, ys = zip(*(p[:2] for p in points))
    return min(xs), min(ys), max(xs), max(ys)


def overlaps(a, b):
    return not (a[2] < b[0] or a[0] > b[2] or a[3] < b[1] or a[1] > b[3])


def distance(a, b):
    lat1, lat2 = math.radians(a[1]), math.radians(b[1])
    v = (math.sin((lat2 - lat1) / 2) ** 2 + math.cos(lat1) * math.cos(lat2)
         * math.sin(math.radians(b[0] - a[0]) / 2) ** 2)
    return 12742000 * math.asin(math.sqrt(min(1.0, max(0.0, v))))


def cross(a, b, c):
    return (b[0] - a[0]) * (c[1] - a[1]) - (b[1] - a[1]) * (c[0] - a[0])


def on_segment(a, b, p):
    return (abs(cross(a, b, p)) <= 1e-12
            and min(a[0], b[0]) - 1e-12 <= p[0] <= max(a[0], b[0]) + 1e-12
            and min(a[1], b[1]) - 1e-12 <= p[1] <= max(a[1], b[1]) + 1e-12)


def intersects(a, b, c, d):
    if not overlaps(bounds((a, b)), bounds((c, d))):
        return False
    c1, c2, c3, c4 = cross(a, b, c), cross(a, b, d), cross(c, d, a), cross(c, d, b)
    return ((c1 * c2 < 0 and c3 * c4 < 0) or on_segment(a, b, c)
            or on_segment(a, b, d) or on_segment(c, d, a) or on_segment(c, d, b))


def in_ring(point, ring):
    """0=外部，1=内部，2=边界。"""
    inside = False
    for a, b in zip(ring, ring[1:]):
        if on_segment(a, b, point):
            return 2
        if (a[1] > point[1]) != (b[1] > point[1]):
            x = a[0] + (point[1] - a[1]) * (b[0] - a[0]) / (b[1] - a[1])
            if x > point[0]:
                inside = not inside
    return int(inside)


def in_polygon(point, polygon):
    outer = in_ring(point, polygon[0])
    if not outer or outer == 2:
        return bool(outer)
    for hole in polygon[1:]:
        state = in_ring(point, hole)
        if state:
            return state == 2
    return True


def hits_polygon(points, polygon, box):
    for a, b in zip(points, points[1:]):
        if not overlaps(bounds((a, b)), box):
            continue
        if in_polygon(a, polygon) or in_polygon(b, polygon):
            return True
        if any(intersects(a, b, c, d) for ring in polygon
               for c, d in zip(ring, ring[1:])):
            return True
    return False


class Obstacles:
    """本地面要素的格网索引；大范围要素/查询退回 bbox 筛选。"""
    def __init__(self, value):
        self.polygons, self.grid, self.large = [], collections.defaultdict(list), []
        geometries = []
        def collect(item):
            if not isinstance(item, dict) or 'crs' in item:
                raise ValueError('obstacles must be WGS84 GeoJSON without a crs override')
            kind = item.get('type')
            if kind == 'FeatureCollection':
                features = item.get('features')
                if not isinstance(features, list):
                    raise ValueError('GeoJSON features must be a list')
                for feature in features:
                    collect(feature)
            elif kind == 'Feature':
                collect(item.get('geometry'))
            elif kind in ('Polygon', 'MultiPolygon'):
                geometries.append(item)
            else:
                raise ValueError('only Polygon/MultiPolygon obstacles are accepted')
        collect(value)
        for geometry in geometries:
            polys = ([geometry.get('coordinates')] if geometry['type'] == 'Polygon'
                     else geometry.get('coordinates'))
            if not isinstance(polys, list) or not polys:
                raise ValueError('empty obstacle geometry')
            for poly in polys:
                if not isinstance(poly, list) or not poly:
                    raise ValueError('polygon requires rings')
                for ring in poly:
                    if (not isinstance(ring, list) or len(ring) < 4
                            or not all(coordinate(p) for p in ring) or ring[0][:2] != ring[-1][:2]
                            or not any(abs(cross(ring[0], a, b)) > 1e-12
                                       for a, b in zip(ring[1:], ring[2:]))):
                        raise ValueError('invalid or degenerate polygon ring')
                box = bounds(poly[0])
                index = len(self.polygons)
                self.polygons.append((poly, box))
                cells = self.cells(box)
                if cells is None:
                    self.large.append(index)
                else:
                    for cell in cells:
                        self.grid[cell].append(index)

    @staticmethod
    def cells(box):
        w, s, e, n = (math.floor(v * 100) for v in box)
        if (e - w + 1) * (n - s + 1) > 10000:
            return None
        return itertools.product(range(w, e + 1), range(s, n + 1))

    def hits(self, points):
        box = bounds(points)
        cells = self.cells(box)
        candidates = (range(len(self.polygons)) if cells is None else
                      set(self.large).union(*(self.grid.get(cell, ()) for cell in cells)))
        return any(overlaps(box, self.polygons[i][1]) and
                   hits_polygon(points, *self.polygons[i]) for i in candidates)


def pipe_paths(data):
    """紧凑 netgeo 行、pipes/lines 对象及 GeoJSON；不把两端点伪造成多折线。"""
    if not isinstance(data, dict):
        raise ValueError('network data must be an object')
    candidates = data.get('lines', data.get('pipes', data.get('features')))
    if not isinstance(candidates, list):
        raise ValueError('network requires lines/pipes/features list')
    for index, row in enumerate(candidates):
        props = row.get('properties', row) if isinstance(row, dict) else {}
        if not isinstance(props, dict):
            props = {}
        if isinstance(row, (list, tuple)) and len(row) == 5:
            yield str(row[0]), row[4], {}
            continue
        if not isinstance(row, dict):
            yield str(index), None, {}
            continue
        path = next((row[k] for k in ('path', 'points', 'coordinates', 'pts') if k in row), None)
        geometry = row.get('geometry')
        if isinstance(geometry, dict):
            path = geometry.get('coordinates')
            if geometry.get('type') == 'MultiLineString' and isinstance(path, list):
                for part, points in enumerate(path):
                    yield '%s:%d' % (props.get('id', index), part), points, {}
                continue
            if geometry.get('type') != 'LineString':
                path = None
        yield str(props.get('id', row.get('id', index))), path, props


def audit_geometry(audit, account, route, data, args, obstacles, covered):
    stats = dict(account=account['label'], route=route, lines=0, vertices=0,
                 invalid_lines=0, multi_vertex_lines=0, bent_lines=0, zero_hops=0,
                 long_hops=0, max_hop_m=0.0, shared_node_checks=0,
                 discontinuous_nodes=0, water_crossings=0, building_crossings=0,
                 outside_obstacle_coverage=0)
    nodes, samples, ids, graph = {}, [], set(), collections.defaultdict(set)
    try:
        paths = list(pipe_paths(data))
    except ValueError:
        audit.record('geometry_structure', 'fail', account=account['label'], route=route)
        return
    for pipe_id, points, props in paths:
        stats['lines'] += 1
        if pipe_id in ids:
            audit.record('duplicate_pipe_id', 'fail', account=account['label'], route=route)
        ids.add(pipe_id)
        if (not isinstance(points, list) or len(points) < 2
                or not all(coordinate(p) for p in points)):
            stats['invalid_lines'] += 1
            continue
        stats['vertices'] += len(points)
        if args.obstacle_coverage:
            w, s, e, n = args.obstacle_coverage
            if any(not (w <= p[0] <= e and s <= p[1] <= n) for p in points):
                stats['outside_obstacle_coverage'] += 1
        stats['multi_vertex_lines'] += int(len(points) >= 3)
        stats['bent_lines'] += int(any(abs(cross(a, b, c)) > 1e-12
                                          for a, b, c in zip(points, points[1:], points[2:])))
        for a, b in zip(points, points[1:]):
            v1, v2 = tuple(round(v, 7) for v in a[:2]), tuple(round(v, 7) for v in b[:2])
            graph[v1].add(v2)
            graph[v2].add(v1)
            length = distance(a, b)
            stats['max_hop_m'] = max(stats['max_hop_m'], length)
            stats['zero_hops'] += int(length < 0.01)
            stats['long_hops'] += int(length > args.max_hop_m)
        for alternatives, point in ((('fromNode', 'upId', 'up_id'), points[0]),
                                    (('toNode', 'downId', 'down_id'), points[-1])):
            node = next((identifier(props.get(k)) for k in alternatives
                         if identifier(props.get(k))), None)
            if node is None:
                continue
            # 不同厂/不同水系同名节点不相互串接。
            key = (str(props.get('plantId', props.get('supPlantId', ''))),
                   str(props.get('kind', '')), node)
            if key in nodes:
                stats['shared_node_checks'] += 1
                stats['discontinuous_nodes'] += int(distance(nodes[key], point) > args.join_tolerance_m)
            else:
                nodes[key] = point
        hits = []
        for kind, index in obstacles.items():
            if index is not None and index.hits(points):
                stats[kind + '_crossings'] += 1
                hits.append(kind)
        if hits and len(samples) < 20:
            samples.append({'pipe_id': pipe_id, 'obstacles': hits})
    count = stats['lines']
    valid = count - stats['invalid_lines']
    unvisited, components = set(graph), 0
    while unvisited:
        components += 1
        pending = [unvisited.pop()]
        while pending:
            for neighbor in graph[pending.pop()]:
                if neighbor in unvisited:
                    unvisited.remove(neighbor)
                    pending.append(neighbor)
    stats['coordinate_graph'] = {
        'precision_digits': 7, 'nodes': len(graph),
        'edges': sum(len(v) for v in graph.values()) // 2,
        'components': components, 'dead_ends': sum(len(v) == 1 for v in graph.values()),
        'branch_nodes': sum(len(v) > 2 for v in graph.values()),
    }  # 多个厂站/水系允许多个连通分量；精确坐标图仅作巡检统计。
    stats['max_hop_m'] = round(stats['max_hop_m'], 3)
    stats['multi_vertex_ratio'] = stats['multi_vertex_lines'] / count if count else None
    stats['bent_ratio'] = stats['bent_lines'] / count if count else None
    covered = covered and stats['outside_obstacle_coverage'] == 0
    for kind in obstacles:
        stats[kind + '_crossing_ratio'] = (stats[kind + '_crossings'] / count
            if covered and valid == count and count else None)
    stats['intersection_samples'] = samples
    stats['obstacles_covered'] = covered
    stats['truncated'] = data.get('truncated') if isinstance(data, dict) else None
    audit.geometry.append(stats)
    geometry_ok = (valid == count and not stats['zero_hops'] and not stats['long_hops']
                   and not stats['discontinuous_nodes'] and
                   (stats['multi_vertex_ratio'] or 0) >= args.min_multi_vertex_ratio)
    audit.record('geometry_continuity', ('incomplete' if not count else
                 'pass' if geometry_ok else 'fail'), account=account['label'], route=route)
    full = (data.get('truncated') is False if route == '/api/netgeo/lines'
            else data.get('truncated', False) is False)
    audit.record('geometry_untruncated', 'pass' if full else 'incomplete',
                 account=account['label'], route=route)
    if 'vertices' in data:
        audit.record('geometry_vertex_count', 'pass' if type(data['vertices']) is int
                     and data['vertices'] == stats['vertices'] else 'fail',
                     account=account['label'], route=route)
    for kind in obstacles:
        hit_count = stats[kind + '_crossings']
        audit.record('zero_' + kind + '_crossings', 'fail' if hit_count else
                     'pass' if covered and count and valid == count else 'incomplete',
                     account=account['label'], route=route, crossings=hit_count)
        if obstacles[kind] is None:
            stats[kind + '_crossings'] = None


def parse_bbox(raw):
    try:
        values = tuple(float(v) for v in raw.split(','))
        if (len(values) != 4 or not coordinate(values[:2])
                or not coordinate(values[2:]) or values[0] >= values[2] or values[1] >= values[3]):
            raise ValueError
        return values
    except ValueError:
        raise argparse.ArgumentTypeError('bbox requires W,S,E,N in WGS84') from None


def parser():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument('--base-url', '--base', dest='base_url', default='http://localhost:8088', help='后端地址')
    ap.add_argument('--users-json', '--creds', dest='users_json', help='账号 JSON 文本/文件/@文件；默认 SW_AUDIT_CREDS')
    ap.add_argument('--routes-json', help='最终路由 query/required 契约 JSON 文本/文件')
    ap.add_argument('--bbox', type=parse_bbox, default=parse_bbox('120.3,30.9,121.1,31.6'))
    ap.add_argument('--water-geojson', '--water', dest='water_geojson', help='湖泊/水体 Polygon/MultiPolygon 底图文件')
    ap.add_argument('--buildings-geojson', '--buildings', dest='buildings_geojson', help='建筑 Polygon/MultiPolygon 底图文件')
    ap.add_argument('--obstacle-coverage', type=parse_bbox, help='声明两份底图完整覆盖的 W,S,E,N')
    ap.add_argument('--timeout', type=float, default=30.0, help='每个请求超时秒数，默认 30')
    ap.add_argument('--max-hop-m', type=float, default=1000.0, help='相邻顶点最大间距米，默认 1000')
    ap.add_argument('--join-tolerance-m', type=float, default=2.0, help='共享拓扑节点端点容差米，默认 2')
    ap.add_argument('--min-multi-vertex-ratio', type=float, default=1.0, help='至少 3 顶点的管线最低比率，默认 1')
    ap.add_argument('--max-foreign-targets', type=int, default=0, help='每账号每类越权目标数；0=全部，默认 0')
    ap.add_argument('--output', '--out', dest='output', default='-', help='JSON 报告文件；默认 - 输出到 stdout')
    return ap


def main(argv=None):
    ap = parser()
    args = ap.parse_args(argv)  # --help 不读取凭据，也不连接后端。
    try:
        base = urllib.parse.urlsplit(args.base_url)
        if (base.scheme not in ('http', 'https') or not base.hostname
                or base.username or base.password or base.query or base.fragment):
            raise ValueError('base URL must be HTTP(S), without credentials/query/fragment')
        if any(not math.isfinite(v) or v <= 0 for v in (
                args.timeout, args.max_hop_m, args.join_tolerance_m)):
            raise ValueError('timeout and geometry tolerances must be finite and positive')
        if not 0 <= args.min_multi_vertex_ratio <= 1 or args.max_foreign_targets < 0:
            raise ValueError('ratio must be 0..1 and target limit nonnegative')
        accounts = parse_accounts(args.users_json or os.environ.get('SW_AUDIT_CREDS'))
        configs = route_configs(args.routes_json)
        obstacles = {kind: Obstacles(load_json(path)) if path else None
                     for kind, path in (('water', args.water_geojson),
                                        ('building', args.buildings_geojson))}
    except (ValueError, TypeError, KeyError, OSError, RecursionError):
        print('配置错误：检查账号 JSON、环境变量、路由契约、坐标范围及 GeoJSON；未发起请求。', file=sys.stderr)
        return 2
    coverage = args.obstacle_coverage
    covered = (all(index is not None and index.polygons for index in obstacles.values())
               and coverage is not None and coverage[0] <= args.bbox[0]
               and coverage[1] <= args.bbox[1] and coverage[2] >= args.bbox[2]
               and coverage[3] >= args.bbox[3])
    audit, client = Audit(), Client(args.base_url, args.timeout)
    audit.record('obstacle_reference_coverage', 'pass' if covered else 'incomplete')
    live = [account for account in accounts if discover(client, audit, account, args.bbox)]
    levels = {a['level'] for a in live}
    audit.record('three_account_levels', 'pass' if levels == {'group', 'region', 'plant'} else 'incomplete')
    audit_routes(client, audit, live, configs, args.max_foreign_targets)
    for account in live:
        for route, data in account['geometry'].items():
            if data is not None:
                audit_geometry(audit, account, route, data, args, obstacles, covered)
    counts = collections.Counter(check['status'] for check in audit.checks)
    status = 'fail' if counts['fail'] else 'incomplete' if counts['incomplete'] else 'pass'
    report = {
        'schema_version': 1, 'generated_at': datetime.datetime.now(datetime.timezone.utc).isoformat(),
        'status': status, 'summary': dict(counts), 'bbox': args.bbox,
        'routes_expected': list(ROUTES), 'accounts': audit.accounts,
        'foreign_target_limit': args.max_foreign_targets,
        'geometry_policy': {'min_multi_vertex_ratio': args.min_multi_vertex_ratio,
                            'max_hop_m': args.max_hop_m, 'join_tolerance_m': args.join_tolerance_m,
                            'intersection_includes_boundary': True,
                            'obstacle_coverage_declaration': coverage,
                            'obstacle_polygon_counts': {k: len(v.polygons) if v else None
                                                        for k, v in obstacles.items()}},
        'checks': audit.checks, 'geometry': audit.geometry,
    }
    text = json.dumps(report, ensure_ascii=False, indent=2, allow_nan=False) + '\n'
    try:
        if args.output == '-':
            sys.stdout.write(text)
        else:
            # 独占创建，防止覆盖凭据/底图/已有报告等输入文件。
            with open(args.output, 'x', encoding='utf-8') as stream:
                stream.write(text)
    except OSError:
        print('报告写入失败：输出路径必须可写且不能已存在。', file=sys.stderr)
        return 2
    return 0 if status == 'pass' else 1


if __name__ == '__main__':
    sys.exit(main())
