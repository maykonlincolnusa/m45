'use client';

// The yard as the operation sees it: what each dock is doing and who should go next, then the trucks, first
// the ones that need a person now. Waiting time, risk and cost come from the service; between two answers
// the screen only moves the clock forward.

import Link from 'next/link';
import { VISIT_OUTCOME, YARD_SIM_COMMANDS, fmtDateTime, fmtDay, fmtMinutes, fmtMoney } from '@/lib/labels';
import { Feed } from '../feed';
import { useData, useNow } from '../providers';
import { Simulator } from '../simulator';
import { Loading, Notice, Panel, Stat } from '../ui';
import { CheckIn } from './checkin';
import { Dock } from './docks';
import { Truck } from './trucks';

const EVERY_MS = 3000;

/** Both readings of the rule, side by side: the screen never picks one. */
function Cost({ totals }) {
  const tone = totals.fromArrivalCents ? 'tone-crit' : 'tone-ok';
  return (
    <div className="stat cost">
      <span className="stat-label">
        Custo estimado da espera{totals.centsPerHour ? `, mais ${fmtMoney(totals.centsPerHour)} a cada hora` : ''}
      </span>
      <dl>
        <div>
          <dt>só as horas acima do limite</dt>
          <dd className={tone}>{fmtMoney(totals.excessCents)}</dd>
        </div>
        <div>
          <dt>contando desde a chegada</dt>
          <dd className={tone}>{fmtMoney(totals.fromArrivalCents)}</dd>
        </div>
      </dl>
    </div>
  );
}

function Rule({ rule, notice }) {
  return (
    <Panel title="Como o custo é estimado">
      <p>
        Até {fmtMinutes(rule.freeMinutes)} desde a chegada, nada é devido. Depois disso, a conta é por hora ou fração e por tonelada da
        capacidade total do veículo: {fmtMoney(rule.centsPerTonneHour)}, valor em vigor desde {fmtDay(rule.validFrom)}.
      </p>
      <p>
        A tela mostra duas contas, porque a regra pode ser lida de dois jeitos: a nota da ANTT fala nas horas que passam do limite, e o § 8 do
        art. 11 manda calcular desde a chegada.
      </p>
      <p className="muted small">Fonte: {rule.source}.</p>
      <p className="muted small">{notice}</p>
    </Panel>
  );
}

function Report() {
  const report = useData('/api/yard/report?hours=24', { on: ['torre.yard.visit.'], intervalMs: 30_000 });
  const history = useData('/api/yard/visits?status=DEPARTED&limit=8', { on: ['torre.yard.visit.'] });
  const r = report.data;
  const past = history.data?.visits ?? [];
  return (
    <Panel title="Últimas 24 horas">
      <Loading of={report}>
        {r && r.stays > 0 ? (
          <dl className="facts">
            <div>
              <dt>Dentro do limite</dt>
              <dd>
                {r.withinLimit} de {r.stays}
              </dd>
            </div>
            <div>
              <dt>Espera média até a doca</dt>
              <dd>{fmtMinutes(r.avgWaitMinutes)}</dd>
            </div>
            <div>
              <dt>Tempo médio na doca</dt>
              <dd>{fmtMinutes(r.avgDockMinutes)}</dd>
            </div>
            <div>
              <dt>9 em cada 10 ficaram até</dt>
              <dd>{fmtMinutes(r.p90StayMinutes)}</dd>
            </div>
            <div>
              <dt>Acima do limite (só o excedente)</dt>
              <dd>{fmtMoney(r.excessCents)}</dd>
            </div>
            <div>
              <dt>Acima do limite (desde a chegada)</dt>
              <dd>{fmtMoney(r.fromArrivalCents)}</dd>
            </div>
          </dl>
        ) : (
          <p className="muted">Nenhum caminhão terminou ainda.</p>
        )}
      </Loading>
      {past.length > 0 ? (
        <div className="table-wrap">
          <table>
            <thead>
              <tr><th>Permanência</th><th>Caminhão</th><th>Saída</th><th>Resultado</th><th className="num">Tempo</th><th className="num">Só o excedente</th></tr>
            </thead>
            <tbody>
              {past.map((v) => (
                <tr key={v.visitId}>
                  <td className="mono"><Link href={`/patio/${v.visitId}`}>{v.visitCode}</Link></td>
                  <td className="mono">{v.vehicleCode}</td>
                  <td className="small">{fmtDateTime(v.departedAt)}</td>
                  <td>{VISIT_OUTCOME[v.outcome] ?? '—'}</td>
                  <td className="num">{fmtMinutes(v.elapsedMinutes)}</td>
                  <td className="num">{fmtMoney(v.excessCents)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : null}
    </Panel>
  );
}

export default function YardPage() {
  const yard = useData('/api/yard', { on: ['torre.yard.', 'torre.orders.order.status.'], intervalMs: EVERY_MS });
  const now = useNow();
  const y = yard.data;
  const t = y?.totals;
  const speed = y?.clockSpeed ?? 1;
  // Yard minutes since the last answer. The machine's own clock is never compared with the server's.
  const passed = y && now ? Math.max(0, Math.floor(((now - yard.receivedAt) / 60_000) * speed)) : 0;
  const byId = new Map((y?.visits ?? []).map((v) => [v.visitId, v]));
  const bySuggestion = new Map((y?.suggestions ?? []).map((s) => [s.dockCode, s]));
  const remaining = (v) => (v?.expectedEndAt ? Math.round(((new Date(v.expectedEndAt) - new Date(y.at)) / 60_000) * speed) - passed : 0);
  return (
    <>
      <h1>Pátio e docas</h1>
      {speed > 1 ? (
        <Notice>
          Caminhões, leitores e chegadas são simulados, com relógio acelerado: 1 segundo aqui vale {fmtMinutes(speed / 60)} no pátio. O limite de{' '}
          {fmtMinutes(y.rule.freeMinutes)} e os valores são os da regra real.
        </Notice>
      ) : null}
      <Loading of={yard}>
        {y ? (
          <>
            <div className="stats yard-stats">
              <Stat label={`no pátio, ${t.waiting} aguardando doca`} value={t.inYard} tone="info" icon="truck" />
              <Stat label="perto do limite" value={t.atRisk} tone={t.atRisk ? 'warn' : 'ok'} icon={t.atRisk ? 'alert' : 'check'} />
              <Stat label={`acima de ${fmtMinutes(y.rule.freeMinutes)}`} value={t.exceeded} tone={t.exceeded ? 'crit' : 'ok'} icon={t.exceeded ? 'stop' : 'check'} />
              <Stat label="docas livres" value={`${t.freeDocks} de ${t.docks}`} tone={t.freeDocks ? 'ok' : 'warn'} icon={t.freeDocks ? 'check' : 'clock'} />
              <Cost totals={t} />
            </div>
            <Panel title="Docas">
              <div className="docks">
                {y.docks.map((d) => {
                  const s = bySuggestion.get(d.code);
                  return (
                    <Dock key={d.code} dock={d} visit={byId.get(d.visitId)} suggestion={s} suggested={byId.get(s?.visitId)} passed={passed}
                      remaining={remaining(byId.get(d.visitId))} reload={yard.reload} />
                  );
                })}
              </div>
            </Panel>
            <Panel title="Caminhões no pátio">
              {y.visits.length === 0 ? <p className="muted">Nenhum caminhão no pátio agora.</p> : null}
              {y.truncated ? <Notice tone="warn" icon="alert">Mostrando os {y.visits.length} caminhões mais urgentes, de {t.inYard}.</Notice> : null}
              <div className="trucks">
                {y.visits.map((v) => (
                  <Truck key={v.visitId} visit={v} docks={y.docks} passed={passed} reload={yard.reload} />
                ))}
              </div>
            </Panel>
            <div className="two">
              <div>
                <Simulator title="Simulador do pátio (só gestão)" commands={YARD_SIM_COMMANDS} />
                <CheckIn catalog={y.catalog} reload={yard.reload} />
                <Rule rule={y.rule} notice={y.notice} />
              </div>
              <Feed title="Eventos do pátio" match="torre.yard." />
            </div>
            <Report />
          </>
        ) : null}
      </Loading>
    </>
  );
}
