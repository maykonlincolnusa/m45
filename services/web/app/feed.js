'use client';

import { brief } from '@/lib/describe';
import { fmtTime } from '@/lib/labels';
import { useTorre } from './providers';
import { Icon, Panel } from './ui';

function eventTone({ type, data }) {
  if (/excursion\.opened|shipment\.flagged|dlq/.test(type) || data?.level === 'EXCEEDED') return 'crit';
  if (/quarantine\.applied|sensor|divergence|wait\.alerted/.test(type)) return 'warn';
  if (type.includes('excursion.closed') || data?.decision === 'APPROVED' || data?.decision === 'RELEASED') return 'ok';
  return 'info';
}

function eventIcon(type) {
  if (type.includes('excursion')) return 'thermo';
  if (type.includes('quarantine')) return 'lock';
  if (type.includes('wait.alerted')) return 'clock';
  if (type.includes('yard')) return 'truck';
  if (type.includes('orders')) return 'list';
  if (type.includes('audit')) return 'shield';
  if (type.includes('sensor')) return 'nosignal';
  if (type.includes('movement')) return 'box';
  return 'info';
}

/** The last live events that arrived while the screen was open; match filters by the start of the type. */
export function Feed({ title = 'Eventos ao vivo', match = '' }) {
  const { feed } = useTorre();
  const items = feed.filter((e) => e.type.startsWith(match) && e.type !== 'torre.telemetry.zone.snapshot.v1').slice(0, 12);
  return (
    <Panel title={title}>
      {items.length === 0 ? <p className="muted">Nenhum evento desde que a tela abriu.</p> : null}
      <ol className="feed">
        {items.map((e) => (
          <li key={e.id} className={`feed-${eventTone(e)}`}>
            <span className="mono small">{fmtTime(e.time)}</span>
            <span>
              <Icon name={eventIcon(e.type)} /> {brief(e)}
            </span>
          </li>
        ))}
      </ol>
    </Panel>
  );
}
