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

export function Loading({ error, loading, empty, children }) {
  if (error) return <Notice tone="crit" icon="alert">Não foi possível carregar: {error}</Notice>;
  if (loading) return <p className="muted">Carregando…</p>;
  if (empty) return <p className="muted">{empty}</p>;
  return children;
}
