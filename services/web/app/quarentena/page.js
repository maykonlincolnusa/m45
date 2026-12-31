'use client';

import { useState } from 'react';
import { HoldCard } from '../holds';
import { useData } from '../providers';
import { Loading, Panel } from '../ui';

const TABS = [
  { status: 'OPEN', label: 'Bloqueados agora' },
  { status: 'RELEASED', label: 'Liberados' },
  { status: 'REJECTED', label: 'Reprovados' },
];

export default function QuarantinePage() {
  const [status, setStatus] = useState('OPEN');
  const holds = useData(`/api/holds?status=${status}`, { on: ['torre.inventory.'] });
  const list = holds.data?.holds ?? [];
  return (
    <>
      <h1>Quarentena</h1>
      <p className="muted">
        O que está bloqueado, onde e por quê. O fim de uma excursão não libera lote: ele só sai daqui por decisão da qualidade.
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
        <Loading of={holds} empty={list.length === 0 ? 'Nenhum lote nesta lista.' : null}>
          <div className="holds">
            {list.map((h) => (
              <HoldCard key={h.holdId} hold={h} onDone={holds.reload} />
            ))}
          </div>
        </Loading>
      </Panel>
    </>
  );
}
