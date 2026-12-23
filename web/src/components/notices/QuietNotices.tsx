import { useId, useRef, useState, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  BellGlassIcon,
  ChevronDownGlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'

export type QuietNoticeTarget =
  '/settings/updates' | '/settings/control-plane-backup' | '/welcome'

export interface QuietNotice {
  id: string
  icon: ReactNode
  title: string
  line: string
  action: { label: string; to: QuietNoticeTarget }
  details?: ReactNode
  dismissLabel: string
  onDismiss: () => void
  dismissPending?: boolean
}

function Chevron({ open }: { open: boolean }) {
  return (
    <ChevronDownGlassIcon
      aria-hidden="true"
      className={cn(
        'size-4.5 motion-safe:transition-transform',
        open && 'rotate-180',
      )}
    />
  )
}

export function NoticeRow({ notice }: { notice: QuietNotice }) {
  const { t } = useTranslation('dashboard')
  const [open, setOpen] = useState(false)
  const detailsId = useId()
  return (
    <li className="px-3 py-1.5" data-notice={notice.id}>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <span
          aria-hidden="true"
          className="shrink-0 text-muted-foreground [&_svg]:size-5"
        >
          {notice.icon}
        </span>
        <p className="min-w-0 flex-1 basis-48 text-sm text-pretty">
          <span className="font-medium text-foreground">{notice.title}</span>{' '}
          <span className="text-muted-foreground">{notice.line}</span>
        </p>
        <span className="ml-auto flex items-center gap-1">
          {notice.details ? (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              aria-expanded={open}
              aria-controls={detailsId}
              onClick={() => {
                setOpen((v) => !v)
              }}
            >
              {t('quiet.details')}
              <Chevron open={open} />
            </Button>
          ) : null}
          <Link
            to={notice.action.to}
            className={buttonVariants({ size: 'sm', variant: 'outline' })}
          >
            {notice.action.label}
          </Link>
          <Button
            type="button"
            size="icon-sm"
            variant="ghost"
            aria-label={notice.dismissLabel}
            title={notice.dismissLabel}
            disabled={notice.dismissPending}
            onClick={notice.onDismiss}
          >
            <XGlassIcon size="1.4em" aria-hidden="true" />
          </Button>
        </span>
      </div>
      {notice.details ? (
        <div id={detailsId} hidden={!open} className="pt-1 pb-1.5 sm:pl-8">
          {open ? notice.details : null}
        </div>
      ) : null}
    </li>
  )
}

/** QuietNotices shows informational notes: one compact row, or an "n notices" control for several. */
export function QuietNotices({ notices }: { notices: QuietNotice[] }) {
  const { t } = useTranslation('dashboard')
  const [open, setOpen] = useState(false)
  const toggle = useRef<HTMLButtonElement>(null)
  const listId = useId()
  const several = notices.length > 1
  const count = t('strip.notices', { count: notices.length })
  return (
    <>
      <p aria-live="polite" className="sr-only">
        {notices.length > 0 ? count : ''}
      </p>
      {notices.length > 0 ? (
        <section
          aria-label={t('quiet.label')}
          onKeyDown={(e) => {
            if (e.key !== 'Escape' || !open) return
            setOpen(false)
            toggle.current?.focus()
          }}
          className={cn(
            'rounded-lg border border-border bg-card shadow-xs',
            several && !open && 'self-start',
          )}
        >
          {several ? (
            <button
              ref={toggle}
              type="button"
              aria-expanded={open}
              aria-controls={listId}
              onClick={() => {
                setOpen((v) => !v)
              }}
              className="flex w-full items-center gap-2 rounded-lg px-3 py-1.5 text-sm font-medium text-foreground hover:bg-muted/60"
            >
              <BellGlassIcon
                aria-hidden="true"
                className="size-5 text-muted-foreground"
              />
              {count}
              <Chevron open={open} />
            </button>
          ) : null}
          <ul
            id={listId}
            hidden={several && !open}
            className={cn(
              'divide-y divide-border',
              several && 'border-t border-border',
            )}
          >
            {notices.map((n) => (
              <NoticeRow key={n.id} notice={n} />
            ))}
          </ul>
        </section>
      ) : null}
    </>
  )
}

// ref: 609ecd9c0ed5
