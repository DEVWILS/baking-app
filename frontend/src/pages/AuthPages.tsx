import { useState, type FormEvent } from 'react'
import { Link, Navigate, useNavigate, useSearchParams } from 'react-router'
import { errorMessage } from '../api/client'
import { useLogin, useMe, useRegister } from '../api/hooks'
import { demoAccounts, showDemoAccounts } from '../config'
import { safeNext } from '../lib/navigation'

function goTo(navigate: ReturnType<typeof useNavigate>, next: string) {
  navigate(next, { replace: true })
  if (next.includes('#')) {
    const id = next.split('#')[1]
    window.setTimeout(() => document.getElementById(id)?.scrollIntoView({ behavior: 'smooth' }), 60)
  }
}

export function LoginPage() {
  const [params] = useSearchParams()
  const next = safeNext(params.get('next'))
  const { data: me } = useMe()
  const login = useLogin()
  const navigate = useNavigate()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')

  if (me && !login.isSuccess) return <Navigate to={next} replace />

  const submit = (e: FormEvent) => {
    e.preventDefault()
    login.mutate({ email, password }, { onSuccess: () => goTo(navigate, next) })
  }

  return (
    <main className="page narrow">
      <p className="eyebrow">Welcome back</p>
      <h1 className="page-title">Log in</h1>
      <form className="form" onSubmit={submit} noValidate>
        <label>
          Email
          <input type="email" autoComplete="email" value={email} onChange={(e) => setEmail(e.target.value)} required />
        </label>
        <label>
          Password
          <input type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} required />
        </label>
        {login.isError && (
          <p className="form-error" role="alert">
            {errorMessage(login.error)}
          </p>
        )}
        <button className="primary-button" type="submit" disabled={login.isPending || !email || !password}>
          {login.isPending ? 'Logging in…' : 'Log in'}
        </button>
      </form>
      <p className="muted">
        New here? <Link to={`/register?next=${encodeURIComponent(next)}`}>Create an account</Link>
      </p>

      {showDemoAccounts && (
        <aside className="demo-accounts" aria-label="Demo accounts">
          <p className="eyebrow">Demo accounts</p>
          <p className="muted">This is a demo. Try it as a customer, or as staff to see the order board.</p>
          <div className="demo-buttons">
            <button
              className="link-button"
              type="button"
              onClick={() => {
                setEmail(demoAccounts.customer.email)
                setPassword(demoAccounts.customer.password)
              }}
            >
              Fill in the demo customer
            </button>
            <button
              className="link-button"
              type="button"
              onClick={() => {
                setEmail(demoAccounts.admin.email)
                setPassword(demoAccounts.admin.password)
              }}
            >
              Fill in the demo admin
            </button>
          </div>
        </aside>
      )}
    </main>
  )
}

export function RegisterPage() {
  const [params] = useSearchParams()
  const next = safeNext(params.get('next'))
  const { data: me } = useMe()
  const register = useRegister()
  const navigate = useNavigate()
  const [name, setName] = useState('')
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')

  if (me && !register.isSuccess) return <Navigate to={next} replace />

  const submit = (e: FormEvent) => {
    e.preventDefault()
    register.mutate({ name, email, password }, { onSuccess: () => goTo(navigate, next) })
  }

  return (
    <main className="page narrow">
      <p className="eyebrow">Order ahead</p>
      <h1 className="page-title">Create an account</h1>
      <form className="form" onSubmit={submit} noValidate>
        <label>
          Name
          <input autoComplete="name" value={name} onChange={(e) => setName(e.target.value)} maxLength={100} required />
        </label>
        <label>
          Email
          <input type="email" autoComplete="email" value={email} onChange={(e) => setEmail(e.target.value)} required />
        </label>
        <label>
          Password
          <input
            type="password"
            autoComplete="new-password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            minLength={8}
            maxLength={128}
            required
            aria-describedby="password-hint"
          />
          <span id="password-hint" className="hint">
            At least 8 characters.
          </span>
        </label>
        {register.isError && (
          <p className="form-error" role="alert">
            {errorMessage(register.error)}
          </p>
        )}
        <button className="primary-button" type="submit" disabled={register.isPending || !name || !email || password.length < 8}>
          {register.isPending ? 'Creating your account…' : 'Create account'}
        </button>
      </form>
      <p className="muted">
        Already have an account? <Link to={`/login?next=${encodeURIComponent(next)}`}>Log in</Link>
      </p>
    </main>
  )
}
