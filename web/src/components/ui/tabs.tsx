import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import { Tabs as TabsPrimitive } from '@base-ui/react/tabs'
import { cva, type VariantProps } from 'class-variance-authority'

import { cn } from '@/lib/utils'

function Tabs({
  className,
  orientation = 'horizontal',
  ...props
}: TabsPrimitive.Root.Props) {
  return (
    <TabsPrimitive.Root
      data-slot="tabs"
      data-orientation={orientation}
      className={cn(
        'group/tabs flex gap-2 data-horizontal:flex-col',
        className,
      )}
      {...props}
    />
  )
}

const tabsListVariants = cva(
  'group/tabs-list relative inline-flex w-fit items-center justify-center-safe rounded-lg p-[3px] text-muted-foreground group-data-horizontal/tabs:h-8 group-data-vertical/tabs:h-fit group-data-vertical/tabs:flex-col data-[variant=line]:rounded-none data-[variant=default]:max-w-full data-[variant=default]:overflow-x-auto data-[variant=default]:overflow-y-hidden',
  {
    variants: {
      variant: {
        default: 'bg-(--glinr-surface-sunken)',
        line: 'gap-1 bg-transparent',
      },
    },
    defaultVariants: {
      variant: 'default',
    },
  },
)

function TabsList({
  className,
  variant = 'default',
  onScroll,
  children,
  ...props
}: TabsPrimitive.List.Props & VariantProps<typeof tabsListVariants>) {
  const ref = useRef<HTMLDivElement>(null)
  const [edges, setEdges] = useState({ start: false, end: false })
  const measure = useCallback(() => {
    const el = ref.current
    if (!el) return
    const start = el.scrollLeft > 1
    const end = el.scrollLeft + el.clientWidth < el.scrollWidth - 1
    setEdges((e) => (e.start === start && e.end === end ? e : { start, end }))
  }, [])
  useEffect(() => {
    const el = ref.current
    if (!el || variant !== 'default') return
    // Bring the selected tab on screen, e.g. when opened by ?tab=.
    el.querySelector<HTMLElement>('[data-active]')?.scrollIntoView?.({
      inline: 'nearest',
      block: 'nearest',
    })
    measure()
    if (typeof ResizeObserver === 'undefined') return
    const ro = new ResizeObserver(measure)
    ro.observe(el)
    return () => {
      ro.disconnect()
    }
  }, [variant, measure])
  return (
    <TabsPrimitive.List
      ref={ref}
      data-slot="tabs-list"
      data-variant={variant}
      data-fade-start={edges.start || undefined}
      data-fade-end={edges.end || undefined}
      onScroll={(e) => {
        measure()
        onScroll?.(e)
      }}
      className={cn(
        tabsListVariants({ variant }),
        'data-fade-end:data-fade-start:[mask-image:linear-gradient(to_right,transparent,black_1.5rem,black_calc(100%-1.5rem),transparent)] data-fade-end:not-data-fade-start:[mask-image:linear-gradient(to_right,black_calc(100%-1.5rem),transparent)] data-fade-start:not-data-fade-end:[mask-image:linear-gradient(to_right,transparent,black_1.5rem)]',
        className,
      )}
      {...props}
    >
      {variant === 'default' ? (
        // The selected pill lives here so it can slide between tabs.
        <TabsPrimitive.Indicator
          data-slot="tabs-indicator"
          className="absolute top-0 left-0 h-(--active-tab-height) w-(--active-tab-width) translate-x-(--active-tab-left) translate-y-(--active-tab-top) rounded-md bg-foreground [box-shadow:var(--glinr-specular),var(--glinr-elev-2)] transition-[translate,width] duration-200 ease-out motion-reduce:transition-none"
        />
      ) : null}
      {children}
    </TabsPrimitive.List>
  )
}

/** `icon` renders a decorative glyph before the label; the label stays the accessible name. */
function TabsTrigger({
  className,
  icon,
  children,
  ...props
}: TabsPrimitive.Tab.Props & { icon?: ReactNode }) {
  return (
    <TabsPrimitive.Tab
      data-slot="tabs-trigger"
      className={cn(
        "relative inline-flex h-[calc(100%-1px)] flex-1 shrink-0 items-center justify-center gap-1.5 rounded-md border border-transparent px-1.5 py-0.5 text-sm font-medium whitespace-nowrap text-foreground/60 transition-[color,background-color,box-shadow] motion-reduce:transition-none group-data-vertical/tabs:w-full group-data-vertical/tabs:justify-start hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/60 focus-visible:outline-none disabled:pointer-events-none disabled:opacity-50 has-data-[icon=inline-end]:pr-1 has-data-[icon=inline-start]:pl-1 aria-disabled:pointer-events-none aria-disabled:opacity-50 dark:text-muted-foreground dark:hover:text-foreground group-data-[variant=line]/tabs-list:data-active:shadow-none [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-5",
        'group-data-[variant=line]/tabs-list:bg-transparent group-data-[variant=line]/tabs-list:data-active:bg-transparent dark:group-data-[variant=line]/tabs-list:data-active:border-transparent dark:group-data-[variant=line]/tabs-list:data-active:bg-transparent',
        'data-active:text-foreground dark:data-active:text-foreground',
        // Inverted pill so the selected tab stays visible in both themes.
        'group-data-[variant=default]/tabs-list:data-active:text-background group-data-[variant=default]/tabs-list:data-active:hover:text-background dark:group-data-[variant=default]/tabs-list:data-active:text-background dark:group-data-[variant=default]/tabs-list:data-active:hover:text-background group-data-[variant=default]/tabs-list:data-active:[&_svg]:text-background group-data-[variant=default]/tabs-list:data-active:[&_.text-muted-foreground]:text-background/75',
        'after:absolute after:rounded-full after:bg-state-active-bar after:opacity-0 after:transition-opacity group-data-horizontal/tabs:after:inset-x-0 group-data-horizontal/tabs:after:bottom-[-5px] group-data-horizontal/tabs:after:h-0.5 group-data-vertical/tabs:after:inset-y-0 group-data-vertical/tabs:after:-right-1 group-data-vertical/tabs:after:w-0.5 group-data-[variant=line]/tabs-list:data-active:after:opacity-100',
        className,
      )}
      {...props}
    >
      {icon ? (
        <span aria-hidden="true" className="inline-flex">
          {icon}
        </span>
      ) : null}
      {children}
    </TabsPrimitive.Tab>
  )
}

function TabsContent({ className, ...props }: TabsPrimitive.Panel.Props) {
  return (
    <TabsPrimitive.Panel
      data-slot="tabs-content"
      className={cn('flex-1 text-sm outline-none', className)}
      {...props}
    />
  )
}

export { Tabs, TabsList, TabsTrigger, TabsContent, tabsListVariants }
