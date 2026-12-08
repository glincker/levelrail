import { fireEvent, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import dbBranches from '../../../locales/en/dbBranches.json'
import type { DatabaseMasking } from '../../../queries/databaseMasking'
import { MaskingRulesCard } from './MaskingRulesCard'
import { draftProblem, toDraft, toWire, weakens } from './maskingDraft'

const state = vi.hoisted(() => ({
  masking: undefined as DatabaseMasking | undefined,
  mutate: vi.fn(),
}))

vi.mock('../../../queries/databaseMasking', async (orig) => ({
  ...(await orig<typeof import('../../../queries/databaseMasking')>()),
  useDatabaseMasking: () => ({
    data: state.masking,
    isLoading: false,
    error: null,
  }),
  useSetDatabaseMasking: () => ({
    mutate: state.mutate,
    reset: vi.fn(),
    error: null,
    isPending: false,
  }),
}))
vi.mock('../../../queries/databaseBranches', () => ({
  useDatabaseBranches: () => ({ data: { root: 'main', branches: [] } }),
}))
vi.mock('../../../queries/databaseViewer', () => ({
  useDatabaseFullSchema: () => ({ data: undefined }),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { dbBranches } },
  defaultNS: 'dbBranches',
  interpolation: { escapeValue: false },
})

const show = (name = 'main') =>
  render(
    <I18nextProvider i18n={i18n}>
      <MaskingRulesCard name={name} />
    </I18nextProvider>,
  )

const type = (label: string, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } })

describe('MaskingRulesCard', () => {
  beforeEach(() => {
    state.mutate.mockReset()
    state.masking = {
      database: 'main',
      engine: 'postgres',
      supported: true,
      version: 1,
      rules: [
        {
          schema: 'public',
          table: 'users',
          column: 'email',
          transform: 'hash',
        },
      ],
    }
  })

  it('saves an added rule without asking', () => {
    show()
    const save = screen.getByRole('button', { name: 'Save rules' })
    expect(save).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'Add rule' }))
    expect(save).toBeDisabled()
    type('Table for rule 2', 'users')
    type('Column for rule 2', 'name')
    fireEvent.click(save)
    expect(state.mutate).toHaveBeenCalledWith(
      [
        state.masking?.rules[0],
        { schema: 'public', table: 'users', column: 'name', transform: 'hash' },
      ],
      expect.anything(),
    )
  })

  it('asks before saving weaker rules', () => {
    show()
    fireEvent.click(screen.getByRole('button', { name: 'Remove rule 1' }))
    fireEvent.click(screen.getByRole('button', { name: 'Save rules' }))
    expect(state.mutate).not.toHaveBeenCalled()
    expect(screen.getByText('Save weaker masking?')).toBeInTheDocument()
  })

  it('points a branch at its source', () => {
    show('main-copy')
    expect(screen.getByText(/source database main/)).toBeInTheDocument()
  })

  it('explains an unsupported engine', () => {
    state.masking = {
      database: 'main',
      engine: 'redis',
      supported: false,
      version: 0,
      rules: [],
    }
    show()
    expect(screen.getByText(/not redis/)).toBeInTheDocument()
  })
})

describe('maskingDraft', () => {
  const rule = { table: 't', column: 'c', transform: 'fixed' as const }

  it('drops values the server would refuse and finds problems', () => {
    const [draft] = toDraft([{ ...rule, value: 'x' }])
    expect(toWire([{ ...draft!, transform: 'hash' }])[0]).not.toHaveProperty(
      'value',
    )
    expect(draftProblem([{ ...rule, column: '' }])).toBe('incomplete')
    expect(draftProblem([rule, { ...rule, schema: 'public' }])).toBe(
      'duplicate',
    )
    expect(weakens([rule], [{ ...rule, value: 'y' }])).toBe(true)
    expect(weakens([rule], [rule, { ...rule, column: 'd' }])).toBe(false)
  })
})
