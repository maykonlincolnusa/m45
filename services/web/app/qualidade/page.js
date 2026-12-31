'use client';

import { fmtDateTime } from '@/lib/labels';
import { fmtSeconds } from '@/lib/occurrences';
import { HoldCard } from '../holds';
import { useData } from '../providers';
import { Icon, Loading, Panel, Stat } from '../ui';

function median(list) {
  if (list.length === 0) return undefined;
  const s = [...list].sort((a, b) => a - b);
  const m = s.length >> 1;
  return s.length % 2 ? s[m] : (s[m - 1] + s[m]) / 2;
}

/** Decisions already made, newest first, from the lots that left quarantine. */
function Decisions({ released, rejected }) {
  const list = [...(released.data?.holds ?? []), ...(rejected.data?.holds ?? [])]
    .filter((h) => h.decision)
    .sort((a, b) => (a.decision.decidedAt < b.decision.decidedAt ? 1 : -1));
  const of = released.data ? rejected : released;
  return (
    <Panel title="Últimas decisões">
      <Loading of={of} empty={list.length === 0 ? 'Nenhuma decisão ainda.' : null}>
        <div className="table-wrap">
          <table>
            <thead>
              <tr><th>Decisão</th><th>Lote</th><th>Zona</th><th>Quando</th><th>Quem</th><th>Justificativa</th></tr>
            </thead>
            <tbody>
              {list.slice(0, 12).map((h) => (
                <tr key={h.holdId}>
                  <td className={h.status === 'REJECTED' ? 'tone-crit' : 'tone-ok'}>
                    <Icon name={h.status === 'REJECTED' ? 'x' : 'check'} /> {h.status === 'REJECTED' ? 'Reprovado' : 'Liberado'}
                  </td>
                  <td className="mono">{h.lotNumber}</td>
                  <td>{h.zoneCode}</td>
                  <td className="small">{fmtDateTime(h.decision.decidedAt)}</td>
                  <td>{h.decision.decidedBy?.name ?? h.decision.decidedByName ?? '—'}</td>
                  <td className="small">{h.decision.justification}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Loading>
    </Panel>
  );
}

export default function QualityPage() {
  const on = { on: ['torre.inventory.'] };
  const open = useData('/api/holds?status=OPEN', on);
  const released = useData('/api/holds?status=RELEASED', on);
  const rejected = useData('/api/holds?status=REJECTED', on);
  const list = open.data?.holds;
  const done = [...(released.data?.holds ?? []), ...(rejected.data?.holds ?? [])];
  const took = median(done.filter((h) => h.decision && h.appliedAt).map((h) => (new Date(h.decision.decidedAt) - new Date(h.appliedAt)) / 1000));
  // The service answers at most 500 of each: at the cap, there may be more.
  const count = (d) => { const n = d.data?.holds?.length; return n === undefined ? '—' : n >= 500 ? '500+' : n; };
  return (
    <>
      <h1>Qualidade</h1>
      <p className="muted">Cada lote bloqueado espera uma decisão: liberar ou reprovar, sempre com justificativa e o nome de quem decidiu.</p>
      <div className="stats">
        <Stat label="esperando decisão" value={count(open)} tone={list?.length ? 'warn' : 'ok'} icon={list?.length ? 'clock' : 'check'} />
        <Stat label="liberados" value={count(released)} tone="ok" icon="check" />
        <Stat label="reprovados" value={count(rejected)} tone="muted" icon="x" />
        {took === undefined ? null : <Stat label="tempo típico até decidir" value={fmtSeconds(took)} tone="info" icon="clock" />}
      </div>
      <Panel title="Esperando decisão">
        <Loading of={open} empty={list?.length === 0 ? 'Nenhum lote esperando.' : null}>
          <div className="holds">
            {(list ?? []).map((h) => (
              <HoldCard key={h.holdId} hold={h} onDone={open.reload} decide />
            ))}
          </div>
        </Loading>
      </Panel>
      <Decisions released={released} rejected={rejected} />
    </>
  );
}
