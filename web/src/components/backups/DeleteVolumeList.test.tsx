import { render, screen } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import { DeleteVolumeList } from './DeleteVolumeList'

vi.mock('../VolumeLastBackup', () => ({ VolumeLastBackup: () => null }))

it('names every volume that will be destroyed', () => {
  render(
    <DeleteVolumeList
      app="web"
      volumes={[
        { name: 'data', container_path: '/data' },
        { name: 'uploads', container_path: '/srv/uploads' },
      ]}
    />,
  )
  expect(screen.getByText('data')).toBeInTheDocument()
  expect(screen.getByText('uploads')).toBeInTheDocument()
})
