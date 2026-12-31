// Calls to the panel API (bff) with the session cookie. Changes carry the session's anti-forgery token.

const READ_TIMEOUT_MS = 15_000; // a read that hangs must end, so the screen can say it is out of date

export class ApiError extends Error {
  constructor(status, message) {
    super(message);
    this.status = status;
  }
}

export function makeApi(bff, csrf, onUnauthorized) {
  async function call(method, path, body) {
    const init = { method, credentials: 'include', headers: {}, cache: 'no-store' };
    if (method === 'GET') {
      init.signal = AbortSignal.timeout(READ_TIMEOUT_MS);
    } else {
      init.headers['x-csrf-token'] = csrf || '';
      if (body !== undefined) {
        init.headers['content-type'] = 'application/json';
        init.body = JSON.stringify(body);
      }
    }
    let r;
    try {
      r = await fetch(bff + path, init);
    } catch {
      throw new ApiError(0, 'sem conexão com a API do painel');
    }
    const data = await r.json().catch(() => ({}));
    if (r.status === 401) {
      onUnauthorized();
    }
    if (!r.ok) {
      throw new ApiError(r.status, typeof data.error === 'string' ? data.error : `erro ${r.status}`);
    }
    return data;
  }
  return { get: (path) => call('GET', path), post: (path, body) => call('POST', path, body) };
}

export function qs(params) {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== null && v !== '') p.set(k, String(v));
  }
  const s = p.toString();
  return s ? `?${s}` : '';
}
