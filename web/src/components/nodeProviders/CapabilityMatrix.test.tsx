import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import extensionsEn from '../../locales/en/extensions.json'
import { CapabilityMatrix } from './CapabilityMatrix'
import {
  capabilitySummary,
  createServersBlocked,
  createServersWarning,
  parseCapabilities,
} from './capabilityParse'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['extensions'],
  defaultNS: 'extensions',
  resources: { en: { extensions: extensionsEn } },
  interpolation: { escapeValue: false },
})

const raw = [
  { id: 'servers_create_delete', state: 'enabled', needs: [], unlocked_by: [] },
  {
    id: 'billing_read',
    state: 'off',
    needs: ['billing:read'],
    unlocked_by: ['BillingReadOnly'],
  },
  { id: 'object_storage', state: 'weird' },
  { id: 'brand_new_thing', state: 'partial', needs: ['x:y'] },
  { nope: true },
]

describe('capability parsing', () => {
  it('maps states, tolerates unknown states and drops malformed rows', () => {
    const caps = parseCapabilities(raw)
    expect(caps.map((c) => c.state)).toEqual([
      'enabled',
      'off',
      'unknown',
      'partial',
    ])
    expect(capabilitySummary(caps)).toEqual({
      enabled: 1,
      total: 4,
      attention: true,
    })
  })
  it('treats absence as an empty matrix', () => {
    expect(parseCapabilities(undefined)).toEqual([])
    expect(parseCapabilities({})).toEqual([])
    expect(parseCapabilities({ capabilities: raw })).toHaveLength(4)
  })
  it('blocks only on a definite off', () => {
    const mk = (state: string) =>
      parseCapabilities([{ id: 'servers_create_delete', state }])
    expect(createServersBlocked(mk('off'))).toBe(true)
    expect(createServersBlocked(mk('partial'))).toBe(false)
    expect(createServersBlocked(mk('unknown'))).toBe(false)
    expect(createServersBlocked([])).toBe(false)
    expect(createServersWarning(mk('partial'))).toBe(true)
  })
})

describe('CapabilityMatrix', () => {
  it('shows summary, needs chip and recheck, with a generic label for unknown ids', async () => {
    const onRecheck = vi.fn()
    render(
      <CapabilityMatrix
        capabilities={parseCapabilities(raw)}
        onRecheck={onRecheck}
      />,
    )
    expect(screen.getByText('1 of 4 enabled')).toBeTruthy()
    expect(screen.getByText('billing:read')).toBeTruthy()
    expect(screen.getByText('BillingReadOnly')).toBeTruthy()
    expect(screen.getByText('Other capability')).toBeTruthy()
    await userEvent.click(
      screen.getByRole('button', { name: 'Recheck permissions' }),
    )
    expect(onRecheck).toHaveBeenCalled()
  })
  it('says servers cannot be created when that row is off and hides recheck when all enabled', () => {
    const { rerender } = render(
      <CapabilityMatrix
        capabilities={parseCapabilities([
          { id: 'servers_create_delete', state: 'off' },
        ])}
        onRecheck={() => {}}
      />,
    )
    expect(screen.getByText(/cannot create servers with this key/)).toBeTruthy()
    rerender(
      <CapabilityMatrix
        capabilities={parseCapabilities([
          { id: 'servers_create_delete', state: 'enabled' },
        ])}
        onRecheck={() => {}}
      />,
    )
    expect(
      screen.queryByRole('button', { name: 'Recheck permissions' }),
    ).toBeNull()
  })
  it('renders nothing without capabilities', () => {
    const { container } = render(<CapabilityMatrix capabilities={[]} />)
    expect(container.firstChild).toBeNull()
  })
})

describe('test result field', () => {
  it('reads the matrix from capability_matrix, not capabilities', async () => {
    const { outcomeOf } = await import('./credentialChecks')
    const o = outcomeOf({
      ok: true,
      message: 'ok',
      tested_at: '',
      capability_matrix: raw,
    })
    expect(parseCapabilities(o.capabilities)).toHaveLength(4)
    expect(
      outcomeOf({ ok: true, message: 'ok', tested_at: '' }).capabilities,
    ).toBeUndefined()
  })
})
