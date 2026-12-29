import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DeployDetailI18n } from '../../test/deployDetailI18n'
import { renderWithQuery } from '../../test/renderWithQuery'
import { DeployImageSizeLine } from './DeployImageSizeLine'

function serve(imageSize: object) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(new Response(JSON.stringify({ image_size: imageSize }))),
    ),
  )
}

function mount() {
  renderWithQuery(
    <DeployDetailI18n>
      <DeployImageSizeLine appName="web" deployId="dep_1" />
    </DeployDetailI18n>,
  )
}

describe('DeployImageSizeLine', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('says how much the image grew and flags it', async () => {
    serve({
      state: 'compared',
      bytes: 900 * 1024 * 1024,
      previous_bytes: 180 * 1024 * 1024,
      delta_bytes: 720 * 1024 * 1024,
      grew: true,
      warn_percent: 50,
    })
    mount()
    expect(
      await screen.findByText(/Image grew from 180 MiB to 900 MiB/),
    ).toHaveTextContent('50%')
  })

  it('says unknown when no size was recorded', async () => {
    serve({ state: 'unknown', grew: false, warn_percent: 50 })
    mount()
    expect(await screen.findByText('Image size unknown')).toBeInTheDocument()
  })
})
