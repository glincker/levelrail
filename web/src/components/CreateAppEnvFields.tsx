import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { XGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { FieldSectionLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { TruncatedText } from '@/components/ui/TruncatedText'
import {
  envRowError,
  missingEnvRows,
  type EnvHintRow,
} from '../lib/createAppFromGit'
import { parseEnvBlock, parseEnvReport } from '../lib/envParse'
import { looksSensitive, newRowId } from '../lib/envRows'
import { useSecretsOff } from '../hooks/useSecretsOff'

function customRow(name = '', value = ''): EnvHintRow {
  return {
    id: newRowId(),
    name,
    value,
    secret: looksSensitive(name),
    custom: true,
  }
}

// Pasted lines update a row of the same name and append the rest.
function withPasted(rows: EnvHintRow[], text: string): EnvHintRow[] {
  const next = [...rows]
  for (const { key, value } of parseEnvBlock(text)) {
    const at = next.findIndex((r) => r.name.trim() === key)
    const row = next[at]
    if (row) next[at] = { ...row, value }
    else next.push(customRow(key, value))
  }
  return next
}

// Values live only in the parent's memory state, never in a form draft.
export function CreateAppEnvFields({
  rows,
  onRowsChange,
  disabled = false,
  help,
}: {
  rows: EnvHintRow[]
  onRowsChange: (rows: EnvHintRow[]) => void
  disabled?: boolean
  help?: string
}) {
  const { t } = useTranslation('appSetup')
  const pasteId = useId()
  const [pasting, setPasting] = useState(false)
  const [text, setText] = useState('')
  const secretsOff = useSecretsOff()
  const missing = missingEnvRows(rows)
  const { skipped } = parseEnvReport(text)

  const patch = (index: number, change: Partial<EnvHintRow>) => {
    onRowsChange(rows.map((r, i) => (i === index ? { ...r, ...change } : r)))
  }
  const closePaste = () => {
    setPasting(false)
    setText('')
  }

  return (
    <div className="space-y-3">
      <FieldSectionLabel>{t('envHints.title')}</FieldSectionLabel>
      <p className="text-muted-foreground text-xs">
        {help ?? t('envRows.help')}
      </p>
      {rows.map((row, i) => {
        const label = row.name.trim() || t('envRows.unnamed', { row: i + 1 })
        const error = envRowError(rows, i)
        return (
          <div key={row.id ?? row.name} className="space-y-1">
            <div className="flex flex-wrap items-center gap-2">
              {row.custom ? (
                <Input
                  aria-label={t('envRows.nameLabel', { row: i + 1 })}
                  aria-invalid={error !== null}
                  placeholder="API_KEY" // i18n-ignore
                  className="min-w-32 flex-1 font-mono"
                  autoComplete="off"
                  spellCheck={false}
                  disabled={disabled}
                  value={row.name}
                  onChange={(e) => {
                    const name = e.target.value
                    patch(i, {
                      name,
                      secret: row.secretTouched
                        ? row.secret
                        : looksSensitive(name),
                    })
                  }}
                />
              ) : (
                <TruncatedText
                  as="code"
                  text={row.name}
                  className="min-w-32 flex-1 font-mono text-xs"
                />
              )}
              <Input
                aria-label={t('envHints.valueLabel', { name: label })}
                type={row.secret ? 'password' : 'text'}
                className="min-w-40 flex-[2] font-mono"
                autoComplete="off"
                spellCheck={false}
                required={!row.custom}
                disabled={disabled}
                value={row.value}
                onChange={(e) => {
                  patch(i, { value: e.target.value })
                }}
              />
              <label className="flex items-center gap-1.5 text-xs text-muted-foreground">
                <Switch
                  aria-label={t('envRows.secretLabel', { name: label })}
                  checked={row.secret}
                  disabled={disabled}
                  onCheckedChange={(secret) => {
                    patch(i, { secret, secretTouched: true })
                  }}
                />
                <span aria-hidden="true">{t('envRows.secret')}</span>
              </label>
              {row.custom ? (
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  aria-label={t('envRows.remove', { name: label })}
                  disabled={disabled}
                  onClick={() => {
                    onRowsChange(rows.filter((_, j) => j !== i))
                  }}
                >
                  <XGlassIcon size="1.4em" aria-hidden="true" />
                </Button>
              ) : null}
            </div>
            {error ? (
              <p className="text-destructive text-xs" role="alert">
                {t(`envRows.${error}`)}
              </p>
            ) : null}
          </div>
        )
      })}
      {pasting ? (
        <div className="space-y-2">
          <label htmlFor={pasteId} className="text-xs font-medium">
            {t('envRows.pasteLabel')}
          </label>
          <Textarea
            id={pasteId}
            rows={4}
            className="font-mono"
            autoFocus
            spellCheck={false}
            autoComplete="off"
            value={text}
            onChange={(e) => {
              setText(e.target.value)
            }}
          />
          {skipped.length > 0 ? (
            <p className="text-destructive text-xs" role="status">
              {t('envRows.skipped', {
                count: skipped.length,
                lines: skipped.join(', '),
              })}
            </p>
          ) : null}
          <div className="flex gap-2">
            <Button
              type="button"
              size="sm"
              disabled={parseEnvBlock(text).length === 0}
              onClick={() => {
                onRowsChange(withPasted(rows, text))
                closePaste()
              }}
            >
              {t('envRows.pasteAdd')}
            </Button>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={closePaste}
            >
              {t('envRows.cancel')}
            </Button>
          </div>
        </div>
      ) : null}
      <div className="flex flex-wrap gap-2">
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={disabled}
          onClick={() => {
            onRowsChange([...rows, customRow()])
          }}
        >
          {t('envRows.add')}
        </Button>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          aria-expanded={pasting}
          disabled={disabled}
          onClick={() => {
            setPasting((v) => !v)
          }}
        >
          {t('envRows.paste')}
        </Button>
      </div>
      {secretsOff && rows.some((r) => r.secret) ? (
        <p className="text-destructive text-xs" role="status">
          {t('envRows.secretsOff')}
        </p>
      ) : null}
      {missing.length > 0 ? (
        <p className="text-destructive text-xs" role="status">
          {t('envHints.missing', { count: missing.length })}
        </p>
      ) : null}
    </div>
  )
}

// ref: e859feef54e7
