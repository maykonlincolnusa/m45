'use client';

// Failures of every domain in one page: what happened, what is still open, how long it took, and what could
// not be checked. A domain whose service is down is never shown as "no failure".

import Link from 'next/link';
import { useState } from 'react';
import { fmtDateTime } from '@/lib/labels';
import { AREAS, CLOSED_AS, OCCURRENCE_STATUS, SEVERITY, explain, fmtSeconds, stageName, watched } from '@/lib/occurrences';
import { useData } from '../providers';
import { Badge, Icon, Loading, Notice, Panel, Stat } from '../ui';

const PERIODS = [
  { hours: 1, label: '1 hora' },
  { hours: 24, label: '24 horas' },
  { hours: 168, label: '7 dias' },
  { hours: 720, label: '30 dias' },
];

const max = (list) => (list.length ? Math.max(...list) : null);

function summarize(area, report) {
  const lines = report.lines.filter(area.of);
  const sum = (key) => lines.reduce((a, l) => a + l[key], 0);
  return {
    area,
    status: watched(area, report.services),
    opened: sum('opened'), openNow: sum('openNow'), unassigned: sum('unassigned'), escalated: sum('escalated'),
    // The most frequent kind speaks for the domain: a median cannot be added up from several medians.
    typical: [...lines].sort((a, b) => b.opened - a.opened).find((l) => l.medianCloseSeconds !== null)?.medianCloseSeconds ?? null,
    longest: max(lines.map((l) => l.longestSeconds).filter((s) => s !== null)),
    points: lines.reduce((acc, l) => acc.map((n, i) => n + l.points[i]), Array(24).fill(0)),
  };
}

function State({ row }) {
  if (row.status !== 'UP') {
    return <span className="badge tone-warn"><Icon name="nosignal" /> <span>Não conferido: serviço sem resposta</span></span>;
  }
  if (row.openNow) return <span className="badge tone-crit"><Icon name="alert" /> <span>{row.openNow} em aberto</span></span>;
  if (row.opened) return <span className="badge tone-ok"><Icon name="check" /> <span>Tudo encerrado</span></span>;
  return <span className="badge tone-ok"><Icon name="check" /> <span>Sem falha no período</span></span>;
}

/** When the failures began. Every row uses the same scale, so the heights can be compared. */
function Bars({ points, top, report, title }) {
  const W = 168;
  const H = 32;
  const step = W / points.length;
  const at = (i) => fmtDateTime(new Date(new Date(report.since).getTime() + i * report.pointSeconds * 1000).toISOString());
  return (
    <svg className="bars" viewBox={`0 0 ${W} ${H}`} width={W} height={H} role="img" aria-label={`${title}: ${points.reduce((a, b) => a + b, 0)} no período`}>
      <line className="bars-base" x1="0" x2={W} y1={H - 0.5} y2={H - 0.5} />
      {points.map((n, i) => (
        <g key={i}>
          {n ? <rect className="bar" x={i * step + 1} width={step - 2} y={H - 1 - Math.max(3, (n / top) * (H - 4))} height={Math.max(3, (n / top) * (H - 4))} rx="1.5" /> : null}
          <rect className="bar-hit" x={i * step} width={step} y="0" height={H}>
            <title>{`${n} a partir de ${at(i)}`}</title>
          </rect>
        </g>
      ))}
    </svg>
  );
}

function Limits({ report }) {
  const slow = report.learning ?? [];
  return (
    <Panel title="O que este relatório confere, e o que não confere">
      <ul className="plain">
        {AREAS.map((a) => (
          <li key={a.key}><strong>{a.title}:</strong> {a.watches}.</li>
        ))}
      </ul>
      <p>
        “Mais lento que o normal” é aprendido com os casos já concluídos: a mediana e o quanto os casos costumam variar. Com menos de{' '}
        {report.minSamples} casos, nada é apontado.
      </p>
      {slow.length ? (
        <p className="small">
          {slow.map((l) => (
            <span key={l.stage} className="tag">
              {stageName(l.stage)}: {l.samples >= report.minSamples ? `${l.samples} casos, vigiado` : `${l.samples} de ${report.minSamples} casos, aprendendo`}
            </span>
          ))}
        </p>
      ) : (
        <p className="muted small">Ainda não há nenhum caso concluído para aprender.</p>
      )}
      <p className="muted small">
        Uma falha que não está nesta lista não aparece aqui. A central acompanha esta instalação desde {fmtDateTime(report.watchingSince)}.
      </p>
    </Panel>
  );
}

function History() {
  const [status, setStatus] = useState('');
  const data = useData(`/api/alerts/occurrences?limit=50${status ? `&status=${status}` : ''}`, { on: ['torre.alerts.'] });
  const list = data.data?.occurrences ?? [];
  return (
    <Panel title="Últimas ocorrências" actions={[['', 'Todas'], ['OPEN', 'Sem ninguém'], ['ACKNOWLEDGED', 'Assumidas'], ['CLOSED', 'Encerradas']].map(([s, label]) => (
      <button key={s} type="button" className={s === status ? 'active' : 'ghost'} onClick={() => setStatus(s)}>{label}</button>
    ))}>
      <Loading of={data} empty={list.length === 0 ? 'Nenhuma ocorrência nesta lista.' : null}>
        <div className="table-wrap">
          <table>
            <thead>
              <tr><th>Código</th><th>Gravidade</th><th>O que houve</th><th>Começou</th><th>Durou</th><th>Situação</th></tr>
            </thead>
            <tbody>
              {list.map((o) => {
                const e = explain(o);
                return (
                  <tr key={o.occurrenceId}>
                    <td className="mono">{o.code}</td>
                    <td><Badge status={o.severity} map={SEVERITY} /></td>
                    <td>{e.href ? <Link href={e.href}>{e.title}</Link> : e.title}</td>
                    <td className="small">{fmtDateTime(o.openedAt)}</td>
                    <td className="small">{o.closedAt ? fmtSeconds((new Date(o.closedAt) - new Date(o.openedAt)) / 1000) : 'em aberto'}</td>
                    <td className="small">
                      {o.status === 'CLOSED' ? CLOSED_AS[o.closedAs] : o.status === 'ACKNOWLEDGED' ? `com ${o.assigneeName}` : OCCURRENCE_STATUS.OPEN.label.toLowerCase()}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </Loading>
    </Panel>
  );
}

export default function ReportPage() {
  const [hours, setHours] = useState(24);
  const report = useData(`/api/alerts/report?hours=${hours}`, { on: ['torre.alerts.'], intervalMs: 15_000 });
  const r = report.data;
  const rows = r ? AREAS.map((a) => summarize(a, r)) : [];
  const top = Math.max(1, ...rows.flatMap((x) => x.points));
  const unchecked = rows.filter((x) => x.status !== 'UP');
  return (
    <>
      <div className="receipt-head">
        <h1>Relatório de falhas</h1>
        <div className="buttons compact no-print">
          {PERIODS.map((p) => (
            <button key={p.hours} type="button" className={p.hours === hours ? 'active' : 'ghost'} onClick={() => setHours(p.hours)}>{p.label}</button>
          ))}
          <button type="button" onClick={() => window.print()}><Icon name="print" /> Imprimir</button>
        </div>
      </div>
      <Loading of={report}>
        {r ? (
          <>
            <div className="stats">
              <Stat label="falhas no período" value={r.totals.opened.toLocaleString('pt-BR')} tone="info" icon="list" />
              <Stat label="em aberto agora" value={r.totals.openNow} tone={r.totals.openNow ? 'crit' : 'ok'} icon={r.totals.openNow ? 'alert' : 'check'} />
              <Stat label="sem ninguém cuidando" value={r.totals.unassigned} tone={r.totals.unassigned ? 'warn' : 'ok'} icon={r.totals.unassigned ? 'clock' : 'check'} />
              <Stat label="tempo típico até assumir" value={fmtSeconds(r.totals.medianAckSeconds)} tone="muted" icon="clock" />
              <Stat label="tempo típico até encerrar" value={fmtSeconds(r.totals.medianCloseSeconds)} tone="muted" icon="clock" />
            </div>
            {unchecked.length ? (
              <Notice tone="warn" icon="nosignal">
                Sem conferência agora: {unchecked.map((x) => x.area.title).join(', ')}. Falta de notícia não quer dizer que está tudo bem.
              </Notice>
            ) : null}
            <Panel title="Falhas por domínio">
              <div className="table-wrap">
                <table className="areas">
                  <thead>
                    <tr>
                      <th>Domínio</th><th>Situação</th><th className="num">No período</th><th className="num">Sem ninguém</th><th className="num">Foram à gestão</th>
                      <th className="num">Duração típica</th><th className="num">Mais longa</th><th>Quando começaram</th>
                    </tr>
                  </thead>
                  <tbody>
                    {rows.map((x) => (
                      <tr key={x.area.key}>
                        <td><Icon name={x.area.icon} /> {x.area.href ? <Link href={x.area.href}>{x.area.title}</Link> : x.area.title}</td>
                        <td><State row={x} /></td>
                        <td className="num">{x.opened.toLocaleString('pt-BR')}</td>
                        <td className="num">{x.unassigned}</td>
                        <td className="num">{x.escalated}</td>
                        <td className="num">{fmtSeconds(x.typical)}</td>
                        <td className="num">{fmtSeconds(x.longest)}</td>
                        <td><Bars points={x.points} top={top} report={r} title={x.area.title} /></td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              <p className="muted small">Barras mais altas, mais falhas. Todas as linhas usam a mesma escala; passe o mouse para ver o número e a hora.</p>
            </Panel>
            <Limits report={r} />
          </>
        ) : null}
      </Loading>
      <History />
    </>
  );
}
