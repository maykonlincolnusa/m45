'use client';

import Link from 'next/link';
import { SENSOR_STATUS, SIM_COMMANDS, ZONE_STATUS, fmtDuration, fmtMinutes, fmtTemp, fmtTime } from '@/lib/labels';
import { isCold, stakes } from '@/lib/stakes';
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

const units = (n) => `${n.toLocaleString('pt-BR')} un.`;
const plural = (n, one, many) => `${n} ${n === 1 ? one : many}`;

/** What the zone holds, in the words of the business: which products, whose they are and what leaves from here. */
function Stakes({ of: at, troubled }) {
  if (!at) return <p className="muted small">Carga guardada: sem resposta do estoque ou dos pedidos.</p>;
  if (at.units === 0) return <p className="muted small">Nada guardado aqui agora.</p>;
  const top = at.products.slice(0, 3);
  const rest = at.products.length - top.length;
  return (
    <div className={`stakes ${troubled ? 'stakes-hot' : ''}`}>
      <p className="small">
        <strong>{troubled ? 'Em risco agora' : 'Se sair da faixa, fica em risco'}:</strong> {units(at.units)} de{' '}
        {plural(at.owners.length, 'cliente', 'clientes')} e {plural(at.orders.length, 'pedido que sai daqui', 'pedidos que saem daqui')}
      </p>
      <ul className="small">
        {top.map((p) => (
          <li key={p.name}>
            <span>{p.name}</span>
            <span className="mono">{units(p.units)}</span>
          </li>
        ))}
        {rest > 0 ? <li className="muted">e mais {plural(rest, 'produto', 'produtos')}</li> : null}
      </ul>
      <p className="muted small">{at.owners.join(' · ')}</p>
    </div>
  );
}

/** One front of the operation: what depends on temperature there, and whether it is safe now. */
function Front({ icon, title, tone, now, detail, href }) {
  return (
    <Link href={href} className={`front tone-border-${tone}`}>
      <span className="front-title"><Icon name={icon} /> {title}</span>
      <strong className={`tone-${tone}`}>{now}</strong>
      <span className="muted small">{detail}</span>
    </Link>
  );
}

const UNKNOWN = { tone: 'muted', now: 'sem resposta', detail: 'O serviço não respondeu; nova tentativa em instantes.' };

function Fronts({ zones, stock, orders, yard }) {
  const troubled = (zones ?? []).filter((z) => z.status !== 'NORMAL');
  const cold = new Set((zones ?? []).filter(isCold).map((z) => z.code));
  const at = zones && stock && orders ? stakes(zones, stock, orders) : null;

  const storage = zones && {
    tone: troubled.length ? 'crit' : 'ok',
    now: troubled.length ? `${troubled.map((z) => z.name).join(', ')}: atenção` : `${plural(zones.length, 'área', 'áreas')} na faixa`,
    detail: `${plural(cold.size, 'câmara fria', 'câmaras frias')} e ${plural(zones.length - cold.size, 'área ambiente', 'áreas ambiente')}`,
  };

  let picking = null;
  if (at) {
    const all = new Map([...cold].flatMap((c) => at[c].orders).map((o) => [o.orderId, o]));
    const held = [...all.values()].filter((o) => o.status === 'BLOCKED').length;
    const ready = [...all.values()].filter((o) => o.status === 'READY').length;
    picking = {
      tone: held ? 'crit' : 'ok',
      now: held ? `${plural(held, 'pedido refrigerado retido', 'pedidos refrigerados retidos')}` : `${plural(all.size, 'pedido refrigerado', 'pedidos refrigerados')} em andamento`,
      detail: ready ? `${ready} fora da câmara, à espera do caminhão` : 'nenhum fora da câmara à espera do caminhão',
    };
  }

  const coldDocks = yard?.docks.filter((d) => d.refrigerated);
  const free = coldDocks?.filter((d) => d.status === 'AVAILABLE' && !d.visitId).length;
  const docks = coldDocks && {
    tone: coldDocks.length && free === 0 ? 'warn' : 'ok',
    now: `${free} de ${plural(coldDocks.length, 'doca refrigerada livre', 'docas refrigeradas livres')}`,
    detail: coldDocks.map((d) => d.name).join(', ') || 'nenhuma doca refrigerada cadastrada',
  };

  const coldTrucks = yard?.visits.filter((v) => v.refrigerated && ['WAITING', 'CALLED'].includes(v.status));
  const longest = coldTrucks?.reduce((a, v) => (a && a.elapsedMinutes >= v.elapsedMinutes ? a : v), null);
  const trucks = coldTrucks && {
    tone: longest?.risk && longest.risk !== 'OK' ? 'warn' : 'ok',
    now: longest ? `${plural(coldTrucks.length, 'refrigerado', 'refrigerados')} esperando doca` : 'nenhum refrigerado esperando',
    detail: longest ? `mais tempo parado: ${longest.vehicleCode}, há ${fmtMinutes(longest.elapsedMinutes)}` : 'a temperatura dentro do baú não é medida',
  };

  return (
    <section aria-label="Temperatura por frente da operação" className="fronts">
      <Front icon="thermo" title="Armazenagem" href="/lotes" {...(storage ?? UNKNOWN)} />
      <Front icon="list" title="Separação e expedição" href="/pedidos" {...(picking ?? UNKNOWN)} />
      <Front icon="box" title="Docas" href="/patio" {...(docks ?? UNKNOWN)} />
      <Front icon="truck" title="Caminhões no pátio" href="/patio" {...(trucks ?? UNKNOWN)} />
    </section>
  );
}

function ZoneCard({ zone, openHolds, at }) {
  const temp = zoneTemp(zone);
  const exc = zone.openExcursion;
  const trend = useTrend(zone.code);
  return (
    <article className={`zone tone-border-${ZONE_STATUS[zone.status]?.tone ?? 'muted'}`}>
      <header>
        <div>
          <h3>{zone.name}</h3>
          <span className="muted small">
            {isCold(zone) ? 'refrigerado' : 'ambiente'} · {zone.code} · {zone.profile.minC} a {zone.profile.maxC} °C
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
      <Stakes of={at} troubled={zone.status !== 'NORMAL'} />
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

/** A counter read from a service. Without an answer it is unknown, never zero: silence is not good news. */
function Count({ value, tone, icon, ...rest }) {
  return value === undefined ? <Stat {...rest} value="—" tone="muted" icon="nosignal" /> : (
    <Stat {...rest} value={value} tone={value ? tone : 'ok'} icon={value ? icon : 'check'} />
  );
}

export default function TemperaturePage() {
  const zones = useData('/api/zones', { on: ['torre.telemetry.'], intervalMs: 5000 });
  const holds = useData('/api/holds?status=OPEN', { on: ['torre.inventory.'] });
  const orders = useData('/api/orders?status=OPEN', { on: ['torre.orders.', 'torre.inventory.'] });
  const lots = useData('/api/lots', { on: ['torre.inventory.'] });
  const yard = useData('/api/yard', { on: ['torre.yard.'], intervalMs: 15_000 });
  const list = zones.data?.zones;
  const openHolds = holds.data?.holds;
  const open = orders.data?.orders;
  const stock = lots.data?.balances;
  const at = list && stock && open ? stakes(list, stock, open) : null;
  const silent = [zones.error && 'telemetria', (holds.error || lots.error) && 'estoque', orders.error && 'pedidos', yard.error && 'pátio'].filter(Boolean);
  return (
    <>
      <h1>Temperatura</h1>
      <div className="stats">
        <Count label="excursões abertas" value={list?.filter((z) => z.openExcursion).length} tone="crit" icon="stop" href="/excursoes" />
        <Count label="lotes em quarentena" value={openHolds?.length} tone="warn" icon="lock" href="/quarentena" />
        <Count label="pedidos bloqueados" value={open?.filter((o) => o.status === 'BLOCKED').length} tone="crit" icon="lock" href="/pedidos?status=BLOCKED" />
        <Count label="sensores sem sinal" value={list?.flatMap((z) => z.sensors).filter((s) => s.status !== 'OK').length} tone="warn" icon="nosignal" />
      </div>
      {silent.length ? (
        <Notice tone="warn" icon="alert">
          Sem resposta de: {silent.join(', ')}. Os números desses serviços podem estar desatualizados; nova tentativa em instantes.
        </Notice>
      ) : null}
      <Fronts zones={list} stock={stock} orders={open} yard={yard.data} />
      <Loading of={zones}>
        <div className="zones">
          {list?.map((z) => (
            <ZoneCard key={z.code} zone={z} at={at?.[z.code]} openHolds={openHolds?.filter((h) => h.zoneCode === z.code).length} />
          ))}
        </div>
        {zones.data?.notice ? <p className="muted small">{zones.data.notice}</p> : null}
      </Loading>
      <div className="two">
        <Feed title="Eventos de temperatura" match="torre.telemetry." />
        <Simulator title="Simulador do galpão (só gestão)" commands={SIM_COMMANDS} />
      </div>
    </>
  );
}
