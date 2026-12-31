'use client';

import Link from 'next/link';
import { fmtMinutes, fmtMoney, fmtTime } from '@/lib/labels';
import { SEVERITY, explain } from '@/lib/occurrences';
import { ChangeError, ReasonForm, useChange } from './patio/change';
import { useTorre } from './providers';
import { Badge, Icon } from './ui';

function age(iso, now) {
  return now ? `há ${fmtMinutes(Math.max(0, (now - new Date(iso)) / 60_000))}` : '';
}

/** Ending by hand: what no event ends, or, for management, a warning that does not need attention. */
function End({ o, run, busy }) {
  const { can } = useTorre();
  if (!o.manual && !can('manager')) return null;
  const path = `/api/alerts/occurrences/${o.occurrenceId}/close`;
  return (
    <details className="more">
      <summary>{o.manual ? 'Encerrar' : 'Descartar (só gestão)'}</summary>
      <ReasonForm id={`end-${o.occurrenceId}`} label={o.manual ? 'O que foi feito?' : 'Por que não precisa de atenção?'} button={o.manual ? 'Encerrar' : 'Descartar'}
        busy={busy} onSend={(justification) => run(path, { as: o.manual ? 'RESOLVED' : 'DISMISSED', justification })} />
    </details>
  );
}

/** One situation that needs a person. "Assumir" only says who is on it: nothing is released or moved. */
export function OccurrenceItem({ o, now, horizonMinutes, reload }) {
  const { run, busy, error } = useChange(reload);
  const e = explain(o);
  const related = [...new Set((o.related ?? []).map((r) => r.label))]; // the same lot may be in several positions
  return (
    <li className={`occ tone-border-${SEVERITY[o.severity]?.tone ?? 'muted'}`}>
      <div className="occ-main">
        <div className="occ-head">
          <Badge status={o.severity} map={SEVERITY} />
          <strong>{e.title}</strong>
        </div>
        {e.text ? <p>{e.text}</p> : null}
        <p className="muted small">
          <span className="mono">{o.code}</span> · desde {fmtTime(o.openedAt)}, {age(o.openedAt, now)}
          {o.lossCents ? ` · perde ${fmtMoney(o.lossCents)} nas próximas ${fmtMinutes(horizonMinutes)} se ninguém agir` : ''}
          {o.escalatedAt && o.status === 'OPEN' ? ' · ninguém assumiu a tempo e subiu para a gestão' : ''}
        </p>
        {related.length ? (
          <p className="small occ-related">
            Relacionado:{' '}
            {related.slice(0, 4).map((label) => (
              <span key={label} className="tag">{label}</span>
            ))}
            {related.length > 4 ? <span className="muted">e mais {related.length - 4}</span> : null}
          </p>
        ) : null}
        <End o={o} run={run} busy={busy} />
        <ChangeError error={error} />
      </div>
      <div className="occ-act">
        {o.status === 'OPEN' ? (
          <button type="button" disabled={busy} aria-label={`Assumir ${o.code}`} onClick={() => run(`/api/alerts/occurrences/${o.occurrenceId}/acknowledge`, {})}>
            <Icon name="check" /> Assumir
          </button>
        ) : (
          <span className="small tone-info">
            <Icon name="check" /> com {o.assigneeName}
          </span>
        )}
        {e.href ? <Link href={e.href}>{e.act}</Link> : null}
      </div>
    </li>
  );
}
