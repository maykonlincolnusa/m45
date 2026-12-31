'use client';

// The receipt of a stay: every step with who recorded it, the calculation in full, and the records of the
// audit trail that prove it. It is made to be printed or saved as PDF.

import Link from 'next/link';
import { use } from 'react';
import { brief } from '@/lib/describe';
import { OPERATION, STEP_LABEL, VISIT_OUTCOME, VISIT_STATUS, WAIT_RISK, fmtActor, fmtDateTime, fmtDay, fmtMinutes, fmtMoney, fmtTonnes } from '@/lib/labels';
import { useData, useTorre } from '../../providers';
import { Badge, Icon, Loading, Notice, Panel } from '../../ui';

const STEP = { ...STEP_LABEL, WAITING: 'Chegou à portaria', CALLED: 'Chamado para a doca' };

function stepLabel(s) {
  return s.to === 'WAITING' && s.from ? 'Chamada desfeita' : (STEP[s.to] ?? s.to);
}

function Formula({ title, hours, cents, visit, rule }) {
  return (
    <div>
      <dt>{title}</dt>
      <dd>
        {hours} h × {fmtTonnes(visit.capacityKg)} × {fmtMoney(rule.centsPerTonneHour)} = <strong>{fmtMoney(cents)}</strong>
      </dd>
    </div>
  );
}

function Calculation({ visit, rule, notice }) {
  return (
    <Panel title="Tempo de espera">
      <dl className="facts">
        <div>
          <dt>{visit.releasedAt ? 'Da chegada à liberação' : 'Desde a chegada, até agora'}</dt>
          <dd>{fmtMinutes(visit.elapsedMinutes)}</dd>
        </div>
        <div>
          <dt>Limite sem custo</dt>
          <dd>{fmtMinutes(visit.freeMinutes)}</dd>
        </div>
        <div>
          <dt>Situação</dt>
          <dd>
            <Badge status={visit.risk} map={WAIT_RISK} />
          </dd>
        </div>
      </dl>
      {visit.excessHours > 0 ? (
        <dl className="facts formula">
          <Formula title="Só as horas acima do limite" hours={visit.excessHours} cents={visit.excessCents} visit={visit} rule={rule} />
          <Formula title="Contando desde a chegada" hours={visit.fromArrivalHours} cents={visit.fromArrivalCents} visit={visit} rule={rule} />
        </dl>
      ) : (
        <p>Dentro do limite: nada a estimar.</p>
      )}
      <p className="muted small">
        Hora começada conta inteira. A tonelagem é a capacidade total do veículo. Valor de {fmtMoney(rule.centsPerTonneHour)} por tonelada e hora,
        em vigor desde {fmtDay(rule.validFrom)}. Fonte: {rule.source}.
      </p>
      {visit.clockSpeed > 1 ? (
        <p className="muted small">
          Relógio do pátio acelerado na demonstração: 1 segundo vale {fmtMinutes(visit.clockSpeed / 60)}. Os horários abaixo são os do relógio comum.
        </p>
      ) : null}
      <p className="muted small">{notice}</p>
    </Panel>
  );
}

function Steps({ steps }) {
  return (
    <Panel title="Etapas">
      <div className="table-wrap">
        <table>
          <thead>
            <tr><th>Horário</th><th>Etapa</th><th>Doca</th><th>Registrado por</th><th>Observação</th></tr>
          </thead>
          <tbody>
            {steps.map((s) => (
              <tr key={s.stepNo}>
                <td className="mono small">{fmtDateTime(s.at)}</td>
                <td>{stepLabel(s)}</td>
                <td className="mono">{s.dockCode ?? '—'}</td>
                <td>{fmtActor(s.recordedKind, s.recordedName)}</td>
                <td>{s.justification ?? '—'}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </Panel>
  );
}

function Evidence({ id }) {
  const { can } = useTorre();
  const trail = useData(`/api/timeline/${encodeURIComponent(id)}`, { on: ['torre.yard.'], intervalMs: 10_000 });
  const entries = trail.data?.entries ?? [];
  return (
    <Panel title="Registros na trilha de auditoria">
      <p className="small">
        Cada registro guarda o código SHA-256 do anterior. Mudar ou apagar um deles muda o código e quebra a cadeia a partir dali.
        {can('quality', 'manager') ? (
          <span className="no-print">
            {' '}
            <Link href="/auditoria">Conferir a cadeia</Link>.
          </span>
        ) : null}
      </p>
      <Loading of={trail} empty={entries.length === 0 ? 'Os registros chegam à trilha em alguns segundos.' : null}>
        <div className="table-wrap">
          <table>
            <thead>
              <tr><th className="num">Nº</th><th>Horário</th><th>Registro</th><th>Quem</th><th>SHA-256</th></tr>
            </thead>
            <tbody>
              {entries.map((e) => (
                <tr key={e.seq}>
                  <td className="num mono">{e.seq}</td>
                  <td className="mono small">{fmtDateTime(e.occurredAt)}</td>
                  <td>{brief(e)}</td>
                  <td>{fmtActor(e.actor?.kind, e.actor?.name)}</td>
                  <td className="mono hash">{e.hash}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Loading>
      <p className="small no-print">
        <Link href={`/linha-do-tempo/${id}`}>Ver a linha do tempo completa</Link>
      </p>
    </Panel>
  );
}

export default function ReceiptPage({ params }) {
  const { id } = use(params);
  const stay = useData(`/api/yard/visits/${encodeURIComponent(id)}`, { on: ['torre.yard.'], intervalMs: 3000 });
  const v = stay.data?.visit;
  return (
    <>
      <p className="small no-print">
        <Link href="/patio">Pátio e docas</Link> / comprovante
      </p>
      <Loading of={stay}>
        {v ? (
          <>
            <div className="receipt-head">
              <h1>Comprovante de permanência {v.visitCode}</h1>
              <button type="button" className="no-print" onClick={() => window.print()}>
                <Icon name="print" /> Imprimir ou salvar em PDF
              </button>
            </div>
            {v.status !== 'DEPARTED' ? (
              <Notice tone="warn" icon="clock">O caminhão ainda está no pátio: os números abaixo continuam mudando até a liberação.</Notice>
            ) : null}
            <Panel>
              <dl className="facts">
                <div><dt>Veículo</dt><dd className="mono">{v.vehicleCode}</dd></div>
                <div><dt>Tipo e capacidade</dt><dd>{v.vehicleTypeName}, {fmtTonnes(v.capacityKg)}{v.refrigerated ? ', refrigerado' : ''}</dd></div>
                <div><dt>Operação</dt><dd>{OPERATION[v.operation]}{v.orderNumber ? `, pedido ${v.orderNumber}` : ''}</dd></div>
                <div><dt>Depositante</dt><dd>{v.ownerName}</dd></div>
                <div><dt>Transportadora</dt><dd>{v.carrierName}</dd></div>
                <div><dt>Situação</dt><dd>{v.outcome ? VISIT_OUTCOME[v.outcome] : <Badge status={v.status} map={VISIT_STATUS} />}</dd></div>
              </dl>
            </Panel>
            <Calculation visit={v} rule={stay.data.rule} notice={stay.data.notice} />
            <Steps steps={stay.data.steps} />
            <Evidence id={id} />
          </>
        ) : null}
      </Loading>
    </>
  );
}
