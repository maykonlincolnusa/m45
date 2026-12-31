// What each occurrence means in words, where a person acts on it, and which domain of the report it is in.
// Sentences are built only from what the central answered.

import { BLOCK_REASON, fmtMinutes, fmtMoney, fmtTemp } from './labels';

export const SEVERITY = {
  CRITICAL: { label: 'Crítica', tone: 'crit', icon: 'stop' },
  ATTENTION: { label: 'Atenção', tone: 'warn', icon: 'alert' },
  NOTICE: { label: 'Aviso', tone: 'info', icon: 'info' },
};

export const OCCURRENCE_STATUS = {
  OPEN: { label: 'Sem ninguém cuidando', tone: 'warn', icon: 'clock' },
  ACKNOWLEDGED: { label: 'Alguém está cuidando', tone: 'info', icon: 'check' },
  CLOSED: { label: 'Encerrada', tone: 'muted', icon: 'check' },
};

export const CLOSED_AS = { RESOLVED: 'resolvida', DISMISSED: 'descartada por uma pessoa' };

export const CHANGE = {
  OPENED: 'começou', RAISED: 'ficou mais grave', ACKNOWLEDGED: 'foi assumida', ESCALATED: 'subiu para a gestão', CLOSED: 'terminou',
};

export const SERVICE = {
  telemetry: 'Temperatura', inventory: 'Estoque', orders: 'Pedidos', yard: 'Pátio', audit: 'Auditoria', bff: 'API do painel',
};

const OPERATION = { LOAD: 'carga', UNLOAD: 'descarga' };

/** The name of a piece of work whose usual length is learned: "yard.operation.VUC.LOAD". */
export function stageName(stage = '') {
  const [, step, vehicle, operation] = stage.split('.');
  switch (step) {
    case 'decision':
      return 'decisão da qualidade';
    case 'picking':
      return 'separação do pedido';
    case 'to-dock':
      return 'caminho até a doca';
    case 'exit':
      return 'saída do pátio';
    case 'operation':
      return `${OPERATION[operation] ?? 'operação'} na doca (${(vehicle ?? '').toLowerCase()})`;
    default:
      return stage;
  }
}

/** Title, explanation and the screen where a person solves it. */
export function explain(o) {
  const f = o.facts ?? {};
  switch (o.kind) {
    case 'TRUCK_WAIT':
      return o.severity === 'CRITICAL'
        ? { title: `Caminhão ${o.label} passou de ${fmtMinutes(f.freeMinutes)} de espera`, text: `Cada hora a mais custa ${fmtMoney(o.centsPerHour)}, pela estimativa.`, href: '/patio', act: 'Ir ao pátio' }
        : { title: `Caminhão ${o.label} precisa de doca`, text: `Se não encostar agora, passa do limite e começa a custar ${fmtMoney(o.centsPerHour)} por hora.`, href: '/patio', act: 'Ir ao pátio' };
    case 'DOCK_BLOCKED':
      return { title: `${o.label} está bloqueada`, text: f.reason ?? '', href: '/patio', act: 'Ir ao pátio' };
    case 'ORDER_BLOCKED':
      return { title: `Pedido ${o.label} está bloqueado`, text: BLOCK_REASON[f.reason] ?? 'Não pode ser separado nem expedido.', href: '/pedidos?status=BLOCKED', act: 'Ver o pedido' };
    case 'QUARANTINE':
      return { title: `Lote ${o.label} espera a decisão da qualidade`, text: `${f.quantity ?? '—'} un. na posição ${f.positionCode ?? '—'}, zona ${f.zoneCode ?? '—'}.`, href: '/qualidade', act: 'Decidir' };
    case 'SHIPMENT_FLAGGED':
      return { title: `${o.repeats === 1 ? 'Uma carga saiu' : `${o.repeats} cargas saíram`} da ${o.label} durante uma excursão`, text: `É preciso avisar quem recebeu. A mais recente: lote ${f.lotNumber ?? '—'}, ${f.quantity ?? '—'} un.`, href: '/pedidos', act: 'Ver pedidos' };
    case 'EXCURSION':
      return { title: `${o.label} está fora da faixa de temperatura`, text: `Pico de ${fmtTemp(f.peakC)} na abertura. Os lotes da zona ficam bloqueados.`, href: `/linha-do-tempo/${f.excursionId}`, act: 'Ver a excursão' };
    case 'SENSOR_SILENT':
      return { title: `Sensor ${o.label} parou de responder`, text: `Sem ele, a zona ${f.zoneCode ?? '—'} fica com menos olhos.`, href: '/temperatura', act: 'Ver a zona' };
    case 'SENSOR_DIVERGENCE':
      return { title: `Sensores da ${o.label} não concordam`, text: `Diferença de ${fmtTemp(f.deltaC)}; o limite é ${fmtTemp(f.limitC)}. Um deles pode estar descalibrado.`, href: '/temperatura', act: 'Ver a zona' };
    case 'STAGE_SLOW': {
      const href = { inventory: '/qualidade', orders: '/pedidos' }[o.domain] ?? '/patio';
      return { title: `${o.label}: ${stageName(f.stage)} demora mais que o normal`, text: `O normal é cerca de ${fmtMinutes(f.usualMinutes)}.`, href, act: 'Ver onde parou' };
    }
    case 'SERVICE_DOWN':
      return {
        title: `Serviço parado: ${SERVICE[o.label] ?? o.label}`,
        text: f.missing?.length ? `Ele mesmo aponta falta de: ${f.missing.join(', ')}.` : 'Ele não responde. O que esta tela mostra dele pode estar desatualizado.',
      };
    case 'AUDIT_BROKEN':
      return { title: 'A trilha de auditoria foi alterada', text: 'Um registro não confere com a cadeia. Verifique qual antes de confiar no histórico.', href: '/auditoria', act: 'Verificar a trilha' };
    case 'MESSAGE_REFUSED':
      return { title: `Mensagem recusada em ${o.label}`, text: `O serviço ${f.consumerGroup ?? ''} não aceitou o conteúdo. Ela ficou guardada para análise.`, href: '/auditoria', act: 'Ver a trilha' };
    default:
      return { title: `${o.kind}: ${o.label}`, text: '' };
  }
}

/** The domains of the report. `of` says which lines belong to it; `watches`, what is being looked for. */
export const AREAS = [
  { key: 'temperatura', title: 'Temperatura', icon: 'thermo', href: '/temperatura', service: 'telemetry', of: (l) => l.kind === 'SENSOR_SILENT' || l.kind === 'SENSOR_DIVERGENCE', watches: 'sensor que parou de responder e sensores da mesma zona que não concordam' },
  { key: 'excursao', title: 'Excursão', icon: 'stop', href: '/excursoes', service: 'telemetry', of: (l) => l.kind === 'EXCURSION', watches: 'zona fora da faixa por mais tempo que o permitido' },
  { key: 'quarentena', title: 'Quarentena', icon: 'lock', href: '/quarentena', service: 'inventory', of: (l) => l.kind === 'QUARANTINE' || l.kind === 'SHIPMENT_FLAGGED', watches: 'lote bloqueado sem decisão e lote que saiu durante uma excursão' },
  { key: 'pedidos', title: 'Pedidos', icon: 'list', href: '/pedidos', service: 'orders', of: (l) => l.kind === 'ORDER_BLOCKED' || l.stage.startsWith('orders.'), watches: 'pedido bloqueado e separação mais lenta que o normal' },
  { key: 'qualidade', title: 'Qualidade', icon: 'check', href: '/qualidade', service: 'inventory', of: (l) => l.stage.startsWith('inventory.'), watches: 'decisão mais lenta que o normal' },
  { key: 'auditoria', title: 'Auditoria', icon: 'shield', href: '/auditoria', service: 'audit', of: (l) => l.kind === 'AUDIT_BROKEN', watches: 'registro da trilha alterado ou apagado; a cadeia inteira é conferida a cada minuto' },
  { key: 'patio', title: 'Pátio e docas', icon: 'truck', href: '/patio', service: 'yard', of: (l) => l.kind === 'TRUCK_WAIT' || l.kind === 'DOCK_BLOCKED' || l.stage.startsWith('yard.'), watches: 'espera perto ou além do limite, doca bloqueada e etapa mais lenta que o normal' },
  { key: 'sistema', title: 'Sistema', icon: 'tower', of: (l) => l.kind === 'SERVICE_DOWN' || l.kind === 'MESSAGE_REFUSED', watches: 'serviço que não responde e mensagem recusada' },
];

/** Whether the service behind an area is being checked now: "UP", "DOWN" or "UNKNOWN". */
export function watched(area, services = []) {
  return area.service ? (services.find((s) => s.name === area.service)?.status ?? 'UNKNOWN') : 'UP';
}

export function fmtSeconds(s) {
  if (typeof s !== 'number') return '—';
  if (s < 60) return `${Math.round(s)} s`;
  return fmtMinutes(s / 60);
}
