// What the routes share: the dependencies and the session of each request.

import type { FastifyRequest } from 'fastify';
import type { Config } from './config.ts';
import type { AuditPublisher, LiveSource } from './kafka.ts';
import type { LiveHub } from './live.ts';
import type { Oidc } from './oidc.ts';
import type { Session } from './session.ts';
import type { Upstream } from './upstream.ts';

export interface Deps {
  cfg: Config;
  oidc: Oidc;
  upstream: Upstream;
  audit: AuditPublisher;
  live: LiveSource;
  hub: LiveHub;
}

const sessions = new WeakMap<FastifyRequest, Session>();

export function bindSession(req: FastifyRequest, s: Session): void {
  sessions.set(req, s);
}

/** The session of an /api request (the onRequest hook already answered 401 without one). */
export function sessionOf(req: FastifyRequest): Session {
  const s = sessions.get(req);
  if (!s) {
    throw Object.assign(new Error('sem sessão'), { statusCode: 401 });
  }
  return s;
}
