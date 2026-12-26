import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, expect, it, vi } from 'vitest'
import { AppVolumeFilesSection } from './AppVolumeFilesSection'
import '@/test/allI18n'

const upload = vi.fn()
let pending = false

vi.mock('../queries/volumeFiles', () => ({
  volumeFileDownloadURL: () => '#',
  useVolumeFiles: () => ({
    data: {
      path: '',
      truncated: false,
      entries: [
        {
          name: 'a.txt',
          path: 'a.txt',
          type: 'file',
          size: 2048,
          mode: '0644',
          mod_time: '2026-12-01T00:00:00Z',
        },
        {
          name: 'c.txt',
          path: 'c.txt',
          type: 'file',
          size: 10,
          mode: '0644',
          mod_time: '2026-12-01T00:00:00Z',
        },
      ],
    },
    isLoading: false,
    error: null,
  }),
  useUploadVolumeFile: () => ({
    mutate: upload,
    isPending: pending,
    error: null,
  }),
  useDeleteVolumeFile: () => ({ mutate: vi.fn(), error: null }),
}))

vi.mock('./VolumeFileEditor', () => ({
  VolumeFileEditor: ({ path }: { path: string }) => (
    <textarea aria-label={`editor ${path}`} defaultValue="" />
  ),
}))

const pick = (name: string) =>
  fireEvent.change(
    screen.getByLabelText('Upload file', { selector: 'input' }),
    {
      target: { files: [new File(['x'], name)] },
    },
  )

beforeEach(() => {
  upload.mockReset()
  pending = false
})

const show = () =>
  render(
    <AppVolumeFilesSection
      appName="web"
      volumes={[{ name: 'data', path: '/data' } as never]}
    />,
  )

it('shows a readable size', () => {
  show()
  expect(screen.getByText('2.0 KiB')).toBeInTheDocument()
})

it('uploads a new name at once', () => {
  show()
  pick('b.txt')
  expect(upload).toHaveBeenCalledOnce()
})

it('shows a progress bar while an upload runs', () => {
  pending = true
  show()
  expect(screen.getByRole('progressbar')).toBeInTheDocument()
})

it('confirms before another file discards typed text', async () => {
  show()
  fireEvent.click(screen.getByRole('button', { name: 'Edit a.txt' }))
  fireEvent.change(await screen.findByLabelText('editor a.txt'), {
    target: { value: 'typed' },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Edit c.txt' }))
  expect(screen.getByLabelText('editor a.txt')).toHaveValue('typed')
  fireEvent.click(screen.getByRole('button', { name: 'Discard' }))
  expect(screen.getByLabelText('editor c.txt')).toHaveValue('')
})

it('asks before replacing an existing file', () => {
  show()
  pick('a.txt')
  expect(upload).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('button', { name: 'Replace' }))
  expect(upload).toHaveBeenCalledWith(
    expect.objectContaining({ path: 'a.txt' }),
    expect.anything(),
  )
})

it('uploads dropped files one after another', () => {
  upload.mockImplementation((_vars: unknown, opts: { onSuccess: () => void }) =>
    opts.onSuccess(),
  )
  show()
  fireEvent.drop(screen.getByRole('button', { name: 'New file' }), {
    dataTransfer: {
      types: ['Files'],
      files: [new File(['x'], 'x.txt'), new File(['y'], 'y.txt')],
    },
  })
  expect(upload.mock.calls.map((c) => (c[0] as { path: string }).path)).toEqual(
    ['x.txt', 'y.txt'],
  )
})

it('filters the folder by name', () => {
  show()
  fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'c.' } })
  expect(screen.queryByRole('button', { name: 'Edit a.txt' })).toBeNull()
  expect(screen.getByRole('button', { name: 'Edit c.txt' })).toBeInTheDocument()
})
