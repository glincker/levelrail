import { copyText } from '@/lib/clipboard'
import {
  useEffect,
  useRef,
  useState,
  type KeyboardEvent,
  type ReactNode,
} from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  BoxGlassIcon,
  CheckGlassIcon,
  CopyGlassIcon,
  InfoGlassIcon,
  TerminalGlassIcon,
} from '@thesvg/ui-react'
import { optionCardClass } from '@/components/ui/option-card'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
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
import { useServerBase } from '../../lib/serverAddress'

type Os = 'macos' | 'linux'
type Step = 'choose' | 'prereq' | 'token' | 'run'

const STEP_PHASE: Record<Step, WizardPhase> = {
  choose: 'choose',
  prereq: 'prepare',
  token: 'review',
  run: 'connect',
}
const BACK: Record<Step, Step | null> = {
  choose: null,
  prereq: 'choose',
  token: 'prereq',
  run: 'token',
}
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
          void copyText(text, () => {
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
      tabIndex={selected ? 0 : -1}
      onClick={onSelect}
      className={optionCardClass(selected, 'flex items-center gap-3 p-3')}
    >
      <span
        aria-hidden="true"
        className="grid size-10 shrink-0 place-items-center rounded-full bg-card shadow-(--glinr-elev-2) ring-1 ring-foreground/10"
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
  const { base } = useServerBase()
  const cli = activeClient()
  const command = mint.data ? buildBuilderJoinCommand(base, mint.data) : ''
  const back = BACK[step]
  const [preparing, setPreparing] = useState(false)
  const titleRef = useRef<HTMLHeadingElement>(null)
  const prevStep = useRef(step)
  useEffect(() => {
    if (prevStep.current !== step) titleRef.current?.focus()
    prevStep.current = step
  }, [step])
  const [prepError, setPrepError] = useState<string | null>(null)

  // The baseline is read before minting so a builder that joins at once is never missed.
  const create = () => {
    setPreparing(true)
    setPrepError(null)
    void queryClient
      .fetchQuery({ ...buildersOptions(), staleTime: 0 })
      .then((cached) => {
        setBaseline((cached.builders ?? []).map((b) => b.id))
        mint.mutate(
          { builder: true },
          {
            onSuccess: () => {
              setStep('run')
            },
          },
        )
      })
      .catch((e: unknown) => {
        setPrepError(e instanceof Error ? e.message : String(e))
      })
      .finally(() => {
        setPreparing(false)
      })
  }

  const goBack = () => {
    if (!back) return
    if (step === 'run') {
      mint.reset()
      setBaseline(null)
    }
    setStep(back)
  }

  const moveOs = (e: KeyboardEvent<HTMLDivElement>) => {
    const keys = ['ArrowRight', 'ArrowDown', 'ArrowLeft', 'ArrowUp']
    if (!keys.includes(e.key)) return
    e.preventDefault()
    const next: Os = os === 'macos' ? 'linux' : 'macos'
    setOs(next)
    e.currentTarget
      .querySelectorAll<HTMLElement>('[role="radio"]')
      [next === 'macos' ? 0 : 1]?.focus()
  }

  return (
    <WizardShell
      phase={STEP_PHASE[step]}
      brand={OS_BRAND[os]}
      title={t('builders.add.title')}
      phases={{
        choose: t('builders.add.steps.choose'),
        prepare: t('builders.add.steps.prereq'),
        review: t('builders.add.steps.token'),
        connect: t('builders.add.steps.run'),
      }}
    >
      <DialogTitle
        ref={titleRef}
        tabIndex={-1}
        className="text-base outline-none"
      >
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
          onKeyDown={moveOs}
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
        </div>
      ) : null}

      {step === 'run' ? (
        <div className="space-y-3">
          {mint.data && remaining !== 0 ? (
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

      <p className="flex items-start gap-2 rounded-lg bg-muted/60 px-3 py-2 text-xs text-muted-foreground">
        <InfoGlassIcon
          aria-hidden="true"
          className="mt-0.5 size-4 shrink-0 text-tone-info"
        />
        {t('builders.add.explainer')}
      </p>

      {mint.isError || prepError ? (
        <Alert variant="destructive">
          <AlertDescription>
            {mint.isError ? mint.error.message : prepError}
          </AlertDescription>
        </Alert>
      ) : null}

      <ModalFooter>
        {back && !joined ? (
          <Button
            variant="ghost"
            className="mr-auto"
            onClick={goBack}
            disabled={preparing || mint.isPending}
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
          <Button disabled={mint.isPending || preparing} onClick={create}>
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
        {step === 'run' && !joined && remaining === 0 ? (
          <Button
            disabled={mint.isPending || preparing}
            onClick={() => {
              mint.reset()
              create()
            }}
          >
            {t('builders.add.newCommand')}
          </Button>
        ) : null}
        {step === 'run' && !joined ? (
          <Button
            variant={remaining === 0 ? 'ghost' : 'outline'}
            onClick={onClose}
          >
            {t('builders.add.done')}
          </Button>
        ) : null}
      </ModalFooter>
    </WizardShell>
  )
}

export default function AddBuilderDialog({
  open,
  onOpenChange,
}: Readonly<{ open: boolean; onOpenChange: (open: boolean) => void }>) {
  // A fresh wizard per opening; closing keeps the old one so the exit animation does not jump to step one.
  const [wasOpen, setWasOpen] = useState(open)
  const [session, setSession] = useState(0)
  if (open !== wasOpen) {
    setWasOpen(open)
    if (open) setSession((n) => n + 1)
  }
  return (
    <ModalShell open={open} onOpenChange={onOpenChange} size="md" focusBody>
      <Wizard
        key={session}
        onClose={() => {
          onOpenChange(false)
        }}
      />
    </ModalShell>
  )
}
