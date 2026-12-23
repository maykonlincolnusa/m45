// Entry point. Starts listening at once; the identity provider and Kafka are connected in the background
// (they may still be starting) and /health/ready reports DOWN until they are. SIGTERM: stop taking
// requests, end the live streams (the browsers reconnect elsewhere), flush and close Kafka.

import { buildApp } from './app.ts';
import { loadConfig } from './config.ts';
import { KafkaAuditPublisher, KafkaLiveSource } from './kafka.ts';
import { LiveHub } from './live.ts';
import { OidcClient } from './oidc.ts';
import { HttpUpstream } from './upstream.ts';

const cfg = loadConfig();
const hub = new LiveHub();
const audit = new KafkaAuditPublisher(cfg.kafka);
let app: Awaited<ReturnType<typeof buildApp>>;
const live = new KafkaLiveSource(cfg.kafka, (err) => app.log.warn({ err: err instanceof Error ? err.message : 'erro' }, 'leitura dos eventos ao vivo'));

// The logger exists only after buildApp; OidcClient logs through a small adapter.
const log = {
  info: (obj: object, msg: string) => app.log.info(obj, msg),
  warn: (obj: object, msg: string) => app.log.warn(obj, msg),
};
const oidc = new OidcClient(cfg, log);
app = await buildApp({ cfg, oidc, upstream: new HttpUpstream(), audit, live, hub });

async function retry(what: string, fn: () => Promise<unknown>): Promise<void> {
  for (let attempt = 1; ; attempt++) {
    try {
      await fn();
      return;
    } catch (err) {
      app.log.warn({ attempt, err: err instanceof Error ? err.message : 'erro' }, `${what}: nova tentativa em 3 s`);
      await new Promise((r) => setTimeout(r, 3000));
    }
  }
}

await app.listen({ host: cfg.host, port: cfg.port });
void retry('provedor de identidade', () => oidc.authorizationUrl('warmup', 'warmup', 'warmup-verifier-warmup-verifier-warmup-0'));
void retry('eventos ao vivo', () => live.start((event) => hub.publish(event)));

let stopping = false;
for (const signal of ['SIGTERM', 'SIGINT'] as const) {
  process.on(signal, () => {
    if (stopping) {
      return;
    }
    stopping = true;
    app.log.info({ signal }, 'encerrando');
    const timer = setTimeout(() => process.exit(1), 10_000);
    void (async () => {
      await app.close();
      await live.close();
      await audit.close().catch(() => undefined);
      clearTimeout(timer);
      process.exit(0);
    })();
  });
}
