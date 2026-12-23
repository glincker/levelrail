import { useState } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ActivityGlassIcon,
  CircleCheckGlassIcon,
  CircleXGlassIcon,
  DownloadGlassIcon,
  InfoGlassIcon,
  RefreshCwGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { HelpLink } from '@/components/HelpLink'
import {
  SettingsPage,
  SettingsPageIndex,
  SettingsSectionList,
} from '@/components/settingsKit/settingsPage'
import { PageHeader } from '@/components/shell/PageHeader'
import { DoctorFixAll } from '@/components/doctor/DoctorFixAll'
import { DoctorGroupCard } from '@/components/doctor/DoctorGroupCard'
import { DoctorToolbar } from '@/components/doctor/DoctorToolbar'
import { ReachabilityCard } from '@/components/doctor/ReachabilityCard'
import {
  buildDiagnostics,
  filterGroups,
  type DoctorFilter,
} from '../../lib/doctorDiagnostics'
import { UpsCard } from '../../components/settings/UpsCard'
import { DiskResilienceCard } from '../../components/DiskResilienceCard'
import { ResilienceReportCard } from '../../components/ResilienceReportCard'
import { useDiagnosticsBundle } from '../../queries/diagnosticsBundle'
import { useDoctorStream } from '../../hooks/useDoctorStream'
import { allChecks, countSeverity, groupChecks } from '../../lib/doctorModel'

// The one Doctor: the same registered checks the CLI's doctor command runs,
// streamed so the page paints as each check finishes.
export const Route = createFileRoute('/settings/system-status')({
  component: DoctorPage,
})

function SummaryBanner({
  fail,
  warn,
  running,
}: {
  fail: number
  warn: number
  running: boolean
}) {
  const { t } = useTranslation(['settings', 'settingsSections'])
  if (running) return null
  if (fail === 0 && warn === 0) {
    return (
      <Alert>
        <CircleCheckGlassIcon className="text-tone-success" size="1.4em" />
        <AlertTitle>{t('doctorPage.allPassedTitle')}</AlertTitle>
        <AlertDescription>{t('doctorPage.allPassedBody')}</AlertDescription>
      </Alert>
    )
  }
  return (
    <Alert variant={fail > 0 ? 'destructive' : 'default'}>
      <CircleXGlassIcon className="text-tone-danger" size="1.4em" />
      <AlertTitle>
        {fail > 0
          ? t('doctorPage.failedTitle', { count: fail })
          : t('doctorPage.warnTitle', { count: warn })}
      </AlertTitle>
      <AlertDescription>{t('doctorPage.reviewBelow')}</AlertDescription>
    </Alert>
  )
}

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
    <SettingsPage pageKey="settings-system-status">
      <div className="space-y-6">
        <div className="flex items-start gap-3">
          <div className="mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-(--glinr-radius-element) bg-muted/50 text-muted-foreground ring-1 ring-foreground/10">
            <ActivityGlassIcon className="size-5" />
          </div>
          <div className="min-w-0 flex-1">
            <PageHeader
              title={t('doctorPage.title')}
              description={t('doctorPage.description')}
              helpPath="/doctor"
              helpLabel={t('doctorPage.guide')}
              actions={
                <div className="flex items-center gap-2">
                  <Button
                    variant="outline"
                    size="sm"
                    onClick={download}
                    disabled={bundle.isPending}
                  >
                    <DownloadGlassIcon size="1.4em" aria-hidden="true" />
                    {t('doctorPage.download')}
                  </Button>
                  <Button
                    variant="outline"
                    size="sm"
                    onClick={rerun}
                    disabled={state.running}
                  >
                    <RefreshCwGlassIcon
                      size="1.4em"
                      className={
                        state.running
                          ? 'animate-spin motion-reduce:animate-none'
                          : ''
                      }
                    />
                    {t('doctorPage.rerun')}
                  </Button>
                </div>
              }
            />
          </div>
        </div>

        <DoctorToolbar
          counts={counts}
          total={checks.length}
          filter={filter}
          onFilter={setFilter}
          checkedAt={checkedAt}
          running={state.running}
          diagnostics={() => buildDiagnostics(checks, checkedAt)}
        />
        {state.running ? (
          <p className="text-xs text-muted-foreground" aria-live="polite">
            {t('doctorPage.progress', {
              done: state.finished,
              total: state.total,
            })}
          </p>
        ) : null}

        {state.error ? (
          <Alert variant="destructive">
            <CircleXGlassIcon className="text-tone-danger" size="1.4em" />
            <AlertTitle>{t('doctorPage.streamErrorTitle')}</AlertTitle>
            <AlertDescription>
              {t('doctorPage.streamErrorBody')}
            </AlertDescription>
          </Alert>
        ) : null}

        <SummaryBanner
          fail={counts.fail}
          warn={counts.warn}
          running={state.running}
        />
        {state.running ? null : <DoctorFixAll onDone={rerun} />}

        <Alert>
          <InfoGlassIcon className="text-tone-info" size="1.4em" />
          <AlertTitle>{t('doctorPage.ingressTitle')}</AlertTitle>
          <AlertDescription>
            {t('doctorPage.ingressBody')}{' '}
            <HelpLink
              path="/resilience"
              label={t('doctorPage.survivesCrash')}
              variant="inline"
            />
            .
          </AlertDescription>
        </Alert>

        {groups.length === 0 && !state.running ? (
          <p className="text-sm text-muted-foreground">
            {t('doctorPage.noMatches')}
          </p>
        ) : null}
        <SettingsPageIndex
          label={t('systemPage.sections.index', { ns: 'settingsSections' })}
        />
        <SettingsSectionList>
          {groups.map((g) => (
            <DoctorGroupCard key={g.id} group={g} recheck={recheck} />
          ))}
          <ReachabilityCard />
          <DiskResilienceCard />
          <ResilienceReportCard />
          <UpsCard />
        </SettingsSectionList>
      </div>
    </SettingsPage>
  )
}
