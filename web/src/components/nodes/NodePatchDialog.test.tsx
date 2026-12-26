import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it, vi, afterEach } from 'vitest'
import nodePatchEn from '../../locales/en/nodePatch.json'
import patchAppsEn from '../../locales/en/patchApps.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import NodePatchDialog from './NodePatchDialog'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['nodePatch', 'patchApps'],
  defaultNS: 'nodePatch',
  resources: { en: { nodePatch: nodePatchEn, patchApps: patchAppsEn } },
  interpolation: { escapeValue: false },
})

afterEach(() => vi.unstubAllGlobals())

describe('NodePatchDialog', () => {
  it('names the apps on the server before confirm', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({
              preview_id: 'p1',
              manager: 'apt',
              packages: [],
              held: [],
              other_available: 0,
              expires_at: new Date(Date.now() + 60_000).toISOString(),
              healthy_apps: ['web'],
            }),
          ),
        ),
      ),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <NodePatchDialog
          nodeId="n1"
          nodeName="worker"
          remote
          onClose={() => undefined}
        />
      </QueryClientProvider>,
    )
    expect(
      await screen.findByText('Healthy apps on this server now: web'),
    ).toBeInTheDocument()
  })
})
