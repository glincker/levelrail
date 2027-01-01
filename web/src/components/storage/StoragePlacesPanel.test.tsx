import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import StoragePlacesPanel from './StoragePlacesPanel'

const preset = vi.hoisted(() => ({ value: 'minio' }))

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: React.ReactNode }) => <a>{children}</a>,
}))
vi.mock('@/components/ui/RoleGate', () => ({
  RoleGate: ({ children }: { children: React.ReactNode }) => children,
}))
vi.mock('../CreateStorageDestinationDialog', () => ({
  CreateStorageDestinationDialog: () => null,
}))
vi.mock('../StorageDestinationTable', () => ({
  TestButton: () => <button type="button">Test</button>,
}))
vi.mock('../../queries/storage', () => ({
  useStorageDestinationsOptional: () => ({
    isError: false,
    data: Array.from({ length: 5 }, (_, i) => ({
      id: `d${i}`,
      name: `store-${i}`,
      preset: preset.value,
      kind: 's3',
      bucket: 'logs',
      used_bytes: 0,
      over_quota: false,
    })),
  }),
}))

describe('StoragePlacesPanel', () => {
  it('lists the first places with a test action and counts the rest', () => {
    render(
      <AllI18n>
        <StoragePlacesPanel />
      </AllI18n>,
    )
    expect(screen.getByText('store-0')).toBeTruthy()
    expect(screen.queryByText('store-4')).toBeNull()
    expect(screen.getAllByRole('button', { name: 'Test' })).toHaveLength(4)
    expect(screen.getByText(/1 more/)).toBeTruthy()
  })

  it('shows a glyph, not a bare initial, for a preset with no brand mark', () => {
    preset.value = 'custom'
    render(
      <AllI18n>
        <StoragePlacesPanel />
      </AllI18n>,
    )
    expect(screen.queryByText('S')).toBeNull()
    preset.value = 'minio'
  })
})
