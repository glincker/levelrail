package runtimesettings

// Bounds for reading log files that apps write inside their containers.
const (
	KeyLogFilesTailMaxKB = "log_files.tail_max_kb"
	KeyLogFilesCopyMaxMB = "log_files.copy_max_mb"
)

func init() {
	// ref: 1d28ad0b9a45
	Register(Definition{
		Key: KeyLogFilesTailMaxKB, Category: CategorySecurity, Kind: KindInt, Default: "512",
		Apply: ApplyLive, CheckValue: intRangeCheck(16, 8192),
		Title:       "Log files: bytes read per view",
		Description: "How many kilobytes from the end of a log file one view reads, from 16 to 8192.",
	})
	Register(Definition{
		Key: KeyLogFilesCopyMaxMB, Category: CategorySecurity, Kind: KindInt, Default: "20",
		Apply: ApplyLive, CheckValue: intRangeCheck(1, 256),
		Title:       "Log files: largest file without tail",
		Description: "Images without the tail command are read by copying the whole file. Files larger than this many megabytes are refused, from 1 to 256.",
	})
}
