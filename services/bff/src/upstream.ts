// Calls to the internal services with the user's own token. Only fixed paths built by routes.ts are
// requested (no generic proxy), with a timeout, and their errors are translated without internal detail.

export interface UpstreamResult {
  status: number;
  body: unknown;
}

export interface Upstream {
  request(
    base: string,
    path: string,
    init: { method?: 'GET' | 'POST'; token?: string; body?: unknown; requestId: string; timeoutMs?: number; headers?: Record<string, string> },
  ): Promise<UpstreamResult>;
}

const MAX_BODY = 4 * 1024 * 1024;

export class HttpUpstream implements Upstream {
  async request(
    base: string,
    path: string,
    init: { method?: 'GET' | 'POST'; token?: string; body?: unknown; requestId: string; timeoutMs?: number; headers?: Record<string, string> },
  ): Promise<UpstreamResult> {
    const headers: Record<string, string> = { accept: 'application/json', 'x-request-id': init.requestId, ...init.headers };
    if (init.token) {
      headers.authorization = `Bearer ${init.token}`;
    }
    let payload: string | undefined;
    if (init.body !== undefined) {
      headers['content-type'] = 'application/json';
      payload = JSON.stringify(init.body);
    }
    let res: Response;
    try {
      res = await fetch(new URL(path, base), {
        method: init.method ?? 'GET',
        headers,
        body: payload,
        redirect: 'error',
        signal: AbortSignal.timeout(init.timeoutMs ?? 10_000),
      });
    } catch (err) {
      const timeout = err instanceof Error && (err.name === 'TimeoutError' || err.name === 'AbortError');
      return { status: timeout ? 504 : 502, body: { error: 'serviço indisponível' } };
    }
    const text = await res.text();
    if (text.length > MAX_BODY) {
      return { status: 502, body: { error: 'resposta grande demais do serviço interno' } };
    }
    let body: unknown;
    try {
      body = text.length > 0 ? JSON.parse(text) : {};
    } catch {
      return { status: 502, body: { error: 'serviço indisponível' } };
    }
    return translate(res.status, body);
  }
}

/** 2xx and the validation errors of the services pass through; anything else becomes a generic error. */
export function translate(status: number, body: unknown): UpstreamResult {
  if (status >= 200 && status < 300) {
    return { status, body };
  }
  if (status === 401) {
    return { status: 401, body: { error: 'sessão expirada; entre de novo' } };
  }
  if (status === 403) {
    return { status: 403, body: { error: 'perfil sem permissão para esta ação' } };
  }
  if ([400, 404, 409, 422, 429].includes(status)) {
    return { status, body: { error: messageOf(body) } };
  }
  return { status: 502, body: { error: 'serviço indisponível' } };
}

function messageOf(body: unknown): string {
  const error = (body as { error?: unknown } | null)?.error;
  if (typeof error === 'string' && error.length > 0 && error.length <= 300 && !/[\u0000-\u001f]/.test(error)) {
    return error;
  }
  return 'requisição recusada pelo serviço';
}
