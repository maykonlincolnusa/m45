'use client';

import Link from 'next/link';
import { use } from 'react';
import { describe } from '@/lib/describe';
import { EVENT_LABEL, OUTCOME, fmtDateTime } from '@/lib/labels';
import { useData } from '../../providers';
import { Badge, Loading, Panel } from '../../ui';

export default function TimelinePage({ params }) {
  const { id } = use(params);
  const timeline = useData(`/api/timeline/${encodeURIComponent(id)}`, { on: ['torre.'] });
  const entries = timeline.data?.entries ?? [];
  const stay = entries.some((e) => e.type.startsWith('torre.yard.'));
  return (
    <>
      <p className="small">
        {stay ? <Link href={`/patio/${id}`}>Comprovante da permanência</Link> : <Link href="/excursoes">Excursões</Link>} / linha do tempo
      </p>
      <h1>{stay ? 'Linha do tempo da permanência' : 'Linha do tempo da excursão'}</h1>
      <p className="muted small mono">{id}</p>
      <Panel>
        <Loading of={timeline} empty={entries.length === 0 ? 'Nada registrado ainda.' : null}>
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
