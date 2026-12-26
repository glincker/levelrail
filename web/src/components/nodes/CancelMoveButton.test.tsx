import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import canvasEn from '../../locales/en/canvas.json'
import type { NodeMove } from '../../types/nodeMoves'
import { CancelMoveButton } from './CancelMoveButton'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['canvas'],
  defaultNS: 'canvas',
  resources: { en: { canvas: canvasEn } },
  interpolation: { escapeValue: false },
})

const move = (over: Partial<NodeMove>) =>
  ({
    id: 'mv1',
    resource: 'web',
    from_node_id: 'n1',
    status: 'running',
    phase: 'prepull',
    ...over,
  }) as NodeMove

function renderButton(m: NodeMove) {
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <CancelMoveButton move={m} />
    </QueryClientProvider>,
  )
}

describe('CancelMoveButton', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('posts the cancel for a move that can still stop', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify(move({ cancel_requested: true }))),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderButton(move({}))
    await userEvent.click(
      screen.getByRole('button', { name: 'Cancel the move of web' }),
    )
    expect(fetchMock).toHaveBeenCalledWith('/api/v1/node-moves/mv1/cancel', {
      method: 'POST',
    })
  })

  it('is gone once the new copy may be taking over', () => {
    renderButton(move({ phase: 'place' }))
    expect(screen.queryByRole('button')).toBeNull()
  })
})
