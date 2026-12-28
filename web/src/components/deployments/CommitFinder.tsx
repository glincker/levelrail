import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { useDeployFind, type DeployFindEntry } from '@/queries/deploySearch'
import { LazyPromoteAppDialog } from '../LazyPromoteAppDialog'

// Answers "where is this commit live" without opening each app.
export function CommitFinder() {
  const t = useUntypedNamespaceT('commitFinder')
  const [text, setText] = useState('')
  const [ref, setRef] = useState('')
  const [promoting, setPromoting] = useState<DeployFindEntry | null>(null)
  const find = useDeployFind(ref)

  return (
    <section aria-label={t('title')} className="space-y-2">
      <form
        className="flex flex-wrap items-center gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          setRef(text.trim())
        }}
      >
        <h2 className="text-sm font-medium">{t('title')}</h2>
        <Input
          aria-label={t('label')}
          placeholder={t('placeholder')}
          value={text}
          className="max-w-xs"
          onChange={(e) => {
            setText(e.target.value)
          }}
        />
        <Button type="submit" size="sm" variant="outline">
          {t('search')}
        </Button>
      </form>
      <div aria-live="polite" className="text-sm">
        {ref === '' ? null : find.isPending ? (
          <p className="text-muted-foreground">{t('searching')}</p>
        ) : find.isError ? (
          <p className="text-destructive">{t('error')}</p>
        ) : find.data.entries.length === 0 ? (
          <p className="text-muted-foreground">{t('none')}</p>
        ) : (
          <>
            <p className="font-medium">{find.data.summary}</p>
            <ul className="mt-1 divide-y rounded-lg border">
              {find.data.entries.map((entry) => (
                <li
                  key={entry.app}
                  className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2"
                >
                  <Link
                    to="/apps/$name"
                    params={{ name: entry.app }}
                    className="font-medium underline-offset-4 hover:underline"
                  >
                    {entry.app}
                  </Link>
                  <span className="text-muted-foreground">
                    {entry.environment || t('noEnvironment')}
                  </span>
                  <span>{t(`state.${entry.state}`)}</span>
                  {entry.live?.commit_sha ? (
                    <span className="font-mono text-xs text-muted-foreground">
                      {t('liveNow', {
                        sha: entry.live.commit_sha.slice(0, 7),
                      })}
                    </span>
                  ) : null}
                  {entry.promote_to.length > 0 ? (
                    <Button
                      size="sm"
                      variant="outline"
                      className="ml-auto"
                      onClick={() => {
                        setPromoting(entry)
                      }}
                    >
                      {t('promote', { env: entry.promote_to[0]?.environment })}
                    </Button>
                  ) : null}
                </li>
              ))}
            </ul>
          </>
        )}
      </div>
      {promoting ? (
        <LazyPromoteAppDialog
          appName={promoting.app}
          projectId={promoting.project_id}
          control={{
            open: true,
            onOpenChange: (open) => {
              if (!open) setPromoting(null)
            },
          }}
        />
      ) : null}
    </section>
  )
}

// ref: 59825046cf01
