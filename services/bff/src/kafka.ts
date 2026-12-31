// Kafka: the BFF publishes every human action (allowed, denied or failed) to audit.actions.v1 and reads
// the operational topics to push them live to the panel (SSE). Only standard Kafka features: no
// transactions, no idempotent producer, no compression (Event Hubs compatibility, docs/decisoes/0010).

import { randomUUID } from 'node:crypto';
import { hostname } from 'node:os';
import {
  Consumer,
  MessagesStreamModes,
  Producer,
  stringDeserializers,
  stringSerializers,
  type MessagesStream,
} from '@platformatic/kafka';
import type { KafkaSettings } from './config.ts';
import type { Role } from './session.ts';

export const AUDIT_TOPIC = 'audit.actions.v1';
export const LIVE_TOPICS = ['telemetry.events.v1', 'inventory.events.v1', 'orders.events.v1', 'yard.events.v1', 'alerts.events.v1', AUDIT_TOPIC];

export type ActionName =
  | 'quarantine.release'
  | 'quarantine.reject'
  | 'order.pick'
  | 'order.ready'
  | 'order.reallocate'
  | 'order.ship'
  | 'order.cancel'
  | 'visit.checkin'
  | 'visit.step'
  | 'dock.call'
  | 'dock.approve'
  | 'dock.refuse'
  | 'dock.block'
  | 'dock.unblock'
  | 'alert.acknowledge'
  | 'alert.close'
  | 'simulator.command'
  | 'audit.verify';
export type TargetKind = 'HOLD' | 'ORDER' | 'VISIT' | 'SUGGESTION' | 'DOCK' | 'OCCURRENCE' | 'SIMULATOR' | 'AUDIT_CHAIN';
export type Outcome = 'ALLOWED' | 'DENIED' | 'FAILED';

export interface UserAction {
  requestId: string;
  actor: { kind: 'user'; id: string; name: string; roles: Role[] };
  action: ActionName;
  target: { kind: TargetKind; id: string };
  outcome: Outcome;
  reason: string | null;
  at: string;
}

/** CloudEvents 1.0 envelope of contracts/events/envelope.v1.schema.json. */
export interface Envelope<T = unknown> {
  specversion: '1.0';
  id: string;
  type: string;
  source: string;
  time: string;
  subject: string;
  correlationid: string;
  datacontenttype: 'application/json';
  data: T;
}

export function userActionEnvelope(action: UserAction, correlationId: string): Envelope<UserAction> {
  return {
    specversion: '1.0',
    id: randomUUID(),
    type: 'torre.audit.user.action.v1',
    source: '/torre/bff',
    time: action.at,
    subject: action.target.id,
    correlationid: correlationId,
    datacontenttype: 'application/json',
    data: action,
  };
}

function baseOptions(settings: KafkaSettings, clientId: string) {
  return {
    clientId,
    bootstrapBrokers: settings.brokers,
    connectTimeout: 5000,
    requestTimeout: 10_000,
    retries: 5,
    retryDelay: 500,
    ...(settings.tls ? { tls: {} } : {}),
    ...(settings.saslMechanism
      ? { sasl: { mechanism: settings.saslMechanism, username: settings.saslUsername, password: settings.saslPassword } }
      : {}),
  };
}

export interface AuditPublisher {
  publish(envelope: Envelope<UserAction>): Promise<void>;
  healthy(): boolean;
  close(): Promise<void>;
}

export class KafkaAuditPublisher implements AuditPublisher {
  readonly #producer: Producer<string, string, string, string>;
  #lastOk = 0;
  #lastError = 0;

  constructor(settings: KafkaSettings) {
    this.#producer = new Producer({
      ...baseOptions(settings, 'torre-bff'),
      serializers: stringSerializers,
      acks: -1, // all in-sync replicas
      idempotent: false,
      autocreateTopics: false,
    });
  }

  async publish(envelope: Envelope<UserAction>): Promise<void> {
    try {
      await this.#producer.send({
        messages: [{ topic: AUDIT_TOPIC, key: envelope.subject, value: JSON.stringify(envelope) }],
      });
      this.#lastOk = Date.now();
    } catch (err) {
      this.#lastError = Date.now();
      throw err;
    }
  }

  healthy(): boolean {
    // Healthy until a send fails, and again after the next successful one.
    return this.#lastError === 0 || this.#lastOk > this.#lastError;
  }

  async close(): Promise<void> {
    await this.#producer.close();
  }
}

/** An event as the panel receives it. */
export interface LiveEvent {
  id: string;
  type: string;
  subject: string;
  time: string;
  correlationId: string;
  data: unknown;
}

export interface LiveSource {
  start(onEvent: (e: LiveEvent) => void): Promise<void>;
  healthy(): boolean;
  close(): Promise<void>;
}

/** Reads from the newest message, in a group of its own per process: every replica sees every event. */
export class KafkaLiveSource implements LiveSource {
  readonly #consumer: Consumer<string, string, string, string>;
  #stream: MessagesStream<string, string, string, string> | undefined;
  #lastFetch = 0;
  #onError: (err: unknown) => void;

  constructor(settings: KafkaSettings, onError: (err: unknown) => void) {
    this.#onError = onError;
    this.#consumer = new Consumer({
      ...baseOptions(settings, 'torre-bff-live'),
      groupId: `torre-bff-live-${hostname()}-${randomUUID().slice(0, 8)}`,
      deserializers: stringDeserializers,
      autocommit: false,
      sessionTimeout: 20_000,
      heartbeatInterval: 3000,
      maxWaitTime: 1000,
      maxBytes: 1 << 20,
      highWaterMark: 256,
    });
  }

  async start(onEvent: (e: LiveEvent) => void): Promise<void> {
    this.#stream = await this.#consumer.consume({ topics: LIVE_TOPICS, mode: MessagesStreamModes.LATEST });
    this.#lastFetch = Date.now();
    this.#stream.on('fetch', () => {
      this.#lastFetch = Date.now();
    });
    this.#stream.on('error', (err: unknown) => this.#onError(err));
    this.#stream.on('data', (message: { value: string }) => {
      const event = parseLive(message.value);
      if (event) {
        onEvent(event);
      }
    });
  }

  healthy(): boolean {
    return this.#stream !== undefined && Date.now() - this.#lastFetch < 30_000;
  }

  async close(): Promise<void> {
    await this.#stream?.close().catch(() => undefined);
    await this.#consumer.close().catch(() => undefined);
  }
}

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
const TYPE = /^torre\.[a-z]+(\.[a-z]+)+\.v[0-9]+$/;

/** Keeps only well-formed envelopes; anything else is dropped (the audit trail keeps it). */
export function parseLive(value: string | undefined): LiveEvent | undefined {
  if (!value || value.length > 256 * 1024) {
    return undefined;
  }
  try {
    const e = JSON.parse(value) as Partial<Envelope>;
    if (
      typeof e.id !== 'string' || !UUID.test(e.id) || typeof e.type !== 'string' || !TYPE.test(e.type) ||
      typeof e.subject !== 'string' || typeof e.time !== 'string' || typeof e.correlationid !== 'string' ||
      typeof e.data !== 'object' || e.data === null
    ) {
      return undefined;
    }
    return { id: e.id, type: e.type, subject: e.subject, time: e.time, correlationId: e.correlationid, data: e.data };
  } catch {
    return undefined;
  }
}
