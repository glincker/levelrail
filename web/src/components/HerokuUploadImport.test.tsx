import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../test/allI18n'
import { PlatformImportCard } from './PlatformImportCard'
import { createTestQueryClient } from '@/test/testQueryClient'
import { oversizedFile, unreadableFile } from '@/test/badFiles'

function ok(body: unknown): Response {
  return {
    ok: true,
    status: 200,
    json: () => Promise.resolve(body),
  } as Response
}

const plan = {
  plan: {
    changes: [],
    summary: { create: 1, update: 0, delete: 0, noop: 0, error: 0 },
    hash: 'h1',
  },
}

function renderCard() {
  return render(
    <AllI18n>
      <QueryClientProvider client={createTestQueryClient()}>
        <PlatformImportCard />
      </QueryClientProvider>
    </AllI18n>,
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('Heroku upload import', () => {
  it('translates, shows the dry run, then applies', async () => {
    const urls: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        urls.push(url)
        if (url.endsWith('/imports/config/plan')) {
          return Promise.resolve(
            ok({
              detected: ['heroku'],
              services: ['web'],
              findings: [],
              stack: 'imported',
              files: [{ name: 'imported.yaml', content: 'kind: App' }],
            }),
          )
        }
        if (url.endsWith('/apply/plan')) return Promise.resolve(ok(plan))
        return Promise.resolve(
          ok({
            result: {
              applied: 1,
              failed: 1,
              results: [
                {
                  kind: 'Service',
                  name: 'worker',
                  status: 'failed',
                  error: 'no image',
                },
              ],
            },
          }),
        )
      }),
    )
    renderCard()
    fireEvent.click(screen.getByRole('button', { name: 'Heroku' }))
    fireEvent.change(screen.getByLabelText('Procfile'), {
      target: { value: 'web: npm start' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Preview plan' }))
    await screen.findByText('Services found: web')
    expect(screen.queryByRole('button', { name: 'Apply' })).toBeTruthy()
    expect(urls).toEqual(['/api/v1/imports/config/plan', '/api/v1/apply/plan'])
    fireEvent.click(screen.getByRole('button', { name: 'Apply' }))
    await waitFor(() => expect(urls).toContain('/api/v1/apply'))
    await screen.findByText('1 applied, 1 failed.')
    expect(screen.getByText('worker: no image')).toBeTruthy()
  })

  it('keeps the field and says why when a file cannot be used', async () => {
    renderCard()
    fireEvent.click(screen.getByRole('button', { name: 'Heroku' }))
    fireEvent.change(screen.getByLabelText('Procfile'), {
      target: { value: 'web: npm start' },
    })
    fireEvent.change(screen.getByLabelText('Choose Procfile and app.json'), {
      target: {
        files: [
          oversizedFile('Procfile'),
          unreadableFile('app.json'),
          new File(['x'], 'notes.txt'),
        ],
      },
    })
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('Procfile is too large to read here.')
    expect(alert).toHaveTextContent('app.json could not be read.')
    expect(screen.getByText('Not used: notes.txt.')).toBeTruthy()
    expect(screen.getByLabelText('Procfile')).toHaveValue('web: npm start')
  })

  it('switches to the token form', () => {
    renderCard()
    fireEvent.click(screen.getByRole('button', { name: 'Heroku' }))
    fireEvent.click(
      screen.getByRole('button', { name: 'Use an API token instead' }),
    )
    expect(screen.getByLabelText('API key')).toBeTruthy()
  })
})
