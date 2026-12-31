'use client';

import Link from 'next/link';
import { usePathname, useSearchParams } from 'next/navigation';
import { Suspense, useEffect, useState } from 'react';
import { ROLE_LABEL, fmtTime } from '@/lib/labels';
import { useData, useTorre } from './providers';
import { Toasts } from './toasts';
import { Icon, Notice } from './ui';

const NAV = [
  { title: null, items: [
    { href: '/torre', label: 'Torre', icon: 'tower', hint: 'O que resolver primeiro', count: 'alerts' },
    { href: '/relatorio', label: 'Relatório', icon: 'chart', hint: 'Falhas por domínio' },
  ] },
  { title: 'Fluxo do incidente', items: [
    { href: '/temperatura', label: 'Temperatura', icon: 'thermo', hint: 'Câmaras e sensores' },
    { href: '/excursoes', label: 'Excursões', icon: 'stop', hint: 'Zonas fora da faixa' },
    { href: '/quarentena', label: 'Quarentena', icon: 'lock', hint: 'O que está bloqueado', count: 'holds' },
    { href: '/pedidos', label: 'Pedidos', icon: 'list', hint: 'Separação e expedição', count: 'blocked' },
    { href: '/qualidade', label: 'Qualidade', icon: 'check', hint: 'Liberar ou reprovar lotes' },
    { href: '/auditoria', label: 'Auditoria', icon: 'shield', hint: 'Trilha encadeada' },
  ] },
  { title: 'Operação', items: [
    { href: '/patio', label: 'Pátio e docas', icon: 'truck', hint: 'Caminhões, tempo de espera e docas', count: 'yard' },
    { href: '/lotes', label: 'Lotes', icon: 'box', hint: 'Saldos por lote e posição' },
  ] },
];

function Clock() {
  const [now, setNow] = useState(null);
  useEffect(() => {
    setNow(new Date());
    const t = setInterval(() => setNow(new Date()), 1000);
    return () => clearInterval(t);
  }, []);
  if (!now) return null;
  return (
    <span className="clock mono" title="Horário desta máquina">
      {now.toLocaleDateString('pt-BR', { weekday: 'short', day: '2-digit', month: '2-digit' })} ·{' '}
      {now.toLocaleTimeString('pt-BR')}
    </span>
  );
}

function Sidebar({ path }) {
  const holds = useData('/api/holds?status=OPEN', { on: ['torre.inventory.'] });
  const orders = useData('/api/orders?status=BLOCKED', { on: ['torre.orders.', 'torre.inventory.'] });
  // Trucks close to the limit or past it. A stay changes risk with an event, so there is no need to poll here.
  const yard = useData('/api/yard', { on: ['torre.yard.'] });
  const board = useData('/api/alerts/board', { on: ['torre.alerts.'] });
  const t = yard.data?.totals;
  // Undefined: the service has not answered. It shows as a question mark, never as "nothing pending".
  const counts = { holds: holds.data?.holds?.length, blocked: orders.data?.orders?.length, yard: t && t.atRisk + t.exceeded, alerts: board.data?.totals.unassigned };
  const silent = { holds: holds.error, blocked: orders.error, yard: yard.error, alerts: board.error };
  return (
    <aside className="side">
      <nav aria-label="Telas">
        {NAV.map((group) => (
          <div key={group.title ?? 'geral'} className="side-group">
            {group.title ? <p className="side-title side-label">{group.title}</p> : null}
            {group.items.map((n) => {
              const count = counts[n.count];
              const unknown = count === undefined && silent[n.count];
              return (
                <Link key={n.href} href={n.href} className={path.startsWith(n.href) ? 'active' : undefined} title={n.hint}>
                  <Icon name={n.icon} />
                  <span className="side-label">{n.label}</span>
                  {count ? <span className="side-count">{count}</span> : null}
                  {unknown ? <span className="side-count side-unknown" title="Sem resposta do serviço">?</span> : null}
                </Link>
              );
            })}
          </div>
        ))}
      </nav>
      <div className="side-foot">
        <a href="/tv" target="_blank" rel="noopener" className="side-tv">
          <Icon name="tv" /> <span className="side-label">Modo TV (sem login)</span>
        </a>
        <p className="muted small side-label">Galpão, sensores e caminhões simulados. Serviços, eventos e trilha são reais.</p>
      </div>
    </aside>
  );
}

const LOGIN_PROBLEM = {
  expirado: 'O login demorou demais ou foi aberto em outra aba. Tente de novo.',
  recusado: 'O login foi cancelado no provedor de identidade.',
  'sem-perfil': 'Este usuário não tem perfil na TORRE (operação, qualidade ou gestão).',
  falhou: 'Não foi possível concluir o login. Tente de novo.',
};

function LiveStatus() {
  const { live, stale } = useTorre();
  if (!stale) {
    return (
      <span className="live tone-ok" title="Recebendo eventos ao vivo">
        <Icon name="live" /> Ao vivo
      </span>
    );
  }
  return (
    <span className="live tone-warn" title="Sem eventos recentes">
      <Icon name="alert" /> {live.state === 'open' ? 'Sem eventos recentes' : 'Reconectando'}
    </span>
  );
}

function StaleWarning() {
  const { stale, live } = useTorre();
  if (!stale) return null;
  return (
    <Notice tone="warn" icon="alert">
      Os dados desta tela podem estar desatualizados
      {live.lastAt ? `: o último sinal da API chegou às ${fmtTime(new Date(live.lastAt).toISOString())}` : ''}. Reconectando
      automaticamente.
    </Notice>
  );
}

function LoginCard() {
  const { login } = useTorre();
  const params = useSearchParams();
  const problem = LOGIN_PROBLEM[params.get('login') ?? ''];
  return (
    <div className="login">
      <h1>TORRE</h1>
      <p>Torre de controle para operações logísticas.</p>
      {problem ? (
        <Notice tone="warn" icon="alert">
          {problem}
        </Notice>
      ) : null}
      <button type="button" className="primary" onClick={login}>
        Entrar
      </button>
      <p className="muted small">
        Usuários de demonstração: operador.demo (operação), qualidade.demo (qualidade) e gestor.demo (gestão). As senhas
        ficam no arquivo .env gerado na instalação.
      </p>
    </div>
  );
}

export function Shell({ children }) {
  const { me, logout } = useTorre();
  const path = usePathname();
  const banner = (
    <div className="demo-banner" role="note">
      <Icon name="info" /> Ambiente de demonstração com dados simulados
    </div>
  );
  if (path.startsWith('/tv')) {
    // TV mode: the banner and the read-only screen, with no menu, login or action.
    return (
      <>
        {banner}
        <main className="tv-main">{children}</main>
      </>
    );
  }
  return (
    <>
      {banner}
      <header className="top">
        <Link href="/torre" className="brand">
          <Icon name="tower" /> TORRE
          <span className="brand-sub">torre de controle logística</span>
        </Link>
        {me ? (
          <div className="who">
            <Clock />
            <LiveStatus />
            <span className="avatar" aria-hidden="true">
              {me.user.name.slice(0, 1).toUpperCase()}
            </span>
            <span className="user">
              {me.user.name} · {me.user.roles.map((r) => ROLE_LABEL[r] ?? r).join(', ')}
            </span>
            <button type="button" className="ghost" onClick={logout}>
              Sair
            </button>
          </div>
        ) : null}
      </header>
      {me ? (
        <div className="app">
          <Sidebar path={path} />
          <main>
            <StaleWarning />
            {children}
          </main>
          <Toasts />
        </div>
      ) : (
        <main>
          {me === undefined ? (
            <p className="muted">Carregando…</p>
          ) : (
            <Suspense>
              <LoginCard />
            </Suspense>
          )}
        </main>
      )}
    </>
  );
}
