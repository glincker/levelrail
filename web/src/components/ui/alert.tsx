import * as React from 'react'
import { cva, type VariantProps } from 'class-variance-authority'

import { cn } from '@/lib/utils'

const alertVariants = cva(
  'group/alert relative grid w-full content-start gap-0.5 rounded-xl border bg-card px-3 py-3 text-left text-sm text-card-foreground has-[>svg]:grid-cols-[auto_1fr] has-[>svg]:gap-x-2.5 has-data-[slot=alert-action]:grid-cols-[1fr] has-data-[slot=alert-action]:sm:grid-cols-[1fr_auto] has-data-[slot=alert-action]:sm:gap-x-3 has-[>svg]:has-data-[slot=alert-action]:grid-cols-[auto_1fr] has-[>svg]:has-data-[slot=alert-action]:sm:grid-cols-[auto_1fr_auto] not-has-data-[slot=alert-title]:*:data-[slot=alert-description]:row-span-2 not-has-data-[slot=alert-title]:*:data-[slot=alert-description]:self-center *:[svg]:row-span-2 *:[svg]:size-8! *:[svg]:self-start *:[svg]:rounded-full *:[svg]:p-1.75',
  {
    variants: {
      variant: {
        default: '*:[svg]:bg-muted *:[svg]:text-foreground',
        info: 'border-tone-info-border *:[svg]:bg-tone-info-soft *:[svg]:text-tone-info',
        success:
          'border-tone-success-border *:[svg]:bg-tone-success-soft *:[svg]:text-tone-success',
        warning:
          'border-tone-warning-border *:[svg]:bg-tone-warning-soft *:[svg]:text-tone-warning',
        danger:
          'border-tone-danger-border *:[svg]:bg-tone-danger-soft *:[svg]:text-tone-danger',
        destructive:
          'border-tone-danger-border *:[svg]:bg-tone-danger-soft *:[svg]:text-tone-danger',
      },
    },
    defaultVariants: {
      variant: 'default',
    },
  },
)

function Alert({
  className,
  variant,
  ...props
}: React.ComponentProps<'div'> & VariantProps<typeof alertVariants>) {
  return (
    <div
      data-slot="alert"
      role="alert"
      className={cn(alertVariants({ variant }), className)}
      {...props}
    />
  )
}

function AlertTitle({ className, ...props }: React.ComponentProps<'div'>) {
  return (
    <div
      data-slot="alert-title"
      className={cn(
        'font-medium group-has-[>svg]/alert:col-start-2 [&_a]:underline [&_a]:underline-offset-3 [&_a]:hover:text-foreground',
        className,
      )}
      {...props}
    />
  )
}

function AlertDescription({
  className,
  ...props
}: React.ComponentProps<'div'>) {
  return (
    <div
      data-slot="alert-description"
      className={cn(
        'min-w-0 text-sm text-balance wrap-anywhere text-muted-foreground md:text-pretty [&_a]:underline [&_a]:underline-offset-3 [&_a]:hover:text-foreground [&_p:not(:last-child)]:mb-4',
        className,
      )}
      {...props}
    />
  )
}

function AlertAction({ className, ...props }: React.ComponentProps<'div'>) {
  return (
    <div
      data-slot="alert-action"
      className={cn(
        'col-start-1 mt-2 flex flex-wrap items-center gap-2 group-has-[>svg]/alert:col-start-2 sm:col-start-2 sm:row-span-2 sm:row-start-1 sm:mt-0 sm:self-center sm:justify-self-end sm:group-has-[>svg]/alert:col-start-3',
        className,
      )}
      {...props}
    />
  )
}

export { Alert, AlertTitle, AlertDescription, AlertAction }
