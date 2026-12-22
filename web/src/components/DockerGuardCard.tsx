import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { ShieldAlertGlassIcon } from '@thesvg/ui-react'
import { SettingsSection } from './settingsKit/SettingsSection'
import { Banner } from '@/components/ui/banner'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import {
  useDockerGuard,
  useUpdateDockerGuard,
  type DockerGuardMode,
  type DockerGuardStatus,
} from '../queries/dockerGuard'
import { SettingsFormAlerts } from './SettingsCard'
import { TruncatedText } from '@/components/ui/TruncatedText'

const MODES: DockerGuardMode[] = ['enforce', 'audit', 'off']

export function DockerGuardCard() {
  const { data: status } = useDockerGuard()
  if (!status) return null
  return <DockerGuardForm status={status} />
}

function DockerGuardForm({ status }: { status: DockerGuardStatus }) {
  const { t } = useTranslation(['settings', 'settingsSections'])
  const update = useUpdateDockerGuard()
  const [mode, setMode] = useState<DockerGuardMode>(status.mode)
  const pinned = status.source === 'env'
  const days = Math.round(status.window_seconds / 86400)

  function save(next: DockerGuardMode) {
    update.mutate(next, {
      onSuccess: (s) => {
        setMode(s.mode)
        toast.add({ title: t('dockerGuard.saved'), type: 'success' })
      },
    })
  }

  return (
    <SettingsSection
      id="docker-guard"
      icon={
        <ShieldAlertGlassIcon
          className="text-tone-warning"
          size="1.4em"
          aria-hidden="true"
        />
      }
      title={t('dockerGuard.title')}
      description={t('dockerGuard.description')}
      status={
        <Badge variant={status.effective === 'enforce' ? 'default' : 'outline'}>
          {t(`dockerGuard.modes.${status.effective}.label`)}
        </Badge>
      }
      summary={t(`dockerGuard.modes.${status.effective}.label`)}
      attention={
        status.restart_required
          ? { label: t('dockerGuard.restartRequired') }
          : undefined
      }
      keywords={t('securityPage.sections.dockerGuardKeywords', {
        ns: 'settingsSections',
      })}
    >
      <div className="space-y-4">
        {!status.configured ? (
          <p className="text-sm text-muted-foreground">
            {t('dockerGuard.notConfigured')}
          </p>
        ) : null}
        {status.restart_required ? (
          <Banner variant="warning" title={t('dockerGuard.restartRequired')} />
        ) : null}
        {status.ready_to_enforce ? (
          <Banner
            variant="info"
            title={t('dockerGuard.readyToEnforce', { days })}
          />
        ) : null}

        <div
          role="radiogroup"
          aria-label={t('dockerGuard.modeLabel')}
          className="grid gap-1"
        >
          {MODES.map((m) => {
            const selected = mode === m
            return (
              <label
                key={m}
                className={cn(
                  'flex cursor-pointer items-start gap-3 rounded-md px-3 py-2 text-sm',
                  selected ? 'bg-muted' : 'hover:bg-muted/50',
                  pinned && 'cursor-not-allowed opacity-60',
                )}
              >
                <input
                  type="radio"
                  name="docker-guard-mode"
                  value={m}
                  checked={selected}
                  disabled={pinned || !status.configured}
                  onChange={() => setMode(m)}
                  className="mt-1"
                />
                <span className="space-y-0.5">
                  <span className="block font-medium">
                    {t(`dockerGuard.modes.${m}.label`)}
                  </span>
                  <span className="block text-muted-foreground">
                    {t(`dockerGuard.modes.${m}.description`)}
                  </span>
                </span>
              </label>
            )
          })}
        </div>
        {pinned ? (
          <p className="text-sm text-muted-foreground">
            {t('dockerGuard.pinned')}
          </p>
        ) : null}

        <div className="space-y-2 text-sm">
          <p className="font-medium">
            {t('dockerGuard.windowTitle', { days })}
          </p>
          {status.window_error ? (
            <p className="text-tone-warning">
              {t('dockerGuard.windowUnknown')}
            </p>
          ) : status.window.length === 0 ? (
            <p className="text-muted-foreground">
              {t('dockerGuard.windowEmpty')}
            </p>
          ) : (
            <ul className="space-y-1">
              {status.window.map((r) => (
                <li
                  key={r.rule}
                  className="flex flex-wrap items-baseline gap-2"
                >
                  <code className="font-mono text-xs">{r.rule}</code>
                  <span className="text-muted-foreground">
                    {t('dockerGuard.ruleCounts', {
                      wouldDeny: r.would_deny,
                      denied: r.denied,
                    })}
                  </span>
                  <TruncatedText
                    as="span"
                    text={r.last_path}
                    className="truncate font-mono text-xs text-muted-foreground"
                  />
                </li>
              ))}
            </ul>
          )}
        </div>

        <SettingsFormAlerts
          alerts={[
            update.isError && { key: 'update', message: update.error.message },
          ]}
        />

        <div className="flex flex-wrap items-center gap-3">
          <Button
            onClick={() => save(mode)}
            disabled={pinned || mode === status.mode || update.isPending}
          >
            {update.isPending ? t('dockerGuard.saving') : t('dockerGuard.save')}
          </Button>
          <Link
            to="/settings/audit-log"
            className="text-sm underline underline-offset-4"
          >
            {t('dockerGuard.viewAudit')}
          </Link>
        </div>
      </div>
    </SettingsSection>
  )
}
