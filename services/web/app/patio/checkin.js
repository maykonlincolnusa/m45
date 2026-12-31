'use client';

import { useState } from 'react';
import { useTorre } from '../providers';
import { Notice, Panel } from '../ui';
import { ChangeError, ReasonForm, useChange } from './change';

const EMPTY = { vehicleCode: '', vehicleType: '', capacityKg: '', refrigerated: false, operation: 'UNLOAD', carrierCode: '', ownerId: '', orderNumber: '' };

/** An arrival the gate reader missed. The clock starts now: a past time typed by hand would prove nothing. */
export function CheckIn({ catalog, reload }) {
  const { can } = useTorre();
  const { run, busy, error } = useChange(reload);
  const [form, setForm] = useState(EMPTY);
  const [done, setDone] = useState(null);
  if (!can('operator', 'manager') || !catalog) return null;
  const first = {
    vehicleType: catalog.vehicleTypes[0]?.code, carrierCode: catalog.carriers[0]?.code, ownerId: catalog.owners[0]?.code,
  };
  const f = { ...form, vehicleType: form.vehicleType || first.vehicleType, carrierCode: form.carrierCode || first.carrierCode, ownerId: form.ownerId || first.ownerId };
  const standard = catalog.vehicleTypes.find((t) => t.code === f.vehicleType)?.capacityKg ?? 0;
  const set = (key) => (e) => setForm({ ...form, [key]: e.target.type === 'checkbox' ? e.target.checked : e.target.value });
  const options = (list) => list.map((x) => <option key={x.code} value={x.code}>{x.name}</option>);
  const send = async (justification) => {
    setDone(null);
    const ok = await run('/api/yard/visits', {
      ...f, vehicleCode: f.vehicleCode.trim().toUpperCase(), orderNumber: f.operation === 'LOAD' ? f.orderNumber.trim().toUpperCase() : '',
      capacityKg: Number(f.capacityKg) || standard, justification,
    });
    if (ok) {
      setDone(f.vehicleCode.trim().toUpperCase());
      setForm(EMPTY);
    }
    return ok;
  };
  return (
    <Panel title="Chegada à mão">
      <details className="more">
        <summary>O leitor da portaria não registrou a chegada</summary>
        <ReasonForm id="checkin-reason" label="Por que à mão?" button="Registrar a chegada" busy={busy} onSend={send}>
          <div className="filters">
            <label>
              Código do veículo
              <input value={form.vehicleCode} onChange={set('vehicleCode')} placeholder="CAM-201" maxLength={10} autoComplete="off" />
            </label>
            <label>
              Tipo
              <select value={f.vehicleType} onChange={set('vehicleType')}>{options(catalog.vehicleTypes)}</select>
            </label>
            <label>
              Capacidade total (kg)
              <input type="number" min={500} max={100000} step={1} value={form.capacityKg} onChange={set('capacityKg')} placeholder={String(standard)} />
            </label>
            <label>
              Operação
              <select value={f.operation} onChange={set('operation')}>
                <option value="UNLOAD">Descarregar</option>
                <option value="LOAD">Carregar</option>
              </select>
            </label>
            <label>
              Transportadora
              <select value={f.carrierCode} onChange={set('carrierCode')}>{options(catalog.carriers)}</select>
            </label>
            <label>
              Depositante
              <select value={f.ownerId} onChange={set('ownerId')}>{options(catalog.owners)}</select>
            </label>
            {f.operation === 'LOAD' ? (
              <label>
                Pedido (se houver)
                <input value={form.orderNumber} onChange={set('orderNumber')} placeholder="PED-000101" maxLength={14} autoComplete="off" />
              </label>
            ) : null}
            <label className="check">
              <input type="checkbox" checked={form.refrigerated} onChange={set('refrigerated')} /> Carga refrigerada
            </label>
          </div>
          <p className="muted small">Use o código interno do veículo. Placa e nome do motorista não entram no sistema.</p>
        </ReasonForm>
      </details>
      {done ? (
        <Notice tone="ok" icon="check">
          {done} está no pátio. O relógio começou agora.
        </Notice>
      ) : null}
      <ChangeError error={error} />
    </Panel>
  );
}
