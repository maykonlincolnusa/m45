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

const cfg = loadConfig({
  WEB_ORIGIN: WEB, PUBLIC_URL: 'http://localhost:4000', OIDC_ISSUER: 'http://idp.test/realms/torre',
  OIDC_CLIENT_ID: 'torre-bff', OIDC_CLIENT_SECRET: 'x', SESSION_SECRET: 'k'.repeat(40), COOKIE_SECURE: 'false',
  TELEMETRY_URL: 'http://telemetry', INVENTORY_URL: 'http://inventory', ORDERS_URL: 'http://orders', AUDIT_URL: 'http://audit',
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
  };
  const upstream: Upstream = {
    request: async (_base, path, init): Promise<UpstreamResult> => {
      calls.push({ path, body: init.body, token: init.token });
      if (path === `/holds/${HOLD}`) return { status: 200, body: { hold: { id: HOLD, excursionId: EXCURSION } } };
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
