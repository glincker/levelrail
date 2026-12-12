import { useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { BellGlassIcon } from '@thesvg/ui-react'
import { attentionHref } from '../lib/attentionSummary'
import { useAttentionSummary } from '../components/shell/useAttentionSummary'
import type { PaletteItem } from '../components/commandPaletteData'
import { usePaletteAppActions } from './usePaletteAppActions'

const MAX_PROBLEMS = 5

// Same list the header chip counts, so the palette never disagrees with it.
export function useProblemPaletteItems(): PaletteItem[] {
  const { t } = useTranslation('palette')
  const navigate = useNavigate()
  const { visible } = useAttentionSummary()
  const { restartApp } = usePaletteAppActions()

  return visible.slice(0, MAX_PROBLEMS).map((problem) => {
    const { target } = problem
    const to = problem.fix?.to ?? attentionHref(target)
    const fix = problem.fix?.label ?? t('problems.open')
    return {
      key: `problem-${problem.id}`,
      label: problem.title,
      subtitle: fix,
      keywords: `${t('problems.keywords')} ${problem.detail}`,
      group: 'Problems',
      icon: (
        <BellGlassIcon
          size="1.4em"
          className={
            problem.severity === 'critical'
              ? 'text-tone-danger'
              : 'text-tone-warning'
          }
        />
      ),
      noHistory: true,
      run: () => void navigate({ to }),
      preview: {
        kind: 'action',
        description: problem.action ?? problem.detail,
        primaryLabel: fix,
        actions:
          target.kind === 'app'
            ? [
                {
                  id: 'restart',
                  label: t('problems.restart'),
                  shortcut: 'R',
                  confirm: true,
                  run: () => restartApp(target.name),
                },
              ]
            : undefined,
      },
    } satisfies PaletteItem
  })
}

// ref: 16c22621e498
