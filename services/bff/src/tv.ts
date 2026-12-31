// TV mode (docs/decisoes/0020-modo-tv.md): a read-only wall display without login. The snapshot carries
// only zones, temperatures, statuses and counters. Every field is rebuilt here from what the services
// answer, so nothing passes through by accident: no person, lot, order, truck, amount, position or
// identifier leaves this file, and nothing here changes anything. The services are read with this API's own
// service account (profile viewer), which they accept on five reads only.

import type { FastifyInstance } from 'fastify';
import type { Deps } from './context.ts';

/** The services' lists stop at 500 rows: a counter at the cap means "500 or more". */
export const LIST_CAP = 500;
/** Every screen shares one upstream read per period, however many screens are open. */
export const CACHE_MS = 3000;

const ZONE_CODE = /^[A-Z0-9][A-Z0-9-]{0,15}$/;
const ZONE_STATUSES = new Set(['NORMAL', 'OUT_OF_RANGE', 'EXCURSION', 'NO_SIGNAL']);

export interface TvZone {
  code: string;
  name: string;
  status: string;
  temperatureC: number | null;
  minC: number | null;
  maxC: number | null;
  excursion: { since: string | null; peakC: number | null } | null;
  sensors: { ok: number; noSignal: number };
  quarantinedLots: number;
}

/** Counters of the yard; null when the yard service does not answer (the zones stay on the screen). */
export interface TvYard {
  inYard: number;
  waiting: number;
  atRisk: number;
  exceeded: number;
  freeDocks: number;
  docks: number;
}

/** Counters of the central of occurrences; null when it does not answer: unknown is not "nothing to do". */
export interface TvAlerts {
  open: number;
  critical: number;
  unassigned: number;
}

export interface TvSnapshot {
  at: string;
  zones: TvZone[];
  yard: TvYard | null;
  alerts: TvAlerts | null;
  totals: { openExcursions: number; quarantinedLots: number; blockedOrders: number; sensorsWithoutSignal: number };
  listCap: number;
}

function num(v: unknown): number | null {
  return typeof v === 'number' && Number.isFinite(v) ? v : null;
}

function round1(v: number): number {
  return Math.round(v * 10) / 10;
}

function iso(v: unknown): string | null {
  return typeof v === 'string' && v.length <= 40 && Number.isFinite(Date.parse(v)) ? new Date(v).toISOString() : null;
}

function list(body: unknown, key: string): Record<string, unknown>[] {
  const v = (body as Record<string, unknown> | null)?.[key];
  if (!Array.isArray(v)) {
    throw new Error(`resposta sem a lista ${key}`);
  }
  return v.filter((x): x is Record<string, unknown> => typeof x === 'object' && x !== null);
}

/** Only the named counters of an answer's totals; null when there is no such answer. */
function counters<K extends string>(body: unknown, ...keys: K[]): Record<K, number> | null {
  const t = (body as { totals?: Record<string, unknown> } | null)?.totals;
  if (!t || typeof t !== 'object') {
    return null;
  }
  return Object.fromEntries(keys.map((k) => [k, Math.max(0, Math.trunc(num(t[k]) ?? 0))])) as Record<K, number>;
}

/** Pure: from the service answers to the snapshot the screen receives. */
export function buildSnapshot(
  zonesBody: unknown, holdsBody: unknown, ordersBody: unknown, yardBody: unknown, alertsBody: unknown, now: Date = new Date(),
): TvSnapshot {
  const holds = list(holdsBody, 'holds');
  const orders = list(ordersBody, 'orders');
  const holdsByZone = new Map<string, number>();
  for (const h of holds) {
    if (typeof h['zoneCode'] === 'string') {
      holdsByZone.set(h['zoneCode'], (holdsByZone.get(h['zoneCode']) ?? 0) + 1);
    }
  }
  const zones: TvZone[] = [];
  for (const z of list(zonesBody, 'zones')) {
    const code = z['code'];
    if (typeof code !== 'string' || !ZONE_CODE.test(code)) {
      continue;
    }
    const sensors = Array.isArray(z['sensors']) ? (z['sensors'] as Record<string, unknown>[]) : [];
    const live = sensors.filter((s) => s?.['status'] === 'OK' && num(s['celsius']) !== null).map((s) => s['celsius'] as number);
    const profile = (z['profile'] ?? {}) as Record<string, unknown>;
    const exc = z['openExcursion'] as Record<string, unknown> | null | undefined;
    const status = typeof z['status'] === 'string' && ZONE_STATUSES.has(z['status']) ? z['status'] : 'UNKNOWN';
    zones.push({
      code,
      name: typeof z['name'] === 'string' ? z['name'].slice(0, 60) : code,
      status,
      temperatureC: live.length > 0 ? round1(live.reduce((a, b) => a + b, 0) / live.length) : null,
      minC: num(profile['minC']),
      maxC: num(profile['maxC']),
      excursion: exc && typeof exc === 'object' ? { since: iso(exc['firstOutOfRangeAt']), peakC: num(exc['peakC']) } : null,
      sensors: {
        ok: sensors.filter((s) => s?.['status'] === 'OK').length,
        noSignal: sensors.filter((s) => s?.['status'] === 'NO_SIGNAL').length,
      },
      quarantinedLots: holdsByZone.get(code) ?? 0,
    });
  }
  return {
    at: now.toISOString(),
    zones,
    yard: counters(yardBody, 'inYard', 'waiting', 'atRisk', 'exceeded', 'freeDocks', 'docks'),
    alerts: counters(alertsBody, 'open', 'critical', 'unassigned'),
    totals: {
      openExcursions: zones.filter((z) => z.excursion !== null).length,
      quarantinedLots: holds.length,
      blockedOrders: orders.length,
      sensorsWithoutSignal: zones.reduce((a, z) => a + z.sensors.noSignal, 0),
    },
    listCap: LIST_CAP,
  };
}

export class TvBoard {
  readonly #deps: Deps;
  #cached: { at: number; value: TvSnapshot } | undefined;
  #loading: Promise<TvSnapshot> | undefined;

  constructor(deps: Deps) {
    this.#deps = deps;
  }

  async snapshot(requestId: string): Promise<TvSnapshot> {
    if (this.#cached && Date.now() - this.#cached.at < CACHE_MS) {
      return this.#cached.value;
    }
    this.#loading ??= this.#load(requestId).finally(() => {
      this.#loading = undefined;
    });
    return this.#loading;
  }

  async #load(requestId: string): Promise<TvSnapshot> {
    const { cfg, oidc, upstream } = this.#deps;
    const token = await oidc.serviceToken();
    const read = async (base: string, path: string): Promise<unknown> => {
      const r = await upstream.request(base, path, { token, requestId, timeoutMs: 5000 });
      if (r.status !== 200) {
        throw new Error(`${path}: HTTP ${r.status}`);
      }
      return r.body;
    };
    const [zones, holds, orders, yard, alerts] = await Promise.all([
      read(cfg.upstream.telemetry, '/zones'),
      read(cfg.upstream.inventory, '/holds?status=OPEN'),
      read(cfg.upstream.orders, '/orders?status=BLOCKED'),
      read(cfg.upstream.yard, '/yard').catch(() => null), // a yard that is down does not hide the cold rooms
      read(cfg.upstream.alerts, '/board').catch(() => null),
    ]);
    const value = buildSnapshot(zones, holds, orders, yard, alerts);
    this.#cached = { at: Date.now(), value };
    return value;
  }
}

/** Registered only when TV_MODE=true. Outside /api/, so the rule "every /api/ route needs a session" stays whole. */
export function registerTv(app: FastifyInstance, deps: Deps): void {
  const board = new TvBoard(deps);
  // Quiet: a screen asks every 5 s, and only problems go to the log.
  const options = { logLevel: 'warn' as const, config: { rateLimit: { max: 120, timeWindow: '1 minute' } } };
  app.get('/tv/snapshot', options, async (req, reply) => {
    if (req.url.includes('?')) {
      return reply.code(400).send({ error: 'o modo TV não aceita parâmetros' });
    }
    try {
      return await board.snapshot(req.id);
    } catch (err) {
      req.log.warn({ err: err instanceof Error ? err.message : 'erro' }, 'modo TV sem dados dos serviços');
      return reply.code(503).send({ error: 'dados indisponíveis no momento' });
    }
  });
}
