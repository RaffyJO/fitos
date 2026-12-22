import { useState } from 'react'
import { Link, Navigate, useNavigate } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, ApiError } from '../../lib/api'
import { Button, Field, ProblemSummary } from '../../components/ui'
import { sessionKey, useSession } from './session'
import { AuthLayout } from './AuthLayout'

export function LoginPage() {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { user } = useSession()

  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [problem, setProblem] = useState<string | null>(null)
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({})

  const config = useQuery({ queryKey: ['config'], queryFn: api.publicConfig, staleTime: 60_000 })
  const canRegister = config.data ? config.data.registration_mode !== 'closed' : false

  const login = useMutation({
    mutationFn: () => api.login(email.trim(), password),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: sessionKey })
      navigate('/', { replace: true })
    },
    onError: (error: unknown) => {
      if (error instanceof ApiError) {
        setProblem(error.message)
        setFieldErrors(error.fieldErrors())
        return
      }
      setProblem('Could not reach the server. Try again.')
    },
  })

  // Already signed in (for example after a reload with a valid cookie).
  if (user) return <Navigate to="/" replace />

  return (
    <AuthLayout
      title="Sign in"
      subtitle="Your training data stays on this instance."
      footer={
        canRegister ? (
          <p className="text-sm text-ink-3">
            Need an account?{' '}
            <Link className="text-ink underline decoration-line underline-offset-4" to="/register">
              Create one
            </Link>
          </p>
        ) : null
      }
    >
      <form
        className="flex flex-col gap-4"
        onSubmit={(event) => {
          event.preventDefault()
          setProblem(null)
          setFieldErrors({})
          login.mutate()
        }}
        noValidate
      >
        {problem ? <ProblemSummary message={problem} /> : null}

        <Field
          label="Email"
          type="email"
          name="email"
          autoComplete="username"
          required
          value={email}
          error={fieldErrors.email}
          onChange={(event) => setEmail(event.target.value)}
        />

        <Field
          label="Password"
          type="password"
          name="password"
          autoComplete="current-password"
          required
          value={password}
          error={fieldErrors.password}
          onChange={(event) => setPassword(event.target.value)}
        />

        <Button type="submit" disabled={login.isPending || email === '' || password === ''}>
          {login.isPending ? 'Signing in…' : 'Sign in'}
        </Button>
      </form>
    </AuthLayout>
  )
}
