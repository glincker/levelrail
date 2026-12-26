/** Runtime settings that resolve a Doctor check, by check code (internal/fixit/explain.go). */
export const DOCTOR_SETTING_KEYS: Readonly<Record<string, readonly string[]>> =
  {
    backup_retention: ['backup.default_retention_hours'],
    restore_points_disk: [
      'updates.restore_points_keep',
      'updates.restore_points_max_mb',
    ],
    build_cache_budget: ['build.cache_budget_max_mb', 'build.cache_budget'],
    database_audit_health: ['databases.audit_queue_size'],
    personal_builder_owner: ['build.personal_builder_scope'],
    build_placement: ['build.control_plane_policy'],
  }

export function doctorSettingKeys(code: string): readonly string[] | null {
  return Object.hasOwn(DOCTOR_SETTING_KEYS, code)
    ? (DOCTOR_SETTING_KEYS[code] ?? null)
    : null
}

export type DoctorPage = 'builders' | 'deployments'

/** The page that holds the control for a check, when a setting dialog is not the whole answer. */
export function doctorPage(code: string): DoctorPage | null {
  if (code === 'build_placement') return 'builders'
  if (code === 'build_queue') return 'deployments'
  return null
}

// ref: 803d34735074
