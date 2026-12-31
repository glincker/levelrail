import '../test/allI18n'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { TooltipProvider } from '@/components/ui/tooltip'
import type { Domain } from '@/queries/domains'
import { DomainEnvironmentCell } from './DomainRow'

// Components that clip text must use TruncatedText, or sit here with a reason.
const SWEPT = [
  'DomainRow.tsx',
  'DatabaseRow.tsx',
  'ModelRow.tsx',
  'TopResourceConsumers.tsx',
  'builds/BuildsTable.tsx',
  'firewall/BansTable.tsx',
  'dbviewer/ResultGrid.tsx',
  'apps/AppPreviewCard.tsx',
  'network/NodeGroupCard.tsx',
  'overview/AppWiring.tsx',
  'overview/UrlLine.tsx',
]

const ALLOWED_WITHOUT: Record<string, string> = {
  'deployments/DeploymentRow.tsx':
    'whole row is one button that opens the full detail panel; titles cover hover',
  'topology/InfraCanvasNode.tsx':
    'draggable canvas node; full label is in title and the selected-node panel',
  'language/LanguageMenu.tsx':
    'static language names inside menu items, short by design',
  'getStarted/GetStartedBubble.tsx':
    'fixed product step titles inside a popover, the full text stays in the DOM',
}

afterEach(() => {
  vi.restoreAllMocks()
})

describe('truncation sweep', () => {
  it.each(SWEPT)('%s reveals clipped values', (file) => {
    const src = readFileSync(resolve(__dirname, file), 'utf8')
    expect(src).toContain('TruncatedText')
  })

  it.each(Object.keys(ALLOWED_WITHOUT))(
    '%s allowlist entry is real',
    (file) => {
      const src = readFileSync(resolve(__dirname, file), 'utf8')
      expect(src).toMatch(/truncate/)
      expect(ALLOWED_WITHOUT[file]).not.toBe('')
    },
  )

  it('a clipped environment value is focusable and exposes the full text', () => {
    vi.spyOn(HTMLElement.prototype, 'scrollWidth', 'get').mockReturnValue(300)
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(80)
    const env = 'production-eu-west-very-long-environment-name'
    render(
      <TooltipProvider>
        <DomainEnvironmentCell domain={{ environment: env } as Domain} />
      </TooltipProvider>,
    )
    const el = screen.getByText(env)
    expect(el).toHaveAttribute('tabindex', '0')
  })
})
