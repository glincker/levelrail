import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { ChevronDownGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import { TONE } from '@/components/kit/tone'
import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { cn } from '@/lib/utils'
import { BANNERS, isUrgent, type NoticeSpec } from './bannerRegistry'

// A modal opened from inside the popover must not take the popover, and itself, down.
function modalOpen(): boolean {
  return (
    document.querySelector(
      '[data-slot="modal-shell"], [data-slot="dialog-content"], [role="alertdialog"]',
    ) !== null
  )
}

export function NoticePopover({
  trigger,
  label,
  children,
}: {
  trigger: ReactNode
  label: string
  children: ReactNode
}) {
  const [open, setOpen] = useState(false)
  return (
    <Popover
      open={open}
      onOpenChange={(next, details) => {
        if (!next && modalOpen()) {
          details.cancel()
          return
        }
        setOpen(next)
      }}
    >
      <PopoverTrigger
        render={
          <Button
            type="button"
            size="sm"
            variant="ghost"
            aria-label={label}
            className="shrink-0"
          />
        }
      >
        {trigger}
      </PopoverTrigger>
      <PopoverContent
        align="end"
        aria-label={label}
        className="max-h-[min(32rem,75dvh)] w-[min(28rem,calc(100vw-1.5rem))] overflow-y-auto"
      >
        {children}
      </PopoverContent>
    </Popover>
  )
}

/**
 * One look for every shell notice. `row` is the slim line in the slot, `item`
 * an entry of the "more" list, `alone` a notice drawn outside the shell.
 */
export function NoticeRow({
  spec,
  layout,
  trailing,
  onDismissed,
}: {
  spec: NoticeSpec
  layout: 'row' | 'item' | 'alone'
  trailing?: ReactNode
  onDismissed?: () => void
}) {
  const { t } = useTranslation('common', { useSuspense: false })
  const tone = TONE[spec.tone]
  const row = layout === 'row'
  const dismissLabel = spec.dismissLabel ?? t('shell.banner.dismiss')
  const dismiss = BANNERS[spec.kind].dismissible ? spec.onDismiss : undefined
  const alone =
    isUrgent(spec.kind) || spec.tone === 'danger' ? 'alert' : 'status'

  return (
    <div
      role={layout === 'alone' ? alone : undefined}
      data-notice={spec.kind}
      className={cn(
        'rounded-xl border bg-card text-sm text-card-foreground',
        tone.border,
        row ? 'px-3 shadow-card max-sm:px-2.5' : 'px-3 py-1',
      )}
    >
      <div
        className={cn(
          'flex items-center gap-2.5',
          row
            ? 'min-h-14 py-2 max-sm:gap-1.5 max-sm:[&_[data-slot=button]]:px-1.5 max-sm:[&_[data-slot=button]]:text-xs'
            : 'min-h-11 flex-wrap',
        )}
      >
        <span
          aria-hidden="true"
          className={cn(
            'flex size-8 shrink-0 items-center justify-center rounded-full max-sm:size-7 [&_svg]:size-4.5',
            tone.soft,
            tone.text,
          )}
        >
          {spec.icon}
        </span>
        {row ? (
          <TruncatedText
            text={spec.text}
            className="flex-1 font-medium max-sm:text-xs max-sm:leading-4 max-sm:whitespace-normal"
          />
        ) : (
          <p className="min-w-0 flex-1 basis-40 font-medium wrap-anywhere">
            {spec.text}
          </p>
        )}
        {spec.extra ? (
          <span className="flex shrink-0 items-center gap-2">{spec.extra}</span>
        ) : null}
        {spec.action}
        {row && spec.details ? (
          <NoticePopover
            label={t('shell.banner.detailsOf', { title: spec.text })}
            trigger={
              <>
                <span className="max-sm:hidden">
                  {t('shell.banner.details')}
                </span>
                <ChevronDownGlassIcon size="1.2em" aria-hidden="true" />
              </>
            }
          >
            <p className="font-medium">{spec.text}</p>
            <div className="space-y-2 text-muted-foreground">
              {spec.details}
            </div>
          </NoticePopover>
        ) : null}
        {dismiss ? (
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            className="shrink-0"
            aria-label={dismissLabel}
            title={dismissLabel}
            onClick={() => {
              dismiss()
              onDismissed?.()
            }}
          >
            <XGlassIcon size="1.4em" aria-hidden="true" />
          </Button>
        ) : null}
        {trailing}
      </div>
      {spec.note ? (
        <div className="pb-2 pl-10.5 max-sm:pl-8.5">{spec.note}</div>
      ) : null}
      {!row && spec.details ? (
        <div className="space-y-2 pb-2 pl-10.5 text-foreground/80 max-sm:pl-8.5">
          {spec.details}
        </div>
      ) : null}
    </div>
  )
}

// ref: 9fc90fc9318f
