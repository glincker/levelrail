import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  ClipboardListGlassIcon,
  CopyGlassIcon,
} from '@thesvg/ui-react'
import { SettingsSection } from '../settingsKit/SettingsSection'
import { Button } from '@/components/ui/button'
import { useCopyToClipboard } from '@/hooks/useCopyToClipboard'
import { formatDateTime } from '@/lib/formatDate'
import { useControlPlaneRunbook } from './useControlPlaneRunbook'

// The runbook is built from this install's own state, so it loads on demand and shows as plain text.
export function ControlPlaneRunbookCard() {
  const { t } = useTranslation('controlPlaneRunbook')
  const { t: ts } = useTranslation('settingsSections')
  const [open, setOpen] = useState(false)
  const runbook = useControlPlaneRunbook(open)
  const { copied, copy } = useCopyToClipboard()

  return (
    <SettingsSection
      id="runbook"
      icon={<ClipboardListGlassIcon size="1.4em" aria-hidden="true" />}
      title={t('title')}
      description={t('description')}
      keywords={ts('controlPlaneBackupPage.sections.runbook.keywords')}
      persistentActions
      actions={
        <div className="flex gap-2">
          <Button
            type="button"
            size="sm"
            variant="outline"
            aria-expanded={open}
            onClick={() => {
              setOpen((v) => !v)
            }}
          >
            {open ? t('hide') : t('show')}
          </Button>
          {runbook.data ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => {
                copy(runbook.data.markdown)
              }}
            >
              {copied ? (
                <CheckGlassIcon className="size-5" aria-hidden="true" />
              ) : (
                <CopyGlassIcon className="size-5" aria-hidden="true" />
              )}
              {copied ? t('copied') : t('copy')}
            </Button>
          ) : null}
        </div>
      }
    >
      {open ? (
        <div className="space-y-2 p-4">
          {runbook.isPending ? (
            <p className="text-sm text-muted-foreground">{t('loading')}</p>
          ) : runbook.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {runbook.error.message}
            </p>
          ) : (
            <>
              <p className="text-xs text-muted-foreground">
                {t('generated', {
                  when: formatDateTime(runbook.data.generated_at),
                })}
              </p>
              <pre
                tabIndex={0}
                aria-label={t('title')}
                className="max-h-96 overflow-auto rounded-md bg-muted p-3 font-mono text-xs break-words whitespace-pre-wrap"
              >
                {runbook.data.markdown}
              </pre>
            </>
          )}
        </div>
      ) : null}
    </SettingsSection>
  )
}

// ref: a74408bc1238
