'use client';

import Link from 'next/link';
import { SENSOR_STATUS, SIM_COMMANDS, ZONE_STATUS, fmtDuration, fmtTemp, fmtTime } from '@/lib/labels';
import { Feed } from '../feed';
import { useData } from '../providers';
import { Simulator } from '../simulator';
import { Badge, Icon, Loading, Notice, Panel, RangeGauge, Sparkline, Stat } from '../ui';

function zoneTemp(zone) {
  const live = zone.sensors.filter((s) => s.status === 'OK' && typeof s.celsius === 'number');
  if (live.length === 0) return null; // without signal there is no temperature to show
  return live.reduce((sum, s) => sum + s.celsius, 0) / live.length;
}

/** Mean of the sensors per time bucket, from the stored readings of the last 30 minutes. */
function useTrend(code) {
  const r = useData(`/api/zones/${code}/readings?minutes=30&bucketSeconds=30`, { intervalMs: 15_000 });
  const byAt = new Map();
  for (const p of r.data?.points ?? []) {
    const cur = byAt.get(p.at) ?? [];
    cur.push(p.avgC);
    byAt.set(p.at, cur);
  }
  return [...byAt.entries()].sort(([a], [b]) => (a < b ? -1 : 1)).map(([, v]) => v.reduce((s, c) => s + c, 0) / v.length);
}

function ZoneCard({ zone, openHolds }) {
  const temp = zoneTemp(zone);
  const exc = zone.openExcursion;
  const trend = useTrend(zone.code);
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
      <div className="zone-now">
        <p className="temp">
          <Icon name="thermo" /> {temp === null ? 'sem leitura' : fmtTemp(temp)}
        </p>
        <RangeGauge value={temp} minC={zone.profile.minC} maxC={zone.profile.maxC} />
      </div>
      <div className="zone-trend">
        <span className="muted small">últimos 30 min</span>
        <Sparkline values={trend} minC={zone.profile.minC} maxC={zone.profile.maxC} label={`Curva de temperatura de ${zone.code} nos últimos 30 minutos`} />
      </div>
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
          <Icon name="lock" /> {openHolds === undefined ? 'quarentena: sem resposta do estoque' : `${openHolds} lote(s) em quarentena`}
        </span>
        <Link href={`/zonas/${zone.code}`}>Gráfico da zona</Link>
      </footer>
    </article>
  );
}

const STEP_TONE = { idle: 'muted', active: 'crit', wait: 'warn', done: 'ok' };

const SILENT = { state: 'idle', text: 'sem resposta do serviço' };

/** The incident as a chain: each step reads the state the services report now. Undefined: no answer yet. */
function IncidentFlow({ zones, holds, blocked }) {
  const out = (zones ?? []).filter((z) => z.status === 'OUT_OF_RANGE' || z.status === 'EXCURSION');
  const exc = (zones ?? []).filter((z) => z.openExcursion);
  const steps = [
    {
      title: 'Temperatura', icon: 'thermo', state: out.length ? 'active' : 'done',
      text: out.length ? `${out.map((z) => z.code).join(', ')} fora da faixa` : 'todas as zonas na faixa',
      ...(zones ? {} : SILENT),
    },
    {
      title: 'Excursão', icon: 'stop', state: exc.length ? 'active' : 'idle',
      text: exc.length ? `aberta em ${exc.map((z) => z.code).join(', ')}` : 'nenhuma aberta',
      ...(zones ? {} : SILENT),
    },
    {
      title: 'Quarentena', icon: 'lock', state: holds ? 'wait' : 'idle',
      text: holds ? `${holds} saldo(s) bloqueados` : 'nenhum saldo bloqueado',
      ...(holds === undefined ? SILENT : {}),
    },
    {
      title: 'Pedidos', icon: 'truck', state: blocked ? 'active' : 'idle',
      text: blocked ? `${blocked} retido(s) antes da expedição` : 'nenhum retido',
      ...(blocked === undefined ? SILENT : {}),
    },
    {
      title: 'Qualidade', icon: 'check', state: holds ? 'wait' : 'done',
      text: holds ? 'decisão pendente, com justificativa' : 'nada pendente', href: '/quarentena',
      ...(holds === undefined ? SILENT : {}),
    },
    { title: 'Auditoria', icon: 'shield', state: 'done', text: 'cada passo em cadeia SHA-256', href: '/auditoria' },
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

/** A counter read from a service. Without an answer it is unknown, never zero: silence is not good news. */
function Count({ value, tone, icon, ...rest }) {
  return value === undefined ? <Stat {...rest} value="—" tone="muted" icon="nosignal" /> : (
    <Stat {...rest} value={value} tone={value ? tone : 'ok'} icon={value ? icon : 'check'} />
  );
}

export default function TorrePage() {
  const zones = useData('/api/zones', { on: ['torre.telemetry.'], intervalMs: 5000 });
  const holds = useData('/api/holds?status=OPEN', { on: ['torre.inventory.'] });
  const orders = useData('/api/orders?status=BLOCKED', { on: ['torre.orders.', 'torre.inventory.'] });
  const list = zones.data?.zones;
  const openHolds = holds.data?.holds;
  const blocked = orders.data?.orders?.length;
  const silent = [zones.error && 'telemetria', holds.error && 'estoque', orders.error && 'pedidos'].filter(Boolean);
  return (
    <>
      <h1>Torre</h1>
      <div className="stats">
        <Count label="excursões abertas" value={list?.filter((z) => z.openExcursion).length} tone="crit" icon="stop" />
        <Count label="lotes em quarentena" value={openHolds?.length} tone="warn" icon="lock" href="/quarentena" />
        <Count label="pedidos bloqueados" value={blocked} tone="crit" icon="lock" href="/pedidos?status=BLOCKED" />
        <Count label="sensores sem sinal" value={list?.flatMap((z) => z.sensors).filter((s) => s.status !== 'OK').length} tone="warn" icon="nosignal" />
      </div>
      {silent.length ? (
        <Notice tone="warn" icon="alert">
          Sem resposta de: {silent.join(', ')}. Os números desses serviços podem estar desatualizados; nova tentativa em instantes.
        </Notice>
      ) : null}
      <IncidentFlow zones={list} holds={openHolds?.length} blocked={blocked} />
      <Loading of={zones}>
        <div className="zones">
          {list?.map((z) => (
            <ZoneCard key={z.code} zone={z} openHolds={openHolds?.filter((h) => h.zoneCode === z.code).length} />
          ))}
        </div>
        {zones.data?.notice ? <p className="muted small">{zones.data.notice}</p> : null}
      </Loading>
      <div className="two">
        <Feed />
        <Simulator title="Simulador do galpão (só gestão)" commands={SIM_COMMANDS} />
      </div>
    </>
  );
}
