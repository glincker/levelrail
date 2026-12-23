import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { QueryAlertAction } from './QueryAlertAction'

afterEach(() => vi.unstubAllGlobals())

describe('QueryAlertAction', () => {
  it('prefills the rule dialog on every open', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          new Response(
            JSON.stringify(
              url.includes('/metrics')
                ? { metric: 'cpu_percent', points: [] }
                : [],
            ),
          ),
        ),
      ),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <AllI18n>
          <QueryAlertAction
            disabledReason="none"
            target={{
              kind: 'metric',
              appName: 'web',
              values: {
                name: 'web-cpu-percent',
                kind: 'threshold',
                metric: 'cpu_percent',
                comparator: '>',
                threshold: 33.4,
              },
            }}
          />
        </AllI18n>
      </QueryClientProvider>,
    )
    for (let i = 0; i < 2; i++) {
      fireEvent.click(screen.getByRole('button', { name: 'Create alert' }))
      await waitFor(() =>
        expect(screen.getByLabelText<HTMLInputElement>('Name').value).toBe(
          'web-cpu-percent',
        ),
      )
      expect(screen.getByLabelText<HTMLInputElement>('Threshold').value).toBe(
        '33.4',
      )
      expect(screen.queryByText('Choose a metric')).toBeNull()
      fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
      await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    }
  })
})
