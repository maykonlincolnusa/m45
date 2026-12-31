'use client';

import Link from 'next/link';
import { useState } from 'react';
import { fmtDateTime, fmtDuration, fmtTemp, fmtTime } from '@/lib/labels';
import { useData } from '../providers';
import { Icon, Loading, Panel } from '../ui';

const TABS = [
  { status: '', label: 'Todas' },
  { status: 'OPEN', label: 'Abertas agora' },
  { status: 'CLOSED', label: 'Encerradas' },
];

export default function ExcursionsPage() {
  const [status, setStatus] = useState('');
  const data = useData(`/api/excursions?limit=100${status ? `&status=${status}` : ''}`, { on: ['torre.telemetry.excursion.'] });
  const list = data.data?.excursions ?? [];
  return (
    <>
      <h1>Excursões</h1>
      <p className="muted">
        Uma excursão é quando a zona fica fora da faixa por mais tempo que o permitido. Ela bloqueia os lotes da zona na hora.
      </p>
      <div className="tabs" role="tablist">
        {TABS.map((t) => (
          <button key={t.status} type="button" role="tab" aria-selected={status === t.status} className={status === t.status ? 'active' : undefined}
            onClick={() => setStatus(t.status)}>
            {t.label}
          </button>
        ))}
      </div>
      <Panel>
        <Loading of={data} empty={list.length === 0 ? 'Nenhuma excursão nesta lista.' : null}>
          <div className="table-wrap">
            <table>
              <thead>
                <tr><th>Situação</th><th>Zona</th><th>Faixa</th><th>Fora desde</th><th>Abertura</th><th className="num">Pico</th><th>Tempo fora</th><th /></tr>
              </thead>
              <tbody>
                {list.map((e) => (
                  <tr key={e.excursionId}>
                    <td className={e.status === 'OPEN' ? 'tone-crit' : 'tone-muted'}>
                      <Icon name={e.status === 'OPEN' ? 'stop' : 'check'} /> {e.status === 'OPEN' ? 'Aberta' : 'Encerrada'}
                    </td>
                    <td><Link href={`/zonas/${e.zoneCode}`}>{e.zoneCode}</Link></td>
                    <td className="small">{e.minC} a {e.maxC} °C</td>
                    <td className="small">{fmtDateTime(e.firstOutOfRangeAt)}</td>
                    <td className="small">{fmtTime(e.openedAt)}</td>
                    <td className="num">{fmtTemp(e.peakC)}</td>
                    <td>{fmtDuration(e.firstOutOfRangeAt, e.backInRangeSince ?? e.closedAt)}</td>
                    <td><Link href={`/linha-do-tempo/${e.excursionId}`}>Linha do tempo</Link></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Loading>
      </Panel>
    </>
  );
}
