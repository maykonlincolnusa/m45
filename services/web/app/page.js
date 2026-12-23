'use client';

import { useRouter } from 'next/navigation';
import { useEffect } from 'react';

// Logged in: the Torre screen. Not logged in: the shell shows the login card.
export default function Home() {
  const router = useRouter();
  useEffect(() => router.replace('/torre'), [router]);
  return null;
}
