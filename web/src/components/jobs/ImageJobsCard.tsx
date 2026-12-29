import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PackageGlassIcon, PlayGlassIcon } from '@thesvg/ui-react'
import { ImageJobModal } from './ImageJobModal'
import { ImageJobStatusBadge } from './ImageJobStatusBadge'
import { RunImageModal } from './RunImageModal'
import { formFromJob, type ImageJobForm } from './imageJobForm'
import { EmptyNextAction } from '@/components/EmptyNextAction'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { NativeSelect } from '@/components/ui/native-select'
import { RoleGate } from '@/components/ui/RoleGate'
import { SectionCard } from '@/components/ui/section-card'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { formatRelativeTime } from '@/lib/relativeTime'
import { ApiError } from '@/lib/apiError'
import { useImageJobs, type ImageJob } from '@/queries/imageJobs'
import { useProjectListOptional } from '@/queries/projects'

const PAGE_SIZE = 20

function JobRow({ job, onOpen }: { job: ImageJob; onOpen: () => void }) {
  const { t } = useTranslation(['schedules', 'jobs'])
  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2">
      <ImageJobStatusBadge status={job.status} />
      <div className="min-w-0 flex-1 basis-40">
        <TruncatedText text={job.image} className="text-sm font-medium" />
        {job.command_withheld ? (
          <span className="text-xs text-muted-foreground">
            {t('jobs:commandWithheld')}
          </span>
        ) : null}
        {job.command ? (
          <TruncatedText
            as="code"
            text={job.command}
            className="font-mono text-xs text-muted-foreground"
          />
        ) : null}
      </div>
      {job.exit_code !== undefined ? (
        <span className="text-xs text-muted-foreground">
          {t('imageJobs.exitCodeValue', { code: job.exit_code })}
        </span>
      ) : null}
      <time dateTime={job.created_at} className="text-xs text-muted-foreground">
        {formatRelativeTime(job.created_at)}
      </time>
      <Button
        variant="outline"
        size="sm"
        onClick={onOpen}
        aria-label={t('imageJobs.openLabel', { image: job.image })}
      >
        {t('imageJobs.open')}
      </Button>
    </li>
  )
}

export function ImageJobsCard() {
  const { t } = useTranslation('schedules')
  const projects = useProjectListOptional()
  const [picked, setPicked] = useState('')
  const [shown, setShown] = useState(PAGE_SIZE)
  const [running, setRunning] = useState(false)
  const [rerun, setRerun] = useState<ImageJobForm>()
  const [openJob, setOpenJob] = useState<string | null>(null)
  const list = projects.data ?? []
  const project = list.find((p) => p.id === picked) ?? list[0]
  const jobs = useImageJobs(project?.id ?? '')
  const forbidden = [projects.error, jobs.error].some(
    (e) => e instanceof ApiError && e.status === 403,
  )
  const icon = <PackageGlassIcon className="size-6" />

  const body = () => {
    if (projects.isError || jobs.isError) {
      return (
        <EmptyState
          compact
          kind={forbidden ? 'permission' : 'error'}
          icon={icon}
          title={t(forbidden ? 'imageJobs.forbidden' : 'imageJobs.error')}
          action={
            forbidden ? undefined : (
              <Button
                variant="outline"
                onClick={() =>
                  void (projects.isError ? projects.refetch() : jobs.refetch())
                }
              >
                {t('retry')}
              </Button>
            )
          }
        />
      )
    }
    if (projects.isPending) return <ListSkeleton />
    if (!project) {
      return (
        <EmptyState
          compact
          icon={icon}
          title={t('imageJobs.noProject')}
          action={<EmptyNextAction next="projects" />}
        />
      )
    }
    if (jobs.isPending) return <ListSkeleton />
    if (jobs.data.length === 0) {
      return (
        <EmptyState
          compact
          icon={icon}
          title={t('imageJobs.emptyTitle')}
          description={t('imageJobs.emptyDescription')}
        />
      )
    }
    return (
      <div className="space-y-2">
        <ul className="divide-y rounded-md border">
          {jobs.data.slice(0, shown).map((job) => (
            <JobRow key={job.id} job={job} onOpen={() => setOpenJob(job.id)} />
          ))}
        </ul>
        {jobs.data.length > shown ? (
          <Button
            variant="outline"
            size="sm"
            onClick={() => setShown((n) => n + PAGE_SIZE)}
          >
            {t('imageJobs.showOlder')}
          </Button>
        ) : null}
      </div>
    )
  }

  return (
    <SectionCard
      className="mt-6"
      title={t('imageJobs.title')}
      description={t('imageJobs.description')}
      actions={
        project ? (
          <div className="flex flex-wrap items-center gap-2">
            {list.length > 1 ? (
              <NativeSelect
                aria-label={t('imageJobs.project')}
                value={project.id}
                onChange={(e) => {
                  setPicked(e.target.value)
                  setShown(PAGE_SIZE)
                }}
              >
                {list.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name}
                  </option>
                ))}
              </NativeSelect>
            ) : null}
            <RoleGate ability="write">
              <Button
                onClick={() => {
                  setRerun(undefined)
                  setRunning(true)
                }}
              >
                <PlayGlassIcon className="size-5" data-icon="inline-start" />
                {t('imageJobs.run')}
              </Button>
            </RoleGate>
          </div>
        ) : null
      }
    >
      {body()}
      {running && project ? (
        <RunImageModal
          projectId={project.id}
          projectName={project.name}
          initial={rerun}
          onClose={() => setRunning(false)}
          onStarted={(job) => {
            setRunning(false)
            setOpenJob(job.id)
          }}
        />
      ) : null}
      {openJob && project ? (
        <ImageJobModal
          projectId={project.id}
          jobId={openJob}
          onClose={() => setOpenJob(null)}
          onRunAgain={(job) => {
            setOpenJob(null)
            setRerun(formFromJob(job))
            setRunning(true)
          }}
        />
      ) : null}
    </SectionCard>
  )
}

// ref: 9d97a95a0ef4
