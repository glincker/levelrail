import { useTranslation } from 'react-i18next'
import { UploadGlassIcon } from '@thesvg/ui-react'
import { ModalShell } from '@/components/ui/modal-shell'
import {
  EmptyWireframe,
  LayoutTile,
  TemplatePicker,
  Wireframe,
} from '@/components/dashboards/TemplatePicker'
import type { DashboardDoc } from '@/types/dashboards'

/** The "+" picker: a blank board, a ready-made layout, or an imported file. */
export function NewDashboardDialog({
  open,
  busy,
  emptyName,
  copyDoc,
  onOpenChange,
  onCreate,
  onImport,
}: {
  open: boolean
  busy: boolean
  emptyName: string
  /** Offered when opened from a built-in view that can be copied as is. */
  copyDoc?: DashboardDoc
  onOpenChange: (open: boolean) => void
  onCreate: (doc: DashboardDoc) => void
  onImport: () => void
}) {
  const { t } = useTranslation(['dashboard', 'dashboards'])
  return (
    <ModalShell
      open={open}
      onOpenChange={onOpenChange}
      size="xl"
      title={t('tabs.addTitle')}
      subtitle={t('tabs.addDescription')}
    >
      <TemplatePicker
        busy={busy}
        onPick={onCreate}
        before={
          <>
            <LayoutTile
              name={t('tabs.empty')}
              description={t('tabs.emptyHint')}
              preview={<EmptyWireframe />}
              disabled={busy}
              onClick={() => {
                onCreate({ version: 1, name: emptyName, widgets: [] })
              }}
            />
            {copyDoc ? (
              <LayoutTile
                name={t('dashboards:template.copyView')}
                description={copyDoc.name}
                preview={<Wireframe doc={copyDoc} name={copyDoc.name} />}
                disabled={busy}
                onClick={() => {
                  onCreate(copyDoc)
                }}
              />
            ) : null}
          </>
        }
        after={
          <LayoutTile
            name={t('manage.import')}
            description={t('manage.importHint')}
            preview={
              <EmptyWireframe>
                <UploadGlassIcon size="1.4em" aria-hidden="true" />
              </EmptyWireframe>
            }
            disabled={busy}
            onClick={onImport}
          />
        }
      />
    </ModalShell>
  )
}
