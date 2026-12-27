import { render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { FindingsStep } from './FindingsStep'
import { NewAppI18n } from '../../test/newAppI18n'
import { jsonResponse, nextAnalysis } from '../../test/newAppFixtures'
import { editsFromAnalysis } from '../../lib/newApp'
import type { RawImportAnalysis } from '../../queries/importAnalyze'
import { createTestQueryClient } from '@/test/testQueryClient'

function Wrapper({ children }: { children: ReactNode }) {
  return (
    <QueryClientProvider client={createTestQueryClient()}>
      <NewAppI18n>{children}</NewAppI18n>
    </QueryClientProvider>
  )
}

describe('FindingsStep', () => {
  it('renders when the server sends null for list fields', () => {
    const raw: RawImportAnalysis = {
      ...nextAnalysis,
      env: null,
      databases: null,
      warnings: null,
      build: { ...nextAnalysis.build, alternatives: null },
    }
    render(
      <Wrapper>
        <FindingsStep
          analysis={raw}
          source={{
            provider: 'manual',
            repoUrl: 'https://github.com/vercel/next-learn',
            branch: 'main',
          }}
          edits={editsFromAnalysis({ ...nextAnalysis, env: [], databases: [] })}
          onEdits={vi.fn()}
          onReanalyze={vi.fn()}
          onBack={vi.fn()}
          onNext={vi.fn()}
        />
      </Wrapper>,
    )
    expect(
      screen.getByRole('heading', { name: /environment/i }),
    ).toBeInTheDocument()
  })

  it('prefills the start command with its evidence', () => {
    const analysis = {
      ...nextAnalysis,
      env: [],
      databases: [],
      start: { value: 'npm start', evidence: 'package.json start script' },
    }
    render(
      <Wrapper>
        <FindingsStep
          analysis={analysis}
          source={{
            provider: 'manual',
            repoUrl: 'https://github.com/vercel/next-learn',
            branch: 'main',
          }}
          edits={editsFromAnalysis(analysis)}
          onEdits={vi.fn()}
          onReanalyze={vi.fn()}
          onBack={vi.fn()}
          onNext={vi.fn()}
        />
      </Wrapper>,
    )
    expect(screen.getByDisplayValue('npm start')).toBeInTheDocument()
    expect(screen.getByText('package.json start script')).toBeInTheDocument()
  })

  it('opens advanced options from an outline button', () => {
    const analysis = { ...nextAnalysis, env: [], databases: [] }
    render(
      <Wrapper>
        <FindingsStep
          analysis={analysis}
          source={{
            provider: 'manual',
            repoUrl: 'https://github.com/vercel/next-learn',
            branch: 'main',
          }}
          edits={editsFromAnalysis(analysis)}
          onEdits={vi.fn()}
          onReanalyze={vi.fn()}
          onBack={vi.fn()}
          onNext={vi.fn()}
        />
      </Wrapper>,
    )
    expect(
      screen.getByRole('button', { name: 'Advanced options' }).className,
    ).not.toContain('underline')
  })

  it('blocks review while the app name is taken', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation(() =>
      Promise.resolve(jsonResponse([{ name: 'shop' }])),
    )
    const analysis = { ...nextAnalysis, env: [], databases: [] }
    render(
      <Wrapper>
        <FindingsStep
          analysis={analysis}
          source={{
            provider: 'manual',
            repoUrl: 'https://github.com/acme/shop',
            branch: 'main',
          }}
          edits={{ ...editsFromAnalysis(analysis), name: 'shop' }}
          onEdits={vi.fn()}
          onReanalyze={vi.fn()}
          onBack={vi.fn()}
          onNext={vi.fn()}
        />
      </Wrapper>,
    )
    expect(
      await screen.findByText('An app with this name already exists.'),
    ).toBeInTheDocument()
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Review' })).toBeDisabled(),
    )
    vi.restoreAllMocks()
  })
})
