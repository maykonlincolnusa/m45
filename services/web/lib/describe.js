// Sentences about an event, built only from its content: brief() for the live list, describe() for the
// timeline.

import {
  ACTION_LABEL, DECISION, EVENT_LABEL, HOLD_STATUS, ORDER_STATUS, OUTCOME, SENSOR_STATUS, VISIT_STATUS, fmtMinutes, fmtMoney, fmtTemp,
} from './labels';
import { CHANGE, SEVERITY } from './occurrences';

const lower = (map, key) => (map[key]?.label ?? key ?? '—').toLowerCase();

function step(d) {
  switch (d.to) {
    case 'WAITING':
      return d.from ? `Chamada de ${d.vehicleCode} desfeita` : `${d.vehicleCode} chegou ao pátio`;
    case 'CALLED':
      return `${d.vehicleCode} chamado para a ${d.dockCode}`;
    case 'DOCKED':
      return `${d.vehicleCode} encostou na ${d.dockCode}`;
    case 'RELEASED':
      return `${d.vehicleCode} liberado`;
    case 'DEPARTED':
      return `${d.vehicleCode} saiu do pátio`;
    default:
      return `${d.vehicleCode}: ${lower(VISIT_STATUS, d.to)}`;
  }
}

/** A few words, for the list of live events. */
export function brief(e) {
  const d = e.data ?? {};
  switch (e.type) {
    case 'torre.telemetry.excursion.opened.v1':
      return `Excursão aberta na ${d.zoneCode}`;
    case 'torre.telemetry.excursion.closed.v1':
      return `${d.zoneCode} voltou à faixa`;
    case 'torre.telemetry.sensor.status.changed.v1':
      return `Sensor ${d.sensorId}: ${lower(SENSOR_STATUS, d.status)}`;
    case 'torre.inventory.quarantine.applied.v1':
      return `${(d.holds ?? []).length} saldo(s) em quarentena na ${d.zoneCode ?? e.subject}`;
    case 'torre.inventory.quarantine.decided.v1':
      return `Lote ${d.lotNumber ?? ''}: ${lower(HOLD_STATUS, d.decision)}`;
    case 'torre.orders.order.status.changed.v1':
      return `Pedido ${d.orderNumber ?? ''}: ${lower(ORDER_STATUS, d.to)}`;
    case 'torre.yard.visit.status.changed.v1':
      return step(d);
    case 'torre.yard.wait.alerted.v1':
      return d.level === 'EXCEEDED' ? `${d.vehicleCode} passou de ${fmtMinutes(d.wait?.freeMinutes)}` : `${d.vehicleCode} perto do limite de espera`;
    case 'torre.yard.dock.suggested.v1':
      return `TORRE sugeriu ${d.vehicleCode} na ${d.dockCode}`;
    case 'torre.yard.suggestion.decided.v1':
      return `Sugestão de ${d.vehicleCode} na ${d.dockCode}: ${DECISION[d.decision] ?? d.decision}`;
    case 'torre.yard.dock.status.changed.v1':
      return `${d.dockCode} ${d.to === 'BLOCKED' ? 'bloqueada' : 'liberada'}`;
    case 'torre.alerts.occurrence.changed.v1':
      return `Ocorrência ${d.occurrenceCode} (${d.label}) ${CHANGE[d.change] ?? d.change}`;
    case 'torre.audit.user.action.v1':
      return `${d.actor?.name ?? 'Usuário'}: ${ACTION_LABEL[d.action] ?? d.action} (${lower(OUTCOME, d.outcome)})`;
    default:
      return `${EVENT_LABEL[e.type] ?? e.type}${e.subject ? `: ${e.subject}` : ''}`;
  }
}

/** One line with what the event proves, for the timeline. */
export function describe(e) {
  const d = e.data ?? {};
  switch (e.type) {
    case 'torre.telemetry.excursion.opened.v1':
      return `Zona ${d.zoneCode} fora de ${d.profile?.minC} a ${d.profile?.maxC} °C por mais de ${d.profile?.maxOutOfRangeSeconds} s; pico na abertura ${fmtTemp(d.peakC)}.`;
    case 'torre.telemetry.excursion.closed.v1':
      return `Zona ${d.zoneCode} de volta à faixa; excursão de ${Math.round(d.durationSeconds ?? 0)} s, pico ${fmtTemp(d.peakC)}. Os lotes continuam em quarentena.`;
    case 'torre.inventory.quarantine.applied.v1':
      return `${(d.holds ?? []).length} saldo(s) da zona ${e.subject} bloqueado(s): ${(d.holds ?? []).map((h) => h.lotNumber).join(', ')}.`;
    case 'torre.inventory.quarantine.decided.v1':
      return `Lote ${d.lotNumber ?? ''}: ${HOLD_STATUS[d.decision]?.label ?? d.decision} — “${d.justification ?? ''}”.`;
    case 'torre.inventory.shipment.flagged.v1':
      return `Pedido que saiu durante a excursão sinalizado para revisão (lote ${d.lotNumber ?? ''}).`;
    case 'torre.orders.order.status.changed.v1':
      return `Pedido ${d.orderNumber ?? e.subject}: ${ORDER_STATUS[d.from]?.label ?? d.from ?? '—'} → ${ORDER_STATUS[d.to]?.label ?? d.to ?? '—'}.`;
    case 'torre.orders.order.reallocated.v1':
      return `Pedido ${d.orderNumber ?? e.subject} reatendido com outro lote.`;
    case 'torre.yard.visit.status.changed.v1': {
      const wait = d.wait?.excessHours
        ? ` Espera de ${fmtMinutes(d.wait.elapsedMinutes)}: ${fmtMoney(d.wait.excessCents)} só pelo excedente ou ${fmtMoney(d.wait.fromArrivalCents)} desde a chegada, pela estimativa.`
        : ` Espera de ${fmtMinutes(d.wait?.elapsedMinutes)}, dentro do limite.`;
      return `${step(d)}.${d.from ? wait : ''}${d.justification ? ` “${d.justification}”.` : ''}`;
    }
    case 'torre.yard.wait.alerted.v1':
      return d.level === 'EXCEEDED'
        ? `${d.vehicleCode} passou de ${fmtMinutes(d.wait?.freeMinutes)}. Cada hora a mais custa ${fmtMoney(d.centsPerHour)}, pela estimativa.`
        : `${d.vehicleCode} espera há ${fmtMinutes(d.wait?.elapsedMinutes)} e precisa de doca para terminar no prazo.`;
    case 'torre.yard.dock.suggested.v1':
      return `TORRE sugeriu ${d.vehicleCode} na ${d.dockCode}${d.avoidsCents ? `: esperar mais uma hora custaria ${fmtMoney(d.avoidsCents)}` : ''}.`;
    case 'torre.yard.suggestion.decided.v1':
      return `Sugestão de ${d.vehicleCode} na ${d.dockCode} ${DECISION[d.decision] ?? d.decision}${d.justification ? `: “${d.justification}”` : ''}.`;
    case 'torre.alerts.occurrence.changed.v1':
      return `Ocorrência ${d.occurrenceCode}, ${lower(SEVERITY, d.severity)}, sobre ${d.label}: ${CHANGE[d.change] ?? d.change}${d.changedBy?.kind === 'user' ? ` por ${d.changedBy.name}` : ''}${d.justification ? `, “${d.justification}”` : ''}.`;
    case 'torre.audit.user.action.v1':
      return `${e.actor?.name ?? 'usuário'} tentou ${ACTION_LABEL[e.action] ?? e.action}${d.reason ? `: ${d.reason}` : ''}.`;
    default:
      return e.subject;
  }
}
