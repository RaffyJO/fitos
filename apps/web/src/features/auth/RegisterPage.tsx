import { useState } from 'react'
import { Link, Navigate, useNavigate } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, ApiError } from '../../lib/api'
import { Button, Field, ProblemSummary } from '../../components/ui'
import { sessionKey, useSession } from './session'
import { AuthLayout } from './AuthLayout'

export function RegisterPage() {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { user } = useSession()

  const config = useQuery({ queryKey: ['config'], queryFn: api.publicConfig, staleTime: 60_000 })
  const mode = config.data?.registration_mode ?? 'invite'
  const invitesRequired = mode === 'invite'

  const [email, setEmail] = useState('')
  const [displayName, setDisplayName] = useState('')
  const [password, setPassword] = useState('')
  const [inviteCode, setInviteCode] = useState('')
  const [problem, setProblem] = useState<string | null>(null)
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({})

  const register = useMutation({
    mutationFn: () =>
      api.register({
        email: email.trim(),
        display_name: displayName.trim(),
        password,
        ...(invitesRequired ? { invite_code: inviteCode.trim() } : {}),
      }),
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

  if (user) return <Navigate to="/" replace />

  if (mode === 'closed') {
    return (
      <AuthLayout title="Registration is closed" subtitle="This instance is not accepting new accounts.">
        <p className="text-sm text-ink-2">
          Ask the instance owner to create an account or an invite for you.
        </p>
        <p className="mt-4 text-sm">
          <Link className="text-ink underline decoration-line underline-offset-4" to="/login">
            Back to sign in
          </Link>
        </p>
      </AuthLayout>
    )
  }

  return (
    <AuthLayout
      title="Create account"
      subtitle={
        invitesRequired
          ? 'This instance is invite-only. Paste the code you were given.'
          : 'The first account on a new instance becomes its owner.'
      }
      footer={
        <p className="text-sm text-ink-3">
          Already have an account?{' '}
          <Link className="text-ink underline decoration-line underline-offset-4" to="/login">
            Sign in
          </Link>
        </p>
      }
    >
      <form
        className="flex flex-col gap-4"
        onSubmit={(event) => {
          event.preventDefault()
          setProblem(null)
          setFieldErrors({})
          register.mutate()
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
          label="Display name"
          name="display_name"
          autoComplete="nickname"
          required
          maxLength={80}
          value={displayName}
          error={fieldErrors.display_name}
          onChange={(event) => setDisplayName(event.target.value)}
        />

        <Field
          label="Password"
          type="password"
          name="password"
          autoComplete="new-password"
          required
          minLength={12}
          value={password}
          error={fieldErrors.password}
          hint="At least 12 characters. A passphrase is ideal."
          onChange={(event) => setPassword(event.target.value)}
        />

        {invitesRequired ? (
          <Field
            label="Invite code"
            name="invite_code"
            required
            value={inviteCode}
            error={fieldErrors.invite_code ?? fieldErrors.invite}
            hint="Single use. Ask the owner if it expired."
            onChange={(event) => setInviteCode(event.target.value)}
          />
        ) : null}

        <Button type="submit" disabled={register.isPending}>
          {register.isPending ? 'Creating…' : 'Create account'}
        </Button>
      </form>
    </AuthLayout>
  )
}
