import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { SourceMapList } from './SourceMapList'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AllI18n } from '@/test/allI18n'

vi.mock('@/hooks/useBrand', () => ({
  useBrand: () => ({ BinaryName: 'testbrand', ShortName: 'testbrand' }),
}))

function renderList(sourcemaps: unknown[], latestRelease?: string) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(new Response(JSON.stringify({ sourcemaps })))),
  )
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <SourceMapList app="web" latestRelease={latestRelease} />
    </QueryClientProvider>,
    { wrapper: AllI18n },
  )
}

const map = (file: string) => ({
  release: 'v1',
  file,
  size_bytes: 1024,
  uploaded_ns: 1,
})

describe('SourceMapList', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('groups files by release and flags a latest release without maps', async () => {
    renderList([map('a.js'), map('b.js')], 'v2')
    expect(await screen.findByText('v1')).toBeInTheDocument()
    expect(screen.getByText('2 files')).toBeInTheDocument()
    expect(screen.getByText('No maps for release v2')).toBeInTheDocument()
  })

  it('shows the empty state when nothing is uploaded', async () => {
    renderList([])
    expect(
      await screen.findByText('No source maps uploaded'),
    ).toBeInTheDocument()
  })
})
