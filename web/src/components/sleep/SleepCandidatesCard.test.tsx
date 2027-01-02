import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  expectCallOnlyAfterConfirm,
  stubApi,
  writes,
} from '../../test/confirmGate'
import { renderInRouter } from '../../test/renderInRouter'
import SleepCandidatesCard from './SleepCandidatesCard'

vi.mock('../../hooks/useCanDeploy', () => ({ useCanDeploy: () => true }))

afterEach(() => {
  vi.unstubAllGlobals()
})

async function renderCard(path: string) {
  const mock = stubApi((url) =>
    url.endsWith('/sleep/overview')
      ? {
          apps: [
            {
              name: 'web',
              enabled: false,
              sleeping: false,
              eligible: false,
              blocker_codes: ['no_wake'],
            },
          ],
        }
      : {
          blockers: [
            {
              code: 'no_wake',
              title: 'Nothing can wake it',
              detail: 'Turn on port wake.',
              fix: {
                kind: 'enable_port_wake',
                label: 'Enable port wake',
                method: 'PUT',
                path,
                body: { idle_minutes: 30, port_wake: true },
              },
            },
          ],
        },
  )
  await renderInRouter(<SleepCandidatesCard />)
  return mock
}

describe('SleepCandidatesCard', () => {
  it('shows what to check before turning sleep on', async () => {
    stubApi(() => ({
      apps: [
        {
          name: 'api',
          enabled: false,
          sleeping: false,
          eligible: true,
          blocker_codes: [],
          warning_codes: ['no_domain', 'unknown_code'],
        },
      ],
    }))
    await renderInRouter(<SleepCandidatesCard />)
    expect(await screen.findByText(/No domain is attached/)).toBeTruthy()
    expect(screen.getAllByRole('listitem')).toHaveLength(1)
  })

  it('turns sleep on for the ticked apps only after the confirm', async () => {
    const app = (name: string, warning_codes: string[] = []) => ({
      name,
      enabled: false,
      sleeping: false,
      eligible: true,
      blocker_codes: [],
      warning_codes,
    })
    const mock = stubApi(() => ({
      apps: [app('api'), app('worker', ['no_domain'])],
    }))
    await renderInRouter(<SleepCandidatesCard />)
    await userEvent.click(
      await screen.findByRole('checkbox', { name: 'Select all' }),
    )
    // The app no request can wake is left for the user to tick.
    await expectCallOnlyAfterConfirm(
      screen.getByRole('button', { name: 'Turn on sleep (1)' }),
      'Turn on',
      writes(mock),
      'PUT /api/v1/apps/api/sleep',
    )
  })

  it('runs a known fix only after the confirm', async () => {
    const mock = await renderCard('/api/v1/apps/web/sleep')
    await expectCallOnlyAfterConfirm(
      await screen.findByRole('button', { name: 'Enable port wake' }),
      'Apply fix',
      writes(mock),
      'PUT /api/v1/apps/web/sleep',
    )
  })

  it('offers no button for a fix aimed at another path', async () => {
    await renderCard('/api/v1/apps/other/sleep')
    expect(
      await screen.findByText(/cannot be run from here/),
    ).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Enable port wake' }),
    ).toBeNull()
  })
})
