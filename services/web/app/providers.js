'use client';

// Session (GET /auth/me) and live events (SSE). EventSource reconnects by itself and sends the last id
// received; the API resends what was missed or asks for a "resync". Without any message (events or the
// 15 s heartbeat) for 35 s, the data on screen is marked as possibly stale.

import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react';
import { usePathname } from 'next/navigation';
import { makeApi } from '@/lib/api';

const DOMAIN_EVENTS = [
  'torre.telemetry.excursion.opened.v1', 'torre.telemetry.excursion.closed.v1', 'torre.telemetry.sensor.status.changed.v1',
  'torre.telemetry.divergence.changed.v1', 'torre.telemetry.zone.snapshot.v1', 'torre.inventory.quarantine.applied.v1',
  'torre.inventory.quarantine.decided.v1', 'torre.inventory.shipment.flagged.v1', 'torre.inventory.movement.recorded.v1',
  'torre.orders.order.status.changed.v1', 'torre.orders.order.reallocated.v1', 'torre.yard.visit.status.changed.v1',
  'torre.yard.wait.alerted.v1', 'torre.yard.dock.suggested.v1', 'torre.yard.suggestion.decided.v1', 'torre.yard.dock.status.changed.v1',
  'torre.alerts.occurrence.changed.v1', 'torre.audit.user.action.v1', 'torre.dlq.message.v1',
];
const STALE_AFTER_MS = 35_000;

const TorreContext = createContext(null);

export function useTorre() {
  return useContext(TorreContext);
}

export function Providers({ bff, children }) {
  // TV mode (/tv): no session and no live stream; the page reads its own snapshot without a cookie.
  const tv = usePathname()?.startsWith('/tv') ?? false;
  const [me, setMe] = useState(undefined); // undefined: loading; null: not logged in
  const [live, setLive] = useState({ state: 'connecting', lastAt: 0 });
  const [feed, setFeed] = useState([]);
  const [resyncAt, setResyncAt] = useState(0);
  const [now, setNow] = useState(() => Date.now());
  const listeners = useRef(new Set());

  const loadMe = useCallback(() => {
    fetch(`${bff}/auth/me`, { credentials: 'include', cache: 'no-store' })
      .then((r) => (r.ok ? r.json() : null))
      .then(setMe)
      .catch(() => setMe(null));
  }, [bff]);

  useEffect(() => {
    if (tv) {
      setMe(null);
      return;
    }
    loadMe();
  }, [loadMe, tv]);

  useEffect(() => {
    if (!me) return undefined;
    const es = new EventSource(`${bff}/api/events`, { withCredentials: true });
    const touch = () => setLive({ state: 'open', lastAt: Date.now() });
    const onEvent = (e) => {
      touch();
      let event;
      try {
        event = JSON.parse(e.data);
      } catch {
        return;
      }
      setFeed((prev) => [event, ...prev].slice(0, 40));
      for (const fn of listeners.current) fn(event);
    };
    es.onopen = touch;
    es.onerror = () => setLive((l) => ({ ...l, state: 'reconnecting' }));
    for (const type of DOMAIN_EVENTS) es.addEventListener(type, onEvent);
    es.addEventListener('hello', touch);
    es.addEventListener('heartbeat', touch);
    es.addEventListener('resync', () => {
      touch();
      setResyncAt(Date.now());
    });
    es.addEventListener('session-expired', () => {
      es.close();
      setLive({ state: 'closed', lastAt: 0 });
      setMe(null);
    });
    return () => es.close();
  }, [bff, me]);

  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 5000);
    return () => clearInterval(t);
  }, []);

  const subscribe = useCallback((fn) => {
    listeners.current.add(fn);
    return () => listeners.current.delete(fn);
  }, []);

  const api = useMemo(() => makeApi(bff, me?.csrfToken, () => setMe(null)), [bff, me]);

  const value = useMemo(() => {
    const stale = Boolean(me) && (live.state !== 'open' || now - live.lastAt > STALE_AFTER_MS);
    const roles = me?.user?.roles ?? [];
    return {
      bff, me, api, feed, subscribe, resyncAt, live, stale,
      roles,
      can: (...wanted) => roles.some((r) => wanted.includes(r)),
      login: () => {
        const back = window.location.pathname + window.location.search;
        window.location.href = `${bff}/auth/login?returnTo=${encodeURIComponent(back)}`;
      },
      logout: async () => {
        try {
          const r = await api.post('/auth/logout');
          window.location.href = r.logoutUrl || '/';
        } catch {
          setMe(null);
        }
      },
    };
  }, [bff, me, api, feed, subscribe, resyncAt, live, now]);

  return <TorreContext.Provider value={value}>{children}</TorreContext.Provider>;
}

/** The time now, every second; null until the page is mounted (the server and the browser would differ). */
export function useNow() {
  const [now, setNow] = useState(null);
  useEffect(() => {
    setNow(Date.now());
    const t = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(t);
  }, []);
  return now;
}

const NOTHING_YET = { path: null, data: null, error: null, again: false, receivedAt: 0 };
const RETRY_MS = 10_000;

/**
 * Loads a path of the panel API, again when a matching live event arrives, on resync and every intervalMs.
 * After a failure it keeps the last answer, with the error, and tries again by itself: a service that is down
 * sends no event to trigger a new load. An answer that arrives after a newer one, or for another path, is dropped.
 */
export function useData(path, { on = [], intervalMs = 0 } = {}) {
  const { api, me, subscribe, resyncAt } = useTorre();
  const [state, setState] = useState(NOTHING_YET);
  const timer = useRef(null);
  const asked = useRef(0);
  const shown = useRef(0);
  const onKey = on.join('|');

  const load = useCallback(() => {
    if (!me || !path) return;
    const n = ++asked.current;
    const answer = (next) => {
      if (n < shown.current) return;
      shown.current = n;
      setState(next);
    };
    api.get(path).then(
      (data) => answer({ path, data, error: null, again: false, receivedAt: Date.now() }),
      (err) => answer((s) => ({
        ...(s.path === path ? s : NOTHING_YET), path, error: err.message, again: !(err.status >= 400 && err.status < 500), failedAt: Date.now(),
      })),
    );
  }, [api, me, path]);

  useEffect(load, [load, resyncAt]);

  useEffect(() => {
    if (!onKey) return undefined;
    const prefixes = onKey.split('|');
    return subscribe((event) => {
      if (prefixes.some((p) => event.type.startsWith(p))) {
        clearTimeout(timer.current);
        timer.current = setTimeout(load, 400);
      }
    });
  }, [subscribe, load, onKey]);

  useEffect(() => {
    if (!intervalMs) return undefined;
    // One request at a time: a slow service must not pile up the questions of this screen.
    const t = setInterval(() => {
      if (asked.current === shown.current) load();
    }, intervalMs);
    return () => clearInterval(t);
  }, [load, intervalMs]);

  const current = state.path === path ? state : NOTHING_YET;
  useEffect(() => {
    if (!current.again || intervalMs) return undefined;
    const t = setTimeout(load, RETRY_MS);
    return () => clearTimeout(t);
  }, [current.again, current.failedAt, load, intervalMs]);

  return { data: current.data, error: current.error, receivedAt: current.receivedAt, reload: load };
}
