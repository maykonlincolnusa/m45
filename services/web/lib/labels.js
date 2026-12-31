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

export const VISIT_STATUS = {
  WAITING: { label: 'Aguardando doca', tone: 'muted', icon: 'clock' },
  CALLED: { label: 'Chamado para a doca', tone: 'info', icon: 'bell' },
  DOCKED: { label: 'Na doca', tone: 'info', icon: 'truck' },
  RELEASED: { label: 'Liberado', tone: 'ok', icon: 'check' },
  DEPARTED: { label: 'Saiu do pátio', tone: 'muted', icon: 'arrow' },
};

export const WAIT_RISK = {
  OK: { label: 'No prazo', tone: 'ok', icon: 'check' },
  ATTENTION: { label: 'Falta pouco', tone: 'warn', icon: 'alert' },
  LATE: { label: 'Vai passar do limite', tone: 'crit', icon: 'alert' },
  EXCEEDED: { label: 'Passou do limite', tone: 'crit', icon: 'stop' },
};

export const DOCK_STATE = {
  FREE: { label: 'Livre', tone: 'ok', icon: 'check' },
  CALLED: { label: 'Reservada', tone: 'info', icon: 'bell' },
  DOCKED: { label: 'Em operação', tone: 'info', icon: 'truck' },
  BLOCKED: { label: 'Bloqueada', tone: 'crit', icon: 'lock' },
};

/** Who recorded something: a person by name, a reader by its id, TORRE for what the service itself did. */
export function fmtActor(kind, name) {
  if (kind === 'user') return `pessoa: ${name}`;
  return name?.startsWith('leitor') ? name : 'TORRE';
}

export const VISIT_OUTCOME = { COMPLETED: 'Atendido', LEFT_WITHOUT_SERVICE: 'Saiu sem atendimento' };

export const OPERATION = { LOAD: 'Carregar', UNLOAD: 'Descarregar' };

export const DECISION = { APPROVED: 'aprovada', REFUSED: 'recusada', EXPIRED: 'sem efeito, a situação mudou' };

/** What a person can record by hand when a reader failed, from each status. */
export const NEXT_STEPS = {
  WAITING: ['DOCKED', 'DEPARTED'],
  CALLED: ['DOCKED', 'WAITING', 'DEPARTED'],
  DOCKED: ['RELEASED', 'DEPARTED'],
  RELEASED: ['DEPARTED'],
  DEPARTED: [],
};

export const STEP_LABEL = {
  WAITING: 'Desfazer a chamada', DOCKED: 'Encostou na doca', RELEASED: 'Terminou a operação', DEPARTED: 'Saiu do pátio',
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
  'torre.yard.visit.status.changed.v1': 'Caminhão mudou de etapa',
  'torre.yard.wait.alerted.v1': 'Alerta de tempo de espera',
  'torre.yard.dock.suggested.v1': 'Doca sugerida',
  'torre.yard.suggestion.decided.v1': 'Sugestão respondida',
  'torre.yard.dock.status.changed.v1': 'Doca mudou de situação',
  'torre.alerts.occurrence.changed.v1': 'Ocorrência mudou',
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
  'visit.checkin': 'registrar a chegada de um caminhão',
  'visit.step': 'registrar uma etapa do caminhão',
  'dock.call': 'chamar um caminhão para a doca',
  'dock.approve': 'aprovar a doca sugerida',
  'dock.refuse': 'recusar a doca sugerida',
  'dock.block': 'bloquear uma doca',
  'dock.unblock': 'liberar uma doca bloqueada',
  'alert.acknowledge': 'assumir uma ocorrência',
  'alert.close': 'encerrar uma ocorrência',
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

export const YARD_SIM_COMMANDS = [
  { command: 'truck-arrival', label: 'Chegada de um caminhão' },
  { command: 'rush-hour', label: 'Hora de pico (6 caminhões)' },
  { command: 'reader-offline', target: 'doca-02', label: 'Desligar o leitor da doca 2' },
  { command: 'normal', label: 'Tudo normal' },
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

const money = new Intl.NumberFormat('pt-BR', { style: 'currency', currency: 'BRL' });

/** Amounts travel in cents, as integers. */
export function fmtMoney(cents) {
  return typeof cents === 'number' ? money.format(cents / 100) : '—';
}

export function fmtTonnes(kg) {
  return `${(kg / 1000).toLocaleString('pt-BR', { maximumFractionDigits: 1 })} t`;
}

/** Yard time, in minutes: 200 is "3 h 20 min". */
export function fmtMinutes(minutes) {
  if (typeof minutes !== 'number') return '—';
  const m = Math.abs(Math.round(minutes));
  const h = Math.floor(m / 60);
  if (h === 0) return `${m} min`;
  return m % 60 ? `${h} h ${m % 60} min` : `${h} h`;
}
