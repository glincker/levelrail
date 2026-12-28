package backup

// Fix text for a failed backup run. Static on purpose: it never repeats the
// error, so it cannot echo anything about the storage target.
var backupFailureGuidance = map[string]string{
	DrillFailureTargetMissing: "The backup target no longer exists. Point the schedule at a current backup target, then back up again.",
	DrillFailureCredentials:   "The storage credentials were rejected. Update the access key on the backup target, use Test connection, then back up again.",
	DrillFailureDisk:          "The server ran out of disk space. Clean up unused Docker data or free space, then back up again.",
	DrillFailureObject:        "The stored object is missing or damaged. Check the bucket's lifecycle rules, then take a new backup.",
	DrillFailureDestination:   "The storage destination could not be reached. Check the endpoint, region, bucket and network, use Test connection, then back up again.",
	DrillFailureOther:         "Read the error on this backup, check that the database or volume is running, then back up again.",
}

// ClassifyBackupFailure names why a backup run failed and what to do about it.
func ClassifyBackupFailure(errText string) DrillFailureClass {
	// ref: d3221f9270fc
	c := ClassifyDrillFailure(errText)
	c.Guidance = backupFailureGuidance[c.Kind]
	return c
}
