'use client';

import Link from 'next/link';
import { useState } from 'react';
import { HOLD_STATUS, fmtDateTime, fmtDuration, fmtTemp, fmtTime } from '@/lib/labels';
import { useTorre } from './providers';
import { Badge, Icon, Notice } from './ui';

function Decision({ hold, onDone }) {
  const { api, can } = useTorre();
  const [text, setText] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState(null);
  if (!can('quality')) {
    return (
      <p className="muted small">
        <Icon name="lock" /> Liberar ou reprovar é exclusivo do perfil qualidade (a regra é conferida no servidor).
      </p>
    );
  }
  const decide = async (decision) => {
    setBusy(true);
    setError(null);
    try {
      await api.post(`/api/holds/${hold.holdId}/decision`, { decision, justification: text });
      onDone();
    } catch (err) {
      setError(err.message);
    } finally {
      setBusy(false);
    }
  };
  const ok = text.trim().length >= 10;
  return (
    <div className="decision">
      <label htmlFor={`j-${hold.holdId}`}>Justificativa (obrigatória, de 10 a 500 caracteres)</label>
      <textarea id={`j-${hold.holdId}`} value={text} maxLength={500} rows={2} onChange={(e) => setText(e.target.value)} />
      <div className="buttons">
        <button type="button" className="ok" disabled={busy || !ok} onClick={() => decide('RELEASED')}>
          <Icon name="check" /> Liberar lote
        </button>
        <button type="button" className="danger" disabled={busy || !ok} onClick={() => decide('REJECTED')}>
          <Icon name="x" /> Reprovar lote
        </button>
      </div>
      {error ? (
        <Notice tone="crit" icon="alert">
          {error}
        </Notice>
      ) : null}
    </div>
  );
}

/** One blocked balance and why. With `decide`, quality releases or rejects it here. */
export function HoldCard({ hold, onDone, decide = false }) {
  const e = hold.excursion ?? {};
  return (
    <article className="hold">
      <header>
        <div>
          <h3>
            {hold.productName} · lote {hold.lotNumber}
          </h3>
          <span className="muted small">
            {hold.ownerName} · posição {hold.positionCode} · {hold.quantity} un.
          </span>
        </div>
        <Badge status={hold.status} map={HOLD_STATUS} />
      </header>
      <dl className="facts">
        <div>
          <dt>Zona</dt>
          <dd>{hold.zoneCode}</dd>
        </div>
        <div>
          <dt>Fora da faixa desde</dt>
          <dd>{fmtTime(e.firstOutOfRangeAt)}</dd>
        </div>
        <div>
          <dt>Excursão aberta</dt>
          <dd>{fmtTime(e.openedAt)}</dd>
        </div>
        <div>
          <dt>Pico</dt>
          <dd>{fmtTemp(e.peakC)}</dd>
        </div>
        <div>
          <dt>Tempo fora</dt>
          <dd>{fmtDuration(e.firstOutOfRangeAt, e.backInRangeSince ?? e.closedAt)}</dd>
        </div>
        <div>
          <dt>Excursão</dt>
          <dd>{e.ended ? 'encerrada (o lote continua bloqueado)' : 'ainda aberta'}</dd>
        </div>
      </dl>
      <p className="small">
        <Link href={`/linha-do-tempo/${hold.excursionId}`}>Ver a linha do tempo da excursão</Link>
      </p>
      {hold.status === 'OPEN' ? (
        decide ? <Decision hold={hold} onDone={onDone} /> : <p className="small"><Link href="/qualidade">Decidir na tela da qualidade</Link></p>
      ) : hold.decision ? (
        <p className="small">
          Decisão de {hold.decision.decidedBy?.name ?? hold.decision.decidedByName ?? 'qualidade'} em {fmtDateTime(hold.decision.decidedAt)}:{' '}
          “{hold.decision.justification}”
        </p>
      ) : null}
    </article>
  );
}
