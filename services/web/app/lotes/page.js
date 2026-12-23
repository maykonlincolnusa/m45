'use client';

import { useState } from 'react';
import { qs } from '@/lib/api';
import { LOT_STATUS, fmtDay } from '@/lib/labels';
import { useData } from '../providers';
import { Badge, Loading, Panel, Stat, StatusChips } from '../ui';

const ZONES = ['', 'CF-01', 'CF-02', 'SECA'];

export default function LotsPage() {
  const [form, setForm] = useState({ q: '', zone: '', status: '' });
  const [filter, setFilter] = useState(form);
  const lots = useData(`/api/lots${qs(filter)}`, { on: ['torre.inventory.'] });
  const list = lots.data?.balances ?? [];
  const sum = (k) => list.reduce((n, b) => n + (b[k] ?? 0), 0);
  const pickStatus = (status) => {
    setForm({ ...form, status });
    setFilter({ ...filter, status });
  };
  const submit = (e) => {
    e.preventDefault();
    setFilter({ ...form, q: form.q.trim() });
  };
  return (
    <>
      <h1>Lotes</h1>
      <form className="filters" onSubmit={submit} role="search">
        <label>
          Busca (lote, produto ou depositante)
          <input value={form.q} maxLength={100} onChange={(e) => setForm({ ...form, q: e.target.value })} />
        </label>
        <label>
          Zona
          <select value={form.zone} onChange={(e) => setForm({ ...form, zone: e.target.value })}>
            {ZONES.map((z) => <option key={z} value={z}>{z || 'Todas'}</option>)}
          </select>
        </label>
        <label>
          Situação
          <select value={form.status} onChange={(e) => setForm({ ...form, status: e.target.value })}>
            <option value="">Todas</option>
            {Object.entries(LOT_STATUS).map(([k, v]) => <option key={k} value={k}>{v.label}</option>)}
          </select>
        </label>
        <button type="submit" className="primary">Buscar</button>
      </form>
      {list.length ? (
        <div className="stats">
          <Stat label="saldos listados" value={list.length} icon="box" />
          <Stat label="unidades em estoque" value={sum('onHand').toLocaleString('pt-BR')} icon="box" />
          <Stat label="unidades disponíveis" value={sum('available').toLocaleString('pt-BR')} tone="ok" icon="check" />
          <Stat label="unidades reservadas" value={sum('reserved').toLocaleString('pt-BR')} tone="info" icon="truck" />
        </div>
      ) : null}
      <StatusChips items={list.map((b) => b.status)} map={LOT_STATUS} value={filter.status} onChange={pickStatus} />
      <Panel>
        <Loading error={lots.error} loading={lots.loading && !lots.data} empty={list.length === 0 ? 'Nenhum saldo encontrado.' : null}>
          <div className="table-wrap">
            <table>
              <thead>
                <tr><th>Lote</th><th>Produto</th><th>Depositante</th><th>Posição</th><th className="num">Saldo</th><th className="num">Reservado</th><th className="num">Disponível</th><th>Validade</th><th>Situação</th></tr>
              </thead>
              <tbody>
                {list.map((b) => (
                  <tr key={`${b.lotId}:${b.positionCode}`}>
                    <td className="mono">{b.lotNumber}</td>
                    <td>{b.productName}<br /><span className="muted small mono">{b.productSku}</span></td>
                    <td>{b.ownerName}</td>
                    <td className="mono">{b.positionCode}</td>
                    <td className="num">{b.onHand}</td>
                    <td className="num">{b.reserved}</td>
                    <td className="num">{b.available}</td>
                    <td>{fmtDay(b.expiresOn)}</td>
                    <td><Badge status={b.status} map={LOT_STATUS} /></td>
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
