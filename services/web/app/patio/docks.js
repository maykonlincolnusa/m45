'use client';

import { useState } from 'react';
import { DOCK_STATE, OPERATION, fmtMinutes, fmtMoney, fmtTonnes } from '@/lib/labels';
import { useTorre } from '../providers';
import { Badge, Icon } from '../ui';
import { ChangeError, ReasonForm, useChange } from './change';

function why(s, visit, passed) {
  if (s.reason === 'COST_OF_DELAY') return `Esperar mais uma hora custaria ${fmtMoney(s.avoidsCents)}, pela estimativa.`;
  if (s.reason === 'LONGEST_WAIT') return `É quem espera há mais tempo: ${fmtMinutes(visit.elapsedMinutes + passed)}.`;
  return `É quem tem menos folga para terminar no prazo: ${fmtMinutes(Math.max(0, visit.slackMinutes - passed))}.`;
}

function Suggestion({ suggestion, visit, passed, reload }) {
  const { can } = useTorre();
  const [refusing, setRefusing] = useState(false);
  const { run, busy, error } = useChange(reload);
  const path = `/api/yard/suggestions/${suggestion.suggestionId}/decision`;
  return (
    <div className="suggest">
      <p>
        <strong>
          TORRE sugere {suggestion.vehicleCode}
          {visit ? ` (${visit.vehicleTypeName}, ${fmtTonnes(visit.capacityKg)})` : ''}
        </strong>
        {visit ? <span className="small">{why(suggestion, visit, passed)}</span> : null}
      </p>
      {can('operator', 'manager') ? (
        <>
          <div className="buttons">
            <button type="button" className="ok" disabled={busy} onClick={() => run(path, { decision: 'APPROVED' })}
              aria-label={`Aprovar ${suggestion.vehicleCode} na ${suggestion.dockCode}`}>
              <Icon name="check" /> Aprovar
            </button>
            <button type="button" className="ghost" disabled={busy} aria-expanded={refusing} onClick={() => setRefusing(!refusing)}
              aria-label={`Recusar ${suggestion.vehicleCode} na ${suggestion.dockCode}`}>
              <Icon name="x" /> Recusar
            </button>
          </div>
          {refusing ? (
            <ReasonForm id={`r-${suggestion.suggestionId}`} label="Por que recusar?" button="Confirmar a recusa" icon="x" tone="danger" busy={busy}
              onSend={(justification) => run(path, { decision: 'REFUSED', justification })} />
          ) : null}
        </>
      ) : (
        <p className="muted small">
          <Icon name="lock" /> Quem aprova é a operação ou a gestão.
        </p>
      )}
      <ChangeError error={error} />
    </div>
  );
}

function Occupied({ visit, passed, remaining }) {
  return (
    <div className="dock-truck">
      <strong className="mono">{visit.vehicleCode}</strong>
      <span className="small">
        {visit.vehicleTypeName}, {fmtTonnes(visit.capacityKg)} · {OPERATION[visit.operation].toLowerCase()}
      </span>
      {visit.status === 'CALLED' ? (
        <span className={`small ${visit.callOverdue ? 'tone-warn' : 'muted'}`}>
          {visit.callOverdue ? <Icon name="alert" /> : null} {visit.callOverdue ? 'Chamado e ainda não encostou: confira com o motorista.' : 'A caminho da doca.'}
        </span>
      ) : (
        <span className="small muted">
          {remaining > 0 ? `Termina em ${fmtMinutes(remaining)}.` : `Passou ${fmtMinutes(-remaining)} do tempo previsto.`} No pátio há{' '}
          {fmtMinutes(visit.elapsedMinutes + passed)}.
        </span>
      )}
    </div>
  );
}

export function Dock({ dock, visit, suggestion, suggested, passed, remaining, reload }) {
  const { can } = useTorre();
  const { run, busy, error } = useChange(reload);
  const blocked = dock.status === 'BLOCKED';
  const state = visit ? visit.status : blocked ? 'BLOCKED' : 'FREE';
  const change = (status) => (justification) => run(`/api/yard/docks/${dock.code}/status`, { status, justification });
  return (
    <article className={`dock dock-${state.toLowerCase()}`} aria-label={dock.name}>
      <header>
        <div>
          <h3>{dock.name}</h3>
          <span className="muted small">
            {dock.code}
            {dock.refrigerated ? (
              <>
                {' · '}
                <Icon name="cold" /> refrigerada
              </>
            ) : null}
          </span>
        </div>
        <Badge status={state} map={DOCK_STATE} />
      </header>
      {visit ? <Occupied visit={visit} passed={passed} remaining={remaining} /> : null}
      {blocked ? (
        <p className="small tone-warn">
          <Icon name="lock" /> {visit ? 'Bloqueada para os próximos: ' : ''}
          {dock.reason}
        </p>
      ) : null}
      {suggestion ? <Suggestion suggestion={suggestion} visit={suggested} passed={passed} reload={reload} /> : null}
      {state === 'FREE' && !suggestion ? <p className="muted small">Nenhum caminhão esperando serve nesta doca agora.</p> : null}
      {can('manager') ? (
        <details className="more">
          <summary>{blocked ? 'Liberar a doca' : 'Bloquear a doca'}</summary>
          <ReasonForm id={`d-${dock.code}`} label={blocked ? 'O que foi resolvido?' : 'Motivo do bloqueio'} busy={busy}
            button={blocked ? 'Liberar doca' : 'Bloquear doca'} icon={blocked ? 'check' : 'lock'} tone={blocked ? 'ok' : 'danger'}
            onSend={change(blocked ? 'AVAILABLE' : 'BLOCKED')} />
        </details>
      ) : null}
      <ChangeError error={error} />
    </article>
  );
}
