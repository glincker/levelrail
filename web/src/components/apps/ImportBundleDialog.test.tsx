import { act, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { lastXHR, stubXHR } from '../../test/fakeXHR'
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
    stubXHR()
    const answer = {
      app: 'shop',
      services: [],
      secrets_to_set: ['DB_PASSWORD'],
    }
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
    act(() => lastXHR().respond(200, answer))
    fireEvent.click(await screen.findByRole('button', { name: 'Import' }))
    act(() => lastXHR().respond(200, answer))
    await screen.findByText('Imported shop. Set its secrets, then start it.')
    expect(
      screen.getByText('Secrets to set after import: DB_PASSWORD'),
    ).toBeTruthy()
  })

  it('shows percent, then processing, and aborts on cancel', () => {
    stubXHR()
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
    act(() => lastXHR().progress(1, 2))
    expect(screen.getByText('Uploading: 50%')).toBeTruthy()
    act(() => lastXHR().progress(2, 2))
    expect(screen.getByText('Processing...')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(lastXHR().aborted).toBe(true)
    expect(screen.queryByText('Processing...')).toBeNull()
  })
})
