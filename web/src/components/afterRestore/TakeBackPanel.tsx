import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { buttonVariants } from '@/components/ui/button'
import type { AfterRestoreItem } from '../../queries/afterRestore'

function search(item: AfterRestoreItem): Record<string, string> {
  const port = item.ports[0]
  return {
    deploy: '1',
    image: item.image,
    ...(item.app ? { name: item.app } : {}),
    ...(port ? { port: String(port) } : {}),
    ...(item.variable_names?.length
      ? { env: item.variable_names.join(',') }
      : {}),
    ...(item.server_id ? { node: item.server_id } : {}),
  }
}

/** Opens the normal new app form; nothing is created before the person submits it. */
export function TakeBackPanel({ item }: { item: AfterRestoreItem }) {
  const { t } = useTranslation('afterRestore')
  const names = item.variable_names ?? []

  return (
    <div className="space-y-2 rounded-md border p-3">
      <p>{t('takeBackNote')}</p>
      {names.length > 0 ? (
        <p className="break-all">
          {t('takeBackVariables')}
          {': '}
          <span className="font-mono text-xs">{names.join(', ')}</span>
        </p>
      ) : item.server_id ? (
        <p>{t('variablesUnknown')}</p>
      ) : null}
      {item.volumes.length > 0 ? (
        <div>
          <p>{t('takeBackVolumes')}</p>
          <ul className="font-mono text-xs break-all">
            {item.volumes.map((v) => (
              <li key={v.target}>{`${v.source}:${v.target}`}</li>
            ))}
          </ul>
        </div>
      ) : null}
      <Link
        to="/apps/new"
        search={search(item)}
        className={buttonVariants({ size: 'sm' })}
      >
        {t('openForm')}
      </Link>
    </div>
  )
}

// ref: 12da02e6ce38
