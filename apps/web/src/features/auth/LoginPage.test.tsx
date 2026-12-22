import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { LoginPage } from './LoginPage'

function renderLogin() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={['/login']}>
        <LoginPage />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

function jsonResponse(status: number, body: unknown): Response {
  return {
    status,
    ok: status >= 200 && status < 300,
    text: async () => JSON.stringify(body),
  } as unknown as Response
}

describe('LoginPage', () => {
  it('renders both fields and disables submit until filled', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        jsonResponse(200, {
          registration_mode: 'invite',
          garmin_enabled: false,
          ai_enabled: false,
          version: 'dev',
        }),
      ),
    )

    renderLogin()

    expect(await screen.findByLabelText('Email')).toBeInTheDocument()
    expect(screen.getByLabelText('Password')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Sign in' })).toBeDisabled()
  })

  it('shows the server message when credentials are rejected', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url.endsWith('/api/v1/auth/me')) {
        return jsonResponse(401, {
          type: 'about:blank',
          title: 'Unauthorized',
          status: 401,
          code: 'authentication_required',
        })
      }
      if (url.endsWith('/api/v1/config')) {
        return jsonResponse(200, {
          registration_mode: 'invite',
          garmin_enabled: false,
          ai_enabled: false,
          version: 'dev',
        })
      }
      return jsonResponse(401, {
        type: 'about:blank',
        title: 'Unauthorized',
        status: 401,
        code: 'invalid_credentials',
        detail: 'email or password is incorrect',
      })
    })
    vi.stubGlobal('fetch', fetchMock)

    renderLogin()

    const user = userEvent.setup()
    await user.type(await screen.findByLabelText('Email'), 'person@example.com')
    await user.type(screen.getByLabelText('Password'), 'wrong-password-here')
    await user.click(screen.getByRole('button', { name: 'Sign in' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('email or password is incorrect')
  })
})
