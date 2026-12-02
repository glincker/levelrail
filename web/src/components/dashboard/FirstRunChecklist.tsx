import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ArrowRightGlassIcon,
  CircleCheckGlassIcon,
  CircleDashedGlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import {
  buildFirstRunChecklist,
  type FirstRunChecklist as Model,
} from '../../lib/firstRunChecklist'
import { useUiMode } from '../../hooks/useUiMode'
import { MODE_PRESETS } from '../../lib/uiMode'
import { useSetGuideHidden, useSetupGuide } from '../../queries/setupGuide'

export function FirstRunChecklistView({
  model,
  onHide,
}: {
  model: Model
  onHide: () => void
}) {
  const { t } = useTranslation('getStarted')
  return (
    <section
      aria-label={t('checklist.title')}
      className="space-y-2 rounded-lg border border-border bg-card p-3"
    >
      <div className="flex items-center gap-2">
        <h2 className="min-w-0 flex-1 text-sm font-semibold text-foreground">
          {t('checklist.title')}
        </h2>
        <span className="text-xs text-muted-foreground tabular-nums">
          {t('checklist.progress', { done: model.done, total: model.total })}
        </span>
        <button
          type="button"
          aria-label={t('actions.hide')}
          onClick={onHide}
          className="rounded-full p-1 text-muted-foreground hover:bg-muted hover:text-foreground"
        >
          <XGlassIcon aria-hidden className="size-4.5" />
        </button>
      </div>
      <ul className="divide-y divide-border">
        {model.items.map((item) => (
          <li
            key={item.stepId}
            data-step={item.stepId}
            data-state={item.state}
            className="flex items-center gap-2 py-1.5 first:pt-0 last:pb-0"
          >
            {item.state === 'todo' ? (
              <CircleDashedGlassIcon
                aria-hidden
                className="size-5 shrink-0 text-muted-foreground"
              />
            ) : (
              <CircleCheckGlassIcon
                aria-hidden
                className="size-5 shrink-0 text-tone-success"
              />
            )}
            <span
              className={cn(
                'min-w-0 flex-1 text-sm',
                item.state === 'todo'
                  ? 'text-foreground'
                  : 'text-muted-foreground line-through',
              )}
            >
              {t(`steps.${item.stepId}.title`)}
              <span className="sr-only">
                {' '}
                ({t(`checklist.state.${item.state}`)})
              </span>
            </span>
            {item.state === 'todo' ? (
              <Link
                to={item.href}
                className="inline-flex shrink-0 items-center gap-1 pointer-coarse:min-h-10 text-xs font-medium text-foreground underline-offset-2 hover:underline"
              >
                {t(`steps.${item.stepId}.cta`)}
                <ArrowRightGlassIcon aria-hidden className="size-4" />
              </Link>
            ) : null}
          </li>
        ))}
      </ul>
    </section>
  )
}

/** FirstRunChecklist lists the next real setup steps from the guide; hiding it uses the guide's own hide switch. */
export function FirstRunChecklist() {
  const { data: guide } = useSetupGuide()
  const hide = useSetGuideHidden()
  const { mode } = useUiMode()
  const model = buildFirstRunChecklist(
    guide,
    mode ? MODE_PRESETS[mode].checklist : undefined,
  )
  if (!model) return null
  return (
    <FirstRunChecklistView
      model={model}
      onHide={() => {
        hide.mutate(true)
      }}
    />
  )
}
