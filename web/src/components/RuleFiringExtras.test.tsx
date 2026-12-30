import { fireEvent, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../test/renderWithQuery'
import type { AlertHistoryEntry, Silence } from '../types/alertNoise'
import { RuleSilenceEnd } from './RuleFiringExtras'
import { lastFiredByRule } from './ruleFiring'

const expireMutate = vi.fn()
let silences: Silence[] = []

vi.mock('../queries/alertNoise', () => ({
  useSilences: () => ({ data: silences }),
  useExpireSilence: () => ({ mutate: expireMutate, isPending: false }),
}))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => true }),
}))

const silence: Silence = {
  id: 's1',
  matchers: { rule_ids: ['r1'] },
  starts_at: '2026-01-01T00:00:00Z',
  ends_at: '2026-01-01T01:00:00Z',
  created_by: 'dana',
  created_at: '2026-01-01T00:00:00Z',
  status: 'active',
}

beforeEach(() => {
  expireMutate.mockClear()
})

describe('lastFiredByRule', () => {
  it('keeps the newest firing per rule', () => {
    const at = (rule_id: string, when: string) =>
      ({ rule_id, at: when }) as AlertHistoryEntry
    const got = lastFiredByRule([
      at('r1', '2026-01-01T00:00:00Z'),
      at('r1', '2026-01-02T00:00:00Z'),
      at('r2', '2026-01-01T12:00:00Z'),
    ])
    expect(got.get('r1')).toBe('2026-01-02T00:00:00Z')
    expect(got.get('r2')).toBe('2026-01-01T12:00:00Z')
  })
})

describe('RuleSilenceEnd', () => {
  it('ends a silence aimed at this rule only', () => {
    silences = [silence]
    renderWithQueryI18n(
      <RuleSilenceEnd ruleId="r1" ruleName="CPU" silenceId="s1" />,
    )
    fireEvent.click(screen.getByRole('button'))
    expect(expireMutate).toHaveBeenCalledWith('s1', expect.anything())
  })

  it('offers no button for a silence that covers other rules', () => {
    silences = [{ ...silence, matchers: { rule_ids: ['r1', 'r2'] } }]
    renderWithQueryI18n(
      <RuleSilenceEnd ruleId="r1" ruleName="CPU" silenceId="s1" />,
    )
    expect(screen.queryByRole('button')).toBeNull()
  })
})
