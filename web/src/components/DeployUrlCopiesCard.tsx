import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { GlobeGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { SaveStatus, type SaveState } from '@/components/ui/save-status'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import {
  useDeployUrlCopies,
  useUpdateDeployUrlCopies,
  type DeployUrlCopies,
  type DeployUrlCopiesMode,
} from '../queries/deployUrlCopies'
import { SettingsSection } from './settingsKit/SettingsSection'
import { SettingsFormAlerts } from './SettingsCard'
import { PendingSection } from './settings/general/PendingSection'

export function DeployUrlCopiesCard() {
  const { data, isError } = useDeployUrlCopies()
  const { t } = useTranslation('settingsSections')
  if (!data) {
    return (
      <PendingSection
        id="deploy"
        icon={<GlobeGlassIcon size="1.4em" />}
        title={t('general.sections.deploy.title')}
        failed={isError}
      />
    )
  }
  return <DeployUrlCopiesForm settings={data} />
}

function DeployUrlCopiesForm({ settings }: { settings: DeployUrlCopies }) {
  const { t } = useTranslation(['settings', 'settingsSections'])
  const update = useUpdateDeployUrlCopies()
  const [confirmPublic, setConfirmPublic] = useState(false)

  const saveState: SaveState = update.isPending
    ? 'saving'
    : update.isError
      ? 'error'
      : update.isSuccess
        ? 'saved'
        : 'idle'

  function apply(next: DeployUrlCopiesMode | '') {
    update.mutate(next, {
      onSuccess: () => {
        setConfirmPublic(false)
        toast.add({ title: t('deployUrlCopies.saved'), type: 'success' })
      },
    })
  }

  function choose(next: DeployUrlCopiesMode) {
    if (next === settings.mode) return
    if (next === 'public') {
      setConfirmPublic(true)
      return
    }
    apply(next)
  }

  return (
    <SettingsSection
      id="deploy"
      icon={<GlobeGlassIcon size="1.4em" />}
      title={t('general.sections.deploy.title', { ns: 'settingsSections' })}
      info={t('deployUrlCopies.description')}
      summary={t(`deployUrlCopies.modes.${settings.mode}.label`)}
      modified={settings.source === 'stored'}
      keywords={t('general.sections.deploy.keywords', {
        ns: 'settingsSections',
      })}
      status={
        <>
          <SaveStatus state={saveState} />
          <Badge variant="outline">
            {t(`deployUrlCopies.source.${settings.source}`)}
          </Badge>
        </>
      }
    >
      <div className="@container space-y-4 px-4 py-3">
        <div
          role="radiogroup"
          aria-label={t('deployUrlCopies.modeLabel')}
          className="grid gap-1.5 @xl:grid-cols-3"
        >
          {settings.modes.map((m) => (
            <label
              key={m}
              className={cn(
                'flex cursor-pointer items-start gap-3 rounded-lg border px-3 py-2 text-sm',
                settings.mode === m
                  ? 'border-state-accent bg-state-selected'
                  : 'border-transparent bg-foreground/5 hover:bg-foreground/10',
              )}
            >
              <input
                type="radio"
                name="deploy-url-copies-mode"
                value={m}
                checked={settings.mode === m}
                disabled={update.isPending}
                onChange={() => choose(m)}
                className="mt-1"
              />
              <span className="space-y-0.5">
                <span className="block font-medium">
                  {t(`deployUrlCopies.modes.${m}.label`)}
                </span>
                <span className="block text-muted-foreground">
                  {t(`deployUrlCopies.modes.${m}.description`)}
                </span>
              </span>
            </label>
          ))}
        </div>

        <SettingsFormAlerts
          alerts={[
            update.isError && { key: 'update', message: update.error.message },
          ]}
        />

        {settings.source === 'stored' ? (
          <Button
            variant="outline"
            size="sm"
            onClick={() => apply('')}
            disabled={update.isPending}
          >
            {t('deployUrlCopies.reset', {
              mode: t(`deployUrlCopies.modes.${settings.default}.label`),
            })}
          </Button>
        ) : null}
      </div>
      <ConfirmDialog
        open={confirmPublic}
        onOpenChange={setConfirmPublic}
        title={t('deployUrlCopies.confirm.title')}
        description={t('deployUrlCopies.confirm.description')}
        confirmLabel={t('deployUrlCopies.confirm.confirm')}
        pendingLabel={t('deployUrlCopies.saving')}
        pending={update.isPending}
        error={update.error?.message ?? null}
        onConfirm={() => apply('public')}
      />
    </SettingsSection>
  )
}
