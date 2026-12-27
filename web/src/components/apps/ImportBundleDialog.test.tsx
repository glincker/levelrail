import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import ImportBundleDialog from './ImportBundleDialog'

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    Link: ({ children }: { children: React.ReactNode }) => (
      <a href="/">{children}</a>
    ),
  }
})

afterEach(() => vi.unstubAllGlobals())

describe('ImportBundleDialog', () => {
  it('keeps the secrets to set visible after importing', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({
              app: 'shop',
              services: [],
              secrets_to_set: ['DB_PASSWORD'],
            }),
          ),
        ),
      ),
    )
    render(
      <AllI18n>
        <ImportBundleDialog />
      </AllI18n>,
    )
    fireEvent.click(screen.getByRole('button', { name: 'Import bundle' }))
    fireEvent.change(screen.getByLabelText('Bundle file'), {
      target: { files: [new File(['x'], 'shop.tar')] },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Preview' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Import' }))
    await screen.findByText('Imported shop. Set its secrets, then start it.')
    expect(
      screen.getByText('Secrets to set after import: DB_PASSWORD'),
    ).toBeTruthy()
  })
})
