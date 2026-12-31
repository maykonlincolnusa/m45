// Actions of the yard: a person registers what a reader missed, sends a truck to a dock, answers a
// suggestion, blocks a dock. The yard service decides whether it can be done; here the input is checked
// and the attempt goes to the audit trail, in the timeline of the truck's stay.

import { randomUUID } from 'node:crypto';
import type { FastifyInstance } from 'fastify';
import { ACTION_LIMIT, MANAGER, OPERATIONS, type Act, type FromAnswer } from './actions.ts';
import { sessionOf, type Deps } from './context.ts';
import type { ActionName } from './kafka.ts';
import { body, flag, integer, justification, optionalJustification, param, rules } from './validate.ts';

const STEPS = ['WAITING', 'DOCKED', 'RELEASED', 'DEPARTED'];

interface Stay {
  visitId?: unknown;
  visitCode?: unknown;
  vehicleCode?: unknown;
  dockCode?: unknown;
}

const stay: FromAnswer = {
  summary: (answer) => {
    const v = (answer as { visit?: Stay } | null)?.visit;
    const parts = [v?.visitCode, v?.vehicleCode, v?.dockCode].filter((p) => typeof p === 'string');
    return parts.length > 0 ? parts.join(' · ') : null;
  },
  correlation: (answer) => {
    const id = (answer as { visit?: Stay } | null)?.visit?.visitId;
    return typeof id === 'string' && rules.uuid(id) ? id : undefined;
  },
};

export function registerYardActions(app: FastifyInstance, deps: Deps, act: Act): void {
  const { cfg, upstream } = deps;
  const base = cfg.upstream.yard;

  app.post('/api/yard/visits', ACTION_LIMIT, async (req, reply) => {
    const s = sessionOf(req);
    const vehicle = (req.body as Record<string, unknown> | null)?.['vehicleCode'];
    const id = typeof vehicle === 'string' && rules.vehicle(vehicle) ? vehicle : 'desconhecido';
    return act({ req, session: s, action: 'visit.checkin', target: { kind: 'VISIT', id }, correlationId: randomUUID() }, reply, OPERATIONS, async () => {
      const b = body(req.body, ['vehicleCode', 'vehicleType', 'capacityKg', 'refrigerated', 'operation', 'carrierCode', 'ownerId', 'orderNumber', 'justification']);
      return upstream.request(base, '/visits', {
        method: 'POST', token: s.accessToken, requestId: req.id,
        body: {
          vehicleCode: param(b['vehicleCode'], rules.vehicle, 'código do veículo (CAM- e de 3 a 6 números; placa não entra)'),
          vehicleType: param(b['vehicleType'], rules.code, 'tipo de veículo'),
          capacityKg: integer(b['capacityKg'], 500, 100_000, 'capacidade (de 500 a 100.000 kg)'),
          refrigerated: flag(b['refrigerated'], 'refrigerated'),
          operation: param(b['operation'], rules.oneOf('LOAD', 'UNLOAD'), 'operação (LOAD ou UNLOAD)'),
          carrierCode: param(b['carrierCode'], rules.code, 'transportadora'),
          ownerId: param(b['ownerId'], rules.code, 'depositante'),
          orderNumber: b['orderNumber'] ? param(b['orderNumber'], rules.order, 'número do pedido') : '',
          justification: justification(b['justification']),
        },
      });
    }, stay);
  });

  app.post('/api/yard/visits/:id/call', ACTION_LIMIT, async (req, reply) => {
    const s = sessionOf(req);
    const id = param((req.params as Record<string, unknown>)['id'], rules.uuid, 'id');
    return act({ req, session: s, action: 'dock.call', target: { kind: 'VISIT', id }, correlationId: id }, reply, OPERATIONS, async () => {
      const b = body(req.body, ['dockCode', 'justification']);
      return upstream.request(base, `/visits/${id}/call`, {
        method: 'POST', token: s.accessToken, requestId: req.id,
        body: { dockCode: param(b['dockCode'], rules.code, 'doca'), justification: optionalJustification(b['justification']) },
      });
    }, stay);
  });

  app.post('/api/yard/visits/:id/step', ACTION_LIMIT, async (req, reply) => {
    const s = sessionOf(req);
    const id = param((req.params as Record<string, unknown>)['id'], rules.uuid, 'id');
    return act({ req, session: s, action: 'visit.step', target: { kind: 'VISIT', id }, correlationId: id }, reply, OPERATIONS, async () => {
      const b = body(req.body, ['step', 'dockCode', 'justification']);
      return upstream.request(base, `/visits/${id}/step`, {
        method: 'POST', token: s.accessToken, requestId: req.id,
        body: {
          step: param(b['step'], rules.oneOf(...STEPS), `etapa (${STEPS.join(', ')})`),
          dockCode: b['dockCode'] ? param(b['dockCode'], rules.code, 'doca') : '',
          justification: justification(b['justification']),
        },
      });
    }, stay);
  });

  app.post('/api/yard/suggestions/:id/decision', ACTION_LIMIT, async (req, reply) => {
    const s = sessionOf(req);
    const id = param((req.params as Record<string, unknown>)['id'], rules.uuid, 'id');
    const refused = (req.body as Record<string, unknown> | null)?.['decision'] === 'REFUSED';
    const action: ActionName = refused ? 'dock.refuse' : 'dock.approve';
    return act({ req, session: s, action, target: { kind: 'SUGGESTION', id }, correlationId: randomUUID() }, reply, OPERATIONS, async () => {
      const b = body(req.body, ['decision', 'justification']);
      const decision = param(b['decision'], rules.oneOf('APPROVED', 'REFUSED'), 'decision (APPROVED ou REFUSED)');
      return upstream.request(base, `/suggestions/${id}/decision`, {
        method: 'POST', token: s.accessToken, requestId: req.id,
        body: { decision, justification: decision === 'REFUSED' ? justification(b['justification']) : optionalJustification(b['justification']) },
      });
    }, stay);
  });

  app.post('/api/yard/docks/:code/status', ACTION_LIMIT, async (req, reply) => {
    const s = sessionOf(req);
    const code = param((req.params as Record<string, unknown>)['code'], rules.code, 'doca');
    const blocks = (req.body as Record<string, unknown> | null)?.['status'] !== 'AVAILABLE';
    const action: ActionName = blocks ? 'dock.block' : 'dock.unblock';
    return act({ req, session: s, action, target: { kind: 'DOCK', id: code }, correlationId: randomUUID() }, reply, MANAGER, async () => {
      const b = body(req.body, ['status', 'justification']);
      const text = justification(b['justification']);
      return upstream.request(base, `/docks/${code}/status`, {
        method: 'POST', token: s.accessToken, requestId: req.id,
        body: { status: param(b['status'], rules.oneOf('BLOCKED', 'AVAILABLE'), 'status (BLOCKED ou AVAILABLE)'), justification: text },
      });
    });
  });
}
