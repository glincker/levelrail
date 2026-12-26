import { useEffect, useRef, type ReactElement, type ReactNode } from 'react'
import { useLocation, useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ModalShell, type ModalShellSize } from '@/components/ui/modal-shell'
import { cn } from '@/lib/utils'
import { InfoTip } from '../kit/InfoTip'

export type StateTone = 'ok' | 'neutral' | 'warn' | 'danger'

export interface StateItem {
  /** Anchor and hash; a dialog item opens when the URL carries it. */
  id: string
  group: string
  title: string
  /** The current state in one line. */
  state: string
  tone: StateTone
  info?: ReactNode
  logo?: ReactNode
  /** Verb label of the row's one action: opens `dialog`, or follows `link`. */
  action?: string
  link?: ReactElement
  dialog?: { body: ReactNode; size?: ModalShellSize }
  /** A switch or other control in place of the action button. */
  control?: ReactNode
}

const needsAttention = (i: StateItem) =>
  i.tone === 'warn' || i.tone === 'danger'

function ToneIcon({ tone }: { tone: StateTone }) {
  const { t } = useTranslation('settingsKit')
  const cls = 'size-5 shrink-0'
  if (tone === 'ok')
    return (
      <CircleCheckGlassIcon
        aria-hidden="true"
        className={cn(cls, 'text-tone-success')}
      />
    )
  // A hollow dot: an icon here reads as a second info button.
  if (tone === 'neutral')
    return (
      <span aria-hidden="true" className={cn(cls, 'grid place-items-center')}>
        <span className="size-2.5 rounded-full border-2 border-muted-foreground" />
      </span>
    )
  const Icon = tone === 'warn' ? TriangleAlertGlassIcon : CircleAlertGlassIcon
  return (
    <span className="flex shrink-0">
      <Icon
        aria-hidden="true"
        className={cn(
          cls,
          tone === 'warn' ? 'text-tone-warning' : 'text-tone-danger',
        )}
      />
      <span className="sr-only">{t('page.attention')}</span>
    </span>
  )
}

function StateRow({
  item,
  current,
  onOpen,
}: {
  item: StateItem
  current: boolean
  onOpen: () => void
}) {
  const ref = useRef<HTMLLIElement>(null)
  useEffect(() => {
    if (current) ref.current?.scrollIntoView?.({ block: 'nearest' })
  }, [current])
  const variant = needsAttention(item) ? 'default' : 'secondary'
  return (
    <li
      ref={ref}
      id={item.id}
      className={cn(
        'flex min-w-0 scroll-mt-24 items-center gap-3 rounded-lg border bg-card px-3 py-2.5',
        needsAttention(item) ? 'border-warning/50' : 'border-border',
        current && 'ring-2 ring-ring',
      )}
    >
      <ToneIcon tone={item.tone} />
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-1.5">
          <h3 className="min-w-0 text-sm font-medium text-foreground">
            {item.title}
          </h3>
          {item.logo}
          {item.info ? <InfoTip compact>{item.info}</InfoTip> : null}
        </div>
        <p className="text-sm break-words text-muted-foreground">
          {item.state}
        </p>
      </div>
      {item.control}
      {item.action && item.link ? (
        <Button
          size="sm"
          variant={variant}
          className="shrink-0"
          nativeButton={false}
          render={item.link}
        >
          {item.action}
        </Button>
      ) : null}
      {item.action && item.dialog ? (
        <Button
          type="button"
          size="sm"
          variant={variant}
          className="shrink-0"
          aria-haspopup="dialog"
          onClick={onOpen}
        >
          {item.action}
        </Button>
      ) : null}
    </li>
  )
}

/** One row per setting with its state and action; rows needing attention come first. */
export function StateBoard({
  items,
  groups,
}: {
  items: StateItem[]
  groups: { id: string; title: string }[]
}) {
  const { t } = useTranslation('settingsKit')
  const hash = useLocation({ select: (l) => l.hash })
  const navigate = useNavigate()
  const setHash = (id: string) => {
    void navigate({
      to: '.',
      hash: id,
      search: true,
      replace: true,
      resetScroll: false,
      hashScrollIntoView: false,
    })
  }
  const attention = items.filter(needsAttention)
  const sections = [
    { id: 'attention', title: t('page.attention'), rows: attention },
    ...groups.map((g) => ({
      ...g,
      rows: items.filter((i) => i.group === g.id && !needsAttention(i)),
    })),
  ].filter((s) => s.rows.length > 0)
  const open = items.find((i) => i.id === hash && i.dialog)

  return (
    <div className="@container space-y-4">
      {sections.map((s) => (
        <section
          key={s.id}
          aria-labelledby={`state-${s.id}`}
          className="space-y-2"
        >
          <h2 id={`state-${s.id}`} className="text-sm font-semibold">
            {s.title}
          </h2>
          <ul className="grid gap-2 @3xl:grid-cols-2">
            {s.rows.map((item) => (
              <StateRow
                key={item.id}
                item={item}
                current={item.id === hash}
                onOpen={() => {
                  setHash(item.id)
                }}
              />
            ))}
          </ul>
        </section>
      ))}
      <ModalShell
        open={open !== undefined}
        onOpenChange={(next) => {
          if (!next) setHash('')
        }}
        size={open?.dialog?.size ?? 'md'}
        title={open?.title}
        keepOpenOnOutsidePress
      >
        {open?.dialog?.body}
      </ModalShell>
    </div>
  )
}

// ref: 73111c6d8391
