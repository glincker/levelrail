import * as React from 'react'
import type { ComponentType } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ArchiveGlassIcon,
  ArchiveRestoreGlassIcon,
  ArrowRightGlassIcon,
  ArrowUpGlassIcon,
  BellGlassIcon,
  BotGlassIcon,
  CircleCheckGlassIcon,
  GitBranchGlassIcon,
  GlobeGlassIcon,
  KeyGlassIcon,
  LinkGlassIcon,
  LockGlassIcon,
  NetworkGlassIcon,
  RocketGlassIcon,
  ServerGlassIcon,
  ShieldCheckGlassIcon,
  ShieldGlassIcon,
  DatabaseGlassIcon,
  UserPlusGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
} from '@/components/ui/popover'
import { ProgressRing } from '@/components/ui/progress-ring'
import { cn } from '@/lib/utils'
import { useGuideBubble } from '../../lib/getStartedBubble'
import type { SetupGuideStep, SetupGuideStepId } from '../../lib/setupGuide'
import { useIsRoot } from '../../hooks/useIsRoot'
import {
  canActOnStep,
  essentialSplit,
  isOpen,
  stepCount,
  stepLink,
} from '../../lib/setupGuide'
import { TruncatedText } from '@/components/ui/TruncatedText'

type IconType = ComponentType<{ className?: string; 'aria-hidden'?: boolean }>

const STEP_ICON: Record<SetupGuideStepId, IconType> = {
  secure_admin: ShieldGlassIcon,
  sign_in_recovery: KeyGlassIcon,
  security_review: ShieldCheckGlassIcon,
  public_address: GlobeGlassIcon,
  git_provider: GitBranchGlassIcon,
  connect_node: ServerGlassIcon,
  first_app: RocketGlassIcon,
  access: LockGlassIcon,
  first_database: DatabaseGlassIcon,
  connect_agent: BotGlassIcon,
  app_domain: LinkGlassIcon,
  dns: NetworkGlassIcon,
  tls: LockGlassIcon,
  backup_target: ArchiveGlassIcon,
  first_backup: ArchiveGlassIcon,
  verified_restore: ArchiveRestoreGlassIcon,
  notifications: BellGlassIcon,
  teammate: UserPlusGlassIcon,
  upgrades: ArrowUpGlassIcon,
  onboarding: RocketGlassIcon,
}

function StepRow({
  step,
  next,
  onPick,
}: {
  step: SetupGuideStep
  next: boolean
  onPick: () => void
}) {
  const { t } = useTranslation('getStarted')
  const Icon = STEP_ICON[step.id]
  const open = isOpen(step)
  return (
    <li>
      <Link
        {...stepLink(step.href)}
        onClick={onPick}
        aria-current={next ? 'step' : undefined}
        className={cn(
          'flex min-h-9 items-center gap-2.5 rounded-md px-2 py-1.5 text-sm outline-none transition-colors duration-150 hover:bg-foreground/[0.06] focus-visible:ring-2 focus-visible:ring-ring motion-reduce:transition-none',
          next && 'bg-state-accent/10',
          !open && 'text-muted-foreground',
        )}
      >
        <Icon aria-hidden className="size-4 shrink-0" />
        <span
          className={cn('min-w-0 flex-1 truncate', !open && 'line-through')}
          title={t(`steps.${step.id}.title`)}
        >
          {t(`steps.${step.id}.title`)}
        </span>
        {open ? (
          <span className="sr-only">{t(`state.${step.state}`)}</span>
        ) : (
          <CircleCheckGlassIcon
            aria-label={t(`state.${step.state}`)}
            className="size-4 shrink-0 text-tone-success"
          />
        )}
      </Link>
    </li>
  )
}

function StepGroup({
  title,
  steps,
  nextId,
  onPick,
}: {
  title: string
  steps: SetupGuideStep[]
  nextId: SetupGuideStepId | undefined
  onPick: () => void
}) {
  const id = React.useId()
  if (steps.length === 0) return null
  const settled = steps.filter((s) => !isOpen(s)).length
  return (
    <section aria-labelledby={id} className="flex flex-col gap-0.5">
      <h3
        id={id}
        className="flex items-center justify-between px-2 pt-1 text-xs font-medium text-muted-foreground"
      >
        <TruncatedText as="span" text={title} className="truncate" />
        <span className="tabular-nums">
          {settled}/{steps.length}
        </span>
      </h3>
      <ul className="flex flex-col">
        {steps.map((s) => (
          <StepRow key={s.id} step={s} next={s.id === nextId} onPick={onPick} />
        ))}
      </ul>
    </section>
  )
}

// Sits above the phone tab bar; main keeps pb-32 clear at its end so the bubble never covers page actions.
export function GetStartedBubble() {
  const { t } = useTranslation('getStarted')
  const { guide, eligible, suppressed, hidden, setHidden } = useGuideBubble()
  const [open, setOpen] = React.useState(false)
  const isRoot = useIsRoot()
  if (!guide || !eligible || hidden || suppressed) return null
  const { done, total, percent } = stepCount(guide)
  const label = t('chip.steps', { done, total })
  const { essential, more } = essentialSplit(guide)
  const next = guide.steps.find(
    (s) => s.id === guide.next_step && canActOnStep(s.id, isRoot),
  )
  const close = () => {
    setOpen(false)
  }
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        aria-label={`${t('nav.label')}. ${label}`}
        title={label}
        data-testid="get-started-bubble"
        className="fixed right-4 bottom-[calc(4.5rem+env(safe-area-inset-bottom))] z-30 flex size-12 items-center justify-center rounded-full border border-border bg-card text-foreground shadow-floating outline-none transition-colors duration-150 ease-out animate-in fade-in-0 hover:bg-accent focus-visible:ring-[3px] focus-visible:ring-ring/50 motion-reduce:animate-none motion-reduce:transition-none max-md:in-[body:has([role=menu])]:invisible"
      >
        <span aria-hidden="true" className="contents">
          <ProgressRing
            value={percent}
            label={label}
            display={`${String(done)}/${String(total)}`}
            className="size-11 [&>span]:text-[0.625rem] [&>span]:font-semibold"
          />
        </span>
      </PopoverTrigger>
      <PopoverContent
        side="top"
        align="end"
        sideOffset={8}
        scrim={false}
        className="max-h-[min(34rem,calc(100dvh-9rem))] w-[min(20rem,calc(100vw-2rem))] gap-2 overflow-y-auto p-2"
      >
        <div className="flex items-center gap-2 px-1">
          <RocketGlassIcon aria-hidden className="size-4 shrink-0" />
          <PopoverTitle className="min-w-0 flex-1 truncate">
            {t('nav.label')}
          </PopoverTitle>
          <span className="text-xs text-muted-foreground tabular-nums">
            {label}
          </span>
        </div>
        {next ? (
          <div className="flex items-center gap-2 rounded-md border border-border p-2">
            <span className="flex min-w-0 flex-1 flex-col">
              <span className="text-xs text-muted-foreground">
                {t('summary.nextUp')}
              </span>
              <TruncatedText
                as="span"
                text={t(`steps.${next.id}.title`)}
                className="truncate text-sm font-medium"
              />
            </span>
            <Button
              size="sm"
              render={<Link {...stepLink(next.href)} />}
              nativeButton={false}
              onClick={close}
            >
              {t(`steps.${next.id}.cta`)}
              <ArrowRightGlassIcon aria-hidden data-icon="inline-end" />
            </Button>
          </div>
        ) : null}
        <StepGroup
          title={t('summary.essentialTitle')}
          steps={essential}
          nextId={next?.id}
          onPick={close}
        />
        <StepGroup
          title={t('more.title')}
          steps={more}
          nextId={next?.id}
          onPick={close}
        />
        <div className="flex items-center justify-between gap-2 border-t border-border px-1 pt-2">
          <Button
            size="xs"
            variant="ghost"
            render={<Link to="/get-started" />}
            nativeButton={false}
            onClick={close}
          >
            {t('chip.open')}
          </Button>
          <Button
            size="xs"
            variant="ghost"
            onClick={() => {
              close()
              setHidden(true)
            }}
          >
            {t('actions.hide')}
          </Button>
        </div>
      </PopoverContent>
    </Popover>
  )
}

export default GetStartedBubble

// ref: f87eeb6933a8
