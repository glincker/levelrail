import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { ApiError } from '../../lib/apiError'
import { LoadError } from '../LoadError'
import { useFunctionPreviews } from '../../queries/functionPreviews'

// FunctionPreviews lists the pull request previews of one function.
export function FunctionPreviews({ name }: Readonly<{ name: string }>) {
  const t = useUntypedNamespaceT('functions')
  const { data, error, refetch } = useFunctionPreviews(name)
  if (!data && error) {
    if (error instanceof ApiError && [403, 501].includes(error.status)) {
      return null
    }
    return (
      <LoadError
        title={t('prPreviews.title')}
        error={error}
        onRetry={() => void refetch()}
      />
    )
  }
  if (!Array.isArray(data) || data.length === 0) return null

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('prPreviews.title')}</CardTitle>
      </CardHeader>
      <CardContent>
        <ul className="divide-y text-sm">
          {data.map((p) => (
            <li
              key={p.pr_number}
              className="flex flex-wrap items-center gap-2 py-2"
            >
              <span className="font-medium">#{p.pr_number}</span>
              <span className="text-muted-foreground">{p.branch}</span>
              <Badge variant="muted">{p.status}</Badge>
              {p.own_kv ? (
                <Badge variant="muted">{t('prPreviews.ownKv')}</Badge>
              ) : null}
              {p.url ? (
                <a
                  className="break-all text-primary underline-offset-4 hover:underline"
                  href={p.url}
                  target="_blank"
                  rel="noreferrer"
                >
                  {p.url}
                </a>
              ) : null}
            </li>
          ))}
        </ul>
      </CardContent>
    </Card>
  )
}

// ref: 36dc9e2cbaba
