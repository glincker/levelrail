import { useTranslation } from 'react-i18next'
import { XGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import EnvPaste from './EnvPaste'

/** Variables the repository never declared, added by the operator. */
export default function CustomEnvList({
  declared,
  env,
  onChange,
}: {
  declared: ReadonlySet<string>
  env: Record<string, string>
  onChange: (env: Record<string, string>) => void
}) {
  const { t } = useTranslation('newApp')
  const custom = Object.keys(env).filter((k) => !declared.has(k))

  return (
    <div className="space-y-2">
      {custom.length > 0 ? (
        <ul className="flex flex-wrap gap-2" aria-label={t('envPaste.added')}>
          {custom.map((key) => (
            <li
              key={key}
              className="flex min-w-0 items-center gap-1 rounded-md border border-border py-0.5 pr-0.5 pl-2"
            >
              <code className="font-mono text-xs break-all">{key}</code>
              <Button
                type="button"
                size="icon-xs"
                variant="ghost"
                aria-label={t('envPaste.remove', { key })}
                onClick={() => {
                  onChange(
                    Object.fromEntries(
                      Object.entries(env).filter(([k]) => k !== key),
                    ),
                  )
                }}
              >
                <XGlassIcon size="1.4em" aria-hidden="true" />
              </Button>
            </li>
          ))}
        </ul>
      ) : null}
      <EnvPaste
        onAdd={(entries) => {
          onChange({
            ...env,
            ...Object.fromEntries(entries.map((e) => [e.key, e.value])),
          })
        }}
      />
    </div>
  )
}

// ref: 8d59d5680455
