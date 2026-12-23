import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import type { ConnectFramework } from '@/lib/connectSnippets'
import { ConnectIcon } from './connectIcons'

const GROUPS: {
  id: 'frameworks' | 'languages' | 'config'
  items: ConnectFramework[]
}[] = [
  {
    id: 'frameworks',
    items: [
      'springYaml',
      'springProperties',
      'django',
      'rails',
      'prisma',
      'drizzle',
      'sqlalchemy',
    ],
  },
  { id: 'languages', items: ['node', 'python', 'go', 'dotnet', 'jdbc'] },
  { id: 'config', items: ['url', 'env', 'compose', 'cli'] },
]

/** One radio group across the categories, so arrow keys walk every choice. */
export function StackPicker({
  available,
  value,
  onChange,
}: Readonly<{
  available: ConnectFramework[]
  value: ConnectFramework
  onChange: (id: ConnectFramework) => void
}>) {
  const { t } = useTranslation('databases')
  const name = useId()
  return (
    <div
      role="radiogroup"
      aria-label={t('connect.stackLabel')}
      className="space-y-1.5"
    >
      {GROUPS.map((group) => {
        const items = group.items.filter((id) => available.includes(id))
        if (!items.length) return null
        return (
          <div
            key={group.id}
            className="flex flex-col gap-1 sm:flex-row sm:items-start sm:gap-2"
          >
            <span className="shrink-0 text-xs text-muted-foreground uppercase sm:w-24 sm:pt-2">
              {t(`connect.group.${group.id}`)}
            </span>
            <div className="flex min-w-0 flex-wrap gap-1">
              {items.map((id) => (
                <label
                  key={id}
                  className="flex h-8 cursor-pointer items-center gap-1.5 rounded-md border border-border px-2 text-sm text-muted-foreground hover:text-foreground has-checked:border-state-accent has-checked:bg-state-selected has-checked:text-foreground has-focus-visible:outline-2 has-focus-visible:outline-offset-1 has-focus-visible:outline-ring"
                >
                  <input
                    type="radio"
                    name={name}
                    value={id}
                    checked={value === id}
                    onChange={() => {
                      onChange(id)
                    }}
                    className="sr-only"
                  />
                  <ConnectIcon id={id} />
                  {t(`connect.tab.${id}`)}
                </label>
              ))}
            </div>
          </div>
        )
      })}
    </div>
  )
}

// ref: ecd0656b360d
