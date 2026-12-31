'use client';

// TV mode (docs/decisoes/0020-modo-tv.md): a read-only wall display, without login. It shows only zones,
// temperatures, statuses and counters, refreshed every 5 s. No names, no lot, order or truck numbers, no
// amounts, no buttons: nothing on this screen changes anything.

import { useEffect, useState } from 'react';
import { ZONE_STATUS, fmtTemp, fmtTime } from '@/lib/labels';
import { useTorre } from '../providers';
import { Badge, Icon, Notice } from '../ui';

const EVERY_MS = 5_000;
const STALE_AFTER_MS = 20_000;

function count(n, cap) {
  return n >= cap ? `${cap}+` : String(n);
}

function Total({ label, value, tone, icon }) {
  return (
    <div className="tv-total">
      <span className={`tv-total-value tone-${tone}`}>
        <Icon name={icon} /> {value}
      </span>
      <span className="tv-total-label">{label}</span>
    </div>
  );
}

function Yard({ yard }) {
  if (!yard) {
    return (
      <Notice tone="warn" icon="alert">
        Pátio sem resposta no momento. As câmaras abaixo continuam atualizadas.
      </Notice>
    );
  }
  const close = yard.atRisk + yard.exceeded;
  return (
    <div className="tv-totals" aria-label="Pátio">
      <Total label={`caminhões no pátio, ${yard.waiting} aguardando doca`} value={yard.inYard} tone="info" icon="truck" />
      <Total label="docas livres" value={`${yard.freeDocks} de ${yard.docks}`} tone={yard.freeDocks ? 'ok' : 'warn'} icon={yard.freeDocks ? 'check' : 'clock'} />
      <Total label="perto do limite de espera" value={yard.atRisk} tone={close ? 'warn' : 'ok'} icon={close ? 'alert' : 'check'} />
      <Total label="acima do limite de espera" value={yard.exceeded} tone={yard.exceeded ? 'crit' : 'ok'} icon={yard.exceeded ? 'stop' : 'check'} />
    </div>
  );
}

function Alerts({ alerts }) {
  if (!alerts) {
    return (
      <Notice tone="warn" icon="alert">
        Central de alertas sem resposta no momento. Os números abaixo continuam atualizados.
      </Notice>
    );
  }
  return (
    <div className="tv-totals" aria-label="Ocorrências">
      <Total label="ocorrências abertas" value={alerts.open} tone={alerts.open ? 'warn' : 'ok'} icon={alerts.open ? 'alert' : 'check'} />
      <Total label="críticas" value={alerts.critical} tone={alerts.critical ? 'crit' : 'ok'} icon={alerts.critical ? 'stop' : 'check'} />
      <Total label="sem ninguém cuidando" value={alerts.unassigned} tone={alerts.unassigned ? 'warn' : 'ok'} icon={alerts.unassigned ? 'clock' : 'check'} />
    </div>
  );
}

function Zone({ zone, cap }) {
  const s = ZONE_STATUS[zone.status];
  return (
    <section className={`tv-zone tone-border-${s?.tone ?? 'muted'}`} aria-label={`${zone.name} (${zone.code})`}>
      <header>
        <div>
          <h2>{zone.name}</h2>
          <span className="muted">
            {zone.code}
            {zone.minC !== null && zone.maxC !== null ? ` · faixa ${zone.minC} a ${zone.maxC} °C` : ''}
          </span>
        </div>
        <Badge status={zone.status} map={ZONE_STATUS} fallback="Desconhecido" />
      </header>
      <p className="tv-temp">{zone.temperatureC === null ? 'sem leitura' : fmtTemp(zone.temperatureC)}</p>
      {zone.excursion ? (
        <p className="tv-line tone-crit">
          <Icon name="stop" /> Fora da faixa desde {zone.excursion.since ? fmtTime(zone.excursion.since) : '—'}
          {zone.excursion.peakC !== null ? `, pico ${fmtTemp(zone.excursion.peakC)}` : ''}
        </p>
      ) : null}
      <p className="tv-line">
        <Icon name={zone.sensors.noSignal ? 'nosignal' : 'check'} /> {zone.sensors.ok} sensor(es) com sinal
        {zone.sensors.noSignal ? `, ${zone.sensors.noSignal} sem sinal` : ''}
      </p>
      <p className="tv-line">
        <Icon name="lock" /> {count(zone.quarantinedLots, cap)} lote(s) em quarentena
      </p>
    </section>
  );
}

export default function TvPage() {
  const { bff } = useTorre();
  const [snap, setSnap] = useState(null);
  const [lastOk, setLastOk] = useState(0);
  const [failed, setFailed] = useState(false);
  // null until mounted: the server and the browser would render different times (hydration mismatch).
  const [now, setNow] = useState(null);

  useEffect(() => {
    let stopped = false;
    async function load() {
      try {
        // No cookie goes with this request: the TV mode works the same with or without a login.
        const r = await fetch(`${bff}/tv/snapshot`, { credentials: 'omit', cache: 'no-store' });
        if (!r.ok) throw new Error(String(r.status));
        const body = await r.json();
        if (!stopped) {
          setSnap(body);
          setLastOk(Date.now());
          setFailed(false);
        }
      } catch {
        if (!stopped) setFailed(true);
      }
    }
    setNow(Date.now());
    load();
    const poll = setInterval(load, EVERY_MS);
    const clock = setInterval(() => setNow(Date.now()), 1000);
    return () => {
      stopped = true;
      clearInterval(poll);
      clearInterval(clock);
    };
  }, [bff]);

  const stale = snap && now ? now - lastOk > STALE_AFTER_MS : failed;
  const cap = snap?.listCap ?? 500;
  const t = snap?.totals;
  return (
    <div className="tv">
      <div className="tv-head">
        <h1>TORRE · Modo TV</h1>
        <span className="tv-clock mono">{now ? fmtTime(new Date(now).toISOString()) : ''}</span>
      </div>
      <p className="muted small">
        Somente leitura, sem login: câmaras, temperaturas, pátio e contadores, atualizados a cada 5 s.
        {snap ? ` Última atualização às ${fmtTime(snap.at)}.` : ''}
      </p>
      {stale ? (
        <Notice tone="warn" icon="alert">
          {snap
            ? `Sem atualização há ${Math.round((now - lastOk) / 1000)} s: os números abaixo podem estar desatualizados. Tentando de novo.`
            : 'Não foi possível carregar os dados. Tentando de novo a cada 5 s.'}
        </Notice>
      ) : null}
      {t ? (
        <>
          <div className="tv-totals" aria-label="Estoque">
            <Total label="excursões abertas" value={t.openExcursions} tone={t.openExcursions ? 'crit' : 'ok'} icon={t.openExcursions ? 'stop' : 'check'} />
            <Total label="lotes em quarentena" value={count(t.quarantinedLots, cap)} tone={t.quarantinedLots ? 'warn' : 'ok'} icon="lock" />
            <Total label="pedidos bloqueados" value={count(t.blockedOrders, cap)} tone={t.blockedOrders ? 'crit' : 'ok'} icon="lock" />
            <Total label="sensores sem sinal" value={t.sensorsWithoutSignal} tone={t.sensorsWithoutSignal ? 'warn' : 'ok'} icon="nosignal" />
          </div>
          <Alerts alerts={snap.alerts} />
          <Yard yard={snap.yard} />
          <div className="tv-zones">
            {snap.zones.map((z) => (
              <Zone key={z.code} zone={z} cap={cap} />
            ))}
          </div>
        </>
      ) : !stale ? (
        <p className="muted">Carregando…</p>
      ) : null}
    </div>
  );
}
