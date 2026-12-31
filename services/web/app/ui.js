'use client';

import Link from 'next/link';

const PATHS = {
  check: <path d="M3 8.5l3 3 7-7" />,
  alert: (
    <>
      <path d="M8 1.8l6.6 11.7H1.4z" />
      <path d="M8 6.2v3.4M8 11.6v.4" />
    </>
  ),
  stop: (
    <>
      <path d="M5.2 1.5h5.6l3.7 3.7v5.6l-3.7 3.7H5.2l-3.7-3.7V5.2z" />
      <path d="M8 4.6v4.2M8 10.9v.4" />
    </>
  ),
  nosignal: (
    <>
      <path d="M2 2l12 12" />
      <path d="M1.5 6.2a9.5 9.5 0 0 1 4-2.2M9.5 3.9a9.5 9.5 0 0 1 5 2.3M4 8.7a5.5 5.5 0 0 1 2.5-1.4M8 12.6v.3" />
    </>
  ),
  lock: (
    <>
      <rect x="3" y="7" width="10" height="7.5" rx="1" />
      <path d="M5.2 7V5a2.8 2.8 0 0 1 5.6 0v2" />
    </>
  ),
  clock: (
    <>
      <circle cx="8" cy="8" r="6.5" />
      <path d="M8 4.2V8l2.6 1.6" />
    </>
  ),
  x: <path d="M4 4l8 8M12 4l-8 8" />,
  info: (
    <>
      <circle cx="8" cy="8" r="6.5" />
      <path d="M8 7.2v4.4M8 4.6v.4" />
    </>
  ),
  live: <circle cx="8" cy="8" r="3.5" />,
  tower: (
    <>
      <path d="M6 14.5l1-9h2l1 9M5 14.5h6" />
      <path d="M4.5 3.5a5 5 0 0 1 7 0M3 2a7 7 0 0 1 10 0" />
    </>
  ),
  box: (
    <>
      <path d="M2 4.8L8 2l6 2.8v6.4L8 14l-6-2.8z" />
      <path d="M2 4.8L8 7.6l6-2.8M8 7.6V14" />
    </>
  ),
  truck: (
    <>
      <path d="M1.5 3.5h8v7h-8zM9.5 6h3l2 2.5v2h-5" />
      <circle cx="4.5" cy="12" r="1.3" />
      <circle cx="11.5" cy="12" r="1.3" />
    </>
  ),
  list: (
    <>
      <path d="M5.5 4h8M5.5 8h8M5.5 12h8" />
      <path d="M2.3 4h.4M2.3 8h.4M2.3 12h.4" />
    </>
  ),
  cold: <path d="M8 1.5v13M2.4 4.8l11.2 6.4M2.4 11.2l11.2-6.4M6.2 2.6L8 4.2l1.8-1.6M6.2 13.4L8 11.8l1.8 1.6" />,
  print: (
    <>
      <path d="M4.5 6V1.8h7V6M4.5 11.5H2V6h12v5.5h-2.5" />
      <rect x="4.5" y="9.5" width="7" height="4.7" />
    </>
  ),
  shield: (
    <>
      <path d="M8 1.5l5.5 2v4c0 3.3-2.3 5.8-5.5 7-3.2-1.2-5.5-3.7-5.5-7v-4z" />
      <path d="M5.5 8l1.8 1.8L10.7 6.4" />
    </>
  ),
  thermo: (
    <>
      <path d="M6.5 9.6V3a1.5 1.5 0 0 1 3 0v6.6a2.8 2.8 0 1 1-3 0z" />
      <path d="M8 6.5v4.5" />
    </>
  ),
  chart: <path d="M2 14h12M4 12V8M8 12V3M12 12V6" />,
  bell: (
    <>
      <path d="M4 11V7a4 4 0 0 1 8 0v4l1.2 1.5H2.8z" />
      <path d="M6.6 14a1.5 1.5 0 0 0 2.8 0" />
    </>
  ),
  tv: (
    <>
      <rect x="1.5" y="3" width="13" height="8.5" rx="1" />
      <path d="M5.5 14.5h5" />
    </>
  ),
  arrow: <path d="M3 8h10M9.5 4.5L13 8l-3.5 3.5" />,
};

export function Icon({ name, title }) {
  return (
    <svg className="icon" viewBox="0 0 16 16" width="16" height="16" aria-hidden={title ? undefined : 'true'} role={title ? 'img' : undefined}>
      {title ? <title>{title}</title> : null}
      {PATHS[name] ?? PATHS.info}
    </svg>
  );
}

/** Status with an icon and text: the meaning never depends on color alone. */
export function Badge({ status, map, fallback }) {
  const s = map[status] ?? { label: fallback ?? status ?? '—', tone: 'muted', icon: 'info' };
  return (
    <span className={`badge tone-${s.tone}`}>
      <Icon name={s.icon} />
      <span>{s.label}</span>
    </span>
  );
}

export function Panel({ title, actions, children, className = '' }) {
  return (
    <section className={`panel ${className}`}>
      {title || actions ? (
        <header className="panel-head">
          {title ? <h2>{title}</h2> : <span />}
          {actions ? <div className="panel-actions">{actions}</div> : null}
        </header>
      ) : null}
      {children}
    </section>
  );
}

export function Stat({ label, value, tone = 'muted', icon = 'info', href }) {
  const body = (
    <>
      <span className={`stat-value tone-${tone}`}>
        <Icon name={icon} /> {value}
      </span>
      <span className="stat-label">{label}</span>
    </>
  );
  return href ? (
    <Link className="stat" href={href}>
      {body}
    </Link>
  ) : (
    <div className="stat">{body}</div>
  );
}

export function Notice({ tone = 'info', icon = 'info', children }) {
  return (
    <p className={`notice tone-${tone}`} role={tone === 'crit' ? 'alert' : 'status'}>
      <Icon name={icon} />
      <span>{children}</span>
    </p>
  );
}

/**
 * What a source (useData) has to say before its content: loading, failed or empty. When a new load fails and
 * the last answer is on the screen, the content stays, marked: hiding it would erase what a person is typing.
 */
export function Loading({ of, empty, children }) {
  if (!of.data) {
    return of.error ? <Notice tone="crit" icon="alert">Não foi possível carregar: {of.error}</Notice> : <p className="muted">Carregando…</p>;
  }
  return (
    <>
      {of.error ? <Notice tone="warn" icon="alert">Sem resposta agora ({of.error}). O que está abaixo pode estar desatualizado; nova tentativa em instantes.</Notice> : null}
      {empty ? <p className="muted">{empty}</p> : children}
    </>
  );
}

/** Small trend line of real readings: one value per time bucket, with the allowed range as a band. */
export function Sparkline({ values, minC, maxC, label }) {
  const W = 240;
  const H = 46;
  const nums = values.filter((v) => typeof v === 'number');
  if (nums.length < 2) return <p className="muted small spark-empty">Juntando leituras para a curva…</p>;
  const lo = Math.min(...nums, minC) - 1;
  const hi = Math.max(...nums, maxC) + 1;
  const x = (i) => (i / (values.length - 1)) * W;
  const y = (c) => 2 + ((hi - c) / (hi - lo || 1)) * (H - 4);
  const pts = values.map((v, i) => (typeof v === 'number' ? `${x(i).toFixed(1)},${y(v).toFixed(1)}` : null)).filter(Boolean);
  const last = nums[nums.length - 1];
  const out = last < minC || last > maxC;
  return (
    <svg className="spark" viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" role="img" aria-label={label}>
      <rect className="spark-band" x="0" width={W} y={y(maxC)} height={Math.max(1, y(minC) - y(maxC))} />
      <polyline className={`spark-line ${out ? 'spark-out' : ''}`} points={pts.join(' ')} />
    </svg>
  );
}

/** Where the current temperature sits against the allowed range. */
export function RangeGauge({ value, minC, maxC }) {
  const W = 240;
  const lo = Math.min(minC - 4, typeof value === 'number' ? value - 1 : minC - 4);
  const hi = Math.max(maxC + 4, typeof value === 'number' ? value + 1 : maxC + 4);
  const x = (c) => ((c - lo) / (hi - lo)) * W;
  const known = typeof value === 'number';
  const out = known && (value < minC || value > maxC);
  return (
    <svg className="gauge" viewBox={`0 0 ${W} 22`} role="img"
      aria-label={known ? `Temperatura dentro da escala de ${minC} a ${maxC} °C` : 'Sem leitura'}>
      <rect className="gauge-track" x="0" y="8" width={W} height="6" rx="3" />
      <rect className="gauge-band" x={x(minC)} y="8" width={x(maxC) - x(minC)} height="6" />
      <text className="gauge-tick" x={x(minC)} y="22" textAnchor="middle">{minC}°</text>
      <text className="gauge-tick" x={x(maxC)} y="22" textAnchor="middle">{maxC}°</text>
      {known ? <circle className={`gauge-dot ${out ? 'gauge-out' : ''}`} cx={x(value)} cy="11" r="5.5" /> : null}
    </svg>
  );
}

/** The wait of a truck against the legal limit, in yard minutes. The mark before the limit is the last moment to dock. */
export function WaitBar({ elapsed, free, expected, tone, label }) {
  const W = 240;
  const end = Math.max(free * 1.25, elapsed);
  const x = (m) => (Math.min(Math.max(m, 0), end) / end) * W;
  return (
    <svg className="wait" viewBox={`0 0 ${W} 20`} preserveAspectRatio="none" role="img" aria-label={label}>
      <rect className="wait-track" x="0" y="4" width={W} height="9" rx="2" />
      <rect className="wait-over" x={x(free)} y="4" width={W - x(free)} height="9" rx="2" />
      <rect className={`wait-fill wait-${tone}`} x="0" y="4" width={x(elapsed)} height="9" rx="2" />
      {expected ? <line className="wait-dockby" x1={x(free - expected)} x2={x(free - expected)} y1="2" y2="15" /> : null}
      <line className="wait-limit" x1={x(free)} x2={x(free)} y1="0" y2="18" />
    </svg>
  );
}

/** Counts per status, as clickable chips; the list itself comes from the services. */
export function StatusChips({ items, map, value, onChange }) {
  const counts = {};
  for (const it of items) counts[it] = (counts[it] ?? 0) + 1;
  const keys = Object.keys(map).filter((k) => counts[k]);
  if (keys.length === 0) return null;
  return (
    <div className="chips" role="group" aria-label="Resumo por situação">
      {keys.map((k) => (
        <button key={k} type="button" className={`chip tone-${map[k].tone} ${value === k ? 'chip-on' : ''}`}
          aria-pressed={value === k} onClick={() => onChange(value === k ? '' : k)}>
          <Icon name={map[k].icon} />
          <span>{map[k].label}</span>
          <strong>{counts[k]}</strong>
        </button>
      ))}
    </div>
  );
}
