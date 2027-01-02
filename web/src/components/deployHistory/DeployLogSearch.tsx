import { formatDateTime } from '@/lib/formatDate'
import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { SearchGlassIcon } from '@thesvg/ui-react'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { useDeployLogSearch } from '../../queries/deployLogSearch'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'

/** Finds text in the logs of an app's recent deploys. */
export function DeployLogSearch({ appName }: { appName: string }) {
  const t = useUntypedNamespaceT('deployLogSearch')
  const [text, setText] = useState('')
  const [query, setQuery] = useState('')
  const { data, error, isFetching } = useDeployLogSearch(appName, query)

  return (
    <div className="space-y-1.5">
      <form
        role="search"
        className="flex items-center gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          setQuery(text.trim())
        }}
      >
        <Input
          type="search"
          value={text}
          minLength={2}
          maxLength={200}
          aria-label={t('label')}
          placeholder={t('placeholder')}
          className="h-7 max-w-sm text-xs"
          onChange={(e) => {
            setText(e.target.value)
            if (e.target.value === '') setQuery('')
          }}
        />
        <Button type="submit" size="xs" variant="outline" disabled={isFetching}>
          {isFetching ? (
            <LevelrailLoader size="row" decorative />
          ) : (
            <SearchGlassIcon className="size-5" data-icon="inline-start" />
          )}
          {t('search')}
        </Button>
      </form>
      {error ? (
        <p role="alert" className="text-xs text-destructive">
          {t('loadError')}
        </p>
      ) : null}
      {data ? (
        <div className="space-y-1">
          <p role="status" className="text-xs text-muted-foreground">
            {data.matches.length === 0
              ? t('none', { count: data.searched })
              : t('found', { count: data.matches.length })}
            {data.truncated ? ` ${t('truncated')}` : null}
          </p>
          {data.matches.length > 0 ? (
            <ul className="max-h-64 space-y-0.5 overflow-auto">
              {data.matches.map((m) => (
                <li key={`${m.deploy_id}:${m.line}`} className="text-xs">
                  <Link
                    to="/apps/$name/deploys/$deployId/logs"
                    params={{ name: appName, deployId: m.deploy_id }}
                    className="text-primary underline-offset-2 hover:underline"
                  >
                    {formatDateTime(m.started_at)}
                  </Link>{' '}
                  <code className="font-mono break-all">{m.text}</code>
                </li>
              ))}
            </ul>
          ) : null}
        </div>
      ) : null}
    </div>
  )
}
