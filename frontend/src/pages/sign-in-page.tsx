import { useState, type FormEvent } from 'react'

import { api, messageOf } from '../api'
import { Button } from '../components/ui/button'
import { Field } from '../components/ui/field'
import { useTitle } from '../hooks'
import { t } from '../language'

export function SignInPage({ setup, onDone }: { setup: boolean; onDone: () => void }) {
  useTitle(setup ? t('Create your account') : t('Sign in'))
  const [problem, setProblem] = useState('')
  const [busy, setBusy] = useState(false)
  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    if (setup && form.get('password') !== form.get('repeat')) {
      setProblem(t('The two passwords are different.'))
      return
    }
    setBusy(true)
    setProblem('')
    try {
      await api('POST', setup ? '/setup' : '/login', {
        username: form.get('username'),
        password: form.get('password'),
        ...(setup ? { code: form.get('code') } : {}),
      })
      onDone()
    } catch (error) {
      setProblem(messageOf(error))
      setBusy(false)
    }
  }
  return (
    <main className="sign-in">
      <img src="/icon.svg" alt="" width="64" height="64" />
      <h1>{setup ? t('Create your account') : t('Sign in to KeepTrack')}</h1>
      {setup && (
        <p className="muted">
          {t('This account owns the server. You can add more people later, each with a library of their own. To show that the server is yours, enter the setup code from its log:')}{' '}
          <code>docker compose logs app</code>
        </p>
      )}
      <form className="fields" onSubmit={(event) => void submit(event)}>
        {setup && (
          <Field label={t('Setup code')}>
            <input name="code" autoComplete="off" autoCapitalize="characters" spellCheck={false} placeholder="XXXX-XXXX-XXXX" required autoFocus />
          </Field>
        )}
        <Field label={t('User name')}>
          <input name="username" autoComplete="username" required autoFocus={!setup} />
        </Field>
        <Field label={t('Password')}>
          <input name="password" type="password" autoComplete={setup ? 'new-password' : 'current-password'} required minLength={setup ? 8 : undefined} />
        </Field>
        {setup && (
          <Field label={t('Repeat password')}>
            <input name="repeat" type="password" autoComplete="new-password" required />
          </Field>
        )}
        {problem && (
          <p className="problem" role="alert">
            {problem}
          </p>
        )}
        <Button variant="main" type="submit" disabled={busy}>
          {setup ? t('Create account') : t('Sign in')}
        </Button>
      </form>
    </main>
  )
}
