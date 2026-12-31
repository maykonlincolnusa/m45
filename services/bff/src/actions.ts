// Audited actions: the profile is checked here (the services check it again) and every attempt, allowed,
// denied or failed, is published to the audit trail with who, what, target and outcome.

import type { FastifyReply, FastifyRequest } from 'fastify';
import type { Deps } from './context.ts';
import { userActionEnvelope, type ActionName, type Outcome, type TargetKind } from './kafka.ts';
import type { Role, Session } from './session.ts';

export const EVERYONE: Role[] = ['operator', 'quality', 'manager'];
export const AUDITORS: Role[] = ['quality', 'manager'];
export const OPERATIONS: Role[] = ['operator', 'manager'];
export const QUALITY: Role[] = ['quality'];
export const MANAGER: Role[] = ['manager'];

/** Limit of the routes where a person changes something. */
export const ACTION_LIMIT = { config: { rateLimit: { max: 60, timeWindow: '1 minute' } } };

const ROLE_NAMES: Record<Role, string> = { operator: 'operação', quality: 'qualidade', manager: 'gestão' };

export function allowed(s: Session, roles: Role[]): boolean {
  return s.roles.some((r) => roles.includes(r));
}

export function deny(reply: FastifyReply, roles: Role[]) {
  return reply.code(403).send({ error: `ação exclusiva do perfil ${roles.map((r) => ROLE_NAMES[r]).join(' ou ')}` });
}

export interface Attempt {
  req: FastifyRequest;
  session: Session;
  action: ActionName;
  target: { kind: TargetKind; id: string };
  correlationId: string;
}

export interface FromAnswer {
  /** What the trail says about an action that worked. */
  summary?: (body: unknown) => string | null;
  /** The correlation id, when only the answer knows it (a stay that was just opened). */
  correlation?: (body: unknown) => string | undefined;
}

export type Act = (
  a: Attempt,
  reply: FastifyReply,
  roles: Role[],
  run: () => Promise<{ status: number; body: unknown }>,
  from?: FromAnswer,
) => Promise<FastifyReply>;

export function makeAct(deps: Deps): Act {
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
  return async (a, reply, roles, run, from = {}) => {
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
    const correlationId = (ok ? from.correlation?.(res.body) : undefined) ?? a.correlationId;
    await record({ ...a, correlationId }, outcome,
      ok ? (from.summary?.(res.body) ?? null) : typeof error === 'string' ? error : `HTTP ${res.status}`);
    return reply.code(res.status).send(res.body);
  };
}
