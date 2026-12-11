import { useTranslation } from 'react-i18next'
import { useNavigate } from '@tanstack/react-router'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { RANKING } from '@/lib/usage/ranking'
import type { UsageMode } from '@/lib/usage/modes'
import {
  useCreateDashboard,
  useDashboardTemplates,
  useDashboards,
} from '@/queries/customDashboards'

/** Offers the mode's dashboard pack; nothing is created unless asked. */
export function PackSuggestion({ mode }: { mode: UsageMode }) {
  const { t } = useTranslation('dashboard')
  const navigate = useNavigate()
  const templates = useDashboardTemplates()
  const boards = useDashboards()
  const create = useCreateDashboard()
  const pack = RANKING[mode].pack
  const tpl = templates.data?.find((x) => x.key === pack)
  if (!tpl || tpl.needs_target || !boards.data) return null
  if (boards.data.some((d) => d.name === tpl.doc.name)) return null

  async function add() {
    if (!tpl) return
    try {
      const made = await create.mutateAsync({ scope: 'user', doc: tpl.doc })
      await navigate({ to: '/', search: { board: made.id } })
    } catch (e) {
      toast.add({
        title: t('mode.failed'),
        description: e instanceof Error ? e.message : undefined,
        type: 'error',
      })
    }
  }

  return (
    <Button
      type="button"
      size="sm"
      variant="outline"
      className="mt-3"
      disabled={create.isPending}
      onClick={() => {
        void add()
      }}
    >
      {t('mode.addPack', { name: tpl.doc.name })}
    </Button>
  )
}

// ref: eaf37ef44eff
