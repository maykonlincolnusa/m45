// Routes of the panel. Reads go to fixed paths of the internal services with validated parameters; actions
// go through actions.ts (profile checked, every attempt recorded).

import { randomUUID } from 'node:crypto';
import type { FastifyInstance } from 'fastify';
import { ACTION_LIMIT, allowed, AUDITORS, deny, EVERYONE, makeAct, MANAGER, OPERATIONS, QUALITY } from './actions.ts';
import { sessionOf, type Deps } from './context.ts';
import type { ActionName } from './kafka.ts';
import type { Role, Session } from './session.ts';
import { body, justification, param, query, rules, type Rule } from './validate.ts';
import { registerAlertActions } from './alerts.ts';
import { registerYardActions } from './yard.ts';

export const ORDER_ACTIONS = ['pick', 'ready', 'ship', 'reallocate', 'cancel'] as const;
export const SIMULATOR_COMMANDS = [
  'normal', 'cooling-failure', 'sensor-offline', 'sensor-drift', 'door-open', 'truck-arrival', 'rush-hour', 'reader-offline',
] as const;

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
  { path: '/api/yard', roles: EVERYONE, service: 'yard', upstreamPath: () => '/yard' },
  {
    path: '/api/yard/visits', roles: EVERYONE, service: 'yard', upstreamPath: () => '/visits',
    query: { status: rules.oneOf('WAITING', 'CALLED', 'DOCKED', 'RELEASED', 'DEPARTED'), limit: rules.int(1, 200), before: rules.int(1, 999_999_999) },
  },
  { path: '/api/yard/visits/:id', roles: EVERYONE, service: 'yard', params: { id: rules.uuid }, upstreamPath: (p) => `/visits/${p['id']}` },
  { path: '/api/yard/report', roles: EVERYONE, service: 'yard', upstreamPath: () => '/report', query: { hours: rules.int(1, 2160) } },
  { path: '/api/alerts/board', roles: EVERYONE, service: 'alerts', upstreamPath: () => '/board' },
  {
    path: '/api/alerts/occurrences', roles: EVERYONE, service: 'alerts', upstreamPath: () => '/occurrences',
    query: { status: rules.oneOf('OPEN', 'ACKNOWLEDGED', 'CLOSED'), limit: rules.int(1, 200), before: rules.int(1, 999_999_999) },
  },
  { path: '/api/alerts/occurrences/:id', roles: EVERYONE, service: 'alerts', params: { id: rules.uuid }, upstreamPath: (p) => `/occurrences/${p['id']}` },
  { path: '/api/alerts/report', roles: EVERYONE, service: 'alerts', upstreamPath: () => '/report', query: { hours: rules.int(1, 2160) } },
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

  const act = makeAct(deps);

  /** The excursion a hold belongs to, so the attempt shows in that excursion's timeline. */
  async function excursionOfHold(holdId: string, s: Session, requestId: string): Promise<string | undefined> {
    const res = await upstream.request(cfg.upstream.inventory, `/holds/${holdId}`, { token: s.accessToken, requestId, timeoutMs: 3000 });
    const hold = (res.body as { hold?: { excursionId?: unknown }; excursionId?: unknown } | null) ?? {};
    const id = hold.hold?.excursionId ?? hold.excursionId;
    return typeof id === 'string' && rules.uuid(id) ? id : undefined;
  }

  app.post('/api/holds/:id/decision', ACTION_LIMIT, async (req, reply) => {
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

  app.post('/api/orders/:id/:action', ACTION_LIMIT, async (req, reply) => {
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
      {
        summary: (answer) => {
          const m = (answer as { message?: unknown } | null)?.message;
          return typeof m === 'string' ? m : null;
        },
      });
  });

  registerYardActions(app, deps, act);
  registerAlertActions(app, deps, act);

  app.post('/api/audit/verify', { config: { rateLimit: { max: 10, timeWindow: '1 minute' } } }, async (req, reply) => {
    const s = sessionOf(req);
    return act({ req, session: s, action: 'audit.verify', target: { kind: 'AUDIT_CHAIN', id: 'audit' }, correlationId: randomUUID() }, reply, AUDITORS,
      () => upstream.request(cfg.upstream.audit, '/verify', { token: s.accessToken, requestId: req.id, timeoutMs: 70_000 }),
      {
        summary: (answer) => {
          const r = answer as { valid?: boolean; checked?: number; firstBroken?: { seq?: number; kind?: string } } | null;
          if (r?.valid) {
            return `cadeia íntegra: ${r.checked ?? 0} registros conferidos`;
          }
          return `cadeia com problema no registro ${r?.firstBroken?.seq ?? '?'} (${r?.firstBroken?.kind ?? '?'})`;
        },
      });
  });
}
