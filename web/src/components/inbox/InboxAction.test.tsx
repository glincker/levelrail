import { screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import deploys from '../../locales/en/deploys.json'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { InboxAction } from './InboxAction'

afterEach(() => {
  vi.unstubAllGlobals()
})

it('says that approving a parked delete deletes the app', async () => {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            id: 'a1',
            service_name: 'web',
            action: 'delete_app',
            image: '',
            status: 'pending',
          }),
          { status: 200 },
        ),
      ),
    ),
  )
  renderWithQueryI18n(
    <InboxAction
      action={{ type: 'deployApproval', approvalId: 'a1' }}
      onDone={vi.fn()}
    />,
  )
  expect(
    await screen.findByText(deploys.approvalPrompt.change.delete_app),
  ).toBeInTheDocument()
})
