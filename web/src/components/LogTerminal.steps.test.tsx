import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { CommonI18n } from '../test/commonI18n'
import { stubLayoutSize } from '../test/layoutSize'
import { groupLogSteps } from '../lib/logSteps'
import { formatLineHash, parseLineHash } from '../lib/logPermalink'
import { isLogHash } from '../lib/runSections'
import type { LogLine } from '../hooks/useLogStream'
import { LogTerminal } from './LogTerminal'

function toLines(texts: string[]): LogLine[] {
  return texts.map((line, id) => ({ id, line, stream: 'stdout' }))
}

const build = toLines([
  '#1 [1/3] RUN npm ci',
  '#2 [2/3] RUN npm run build',
  '#1 added 12 packages',
  '#1 DONE 4.0s',
  '#2 1.5 error TS2304: missing name',
  '#2 ERROR: process did not complete successfully: exit code: 2',
  'ERROR: failed to solve',
])

let restoreLayout: () => void
beforeEach(() => {
  restoreLayout = stubLayoutSize(800, 400)
  vi.spyOn(Element.prototype, 'getBoundingClientRect').mockReturnValue(
    new DOMRect(0, 0, 800, 20),
  )
})
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  restoreLayout()
})

function renderSteps(props: Partial<Parameters<typeof LogTerminal>[0]> = {}) {
  return render(
    <CommonI18n>
      <LogTerminal
        lines={build}
        isPaused={false}
        pause={vi.fn()}
        resume={vi.fn()}
        isFinished
        foldSteps
        lineLink={(r) => `https://x.test/logs${formatLineHash(r)}`}
        {...props}
      />
    </CommonI18n>,
  )
}

const header = (name: RegExp) => screen.getByRole('button', { name })

describe('groupLogSteps', () => {
  it('gathers interleaved output and records status and duration', () => {
    const groups = groupLogSteps(build, true)
    expect(
      groups.map((g) => [g.status, g.durationSec, g.lines.length]),
    ).toEqual([
      ['done', 4, 3],
      ['failed', 1.5, 3],
      ['unknown', undefined, 1],
    ])
  })

  it('closes legacy steps when the next one starts', () => {
    const groups = groupLogSteps(
      toLines(['Step 1/2 : FROM x', 'ok', 'Step 2/2 : RUN y', 'working']),
      false,
    )
    expect(groups.map((g) => g.status)).toEqual(['done', 'running'])
  })
})

describe('line hashes', () => {
  it('round trips lines and ranges', () => {
    expect(parseLineHash('#L7')).toEqual({ start: 7, end: 7 })
    expect(parseLineHash('#L9-L3')).toEqual({ start: 3, end: 9 })
    expect(parseLineHash('#logs')).toBeNull()
    expect(isLogHash('#L3-L9')).toBe(true)
  })
})

describe('LogTerminal steps', () => {
  it('folds successful steps and opens failed ones', async () => {
    const user = userEvent.setup()
    renderSteps()
    expect(header(/RUN npm ci/)).toHaveAttribute('aria-expanded', 'false')
    expect(header(/RUN npm run build/)).toHaveAttribute('aria-expanded', 'true')
    expect(screen.queryByText(/added 12 packages/)).toBeNull()
    expect(screen.getByText(/error TS2304/)).toBeInTheDocument()
    await user.click(header(/RUN npm ci/))
    expect(screen.getByText(/added 12 packages/)).toBeInTheDocument()
  })

  it('shows search hits inside folded steps', () => {
    renderSteps()
    fireEvent.change(screen.getByLabelText('Filter log lines'), {
      target: { value: 'packages' },
    })
    expect(header(/RUN npm ci/)).toHaveAttribute('aria-expanded', 'true')
    expect(header(/RUN npm ci/)).toHaveTextContent('1 match')
    expect(screen.queryByText(/RUN npm run build/)).toBeNull()
  })

  it('opens the step holding a linked line and highlights the range', () => {
    const { container } = renderSteps({ linkedRange: { start: 3, end: 3 } })
    expect(header(/RUN npm ci/)).toHaveAttribute('aria-expanded', 'true')
    const selected = container.querySelectorAll('[data-selected]')
    expect(selected).toHaveLength(1)
    expect(selected[0]).toHaveTextContent('added 12 packages')
  })

  it('copies a line link and extends it with shift', async () => {
    const user = userEvent.setup()
    const write = vi.spyOn(navigator.clipboard, 'writeText')
    renderSteps()
    await user.click(
      screen.getByRole('button', { name: 'Copy link to line 5' }),
    )
    expect(write).toHaveBeenLastCalledWith('https://x.test/logs#L5')
    await user.keyboard('{Shift>}')
    await user.click(
      screen.getByRole('button', { name: 'Copy link to line 6' }),
    )
    expect(write).toHaveBeenLastCalledWith('https://x.test/logs#L5-L6')
  })

  it('says when a linked line has left the window', () => {
    renderSteps({
      lines: build.slice(4),
      linkedRange: { start: 1, end: 1 },
    })
    expect(screen.getByText(/Line 1 is older/)).toBeInTheDocument()
  })
})
