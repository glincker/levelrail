import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { SettingRows } from '@/components/ui/setting-row'
import { useRuntimeSettings } from '../../queries/runtimeSettings'
import { RuntimeSettingRow } from '../settings/RuntimeSettingRow'

export interface RuntimeSettingsDialogProps {
  title: string
  settingKeys: readonly string[]
  onClose: () => void
}

/** Edits a few runtime settings in place, so a page that shows a limit can also change it. */
export default function RuntimeSettingsDialog({
  title,
  settingKeys,
  onClose,
}: RuntimeSettingsDialogProps) {
  const { t } = useTranslation('inlineSettings')
  const { data, error, refetch } = useRuntimeSettings(settingKeys)
  const rows = settingKeys.flatMap(
    (key) => data?.settings.find((s) => s.key === key) ?? [],
  )
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      title={title}
      size="lg"
      focusBody
    >
      {error && !data ? (
        <Alert variant="destructive">
          <AlertDescription className="flex flex-wrap items-center gap-3">
            {error.message}
            <Button size="sm" variant="outline" onClick={() => void refetch()}>
              {t('dialog.retry')}
            </Button>
          </AlertDescription>
        </Alert>
      ) : null}
      {!data && !error ? <ListSkeleton rows={settingKeys.length} /> : null}
      <SettingRows>
        {rows.map((setting) => (
          <RuntimeSettingRow
            key={setting.key}
            setting={setting}
            canEdit
            plain
          />
        ))}
      </SettingRows>
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t('dialog.done')}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}

// ref: 9b447af43705
