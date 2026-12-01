import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { Button } from '@/components/ui/button'
import { useTestCluster } from '../../queries/clusters'

export function ConnectedNextStep({
  name,
  onDismiss,
}: Readonly<{ name: string; onDismiss: () => void }>) {
  const { t } = useTranslation('clusters')
  const test = useTestCluster()
  const known = test.data?.class
  const status = test.isError
    ? t('status.error')
    : known
      ? t(`status.${known}`, { defaultValue: known })
      : null

  return (
    <section
      aria-label={t('connected.title', { name })}
      className="flex flex-wrap items-center gap-2 rounded-lg border border-border bg-card p-3 text-sm"
    >
      <p role="status" className="mr-auto font-medium">
        {t('connected.title', { name })}
        {status ? (
          <span className="ml-2 text-xs font-normal text-muted-foreground">
            {status}
          </span>
        ) : null}
      </p>
      <Button
        size="sm"
        render={<Link to="/clusters/$name" params={{ name }} />}
      >
        {t('connected.deploy')}
      </Button>
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={test.isPending}
        onClick={() => {
          test.mutate(name)
        }}
      >
        {test.isPending ? t('connected.checking') : t('connected.health')}
      </Button>
      <Button type="button" size="sm" variant="ghost" onClick={onDismiss}>
        {t('connected.dismiss')}
      </Button>
    </section>
  )
}
