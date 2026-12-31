// Actions on the queue of occurrences. Taking one says who is on it and nothing else; closing by hand is for
// what no event ends, or for management to dismiss a warning, always with the reason. The alerts service
// decides; here the input is checked and the attempt goes to the audit trail, in the story it belongs to.

import { randomUUID } from 'node:crypto';
import type { FastifyInstance } from 'fastify';
import { ACTION_LIMIT, EVERYONE, type Act, type FromAnswer } from './actions.ts';
import { sessionOf, type Deps } from './context.ts';
import { body, justification, param, rules } from './validate.ts';

interface Occurrence {
  code?: unknown;
  label?: unknown;
  correlationId?: unknown;
}

const occurrence = (answer: unknown) => (answer as { occurrence?: Occurrence } | null)?.occurrence;

const story: FromAnswer = {
  summary: (answer) => {
    const o = occurrence(answer);
    const parts = [o?.code, o?.label].filter((p) => typeof p === 'string');
    return parts.length > 0 ? parts.join(' · ') : null;
  },
  correlation: (answer) => {
    const id = occurrence(answer)?.correlationId;
    return typeof id === 'string' && rules.uuid(id) ? id : undefined;
  },
};

export function registerAlertActions(app: FastifyInstance, deps: Deps, act: Act): void {
  const { cfg, upstream } = deps;

  app.post('/api/alerts/occurrences/:id/acknowledge', ACTION_LIMIT, async (req, reply) => {
    const s = sessionOf(req);
    const id = param((req.params as Record<string, unknown>)['id'], rules.uuid, 'id');
    return act({ req, session: s, action: 'alert.acknowledge', target: { kind: 'OCCURRENCE', id }, correlationId: randomUUID() }, reply, EVERYONE, async () => {
      body(req.body ?? {}, []);
      return upstream.request(cfg.upstream.alerts, `/occurrences/${id}/acknowledge`, {
        method: 'POST', token: s.accessToken, requestId: req.id, body: {},
      });
    }, story);
  });

  app.post('/api/alerts/occurrences/:id/close', ACTION_LIMIT, async (req, reply) => {
    const s = sessionOf(req);
    const id = param((req.params as Record<string, unknown>)['id'], rules.uuid, 'id');
    return act({ req, session: s, action: 'alert.close', target: { kind: 'OCCURRENCE', id }, correlationId: randomUUID() }, reply, EVERYONE, async () => {
      const b = body(req.body, ['as', 'justification']);
      return upstream.request(cfg.upstream.alerts, `/occurrences/${id}/close`, {
        method: 'POST', token: s.accessToken, requestId: req.id,
        body: { as: param(b['as'], rules.oneOf('RESOLVED', 'DISMISSED'), 'as (RESOLVED ou DISMISSED)'), justification: justification(b['justification']) },
      });
    }, story);
  });
}
