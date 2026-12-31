// Unit tests of the BFF with fakes for the identity provider, Kafka and the internal services.
// The real login, services and Kafka are covered by tests/acceptance and tests/security.

import assert from 'node:assert/strict';
import { test } from 'node:test';
import { buildApp } from '../src/app.ts';
import { loadConfig } from '../src/config.ts';
import type { AuditPublisher, Envelope, LiveSource, UserAction } from '../src/kafka.ts';
import { LiveHub } from '../src/live.ts';
import type { Oidc, Tokens } from '../src/oidc.ts';
import { safeReturnTo, Sealer, type Role } from '../src/session.ts';
import type { Upstream, UpstreamResult } from '../src/upstream.ts';

const WEB = 'http://localhost:3000';
const HOLD = '3e8b5c3a-0e4f-4071-9c32-333333333301';
const EXCURSION = '7d9e2c1a-3b4f-4a6e-9c2d-1e5f8a7b6c01';
const VISIT = '1b6f0c2d-5a4e-4d3c-8b2a-222222222201';
const SUGGESTION = '2c7a1d3e-6b5f-4e4d-9c3b-444444444401';
const OCCURRENCE = '4d8b2e4f-7c6a-4f5e-8d4c-555555555501';

const cfg = loadConfig({
  WEB_ORIGIN: WEB, PUBLIC_URL: 'http://localhost:4000', OIDC_ISSUER: 'http://idp.test/realms/torre',
  OIDC_CLIENT_ID: 'torre-bff', OIDC_CLIENT_SECRET: 'x', SESSION_SECRET: 'k'.repeat(40), COOKIE_SECURE: 'false',
  TELEMETRY_URL: 'http://telemetry', INVENTORY_URL: 'http://inventory', ORDERS_URL: 'http://orders', YARD_URL: 'http://yard', ALERTS_URL: 'http://alerts', AUDIT_URL: 'http://audit',
  SIMULATOR_URL: 'http://simulator', SIMULATOR_CONTROL_SECRET: 's', KAFKA_BROKERS: 'kafka:9092', LOG_LEVEL: 'silent',
});

async function setup(roles: Role[]) {
  const published: Envelope<UserAction>[] = [];
  const calls: { path: string; body?: unknown; token?: string | undefined }[] = [];
  const now = Math.floor(Date.now() / 1000);
  const tokens: Tokens = { accessToken: `at-${roles.join('-')}`, accessExp: now + 300, refreshToken: 'rt', refreshExp: now + 1800, sub: 'u-1', name: 'pessoa.demo', roles };
  const oidc: Oidc = {
    ready: () => true,
    authorizationUrl: async (state) => `http://idp.test/auth?state=${state}`,
    callback: async () => tokens,
    refresh: async () => tokens,
    logoutUrl: () => 'http://idp.test/logout',
    revoke: async () => undefined,
    serviceToken: async () => 'svc-viewer',
  };
  const upstream: Upstream = {
    request: async (_base, path, init): Promise<UpstreamResult> => {
      calls.push({ path, body: init.body, token: init.token });
      if (path === `/holds/${HOLD}`) return { status: 200, body: { hold: { id: HOLD, excursionId: EXCURSION } } };
      if (path === '/visits' || /^\/(visits|suggestions)\/.+\/(call|step|decision)$/.test(path)) {
        return { status: 200, body: { visit: { visitId: VISIT, visitCode: 'VIS-000042', vehicleCode: 'CAM-107', dockCode: 'DOCA-02' } } };
      }
      if (path.startsWith(`/occurrences/${OCCURRENCE}/`)) {
        return { status: 200, body: { occurrence: { occurrenceId: OCCURRENCE, code: 'OC-000007', label: 'CAM-107', correlationId: VISIT } } };
      }
      return { status: 200, body: { ok: true } };
    },
  };
  const audit: AuditPublisher = { publish: async (e) => void published.push(e), healthy: () => true, close: async () => undefined };
  const live: LiveSource = { start: async () => undefined, healthy: () => true, close: async () => undefined };
  return { app: await buildApp({ cfg, oidc, upstream, audit, live, hub: new LiveHub() }), published, calls };
}

async function login(app: Awaited<ReturnType<typeof setup>>['app'], returnTo = '/quarentena') {
  const start = await app.inject({ method: 'GET', url: `/auth/login?returnTo=${encodeURIComponent(returnTo)}` });
  assert.equal(start.statusCode, 302);
  const loginCookie = start.cookies.find((c) => c.name === 'torre_login');
  assert.ok(loginCookie);
  const state = new URL(String(start.headers.location)).searchParams.get('state');
  const back = await app.inject({ method: 'GET', url: `/auth/callback?code=c&state=${state}`, cookies: { torre_login: loginCookie.value } });
  const session = back.cookies.find((c) => c.name === 'torre_session');
  assert.ok(session, 'sem cookie de sessão');
  const me = await app.inject({ method: 'GET', url: '/auth/me', cookies: { torre_session: session.value } });
  return { cookie: session, back, csrf: me.json().csrfToken as string, me: me.json() };
}

function post(app: Awaited<ReturnType<typeof setup>>['app'], url: string, cookie: string, csrf: string, payload: object) {
  return app.inject({ method: 'POST', url, payload, cookies: { torre_session: cookie }, headers: { origin: WEB, 'x-csrf-token': csrf } });
}

test('sessão: cookie HttpOnly e SameSite=Strict, sem token visível; cookie alterado ou de outra chave vale 401', async () => {
  const { app } = await setup(['quality']);
  const { cookie, back, me } = await login(app);
  assert.equal(cookie.httpOnly, true);
  assert.equal(cookie.sameSite, 'Strict');
  assert.ok(!cookie.value.includes('at-quality'));
  assert.equal(back.headers.location, `${WEB}/quarentena`);
  assert.deepEqual(me.user, { name: 'pessoa.demo', roles: ['quality'] });
  const flipped = cookie.value.slice(0, 10) + (cookie.value[10] === 'A' ? 'B' : 'A') + cookie.value.slice(11);
  assert.equal((await app.inject({ method: 'GET', url: '/api/zones', cookies: { torre_session: flipped } })).statusCode, 401);
  const other = new Sealer('outra-chave-com-mais-de-32-caracteres!!', 'torre session cookie v1').seal({ v: 1 });
  assert.equal((await app.inject({ method: 'GET', url: '/api/zones', cookies: { torre_session: other } })).statusCode, 401);
});

test('sem sessão, toda rota /api responde 401, inclusive inexistentes e o SSE', async () => {
  const { app } = await setup(['manager']);
  for (const url of ['/api/zones', '/api/events', '/api/audit/entries', '/api/nao-existe']) {
    assert.equal((await app.inject({ method: 'GET', url })).statusCode, 401, url);
  }
});

test('login com estado ausente não cria sessão; returnTo externo vira "/"', async () => {
  const { app } = await setup(['manager']);
  const r = await app.inject({ method: 'GET', url: '/auth/callback?code=c&state=x' });
  assert.equal(r.headers.location, `${WEB}/?login=expirado`);
  assert.equal(r.cookies.find((c) => c.name === 'torre_session'), undefined);
  for (const evil of ['https://evil.example', '//evil.example', '/\\evil.example', 'javascript:alert(1)', '/a\r\nSet-Cookie: x=y']) {
    assert.equal(safeReturnTo(evil), '/', evil);
  }
  assert.equal(safeReturnTo('/pedidos?status=BLOCKED'), '/pedidos?status=BLOCKED');
});

test('POST exige a origem do painel e o token antifalsificação', async () => {
  const { app } = await setup(['quality']);
  const { cookie, csrf } = await login(app);
  const url = `/api/holds/${HOLD}/decision`;
  const payload = { decision: 'RELEASED', justification: 'Temperatura voltou e o laudo está ok.' };
  const send = (headers: Record<string, string>) => app.inject({ method: 'POST', url, payload, cookies: { torre_session: cookie.value }, headers });
  assert.equal((await send({})).statusCode, 403);
  assert.equal((await send({ origin: 'https://evil.example', 'x-csrf-token': csrf })).statusCode, 403);
  assert.equal((await send({ origin: WEB })).statusCode, 403);
  assert.equal((await send({ origin: WEB, 'x-csrf-token': (csrf[0] === 'x' ? 'y' : 'x') + csrf.slice(1) })).statusCode, 403);
  assert.equal((await send({ origin: WEB, 'x-csrf-token': csrf })).statusCode, 200);
});

test('decisão da qualidade: token do próprio usuário e registro na trilha com a excursão', async () => {
  const { app, published, calls } = await setup(['quality']);
  const { cookie, csrf } = await login(app);
  const r = await post(app, `/api/holds/${HOLD}/decision`, cookie.value, csrf, { decision: 'REJECTED', justification: '  Lote 40 min acima de 8 °C.  ' });
  assert.equal(r.statusCode, 200);
  const call = calls.find((c) => c.path.endsWith('/decision'));
  assert.deepEqual(call?.body, { decision: 'REJECTED', justification: 'Lote 40 min acima de 8 °C.' });
  assert.equal(call?.token, 'at-quality');
  const ev = published.at(-1);
  assert.equal(ev?.type, 'torre.audit.user.action.v1');
  assert.equal(ev?.correlationid, EXCURSION);
  assert.equal(ev?.subject, HOLD);
  assert.equal(ev?.data.action, 'quarantine.reject');
  assert.equal(ev?.data.outcome, 'ALLOWED');
});

test('perfil errado: 403 no servidor, sem chamar o serviço, e tentativa negada na trilha', async () => {
  const { app, published, calls } = await setup(['operator']);
  const { cookie, csrf } = await login(app);
  const r = await post(app, `/api/holds/${HOLD}/decision`, cookie.value, csrf, { decision: 'RELEASED', justification: 'Quero liberar este lote agora.' });
  assert.equal(r.statusCode, 403);
  assert.ok(!calls.some((c) => c.path.endsWith('/decision')));
  assert.equal(published.at(-1)?.data.outcome, 'DENIED');
  assert.equal((await post(app, '/api/audit/verify', cookie.value, csrf, {})).statusCode, 403);
  assert.equal((await post(app, '/api/simulator/commands', cookie.value, csrf, { command: 'normal' })).statusCode, 403);
  assert.equal((await app.inject({ method: 'GET', url: '/api/audit/entries', cookies: { torre_session: cookie.value } })).statusCode, 403);
});

test('simulador: alvo de zona ou de sensor; qualquer outra coisa é recusada', async () => {
  const { app, calls } = await setup(['manager']);
  const { cookie, csrf } = await login(app);
  for (const target of ['CF-01', 'cf01-s1']) {
    const r = await post(app, '/api/simulator/commands', cookie.value, csrf, { command: 'sensor-offline', target });
    assert.equal(r.statusCode, 200, target);
    assert.deepEqual(calls.at(-1)?.body, { command: 'sensor-offline', target });
  }
  for (const target of ['cf01-s1;rm', 'CF 01', '../x', 'a'.repeat(40)]) {
    assert.equal((await post(app, '/api/simulator/commands', cookie.value, csrf, { command: 'door-open', target })).statusCode, 400, target);
  }
});

test('liberação sem justificativa válida é recusada e registrada como falha', async () => {
  const { app, published, calls } = await setup(['quality']);
  const { cookie, csrf } = await login(app);
  for (const payload of [{ decision: 'RELEASED' }, { decision: 'RELEASED', justification: '  curta ' },
    { decision: 'RELEASED', justification: 'texto válido\u001b[2J escape' }, { decision: 'TALVEZ', justification: 'Justificativa longa o bastante.' },
    { decision: 'RELEASED', justification: 'Justificativa longa o bastante.', extra: 1 }]) {
    const r = await post(app, `/api/holds/${HOLD}/decision`, cookie.value, csrf, payload);
    assert.equal(r.statusCode, 400, JSON.stringify(payload));
    assert.equal(published.at(-1)?.data.outcome, 'FAILED');
  }
  assert.ok(!calls.some((c) => c.path.endsWith('/decision')));
});

test('pátio: a decisão vai com o token da pessoa e fica na linha do tempo da permanência', async () => {
  const { app, published, calls } = await setup(['operator']);
  const { cookie, csrf } = await login(app);
  const send = (url: string, payload: object) => post(app, url, cookie.value, csrf, payload);
  const cases: [string, object, string, object, string, { kind: string; id: string }][] = [
    [`/api/yard/suggestions/${SUGGESTION}/decision`, { decision: 'APPROVED' }, `/suggestions/${SUGGESTION}/decision`,
      { decision: 'APPROVED', justification: '' }, 'dock.approve', { kind: 'SUGGESTION', id: SUGGESTION }],
    [`/api/yard/suggestions/${SUGGESTION}/decision`, { decision: 'REFUSED', justification: ' Equipe da doca no intervalo. ' }, `/suggestions/${SUGGESTION}/decision`,
      { decision: 'REFUSED', justification: 'Equipe da doca no intervalo.' }, 'dock.refuse', { kind: 'SUGGESTION', id: SUGGESTION }],
    [`/api/yard/visits/${VISIT}/call`, { dockCode: 'DOCA-02' }, `/visits/${VISIT}/call`,
      { dockCode: 'DOCA-02', justification: '' }, 'dock.call', { kind: 'VISIT', id: VISIT }],
    [`/api/yard/visits/${VISIT}/step`, { step: 'RELEASED', justification: 'Leitor da doca sem sinal.' }, `/visits/${VISIT}/step`,
      { step: 'RELEASED', dockCode: '', justification: 'Leitor da doca sem sinal.' }, 'visit.step', { kind: 'VISIT', id: VISIT }],
  ];
  for (const [url, payload, path, sent, action, target] of cases) {
    const r = await send(url, payload);
    assert.equal(r.statusCode, 200, `${url}: ${r.body}`);
    assert.deepEqual([calls.at(-1)?.path, calls.at(-1)?.body, calls.at(-1)?.token], [path, sent, 'at-operator']);
    const ev = published.at(-1);
    assert.deepEqual([ev?.data.action, ev?.data.outcome, ev?.data.target, ev?.correlationid], [action, 'ALLOWED', target, VISIT]);
    assert.equal(ev?.data.reason, 'VIS-000042 · CAM-107 · DOCA-02');
  }
});

test('pátio: chegada registrada à mão; placa e campo a mais não entram', async () => {
  const { app, published, calls } = await setup(['operator']);
  const { cookie, csrf } = await login(app);
  const good = {
    vehicleCode: 'CAM-107', vehicleType: 'CARRETA', capacityKg: 30000, refrigerated: false, operation: 'UNLOAD',
    carrierCode: 'TRN-01', ownerId: 'DEP-ALFA', orderNumber: '', justification: 'Leitor da portaria sem sinal.',
  };
  assert.equal((await post(app, '/api/yard/visits', cookie.value, csrf, good)).statusCode, 200);
  assert.deepEqual(calls.at(-1), { path: '/visits', body: good, token: 'at-operator' });
  assert.deepEqual([published.at(-1)?.data.action, published.at(-1)?.subject, published.at(-1)?.correlationid], ['visit.checkin', 'CAM-107', VISIT]);
  const before = calls.length;
  for (const bad of [{ vehicleCode: 'ABC1D23' }, { capacityKg: '30000' }, { capacityKg: 499 }, { refrigerated: 'não' }, { operation: 'PASSEIO' },
    { orderNumber: 'PED-1; DROP TABLE' }, { justification: '' }, { driver: 'Nome de Pessoa' }]) {
    const r = await post(app, '/api/yard/visits', cookie.value, csrf, { ...good, ...bad });
    assert.equal(r.statusCode, 400, JSON.stringify(bad));
    assert.equal(published.at(-1)?.data.outcome, 'FAILED');
  }
  assert.equal(calls.length, before, 'nada inválido chega ao serviço');
});

test('pátio: a qualidade só lê; bloquear doca é da gestão; toda negativa fica na trilha', async () => {
  const quality = await setup(['quality']);
  const q = await login(quality.app);
  for (const url of ['/api/yard', '/api/yard/visits?status=DEPARTED&limit=10', `/api/yard/visits/${VISIT}`, '/api/yard/report?hours=24']) {
    assert.equal((await quality.app.inject({ method: 'GET', url, cookies: { torre_session: q.cookie.value } })).statusCode, 200, url);
  }
  assert.deepEqual(quality.calls.map((c) => c.path), ['/yard', '/visits?status=DEPARTED&limit=10', `/visits/${VISIT}`, '/report?hours=24']);
  const read = quality.calls.length;
  for (const [url, payload] of [[`/api/yard/visits/${VISIT}/call`, { dockCode: 'DOCA-02' }], ['/api/yard/visits', {}],
    [`/api/yard/suggestions/${SUGGESTION}/decision`, { decision: 'APPROVED' }], ['/api/yard/docks/DOCA-02/status', { status: 'BLOCKED' }]] as const) {
    assert.equal((await post(quality.app, url, q.cookie.value, q.csrf, payload)).statusCode, 403, url);
    assert.equal(quality.published.at(-1)?.data.outcome, 'DENIED');
  }
  assert.equal(quality.calls.length, read, 'tentativa negada não chega ao serviço');

  const block = { status: 'BLOCKED', justification: 'Niveladora em manutenção.' };
  const operator = await setup(['operator']);
  const o = await login(operator.app);
  assert.equal((await post(operator.app, '/api/yard/docks/DOCA-02/status', o.cookie.value, o.csrf, block)).statusCode, 403);
  const manager = await setup(['manager']);
  const m = await login(manager.app);
  assert.equal((await post(manager.app, '/api/yard/docks/DOCA-02/status', m.cookie.value, m.csrf, block)).statusCode, 200);
  assert.deepEqual(manager.calls.at(-1)?.body, block);
  assert.deepEqual([manager.published.at(-1)?.data.action, manager.published.at(-1)?.data.target], ['dock.block', { kind: 'DOCK', id: 'DOCA-02' }]);
  for (const url of ['/api/yard/visits?status=TODOS', '/api/yard/visits?limit=5000', '/api/yard/report?hours=99999', '/api/yard?x=1']) {
    assert.equal((await manager.app.inject({ method: 'GET', url, cookies: { torre_session: m.cookie.value } })).statusCode, 400, url);
  }
});

test('ocorrências: assumir e encerrar vão com o token da pessoa e ficam na história certa', async () => {
  const { app, published, calls } = await setup(['operator']);
  const { cookie, csrf } = await login(app);
  const cases: [string, object, object, string][] = [
    ['acknowledge', {}, {}, 'alert.acknowledge'],
    ['close', { as: 'RESOLVED', justification: ' Mensagem conferida e reenviada. ' }, { as: 'RESOLVED', justification: 'Mensagem conferida e reenviada.' }, 'alert.close'],
  ];
  for (const [step, payload, sent, action] of cases) {
    const r = await post(app, `/api/alerts/occurrences/${OCCURRENCE}/${step}`, cookie.value, csrf, payload);
    assert.equal(r.statusCode, 200, r.body);
    assert.deepEqual(calls.at(-1), { path: `/occurrences/${OCCURRENCE}/${step}`, body: sent, token: 'at-operator' });
    const ev = published.at(-1);
    assert.deepEqual([ev?.data.action, ev?.data.outcome, ev?.data.target, ev?.correlationid, ev?.data.reason],
      [action, 'ALLOWED', { kind: 'OCCURRENCE', id: OCCURRENCE }, VISIT, 'OC-000007 · CAM-107']);
  }
  const before = calls.length;
  for (const [step, bad] of [['acknowledge', { user: 'outra pessoa' }], ['close', {}], ['close', { as: 'RESOLVED', justification: 'curta' }],
    ['close', { as: 'APAGAR', justification: 'Justificativa longa o bastante.' }]] as const) {
    assert.equal((await post(app, `/api/alerts/occurrences/${OCCURRENCE}/${step}`, cookie.value, csrf, bad)).statusCode, 400, JSON.stringify(bad));
    assert.equal(published.at(-1)?.data.outcome, 'FAILED');
  }
  assert.equal(calls.length, before, 'nada inválido chega ao serviço');
  for (const url of ['/api/alerts/board', '/api/alerts/occurrences', `/api/alerts/occurrences/${OCCURRENCE}`, '/api/alerts/report?hours=24']) {
    assert.equal((await app.inject({ method: 'GET', url, cookies: { torre_session: cookie.value } })).statusCode, 200, url);
  }
  assert.equal((await app.inject({ method: 'GET', url: '/api/alerts/report?hours=99999', cookies: { torre_session: cookie.value } })).statusCode, 400);
});

test('parâmetros fora do padrão não chegam aos serviços', async () => {
  const { app, calls } = await setup(['manager']);
  const { cookie } = await login(app);
  const before = calls.length;
  for (const url of ['/api/lots?q=%1b%5b2J', '/api/lots?outro=1', '/api/holds?status=TODOS', '/api/orders/1%20OR%201=1',
    '/api/zones/cf-01;drop/readings', '/api/audit/entries?limit=100000', '/api/excursions?zone=../../etc']) {
    assert.equal((await app.inject({ method: 'GET', url, cookies: { torre_session: cookie.value } })).statusCode, 400, url);
  }
  assert.equal(calls.length, before);
  const ok = await app.inject({ method: 'GET', url: '/api/lots?q=AM-GAST&zone=CF-01', cookies: { torre_session: cookie.value } });
  assert.equal(ok.statusCode, 200);
  assert.equal(calls.at(-1)?.path, '/lots?q=AM-GAST&zone=CF-01');
});

test('CORS só para o painel; cabeçalhos de segurança; nada revela o software', async () => {
  const { app } = await setup(['manager']);
  const good = await app.inject({ method: 'GET', url: '/health/live', headers: { origin: WEB } });
  assert.equal(good.headers['access-control-allow-origin'], WEB);
  const evil = await app.inject({ method: 'GET', url: '/health/live', headers: { origin: 'https://evil.example' } });
  assert.equal(evil.headers['access-control-allow-origin'], undefined);
  for (const h of ['content-security-policy', 'x-content-type-options', 'x-frame-options', 'referrer-policy', 'cache-control']) {
    assert.ok(good.headers[h], h);
  }
  assert.equal(good.headers['server'], undefined);
  assert.equal(good.headers['x-powered-by'], undefined);
});

test('limites de requisição: login 20/min, ações 60/min, leitura 600/min', async () => {
  const { app } = await setup(['quality']);
  const { cookie, csrf } = await login(app);
  const read = await app.inject({ method: 'GET', url: '/api/zones', cookies: { torre_session: cookie.value } });
  assert.equal(read.headers['x-ratelimit-limit'], '600');
  const act = await post(app, `/api/holds/${HOLD}/decision`, cookie.value, csrf, { decision: 'RELEASED', justification: 'Laudo conferido e aprovado.' });
  assert.equal(act.headers['x-ratelimit-limit'], '60');
  const codes = [];
  for (let i = 0; i < 25; i++) codes.push((await app.inject({ method: 'GET', url: '/auth/login' })).statusCode);
  assert.ok(codes.includes(429), codes.join(','));
});

// ------------------------------------------------------------------ TV mode

const SENSOR_UUID = '9b2f7c1e-4d3a-4b5c-8e6f-7a8b9c0d1e2f';
const SERVICE_ANSWERS: Record<string, unknown> = {
  '/zones': {
    at: '2026-12-23T12:00:00Z',
    zones: [
      {
        code: 'CF-01', name: 'Câmara fria 01', status: 'EXCURSION',
        profile: { name: 'farma-2-8', minC: 2, maxC: 8, maxOutOfRangeSeconds: 30, noSignalAfterSeconds: 60 },
        sensors: [
          { sensorId: 'cf01-s1', status: 'OK', celsius: 9.4, sensorTime: '2026-12-23T12:00:00Z', calibrationExpired: false },
          { sensorId: 'cf01-s2', status: 'OK', celsius: 9.8, sensorTime: '2026-12-23T12:00:00Z', calibrationExpired: false },
        ],
        openExcursion: { excursionId: EXCURSION, zoneCode: 'CF-01', firstOutOfRangeAt: '2026-12-23T11:58:00Z', peakC: 10.2, sensorIds: ['cf01-s1', SENSOR_UUID] },
        divergence: { active: false, deltaC: 0.4, limitC: 1.5 },
      },
      {
        code: 'SECA', name: 'Área seca', status: 'NO_SIGNAL', profile: { minC: 15, maxC: 30 },
        sensors: [{ sensorId: 'seca-s1', status: 'NO_SIGNAL', celsius: null }, { sensorId: 'seca-s2', status: 'NO_SIGNAL', celsius: null }],
        openExcursion: null, divergence: { active: false, deltaC: null, limitC: 2 },
      },
      { code: "<script>alert('x')</script>", name: 'zona inválida', status: 'NORMAL', sensors: [] },
    ],
  },
  '/holds?status=OPEN': {
    holds: [1, 2, 3].map((i) => ({
      holdId: `3e8b5c3a-0e4f-4071-9c32-33333333330${i}`, excursionId: EXCURSION, zoneCode: 'CF-01', lotNumber: `LOTE-SIGILO-${i}`,
      ownerName: 'Depositante Sigiloso', positionCode: 'CF01-A-01', quantity: 10, status: 'OPEN', decision: null,
    })),
  },
  '/yard': {
    totals: { inYard: 7, waiting: 4, atRisk: 2, exceeded: 1, cargoHeld: 1, freeDocks: 1, docks: 3, excessCents: 30000, fromArrivalCents: 67500, centsPerHour: 7500 },
    visits: [{ visitId: VISIT, vehicleCode: 'CAM-SIGILO', carrierName: 'Transportadora Sigilosa', excessCents: 30000 }],
    docks: [{ code: 'DOCA-SIGILO', status: 'BLOCKED', reason: 'Motivo sigiloso' }], suggestions: [],
  },
  '/board': {
    totals: { open: 9, critical: 2, attention: 5, notice: 2, unassigned: 4, escalated: 1, lossCents: 41700, centsPerHour: 8900 },
    occurrences: [{ occurrenceId: OCCURRENCE, code: 'OC-SIGILO', label: 'CAM-SIGILO', assigneeName: 'Pessoa Sigilosa' }],
  },
  '/orders?status=BLOCKED': {
    orders: [{ orderId: 'aa8b5c3a-0e4f-4071-9c32-333333333301', orderNumber: 'PED-SIGILO-1', status: 'BLOCKED', city: 'Cidade Sigilosa', lines: [] }],
  },
};

async function setupTv(answer: (path: string) => UpstreamResult = (path) => ({ status: 200, body: SERVICE_ANSWERS[path] })) {
  const tvCfg = { ...cfg, tvMode: true };
  const calls: { path: string; token?: string | undefined }[] = [];
  let serviceTokens = 0;
  const oidc: Oidc = {
    ready: () => true,
    authorizationUrl: async () => 'http://idp.test/auth',
    callback: async () => { throw new Error('não usado'); },
    refresh: async () => { throw new Error('não usado'); },
    logoutUrl: () => undefined,
    revoke: async () => undefined,
    serviceToken: async () => { serviceTokens++; return 'svc-viewer'; },
  };
  const upstream: Upstream = {
    request: async (_base, path, init) => {
      calls.push({ path, token: init.token });
      return answer(path);
    },
  };
  const audit: AuditPublisher = { publish: async () => undefined, healthy: () => true, close: async () => undefined };
  const live: LiveSource = { start: async () => undefined, healthy: () => true, close: async () => undefined };
  const app = await buildApp({ cfg: tvCfg, oidc, upstream, audit, live, hub: new LiveHub() });
  return { app, calls, serviceTokens: () => serviceTokens };
}

test('modo TV desligado (padrão): /tv/snapshot não existe', async () => {
  const { app } = await setup(['manager']);
  const r = await app.inject({ method: 'GET', url: '/tv/snapshot' });
  assert.equal(r.statusCode, 404);
});

test('modo TV: sem login, só zonas, temperaturas, status e contadores; nada de pessoa, lote, pedido ou id', async () => {
  const { app, calls } = await setupTv();
  const r = await app.inject({ method: 'GET', url: '/tv/snapshot', headers: { origin: WEB } });
  assert.equal(r.statusCode, 200);
  assert.equal(r.headers['set-cookie'], undefined);
  assert.equal(r.headers['cache-control'], 'no-store');
  assert.equal(r.headers['access-control-allow-origin'], WEB);
  const snap = r.json();
  assert.deepEqual(Object.keys(snap).sort(), ['alerts', 'at', 'listCap', 'totals', 'yard', 'zones']);
  assert.deepEqual(snap.yard, { inYard: 7, waiting: 4, atRisk: 2, exceeded: 1, freeDocks: 1, docks: 3 }, 'contadores, sem valor em dinheiro');
  assert.deepEqual(snap.alerts, { open: 9, critical: 2, unassigned: 4 }, 'contadores, sem valor nem quem assumiu');
  assert.deepEqual(snap.totals, { openExcursions: 1, quarantinedLots: 3, blockedOrders: 1, sensorsWithoutSignal: 2 });
  assert.equal(snap.zones.length, 2, 'zona com código inválido fica de fora');
  const [cf01, seca] = snap.zones;
  assert.deepEqual(Object.keys(cf01).sort(), ['code', 'excursion', 'maxC', 'minC', 'name', 'quarantinedLots', 'sensors', 'status', 'temperatureC']);
  assert.deepEqual(cf01, {
    code: 'CF-01', name: 'Câmara fria 01', status: 'EXCURSION', temperatureC: 9.6, minC: 2, maxC: 8,
    excursion: { since: '2026-12-23T11:58:00.000Z', peakC: 10.2 }, sensors: { ok: 2, noSignal: 0 }, quarantinedLots: 3,
  });
  assert.equal(seca.temperatureC, null, 'sem sinal não há temperatura');
  assert.deepEqual(seca.sensors, { ok: 0, noSignal: 2 });
  for (const secret of [EXCURSION, SENSOR_UUID, 'cf01-s1', 'LOTE-SIGILO', 'Depositante', 'PED-SIGILO', 'Cidade Sigilosa', 'CF01-A-01', 'script', 'farma-2-8',
    VISIT, 'CAM-SIGILO', 'Sigilosa', 'DOCA-SIGILO', 'sigiloso', '30000', '67500', OCCURRENCE, 'OC-SIGILO', '41700', '8900']) {
    assert.ok(!r.body.includes(secret), `vazou ${secret}`);
  }
  assert.deepEqual(calls.map((c) => c.path).sort(), ['/board', '/holds?status=OPEN', '/orders?status=BLOCKED', '/yard', '/zones']);
  assert.ok(calls.every((c) => c.token === 'svc-viewer'), 'só o token da conta de serviço');
});

test('modo TV: parâmetro recusado, cache de 3 s para todas as telas, limite de 120/min', async () => {
  const { app, calls, serviceTokens } = await setupTv();
  assert.equal((await app.inject({ method: 'GET', url: '/tv/snapshot?zone=CF-01' })).statusCode, 400);
  assert.equal((await app.inject({ method: 'GET', url: '/tv/snapshot?a' })).statusCode, 400);
  const codes: number[] = [];
  for (let i = 0; i < 125; i++) codes.push((await app.inject({ method: 'GET', url: '/tv/snapshot' })).statusCode);
  assert.equal(codes.filter((c) => c === 200).length, 118, codes.join(','));
  assert.ok(codes.slice(118).every((c) => c === 429), codes.join(','));
  assert.equal(calls.length, 5, 'uma leitura por serviço dentro de 3 s, para quantas telas houver');
  assert.equal(serviceTokens(), 1);
});

test('modo TV: falha de um serviço vira 503 sem detalhe interno', async () => {
  const { app } = await setupTv((path) => (path === '/zones' ? { status: 502, body: { error: 'serviço indisponível' } } : { status: 200, body: SERVICE_ANSWERS[path] }));
  const r = await app.inject({ method: 'GET', url: '/tv/snapshot' });
  assert.equal(r.statusCode, 503);
  assert.deepEqual(r.json(), { error: 'dados indisponíveis no momento' });
});

test('modo TV: pátio e central fora do ar não escondem as câmaras', async () => {
  const { app } = await setupTv((path) => (path === '/yard' || path === '/board' ? { status: 502, body: { error: 'serviço indisponível' } } : { status: 200, body: SERVICE_ANSWERS[path] }));
  const r = await app.inject({ method: 'GET', url: '/tv/snapshot' });
  assert.equal(r.statusCode, 200);
  assert.equal(r.json().yard, null);
  assert.equal(r.json().alerts, null, 'sem resposta é desconhecido, não zero');
  assert.equal(r.json().zones.length, 2);
});
