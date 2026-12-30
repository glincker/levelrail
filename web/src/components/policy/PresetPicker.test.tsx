import { QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { PolicyRules } from '../../queries/deployPolicies'
import { expiryOf } from './expiry'
import { PresetPicker } from './PresetPicker'
import { ruleChanges } from './ruleChanges'

const strict: PolicyRules = { forbid_privileged: { mode: 'enforce' } }

describe('ruleChanges', () => {
  it.each<[string, PolicyRules, PolicyRules, number]>([
    ['nothing either side', {}, {}, 0],
    ['off and absent', { forbid_privileged: { mode: 'off' } }, {}, 0],
    ['new rule', {}, strict, 1],
    ['same rule', strict, strict, 0],
    [
      'new limit',
      { max_replicas: { mode: 'warn', limit: 2 } },
      { max_replicas: { mode: 'warn', limit: 3 } },
      1,
    ],
  ])('%s', (_name, current, next, count) => {
    expect(ruleChanges(current, next)).toHaveLength(count)
  })
})

describe('expiryOf', () => {
  it('keeps the time of day, so 90 days is never more than 90', () => {
    const now = new Date(2026, 11, 30, 10, 0)
    expect(expiryOf('2027-03-30', now)).toBe(
      new Date(2027, 2, 30, 10, 0).toISOString(),
    )
  })
})

describe('PresetPicker', () => {
  it('lists what would change before replacing rules', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({
              presets: [{ id: 'start_safe', rules: strict }],
            }),
            { status: 200 },
          ),
        ),
      ),
    )
    const onApply = vi.fn()
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <AllI18n>
          <PresetPicker
            current={{ forbid_privileged: { mode: 'warn' } }}
            disabled={false}
            onApply={onApply}
          />
        </AllI18n>
      </QueryClientProvider>,
    )
    await userEvent.click(
      await screen.findByRole('button', { name: /Start safe/ }),
    )
    expect(onApply).not.toHaveBeenCalled()
    expect(screen.getByRole('dialog')).toHaveTextContent(/to/)
    await userEvent.click(screen.getByRole('button', { name: 'Replace draft' }))
    expect(onApply).toHaveBeenCalledWith(strict)
  })
})
