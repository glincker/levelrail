import { useState } from 'react'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ForwarderEditor } from './ForwarderEditor'
import { jsonResponse, renderWithProviders } from './testUtils'
import type { Forwarder } from '../../queries/domainPolicyTypes'

function Harness({
  initial,
  errors = {},
  onState,
  target,
}: {
  initial: Forwarder[]
  errors?: Record<string, string>
  onState?: (r: Forwarder[]) => void
  target?: { app: string; domain: string }
}) {
  const [rules, setRules] = useState(initial)
  return (
    <ForwarderEditor
      rules={rules}
      onChange={(r) => {
        setRules(r)
        onState?.(r)
      }}
      errors={errors}
      apps={['api', 'web']}
      max={5}
      target={target}
    />
  )
}

describe('ForwarderEditor', () => {
  it('adds a rule and targets another app', async () => {
    const user = userEvent.setup()
    let state: Forwarder[] = []
    renderWithProviders(<Harness initial={[]} onState={(r) => (state = r)} />)
    expect(screen.getByText(/No forwarders/)).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Add forwarder' }))
    await user.selectOptions(screen.getByLabelText('App'), 'api')
    const path = screen.getByLabelText('Path')
    await user.clear(path)
    await user.type(path, '/api')
    expect(state[0]).toMatchObject({
      action: 'app',
      app: 'api',
      match: { kind: 'prefix', path: '/api' },
    })
  })

  it('switches to an external URL and hides strip for regex', async () => {
    const user = userEvent.setup()
    let state: Forwarder[] = []
    renderWithProviders(
      <Harness
        initial={[
          {
            match: { kind: 'prefix', path: '/x' },
            action: 'app',
            app: 'web',
            strip_prefix: true,
          },
        ]}
        onState={(r) => (state = r)}
      />,
    )
    expect(screen.getByLabelText('Strip the matched prefix')).toBeChecked()
    await user.selectOptions(screen.getByLabelText('Match'), 'regex')
    expect(state[0]?.strip_prefix).toBe(false)
    expect(screen.queryByLabelText('Strip the matched prefix')).toBeNull()

    await user.selectOptions(screen.getByLabelText('Send to'), 'url')
    await user.type(screen.getByLabelText('URL'), 'https://api.example.com')
    expect(state[0]).toMatchObject({
      action: 'url',
      url: 'https://api.example.com',
    })
  })

  it('shows validation errors for the rule', () => {
    renderWithProviders(
      <Harness
        initial={[
          {
            match: { kind: 'prefix', path: '/' },
            action: 'url',
            url: 'http://127.0.0.1',
          },
        ]}
        errors={{ 'rules[0].url': '127.0.0.1 is loopback' }}
      />,
    )
    expect(screen.getByRole('alert')).toHaveTextContent(
      'url: 127.0.0.1 is loopback',
    )
  })
})

describe('ForwarderEditor on a direct route', () => {
  it('says unmatched requests go to the route target, not an app', () => {
    renderWithProviders(
      <ForwarderEditor
        rules={[]}
        onChange={() => {}}
        errors={{}}
        apps={[]}
        max={5}
        direct
      />,
    )
    expect(
      screen.getByText(/Every request goes to the route target/),
    ).toBeInTheDocument()
  })
})

describe('ForwarderEditor header conditions', () => {
  it('adds a header condition and flags a bad name', async () => {
    const user = userEvent.setup()
    let state: Forwarder[] = []
    renderWithProviders(<Harness initial={[]} onState={(r) => (state = r)} />)
    await user.click(screen.getByRole('button', { name: 'Add forwarder' }))
    await user.click(
      screen.getByRole('button', { name: 'Add header condition' }),
    )
    await user.type(screen.getByLabelText('Header'), 'bad name')
    expect(screen.getByText(/Header names use letters/)).toBeInTheDocument()
    expect(state[0]?.match.headers?.[0]?.name).toBe('bad name')
  })
})

describe('ForwarderEditor target test', () => {
  afterEach(() => vi.unstubAllGlobals())
  const target = { app: 'web', domain: 'a.example.com' }
  const rule: Forwarder = {
    match: { kind: 'prefix', path: '/docs' },
    action: 'url',
    url: 'https://docs.example.org',
  }

  it('sends the rule as drafted and drops the answer once it changes', async () => {
    const user = userEvent.setup()
    const fetchMock = vi.fn().mockResolvedValue(
      jsonResponse({
        ok: false,
        message: 'The target answered 404.',
        url: 'https://docs.example.org:443/docs',
        host: 'a.example.com',
      }),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithProviders(<Harness initial={[rule]} target={target} />)

    await user.click(screen.getByRole('button', { name: 'Test target' }))
    expect(
      await screen.findByText('The target answered 404.'),
    ).toBeInTheDocument()
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/v1/apps/web/domains/a.example.com/forwarders/test')
    expect(JSON.parse(init.body as string)).toEqual(rule)

    await user.type(screen.getByLabelText('URL'), '/v2')
    expect(screen.queryByText('The target answered 404.')).toBeNull()
  })

  it('shows why the server refused to test', async () => {
    const user = userEvent.setup()
    vi.stubGlobal(
      'fetch',
      vi
        .fn()
        .mockResolvedValue(jsonResponse({ error: 'rule is not valid' }, 400)),
    )
    renderWithProviders(<Harness initial={[rule]} target={target} />)
    await user.click(screen.getByRole('button', { name: 'Test target' }))
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'rule is not valid',
    )
  })
})
