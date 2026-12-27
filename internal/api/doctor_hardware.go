package api

import (
	"context"
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/hwhealth"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

const (
	defaultDoctorTempWarnCelsius     = 85
	defaultDoctorDiskTempWarnCelsius = 60
	defaultDoctorDiskBadSectorsWarn  = 1
	defaultDoctorNVMeErrorsWarn      = 1
	defaultDoctorNVMeUsedWarnPercent = 90
)

type hardwareLimits struct {
	sensorTemp, diskTemp, badSectors, mediaErrors, usedPercent int
}

// hardwareLimits applies to this server and to reports from the others.
func (rt *Router) hardwareLimits(ctx context.Context) hardwareLimits {
	return hardwareLimits{
		sensorTemp:  rt.tunableInt(ctx, runtimesettings.KeyHardwareTempWarnCelsius, "APP_DOCTOR_TEMP_WARN_CELSIUS", defaultDoctorTempWarnCelsius),
		diskTemp:    rt.tunableInt(ctx, runtimesettings.KeyHardwareDiskTempWarnCelsius, "APP_DOCTOR_DISK_TEMP_WARN_CELSIUS", defaultDoctorDiskTempWarnCelsius),
		badSectors:  rt.tunableInt(ctx, runtimesettings.KeyHardwareDiskBadSectorsWarn, "APP_DOCTOR_DISK_BAD_SECTORS_WARN", defaultDoctorDiskBadSectorsWarn),
		mediaErrors: rt.tunableInt(ctx, runtimesettings.KeyHardwareNVMeErrorsWarn, "APP_DOCTOR_NVME_MEDIA_ERRORS_WARN", defaultDoctorNVMeErrorsWarn),
		usedPercent: rt.tunableInt(ctx, runtimesettings.KeyHardwareNVMeUsedWarnPercent, "APP_DOCTOR_NVME_USED_WARN_PERCENT", defaultDoctorNVMeUsedWarnPercent),
	}
}

func (rt *Router) doctorCheckHardware(ctx context.Context) doctorCheckResource {
	// ref: 6c546a2f98e2
	report := hwhealth.Collect("/")
	report.SMART = hwhealth.CollectSMART(ctx)
	report.LimitIfContained("/")
	out := hardwareCheck(report, rt.hardwareLimits(ctx))
	if out.Status == doctorStatusOK && partialCoverage(report.SMART) {
		out.Message += " (partial coverage: disk SMART was not fully read)"
	}
	return out
}

// diskFindings judges each disk and returns one evidence line per disk.
func diskFindings(s hwhealth.SMART, limits hardwareLimits) (broken, early, lines []string, readable int) {
	if s.Unavailable != "" && len(s.Disks) == 0 {
		return nil, nil, []string{"disk SMART not read: " + s.Unavailable}, 0
	}
	if s.Unavailable != "" {
		lines = append(lines, "partial view: "+s.Unavailable)
	}
	for _, d := range s.Disks {
		if d.Unavailable != "" {
			lines = append(lines, fmt.Sprintf("%s: SMART not read: %s", d.Name, d.Unavailable))
			continue
		}
		readable++
		var facts []string
		if d.Passed != nil && !*d.Passed {
			facts = append(facts, "FAILING")
			broken = append(broken, fmt.Sprintf("disk %s fails its SMART health check", d.Name))
		} else if d.Passed != nil {
			facts = append(facts, "passed")
		}
		attr := func(value *int64, limit int, label, unit string) {
			if value == nil {
				return
			}
			fact := fmt.Sprintf("%s %d%s", label, *value, unit)
			facts = append(facts, fact)
			if *value >= int64(limit) {
				early = append(early, "disk "+d.Name+" "+fact)
			}
		}
		attr(d.Reallocated, limits.badSectors, "reallocated sectors", "")
		attr(d.Pending, limits.badSectors, "pending sectors", "")
		attr(d.MediaErrors, limits.mediaErrors, "media errors", "")
		attr(d.PercentUsed, limits.usedPercent, "endurance used", "%")
		attr(d.Celsius, limits.diskTemp, "temperature", " C")
		lines = append(lines, d.Name+": "+strings.Join(facts, ", "))
	}
	return broken, early, lines, readable
}

// hardwareCheck fails on damage that is happening and warns on its early signs.
func hardwareCheck(r hwhealth.Report, limits hardwareLimits) doctorCheckResource {
	out := doctorCheckResource{Code: "hardware_health", Name: "Hardware health", Status: doctorStatusOK}
	broken, early, lines, readableDisks := diskFindings(r.SMART, limits)
	if r.Sources == 0 && readableDisks == 0 {
		out.Status, out.Message = doctorStatusUnknown, "this host exposes no hardware information"
		out.Evidence = strings.Join(lines, "\n")
		return out
	}
	if len(r.ReadOnlyMounts) > 0 {
		broken = append(broken, "filesystem is read only: "+strings.Join(r.ReadOnlyMounts, ", "))
	}
	if len(r.DegradedArrays) > 0 {
		broken = append(broken, "RAID array is degraded: "+strings.Join(r.DegradedArrays, ", "))
	}
	if r.UncorrectedMem > 0 {
		broken = append(broken, fmt.Sprintf("%d uncorrected memory error(s)", r.UncorrectedMem))
	}
	if r.CorrectedMem > 0 {
		early = append(early, fmt.Sprintf("%d corrected memory error(s)", r.CorrectedMem))
	}
	if r.TemperatureRead {
		lines = append([]string{fmt.Sprintf("hottest sensor %s at %.0f C", r.HottestZone.Name, r.HottestZone.Celsius)}, lines...)
		if r.HottestZone.Celsius >= float64(limits.sensorTemp) {
			early = append(early, fmt.Sprintf("%s is at %.0f C, at or above %d C", r.HottestZone.Name, r.HottestZone.Celsius, limits.sensorTemp))
		}
	}
	out.Evidence = strings.Join(lines, "\n")
	problems := append(broken, early...)
	if len(problems) == 0 {
		out.Message = "no hardware faults reported"
		return out
	}
	out.Status = doctorStatusWarn
	if len(broken) > 0 {
		out.Status = doctorStatusFail
	}
	out.Message = strings.Join(problems, "; ")
	out.Fix = "back up now, check the kernel log with dmesg, and ask your provider to check or replace the hardware"
	out.DocsPath = "/troubleshooting#hardware-health"
	return out
}
