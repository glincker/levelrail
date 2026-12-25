import { useEffect, useRef, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { ArrowLeftGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { cn } from '@/lib/utils'

/** MiniWizard asks one question of a step at a time, with its own progress and way back. */
export function MiniWizard({
  title,
  hint,
  index,
  count,
  onBack,
  children,
}: {
  title: string
  hint?: ReactNode
  /** Zero based place of this question. */
  index: number
  count: number
  onBack?: () => void
  children: ReactNode
}) {
  const { t } = useTranslation('onboarding')
  const heading = useRef<HTMLHeadingElement>(null)
  const shown = useRef(index)

  // The control that was pressed is gone after a change, so focus moves to the new question.
  useEffect(() => {
    if (shown.current === index) return
    shown.current = index
    heading.current?.focus()
  }, [index])

  return (
    <section aria-label={title} className="space-y-4">
      <div className="space-y-1">
        <div className="flex min-h-8 items-center gap-2">
          {onBack ? (
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              className="-ml-1.5"
              aria-label={t('wizard.back')}
              onClick={onBack}
            >
              <ArrowLeftGlassIcon aria-hidden="true" />
            </Button>
          ) : null}
          <h3
            ref={heading}
            tabIndex={-1}
            className="min-w-0 flex-1 text-lg font-semibold text-balance outline-none"
          >
            {title}
          </h3>
          <span className="sr-only">
            {t('wizard.progress', { current: index + 1, total: count })}
          </span>
          <span aria-hidden="true" className="flex shrink-0 gap-1">
            {Array.from({ length: count }, (_, i) => (
              <span
                key={i}
                className={cn(
                  'h-1.5 rounded-full transition-all motion-reduce:transition-none',
                  i === index ? 'w-5 bg-brand' : 'w-1.5',
                  i < index && 'bg-brand/60',
                  i > index && 'bg-foreground/15',
                )}
              />
            ))}
          </span>
        </div>
        {hint ? (
          <div className="text-sm text-pretty text-muted-foreground">
            {hint}
          </div>
        ) : null}
      </div>
      {children}
    </section>
  )
}

/** ConnectedRow is one finished connection with what can be done with it next. */
export function ConnectedRow({
  mark,
  name,
  detail,
  tone = 'muted',
  children,
}: {
  mark: ReactNode
  name: string
  detail?: string
  tone?: 'muted' | 'success' | 'danger'
  children?: ReactNode
}) {
  return (
    <div className="flex flex-wrap items-center gap-3 rounded-2xl bg-foreground/4 px-4 py-3">
      <span className="shrink-0">{mark}</span>
      <span className="min-w-0 flex-1 basis-40">
        <TruncatedText
          as="span"
          text={name}
          className="block truncate text-base font-semibold"
        />
        {detail ? (
          <span
            role="status"
            className={cn(
              'block text-sm wrap-anywhere',
              tone === 'muted' && 'text-muted-foreground',
              tone === 'success' && 'text-tone-success',
              tone === 'danger' && 'text-tone-danger',
            )}
          >
            {detail}
          </span>
        ) : null}
      </span>
      {children}
    </div>
  )
}

// ref: 71ac60a7cb36
