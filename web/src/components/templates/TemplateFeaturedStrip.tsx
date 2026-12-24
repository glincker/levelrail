import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ChevronDownGlassIcon, RocketGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { formatBytes } from '../../lib/format'
import { STARTER_STACKS } from '../../lib/templateStacks'
import type { ServiceTemplateListItem } from '../../queries/serviceTemplates'
import { TemplateLogoTile } from '../TemplateLogoTile'

// Remembered per strip so a hidden band stays hidden on the next visit.
function storageKey(id: string): string {
  return `templates.strip.${id}.hidden`
}

function readOpen(id: string): boolean {
  try {
    return window.localStorage.getItem(storageKey(id)) !== '1'
  } catch {
    return true
  }
}

/** TemplateFeaturedStrip is the collapsible hero band of starter kits above the catalog. */
export function TemplateFeaturedStrip({
  templates,
  onSelect,
  onDeployNow,
  deployingId,
  heading,
  id = 'template-featured',
}: {
  templates: ServiceTemplateListItem[]
  onSelect: (id: string) => void
  onDeployNow: (template: ServiceTemplateListItem) => void
  deployingId?: string
  /** Overrides the starter kit title, subtitle and toggle labels. */
  heading?: { title: string; subtitle: string; hide?: string; show?: string }
  id?: string
}) {
  const { t } = useTranslation('templates')
  const [open, setOpen] = useState(() => readOpen(id))
  const toggle = () => {
    setOpen(!open)
    try {
      window.localStorage.setItem(storageKey(id), open ? '1' : '0')
    } catch {
      // Storage can be blocked; the choice then lasts for this visit only.
    }
  }
  if (templates.length === 0) return null
  return (
    <section
      aria-labelledby={id}
      className="min-w-0 rounded-2xl border border-border bg-muted/40 p-3"
    >
      <div className="flex items-start justify-between gap-3">
        <div>
          <h2 id={id} className="text-base font-semibold text-foreground">
            {heading?.title ?? t('marketplace.featured.title')}
          </h2>
          <p className="text-sm text-foreground/70">
            {heading?.subtitle ?? t('marketplace.featured.subtitle')}
          </p>
        </div>
        <Button
          type="button"
          size="sm"
          variant="ghost"
          aria-expanded={open}
          aria-controls={`${id}-list`}
          onClick={toggle}
        >
          <ChevronDownGlassIcon
            size="1.4em"
            aria-hidden="true"
            className={cn('transition-transform', !open && '-rotate-90')}
          />
          {open
            ? (heading?.hide ?? t('marketplace.featured.hide'))
            : (heading?.show ?? t('marketplace.featured.show'))}
        </Button>
      </div>
      <ul
        id={`${id}-list`}
        hidden={!open}
        className="mt-3 flex snap-x gap-3 overflow-x-auto pb-1 [&[hidden]]:hidden"
      >
        {templates.map((template) => {
          const stack = STARTER_STACKS[template.id]
          const deploying = deployingId === template.id
          return (
            <li
              key={template.id}
              className="flex w-64 shrink-0 snap-start flex-col gap-2 rounded-xl border border-border bg-card p-3 transition-colors hover:bg-muted/50"
            >
              <Link
                to="/templates/$id"
                params={{ id: template.id }}
                className="flex items-center gap-3 rounded-md focus-visible:outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
              >
                <TemplateLogoTile
                  id={template.id}
                  name={template.name}
                  size="xl"
                />
                <span className="min-w-0">
                  <span className="block text-base font-semibold text-foreground">
                    {template.name}
                  </span>
                  {stack ? (
                    <span className="block text-sm text-foreground/70">
                      {stack.labels.join(', ')}
                    </span>
                  ) : null}
                </span>
              </Link>
              <button
                type="button"
                onClick={() => {
                  onSelect(template.id)
                }}
                title={template.slogan}
                className="flex-1 rounded-md text-left focus-visible:outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
              >
                <span className="line-clamp-2 text-sm leading-5 text-foreground/70">
                  {template.slogan}
                </span>
              </button>
              <div className="flex items-center justify-between gap-2">
                {template.recommended_memory_bytes ? (
                  <Badge variant="muted" className="text-xs">
                    {t('marketplace.card.ram', {
                      size: formatBytes(template.recommended_memory_bytes),
                    })}
                  </Badge>
                ) : (
                  <span />
                )}
                <Button
                  type="button"
                  size="sm"
                  disabled={deploying}
                  onClick={() => {
                    onDeployNow(template)
                  }}
                >
                  <RocketGlassIcon size="1.4em" aria-hidden="true" />
                  {deploying
                    ? t('marketplace.card.deploying')
                    : template.requires_configuration
                      ? t('marketplace.card.deployNeedsSetup')
                      : t('marketplace.card.deploy')}
                </Button>
              </div>
            </li>
          )
        })}
      </ul>
    </section>
  )
}
