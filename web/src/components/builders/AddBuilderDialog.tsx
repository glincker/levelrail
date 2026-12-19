import { useEffect, useState, type ReactNode } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  BoxGlassIcon,
  CheckGlassIcon,
  CopyGlassIcon,
  TerminalGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogTitle,
} from '@/components/ui/dialog'
import { BrandIcon } from '@/components/BrandIcon'
import { WizardShell, type WizardPhase } from '@/components/addNode/WizardShell'
import { cn } from '@/lib/utils'
import { useCreateNodeJoinToken } from '../../queries/nodes'
import { activeClient } from '../../lib/cliCommand'
import { buildBuilderJoinCommand } from '../../lib/builderJoin'
import { findJoinedBuilder } from '../../lib/builderFormat'
import {
  buildersOptions,
  useBuilders,
  type Builder,
} from '../../queries/builders'
import { isBuildTrustTier } from '../../queries/builderTrust'
import { BuildTrustBadge } from './BuildTrustBadge'
import { AddBuilderScene } from './AddBuilderScene'

type Os = 'macos' | 'linux'
type Step = 'choose' | 'prereq' | 'token' | 'run'

const STEP_PHASE: Record<Step, WizardPhase> = {
  choose: 'choose',
  prereq: 'prepare',
  token: 'review',
  run: 'connect',
}
const BACK: Partial<Record<Step, Step>> = { prereq: 'choose', token: 'prereq' }
const OS_BRAND = { macos: 'apple', linux: 'linux' } as const

function defaultOs(): Os {
  return /mac/i.test(navigator.userAgent) ? 'macos' : 'linux'
}

function useRemaining(expiresAt: string | undefined): number | null {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (!expiresAt) return
    const id = window.setInterval(() => {
      setNow(Date.now())
    }, 1000)
    return () => {
      window.clearInterval(id)
    }
  }, [expiresAt])
  if (!expiresAt) return null
  return Math.max(0, Math.floor((Date.parse(expiresAt) - now) / 1000))
}

function formatClock(seconds: number): string {
  const m = Math.floor(seconds / 60)
  const s = String(seconds % 60).padStart(2, '0')
  return `${m}:${s}`
}

function CopyLine({ text, label }: Readonly<{ text: string; label: string }>) {
  const { t } = useTranslation('nodes')
  const [copied, setCopied] = useState(false)
  return (
    <div className="flex items-start gap-2 rounded-lg bg-muted/40 py-2 pr-2 pl-3">
      <TerminalGlassIcon
        aria-hidden="true"
        size="1.2em"
        className="mt-1 shrink-0 text-muted-foreground"
      />
      <code
        aria-label={label}
        className="min-w-0 flex-1 font-mono text-xs leading-6 break-all whitespace-pre-wrap"
      >
        {text}
      </code>
      <Button
        type="button"
        size="sm"
        variant="ghost"
        onClick={() => {
          void navigator.clipboard.writeText(text).then(() => {
            setCopied(true)
          })
        }}
      >
        {copied ? (
          <CheckGlassIcon size="1.4em" />
        ) : (
          <CopyGlassIcon size="1.4em" />
        )}
        {copied ? t('builders.add.copied') : t('builders.add.copy')}
      </Button>
    </div>
  )
}

function OsTile({
  os,
  selected,
  onSelect,
}: Readonly<{ os: Os; selected: boolean; onSelect: () => void }>) {
  const { t } = useTranslation('nodes')
  return (
    <button
      type="button"
      role="radio"
      aria-checked={selected}
      onClick={onSelect}
      className={cn(
        'flex items-center gap-3 rounded-xl bg-card p-3 text-left shadow-(--glinr-elev-1) transition-shadow hover:shadow-(--glinr-elev-2) focus-visible:ring-2 focus-visible:ring-state-accent focus-visible:outline-none motion-reduce:transition-none',
        selected && 'bg-state-selected ring-1 ring-state-accent',
      )}
    >
      <span
        aria-hidden="true"
        className="grid size-10 shrink-0 place-items-center rounded-full bg-card shadow-(--glinr-elev-2)"
      >
        <BrandIcon name={OS_BRAND[os]} className="size-5" />
      </span>
      <span className="min-w-0 flex-1">
        <span className="block text-sm font-medium">
          {t(`builders.add.${os}`)}
        </span>
        <span className="block text-xs text-muted-foreground">
          {t(`builders.add.${os}Hint`)}
        </span>
      </span>
      <CheckGlassIcon
        aria-hidden="true"
        className={cn(
          'size-4 shrink-0 text-tone-accent-solid',
          selected ? 'opacity-100' : 'opacity-0',
        )}
      />
    </button>
  )
}

function PrereqItem({
  icon,
  title,
  command,
}: Readonly<{ icon: ReactNode; title: string; command: string }>) {
  const { t } = useTranslation('nodes')
  return (
    <li className="space-y-1.5">
      <p className="flex items-center gap-2 text-sm font-medium">
        <span
          aria-hidden="true"
          className="grid size-6 place-items-center rounded-full bg-card shadow-(--glinr-elev-1)"
        >
          {icon}
        </span>
        {title}
      </p>
      <CopyLine
        text={command}
        label={t('builders.add.prereq.runCheck', { name: title })}
      />
    </li>
  )
}

function Wizard({ onClose }: Readonly<{ onClose: () => void }>) {
  const { t } = useTranslation('nodes')
  const mint = useCreateNodeJoinToken()
  const queryClient = useQueryClient()
  const [step, setStep] = useState<Step>('choose')
  const [os, setOs] = useState<Os>(defaultOs)
  const [baseline, setBaseline] = useState<string[] | null>(null)
  const { data: list } = useBuilders(true, baseline !== null)
  const joined: Builder | undefined =
    baseline === null
      ? undefined
      : findJoinedBuilder(list?.builders ?? [], baseline)
  const remaining = useRemaining(mint.data?.expires_at)
  const cli = activeClient()
  const command = mint.data
    ? buildBuilderJoinCommand(window.location.origin, mint.data)
    : ''
  const back = BACK[step]

  const create = () => {
    mint.mutate(
      { builder: true },
      {
        onSuccess: () => {
          setStep('run')
          void queryClient.ensureQueryData(buildersOptions()).then((cached) => {
            setBaseline((cached.builders ?? []).map((b) => b.id))
          })
        },
      },
    )
  }

  return (
    <WizardShell phase={STEP_PHASE[step]} brand={OS_BRAND[os]}>
      <DialogTitle className="text-base">
        {t(`builders.add.steps.${step}`)}
      </DialogTitle>
      <DialogDescription className="sr-only">
        {t('builders.add.description')}
      </DialogDescription>

      {step === 'choose' ? (
        <div
          role="radiogroup"
          aria-label={t('builders.add.steps.choose')}
          className="grid gap-2 sm:grid-cols-2"
        >
          {(['macos', 'linux'] as const).map((o) => (
            <OsTile
              key={o}
              os={o}
              selected={os === o}
              onSelect={() => {
                setOs(o)
              }}
            />
          ))}
        </div>
      ) : null}

      {step === 'prereq' ? (
        <div className="space-y-3">
          <p className="text-sm text-muted-foreground">
            {t('builders.add.prereq.intro')}
          </p>
          <ul className="space-y-3">
            <PrereqItem
              icon={<TerminalGlassIcon size="1em" />}
              title={t('builders.add.prereq.cli', { cli })}
              command={`command -v ${cli}`}
            />
            {os === 'macos' ? (
              <PrereqItem
                icon={<BoxGlassIcon size="1em" />}
                title={t('builders.add.prereq.lima')}
                command="command -v limactl"
              />
            ) : (
              <PrereqItem
                icon={<BrandIcon name="docker" className="size-3.5" />}
                title={t('builders.add.prereq.docker')}
                command="docker info --format '{{.ServerVersion}}'"
              />
            )}
          </ul>
        </div>
      ) : null}

      {step === 'token' ? (
        <div className="space-y-3">
          <p className="text-sm text-muted-foreground">
            {t('builders.add.description')}
          </p>
          <p className="rounded-lg bg-muted/40 px-3 py-2 text-xs text-muted-foreground">
            {t('builders.add.explainer')}
          </p>
        </div>
      ) : null}

      {step === 'run' ? (
        <div className="space-y-3">
          {mint.data ? (
            <CopyLine text={command} label={t('builders.add.commandLabel')} />
          ) : null}
          <p className="flex flex-wrap items-center gap-x-3 text-xs text-muted-foreground">
            <span>{t('builders.add.once')}</span>
            {remaining === null ? null : (
              <span className="font-mono tabular-nums">
                {remaining > 0
                  ? t('builders.add.expiresIn', {
                      time: formatClock(remaining),
                    })
                  : t('builders.add.expired')}
              </span>
            )}
          </p>
          <AddBuilderScene
            joined={joined !== undefined}
            label={t('builders.add.sceneLabel')}
          />
          <p
            role="status"
            className="flex flex-wrap items-center gap-2 text-sm"
          >
            {joined ? (
              <>
                {t('builders.add.joined', { name: joined.name })}
                {isBuildTrustTier(joined.tier) ? (
                  <BuildTrustBadge tier={joined.tier} />
                ) : (
                  <Badge variant="muted">{joined.tier}</Badge>
                )}
              </>
            ) : (
              t('builders.add.waiting')
            )}
          </p>
        </div>
      ) : null}

      {mint.isError ? (
        <Alert variant="destructive">
          <AlertDescription>{mint.error.message}</AlertDescription>
        </Alert>
      ) : null}

      <DialogFooter>
        {back ? (
          <Button
            variant="ghost"
            className="mr-auto"
            onClick={() => {
              setStep(back)
            }}
          >
            {t('builders.add.back')}
          </Button>
        ) : null}
        {step === 'choose' ? (
          <Button
            onClick={() => {
              setStep('prereq')
            }}
          >
            {t('builders.add.continue')}
          </Button>
        ) : null}
        {step === 'prereq' ? (
          <Button
            onClick={() => {
              setStep('token')
            }}
          >
            {t('builders.add.continue')}
          </Button>
        ) : null}
        {step === 'token' ? (
          <Button disabled={mint.isPending} onClick={create}>
            {t('builders.add.create')}
          </Button>
        ) : null}
        {step === 'run' && joined ? (
          <a
            href={`/nodes/${encodeURIComponent(joined.id)}`}
            className={buttonVariants()}
          >
            {t('builders.add.open')}
          </a>
        ) : null}
        {step === 'run' && !joined ? (
          <Button variant="outline" onClick={onClose}>
            {t('builders.add.done')}
          </Button>
        ) : null}
      </DialogFooter>
    </WizardShell>
  )
}

export default function AddBuilderDialog({
  open,
  onOpenChange,
}: Readonly<{ open: boolean; onOpenChange: (open: boolean) => void }>) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-2xl">
        <Wizard
          key={open ? 'open' : 'closed'}
          onClose={() => {
            onOpenChange(false)
          }}
        />
      </DialogContent>
    </Dialog>
  )
}
