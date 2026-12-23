// The panel's API: OIDC login, encrypted session cookie, profiles checked on the server, every human action
// published to the audit trail, live events by SSE. Built by buildApp so tests can run it with fakes.

import { randomUUID } from 'node:crypto';
import Fastify, { type FastifyInstance, type FastifyReply, type FastifyRequest } from 'fastify';
import cookie from '@fastify/cookie';
import cors from '@fastify/cors';
import rateLimit from '@fastify/rate-limit';
import { bindSession, sessionOf, type Deps } from './context.ts';
import { HEARTBEAT_MS, type Subscriber } from './live.ts';
import { registerApi } from './routes.ts';
import { registerTv } from './tv.ts';
import {
  isLoginState,
  isSession,
  MAX_COOKIE_VALUE,
  randomToken,
  safeReturnTo,
  sameSecret,
  Sealer,
  type LoginState,
  type Session,
} from './session.ts';

export type { Deps } from './context.ts';

const SECURITY_HEADERS: Record<string, string> = {
  'content-security-policy': "default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'",
  'x-content-type-options': 'nosniff',
  'x-frame-options': 'DENY',
  'referrer-policy': 'no-referrer',
  'cross-origin-resource-policy': 'same-site',
  'cross-origin-opener-policy': 'same-origin',
  'permissions-policy': 'camera=(), microphone=(), geolocation=(), payment=()',
  'cache-control': 'no-store',
};

export async function buildApp(deps: Deps): Promise<FastifyInstance> {
  const { cfg, oidc, hub } = deps;
  const sessionSealer = new Sealer(cfg.sessionSecret, 'torre session cookie v1');
  const loginSealer = new Sealer(cfg.sessionSecret, 'torre login cookie v1');
  const sessionCookie = cfg.cookieSecure ? '__Host-torre_session' : 'torre_session';
  const loginCookie = cfg.cookieSecure ? '__Host-torre_login' : 'torre_login';

  const app = Fastify({
    logger: {
      level: cfg.logLevel,
      // Path only: query strings can carry the authorization code (callback) or what a person searched.
      serializers: {
        req: (req: { method: string; url: string; id: string }) => ({ method: req.method, path: req.url.split('?')[0], id: req.id }),
      },
      redact: ['req.headers.authorization', 'req.headers.cookie', 'res.headers["set-cookie"]'],
    },
    genReqId: () => randomUUID(),
    requestIdHeader: false,
    trustProxy: cfg.trustProxy,
    bodyLimit: 16 * 1024,
    requestTimeout: 30_000,
    return503OnClosing: true,
    routerOptions: { maxParamLength: 100 },
  });

  // Awaited: since Fastify 4 a route is set up when it is declared, so the plugins (above all the rate
  // limit, which hooks onRoute) must be loaded before the first route or that route goes without them.
  await app.register(cookie);
  await app.register(cors, {
    // Only the panel's origin gets CORS headers; any other origin gets none and the browser blocks it.
    origin: (origin, cb) => cb(null, origin === cfg.webOrigin),
    credentials: true,
    methods: ['GET', 'POST'],
    allowedHeaders: ['content-type', 'x-csrf-token'],
    maxAge: 600,
    strictPreflight: true,
  });
  await app.register(rateLimit, {
    global: true,
    max: 600,
    timeWindow: '1 minute',
    errorResponseBuilder: () => ({ statusCode: 429, error: 'muitas requisições; aguarde um pouco' }),
  });

  app.addHook('onSend', async (_req, reply, payload) => {
    for (const [k, v] of Object.entries(SECURITY_HEADERS)) {
      reply.header(k, v);
    }
    if (cfg.cookieSecure) {
      reply.header('strict-transport-security', 'max-age=31536000; includeSubDomains');
    }
    return payload;
  });

  app.setErrorHandler((err: Error & { statusCode?: number; code?: string }, req, reply) => {
    const status = err.statusCode ?? 500;
    if (status >= 500) {
      req.log.error({ err }, 'erro ao atender a requisição');
      return reply.code(500).send({ error: 'erro interno' });
    }
    const messages: Record<number, string> = {
      400: 'requisição inválida',
      401: 'entre para continuar',
      403: 'perfil sem permissão para esta ação',
      404: 'não encontrado',
      413: 'corpo grande demais',
      415: 'tipo de conteúdo não aceito; use application/json',
      429: 'muitas requisições; aguarde um pouco',
    };
    // Our own validation messages are safe to show; framework messages are replaced by a fixed text.
    const ours = err.name === 'Error' && err.code === undefined && typeof err.message === 'string' && err.message.length <= 200;
    const message = status === 400 && ours ? err.message : (messages[status] ?? 'requisição recusada');
    return reply.code(status).send({ error: message });
  });

  app.setNotFoundHandler((_req, reply) => reply.code(404).send({ error: 'não encontrado' }));

  // ------------------------------------------------------------------ session

  function cookieOptions(maxAgeSeconds: number, sameSite: 'strict' | 'lax', path: string) {
    return { httpOnly: true, secure: cfg.cookieSecure, sameSite, path, maxAge: Math.max(0, Math.floor(maxAgeSeconds)) };
  }

  function setSession(reply: FastifyReply, s: Session): void {
    const sealed = sessionSealer.seal(s);
    if (sealed.length > MAX_COOKIE_VALUE) {
      throw new Error(`sessão grande demais para um cookie (${sealed.length} bytes)`);
    }
    const now = Math.floor(Date.now() / 1000);
    const until = Math.min(s.refreshExp, s.startedAt + cfg.sessionMaxSeconds);
    reply.setCookie(sessionCookie, sealed, cookieOptions(until - now, 'strict', '/'));
  }

  function clearSession(reply: FastifyReply): void {
    reply.clearCookie(sessionCookie, { path: '/' });
  }

  /** Opens the session cookie and renews the access token when it is about to expire. */
  async function loadSession(req: FastifyRequest, reply: FastifyReply): Promise<Session | undefined> {
    const s = sessionSealer.open(req.cookies[sessionCookie]);
    if (!isSession(s)) {
      return undefined;
    }
    const now = Math.floor(Date.now() / 1000);
    if (now >= s.refreshExp || now >= s.startedAt + cfg.sessionMaxSeconds) {
      clearSession(reply);
      return undefined;
    }
    if (s.accessExp - now > 30) {
      return s;
    }
    try {
      const t = await oidc.refresh(s.refreshToken);
      const renewed: Session = { ...s, ...t, roles: t.roles, name: t.name };
      setSession(reply, renewed);
      return renewed;
    } catch (err) {
      req.log.info({ err: err instanceof Error ? err.message : 'erro' }, 'renovação do token recusada; nova entrada necessária');
      clearSession(reply);
      return undefined;
    }
  }

  /** State-changing requests: only from the panel's origin, with the session's anti-forgery token. */
  function checkOrigin(req: FastifyRequest, s: Session | undefined): string | undefined {
    if (req.headers.origin !== cfg.webOrigin) {
      return 'origem não permitida';
    }
    const token = req.headers['x-csrf-token'];
    if (!s || typeof token !== 'string' || !sameSecret(token, s.csrf)) {
      return 'token antifalsificação ausente ou inválido';
    }
    return undefined;
  }

  app.addHook('onRequest', async (req, reply) => {
    if (!req.url.startsWith('/api/') || req.method === 'OPTIONS') {
      return; // preflight requests are answered by the CORS plugin
    }
    const s = await loadSession(req, reply);
    if (!s) {
      return reply.code(401).send({ error: 'entre para continuar' });
    }
    if (s.roles.length === 0) {
      return reply.code(403).send({ error: 'usuário sem perfil na TORRE' });
    }
    if (req.method !== 'GET' && req.method !== 'HEAD' && req.method !== 'OPTIONS') {
      const problem = checkOrigin(req, s);
      if (problem) {
        req.log.warn({ problem }, 'requisição de mudança recusada');
        return reply.code(403).send({ error: problem });
      }
    }
    bindSession(req, s);
  });

  // ------------------------------------------------------------------ login

  const loginLimit = { config: { rateLimit: { max: 20, timeWindow: '1 minute' } } };

  app.get('/auth/login', loginLimit, async (req, reply) => {
    const returnTo = safeReturnTo((req.query as Record<string, unknown>)['returnTo']);
    const state: LoginState = {
      v: 1,
      state: randomToken(),
      nonce: randomToken(),
      verifier: randomToken(48),
      returnTo,
      exp: Math.floor(Date.now() / 1000) + 600,
    };
    let url: string;
    try {
      url = await oidc.authorizationUrl(state.state, state.nonce, state.verifier);
    } catch (err) {
      req.log.warn({ err: err instanceof Error ? err.message : 'erro' }, 'provedor de identidade indisponível');
      return reply.code(503).send({ error: 'login indisponível no momento; tente de novo em instantes' });
    }
    // Lax: the provider sends the browser back with a top-level navigation.
    reply.setCookie(loginCookie, loginSealer.seal(state), cookieOptions(600, 'lax', '/auth'));
    return reply.redirect(url, 302);
  });

  app.get('/auth/callback', loginLimit, async (req, reply) => {
    const back = (problem: string) => {
      reply.clearCookie(loginCookie, { path: '/auth' });
      return reply.redirect(`${cfg.webOrigin}/?login=${problem}`, 303);
    };
    const login = loginSealer.open(req.cookies[loginCookie]);
    if (!isLoginState(login) || login.exp < Math.floor(Date.now() / 1000)) {
      return back('expirado');
    }
    const q = req.query as Record<string, unknown>;
    if (typeof q['error'] === 'string') {
      return back('recusado');
    }
    try {
      const current = new URL(req.url, cfg.publicUrl);
      const t = await oidc.callback(current, login.state, login.nonce, login.verifier);
      if (t.roles.length === 0) {
        return back('sem-perfil');
      }
      const now = Math.floor(Date.now() / 1000);
      const s: Session = { v: 1, sid: randomToken(12), csrf: randomToken(), startedAt: now, ...t };
      setSession(reply, s);
      reply.clearCookie(loginCookie, { path: '/auth' });
      req.log.info({ sid: s.sid, roles: s.roles }, 'sessão iniciada');
      return reply.redirect(`${cfg.webOrigin}${login.returnTo}`, 303);
    } catch (err) {
      req.log.warn({ err: err instanceof Error ? err.message : 'erro' }, 'retorno do login recusado');
      return back('falhou');
    }
  });

  app.get('/auth/me', async (req, reply) => {
    const s = await loadSession(req, reply);
    if (!s) {
      return reply.code(401).send({ error: 'entre para continuar' });
    }
    return {
      user: { name: s.name, roles: s.roles },
      csrfToken: s.csrf,
      expiresAt: new Date(Math.min(s.refreshExp, s.startedAt + cfg.sessionMaxSeconds) * 1000).toISOString(),
    };
  });

  app.post('/auth/logout', async (req, reply) => {
    const s = await loadSession(req, reply);
    const problem = checkOrigin(req, s);
    if (problem) {
      return reply.code(403).send({ error: problem });
    }
    clearSession(reply);
    if (s) {
      await oidc.revoke(s.refreshToken).catch(() => undefined);
      req.log.info({ sid: s.sid }, 'sessão encerrada');
    }
    return { logoutUrl: oidc.logoutUrl() ?? `${cfg.webOrigin}/` };
  });

  // ------------------------------------------------------------------ live events (SSE)

  app.get('/api/events', async (req, reply) => {
    const s = sessionOf(req);
    if (!hub.canSubscribe(s.sid)) {
      return reply.code(429).send({ error: 'conexões ao vivo demais abertas nesta sessão' });
    }
    const headers: Record<string, string> = {
      ...SECURITY_HEADERS,
      'content-type': 'text/event-stream; charset=utf-8',
      connection: 'keep-alive',
      'x-accel-buffering': 'no',
    };
    if (req.headers.origin === cfg.webOrigin) {
      headers['access-control-allow-origin'] = cfg.webOrigin;
      headers['access-control-allow-credentials'] = 'true';
      headers['vary'] = 'Origin';
    }
    reply.hijack();
    const raw = reply.raw;
    raw.writeHead(200, headers);
    let closed = false;
    const write = (chunk: string) => {
      if (closed) {
        return;
      }
      if (raw.writableLength > 1024 * 1024) {
        // A client that does not read is dropped instead of growing the server's memory.
        end();
        return;
      }
      raw.write(chunk);
    };
    const sub: Subscriber = { sid: s.sid, roles: s.roles, send: write, end: () => end() };
    const heartbeat = setInterval(() => write(`event: heartbeat\ndata: {"at":"${new Date().toISOString()}"}\n\n`), HEARTBEAT_MS);
    const until = Math.min(s.refreshExp, s.startedAt + cfg.sessionMaxSeconds) * 1000 - Date.now();
    const expiry = setTimeout(() => {
      write('event: session-expired\ndata: {}\n\n');
      end();
    }, Math.max(1000, Math.min(until, 2_147_000_000)));
    function end() {
      if (closed) {
        return;
      }
      closed = true;
      clearInterval(heartbeat);
      clearTimeout(expiry);
      hub.unsubscribe(sub);
      raw.end();
    }
    raw.on('close', end);
    write(`retry: 3000\n\nevent: hello\ndata: ${JSON.stringify({ at: new Date().toISOString(), stream: hub.instance })}\n\n`);
    const lastId = req.headers['last-event-id'];
    for (const f of hub.subscribe(sub, typeof lastId === 'string' && lastId.length <= 64 ? lastId : undefined)) {
      write(f);
    }
  });

  // ------------------------------------------------------------------ API and health

  registerApi(app, deps);
  if (cfg.tvMode) {
    registerTv(app, deps);
  }

  // Probed every few seconds by the container runtime: only problems go to the log.
  const quiet = { logLevel: 'warn' as const };
  app.get('/health/live', quiet, async () => ({ status: 'UP' }));
  app.get('/health/ready', quiet, async (_req, reply) => {
    const checks = {
      oidc: oidc.ready() ? 'UP' : 'DOWN',
      kafkaProducer: deps.audit.healthy() ? 'UP' : 'DOWN',
      liveEvents: deps.live.healthy() ? 'UP' : 'DOWN',
    };
    const up = Object.values(checks).every((v) => v === 'UP');
    return reply.code(up ? 200 : 503).send({ status: up ? 'UP' : 'DOWN', checks });
  });

  app.addHook('onClose', async () => {
    hub.closeAll();
  });

  return app;
}
