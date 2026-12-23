'use client';

import Link from 'next/link';
import { usePathname, useSearchParams } from 'next/navigation';
import { Suspense } from 'react';
import { ROLE_LABEL, fmtTime } from '@/lib/labels';
import { useTorre } from './providers';
import { Icon, Notice } from './ui';

const NAV = [
  { href: '/torre', label: 'Torre' },
  { href: '/lotes', label: 'Lotes' },
  { href: '/quarentena', label: 'Quarentena' },
  { href: '/pedidos', label: 'Pedidos' },
  { href: '/auditoria', label: 'Auditoria' },
];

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
  return (
    <>
      <div className="demo-banner" role="note">
        <Icon name="info" /> Ambiente de demonstração com dados simulados
      </div>
      <header className="top">
        <Link href="/torre" className="brand">
          TORRE
        </Link>
        {me ? (
          <>
            <nav aria-label="Telas">
              {NAV.map((n) => (
                <Link key={n.href} href={n.href} className={path.startsWith(n.href) ? 'active' : undefined}>
                  {n.label}
                </Link>
              ))}
            </nav>
            <div className="who">
              <LiveStatus />
              <span className="user">
                {me.user.name} · {me.user.roles.map((r) => ROLE_LABEL[r] ?? r).join(', ')}
              </span>
              <button type="button" className="ghost" onClick={logout}>
                Sair
              </button>
            </div>
          </>
        ) : null}
      </header>
      <main>
        {me === undefined ? (
          <p className="muted">Carregando…</p>
        ) : me === null ? (
          <Suspense>
            <LoginCard />
          </Suspense>
        ) : (
          <>
            <StaleWarning />
            {children}
          </>
        )}
      </main>
    </>
  );
}
