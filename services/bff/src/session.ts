// Session kept in the browser as an encrypted cookie (AES-256-GCM): no session store, so any number of
// BFF replicas can serve the same user. The browser cannot read it (HttpOnly) nor forge or change it
// (authenticated encryption with a key that never leaves the server).

import { createCipheriv, createDecipheriv, hkdfSync, randomBytes, timingSafeEqual } from 'node:crypto';

export const ROLES = ['operator', 'quality', 'manager'] as const;
export type Role = (typeof ROLES)[number];

export interface Session {
  v: 1;
  /** Random id of this login, used for limits (rate, live connections) and in logs instead of the user. */
  sid: string;
  sub: string;
  name: string;
  roles: Role[];
  accessToken: string;
  accessExp: number; // epoch seconds
  refreshToken: string;
  refreshExp: number; // epoch seconds
  csrf: string;
  startedAt: number; // epoch seconds; the session ends at startedAt + max lifetime
}

/** State of a login in progress, between /auth/login and /auth/callback. */
export interface LoginState {
  v: 1;
  state: string;
  nonce: string;
  verifier: string;
  returnTo: string;
  exp: number;
}

const IV_BYTES = 12;
const TAG_BYTES = 16;
/** Browsers keep cookies up to about 4096 bytes, name and attributes included. */
export const MAX_COOKIE_VALUE = 3900;

export class Sealer {
  readonly #key: Buffer;
  readonly #aad: Buffer;

  constructor(secret: string, purpose: string) {
    // A different key per purpose: a login cookie can never be replayed as a session cookie.
    this.#key = Buffer.from(hkdfSync('sha256', Buffer.from(secret, 'utf8'), Buffer.from('torre-bff'), Buffer.from(purpose), 32));
    this.#aad = Buffer.from(purpose);
  }

  seal(value: unknown): string {
    const iv = randomBytes(IV_BYTES);
    const cipher = createCipheriv('aes-256-gcm', this.#key, iv);
    cipher.setAAD(this.#aad);
    const body = Buffer.concat([cipher.update(JSON.stringify(value), 'utf8'), cipher.final()]);
    return Buffer.concat([iv, body, cipher.getAuthTag()]).toString('base64url');
  }

  /** Returns undefined for anything that was not sealed by this key, changed or truncated. */
  open(sealed: string | undefined): unknown {
    if (!sealed || sealed.length > MAX_COOKIE_VALUE * 2 || !/^[A-Za-z0-9_-]+$/.test(sealed)) {
      return undefined;
    }
    const raw = Buffer.from(sealed, 'base64url');
    if (raw.length < IV_BYTES + TAG_BYTES + 2) {
      return undefined;
    }
    try {
      const decipher = createDecipheriv('aes-256-gcm', this.#key, raw.subarray(0, IV_BYTES));
      decipher.setAAD(this.#aad);
      decipher.setAuthTag(raw.subarray(raw.length - TAG_BYTES));
      const plain = Buffer.concat([decipher.update(raw.subarray(IV_BYTES, raw.length - TAG_BYTES)), decipher.final()]);
      return JSON.parse(plain.toString('utf8'));
    } catch {
      return undefined;
    }
  }
}

export function randomToken(bytes = 32): string {
  return randomBytes(bytes).toString('base64url');
}

export function sameSecret(a: string, b: string): boolean {
  const x = Buffer.from(a);
  const y = Buffer.from(b);
  return x.length === y.length && timingSafeEqual(x, y);
}

export function isSession(v: unknown): v is Session {
  const s = v as Session;
  return (
    typeof s === 'object' && s !== null && s.v === 1 && typeof s.sid === 'string' && typeof s.sub === 'string' &&
    typeof s.name === 'string' && Array.isArray(s.roles) && s.roles.every((r) => (ROLES as readonly string[]).includes(r)) &&
    typeof s.accessToken === 'string' && typeof s.refreshToken === 'string' && Number.isFinite(s.accessExp) &&
    Number.isFinite(s.refreshExp) && typeof s.csrf === 'string' && Number.isFinite(s.startedAt)
  );
}

export function isLoginState(v: unknown): v is LoginState {
  const s = v as LoginState;
  return (
    typeof s === 'object' && s !== null && s.v === 1 && typeof s.state === 'string' && typeof s.nonce === 'string' &&
    typeof s.verifier === 'string' && typeof s.returnTo === 'string' && Number.isFinite(s.exp)
  );
}

/** Only a path of the panel itself: no scheme, no host, no "//", no backslash, no control characters. */
export function safeReturnTo(value: unknown): string {
  if (typeof value !== 'string' || value.length === 0 || value.length > 200) {
    return '/';
  }
  if (!value.startsWith('/') || value.startsWith('//') || value.includes('\\') || /[\u0000-\u001f\u007f]/.test(value)) {
    return '/';
  }
  try {
    // Resolved against a dummy origin it must stay on that origin.
    const u = new URL(value, 'https://panel.invalid');
    return u.origin === 'https://panel.invalid' ? u.pathname + u.search : '/';
  } catch {
    return '/';
  }
}

export function knownRoles(value: unknown): Role[] {
  if (!Array.isArray(value)) {
    return [];
  }
  return ROLES.filter((r) => value.includes(r));
}
