'use client';

// The home of the operation: what needs a person now, in the order to solve it, whatever the domain.

import Link from 'next/link';
import { useState } from 'react';
import { fmtMoney } from '@/lib/labels';
import { SERVICE } from '@/lib/occurrences';
import { Feed } from '../feed';
import { OccurrenceItem } from '../occurrences';
import { useData, useNow } from '../providers';
import { Icon, Loading, Notice, Panel, Stat } from '../ui';

const SHOWN = 8;

const STEP_TONE = { idle: 'muted', active: 'crit', wait: 'warn', done: 'ok' };

const SILENT = { state: 'idle', text: 'sem resposta do serviço' };

/** The incident as a chain: each step reads the state the services report now. Undefined: no answer yet. */
function IncidentFlow({ zones, holds, blocked, chain }) {
  const out = (zones ?? []).filter((z) => z.status === 'OUT_OF_RANGE' || z.status === 'EXCURSION');
  const exc = (zones ?? []).filter((z) => z.openExcursion);
  const steps = [
    {
      title: 'Temperatura', href: '/temperatura', icon: 'thermo', state: out.length ? 'active' : 'done',
      text: out.length ? `${out.map((z) => z.code).join(', ')} fora da faixa` : 'todas as zonas na faixa',
      ...(zones ? {} : SILENT),
    },
    {
      title: 'Excursão', href: '/excursoes', icon: 'stop', state: exc.length ? 'active' : 'idle',
      text: exc.length ? `aberta em ${exc.map((z) => z.code).join(', ')}` : 'nenhuma aberta',
      ...(zones ? {} : SILENT),
    },
    {
      title: 'Quarentena', href: '/quarentena', icon: 'lock', state: holds ? 'wait' : 'idle',
      text: holds ? `${holds} saldo(s) bloqueados` : 'nenhum saldo bloqueado',
      ...(holds === undefined ? SILENT : {}),
    },
    {
      title: 'Pedidos', href: '/pedidos', icon: 'list', state: blocked ? 'active' : 'idle',
      text: blocked ? `${blocked} retido(s) antes da expedição` : 'nenhum retido',
      ...(blocked === undefined ? SILENT : {}),
    },
    {
      title: 'Qualidade', icon: 'check', state: holds ? 'wait' : 'done',
      text: holds ? 'decisão pendente, com justificativa' : 'nada pendente', href: '/qualidade',
      ...(holds === undefined ? SILENT : {}),
    },
    {
      title: 'Auditoria', icon: 'shield', state: chain === false ? 'active' : 'done', href: '/auditoria',
      text: chain === false ? 'trilha alterada: um registro não confere' : 'trilha conferida, sem alteração',
      ...(chain === undefined ? SILENT : {}),
    },
  ];
  return (
    <Panel title="Fluxo do incidente" className="flow-panel">
      <ol className="flow">
        {steps.map((st, i) => {
          const body = (
            <>
              <span className={`flow-icon tone-${STEP_TONE[st.state]}`}>
                <Icon name={st.icon} />
              </span>
              <span className="flow-title">
                {i + 1}. {st.title}
              </span>
              <span className="flow-text small">{st.text}</span>
            </>
          );
          return (
            <li key={st.title} className={`flow-step flow-${st.state}`}>
              {st.href ? <Link href={st.href}>{body}</Link> : body}
            </li>
          );
        })}
      </ol>
    </Panel>
  );
}

/** The numbers of the central. Without an answer they are unknown, never zero. */
function Numbers({ board }) {
  const t = board?.totals;
  const services = board?.services ?? [];
  const up = services.filter((s) => s.status === 'UP').length;
  const stat = (label, value, tone, icon) => (
    <Stat label={label} value={t ? value : '—'} tone={t ? (tone ?? 'ok') : 'muted'} icon={t ? (tone ? icon : 'check') : 'nosignal'} />
  );
  return (
    <div className="stats">
      {stat('custo correndo agora, por hora', fmtMoney(t?.centsPerHour ?? 0), t?.centsPerHour ? 'crit' : null, 'clock')}
      {stat('ocorrências críticas', t?.critical, t?.critical ? 'crit' : null, 'stop')}
      {stat('sem ninguém cuidando', t?.unassigned, t?.unassigned ? 'warn' : null, 'alert')}
      {stat('serviços no ar', `${up} de ${services.length}`, up < services.length ? 'crit' : null, 'nosignal')}
    </div>
  );
}

export default function TorrePage() {
  const board = useData('/api/alerts/board', { on: ['torre.alerts.'], intervalMs: 5000 });
  const zones = useData('/api/zones', { on: ['torre.telemetry.'], intervalMs: 5000 });
  const holds = useData('/api/holds?status=OPEN', { on: ['torre.inventory.'] });
  const orders = useData('/api/orders?status=BLOCKED', { on: ['torre.orders.', 'torre.inventory.'] });
  const now = useNow();
  const [all, setAll] = useState(false);
  const b = board.data;
  const list = b?.occurrences ?? [];
  const audit = b?.services.find((s) => s.name === 'audit');
  const chain = audit?.status === 'UP' ? !audit.missing.includes('chain') : undefined;
  const down = (b?.services ?? []).filter((s) => s.status === 'DOWN');
  return (
    <>
      <h1>Torre</h1>
      <Numbers board={b} />
      {down.length ? (
        <Notice tone="crit" icon="stop">
          Fora do ar: {down.map((s) => SERVICE[s.name] ?? s.name).join(', ')}. O que a tela mostra desses serviços pode estar desatualizado.
        </Notice>
      ) : null}
      <IncidentFlow zones={zones.data?.zones} holds={holds.data?.holds?.length} blocked={orders.data?.orders?.length} chain={chain} />
      <Panel title="O que resolver primeiro" actions={<Link href="/relatorio">Relatório por domínio</Link>}>
        <Loading of={board} empty={list.length === 0 ? 'Nada precisa de atenção agora.' : null}>
          <ol className="occs">
            {(all ? list : list.slice(0, SHOWN)).map((o) => (
              <OccurrenceItem key={o.occurrenceId} o={o} now={now} horizonMinutes={b.horizonMinutes} reload={board.reload} />
            ))}
          </ol>
          {list.length > SHOWN ? (
            <button type="button" className="ghost" onClick={() => setAll(!all)}>
              <Icon name="list" /> {all ? 'Mostrar só as primeiras' : `Mostrar as ${list.length}`}
            </button>
          ) : null}
          {b?.truncated ? <p className="muted small">São {b.totals.open} abertas; aqui estão as {list.length} mais urgentes.</p> : null}
        </Loading>
      </Panel>
      <Feed />
    </>
  );
}
