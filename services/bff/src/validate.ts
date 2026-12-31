// Input validation at the edge: every path parameter, query parameter and body field is checked here
// before anything reaches an internal service. Unknown parameters and fields are refused.

export const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
export const CODE = /^[A-Z0-9][A-Z0-9-]{0,31}$/;
/** Sensor or reader id of the simulator, e.g. cf01-s1 or doca-02. */
export const SENSOR = /^[a-z0-9][a-z0-9-]{0,31}$/;
/** Vehicle code of the site. A plate does not fit: it can identify a person. */
export const VEHICLE = /^CAM-[0-9]{3,6}$/;
export const ORDER = /^PED-[0-9]{4,10}$/;
export const STATUS = /^[A-Z_]{1,32}$/;
export const EVENT_TYPE = /^torre\.[a-z]+(\.[a-z]+)+\.v[0-9]+$/;

/** Control characters, bidirectional overrides and line separators (terminal and log injection). */
const HOSTILE = /[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f-\u009f\u2028\u2029\u202a-\u202e\u2066-\u2069]/;
const HOSTILE_INLINE = /[\u0000-\u001f\u007f-\u009f\u2028\u2029\u202a-\u202e\u2066-\u2069]/;

export class InvalidInput extends Error {
  readonly statusCode = 400;
}

export type Rule = (value: string) => boolean;

export const rules = {
  uuid: (v: string) => UUID.test(v),
  code: (v: string) => CODE.test(v),
  vehicle: (v: string) => VEHICLE.test(v),
  order: (v: string) => ORDER.test(v),
  /** Simulator target: a zone (CF-01), a truck (CAM-103), or a sensor or reader id (cf01-s1). */
  target: (v: string) => CODE.test(v) || SENSOR.test(v),
  status: (v: string) => STATUS.test(v),
  eventType: (v: string) => EVENT_TYPE.test(v) && v.length <= 80,
  text: (max: number) => (v: string) => v.length > 0 && v.length <= max && !HOSTILE_INLINE.test(v),
  int: (min: number, max: number) => (v: string) => /^[0-9]{1,9}$/.test(v) && Number(v) >= min && Number(v) <= max,
  oneOf: (...values: string[]) => (v: string) => values.includes(v),
};

/** Builds the query string for an internal service from the allowed parameters only. */
export function query(input: unknown, allowed: Record<string, Rule>): string {
  const params = new URLSearchParams();
  const source = (input ?? {}) as Record<string, unknown>;
  for (const [key, value] of Object.entries(source)) {
    const rule = allowed[key];
    if (!rule) {
      throw new InvalidInput(`parâmetro desconhecido: ${key.slice(0, 32).replace(/[^A-Za-z0-9_-]/g, '?')}`);
    }
    if (typeof value !== 'string' || !rule(value)) {
      throw new InvalidInput(`parâmetro inválido: ${key}`);
    }
    params.set(key, value);
  }
  const s = params.toString();
  return s ? `?${s}` : '';
}

export function param(value: unknown, rule: Rule, name: string): string {
  if (typeof value !== 'string' || !rule(value)) {
    throw new InvalidInput(`${name} inválido`);
  }
  return value;
}

/** A JSON object with exactly the allowed fields (missing optional fields are fine). */
export function body(input: unknown, allowed: string[]): Record<string, unknown> {
  if (typeof input !== 'object' || input === null || Array.isArray(input)) {
    throw new InvalidInput('o corpo deve ser um objeto JSON');
  }
  for (const key of Object.keys(input)) {
    if (!allowed.includes(key)) {
      throw new InvalidInput(`campo desconhecido: ${key.slice(0, 32).replace(/[^A-Za-z0-9_-]/g, '?')}`);
    }
  }
  return input as Record<string, unknown>;
}

export function integer(value: unknown, min: number, max: number, name: string): number {
  if (typeof value !== 'number' || !Number.isInteger(value) || value < min || value > max) {
    throw new InvalidInput(`${name} inválido`);
  }
  return value;
}

export function flag(value: unknown, name: string): boolean {
  if (typeof value !== 'boolean') {
    throw new InvalidInput(`${name} deve ser true ou false`);
  }
  return value;
}

/** Free text written by a person: line breaks and tabs are allowed, other control characters are not. */
export function justification(value: unknown): string {
  if (typeof value !== 'string') {
    throw new InvalidInput('a justificativa é obrigatória');
  }
  const text = value.trim();
  if (text.length < 10) {
    throw new InvalidInput('a justificativa precisa de pelo menos 10 caracteres');
  }
  if (text.length > 500) {
    throw new InvalidInput('a justificativa pode ter até 500 caracteres');
  }
  if (HOSTILE.test(text)) {
    throw new InvalidInput('a justificativa tem caracteres de controle');
  }
  return text;
}

/** The same rules, for the actions where the person may leave it empty. */
export function optionalJustification(value: unknown): string {
  return value === undefined || value === '' ? '' : justification(value);
}
