package prpreview

import (
	"fmt"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

const (
	budgetMiB       = 1 << 20
	budgetNanoMilli = 1_000_000
)

// Cost is what previews reserve; in a budget a zero field means no cap.
type Cost struct {
	MemoryBytes, NanoCPUs int64
}

// Add returns the sum of c and o.
func (c Cost) Add(o Cost) Cost {
	// ref: 8317317a5fde
	return Cost{MemoryBytes: c.MemoryBytes + o.MemoryBytes, NanoCPUs: c.NanoCPUs + o.NanoCPUs}
}

// Max returns the larger of c and o per field.
func (c Cost) Max(o Cost) Cost {
	return Cost{MemoryBytes: max(c.MemoryBytes, o.MemoryBytes), NanoCPUs: max(c.NanoCPUs, o.NanoCPUs)}
}

// MiB is the memory in MiB, rounded up.
func (c Cost) MiB() int64 { return (c.MemoryBytes + budgetMiB - 1) / budgetMiB }

// Millis is the CPU in millicores, rounded up.
func (c Cost) Millis() int64 { return (c.NanoCPUs + budgetNanoMilli - 1) / budgetNanoMilli }

// OverBudget is why one more preview costing next does not fit beside used, or "".
func OverBudget(budget, used, next Cost) string {
	total := used.Add(next)
	if budget.MemoryBytes > 0 && total.MemoryBytes > budget.MemoryBytes {
		return fmt.Sprintf("the preview memory budget is %d MiB, running previews reserve %d MiB and this one needs %d MiB (setting %s)",
			budget.MiB(), used.MiB(), next.MiB(), runtimesettings.KeyPreviewBudgetMemoryMiB)
	}
	if budget.NanoCPUs > 0 && total.NanoCPUs > budget.NanoCPUs {
		return fmt.Sprintf("the preview CPU budget is %d millicores, running previews reserve %d and this one needs %d (setting %s)",
			budget.Millis(), used.Millis(), next.Millis(), runtimesettings.KeyPreviewBudgetCPUMillis)
	}
	return ""
}
