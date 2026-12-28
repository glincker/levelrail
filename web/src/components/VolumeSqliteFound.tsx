import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ApiErrorAlert } from '@/components/ApiErrorAlert'
import { Button } from '@/components/ui/button'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from '../queries/useApiMutation'

interface Scan {
  files: { path: string }[]
  sqlite_path?: string
  scheduled: boolean
  truncated?: boolean
}

/** VolumeSqliteFound scans on request: the scan starts helper containers. */
export function VolumeSqliteFound({
  appName,
  volumeName,
}: {
  appName: string
  volumeName: string
}) {
  const { t } = useTranslation('volumeSqlite')
  const [scan, setScan] = useState<Scan | null>(null)
  const url = `/api/v1/apps/${encodeURIComponent(appName)}/volumes/${encodeURIComponent(volumeName)}/sqlite`
  const find = useApiMutation({
    fn: () => apiRequest<Scan>(url, { fallbackMessage: t('failed') }),
    invalidate: [],
    onSuccess: setScan,
  })
  const use = useApiMutation({
    fn: (path: string) =>
      apiRequest(url, {
        fallbackMessage: t('failed'),
        method: 'POST',
        body: { path },
      }),
    onSuccess: () => {
      find.mutate()
    },
    invalidate: [['apps', appName, 'volumes', volumeName, 'backup-schedule']],
  })
  return (
    <div className="space-y-2 text-sm">
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={find.isPending}
        onClick={() => {
          find.mutate()
        }}
      >
        {find.isPending ? t('scanning') : t('scan')}
      </Button>
      {scan && scan.files.length === 0 ? (
        <p className="text-muted-foreground">{t('none')}</p>
      ) : null}
      {scan?.files.map((f) => (
        <div
          key={f.path}
          className="space-y-1 rounded-lg border border-border p-3"
        >
          {f.path === scan.sqlite_path ? (
            <p>{t('safe', { path: f.path })}</p>
          ) : (
            <>
              <p>{t('unsafe', { path: f.path })}</p>
              {scan.scheduled ? (
                <Button
                  type="button"
                  size="sm"
                  disabled={use.isPending}
                  onClick={() => {
                    use.mutate(f.path)
                  }}
                >
                  {t('use')}
                </Button>
              ) : (
                <p className="text-muted-foreground">{t('needSchedule')}</p>
              )}
            </>
          )}
        </div>
      ))}
      {scan?.truncated ? (
        <p className="text-muted-foreground">{t('truncated')}</p>
      ) : null}
      {find.error ? <ApiErrorAlert error={find.error} /> : null}
      {use.error ? <ApiErrorAlert error={use.error} /> : null}
    </div>
  )
}

// ref: 762ae3aa4e96
