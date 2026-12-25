import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { PREVIEW_SCENES } from '../../dev/onboardingPreview'
import { createPreviewFetch } from '../../dev/onboardingPreviewFetch'
import EmailStep from './EmailStep'
import { Wrap } from './onboardingTestKit'

const writes: string[] = []

beforeEach(() => {
  writes.length = 0
  const scene = PREVIEW_SCENES.find((s) => s.step === 'email')
  if (!scene) throw new Error('no email scene')
  const answer = createPreviewFetch(scene, vi.fn<typeof fetch>())
  vi.stubGlobal('fetch', ((input, init) => {
    if (init?.method && init.method !== 'GET')
      writes.push(
        `${init.method} ${input instanceof Request ? input.url : input.toString()}`,
      )
    return answer(input, init)
  }) satisfies typeof fetch)
})
afterEach(() => vi.unstubAllGlobals())

it('asks one question at a time and saves the sender before the provider', async () => {
  render(<EmailStep />, { wrapper: Wrap })
  fireEvent.click(await screen.findByRole('button', { name: /^Resend/ }))
  expect(await screen.findByText('Paste its key')).toBeTruthy()
  expect(screen.queryByLabelText('From address')).toBeNull()

  fireEvent.change(screen.getByLabelText('API key'), {
    target: { value: 'typed-value' },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Next' }))
  fireEvent.change(await screen.findByLabelText('From address'), {
    target: { value: 'noreply@example.com' },
  })
  expect(writes).toEqual([])

  fireEvent.click(screen.getByRole('button', { name: 'Save and test' }))
  await waitFor(() =>
    expect(writes).toEqual([
      'PUT /api/v1/settings/email',
      'POST /api/v1/settings/email/providers',
    ]),
  )
  expect(await screen.findByText('Send yourself a test')).toBeTruthy()
})

it('warns that a domain verifying service will refuse a free mailbox', async () => {
  render(<EmailStep />, { wrapper: Wrap })
  fireEvent.click(await screen.findByRole('button', { name: /^Resend/ }))
  fireEvent.change(await screen.findByLabelText('API key'), {
    target: { value: 'typed-value' },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Next' }))
  fireEvent.change(await screen.findByLabelText('From address'), {
    target: { value: 'someone@gmail.com' },
  })
  expect(
    await screen.findByText(/will reject mail from gmail\.com/),
  ).toBeTruthy()
  expect(screen.getByText('How the inbox shows it')).toBeTruthy()
  expect(
    screen.getByRole('link', { name: 'Verify your domain at Resend' }),
  ).toBeTruthy()
})
