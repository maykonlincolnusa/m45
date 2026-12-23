'use client';

import Link from 'next/link';
import { use, useState } from 'react';
import { fmtDateTime, fmtDuration, fmtTemp, fmtTime } from '@/lib/labels';
import { useData } from '../../providers';
import { Loading, Panel } from '../../ui';

const W = 800;
const H = 280;
const PAD = { l: 44, r: 12, t: 14, b: 28 };
const WINDOWS = [15, 30, 60, 180];

function Chart({ data, minutes }) {
  const to = Date.now();
  const from = to - minutes * 60_000;
  const points = data.points ?? [];
  const sensors = [...new Set(points.map((p) => p.sensorId))].sort();
  const temps = points.map((p) => p.avgC).concat([data.minC - 2, data.maxC + 2]);
  const lo = Math.floor(Math.min(...temps));
  const hi = Math.ceil(Math.max(...temps));
  const x = (t) => PAD.l + ((t - from) / (to - from)) * (W - PAD.l - PAD.r);
  const y = (c) => PAD.t + ((hi - c) / (hi - lo || 1)) * (H - PAD.t - PAD.b);
  const clampX = (t) => Math.min(Math.max(x(t), PAD.l), W - PAD.r);
  const ticks = [];
  for (let c = lo; c <= hi; c += Math.max(1, Math.round((hi - lo) / 6))) ticks.push(c);
  const timeTicks = [0, 0.25, 0.5, 0.75, 1].map((f) => from + f * (to - from));
  return (
    <svg className="chart" viewBox={`0 0 ${W} ${H}`} role="img" aria-label={`Temperatura da zona nos últimos ${minutes} minutos`}>
      <rect className="band" x={PAD.l} width={W - PAD.l - PAD.r} y={y(data.maxC)} height={y(data.minC) - y(data.maxC)} />
      {(data.excursions ?? []).map((e) => {
        const start = new Date(e.firstOutOfRangeAt).getTime();
        const end = e.closedAt ? new Date(e.closedAt).getTime() : to;
        if (end < from) return null;
        return <rect key={e.excursionId} className="exc" x={clampX(start)} width={Math.max(2, clampX(end) - clampX(start))} y={PAD.t} height={H - PAD.t - PAD.b} />;
      })}
      {ticks.map((c) => (
        <g key={c}>
          <line className="grid" x1={PAD.l} x2={W - PAD.r} y1={y(c)} y2={y(c)} />
          <text className="axis" x={PAD.l - 6} y={y(c) + 4} textAnchor="end">
            {c}°
          </text>
        </g>
      ))}
      {timeTicks.map((t) => (
        <text key={t} className="axis" x={x(t)} y={H - 8} textAnchor="middle">
          {fmtTime(new Date(t).toISOString()).slice(0, 5)}
        </text>
      ))}
      {sensors.map((s, i) => {
        const pts = points.filter((p) => p.sensorId === s).map((p) => `${clampX(new Date(p.at).getTime()).toFixed(1)},${y(p.avgC).toFixed(1)}`);
        return <polyline key={s} className={`line s${i % 4}`} points={pts.join(' ')} />;
      })}
    </svg>
  );
}

export default function ZonePage({ params }) {
  const { code } = use(params);
  const [minutes, setMinutes] = useState(30);
  const bucket = minutes <= 30 ? 10 : minutes <= 60 ? 30 : 60;
  const readings = useData(`/api/zones/${encodeURIComponent(code)}/readings?minutes=${minutes}&bucketSeconds=${bucket}`, {
    on: ['torre.telemetry.excursion.'], intervalMs: 10_000,
  });
  const history = useData(`/api/excursions?zone=${encodeURIComponent(code)}&limit=10`, { on: ['torre.telemetry.excursion.'] });
  const sensors = [...new Set((readings.data?.points ?? []).map((p) => p.sensorId))].sort();
  return (
    <>
      <p className="small">
        <Link href="/torre">Torre</Link> / zona {code}
      </p>
      <h1>Zona {code}</h1>
      <Panel
        title="Temperatura"
        actions={WINDOWS.map((m) => (
          <button key={m} type="button" className={m === minutes ? 'active' : 'ghost'} onClick={() => setMinutes(m)}>
            {m < 60 ? `${m} min` : `${m / 60} h`}
          </button>
        ))}
      >
        <Loading error={readings.error} loading={readings.loading && !readings.data}>
          {readings.data ? <Chart data={readings.data} minutes={minutes} /> : null}
          <ul className="legend">
            <li><span className="key band" /> faixa permitida ({readings.data?.minC} a {readings.data?.maxC} °C)</li>
            <li><span className="key exc" /> período fora da faixa (excursão)</li>
            {sensors.map((s, i) => (
              <li key={s}><span className={`key line s${i % 4}`} /> sensor {s} (média a cada {bucket} s)</li>
            ))}
          </ul>
          {readings.data?.notice ? <p className="muted small">{readings.data.notice}</p> : null}
        </Loading>
      </Panel>
      <Panel title="Excursões da zona">
        <Loading error={history.error} loading={history.loading && !history.data} empty={history.data?.excursions?.length === 0 ? 'Nenhuma excursão registrada.' : null}>
          <div className="table-wrap">
            <table>
              <thead>
                <tr><th>Situação</th><th>Fora da faixa desde</th><th>Abertura</th><th>Pico</th><th>Duração</th><th>Encerramento</th><th /></tr>
              </thead>
              <tbody>
                {(history.data?.excursions ?? []).map((e) => (
                  <tr key={e.excursionId}>
                    <td>{e.status === 'OPEN' ? 'Aberta' : 'Encerrada'}</td>
                    <td>{fmtDateTime(e.firstOutOfRangeAt)}</td>
                    <td>{fmtTime(e.openedAt)}</td>
                    <td>{fmtTemp(e.peakC)}</td>
                    <td>{fmtDuration(e.firstOutOfRangeAt, e.backInRangeSince ?? e.closedAt)}</td>
                    <td>{fmtTime(e.closedAt)}</td>
                    <td><Link href={`/linha-do-tempo/${e.excursionId}`}>Linha do tempo</Link></td>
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
