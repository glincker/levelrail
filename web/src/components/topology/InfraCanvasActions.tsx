import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { appDetailQueryOptions } from '../../queries/apps'
import { ServiceActions } from '../ServiceActions'

// Reuses the group row stepper and restart so scale and restart behave the
// same on the canvas as on the app page, including the confirm dialog.
export function InfraCanvasActions({ appName }: { appName: string }) {
  const { t } = useTranslation('infraCanvas')
  const app = useQuery(appDetailQueryOptions(appName))
  if (!app.data) return null
  return (
    <section aria-label={t('panel.manage')} className="flex flex-col gap-1">
      <h2 className="text-xs font-medium uppercase text-muted-foreground">
        {t('panel.manage')}
      </h2>
      <ServiceActions svc={app.data} appName={appName} />
    </section>
  )
}

// ref: 10ef2b11b524
