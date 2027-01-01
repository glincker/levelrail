import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { toast } from '@/components/ui/toast'
import { renderInRouter } from '@/test/renderInRouter'
import { AppActionsCard } from './actions/AppActionsCard'
import { ComposeCloneDialog } from './ComposeCloneDialog'
import { ComposeMoveDialog } from './ComposeMoveDialog'
import { ConditionalPromote } from './deploy/ConditionalPromote'
import { SavedViewsMenu } from './SavedViewsMenu'
import { ComposeServiceSettings } from './ComposeServiceSettings'
import { ComposeUpdatesCard } from './ComposeUpdatesCard'
import { CredentialBrokersPanel } from './credentialBrokers/CredentialBrokersPanel'
import { ExternalGateCard } from './deploy/ExternalGateCard'
import { ArchiveSource } from './newapp/ArchiveSource'
import { PipelineCacheVolumesCard } from './pipelineCacheVolumes/PipelineCacheVolumesCard'
import { ShippedCommentToggle } from './ShippedCommentToggle'
import { ReconfigureDialog } from './templates/ReconfigureDialog'

const cases: [string, ReactNode, boolean?][] = [
  ['compose sizes', <ComposeServiceSettings appId="web" />],
  ['compose updates', <ComposeUpdatesCard appId="web" />, true],
  ['credential brokers', <CredentialBrokersPanel appName="web" />],
  ['deploy gate', <ExternalGateCard appName="web" />],
  ['archive source', <ArchiveSource appName="web" />],
  ['cache volumes', <PipelineCacheVolumesCard />],
  ['shipped comments', <ShippedCommentToggle appName="web" />],
  ['reconfigure', <ReconfigureDialog appId="web" />, true],
  [
    'conditional promote',
    <ConditionalPromote
      appName="web"
      to="prod"
      target="web-prod"
      confirm={false}
      needsConfirm={false}
    />,
    true,
  ],
]

describe('request failures', () => {
  afterEach(() => vi.unstubAllGlobals())

  it.each(cases)('%s shows the server error', async (_name, ui, click) => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'boom' }), { status: 500 }),
        ),
      ),
    )
    await renderInRouter(ui)
    if (click) await userEvent.setup().click(await screen.findByRole('button'))
    expect((await screen.findAllByText(/boom/)).length).toBeGreaterThan(0)
  })

  const fail = () =>
    Promise.resolve(
      new Response(JSON.stringify({ error: 'boom' }), { status: 500 }),
    )

  it('compose clone preview shows the server error', async () => {
    vi.stubGlobal('fetch', vi.fn(fail))
    const user = userEvent.setup()
    await renderInRouter(<ComposeCloneDialog appId="web" />)
    await user.click(await screen.findByRole('button', { name: 'Clone stack' }))
    await user.type(await screen.findByLabelText('New stack name'), 'web2')
    await user.click(screen.getByRole('button', { name: 'Preview' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('boom')
  })

  it('compose move preview shows the server error', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        url === '/api/v1/nodes'
          ? Promise.resolve(
              new Response(JSON.stringify([{ id: 'n1', name: 'two' }])),
            )
          : fail(),
      ),
    )
    const user = userEvent.setup()
    await renderInRouter(<ComposeMoveDialog appId="web" />)
    await user.click(await screen.findByRole('button', { name: 'Move stack' }))
    await screen.findByRole('option', { name: 'two' })
    await user.selectOptions(screen.getByRole('combobox'), 'n1')
    expect(await screen.findByRole('alert')).toHaveTextContent('boom')
  })

  it('app actions says deploys and changes could not load', async () => {
    vi.stubGlobal('fetch', vi.fn(fail))
    await renderInRouter(<AppActionsCard appName="web" />)
    expect(
      await screen.findByText('Could not load deploys.'),
    ).toBeInTheDocument()
    expect(
      await screen.findByText(
        'The audit log is not available to your account.',
      ),
    ).toBeInTheDocument()
  })

  it('saved views toasts a failed save', async () => {
    vi.stubGlobal('fetch', vi.fn(fail))
    const add = vi.spyOn(toast, 'add')
    const user = userEvent.setup()
    await renderInRouter(
      <SavedViewsMenu list="apps" current={{}} onApply={() => undefined} />,
    )
    await user.click(await screen.findByRole('button', { name: 'Views' }))
    await user.type(
      await screen.findByLabelText('Save current filters as'),
      'mine',
    )
    await user.click(screen.getByRole('button', { name: 'Save view' }))
    await waitFor(() => {
      expect(add).toHaveBeenCalledWith({ title: 'boom', type: 'error' })
    })
    add.mockRestore()
  })
})
