import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { VolumeFileEditor } from './VolumeFileEditor'

vi.mock('../queries/volumeFiles', () => ({
  useVolumeFileText: () => ({ data: 'old', isLoading: false, error: null }),
  useUploadVolumeFile: () => ({
    mutate: vi.fn(),
    isPending: false,
    error: null,
  }),
}))

const onClose = vi.fn()
beforeEach(() => {
  onClose.mockReset()
})

const show = () =>
  render(
    <AllI18n>
      <VolumeFileEditor
        appName="web"
        volumeName="data"
        path="a.txt"
        onClose={onClose}
      />
    </AllI18n>,
  )

it('closes at once when nothing changed', () => {
  show()
  fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
  expect(onClose).toHaveBeenCalledOnce()
})

it('asks before dropping typed text', () => {
  show()
  fireEvent.change(screen.getByRole('textbox'), { target: { value: 'new' } })
  fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
  expect(onClose).not.toHaveBeenCalled()
  expect(screen.getByRole('dialog')).toBeInTheDocument()
})
