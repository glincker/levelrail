import { CheckGlassIcon, SlidersHorizontalGlassIcon } from '@thesvg/ui-react'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { SECTIONS, type Section, type Visible } from './viewPrefs'

export function ViewMenu({
  visible,
  onToggle,
}: {
  visible: Visible
  onToggle: (s: Section) => void
}) {
  const t = useUntypedNamespaceT('canvas')
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        className={cn(buttonVariants({ variant: 'outline', size: 'sm' }))}
      >
        <SlidersHorizontalGlassIcon className="size-4" aria-hidden="true" />
        {t('board.view.label')}
      </DropdownMenuTrigger>
      <DropdownMenuContent>
        {SECTIONS.map((s) => (
          <DropdownMenuItem
            key={s}
            role="menuitemcheckbox"
            aria-checked={visible[s]}
            closeOnClick={false}
            onClick={() => onToggle(s)}
          >
            <CheckGlassIcon
              aria-hidden="true"
              className={visible[s] ? 'size-4' : 'invisible size-4'}
            />
            {t(`board.view.${s}`)}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

// ref: d408dd4aca38
