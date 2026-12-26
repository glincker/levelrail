import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AppDevicesCard } from './AppDevicesCard'
import { PipelineWebhookDeliveries } from './PipelineWebhookDeliveries'
import { StaticSitesCard } from './StaticSitesCard'
import { ParkedDomainsGroup } from './domains/ParkedDomainsGroup'
import { TemplateHistory } from './mail/TemplateHistory'
import { TokenPanel } from './mail/TokenPanel'
import { jsonResponse } from '../test/newSurfacesI18n'
import { renderWithQueryI18n } from '@/test/renderWithQuery'

const noop = () => {}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('failed list loads', () => {
  it.each([
    [
      'webhook deliveries',
      <PipelineWebhookDeliveries key="w" app="web" name="ci" />,
    ],
    ['static sites', <StaticSitesCard key="s" />],
    ['app devices', <AppDevicesCard key="d" appName="web" />],
    [
      'mail history',
      <TemplateHistory key="h" eventKey="e" onRestored={noop} />,
    ],
    ['mail tokens', <TokenPanel key="t" allowed={[]} onInsert={noop} />],
    ['parked domains', <ParkedDomainsGroup key="p" />],
  ])('offers a retry when %s cannot be read', async (_, view) => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(jsonResponse({ error: 'store down' }, 500))),
    )
    renderWithQueryI18n(view)
    expect(
      await screen.findByRole('button', { name: 'Retry' }),
    ).toBeInTheDocument()
  })
})
