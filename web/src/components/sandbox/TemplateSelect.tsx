import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { cn } from '@/lib/utils'
import { SandboxBadge } from './SandboxBadge'
import type { TemplateChoice } from './useTemplateChoice'

const REASONS = new Set(['plan', 'restricted'])

/** Every template of the account; the ones it cannot start say why. */
export function TemplateSelect({
  choice,
  disabled = false,
  className,
}: {
  choice: TemplateChoice
  disabled?: boolean
  className?: string
}) {
  const t = useUntypedNamespaceT('instabox')
  const { templates, selected, choose, loading, error, retry } = choice
  if (error) {
    return (
      <div role="alert" className="flex flex-wrap items-center gap-2 text-sm">
        <span className="text-muted-foreground">{t('template.error')}</span>
        <Button type="button" size="sm" variant="outline" onClick={retry}>
          {t('retry')}
        </Button>
      </div>
    )
  }
  if (!loading && templates.length === 0) return null
  return (
    <Select
      value={selected?.template_id ?? null}
      onValueChange={(value) => {
        if (value) choose(value)
      }}
      disabled={disabled || loading}
      items={templates.map((x) => ({ value: x.template_id, label: x.id }))}
    >
      <SelectTrigger
        aria-label={t('template.label')}
        className={cn('max-w-full min-w-40', className)}
      >
        <SelectValue
          placeholder={loading ? t('loading') : t('template.none')}
        />
      </SelectTrigger>
      <SelectContent>
        {templates.map((x) => (
          <SelectItem
            key={x.template_id}
            value={x.template_id}
            disabled={!x.available}
          >
            <span className="max-w-72 min-w-0 whitespace-normal">
              <span className="flex flex-wrap items-center gap-2 font-medium">
                {x.id}
                {x.default ? (
                  <SandboxBadge kind="template" label={t('template.default')} />
                ) : null}
              </span>
              <span className="block text-xs text-pretty text-muted-foreground">
                {x.available
                  ? x.description
                  : t(
                      `template.reason.${REASONS.has(x.reason) ? x.reason : 'other'}`,
                    )}
              </span>
            </span>
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}

// ref: c9af6c634a21
