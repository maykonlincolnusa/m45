import { headers } from 'next/headers';
import './globals.css';
import { Providers } from './providers';
import { Shell } from './shell';

export const metadata = {
  title: 'TORRE · painel',
  description: 'Torre de controle logística. Ambiente de demonstração com dados simulados.',
  robots: { index: false, follow: false },
};

export const dynamic = 'force-dynamic';

export default async function RootLayout({ children }) {
  await headers(); // per-request rendering: the CSP nonce changes on every request
  const bff = process.env.BFF_PUBLIC_URL || 'http://localhost:4000';
  return (
    <html lang="pt-BR">
      <body>
        <Providers bff={bff}>
          <Shell>{children}</Shell>
        </Providers>
      </body>
    </html>
  );
}
