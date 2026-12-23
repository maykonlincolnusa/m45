'use client';

import Link from 'next/link';
import { use } from 'react';
import { ACTION_LABEL, EVENT_LABEL, HOLD_STATUS, OUTCOME, ORDER_STATUS, fmtDateTime, fmtTemp } from '@/lib/labels';
import { useData } from '../../providers';
import { Badge, Loading, Panel } from '../../ui';

/** One line about what the event says, from its content. */
function describe(e) {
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
    case 'torre.audit.user.action.v1':
      return `${e.actor?.name ?? 'usuário'} tentou ${ACTION_LABEL[e.action] ?? e.action}${d.reason ? `: ${d.reason}` : ''}.`;
    default:
      return e.subject;
  }
}

export default function TimelinePage({ params }) {
  const { id } = use(params);
  const timeline = useData(`/api/timeline/${encodeURIComponent(id)}`, { on: ['torre.'] });
  const entries = timeline.data?.entries ?? [];
  return (
    <>
      <p className="small">
        <Link href="/torre">Torre</Link> / linha do tempo
      </p>
      <h1>Linha do tempo da excursão</h1>
      <p className="muted small mono">{id}</p>
      <Panel>
        <Loading error={timeline.error} loading={timeline.loading && !timeline.data} empty={entries.length === 0 ? 'Nada registrado para esta excursão.' : null}>
          <ol className="timeline">
            {entries.map((e) => (
              <li key={e.seq}>
                <span className="when mono small">{fmtDateTime(e.occurredAt)}</span>
                <div>
                  <strong>{EVENT_LABEL[e.type] ?? e.type}</strong>
                  {e.outcome ? <> <Badge status={e.outcome} map={OUTCOME} /></> : null}
                  <p>{describe(e)}</p>
                  <span className="muted small">
                    origem {e.source} · {e.actor?.kind === 'user' ? `pessoa: ${e.actor.name}` : `sistema: ${e.actor?.name}`} · registro nº {e.seq} da trilha
                  </span>
                </div>
              </li>
            ))}
          </ol>
        </Loading>
      </Panel>
    </>
  );
}
