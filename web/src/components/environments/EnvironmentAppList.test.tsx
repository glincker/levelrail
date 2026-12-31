import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import type { AppListEntry } from '@/types/appDetail'
import { EnvironmentAppList, SEARCH_AFTER } from './EnvironmentAppList'

vi.mock('@/components/AppRow', () => ({
  AppRow: ({ app }: { app: { name: string } }) => <p>{app.name}</p>,
}))

vi.mock('@tanstack/react-virtual', () => ({
  useVirtualizer: ({ count }: { count: number }) => ({
    getTotalSize: () => count * 64,
    getVirtualItems: () =>
      Array.from({ length: count }, (_, index) => ({
        index,
        key: index,
        start: index * 64,
      })),
    measureElement: () => undefined,
  }),
}))

const apps = (n: number) =>
  Array.from(
    { length: n },
    (_, i) => ({ name: `app-${String(i)}` }) as AppListEntry,
  )

describe('EnvironmentAppList', () => {
  it('has no search box for a short list', () => {
    render(<EnvironmentAppList apps={apps(SEARCH_AFTER)} />, {
      wrapper: AllI18n,
    })
    expect(screen.queryByRole('searchbox')).not.toBeInTheDocument()
  })

  it('filters a long list by name and reports no match', async () => {
    render(<EnvironmentAppList apps={apps(SEARCH_AFTER + 1)} />, {
      wrapper: AllI18n,
    })
    const box = screen.getByRole('searchbox')
    await userEvent.type(box, 'APP-3')
    expect(screen.getByText('app-3')).toBeInTheDocument()
    expect(screen.queryByText('app-4')).not.toBeInTheDocument()
    await userEvent.type(box, 'zzz')
    expect(screen.getByRole('status')).toBeInTheDocument()
  })
})
