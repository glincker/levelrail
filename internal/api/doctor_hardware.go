package api

import (
	"context"
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/hwhealth"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

const defaultDoctorTempWarnCelsius = 85

func (rt *Router) doctorCheckHardware(ctx context.Context) doctorCheckResource {
	// ref: 6c546a2f98e2
	limit := rt.tunableInt(ctx, runtimesettings.KeyHardwareTempWarnCelsius, "APP_DOCTOR_TEMP_WARN_CELSIUS", defaultDoctorTempWarnCelsius)
	return hardwareCheck(hwhealth.Collect("/"), limit)
}

// hardwareCheck fails on damage that is happening and warns on its early signs.
func hardwareCheck(r hwhealth.Report, tempLimit int) doctorCheckResource {
	out := doctorCheckResource{Code: "hardware_health", Name: "Hardware health", Status: doctorStatusOK}
	if r.Sources == 0 {
		out.Status, out.Message = doctorStatusUnknown, "this host exposes no hardware information"
		return out
	}
	var broken, early []string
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
		out.Evidence = fmt.Sprintf("hottest sensor %s at %.0f C", r.HottestZone.Name, r.HottestZone.Celsius)
		if r.HottestZone.Celsius >= float64(tempLimit) {
			early = append(early, fmt.Sprintf("%s is at %.0f C, at or above %d C", r.HottestZone.Name, r.HottestZone.Celsius, tempLimit))
		}
	}
	problems := append(broken, early...)
	if len(problems) == 0 {
		out.Message = "no hardware faults reported by the kernel"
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
