import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { SettingsCardSkeleton } from '@/components/settings/SettingsSkeletons'
import type security from '../../locales/en/security.json'
import {
  encryptionQueryOptions,
  type EncryptionRow,
  type EncryptionState,
} from '../../queries/securityEncryption'

type Text = (typeof security)['encryption']

const BADGE: Record<EncryptionState, 'success' | 'destructive' | 'warning'> = {
  encrypted: 'success',
  not_encrypted: 'destructive',
  unknown: 'warning',
}

// Server text newer than this build falls back to what the server sent.
function has<K extends 'sections' | 'reasons' | 'fixes' | 'items' | 'aspects'>(
  en: Text,
  table: K,
  key: string,
): key is keyof Text[K] & string {
  return Object.hasOwn(en[table], key)
}

export function EncryptionPanel() {
  const { t, i18n } = useTranslation('security')
  const { data, error, isPending, refetch } = useQuery(encryptionQueryOptions())
  if (isPending) return <SettingsCardSkeleton rows={4} rowVariant="line" />
  if (error) {
    return (
      <div className="space-y-2 text-sm">
        <p className="text-destructive">{t('encryption.loadError')}</p>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => void refetch()}
        >
          {t('page.retry')}
        </Button>
      </div>
    )
  }
  const en = (i18n.getResourceBundle('en', 'security') as { encryption: Text })
    .encryption

  const label = (row: EncryptionRow) => {
    const name = has(en, 'items', row.id)
      ? t(`encryption.items.${row.id}`)
      : (row.name ?? row.id)
    return row.aspect && has(en, 'aspects', row.aspect)
      ? `${name} (${t(`encryption.aspects.${row.aspect}`)})`
      : name
  }

  return (
    <div className="space-y-4">
      <p className="text-sm text-muted-foreground">
        {t('encryption.description')}
      </p>
      <div className="grid gap-4 lg:grid-cols-2">
        {data.sections.map((s) => (
          <Card key={s.id}>
            <CardHeader className="pb-2">
              <CardTitle className="text-base">
                {has(en, 'sections', s.id)
                  ? t(`encryption.sections.${s.id}`)
                  : s.id}
              </CardTitle>
            </CardHeader>
            <CardContent>
              {s.rows.length === 0 ? (
                <p className="text-sm text-muted-foreground">
                  {t('encryption.empty')}
                </p>
              ) : (
                <ul className="divide-y text-sm">
                  {s.rows.map((row) => (
                    <li
                      key={`${row.id}:${row.aspect ?? ''}`}
                      className="space-y-1 py-2"
                    >
                      <div className="flex flex-wrap items-center gap-2">
                        <Badge variant={BADGE[row.state]}>
                          {t(`encryption.states.${row.state}`)}
                        </Badge>
                        <span className="break-all font-medium">
                          {label(row)}
                        </span>
                        {row.expires_at ? (
                          <span className="text-xs text-muted-foreground">
                            {t('encryption.expires', {
                              date: new Date(row.expires_at).toLocaleDateString(
                                i18n.language,
                              ),
                            })}
                          </span>
                        ) : null}
                      </div>
                      <p className="text-muted-foreground">
                        {has(en, 'reasons', row.code)
                          ? t(`encryption.reasons.${row.code}`)
                          : row.reason}
                      </p>
                      {row.how_to ? (
                        <p>
                          {has(en, 'fixes', row.code)
                            ? t(`encryption.fixes.${row.code}`)
                            : row.how_to}{' '}
                          {row.link ? (
                            <a className="underline" href={row.link}>
                              {t('encryption.open')}
                            </a>
                          ) : null}
                        </p>
                      ) : null}
                    </li>
                  ))}
                </ul>
              )}
              {s.total > s.rows.length ? (
                <p className="pt-2 text-xs text-muted-foreground">
                  {t('encryption.more', { count: s.total - s.rows.length })}
                </p>
              ) : null}
            </CardContent>
          </Card>
        ))}
      </div>
    </div>
  )
}

// ref: 6c625fb07004
