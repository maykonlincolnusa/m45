// Every status is shown with text and an icon, never by color alone.

export const ROLE_LABEL = { operator: 'Operação', quality: 'Qualidade', manager: 'Gestão' };

export const ZONE_STATUS = {
  NORMAL: { label: 'Normal', tone: 'ok', icon: 'check' },
  OUT_OF_RANGE: { label: 'Fora da faixa', tone: 'warn', icon: 'alert' },
  EXCURSION: { label: 'Excursão aberta', tone: 'crit', icon: 'stop' },
  NO_SIGNAL: { label: 'Sem sinal', tone: 'muted', icon: 'nosignal' },
};

export const SENSOR_STATUS = {
  OK: { label: 'Com sinal', tone: 'ok', icon: 'check' },
  NO_SIGNAL: { label: 'Sem sinal', tone: 'muted', icon: 'nosignal' },
};

export const LOT_STATUS = {
  AVAILABLE: { label: 'Disponível', tone: 'ok', icon: 'check' },
  QUARANTINE: { label: 'Em quarentena', tone: 'crit', icon: 'lock' },
  REJECTED: { label: 'Reprovado', tone: 'crit', icon: 'x' },
  EXPIRED: { label: 'Vencido', tone: 'warn', icon: 'clock' },
};

export const HOLD_STATUS = {
  OPEN: { label: 'Aguardando a qualidade', tone: 'warn', icon: 'clock' },
  RELEASED: { label: 'Liberado', tone: 'ok', icon: 'check' },
  REJECTED: { label: 'Reprovado', tone: 'crit', icon: 'x' },
};

export const ORDER_STATUS = {
  CREATED: { label: 'Criado', tone: 'info', icon: 'info' },
  RESERVED: { label: 'Reservado', tone: 'info', icon: 'info' },
  PICKING: { label: 'Em separação', tone: 'info', icon: 'clock' },
  READY: { label: 'Pronto na doca', tone: 'ok', icon: 'check' },
  SHIPPED: { label: 'Expedido', tone: 'ok', icon: 'check' },
  BLOCKED: { label: 'Bloqueado', tone: 'crit', icon: 'lock' },
  CANCELLED: { label: 'Cancelado', tone: 'muted', icon: 'x' },
};

export const BLOCK_REASON = {
  QUARANTINE: 'Lote reservado entrou em quarentena',
  INSUFFICIENT_STOCK: 'Sem saldo disponível para atender',
  CANCELLED_BY_USER: 'Cancelado por usuário',
};

export const ORDER_ACTION = {
  pick: 'Iniciar separação',
  ready: 'Marcar pronto',
  ship: 'Expedir',
  reallocate: 'Reatender com outro lote',
  cancel: 'Cancelar',
};

export const OUTCOME = {
  ALLOWED: { label: 'Permitida', tone: 'ok', icon: 'check' },
  DENIED: { label: 'Negada', tone: 'crit', icon: 'x' },
  FAILED: { label: 'Com falha', tone: 'warn', icon: 'alert' },
};

export const EVENT_LABEL = {
  'torre.telemetry.excursion.opened.v1': 'Excursão aberta',
  'torre.telemetry.excursion.closed.v1': 'Excursão encerrada',
  'torre.telemetry.sensor.status.changed.v1': 'Sensor mudou de estado',
  'torre.telemetry.divergence.changed.v1': 'Divergência entre sensores',
  'torre.telemetry.zone.snapshot.v1': 'Retrato da zona',
  'torre.inventory.quarantine.applied.v1': 'Quarentena aplicada',
  'torre.inventory.quarantine.decided.v1': 'Decisão da qualidade',
  'torre.inventory.shipment.flagged.v1': 'Saída durante a excursão sinalizada',
  'torre.inventory.movement.recorded.v1': 'Movimentação de estoque',
  'torre.orders.order.status.changed.v1': 'Pedido mudou de estado',
  'torre.orders.order.reallocated.v1': 'Pedido reatendido',
  'torre.audit.user.action.v1': 'Ação de usuário',
  'torre.audit.invalid.message.v1': 'Mensagem inválida registrada',
  'torre.dlq.message.v1': 'Mensagem isolada na fila de inválidas',
};

export const ACTION_LABEL = {
  'quarantine.release': 'liberar lote',
  'quarantine.reject': 'reprovar lote',
  'order.pick': 'iniciar separação',
  'order.ready': 'marcar pedido pronto',
  'order.ship': 'expedir pedido',
  'order.reallocate': 'reatender pedido',
  'order.cancel': 'cancelar pedido',
  'simulator.command': 'comandar o simulador',
  'audit.verify': 'verificar a trilha',
};

export const SIM_COMMANDS = [
  { command: 'normal', label: 'Tudo normal' },
  { command: 'cooling-failure', target: 'CF-01', label: 'Falha de refrigeração na CF-01' },
  { command: 'door-open', target: 'CF-01', label: 'Porta aberta na CF-01 (pico curto)' },
  { command: 'sensor-offline', target: 'cf02-s1', label: 'Desligar o sensor cf02-s1' },
  { command: 'sensor-drift', target: 'cf02-s2', label: 'Descalibrar o sensor cf02-s2' },
];

const dateTime = new Intl.DateTimeFormat('pt-BR', { dateStyle: 'short', timeStyle: 'medium' });
const time = new Intl.DateTimeFormat('pt-BR', { timeStyle: 'medium' });
const day = new Intl.DateTimeFormat('pt-BR', { dateStyle: 'short', timeZone: 'UTC' });

export function fmtDateTime(iso) {
  return iso ? dateTime.format(new Date(iso)) : '—';
}

export function fmtTime(iso) {
  return iso ? time.format(new Date(iso)) : '—';
}

export function fmtDay(isoDate) {
  return isoDate ? day.format(new Date(`${isoDate}T00:00:00Z`)) : '—';
}

export function fmtTemp(c) {
  return typeof c === 'number' ? `${c.toLocaleString('pt-BR', { minimumFractionDigits: 1, maximumFractionDigits: 1 })} °C` : '—';
}

export function fmtDuration(fromIso, toIso) {
  if (!fromIso) return '—';
  const s = Math.max(0, Math.round(((toIso ? new Date(toIso) : new Date()) - new Date(fromIso)) / 1000));
  const m = Math.floor(s / 60);
  return m > 0 ? `${m} min ${s % 60} s` : `${s} s`;
}
