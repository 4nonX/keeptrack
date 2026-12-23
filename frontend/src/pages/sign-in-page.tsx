import { useState, type FormEvent } from 'react'

import { api, messageOf } from '../api'
import { useTitle } from '../hooks'

export function SignInPage({ setup, onDone }: { setup: boolean; onDone: () => void }) {
  useTitle(setup ? 'Create your account' : 'Sign in')
  const [problem, setProblem] = useState('')
  const [busy, setBusy] = useState(false)
  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    if (setup && form.get('password') !== form.get('repeat')) {
      setProblem('The two passwords are different.')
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
      <h1>{setup ? 'Create your account' : 'Sign in to KeepTrack'}</h1>
      {setup && (
        <p className="muted">
          This account owns the server. You can add more people later, each with a library of their own. To show that the server is yours, enter the setup code from its log: <code>docker compose logs app</code>
        </p>
      )}
      <form onSubmit={(event) => void submit(event)}>
        {setup && (
          <label>
            Setup code
            <input name="code" autoComplete="off" autoCapitalize="characters" spellCheck={false} placeholder="XXXX-XXXX-XXXX" required autoFocus />
          </label>
        )}
        <label>
          User name
          <input name="username" autoComplete="username" required autoFocus={!setup} />
        </label>
        <label>
          Password
          <input name="password" type="password" autoComplete={setup ? 'new-password' : 'current-password'} required minLength={setup ? 8 : undefined} />
        </label>
        {setup && (
          <label>
            Repeat password
            <input name="repeat" type="password" autoComplete="new-password" required />
          </label>
        )}
        {problem && (
          <p className="problem" role="alert">
            {problem}
          </p>
        )}
        <button type="submit" className="button button-main" disabled={busy}>
          {setup ? 'Create account' : 'Sign in'}
        </button>
      </form>
    </main>
  )
}
