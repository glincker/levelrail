import { useState } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CircleXGlassIcon,
  DownloadGlassIcon,
  RefreshCwGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { HelpLink } from '@/components/HelpLink'
import { InfoTip } from '@/components/kit'
import { SettingsPanelGrid } from '@/components/settingsKit/settingsPage'
import { PageHeader } from '@/components/shell/PageHeader'
import { DoctorGroupCard } from '@/components/doctor/DoctorGroupCard'
import { DoctorNotApplicable } from '@/components/doctor/DoctorNotApplicable'
import { DoctorSummary } from '@/components/doctor/DoctorSummary'
import { DoctorToolbar } from '@/components/doctor/DoctorToolbar'
import { ReachabilityCard } from '@/components/doctor/ReachabilityCard'
import {
  buildDiagnostics,
  filterGroups,
  type DoctorFilter,
} from '../../lib/doctorDiagnostics'
import { UpsCard } from '../../components/settings/UpsCard'
import { MqttCard } from '../../components/settings/MqttCard'
import { SyslogCard } from '../../components/settings/SyslogCard'
import { WallboardCard } from '../../components/settings/WallboardCard'
import { MacReadinessCard } from '../../components/platform/MacReadinessCard'
import { DiskResilienceCard } from '../../components/DiskResilienceCard'
import { ResilienceReportCard } from '../../components/ResilienceReportCard'
import { useDiagnosticsBundle } from '../../queries/diagnosticsBundle'
import { useDoctorStream } from '../../hooks/useDoctorStream'
import {
  allChecks,
  countSeverity,
  groupChecks,
  hiddenChecks,
} from '../../lib/doctorModel'

// The one Doctor: the same registered checks the CLI's doctor command runs,
// streamed so the page paints as each check finishes.
export const Route = createFileRoute('/settings/system-status')({
  component: DoctorPage,
})

function DoctorPage() {
  const { t } = useTranslation(['settings', 'settingsSections'])
  const { state, rerun, recheck } = useDoctorStream()
  const bundle = useDiagnosticsBundle()
  const download = () =>
    bundle.mutate(undefined, {
      onSuccess: ({ blob, filename }) => {
        const url = URL.createObjectURL(blob)
        const a = document.createElement('a')
        a.href = url
        a.download = filename
        a.click()
        URL.revokeObjectURL(url)
      },
      onError: (e) =>
        toast.add({
          title: t('doctorPage.downloadFailed', { error: e.message }),
          type: 'error',
        }),
    })
  const checks = allChecks(state)
  const counts = countSeverity(checks)
  const [filter, setFilter] = useState<DoctorFilter>('all')
  const [checkedAt, setCheckedAt] = useState<Date | null>(null)
  const groups = filterGroups(groupChecks(checks), filter)

  const [wasRunning, setWasRunning] = useState(state.running)
  if (wasRunning !== state.running) {
    setWasRunning(state.running)
    if (!state.running && state.total > 0) setCheckedAt(new Date())
  }

  return (
    <div className="space-y-6">
      <PageHeader
        title={t('doctorPage.title')}
        helpPath="/doctor"
        helpLabel={t('doctorPage.guide')}
        status={
          <InfoTip compact>
            <p>{t('doctorPage.description')}</p>
            <p className="mt-2 font-medium">{t('doctorPage.ingressTitle')}</p>
            <p>{t('doctorPage.ingressBody')}</p>
            <HelpLink
              path="/resilience"
              label={t('doctorPage.survivesCrash')}
              variant="inline"
              className="mt-2"
            />
          </InfoTip>
        }
        actions={
          <Button
            variant="outline"
            size="sm"
            onClick={download}
            disabled={bundle.isPending}
          >
            <DownloadGlassIcon size="1.4em" aria-hidden="true" />
            {t('doctorPage.download')}
          </Button>
        }
      />

      <DoctorSummary
        counts={counts}
        running={state.running}
        done={state.finished}
        total={state.total}
        onRerun={rerun}
        actions={
          <Button variant="outline" onClick={rerun} disabled={state.running}>
            <RefreshCwGlassIcon
              size="1.4em"
              aria-hidden="true"
              className={
                state.running ? 'animate-spin motion-reduce:animate-none' : ''
              }
            />
            {t('doctorPage.rerun')}
          </Button>
        }
      />

      <DoctorToolbar
        counts={counts}
        total={checks.length}
        filter={filter}
        onFilter={setFilter}
        checkedAt={checkedAt}
        running={state.running}
        diagnostics={() => buildDiagnostics(checks, checkedAt)}
      />
      {state.error ? (
        <Alert variant="destructive">
          <CircleXGlassIcon className="text-tone-danger" size="1.4em" />
          <AlertTitle>{t('doctorPage.streamErrorTitle')}</AlertTitle>
          <AlertDescription>{t('doctorPage.streamErrorBody')}</AlertDescription>
        </Alert>
      ) : null}

      {groups.length === 0 && !state.running ? (
        <p className="text-sm text-muted-foreground">
          {t('doctorPage.noMatches')}
        </p>
      ) : null}
      <DoctorNotApplicable checks={hiddenChecks(state)} />
      <SettingsPanelGrid>
        {groups.map((g) => (
          <DoctorGroupCard key={g.id} group={g} recheck={recheck} />
        ))}
        <ReachabilityCard />
        <DiskResilienceCard />
        <ResilienceReportCard />
        <UpsCard />
        <MqttCard />
        <SyslogCard />
        <WallboardCard />
        <MacReadinessCard />
      </SettingsPanelGrid>
    </div>
  )
}
