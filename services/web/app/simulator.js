'use client';

import { useState } from 'react';
import { useTorre } from './providers';
import { Notice, Panel } from './ui';

/** Commands of the simulator, for the manager. What they cause in the services is real. */
export function Simulator({ title, commands }) {
  const { api, can } = useTorre();
  const [message, setMessage] = useState(null);
  if (!can('manager')) return null;
  const run = async (c) => {
    setMessage(null);
    try {
      const r = await api.post('/api/simulator/commands', c.target ? { command: c.command, target: c.target } : { command: c.command });
      setMessage({ tone: 'ok', text: `Simulador: ${r.message}` });
    } catch (err) {
      setMessage({ tone: 'crit', text: err.message });
    }
  };
  return (
    <Panel title={title}>
      <p className="muted small">
        Galpão, sensores e caminhões são simulados. Serviços, eventos, bloqueios e trilha são reais.
      </p>
      <div className="buttons">
        {commands.map((c) => (
          <button key={c.label} type="button" onClick={() => run(c)}>
            {c.label}
          </button>
        ))}
      </div>
      {message ? (
        <Notice tone={message.tone} icon={message.tone === 'ok' ? 'check' : 'alert'}>
          {message.text}
        </Notice>
      ) : null}
    </Panel>
  );
}
