// Routes of the panel. Reads go to fixed paths of the internal services with validated parameters.
// Actions check the profile here (the services check it again) and every attempt, allowed, denied or
// failed, is published to the audit trail with who, what, target and outcome.

import { randomUUID } from 'node:crypto';
import type { FastifyInstance, FastifyReply, FastifyRequest } from 'fastify';
import { sessionOf, type Deps } from './context.ts';
import { userActionEnvelope, type ActionName, type Outcome, type TargetKind } from './kafka.ts';
import type { Role, Session } from './session.ts';
import { body, justification, param, query, rules, type Rule } from './validate.ts';

const EVERYONE: Role[] = ['operator', 'quality', 'manager'];
const AUDITORS: Role[] = ['quality', 'manager'];
const OPERATIONS: Role[] = ['operator', 'manager'];
const QUALITY: Role[] = ['quality'];
const MANAGER: Role[] = ['manager'];

export const ORDER_ACTIONS = ['pick', 'ready', 'ship', 'reallocate', 'cancel'] as const;
export const SIMULATOR_COMMANDS = ['normal', 'cooling-failure', 'sensor-offline', 'sensor-drift', 'door-open'] as const;

const ROLE_NAMES: Record<Role, string> = { operator: 'operação', quality: 'qualidade', manager: 'gestão' };

function allowed(s: Session, roles: Role[]): boolean {
  return s.roles.some((r) => roles.includes(r));
}

function deny(reply: FastifyReply, roles: Role[]) {
  return reply.code(403).send({ error: `ação exclusiva do perfil ${roles.map((r) => ROLE_NAMES[r]).join(' ou ')}` });
}

interface ReadRoute {
  path: string;
  roles: Role[];
  service: keyof Deps['cfg']['upstream'];
  upstreamPath: (params: Record<string, string>) => string;
  params?: Record<string, Rule>;
  query?: Record<string, Rule>;
}

const READS: ReadRoute[] = [
  { path: '/api/zones', roles: EVERYONE, service: 'telemetry', upstreamPath: () => '/zones' },
  {
    path: '/api/zones/:code/readings', roles: EVERYONE, service: 'telemetry', params: { code: rules.code },
    upstreamPath: (p) => `/zones/${p['code']}/readings`,
    query: { minutes: rules.int(1, 1440), bucketSeconds: rules.int(1, 3600) },
  },
  {
    path: '/api/excursions', roles: EVERYONE, service: 'telemetry', upstreamPath: () => '/excursions',
    query: { zone: rules.code, status: rules.oneOf('OPEN', 'CLOSED'), limit: rules.int(1, 500) },
  },
  { path: '/api/excursions/:id', roles: EVERYONE, service: 'telemetry', params: { id: rules.uuid }, upstreamPath: (p) => `/excursions/${p['id']}` },
  {
    path: '/api/lots', roles: EVERYONE, service: 'inventory', upstreamPath: () => '/lots',
    query: { q: rules.text(100), zone: rules.code, status: rules.status },
  },
  { path: '/api/lots/:id', roles: EVERYONE, service: 'inventory', params: { id: rules.uuid }, upstreamPath: (p) => `/lots/${p['id']}` },
  {
    path: '/api/holds', roles: EVERYONE, service: 'inventory', upstreamPath: () => '/holds',
    query: { status: rules.oneOf('OPEN', 'RELEASED', 'REJECTED'), zone: rules.code, excursionId: rules.uuid },
  },
  { path: '/api/holds/:id', roles: EVERYONE, service: 'inventory', params: { id: rules.uuid }, upstreamPath: (p) => `/holds/${p['id']}` },
  { path: '/api/flags', roles: EVERYONE, service: 'inventory', upstreamPath: () => '/flags' },
  {
    path: '/api/orders', roles: EVERYONE, service: 'orders', upstreamPath: () => '/orders',
    query: { status: rules.status, lotId: rules.uuid },
  },
  { path: '/api/orders/:id', roles: EVERYONE, service: 'orders', params: { id: rules.uuid }, upstreamPath: (p) => `/orders/${p['id']}` },
  {
    path: '/api/timeline/:correlationId', roles: EVERYONE, service: 'audit', params: { correlationId: rules.uuid },
    upstreamPath: (p) => `/timeline/${p['correlationId']}`,
  },
  {
    path: '/api/audit/entries', roles: AUDITORS, service: 'audit', upstreamPath: () => '/entries',
    query: {
      q: rules.text(100), type: rules.eventType, correlationId: rules.uuid, outcome: rules.oneOf('ALLOWED', 'DENIED', 'FAILED'),
      actorKind: rules.oneOf('user', 'system'), before: rules.int(1, 999_999_999), limit: rules.int(1, 200),
    },
  },
  {
    path: '/api/audit/entries/:seq', roles: AUDITORS, service: 'audit', params: { seq: rules.int(1, 999_999_999) },
    upstreamPath: (p) => `/entries/${p['seq']}`,
  },
];

export function registerApi(app: FastifyInstance, deps: Deps): void {
  const { cfg, upstream } = deps;

  for (const route of READS) {
    app.get(route.path, async (req, reply) => {
      const s = sessionOf(req);
      if (!allowed(s, route.roles)) {
        return deny(reply, route.roles);
      }
      const p: Record<string, string> = {};
      for (const [name, rule] of Object.entries(route.params ?? {})) {
        p[name] = param((req.params as Record<string, unknown>)[name], rule, name);
      }
      const qs = query(req.query, route.query ?? {});
      const res = await upstream.request(cfg.upstream[route.service], route.upstreamPath(p) + qs, {
        token: s.accessToken,
        requestId: req.id,
      });
      return reply.code(res.status).send(res.body);
    });
  }

  app.get('/api/simulator/status', async (req, reply) => {
    const res = await upstream.request(cfg.upstream.simulator, '/status', {
      requestId: req.id,
      headers: { 'x-simulator-secret': cfg.simulatorSecret },
    });
    return reply.code(res.status).send(res.body);
  });

  // ------------------------------------------------------------------ audited actions

  interface Attempt {
    req: FastifyRequest;
    session: Session;
    action: ActionName;
    target: { kind: TargetKind; id: string };
    correlationId: string;
  }

  async function record(a: Attempt, outcome: Outcome, reason: string | null): Promise<void> {
    const envelope = userActionEnvelope(
      {
        requestId: a.req.id,
        actor: { kind: 'user', id: a.session.sub.slice(0, 64), name: a.session.name.slice(0, 128), roles: a.session.roles },
        action: a.action,
        target: { kind: a.target.kind, id: a.target.id.slice(0, 64) },
        outcome,
        reason: reason === null ? null : reason.slice(0, 500),
        at: new Date().toISOString(),
      },
      a.correlationId,
    );
    try {
      await deps.audit.publish(envelope);
    } catch (err) {
      // The action itself already has its own event in the service that executed it (outbox).
      a.req.log.error({ err: err instanceof Error ? err.message : 'erro', action: a.action, outcome }, 'ação sem registro na trilha');
    }
  }

  /** Runs an action: profile check (denied attempts are recorded too), validation, call, record. */
  async function act(
    a: Attempt,
    reply: FastifyReply,
    roles: Role[],
    run: () => Promise<{ status: number; body: unknown }>,
    summary?: (body: unknown) => string | null,
  ) {
    if (!allowed(a.session, roles)) {
      await record(a, 'DENIED', `perfil ${a.session.roles.join(', ')} não pode executar ${a.action}`);
      return deny(reply, roles);
    }
    let res: { status: number; body: unknown };
    try {
      res = await run();
    } catch (err) {
      const status = (err as { statusCode?: number }).statusCode;
      if (status === 400) {
        await record(a, 'FAILED', (err as Error).message);
      }
      throw err;
    }
    const ok = res.status >= 200 && res.status < 300;
    const outcome: Outcome = ok ? 'ALLOWED' : res.status === 403 ? 'DENIED' : 'FAILED';
    const error = (res.body as { error?: unknown } | null)?.error;
    await record(a, outcome, ok ? (summary?.(res.body) ?? null) : typeof error === 'string' ? error : `HTTP ${res.status}`);
    return reply.code(res.status).send(res.body);
  }

  /** The excursion a hold belongs to, so the attempt shows in that excursion's timeline. */
  async function excursionOfHold(holdId: string, s: Session, requestId: string): Promise<string | undefined> {
    const res = await upstream.request(cfg.upstream.inventory, `/holds/${holdId}`, { token: s.accessToken, requestId, timeoutMs: 3000 });
    const hold = (res.body as { hold?: { excursionId?: unknown }; excursionId?: unknown } | null) ?? {};
    const id = hold.hold?.excursionId ?? hold.excursionId;
    return typeof id === 'string' && rules.uuid(id) ? id : undefined;
  }

  app.post('/api/holds/:id/decision', { config: { rateLimit: { max: 60, timeWindow: '1 minute' } } }, async (req, reply) => {
    const s = sessionOf(req);
    const id = param((req.params as Record<string, unknown>)['id'], rules.uuid, 'id');
    const raw = (req.body ?? {}) as Record<string, unknown>;
    const action: ActionName = raw['decision'] === 'REJECTED' ? 'quarantine.reject' : 'quarantine.release';
    const correlationId = (await excursionOfHold(id, s, req.id)) ?? randomUUID();
    return act({ req, session: s, action, target: { kind: 'HOLD', id }, correlationId }, reply, QUALITY, async () => {
      const b = body(req.body, ['decision', 'justification']);
      const decision = param(b['decision'], rules.oneOf('RELEASED', 'REJECTED'), 'decision (RELEASED ou REJECTED)');
      const text = justification(b['justification']);
      return upstream.request(cfg.upstream.inventory, `/holds/${id}/decision`, {
        method: 'POST', token: s.accessToken, requestId: req.id, body: { decision, justification: text },
      });
    });
  });

  app.post('/api/orders/:id/:action', { config: { rateLimit: { max: 60, timeWindow: '1 minute' } } }, async (req, reply) => {
    const s = sessionOf(req);
    const p = req.params as Record<string, unknown>;
    const id = param(p['id'], rules.uuid, 'id');
    const verb = param(p['action'], rules.oneOf(...ORDER_ACTIONS), 'ação');
    if (req.body !== undefined && req.body !== null && Object.keys(req.body as object).length > 0) {
      return reply.code(400).send({ error: 'esta ação não recebe corpo' });
    }
    return act(
      { req, session: s, action: `order.${verb}` as ActionName, target: { kind: 'ORDER', id }, correlationId: randomUUID() },
      reply,
      OPERATIONS,
      () => upstream.request(cfg.upstream.orders, `/orders/${id}/${verb}`, { method: 'POST', token: s.accessToken, requestId: req.id }),
    );
  });

  app.post('/api/simulator/commands', { config: { rateLimit: { max: 30, timeWindow: '1 minute' } } }, async (req, reply) => {
    const s = sessionOf(req);
    const raw = (req.body ?? {}) as Record<string, unknown>;
    const name = typeof raw['command'] === 'string' ? raw['command'].slice(0, 32) : 'desconhecido';
    const target = typeof raw['target'] === 'string' ? raw['target'].slice(0, 31) : '';
    const id = (target ? `${name}:${target}` : name).replace(/[^A-Za-z0-9:_-]/g, '?');
    return act({ req, session: s, action: 'simulator.command', target: { kind: 'SIMULATOR', id }, correlationId: randomUUID() }, reply, MANAGER,
      async () => {
        const b = body(req.body, ['command', 'target']);
        const command = param(b['command'], rules.oneOf(...SIMULATOR_COMMANDS), 'command');
        const t = b['target'] === undefined || b['target'] === null ? undefined : param(b['target'], rules.target, 'target');
        return upstream.request(cfg.upstream.simulator, '/commands', {
          method: 'POST', requestId: req.id, headers: { 'x-simulator-secret': cfg.simulatorSecret },
          body: t ? { command, target: t } : { command },
        });
      },
      (resBody) => {
        const m = (resBody as { message?: unknown } | null)?.message;
        return typeof m === 'string' ? m : null;
      });
  });

  app.post('/api/audit/verify', { config: { rateLimit: { max: 10, timeWindow: '1 minute' } } }, async (req, reply) => {
    const s = sessionOf(req);
    return act({ req, session: s, action: 'audit.verify', target: { kind: 'AUDIT_CHAIN', id: 'audit' }, correlationId: randomUUID() }, reply, AUDITORS,
      () => upstream.request(cfg.upstream.audit, '/verify', { token: s.accessToken, requestId: req.id, timeoutMs: 70_000 }),
      (resBody) => {
        const r = resBody as { valid?: boolean; checked?: number; firstBroken?: { seq?: number; kind?: string } } | null;
        if (r?.valid) {
          return `cadeia íntegra: ${r.checked ?? 0} registros conferidos`;
        }
        return `cadeia com problema no registro ${r?.firstBroken?.seq ?? '?'} (${r?.firstBroken?.kind ?? '?'})`;
      });
  });
}
