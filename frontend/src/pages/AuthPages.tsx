import { useState, type FormEvent, type ReactNode } from 'react'
import { Link } from 'react-router'
import { useAuth } from '../auth/useAuth'
import { ErrorAlert } from '../components/Alert'
import { Button } from '../components/Button'
import { TextField } from '../components/Field'
import { Logo } from '../components/Logo'
import { useAction, useDocumentTitle } from '../lib/hooks'

function AuthShell({ title, footer, children }: { title: string; footer: ReactNode; children: ReactNode }) {
  useDocumentTitle(title)
  return (
    <div className="flex min-h-screen flex-col items-center justify-center bg-slate-50 px-4 py-12">
      <Logo className="text-xl text-slate-900" />
      <div className="mt-8 w-full max-w-sm rounded-lg border border-slate-200 bg-white p-6 shadow-sm">
        <h1 className="text-lg font-semibold text-slate-900">{title}</h1>
        <div className="mt-5">{children}</div>
      </div>
      <p className="mt-6 text-sm text-slate-500">{footer}</p>
    </div>
  )
}

export function LoginPage() {
  const { login } = useAuth()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const action = useAction(login)

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    await action.run(email.trim(), password)
  }

  return (
    <AuthShell
      title="Sign in to Eventra"
      footer={
        <>
          New here?{' '}
          <Link to="/register" className="font-medium text-indigo-600 hover:text-indigo-500">
            Create an account
          </Link>
        </>
      }
    >
      <form onSubmit={submit} className="space-y-4" noValidate>
        <ErrorAlert error={action.error} />
        <TextField label="Email" type="email" autoComplete="email" required value={email} onChange={(e) => setEmail(e.target.value)} />
        <TextField
          label="Password"
          type="password"
          autoComplete="current-password"
          required
          value={password}
          onChange={(e) => setPassword(e.target.value)}
        />
        <Button type="submit" className="w-full" loading={action.pending} disabled={!email || !password}>
          Sign in
        </Button>
      </form>
    </AuthShell>
  )
}

const minPasswordLength = 8

export function RegisterPage() {
  const { register } = useAuth()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [organization, setOrganization] = useState('')
  const [touched, setTouched] = useState(false)
  const action = useAction(register)

  const passwordError = touched && password.length > 0 && [...password].length < minPasswordLength ? `Use at least ${minPasswordLength} characters` : undefined

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setTouched(true)
    if ([...password].length < minPasswordLength) {
      return
    }
    await action.run(email.trim(), password, organization.trim())
  }

  return (
    <AuthShell
      title="Create your account"
      footer={
        <>
          Already have an account?{' '}
          <Link to="/login" className="font-medium text-indigo-600 hover:text-indigo-500">
            Sign in
          </Link>
        </>
      }
    >
      <form onSubmit={submit} className="space-y-4" noValidate>
        <ErrorAlert error={action.error} />
        <TextField label="Email" type="email" autoComplete="email" required value={email} onChange={(e) => setEmail(e.target.value)} />
        <TextField
          label="Password"
          type="password"
          autoComplete="new-password"
          required
          value={password}
          onBlur={() => setTouched(true)}
          onChange={(e) => setPassword(e.target.value)}
          error={passwordError}
          hint={`At least ${minPasswordLength} characters`}
        />
        <TextField
          label="Organization name"
          autoComplete="organization"
          required
          maxLength={100}
          value={organization}
          onChange={(e) => setOrganization(e.target.value)}
        />
        <Button type="submit" className="w-full" loading={action.pending} disabled={!email || !password || !organization.trim()}>
          Create account
        </Button>
      </form>
    </AuthShell>
  )
}
