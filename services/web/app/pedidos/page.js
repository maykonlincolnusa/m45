'use client';

import { useSearchParams } from 'next/navigation';
import { Suspense, useState } from 'react';
import { qs } from '@/lib/api';
import { BLOCK_REASON, ORDER_ACTION, ORDER_STATUS, fmtDateTime } from '@/lib/labels';
import { useData, useTorre } from '../providers';
import { Badge, Loading, Notice, Panel, StatusChips } from '../ui';

function Orders() {
  const params = useSearchParams();
  const { api, can } = useTorre();
  const [status, setStatus] = useState(params.get('status') ?? '');
  const [result, setResult] = useState(null);
  const [busy, setBusy] = useState(null);
  const orders = useData(`/api/orders${qs({ status })}`, { on: ['torre.orders.', 'torre.inventory.quarantine.'] });
  const list = orders.data?.orders ?? [];
  const operate = can('operator', 'manager');
  const act = async (order, action) => {
    setBusy(`${order.orderId}:${action}`);
    setResult(null);
    try {
      await api.post(`/api/orders/${order.orderId}/${action}`);
      setResult({ tone: 'ok', text: `${order.orderNumber}: ${ORDER_ACTION[action].toLowerCase()} feito.` });
      orders.reload();
    } catch (err) {
      setResult({ tone: 'crit', text: `${order.orderNumber}: ${err.message}` });
    } finally {
      setBusy(null);
    }
  };
  return (
    <>
      <h1>Pedidos</h1>
      <div className="filters">
        <label>
          Situação
          <select value={status} onChange={(e) => setStatus(e.target.value)}>
            <option value="">Todas</option>
            {Object.entries(ORDER_STATUS).map(([k, v]) => <option key={k} value={k}>{v.label}</option>)}
          </select>
        </label>
      </div>
      <StatusChips items={list.map((o) => o.status)} map={ORDER_STATUS} value={status} onChange={setStatus} />
      {!operate ? <p className="muted small">As ações de pedido são do perfil operação ou gestão (conferido no servidor).</p> : null}
      {result ? <Notice tone={result.tone} icon={result.tone === 'ok' ? 'check' : 'alert'}>{result.text}</Notice> : null}
      <Panel>
        <Loading error={orders.error} loading={orders.loading && !orders.data} empty={list.length === 0 ? 'Nenhum pedido nesta situação.' : null}>
          <div className="table-wrap">
            <table>
              <thead>
                <tr><th>Pedido</th><th>Depositante</th><th>Situação</th><th>Motivo do bloqueio</th><th>Doca</th><th>Destino</th><th className="num">Unid.</th><th>Atualizado</th><th>Ações</th></tr>
              </thead>
              <tbody>
                {list.map((o) => (
                  <tr key={o.orderId}>
                    <td className="mono">{o.orderNumber}</td>
                    <td className="mono">{o.ownerId}</td>
                    <td><Badge status={o.status} map={ORDER_STATUS} /></td>
                    <td>{o.blockCode ? BLOCK_REASON[o.blockCode] ?? o.blockCode : '—'}</td>
                    <td className="mono">{o.dockCode ?? '—'}</td>
                    <td>{o.destination ? `${o.destination.city}/${o.destination.state}` : '—'}</td>
                    <td className="num">{o.units}</td>
                    <td className="small">{fmtDateTime(o.updatedAt)}</td>
                    <td>
                      <div className="buttons compact">
                        {operate
                          ? (o.actions ?? []).map((a) => (
                            <button key={a} type="button" className={a === 'cancel' ? 'danger' : undefined} disabled={busy !== null}
                              onClick={() => act(o, a)}>
                              {ORDER_ACTION[a] ?? a}
                            </button>
                          ))
                          : null}
                      </div>
                    </td>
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

export default function OrdersPage() {
  return (
    <Suspense>
      <Orders />
    </Suspense>
  );
}
