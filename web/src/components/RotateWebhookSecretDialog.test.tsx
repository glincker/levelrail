import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { RotateWebhookSecretDialog } from './RotateWebhookSecretDialog'

vi.mock('../queries/gitSources', () => ({
  useRotateGitSourceWebhookSecret: () => ({
    mutate: (
      _revoke: boolean,
      o: { onSuccess: (r: { webhook_secret: string }) => void },
    ) => o.onSuccess({ webhook_secret: 'the-secret' }),
    reset: vi.fn(),
    isPending: false,
    isError: false,
  }),
}))

const pressOutside = () =>
  userEvent.click(
    document.querySelector<HTMLElement>('[data-slot="dialog-overlay"]')!,
  )

async function open() {
  render(
    <AllI18n>
      <RotateWebhookSecretDialog appName="web" />
    </AllI18n>,
  )
  await userEvent.click(screen.getByRole('button', { name: 'Rotate secret' }))
  await screen.findByRole('dialog')
}

describe('RotateWebhookSecretDialog outside press', () => {
  it('closes while nothing is shown', async () => {
    await open()
    await pressOutside()
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  })

  it('keeps the new secret on screen until Done', async () => {
    await open()
    await userEvent.click(screen.getByRole('button', { name: 'Rotate secret' }))
    await pressOutside()
    expect(screen.getByText('the-secret')).toBeVisible()
    await userEvent.click(screen.getByRole('button', { name: 'Done' }))
    await waitFor(() => expect(screen.queryByText('the-secret')).toBeNull())
  })
})
