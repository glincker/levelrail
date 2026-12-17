import { Summary } from '@/components/ui/summary'
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ChevronDownGlassIcon } from '@thesvg/ui-react'
import { BrandIcon } from '@/components/BrandIcon'
import { HelpLink } from '@/components/HelpLink'
import { Button } from '@/components/ui/button'
import { CodeBlock } from '@/components/ui/code-block'
import { TelemetryLed } from '@/components/ui/TelemetryPanel'
import { describeDockerError } from '@/lib/dockerError'
import { cn } from '@/lib/utils'

const CHECK_COMMAND = 'docker ps'
const OPEN_KEY = 'docker-problem-open'

function readOpen(): boolean {
  try {
    return window.sessionStorage.getItem(OPEN_KEY) === '1'
  } catch {
    return false
  }
}

function writeOpen(open: boolean) {
  try {
    window.sessionStorage.setItem(OPEN_KEY, open ? '1' : '0')
  } catch {
    // Storage can be blocked; the card just forgets its state.
  }
}

/** DockerProblem is a slim danger row that expands in place to causes, a check command and the raw error. */
export function DockerProblem({
  error,
  checking,
  onRecheck,
}: {
  error?: string
  checking: boolean
  onRecheck: () => void
}) {
  const { t } = useTranslation('images')
  const panelId = useId()
  const [open, setOpen] = useState(readOpen)
  const info = describeDockerError(error)
  const reason =
    info.kind === 'timeout'
      ? t('dockerProblem.reason.timeout')
      : info.kind === 'notRunning'
        ? t('dockerProblem.reason.notRunning')
        : info.kind === 'other'
          ? t('dockerProblem.reason.other')
          : null

  return (
    <section
      role="alert"
      aria-label={t('dockerProblem.title')}
      className="overflow-hidden rounded-(--glinr-radius-card) bg-destructive/5 shadow-[inset_0_0_16px_0_var(--tone-danger-soft)] ring-1 ring-destructive/25"
    >
      <div className="flex min-h-12 flex-wrap items-center gap-3 px-3 py-1.5 text-sm">
        <BrandIcon name="docker" className="size-6 shrink-0" />
        <TelemetryLed state="fault" />
        <p className="min-w-0 flex-1 text-foreground">
          {t('dockerDegraded.message')}
        </p>
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={checking}
          onClick={onRecheck}
        >
          {checking
            ? t('dockerDegraded.rechecking')
            : t('dockerDegraded.recheck')}
        </Button>
        <Button
          type="button"
          size="icon-sm"
          variant="ghost"
          aria-expanded={open}
          aria-controls={panelId}
          aria-label={t(
            open ? 'dockerProblem.collapse' : 'dockerProblem.expand',
          )}
          onClick={() => {
            writeOpen(!open)
            setOpen(!open)
          }}
        >
          <ChevronDownGlassIcon
            size="1.4em"
            className={cn(
              'transition-transform motion-reduce:transition-none',
              open && 'rotate-180',
            )}
          />
        </Button>
      </div>
      <div
        id={panelId}
        className={cn(
          'grid transition-[grid-template-rows] duration-200 motion-reduce:transition-none',
          open ? 'grid-rows-[1fr]' : 'grid-rows-[0fr]',
        )}
      >
        <div className="min-h-0 overflow-hidden" inert={!open}>
          <div className="space-y-3 border-t border-destructive/15 px-3 py-3 text-sm">
            <p>
              {reason ? (
                <strong className="font-medium">{reason} </strong>
              ) : null}
              {t('dockerProblem.meaning')}
            </p>
            <div className="grid gap-4 md:grid-cols-2">
              <div>
                <p className="text-xs font-medium text-muted-foreground">
                  {t('dockerProblem.causesTitle')}
                </p>
                <ul className="mt-1 list-disc space-y-0.5 pl-4 marker:text-muted-foreground">
                  <li>{t('dockerProblem.cause.stopped')}</li>
                  <li>{t('dockerProblem.cause.disk')}</li>
                  <li>{t('dockerProblem.cause.socket')}</li>
                </ul>
              </div>
              <CodeBlock
                code={CHECK_COMMAND}
                label={t('dockerProblem.checkLabel')}
                prompt
              />
            </div>
            <HelpLink
              path="/troubleshooting"
              label={t('dockerDegraded.guide')}
              variant="inline"
            />
            {info.decoded ? (
              <details className="text-xs">
                <Summary className="text-muted-foreground">
                  {t('dockerProblem.details')}
                </Summary>
                <pre className="mt-1 font-mono break-all whitespace-pre-wrap text-foreground/80">
                  {info.decoded}
                </pre>
              </details>
            ) : null}
          </div>
        </div>
      </div>
    </section>
  )
}
