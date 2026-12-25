import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { useAppLogFiles, useAppLogFileTail } from '../../queries/appLogFiles'

export default function AppLogFiles({ appName }: { appName: string }) {
  const { t } = useTranslation('observability')
  const list = useAppLogFiles(appName)
  const [typed, setTyped] = useState('')
  const [path, setPath] = useState('')
  const [follow, setFollow] = useState(false)
  const tail = useAppLogFileTail(appName, path, follow)

  const open = (next: string) => {
    setTyped(next)
    setPath(next)
  }

  return (
    <div className="flex h-full flex-col gap-3">
      <p className="text-sm text-muted-foreground">{t('logFiles.explain')}</p>
      <form
        className="flex flex-wrap items-center gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          const next = typed.trim()
          if (next === path && next !== '') void tail.refetch()
          else setPath(next)
        }}
      >
        <Input
          className="min-w-0 flex-1 font-mono"
          aria-label={t('logFiles.pathLabel')}
          placeholder="/var/www/html/storage/logs/laravel.log"
          value={typed}
          onChange={(e) => {
            setTyped(e.target.value)
          }}
        />
        <Button type="submit" size="sm" disabled={typed.trim() === ''}>
          {t('logFiles.show')}
        </Button>
        <Button
          type="button"
          size="sm"
          variant={follow ? 'default' : 'outline'}
          aria-pressed={follow}
          disabled={path === ''}
          onClick={() => {
            setFollow((v) => !v)
          }}
        >
          {t('logFiles.follow')}
        </Button>
      </form>

      {list.isLoading ? <ListSkeleton /> : null}
      {list.error ? (
        <Alert variant="destructive">
          <AlertDescription>{list.error.message}</AlertDescription>
        </Alert>
      ) : null}
      {list.data && list.data.files.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {list.data.searchable ? t('logFiles.none') : t('logFiles.noFind')}
        </p>
      ) : null}
      {list.data && list.data.files.length > 0 ? (
        <ul className="flex max-h-40 flex-col gap-1 overflow-y-auto">
          {list.data.files.map((f) => (
            <li key={f.path}>
              <Button
                variant={f.path === path ? 'secondary' : 'ghost'}
                size="sm"
                className="h-auto w-full justify-start text-left font-mono break-all whitespace-normal"
                onClick={() => {
                  open(f.path)
                }}
              >
                {f.path}
              </Button>
            </li>
          ))}
        </ul>
      ) : null}

      {tail.error ? (
        <Alert variant="destructive">
          <AlertDescription>{tail.error.message}</AlertDescription>
        </Alert>
      ) : null}
      {tail.data ? (
        <>
          {tail.data.truncated ? (
            <p className="text-xs text-muted-foreground">
              {t('logFiles.truncated')}
            </p>
          ) : null}
          <pre
            tabIndex={0}
            aria-label={tail.data.path}
            className="min-h-48 flex-1 overflow-auto rounded-lg border bg-muted/30 p-3 font-mono text-xs whitespace-pre-wrap break-all"
          >
            {tail.data.lines.length > 0
              ? tail.data.lines.join('\n')
              : t('logFiles.empty')}
          </pre>
        </>
      ) : null}
    </div>
  )
}

// ref: 41eed0932cb0
