import * as React from 'react'
import { useTranslation } from 'react-i18next'
import { EllipsisGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { HelpLink } from '../HelpLink'

export interface HeaderAction {
  id: string
  label: string
  onSelect: () => void
}

// Title row for pages: breadcrumb above, title beside a right-aligned actions slot.
export function PageHeader({
  breadcrumb,
  title,
  description,
  status,
  helpPath,
  helpLabel,
  actions,
  secondaryActions,
}: {
  breadcrumb?: React.ReactNode
  title: React.ReactNode
  /** Optional subtitle rendered below the title row. */
  description?: React.ReactNode
  status?: React.ReactNode
  /** Docs path for an inline help link next to the title. Requires `helpLabel`. */
  helpPath?: string
  helpLabel?: string
  actions?: React.ReactNode
  /** Rendered inline from md up and folded into one overflow menu below it. */
  secondaryActions?: HeaderAction[]
}) {
  const { t } = useTranslation()
  const secondary = secondaryActions ?? []
  return (
    <header className="space-y-2">
      {breadcrumb ? <div>{breadcrumb}</div> : null}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex min-w-0 items-center gap-2">
          <h1 className="truncate text-lg font-semibold text-foreground">
            {title}
          </h1>
          {status}
          {helpPath && helpLabel ? (
            <HelpLink path={helpPath} label={helpLabel} />
          ) : null}
        </div>
        {actions || secondary.length > 0 ? (
          <div className="flex flex-wrap items-center gap-2">
            {actions}
            {secondary.length > 0 ? (
              <>
                <div
                  data-testid="header-inline-actions"
                  className="flex items-center gap-2 max-md:hidden"
                >
                  {secondary.map((a) => (
                    <Button
                      key={a.id}
                      type="button"
                      size="sm"
                      variant="outline"
                      onClick={a.onSelect}
                    >
                      {a.label}
                    </Button>
                  ))}
                </div>
                <DropdownMenu>
                  <DropdownMenuTrigger
                    render={
                      <Button
                        type="button"
                        variant="outline"
                        size="icon"
                        aria-label={t('shell.headerMore')}
                        className="min-h-11 min-w-11 md:hidden"
                      />
                    }
                  >
                    <EllipsisGlassIcon size="1.4em" aria-hidden="true" />
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="end">
                    {secondary.map((a) => (
                      <DropdownMenuItem key={a.id} onClick={a.onSelect}>
                        {a.label}
                      </DropdownMenuItem>
                    ))}
                  </DropdownMenuContent>
                </DropdownMenu>
              </>
            ) : null}
          </div>
        ) : null}
      </div>
      {description ? (
        <p className="text-sm text-muted-foreground">{description}</p>
      ) : null}
    </header>
  )
}
