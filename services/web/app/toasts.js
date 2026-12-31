'use client';

// Short notices for the events that matter in an incident, built only from the live events that arrived.
// They never take clicks (pointer-events: none) and leave by themselves, so they never hide a control.

import { usePathname } from 'next/navigation';
import { useEffect, useRef, useState } from 'react';
import { fmtMinutes, fmtMoney } from '@/lib/labels';
import { useTorre } from './providers';
import { Icon } from './ui';

const LIFETIME_MS = 7000;
const MAX = 4;

function describe(e) {
  const d = e.data ?? {};
  const zone = d.zoneCode ?? e.subject ?? '';
  switch (e.type) {
    case 'torre.telemetry.excursion.opened.v1':
      return { tone: 'crit', icon: 'stop', title: `Alerta: excursão em ${zone}`, text: 'A zona ficou fora da faixa além do tempo configurado.' };
    case 'torre.telemetry.excursion.closed.v1':
      return { tone: 'ok', icon: 'check', title: `${zone} voltou à faixa`, text: 'Os lotes seguem em quarentena até a decisão da qualidade.' };
    case 'torre.inventory.quarantine.applied.v1':
      return { tone: 'warn', icon: 'lock', title: `Estoque de ${zone} bloqueado`, text: `${d.holds?.length ?? 'Os'} saldo(s) da zona em quarentena.` };
    case 'torre.inventory.quarantine.decided.v1':
      return {
        tone: d.decision === 'REJECTED' ? 'crit' : 'ok', icon: d.decision === 'REJECTED' ? 'x' : 'check',
        title: `Lote ${d.lotNumber ?? ''} ${d.decision === 'REJECTED' ? 'reprovado' : 'liberado'}`, text: 'Decisão registrada na trilha de auditoria.',
      };
    case 'torre.telemetry.sensor.status.changed.v1':
      return d.status === 'NO_SIGNAL'
        ? { tone: 'warn', icon: 'nosignal', title: `Sensor ${d.sensorId ?? ''} parou de responder`, text: `Zona ${zone}.` }
        : null;
    case 'torre.orders.order.status.changed.v1':
      return d.to === 'BLOCKED'
        ? { tone: 'crit', icon: 'truck', title: `Pedido ${d.orderNumber ?? ''} retido`, text: 'Usa lote em quarentena; não pode ser expedido.' }
        : null;
    case 'torre.yard.wait.alerted.v1':
      return d.level === 'EXCEEDED'
        ? { tone: 'crit', icon: 'stop', title: `${d.vehicleCode ?? ''} passou do tempo de espera`, text: `Cada hora a mais custa ${fmtMoney(d.centsPerHour)}, pela estimativa.` }
        : { tone: 'warn', icon: 'alert', title: `${d.vehicleCode ?? ''} precisa de doca`, text: `Espera há ${fmtMinutes(d.wait?.elapsedMinutes)}; o limite é de ${fmtMinutes(d.wait?.freeMinutes)}.` };
    case 'torre.yard.dock.status.changed.v1':
      return d.to === 'BLOCKED'
        ? { tone: 'warn', icon: 'lock', title: `${d.dockCode ?? 'Doca'} bloqueada`, text: d.justification ?? '' }
        : null;
    default:
      return null;
  }
}

export function Toasts() {
  const { subscribe } = useTorre();
  const [items, setItems] = useState([]);
  const seq = useRef(0);
  const inYard = usePathname() === '/patio';
  useEffect(
    () =>
      subscribe((e) => {
        // The yard screen shows its own alerts in place; a notice there would only cover a dock.
        const t = inYard && e.type.startsWith('torre.yard.') ? null : describe(e);
        if (!t) return;
        const id = ++seq.current;
        setItems((prev) => [{ id, ...t }, ...prev].slice(0, MAX));
        setTimeout(() => setItems((prev) => prev.filter((x) => x.id !== id)), LIFETIME_MS);
      }),
    [subscribe, inYard],
  );
  return (
    <div className="toasts" aria-live="polite">
      {items.map((t) => (
        <div key={t.id} className={`toast toast-${t.tone}`}>
          <Icon name={t.icon} />
          <div>
            <strong>{t.title}</strong>
            <span>{t.text}</span>
          </div>
        </div>
      ))}
    </div>
  );
}
