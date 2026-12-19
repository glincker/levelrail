import { useId, type ReactNode } from 'react'
import {
  Card,
  CardAction,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { cn } from '@/lib/utils'

/**
 * A Card with a header and a flush table body: the table runs edge to edge,
 * so a list never draws a second box inside the card.
 */
export function DataTableCard({
  title,
  description,
  actions,
  chip,
  headingLevel = 2,
  className,
  children,
}: {
  title: ReactNode
  description?: ReactNode
  actions?: ReactNode
  /** Status chip beside the title, such as an alert-on indicator. */
  chip?: ReactNode
  headingLevel?: 2 | 3
  className?: string
  children: ReactNode
}) {
  const titleId = useId()
  const Heading = headingLevel === 3 ? 'h3' : 'h2'
  return (
    <section aria-labelledby={titleId} data-slot="data-table-card">
      <Card className={cn('gap-0 pb-0', className)}>
        <CardHeader className="border-b border-border pb-(--card-spacing)">
          <CardTitle className="flex min-w-0 items-center gap-2">
            <Heading id={titleId} className="truncate">
              {title}
            </Heading>
            {chip}
          </CardTitle>
          {description ? (
            <CardDescription>{description}</CardDescription>
          ) : null}
          {actions ? (
            <CardAction className="flex items-center gap-2">
              {actions}
            </CardAction>
          ) : null}
        </CardHeader>
        <div className="min-w-0">{children}</div>
      </Card>
    </section>
  )
}

// ref: f7c2d89dfe9f
