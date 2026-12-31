import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Input } from '@/components/ui/input'
import type { ImportService } from '../queries/imports'

/**
 * One service's discovered env variables with required and secret
 * indicators and an inline value input. Secret-looking defaults are never
 * sent by the server, so a secret row always starts empty.
 */
export function ImportEnvTable({
  service,
  values,
  onChange,
}: {
  service: ImportService
  values: Record<string, string>
  onChange: (key: string, value: string) => void
}) {
  const { t: tc } = useTranslation('common')
  const env = service.env ?? []
  if (env.length === 0) return null
  return (
    <div className="overflow-x-auto">
      <table
        aria-label={tc('a11y.tables.importEnv')}
        className="w-full text-sm"
      >
        <thead>
          <tr className="text-left text-xs text-muted-foreground">
            <th className="py-1 pr-2 font-medium">
              {tc('importEnv.variable')}
            </th>
            <th className="py-1 pr-2 font-medium">{tc('importEnv.value')}</th>
          </tr>
        </thead>
        <tbody>
          {env.map((e) => (
            <tr key={e.key} className="align-top">
              <td className="py-1 pr-2">
                <div className="font-mono text-xs">{e.key}</div>
                <div className="mt-0.5 flex gap-1">
                  {e.required ? (
                    <Badge variant="destructive">
                      {tc('importEnv.required')}
                    </Badge>
                  ) : null}
                  {e.secret ? (
                    <Badge variant="warning">{tc('importEnv.secret')}</Badge>
                  ) : null}
                  {!e.required && e.has_default ? (
                    <Badge variant="muted">{tc('importEnv.hasDefault')}</Badge>
                  ) : null}
                </div>
              </td>
              <td className="py-1">
                <Input
                  type={e.secret ? 'password' : 'text'}
                  autoComplete="off"
                  aria-label={tc('importEnv.valueFor', { key: e.key })}
                  value={values[e.key] ?? ''}
                  placeholder={
                    e.value ??
                    (e.has_default ? tc('importEnv.defaultPlaceholder') : '')
                  }
                  onChange={(ev) => {
                    onChange(e.key, ev.target.value)
                  }}
                />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
