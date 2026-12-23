// Live events for the panel (Server-Sent Events). Each event gets an id "<instance>:<n>"; on reconnection
// the browser sends Last-Event-ID and receives what it missed from a bounded buffer. If the gap is too
// old, or the id comes from another process, it receives "resync" and reloads the screen data.

import { randomBytes } from 'node:crypto';
import type { LiveEvent } from './kafka.ts';
import type { Role } from './session.ts';

export const HEARTBEAT_MS = 15_000;
const BUFFER_SIZE = 1000;
const MAX_PER_SESSION = 3;
const MAX_TOTAL = 200;

interface Buffered {
  n: number;
  event: LiveEvent;
}

export interface Subscriber {
  sid: string;
  roles: Role[];
  send(frame: string): void;
  end(): void;
}

/** Who may receive an event: user actions only reach the profiles that can read the audit trail. */
export function visibleTo(event: LiveEvent, roles: Role[]): boolean {
  if (event.type.startsWith('torre.audit.')) {
    return roles.includes('quality') || roles.includes('manager');
  }
  return roles.length > 0;
}

export function frame(id: string, event: LiveEvent): string {
  // One JSON line: no newline can break the SSE framing.
  return `id: ${id}\nevent: ${event.type}\ndata: ${JSON.stringify(event)}\n\n`;
}

export class LiveHub {
  readonly instance = randomBytes(6).toString('hex');
  #n = 0;
  #buffer: Buffered[] = [];
  #subscribers = new Set<Subscriber>();
  lastEventAt = 0;

  publish(event: LiveEvent): void {
    this.#n += 1;
    this.lastEventAt = Date.now();
    this.#buffer.push({ n: this.#n, event });
    if (this.#buffer.length > BUFFER_SIZE) {
      this.#buffer.shift();
    }
    const f = frame(`${this.instance}:${this.#n}`, event);
    for (const s of this.#subscribers) {
      if (visibleTo(event, s.roles)) {
        s.send(f);
      }
    }
  }

  /** Refuses beyond 3 streams per session and 200 in total, so one user cannot exhaust the server. */
  canSubscribe(sid: string): boolean {
    if (this.#subscribers.size >= MAX_TOTAL) {
      return false;
    }
    let mine = 0;
    for (const s of this.#subscribers) {
      if (s.sid === sid) {
        mine += 1;
      }
    }
    return mine < MAX_PER_SESSION;
  }

  /** Adds a subscriber and returns the frames it missed since lastEventId, or a resync frame. */
  subscribe(s: Subscriber, lastEventId: string | undefined): string[] {
    this.#subscribers.add(s);
    if (!lastEventId) {
      return [];
    }
    const [instance, nText] = lastEventId.split(':');
    const n = Number(nText);
    const oldest = this.#buffer[0]?.n ?? this.#n + 1;
    if (instance !== this.instance || !Number.isInteger(n) || n < oldest - 1 || n > this.#n) {
      return [`event: resync\ndata: {"reason":"eventos perdidos; recarregue os dados"}\n\n`];
    }
    return this.#buffer
      .filter((b) => b.n > n && visibleTo(b.event, s.roles))
      .map((b) => frame(`${this.instance}:${b.n}`, b.event));
  }

  unsubscribe(s: Subscriber): void {
    this.#subscribers.delete(s);
  }

  size(): number {
    return this.#subscribers.size;
  }

  /** On shutdown: ends every stream, so the browsers reconnect to another replica. */
  closeAll(): void {
    for (const s of [...this.#subscribers]) {
      s.end();
    }
    this.#subscribers.clear();
  }
}
