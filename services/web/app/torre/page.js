'use client';

import Link from 'next/link';
import { useState } from 'react';
import { EVENT_LABEL, SENSOR_STATUS, SIM_COMMANDS, ZONE_STATUS, fmtDuration, fmtTemp, fmtTime } from '@/lib/labels';
import { useData, useTorre } from '../providers';
import { Badge, Icon, Loading, Notice, Panel, Stat } from '../ui';

function zoneTemp(zone) {
  const live = zone.sensors.filter((s) => s.status === 'OK' && typeof s.celsius === 'number');
  if (live.length === 0) return null; // without signal there is no temperature to show
  return live.reduce((sum, s) => sum + s.celsius, 0) / live.length;
}

function ZoneCard({ zone, openHolds }) {
  const temp = zoneTemp(zone);
  const exc = zone.openExcursion;
  return (
    <article className={`zone tone-border-${ZONE_STATUS[zone.status]?.tone ?? 'muted'}`}>
      <header>
        <div>
          <h3>{zone.name}</h3>
          <span className="muted small">
            {zone.code} · faixa {zone.profile.minC} a {zone.profile.maxC} °C
          </span>
        </div>
        <Badge status={zone.status} map={ZONE_STATUS} />
      </header>
      <p className="temp">{temp === null ? 'sem leitura' : fmtTemp(temp)}</p>
      {exc ? (
        <Notice tone="crit" icon="stop">
          Fora da faixa desde {fmtTime(exc.firstOutOfRangeAt)} ({fmtDuration(exc.firstOutOfRangeAt, exc.closedAt)}), pico{' '}
          {fmtTemp(exc.peakC)}. <Link href={`/linha-do-tempo/${exc.excursionId}`}>Linha do tempo</Link>
        </Notice>
      ) : null}
      {zone.divergence?.active ? (
        <Notice tone="warn" icon="alert">
          Sensores divergem {fmtTemp(zone.divergence.deltaC)} (limite {fmtTemp(zone.divergence.limitC)})
        </Notice>
      ) : null}
      <ul className="sensors">
        {zone.sensors.map((s) => (
          <li key={s.sensorId}>
            <span className="mono">{s.sensorId}</span>
            <Badge status={s.status} map={SENSOR_STATUS} />
            <span className="mono">{s.status === 'OK' ? fmtTemp(s.celsius) : '—'}</span>
            {s.calibrationExpired ? (
              <span className="tone-warn small">
                <Icon name="clock" /> calibração vencida
              </span>
            ) : null}
          </li>
        ))}
      </ul>
      <footer>
        <span>
          <Icon name="lock" /> {openHolds} lote(s) em quarentena
        </span>
        <Link href={`/zonas/${zone.code}`}>Gráfico da zona</Link>
      </footer>
    </article>
  );
}

function Simulator() {
  const { api, can } = useTorre();
  const [message, setMessage] = useState(null);
  const status = useData('/api/simulator/status', { intervalMs: 10_000 });
  if (!can('manager')) return null;
  const run = async (c) => {
    setMessage(null);
    try {
      const r = await api.post('/api/simulator/commands', c.target ? { command: c.command, target: c.target } : { command: c.command });
      setMessage({ tone: 'ok', text: `Simulador: ${r.message}` });
      status.reload();
    } catch (err) {
      setMessage({ tone: 'crit', text: err.message });
    }
  };
  const outside = status.data?.outside;
  return (
    <Panel title="Simulador do galpão (só gestão)">
      <p className="muted small">
        Galpão e sensores são simulados. {outside ? `Temperatura externa real: ${fmtTemp(outside.celsius)} (${outside.source}).` : ''}
      </p>
      <div className="buttons">
        {SIM_COMMANDS.map((c) => (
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

function Feed() {
  const { feed } = useTorre();
  const items = feed.filter((e) => e.type !== 'torre.telemetry.zone.snapshot.v1').slice(0, 12);
  return (
    <Panel title="Eventos ao vivo">
      {items.length === 0 ? <p className="muted">Nenhum evento desde que a tela abriu.</p> : null}
      <ol className="feed">
        {items.map((e) => (
          <li key={e.id}>
            <span className="mono small">{fmtTime(e.time)}</span>
            <span>{EVENT_LABEL[e.type] ?? e.type}</span>
            <span className="muted small mono">{e.subject}</span>
          </li>
        ))}
      </ol>
    </Panel>
  );
}

export default function TorrePage() {
  const zones = useData('/api/zones', { on: ['torre.telemetry.'], intervalMs: 5000 });
  const holds = useData('/api/holds?status=OPEN', { on: ['torre.inventory.'] });
  const orders = useData('/api/orders?status=BLOCKED', { on: ['torre.orders.', 'torre.inventory.'] });
  const list = zones.data?.zones ?? [];
  const openHolds = holds.data?.holds ?? [];
  const excursions = list.filter((z) => z.openExcursion).length;
  const noSignal = list.flatMap((z) => z.sensors).filter((s) => s.status !== 'OK').length;
  const blocked = orders.data?.orders?.length ?? 0;
  return (
    <>
      <h1>Torre</h1>
      <div className="stats">
        <Stat label="excursões abertas" value={excursions} tone={excursions ? 'crit' : 'ok'} icon={excursions ? 'stop' : 'check'} />
        <Stat label="lotes em quarentena" value={openHolds.length} tone={openHolds.length ? 'warn' : 'ok'} icon="lock" href="/quarentena" />
        <Stat label="pedidos bloqueados" value={blocked} tone={blocked ? 'crit' : 'ok'} icon="lock" href="/pedidos?status=BLOCKED" />
        <Stat label="sensores sem sinal" value={noSignal} tone={noSignal ? 'warn' : 'ok'} icon={noSignal ? 'nosignal' : 'check'} />
      </div>
      <Loading error={zones.error} loading={zones.loading && !zones.data}>
        <div className="zones">
          {list.map((z) => (
            <ZoneCard key={z.code} zone={z} openHolds={openHolds.filter((h) => h.zoneCode === z.code).length} />
          ))}
        </div>
        {zones.data?.notice ? <p className="muted small">{zones.data.notice}</p> : null}
      </Loading>
      <div className="two">
        <Feed />
        <Simulator />
      </div>
    </>
  );
}
