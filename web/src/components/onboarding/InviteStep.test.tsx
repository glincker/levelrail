import type { ReactNode } from 'react'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { PREVIEW_SCENES } from '../../dev/onboardingPreview'
import { createPreviewFetch } from '../../dev/onboardingPreviewFetch'
import InviteStep from './InviteStep'
import {
  OnboardingFlowContext,
  type OnboardingDraft,
  type OnboardingFlowValue,
} from './onboardingContext'
import { flowValue } from './flowValue'
import { Wrap } from './onboardingTestKit'

vi.mock('@tanstack/react-router', async (original) => ({
  ...(await original<typeof import('@tanstack/react-router')>()),
  Link: ({ children, to }: { children?: ReactNode; to?: string }) => (
    <a href={to}>{children}</a>
  ),
}))

afterEach(() => vi.unstubAllGlobals())

const writes: string[] = []

function open(mail: boolean, patch: Partial<OnboardingFlowValue> = {}) {
  writes.length = 0
  const scene = PREVIEW_SCENES.find(
    (s) => s.step === 'invite' && Boolean(s.mail) === mail,
  )
  if (!scene) throw new Error('no invite scene')
  const answer = createPreviewFetch(scene, vi.fn<typeof fetch>())
  vi.stubGlobal('fetch', ((input, init) => {
    if (init?.method)
      writes.push(
        `${init.method} ${input instanceof Request ? input.url : input.toString()}`,
      )
    return answer(input, init)
  }) satisfies typeof fetch)
  render(
    <OnboardingFlowContext.Provider value={flowValue(patch)}>
      <InviteStep />
    </OnboardingFlowContext.Provider>,
    { wrapper: Wrap },
  )
}

const type = (email: string) =>
  fireEvent.change(screen.getByLabelText('Email'), { target: { value: email } })

describe('InviteStep', () => {
  it('without email it makes a link in place and says that nothing was sent', async () => {
    open(false)
    expect(await screen.findByText(/Email is not set up, so/)).toBeTruthy()
    fireEvent.click(screen.getByRole('radio', { name: /Operator/ }))
    type('ada@example.com')
    fireEvent.click(screen.getByRole('button', { name: 'Create link' }))

    expect(await screen.findByText(/No email was sent/)).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Copy link' })).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Show QR code' })).toBeTruthy()
    expect(screen.queryByRole('dialog')).toBeNull()
    // Ready for the next person, with the same role.
    expect(screen.getByLabelText<HTMLInputElement>('Email').value).toBe('')
    expect(
      screen.getByRole<HTMLInputElement>('radio', { name: 'Operator' }).checked,
    ).toBe(true)
  })

  it('with email it sends, and claims so only once the log does', async () => {
    open(true)
    const send = await screen.findByRole('button', { name: 'Send invite' })
    type('ada@example.com')
    fireEvent.click(send)
    expect(await screen.findByText(/delivery is not confirmed/)).toBeTruthy()
    expect(screen.queryByText(/Invite email sent/)).toBeNull()
    expect(
      await screen.findByText(
        'Invite email sent to ada@example.com.',
        undefined,
        { timeout: 8000 },
      ),
    ).toBeTruthy()
  }, 12_000)

  it('opens the existing invite instead of making a second one', async () => {
    open(true)
    await screen.findByText('sam@example.com')
    type('sam@example.com')
    fireEvent.click(await screen.findByRole('button', { name: 'Send invite' }))
    expect((await screen.findByRole('alert')).textContent).toContain(
      'already has an open invite',
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Send again' }))
    expect(
      await screen.findByRole('button', { name: 'Copy link' }),
    ).toBeTruthy()
    expect(writes).toEqual([
      'POST /api/v1/invites',
      'DELETE /api/v1/invites/preview-invite',
      'POST /api/v1/invites',
    ])
  })

  it('revokes only on the second press', async () => {
    open(true)
    fireEvent.click(
      await screen.findByRole('button', { name: /Details of the invite/ }),
    )
    fireEvent.click(screen.getByRole('button', { name: 'Revoke' }))
    expect(writes).toEqual([])
    fireEvent.click(screen.getByRole('button', { name: 'Revoke now' }))
    await waitFor(() =>
      expect(screen.queryByText('sam@example.com')).toBeNull(),
    )
  })

  it('keeps what was typed for the way back from email setup', async () => {
    const goTo = vi.fn()
    let draft: OnboardingDraft = {}
    open(false, {
      goTo,
      setDraft: (patch) => {
        draft = { ...draft, ...patch }
      },
    })
    const setUp = await screen.findByRole('button', { name: 'Set up email' })
    type('ada@exam')
    fireEvent.click(setUp)
    expect(goTo).toHaveBeenCalledWith('email')
    expect(draft).toMatchObject({
      returnTo: 'invite',
      invite: { email: 'ada@exam', role: 'viewer' },
    })
  })
})
