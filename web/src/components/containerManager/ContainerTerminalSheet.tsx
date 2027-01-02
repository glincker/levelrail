import { useQuery } from '@tanstack/react-query'
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { execAccessQueryOptions } from '@/queries/execAccess'
import { LazyAppTerminal } from '../LazyAppTerminal'

// Drawer around the existing interactive terminal. The shell only opens on an
// explicit click inside AppTerminal, never when the drawer opens.
export function ContainerTerminalSheet({
  app,
  onClose,
}: {
  app: string | null
  onClose: () => void
}) {
  const t = useUntypedNamespaceT('containerManager')
  const access = useQuery({
    ...execAccessQueryOptions(app ?? ''),
    enabled: app !== null,
  })
  return (
    <Sheet
      open={app !== null}
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
    >
      <SheetContent className="overflow-y-auto sm:max-w-3xl">
        {app ? (
          <>
            <SheetHeader>
              <SheetTitle className="font-mono">
                {t('terminal.title', { name: app })}
              </SheetTitle>
              <SheetDescription>{t('terminal.description')}</SheetDescription>
            </SheetHeader>
            <SheetBody>
              <LazyAppTerminal
                name={app}
                execEnabled={access.data?.enabled ?? false}
              />
            </SheetBody>
          </>
        ) : null}
      </SheetContent>
    </Sheet>
  )
}

// ref: 93409c3a67af
