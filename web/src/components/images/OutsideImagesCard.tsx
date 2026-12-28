import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { useAbilities } from '@/hooks/useAbilities'
import { ApiError } from '../../lib/apiError'
import { formatSize } from '../../lib/format'
import {
  useCheckUpstream,
  useKeptImages,
  useUpstreamImages,
} from '../../queries/imageKeep'

const KeepImageDialog = lazy(() => import('./KeepImageDialog'))
const RemoveKeptImageDialog = lazy(() => import('./RemoveKeptImageDialog'))

const PAGE = 50

/** Every image from an outside registry, whether it still exists there and whether a copy is kept. */
export default function OutsideImagesCard() {
  const { t } = useTranslation('imageKeep')
  const { t: td } = useTranslation('diskGaps')
  const { can } = useAbilities()
  const canKeep = can('write:sensitive')
  const upstream = useUpstreamImages()
  const kept = useKeptImages()
  const check = useCheckUpstream()
  const [keeping, setKeeping] = useState<string[] | null>(null)
  const [removing, setRemoving] = useState<string | null>(null)
  const [limit, setLimit] = useState(PAGE)
  const [filter, setFilter] = useState('')
  const [state, setState] = useState('')
  const [picked, setPicked] = useState<ReadonlySet<string>>(new Set())

  const report = upstream.data
  const images = report?.images ?? []
  const copies = kept.data ?? []
  const unkept = images.filter((i) => i.state === 'gone' && !i.kept_id)
  const needle = filter.trim().toLowerCase()
  const matched = images.filter(
    (i) =>
      (state === '' || i.state === state) &&
      `${i.app} ${i.image} ${i.source}`.toLowerCase().includes(needle),
  )
  // Only rows the filter shows are acted on.
  const selected = matched.filter((i) => !i.kept_id && picked.has(i.app))

  if (upstream.isError) {
    // 501 means this server keeps no image copies and 403 that the caller may not see them.
    const status =
      upstream.error instanceof ApiError ? upstream.error.status : 0
    return status === 501 || status === 403 ? null : (
      <div role="alert" className="flex flex-wrap items-center gap-3 text-sm">
        <span className="text-destructive wrap-anywhere">
          {td('outsideLoadFailed', { message: upstream.error.message })}
        </span>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => {
            void upstream.refetch()
          }}
        >
          {td('retry')}
        </Button>
      </div>
    )
  }
  if (images.length === 0 && copies.length === 0) {
    return null
  }

  return (
    <section
      className="space-y-3 rounded-lg border p-4"
      aria-label={t('title')}
    >
      <div className="flex flex-wrap items-center gap-2">
        <h2 className="text-sm font-medium">{t('title')}</h2>
        <div className="ml-auto flex gap-2">
          {can('write') ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={check.isPending}
              onClick={() => {
                check.mutate()
              }}
            >
              {check.isPending ? t('checking') : t('checkNow')}
            </Button>
          ) : null}
          {canKeep && unkept.length > 0 ? (
            <Button
              type="button"
              size="sm"
              onClick={() => {
                setKeeping(unkept.map((i) => i.app))
              }}
            >
              {t('keep')}
            </Button>
          ) : null}
        </div>
      </div>
      {report && report.gone > 0 ? (
        <p role="status" className="text-sm text-destructive">
          {t('goneSummary', { gone: report.gone, total: report.total })}
        </p>
      ) : (
        <p className="text-xs text-muted-foreground">{t('description')}</p>
      )}
      {check.data && check.data.skipped > 0 ? (
        <p className="text-xs text-muted-foreground">
          {t('skipped', { count: check.data.skipped })}
        </p>
      ) : null}
      {check.error ? (
        <p role="alert" className="text-sm text-destructive">
          {check.error.message}
        </p>
      ) : null}

      <div className="flex flex-wrap items-center gap-2">
        <Input
          type="search"
          value={filter}
          onChange={(e) => {
            setFilter(e.target.value)
          }}
          placeholder={t('filterLabel')}
          aria-label={t('filterLabel')}
          className="h-8 w-full sm:w-64"
        />
        <select
          value={state}
          onChange={(e) => {
            setState(e.target.value)
          }}
          aria-label={t('columns.state')}
          className="h-8 rounded-md border border-input bg-background px-2 text-sm"
        >
          <option value="">{t('allStates')}</option>
          {[...new Set(images.map((i) => i.state))].map((s) => (
            <option key={s} value={s}>
              {t(`state.${s}`)}
            </option>
          ))}
        </select>
        {canKeep && selected.length > 0 ? (
          <Button
            type="button"
            size="sm"
            onClick={() => {
              setKeeping(selected.map((i) => i.app))
            }}
          >
            {t('keepSelected', { count: selected.length })}
          </Button>
        ) : null}
      </div>
      {images.length > 0 && matched.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('noMatch')}</p>
      ) : null}

      <div className="overflow-x-auto">
        <table className="w-full table-fixed text-left text-sm">
          <thead className="text-xs text-muted-foreground">
            <tr>
              <th scope="col">{t('columns.app')}</th>
              <th scope="col">{t('columns.image')}</th>
              <th scope="col">{t('columns.source')}</th>
              <th scope="col">{t('columns.state')}</th>
              <th scope="col">{t('columns.copy')}</th>
            </tr>
          </thead>
          <tbody className="divide-y">
            {matched.slice(0, limit).map((i) => (
              <tr key={i.app}>
                <td className="py-1.5 pr-2">
                  <span className="flex items-center gap-2">
                    {canKeep && !i.kept_id ? (
                      <input
                        type="checkbox"
                        className="size-4 shrink-0 accent-primary"
                        aria-label={t('select', { app: i.app })}
                        checked={picked.has(i.app)}
                        onChange={(e) => {
                          const next = new Set(picked)
                          if (e.target.checked) next.add(i.app)
                          else next.delete(i.app)
                          setPicked(next)
                        }}
                      />
                    ) : null}
                    <TruncatedText text={i.app} />
                  </span>
                </td>
                <td className="pr-2 font-mono text-xs">
                  <TruncatedText text={i.image} />
                </td>
                <td className="pr-2">
                  <TruncatedText text={i.source} />
                </td>
                <td className="pr-2">
                  <Badge variant={i.state === 'gone' ? 'destructive' : 'muted'}>
                    {t(`state.${i.state}`)}
                  </Badge>
                </td>
                <td>
                  {i.kept_id ? (
                    <Badge variant="info">{t('kept')}</Badge>
                  ) : canKeep ? (
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      aria-label={t('keepFor', { app: i.app })}
                      onClick={() => {
                        setKeeping([i.app])
                      }}
                    >
                      {t('keep')}
                    </Button>
                  ) : null}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {matched.length > limit ? (
        <Button
          type="button"
          variant="ghost"
          size="sm"
          onClick={() => {
            setLimit(limit + PAGE)
          }}
        >
          {t('more', { count: matched.length - limit })}
        </Button>
      ) : null}

      {copies.length > 0 ? (
        <div className="space-y-1">
          <h3 className="text-xs font-medium">{t('copies')}</h3>
          <ul className="divide-y rounded-md border">
            {copies.map((k) => (
              <li key={k.id} className="flex items-center gap-3 px-3 py-1.5">
                <TruncatedText
                  text={k.copy_ref}
                  className="flex-1 font-mono text-xs"
                />
                <span className="text-xs text-muted-foreground">
                  {formatSize(k.size_bytes)}
                </span>
                {canKeep ? (
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    onClick={() => {
                      setRemoving(k.id)
                    }}
                  >
                    {t('remove.confirm')}
                  </Button>
                ) : null}
              </li>
            ))}
          </ul>
        </div>
      ) : null}

      <Suspense fallback={null}>
        {keeping ? (
          <KeepImageDialog
            apps={keeping}
            onClose={() => {
              setKeeping(null)
            }}
          />
        ) : null}
        {removing ? (
          <RemoveKeptImageDialog
            id={removing}
            onClose={() => {
              setRemoving(null)
            }}
          />
        ) : null}
      </Suspense>
    </section>
  )
}

// ref: 620bfe6aadd5
