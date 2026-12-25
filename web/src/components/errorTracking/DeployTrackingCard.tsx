import { useTranslation } from 'react-i18next'
import { useDeployTracking } from '../../queries/trackingServers'
import { ReleaseLine } from './ReleaseLine'

/** DeployTrackingCard shows what the attached servers know about one deploy, and nothing when none is attached. */
export function DeployTrackingCard({
  appName,
  deployId,
}: {
  appName: string
  deployId: string
}) {
  const { t } = useTranslation('errorTracking')
  const { data, error } = useDeployTracking(appName, deployId)
  const links = data?.links ?? []
  if (!error && links.length === 0) return null

  return (
    <section
      aria-label={t('title')}
      className="space-y-2 rounded-lg border border-border px-3 py-2"
    >
      <h3 className="text-sm font-semibold text-foreground">{t('title')}</h3>
      {error ? (
        <p className="text-sm break-words text-muted-foreground">
          {error.message}
        </p>
      ) : null}
      {links.map((link) => {
        const release = link.releases?.[0]
        return (
          <div key={link.id} className="space-y-1">
            <p className="text-sm text-foreground">{link.provider_name}</p>
            {release ? (
              <ReleaseLine link={link} release={release} />
            ) : (
              <p className="text-xs text-muted-foreground">
                {t('release.notRecorded')}
              </p>
            )}
          </div>
        )
      })}
    </section>
  )
}

// ref: 3dbe49fee36b
