import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { expectCallOnlyAfterConfirm, writes } from '../../test/confirmGate'
import { createTestQueryClient } from '@/test/testQueryClient'
import ComposeUploadCard from './ComposeUploadCard'

vi.mock('../../hooks/useCanDeploy', () => ({ useCanDeploy: () => true }))

afterEach(() => {
  vi.unstubAllGlobals()
})

function stubUpload(body: string) {
  const mock = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>(
    () => Promise.resolve(new Response(body)),
  )
  vi.stubGlobal('fetch', mock)
  return mock
}

async function chooseArchive() {
  render(
    <AllI18n>
      <QueryClientProvider client={createTestQueryClient()}>
        <ComposeUploadCard appName="shop" />
      </QueryClientProvider>
    </AllI18n>,
  )
  await userEvent.upload(
    screen.getByLabelText('Project archive'),
    new File(['x'], 'shop.zip'),
  )
  return screen.getByRole('button', { name: 'Upload and deploy' })
}

describe('ComposeUploadCard', () => {
  it('uploads only after the confirm', async () => {
    const mock = stubUpload('{"done":true,"status":202}\n')
    await expectCallOnlyAfterConfirm(
      await chooseArchive(),
      'Upload and deploy',
      writes(mock),
      'POST /api/v1/apps/shop/compose/upload',
    )
    expect(await screen.findByText('Deploy accepted')).toBeInTheDocument()
  })

  it('reports a cut off result line as an interrupted upload', async () => {
    stubUpload('{"log":"building"}\n{"done":tr')
    await userEvent.click(await chooseArchive())
    const dialog = await screen.findByRole('dialog')
    await userEvent.click(
      Array.from(dialog.querySelectorAll('button')).find(
        (b) => b.textContent === 'Upload and deploy',
      ) as HTMLElement,
    )
    expect(
      await screen.findByText(/connection ended before the result arrived/),
    ).toBeInTheDocument()
    expect(screen.getByLabelText('Build log')).toHaveTextContent('building')
  })
})
