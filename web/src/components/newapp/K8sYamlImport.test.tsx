import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { NewAppI18n } from '../../test/newAppI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { K8sYamlImport } from './K8sYamlImport'
import { oversizedFile, unreadableFile } from '../../test/badFiles'

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    Link: ({ children }: { children: React.ReactNode }) => (
      <a href="/">{children}</a>
    ),
  }
})

const report = {
  dry_run: true,
  applied: false,
  blockers: 1,
  apps: [{ name: 'web', image: 'nginx:1', replicas: 1 }],
  findings: [
    {
      kind: 'Deployment',
      name: 'web',
      field: 'spec.volumes',
      reason: 'not supported',
      severity: 'blocker',
    },
  ],
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('K8sYamlImport', () => {
  it('keeps the manifest and says why a file was not loaded', async () => {
    render(
      <NewAppI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <K8sYamlImport />
        </QueryClientProvider>
      </NewAppI18n>,
    )
    const box = screen.getByRole('textbox')
    fireEvent.change(box, { target: { value: 'kept' } })
    for (const [file, message] of [
      [oversizedFile('big.yaml'), 'big.yaml is too large to read here.'],
      [unreadableFile('gone.yaml'), 'gone.yaml could not be read.'],
    ] as const) {
      fireEvent.change(screen.getByLabelText('Or choose a file'), {
        target: { files: [file] },
      })
      await screen.findByText(message)
      expect(box).toHaveValue('kept')
    }
  })

  it('blocks create until forced and drops the preview on edit', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(new Response(JSON.stringify(report))),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <NewAppI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <K8sYamlImport />
        </QueryClientProvider>
      </NewAppI18n>,
    )
    const box = screen.getByRole('textbox')
    fireEvent.change(box, { target: { value: 'kind: Deployment' } })
    fireEvent.click(screen.getByRole('button', { name: 'Preview' }))
    const create = await screen.findByRole('button', {
      name: 'Create apps (1)',
    })
    expect(create).toBeDisabled()
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/import/k8s?dry_run=true',
      expect.anything(),
    )
    fireEvent.click(screen.getByRole('checkbox'))
    expect(create).toBeEnabled()
    fireEvent.change(box, { target: { value: 'kind: Service' } })
    expect(screen.queryByRole('button', { name: 'Create apps (1)' })).toBeNull()
  })

  it('keeps the list of what did not map after creating', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          new Response(
            JSON.stringify(
              url.includes('dry_run')
                ? { ...report, blockers: 0 }
                : { ...report, applied: true, result: { results: [] } },
            ),
          ),
        ),
      ),
    )
    render(
      <NewAppI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <K8sYamlImport />
        </QueryClientProvider>
      </NewAppI18n>,
    )
    fireEvent.change(screen.getByRole('textbox'), {
      target: { value: 'kind: Deployment' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Preview' }))
    fireEvent.click(
      await screen.findByRole('button', { name: 'Create apps (1)' }),
    )
    expect(await screen.findByRole('link', { name: 'web' })).toBeTruthy()
    expect(screen.getByText('not supported')).toBeTruthy()
  })
})
