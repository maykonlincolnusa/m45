'use client';

import { useState } from 'react';
import { useTorre } from '../providers';
import { Icon, Notice } from '../ui';

export const MIN_REASON = 10;

/** Runs one change of the yard at a time and keeps what went wrong to tell the person. */
export function useChange(after) {
  const { api } = useTorre();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState(null);
  const run = async (path, body) => {
    setBusy(true);
    setError(null);
    try {
      await api.post(path, body);
      return true;
    } catch (err) {
      setError(err.message);
      return false;
    } finally {
      setBusy(false);
      after(); // also after a refusal: what is on the screen may be what was out of date
    }
  };
  return { run, busy, error };
}

export function ChangeError({ error }) {
  return error ? (
    <Notice tone="crit" icon="alert">
      {error}
    </Notice>
  ) : null;
}

/** A reason and its button; the button only works with a reason long enough. */
export function ReasonForm({ id, label, button, icon = 'check', tone, busy, onSend, children }) {
  const [text, setText] = useState('');
  return (
    <form
      className="reason"
      onSubmit={async (e) => {
        e.preventDefault();
        if (await onSend(text)) setText('');
      }}
    >
      {children}
      <label htmlFor={id}>{label}</label>
      <textarea id={id} value={text} rows={2} maxLength={500} onChange={(e) => setText(e.target.value)} />
      <div className="buttons">
        <button type="submit" className={tone} disabled={busy || text.trim().length < MIN_REASON}>
          <Icon name={icon} /> {button}
        </button>
        <span className="muted small">Obrigatória, de {MIN_REASON} a 500 caracteres.</span>
      </div>
    </form>
  );
}
