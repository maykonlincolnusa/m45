'use client';

import Link from 'next/link';
import { useState } from 'react';
import { NEXT_STEPS, OPERATION, ORDER_STATUS, STEP_LABEL, VISIT_STATUS, WAIT_RISK, fmtMinutes, fmtMoney, fmtTonnes } from '@/lib/labels';
import { useTorre } from '../providers';
import { Badge, Icon, Notice, WaitBar } from '../ui';
import { ChangeError, ReasonForm, useChange } from './change';

/** Sends a waiting truck to a dock the person chose, whatever TORRE suggested. */
function Call({ visit, docks, run, busy }) {
  const fit = docks.filter((d) => d.status === 'AVAILABLE' && !d.visitId && (d.refrigerated || !visit.refrigerated));
  const [choice, setChoice] = useState('');
  const dock = fit.some((d) => d.code === choice) ? choice : (fit[0]?.code ?? '');
  if (fit.length === 0) return <p className="muted small">Nenhuma doca livre serve para este caminhão agora.</p>;
  return (
    <div className="call">
      <select aria-label={`Doca para ${visit.vehicleCode}`} value={dock} onChange={(e) => setChoice(e.target.value)}>
        {fit.map((d) => (
          <option key={d.code} value={d.code}>
            {d.name}
          </option>
        ))}
      </select>
      <button type="button" disabled={busy} aria-label={`Chamar ${visit.vehicleCode} para a doca escolhida`}
        onClick={() => run(`/api/yard/visits/${visit.visitId}/call`, { dockCode: dock })}>
        <Icon name="bell" /> Chamar
      </button>
    </div>
  );
}

/** What a reader should have recorded and did not. */
function ByHand({ visit, docks, run, busy }) {
  const steps = NEXT_STEPS[visit.status] ?? [];
  const [step, setStep] = useState('');
  const [dock, setDock] = useState('');
  if (steps.length === 0) return null;
  const chosen = steps.includes(step) ? step : steps[0];
  const dockCode = dock || visit.dockCode || docks.find((d) => !d.visitId)?.code || '';
  return (
    <details className="more">
      <summary>Registrar à mão (leitor sem sinal)</summary>
      <ReasonForm id={`s-${visit.visitId}`} label="Por que à mão?" button="Registrar" busy={busy}
        onSend={(justification) =>
          run(`/api/yard/visits/${visit.visitId}/step`, { step: chosen, dockCode: chosen === 'DOCKED' ? dockCode : '', justification })}>
        <div className="call">
          <select aria-label={`Etapa de ${visit.vehicleCode}`} value={chosen} onChange={(e) => setStep(e.target.value)}>
            {steps.map((s) => (
              <option key={s} value={s}>
                {STEP_LABEL[s]}
              </option>
            ))}
          </select>
          {chosen === 'DOCKED' ? (
            <select aria-label="Em qual doca" value={dockCode} onChange={(e) => setDock(e.target.value)}>
              {docks.map((d) => (
                <option key={d.code} value={d.code}>
                  {d.name}
                </option>
              ))}
            </select>
          ) : null}
        </div>
      </ReasonForm>
    </details>
  );
}

function Money({ visit }) {
  if (visit.excessHours === 0) {
    return (
      <p className="small muted">
        Depois de {fmtMinutes(visit.freeMinutes)}, cada hora custa {fmtMoney(visit.centsPerHour)}.
      </p>
    );
  }
  return (
    <dl className="facts money">
      <div>
        <dt>Só as horas acima do limite</dt>
        <dd className="tone-crit">{fmtMoney(visit.excessCents)}</dd>
      </div>
      <div>
        <dt>Contando desde a chegada</dt>
        <dd className="tone-crit">{fmtMoney(visit.fromArrivalCents)}</dd>
      </div>
      <div>
        <dt>Cada hora a mais</dt>
        <dd>{fmtMoney(visit.centsPerHour)}</dd>
      </div>
    </dl>
  );
}

export function Truck({ visit, docks, passed, reload }) {
  const { can } = useTorre();
  const { run, busy, error } = useChange(reload);
  const operate = can('operator', 'manager');
  const running = !visit.releasedAt;
  const elapsed = visit.elapsedMinutes + (running ? passed : 0);
  const slack = visit.slackMinutes - passed;
  const risk = WAIT_RISK[visit.risk];
  const waiting = visit.status === 'WAITING' || visit.status === 'CALLED';
  return (
    <article className={`truck tone-border-${risk.tone}`} aria-label={visit.vehicleCode}>
      <header>
        <div>
          <h3 className="mono">{visit.vehicleCode}</h3>
          <span className="muted small">
            {visit.vehicleTypeName}, {fmtTonnes(visit.capacityKg)}
            {visit.refrigerated ? (
              <>
                {' · '}
                <Icon name="cold" /> refrigerado
              </>
            ) : null}
          </span>
        </div>
        <div className="badges">
          <Badge status={visit.risk} map={WAIT_RISK} />
          <Badge status={visit.status} map={VISIT_STATUS} />
        </div>
      </header>
      <p className="small">
        {OPERATION[visit.operation]} para {visit.ownerName}
        {visit.orderNumber ? (
          <>
            {' · pedido '}
            <span className="mono">{visit.orderNumber}</span>
            {visit.orderStatus ? ` (${(ORDER_STATUS[visit.orderStatus]?.label ?? visit.orderStatus).toLowerCase()})` : ''}
          </>
        ) : null}
        {visit.dockCode ? ` · ${visit.dockCode}` : ''}
      </p>
      <div className="wait-now">
        <strong>{fmtMinutes(elapsed)}</strong>
        <span className="muted small">
          de {fmtMinutes(visit.freeMinutes)}
          {!running ? ' · relógio parado na liberação' : waiting && slack >= 0 ? ` · encostar em até ${fmtMinutes(slack)}` : ''}
          {running && waiting && slack < 0 && visit.risk !== 'EXCEEDED' ? ' · já não termina no prazo' : ''}
        </span>
      </div>
      <WaitBar elapsed={elapsed} free={visit.freeMinutes} expected={waiting ? visit.expectedMinutes : 0} tone={risk.tone}
        label={`${visit.vehicleCode} no pátio há ${fmtMinutes(elapsed)}; o limite é de ${fmtMinutes(visit.freeMinutes)}`} />
      <Money visit={visit} />
      {visit.cargoHeld ? (
        <Notice tone="warn" icon="lock">
          Carga retida: o pedido está bloqueado. O caminhão não vai para a doca enquanto isso, e o relógio continua.
        </Notice>
      ) : null}
      {operate && visit.status === 'WAITING' && !visit.cargoHeld ? <Call visit={visit} docks={docks} run={run} busy={busy} /> : null}
      {operate ? <ByHand visit={visit} docks={docks} run={run} busy={busy} /> : null}
      <ChangeError error={error} />
      <footer>
        <span className="muted small">{visit.carrierName}</span>
        <Link href={`/patio/${visit.visitId}`}>Comprovante</Link>
      </footer>
    </article>
  );
}
