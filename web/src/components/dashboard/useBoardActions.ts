import { useTranslation } from 'react-i18next'
import { toast } from '@/components/ui/toast'
import {
  useCreateDashboard,
  useDeleteDashboard,
  useImportDashboard,
  useImportDashboardUrl,
  fetchDashboardYaml,
  useUpdateDashboard,
} from '@/queries/customDashboards'
import type { CustomDashboard, DashboardDoc } from '@/types/dashboards'

function download(name: string, ext: string, body: string, type: string) {
  const url = URL.createObjectURL(new Blob([body], { type }))
  const a = document.createElement('a')
  a.href = url
  a.download = `${name.replace(/[^a-z0-9-]+/gi, '-').toLowerCase()}.${ext}`
  a.click()
  URL.revokeObjectURL(url)
}

/** Create, import, rename, export and delete saved boards, with the toasts the old Dashboards page showed. */
export function useBoardActions(onSaved: (dashboardId: string) => void) {
  const { t } = useTranslation('dashboards')
  const create = useCreateDashboard()
  const update = useUpdateDashboard()
  const remove = useDeleteDashboard()
  const importer = useImportDashboard()
  const urlImporter = useImportDashboardUrl()

  const fail = (title: string, e: Error) => {
    toast.add({ title, description: e.message, type: 'error' })
  }

  return {
    busy: create.isPending || importer.isPending || urlImporter.isPending,
    renaming: update.isPending,
    deleting: remove.isPending,
    create(doc: DashboardDoc, done?: () => void) {
      create.mutate(
        { scope: 'user', doc },
        {
          onSuccess: (d) => {
            done?.()
            onSaved(d.id)
            toast.add({
              title: t('toast.created', { name: d.name }),
              type: 'success',
            })
          },
          onError: (e) => {
            fail(t('toast.createFailed'), e)
          },
        },
      )
    },
    importText(text: string, done?: () => void) {
      importer.mutate(text, {
        onSuccess: (d) => {
          done?.()
          onSaved(d.id)
          toast.add({
            title: t('toast.imported', { name: d.name }),
            type: 'success',
          })
        },
        onError: (e) => {
          fail(t('toast.importFailed'), e)
        },
      })
    },
    importUrl(url: string, done?: () => void) {
      urlImporter.mutate(url, {
        onSuccess: (d) => {
          done?.()
          onSaved(d.id)
          toast.add({
            title: t('toast.imported', { name: d.name }),
            type: 'success',
          })
        },
        onError: (e) => {
          fail(t('toast.importFailed'), e)
        },
      })
    },
    rename(board: CustomDashboard, name: string, done: () => void) {
      update.mutate(
        {
          id: board.id,
          body: {
            scope: board.scope,
            project_id: board.project_id,
            is_default: board.is_default,
            doc: { ...board.doc, name },
          },
        },
        {
          onSuccess: () => {
            done()
            toast.add({ title: t('toast.saved'), type: 'success' })
          },
          onError: (e) => {
            fail(t('toast.saveFailed'), e)
          },
        },
      )
    },
    exportBoard(board: CustomDashboard, format: 'yaml' | 'json') {
      if (format === 'json') {
        download(
          board.name,
          'json',
          JSON.stringify(board.doc, null, 2),
          'application/json',
        )
        return
      }
      fetchDashboardYaml(board.id).then(
        (text) => {
          download(board.name, 'yaml', text, 'application/yaml')
        },
        (e: Error) => {
          fail(t('toast.exportFailed'), e)
        },
      )
    },
    delete(board: CustomDashboard, done: () => void) {
      remove.mutate(board.id, {
        onSuccess: () => {
          done()
          toast.add({ title: t('toast.deleted'), type: 'success' })
        },
        onError: (e) => {
          fail(t('toast.deleteFailed'), e)
        },
      })
    },
  }
}
