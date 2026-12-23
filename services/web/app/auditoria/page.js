'use client';

import Link from 'next/link';
import { useState } from 'react';
import { qs } from '@/lib/api';
import { EVENT_LABEL, OUTCOME, fmtDateTime } from '@/lib/labels';
import { useData, useTorre } from '../providers';
import { Badge, Icon, Loading, Notice, Panel } from '../ui';

const PROBLEM = {
  MISSING: 'registro apagado',
  ALTERED: 'registro alterado',
  HASH_REWRITTEN: 'registro alterado com o hash recalculado',
  BROKEN_LINK: 'elo quebrado com o registro anterior',
};

function Verify() {
  const { api } = useTorre();
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState(null);
  const run = async () => {
    setBusy(true);
    try {
      setResult({ ok: true, body: await api.post('/api/audit/verify') });
    } catch (err) {
      setResult({ ok: false, error: err.message });
    } finally {
      setBusy(false);
    }
  };
  const r = result?.body;
  return (
    <Panel title="Integridade da trilha">
      <p className="muted small">
        Cada registro guarda o hash SHA-256 do anterior. A verificação refaz a cadeia inteira e aponta o primeiro registro
        quebrado. Adulteração detectável não quer dizer impossível: quem controla o banco inteiro pode reescrever a cadeia, e
        por isso o último hash também vai para o log a cada minuto.
      </p>
      <button type="button" className="primary" disabled={busy} onClick={run}>
        {busy ? 'Verificando…' : 'Verificar a cadeia agora'}
      </button>
      {result && !result.ok ? <Notice tone="crit" icon="alert">{result.error}</Notice> : null}
      {r?.valid ? (
        <Notice tone="ok" icon="check">
          Cadeia íntegra: {r.checked.toLocaleString('pt-BR')} registros conferidos em {r.durationMs} ms ({fmtDateTime(r.checkedAt)}).
        </Notice>
      ) : null}
      {r && !r.valid ? (
        <Notice tone="crit" icon="stop">
          Problema no registro nº {r.firstBroken?.seq}: {PROBLEM[r.firstBroken?.kind] ?? r.firstBroken?.kind}. {r.checked} registros
          conferidos antes dele.
        </Notice>
      ) : null}
    </Panel>
  );
}

export default function AuditPage() {
  const { can } = useTorre();
  const [form, setForm] = useState({ q: '', outcome: '', actorKind: '' });
  const [filter, setFilter] = useState({ q: '', outcome: '', actorKind: '', limit: 50 });
  const allowed = can('quality', 'manager');
  const entries = useData(allowed ? `/api/audit/entries${qs(filter)}` : null, { on: ['torre.'] });
  if (!allowed) {
    return (
      <>
        <h1>Auditoria</h1>
        <Notice tone="info" icon="lock">
          A busca e a verificação da trilha são dos perfis qualidade e gestão. A linha do tempo de cada excursão continua aberta a
          todos, pela Torre.
        </Notice>
      </>
    );
  }
  const list = entries.data?.entries ?? [];
  return (
    <>
      <h1>Auditoria</h1>
      <Verify />
      <form className="filters" role="search" onSubmit={(e) => { e.preventDefault(); setFilter({ ...form, q: form.q.trim(), limit: 50 }); }}>
        <label>
          Busca
          <input value={form.q} maxLength={100} onChange={(e) => setForm({ ...form, q: e.target.value })} />
        </label>
        <label>
          Resultado da ação
          <select value={form.outcome} onChange={(e) => setForm({ ...form, outcome: e.target.value })}>
            <option value="">Todos</option>
            {Object.entries(OUTCOME).map(([k, v]) => <option key={k} value={k}>{v.label}</option>)}
          </select>
        </label>
        <label>
          Autor
          <select value={form.actorKind} onChange={(e) => setForm({ ...form, actorKind: e.target.value })}>
            <option value="">Pessoas e sistemas</option>
            <option value="user">Só pessoas</option>
            <option value="system">Só sistemas</option>
          </select>
        </label>
        <button type="submit" className="primary">Buscar</button>
      </form>
      <Panel title="Registros (mais recentes primeiro)">
        <Loading error={entries.error} loading={entries.loading && !entries.data} empty={list.length === 0 ? 'Nenhum registro.' : null}>
          <div className="table-wrap">
            <table>
              <thead>
                <tr><th className="num">Nº</th><th>Quando</th><th>Evento</th><th>Autor</th><th>Alvo</th><th>Resultado</th><th /></tr>
              </thead>
              <tbody>
                {list.map((e) => (
                  <tr key={e.seq}>
                    <td className="num mono">{e.seq}</td>
                    <td className="small">{fmtDateTime(e.occurredAt)}</td>
                    <td>{EVENT_LABEL[e.type] ?? e.type}</td>
                    <td>{e.actor?.kind === 'user' ? <><Icon name="info" /> {e.actor.name}</> : <span className="muted">{e.actor?.name}</span>}</td>
                    <td className="mono small">{e.subject}</td>
                    <td>{e.outcome ? <Badge status={e.outcome} map={OUTCOME} /> : '—'}</td>
                    <td><Link href={`/linha-do-tempo/${e.correlationId}`}>Linha do tempo</Link></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Loading>
      </Panel>
    </>
  );
}
