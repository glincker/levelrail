import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { RefreshCwGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { CardError } from '@/components/account/AccountCardStates'
import { FixAction } from '@/components/fixit/FixAction'
import { FixCli } from '@/components/fixit/FixCli'
import { HelpLink } from '@/components/HelpLink'
import { HostFirewallToggle } from '@/components/HostFirewallToggle'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { GlassTile } from '@/components/ui/glass-tile'
import { useFixForCheck } from '../../queries/fixit'
import { useHostFirewall } from '../../queries/hostFirewall'
import { systemDoctorKeys, type DoctorCheck } from '../../queries/systemDoctor'
import { cliSteps, firewallState, hostFacts } from './firewallState'
import { useRecheckFirewall } from './useRecheckFirewall'

const GUIDE_PATH = '/security#fresh-box-hardening-checklist'

/** The one problem worth acting on, with its button first and any command collapsed. Hidden when nothing is wrong. */
export function NextActionCard({ check }: { check: DoctorCheck | undefined }) {
  const { t } = useTranslation('settings')
  const { t: tf } = useTranslation('fixit')
  const host = useHostFirewall()
  const fix = useFixForCheck(check?.code ?? '')
  const queryClient = useQueryClient()
  const { recheck, pending } = useRecheckFirewall()

  if (host.isError) {
    return (
      <CardError
        retrying={host.isFetching}
        onRetry={() => void host.refetch()}
      />
    )
  }
  const data = host.data
  if (!data) return null

  const state = firewallState(data)
  const problem = check && check.status !== 'ok' ? check : undefined
  if (state === 'protected' && !problem) return null

  const sentence =
    state === 'off'
      ? t('hostFirewall.nextOff')
      : state === 'unknown'
        ? t('hostFirewall.noneHelp')
        : state === 'unmanaged'
          ? t('hostFirewall.unmanagedHelp')
          : problem?.message
  const steps = cliSteps(data, problem?.fix)
  const prose = problem?.fix && steps.length === 0 ? problem.fix : undefined
  // A managed, running firewall only reaches here through a failing check.
  const tone =
    state === 'unmanaged' && hostFacts(data).backend !== 'none'
      ? 'accent'
      : problem?.status === 'unknown' && state === 'protected'
        ? 'muted'
        : 'warning'

  return (
    <Card size="sm">
      <CardContent className="space-y-3">
        <div className="flex flex-wrap items-center gap-3">
          <GlassTile tone={tone}>
            <TriangleAlertGlassIcon />
          </GlassTile>
          <div className="min-w-0 flex-1 basis-60">
            <h2 className="text-sm font-semibold">
              {t('hostFirewall.nextTitle')}
            </h2>
            <p className="text-sm wrap-anywhere text-muted-foreground">
              {sentence}
            </p>
          </div>
          <div className="ml-auto flex flex-wrap items-center gap-2">
            {state === 'off' ? <HostFirewallToggle /> : null}
            <Button
              type="button"
              size="sm"
              variant={state === 'off' ? 'outline' : 'default'}
              disabled={pending}
              onClick={recheck}
            >
              <RefreshCwGlassIcon size="1.4em" aria-hidden="true" />
              {pending ? tf('rechecking') : tf('recheck')}
            </Button>
            <HelpLink
              path={problem?.docs_path ?? GUIDE_PATH}
              label={t('hostFirewall.guide')}
              variant="inline"
            />
          </div>
        </div>
        {problem && fix ? (
          <FixAction
            fix={fix}
            autoApply
            onResult={() => {
              void queryClient.invalidateQueries({
                queryKey: systemDoctorKeys.all,
              })
            }}
          />
        ) : null}
        {prose ? (
          <p className="text-xs text-muted-foreground">{prose}</p>
        ) : null}
        <FixCli steps={steps} />
      </CardContent>
    </Card>
  )
}
