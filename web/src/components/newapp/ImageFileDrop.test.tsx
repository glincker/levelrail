import { act, fireEvent, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { lastXHR, stubXHR } from '../../test/fakeXHR'
import { renderWithQuery } from '../../test/renderWithQuery'
import { ImageFileDrop } from './ImageFileDrop'

vi.mock('@tanstack/react-router', () => ({ useNavigate: () => vi.fn() }))

beforeEach(() => stubXHR())
afterEach(() => vi.unstubAllGlobals())

function start() {
  renderWithQuery(
    <AllI18n>
      <ImageFileDrop />
    </AllI18n>,
  )
  fireEvent.change(screen.getByLabelText('Choose or drop a file'), {
    target: { files: [new File(['x'], 'img.tar')] },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Upload image' }))
}

it('shows percent, then processing, then the loaded tag', async () => {
  start()
  await vi.waitFor(() => lastXHR())
  act(() => lastXHR().progress(1, 4))
  expect(await screen.findByText('Uploading: 25%')).toBeInTheDocument()
  act(() => lastXHR().progress(4, 4))
  expect(screen.getByText('Processing...')).toBeInTheDocument()
  act(() => lastXHR().respond(200, { refs: ['shop:1'] }))
  expect(await screen.findByText('Loaded shop:1')).toBeInTheDocument()
})

it('keeps the server message and status on a refusal', async () => {
  start()
  await vi.waitFor(() => lastXHR())
  act(() => lastXHR().respond(409, { error: 'tag exists' }))
  expect(await screen.findByText(/tag exists/)).toBeInTheDocument()
  expect(
    screen.getByRole('button', { name: 'Replace existing tags' }),
  ).toBeInTheDocument()
})

it('aborts the request on cancel', async () => {
  start()
  await vi.waitFor(() => lastXHR())
  fireEvent.click(await screen.findByRole('button', { name: 'Cancel' }))
  expect(lastXHR().aborted).toBe(true)
  expect(screen.queryByRole('alert')).toBeNull()
})
