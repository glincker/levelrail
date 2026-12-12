package runtimesettings

// Host readiness floors the doctor compares kernel settings against. The control plane only shows the fix command.
const (
	KeyDoctorHostMinMapCount        = "doctor.host_min_map_count"
	KeyDoctorHostMinInotifyWatches  = "doctor.host_min_inotify_watches"
	KeyDoctorHostMinInotifyInstance = "doctor.host_min_inotify_instances"
	KeyDoctorHostEOLWarnDays        = "doctor.host_eol_warn_days"
)

func init() {
	// ref: 1275d145d319
	registerHostReadiness := func(key, def, env, title, desc string, lo, hi int) {
		Register(Definition{
			Key: key, Category: CategoryObservability, Kind: KindInt, Default: def,
			Env: env, Apply: ApplyLive, CheckValue: intRangeCheck(lo, hi),
			Title: title, Description: desc,
		})
	}
	registerHostReadiness(KeyDoctorHostMinMapCount, "262144", "APP_DOCTOR_HOST_MIN_MAP_COUNT", "Minimum vm.max_map_count",
		"The doctor warns when vm.max_map_count is below this. Search engines such as Elasticsearch and OpenSearch refuse to start under 262144. A change applies on the next doctor run.", 65530, 1<<30)
	registerHostReadiness(KeyDoctorHostMinInotifyWatches, "524288", "APP_DOCTOR_HOST_MIN_INOTIFY_WATCHES", "Minimum inotify watches",
		"The doctor warns when fs.inotify.max_user_watches is below this. File sync apps watch every folder and stop noticing changes when it runs out. A change applies on the next doctor run.", 8192, 1<<30)
	registerHostReadiness(KeyDoctorHostMinInotifyInstance, "128", "APP_DOCTOR_HOST_MIN_INOTIFY_INSTANCES", "Minimum inotify instances",
		"The doctor warns when fs.inotify.max_user_instances is below this. Many containers on one host can exhaust it. A change applies on the next doctor run.", 16, 1<<20)
	registerHostReadiness(KeyDoctorHostEOLWarnDays, "90", "APP_DOCTOR_HOST_EOL_WARN_DAYS", "OS end of life warning days",
		"The doctor warns this many days before the host operating system stops getting security fixes, and after. A change applies on the next doctor run.", 0, 3650)
}
