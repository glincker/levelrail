package runtimesettings

// KeyDoctorLowMemoryMB is the host memory below which the doctor suggests the minimal profile.
const KeyDoctorLowMemoryMB = "doctor.low_memory_mb"

func init() {
	Register(Definition{
		Key: KeyDoctorLowMemoryMB, Category: CategoryObservability, Kind: KindInt, Default: "1536",
		Env: "APP_DOCTOR_LOW_MEMORY_MB", Apply: ApplyLive, CheckValue: intRangeCheck(0, 1_000_000),
		Title:       "Low memory host threshold (MB)",
		Description: "The doctor warns when the host has less memory than this and the profile is not minimal. 0 turns the check off. A change applies on the next doctor run.",
	})
}
