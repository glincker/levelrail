import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { ArrowRightGlassIcon, CircleCheckGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  TerminalBlock,
  type TerminalLine,
} from '@/components/ui/terminal-block'
import { useBrand } from '../../hooks/useBrand'
import { formatLeft, useCliPairing } from '../../hooks/useCliPairing'
import { AGENT_CLIENTS } from '../../lib/agentClients'
import { clientLongName, clientName } from '../../lib/cliCommand'
import { cliSnippets } from '../../lib/cliSnippets'
import { useCliTokenRows } from '../../queries/myCredentials'
import { BrandIcon } from '../BrandIcon'
import { HelpLink } from '../HelpLink'
import { CliInstallPicker } from '../cli/CliInstallPicker'
import { OpenInAppButton } from '../cli/OpenInAppButton'
import { defaultInstallOS } from '../cli/cliPlatform'
import { useOnboardingFlow } from './onboardingContext'

function Part({
  n,
  title,
  status,
  children,
}: {
  n: number
  title: string
  status?: ReactNode
  children: ReactNode
}) {
  return (
    <section aria-label={title} className="min-w-0 space-y-2">
      <div className="flex items-center justify-between gap-3">
        <h3 className="text-base font-medium">
          {n}. {title}
        </h3>
        {status}
      </div>
      {children}
    </section>
  )
}

/** CliStep installs the command line tool and signs it in with a single use code, made only when asked for. */
export default function CliStep() {
  const { t } = useTranslation(['onboarding', 'signIn'])
  const { goTo } = useOnboardingFlow()
  const [os, setOS] = useState(defaultInstallOS)
  const pairing = useCliPairing()
  const { data: rows } = useCliTokenRows(true, pairing.live)
  const connected = (rows ?? []).some((r) => r.status !== 'expired')
  // The long name is the one every install method puts on the PATH.
  const brand = useBrand()
  const bin = clientLongName(brand)
  const short = clientName(brand)
  const signIn: TerminalLine[] =
    pairing.live && pairing.pairing
      ? [
          {
            kind: 'comment',
            text: t('signIn:cliModal.connect.comment', {
              server: pairing.pairing.server_url,
            }),
          },
          {
            kind: 'command',
            text: cliSnippets.login(
              pairing.pairing.server_url,
              pairing.pairing.code,
              bin,
            ),
          },
        ]
      : [
          {
            kind: 'comment',
            text: t(
              pairing.expired
                ? 'signIn:cliModal.connect.expired'
                : 'signIn:cliModal.connect.pending',
            ),
          },
        ]

  return (
    <div className="space-y-2">
      <section
        aria-label={t('signIn:cliModal.install.title')}
        className="min-w-0"
      >
        <CliInstallPicker
          selected={os}
          onSelect={setOS}
          comment={false}
          heading={
            <h3 className="text-base font-medium">
              1. {t('signIn:cliModal.install.title')}
            </h3>
          }
          aside={
            <HelpLink
              path="/install-the-cli"
              label={t('cli.installDocs')}
              variant="inline"
              newTab
            />
          }
        />
      </section>
      <Part
        n={2}
        title={t('signIn:cliModal.connect.title')}
        status={
          <span role="status">
            {connected ? (
              <Badge variant="success">
                <CircleCheckGlassIcon aria-hidden="true" className="size-4" />
                {t('signIn:cliModal.step.connected')}
              </Badge>
            ) : (
              <Badge variant="muted">
                {t(
                  pairing.live ? 'cli.waiting' : 'signIn:cliModal.status.none',
                )}
              </Badge>
            )}
          </span>
        }
      >
        <OpenInAppButton serverUrl={pairing.pairing?.server_url} />
        <TerminalBlock
          wrap
          label={t('signIn:connectCli.commandLabel')}
          lines={signIn}
          footer={
            <>
              {pairing.live ? (
                <span
                  role="timer"
                  aria-live="off"
                  className="text-sm text-muted-foreground"
                >
                  {t('signIn:connectCli.expiresIn', {
                    time: formatLeft(pairing.left),
                  })}
                </span>
              ) : null}
              <Button
                type="button"
                size="xs"
                variant={pairing.live ? 'ghost' : 'default'}
                disabled={pairing.pending}
                onClick={pairing.generate}
              >
                {t(
                  pairing.pairing
                    ? 'signIn:connectCli.regenerate'
                    : 'signIn:connectCli.generate',
                )}
              </Button>
            </>
          }
        />
      </Part>
      <div className="grid gap-4 sm:grid-cols-2">
        <Part n={3} title={t('signIn:cliModal.commands.title')}>
          <TerminalBlock
            wrap
            label={t('signIn:cliModal.commands.title')}
            lines={[
              { kind: 'command', text: cliSnippets.status(bin) },
              { kind: 'command', text: cliSnippets.appsList(bin) },
            ]}
          />
          {short !== bin ? (
            <p className="text-sm text-muted-foreground">
              {t('cli.names', { long: bin, short })}
            </p>
          ) : null}
        </Part>
        <section
          aria-label={t('steps.agent.title')}
          className="flex min-w-0 flex-col items-start gap-2 rounded-2xl bg-foreground/4 p-3"
        >
          <div>
            <h3 className="text-base font-medium">{t('steps.agent.title')}</h3>
            <p className="text-sm text-muted-foreground [@media(max-height:760px)]:hidden">
              {t('cli.agent')}
            </p>
          </div>
          <ul className="flex flex-wrap gap-2">
            {AGENT_CLIENTS.map((c) => (
              <li key={c.id} title={c.label}>
                <BrandIcon name={c.icon} mono={c.mono} className="size-6" />
                <span className="sr-only">{c.label}</span>
              </li>
            ))}
          </ul>
          <div className="flex flex-wrap items-center gap-3">
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => goTo('agent')}
            >
              {t('cli.toAgent')}
              <ArrowRightGlassIcon aria-hidden="true" />
            </Button>
            <HelpLink
              path="/coding-agents"
              label={t('cli.agentDocs')}
              variant="inline"
              newTab
            />
          </div>
        </section>
      </div>
    </div>
  )
}

// ref: 57cca9aac508
