import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AppKeyList } from './AppKeyList'
import { groupKeys } from '../../lib/keyGroups'
import type { AppKeyStatus } from '../../queries/encryptionKeys'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))

const key = (app: string, age: number, overdue = false): AppKeyStatus => ({
  app,
  created_at: '2026-01-01T00:00:00Z',
  age_days: age,
  value_count: 1,
  overdue,
})

describe('AppKeyList', () => {
  afterEach(cleanup)

  it('groups platform keys apart from the rest', () => {
    const g = groupKeys([key('_cp/db', 1), key('blog', 2)])
    expect(g.platform.map((a) => a.app)).toEqual(['_cp/db'])
    expect(g.apps.map((a) => a.app)).toEqual(['blog'])
  })

  it('opens the group with the overdue key and rotates from an icon button', async () => {
    const onRotate = vi.fn()
    render(
      <AppKeyList
        apps={[key('_cp/db', 1), key('blog', 99, true)]}
        maxAgeDays={90}
        onRotate={onRotate}
      />,
    )
    expect(screen.queryByText('_cp/db')).not.toBeInTheDocument()
    await userEvent.click(
      screen.getByRole('button', { name: 'apps.rotate: blog' }),
    )
    expect(onRotate).toHaveBeenCalledWith('blog')
  })
})
