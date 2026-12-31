// Configuration from environment variables only (same image locally, on Kubernetes and in any cloud).
// A missing required variable stops the process at start, naming the variable and never its value.

export interface KafkaSettings {
  brokers: string[];
  saslMechanism: '' | 'PLAIN' | 'SCRAM-SHA-256' | 'SCRAM-SHA-512';
  saslUsername: string;
  saslPassword: string;
  tls: boolean;
}

export interface Config {
  host: string;
  port: number;
  /** Origin of the panel: the only origin allowed by CORS and on state-changing requests. */
  webOrigin: string;
  /** Public URL of this API, as the browser sees it (redirect URI of the login). */
  publicUrl: string;
  oidc: {
    issuer: string;
    metadataUrl: string;
    clientId: string;
    clientSecret: string;
    audience: string;
    allowHttp: boolean;
  };
  sessionSecret: string;
  cookieSecure: boolean;
  /** Absolute session lifetime: after it, a new login is required even with a valid refresh token. */
  sessionMaxSeconds: number;
  upstream: {
    telemetry: string;
    inventory: string;
    orders: string;
    yard: string;
    alerts: string;
    audit: string;
    simulator: string;
  };
  simulatorSecret: string;
  kafka: KafkaSettings;
  trustProxy: boolean;
  logLevel: string;
  /**
   * TV mode: GET /tv/snapshot without login, read-only, with only zones, temperatures, statuses and counters
   * (docs/decisoes/0020-modo-tv.md). Off unless TV_MODE=true.
   */
  tvMode: boolean;
}

// Only erasable TypeScript syntax: Node runs these files directly, stripping the types.
class Env {
  missing: string[] = [];
  readonly source: Record<string, string | undefined>;

  constructor(source: Record<string, string | undefined>) {
    this.source = source;
  }

  required(key: string): string {
    const v = this.source[key];
    if (v === undefined || v === '') {
      this.missing.push(key);
      return '';
    }
    return v;
  }

  optional(key: string, def: string): string {
    const v = this.source[key];
    return v === undefined || v === '' ? def : v;
  }

  bool(key: string, def: boolean): boolean {
    const v = this.optional(key, def ? 'true' : 'false').toLowerCase();
    if (v !== 'true' && v !== 'false') {
      this.missing.push(`${key} (true ou false)`);
    }
    return v === 'true';
  }

  int(key: string, def: number): number {
    const n = Number.parseInt(this.optional(key, String(def)), 10);
    if (!Number.isFinite(n) || n <= 0) {
      this.missing.push(`${key} (inteiro positivo)`);
    }
    return n;
  }
}

function origin(value: string, key: string, env: Env): string {
  try {
    const u = new URL(value);
    return u.origin;
  } catch {
    env.missing.push(`${key} (URL)`);
    return '';
  }
}

export function loadConfig(source: Record<string, string | undefined> = process.env): Config {
  const e = new Env(source);
  const issuer = e.required('OIDC_ISSUER');
  const mechanism = e.optional('KAFKA_SASL_MECHANISM', '').toUpperCase();
  if (!['', 'PLAIN', 'SCRAM-SHA-256', 'SCRAM-SHA-512'].includes(mechanism)) {
    e.missing.push('KAFKA_SASL_MECHANISM (PLAIN, SCRAM-SHA-256 ou SCRAM-SHA-512)');
  }
  const cfg: Config = {
    host: e.optional('HOST', '0.0.0.0'),
    port: e.int('PORT', 4000),
    webOrigin: origin(e.required('WEB_ORIGIN'), 'WEB_ORIGIN', e),
    publicUrl: e.required('PUBLIC_URL').replace(/\/+$/, ''),
    oidc: {
      issuer,
      metadataUrl: e.optional('OIDC_METADATA_URL', `${issuer.replace(/\/+$/, '')}/.well-known/openid-configuration`),
      clientId: e.required('OIDC_CLIENT_ID'),
      clientSecret: e.required('OIDC_CLIENT_SECRET'),
      audience: e.optional('OIDC_AUDIENCE', 'torre-bff'),
      allowHttp: e.bool('OIDC_ALLOW_HTTP', false),
    },
    sessionSecret: e.required('SESSION_SECRET'),
    cookieSecure: e.bool('COOKIE_SECURE', true),
    sessionMaxSeconds: e.int('SESSION_MAX_SECONDS', 8 * 3600),
    upstream: {
      telemetry: e.required('TELEMETRY_URL'),
      inventory: e.required('INVENTORY_URL'),
      orders: e.required('ORDERS_URL'),
      yard: e.required('YARD_URL'),
      alerts: e.required('ALERTS_URL'),
      audit: e.required('AUDIT_URL'),
      simulator: e.required('SIMULATOR_URL'),
    },
    simulatorSecret: e.required('SIMULATOR_CONTROL_SECRET'),
    kafka: {
      brokers: e.required('KAFKA_BROKERS').split(',').map((b) => b.trim()).filter(Boolean),
      saslMechanism: mechanism as KafkaSettings['saslMechanism'],
      saslUsername: e.optional('KAFKA_SASL_USERNAME', ''),
      saslPassword: e.optional('KAFKA_SASL_PASSWORD', ''),
      tls: e.bool('KAFKA_TLS', false),
    },
    trustProxy: e.bool('TRUST_PROXY', false),
    logLevel: e.optional('LOG_LEVEL', 'info'),
    tvMode: e.bool('TV_MODE', false),
  };
  if (cfg.sessionSecret && cfg.sessionSecret.length < 32) {
    e.missing.push('SESSION_SECRET (pelo menos 32 caracteres)');
  }
  if (e.missing.length > 0) {
    throw new Error(`configuração incompleta: ${e.missing.join(', ')}`);
  }
  return cfg;
}
