package k8sconn

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

var quantitySuffix = []struct {
	s    string
	mult float64
}{
	{"Ki", 1 << 10}, {"Mi", 1 << 20}, {"Gi", 1 << 30}, {"Ti", 1 << 40},
	{"k", 1e3}, {"M", 1e6}, {"G", 1e9}, {"T", 1e12}, {"m", 1e-3},
}

func parseQuantity(q string) (float64, string, error) {
	mult, num, suffix := 1.0, q, ""
	for _, s := range quantitySuffix {
		if strings.HasSuffix(q, s.s) {
			mult, num, suffix = s.mult, strings.TrimSuffix(q, s.s), s.s
			break
		}
	}
	v, err := strconv.ParseFloat(num, 64)
	if err != nil || v < 0 || math.IsInf(v, 0) || math.IsNaN(v) {
		return 0, "", fmt.Errorf("invalid quantity %q", q)
	}
	return v * mult, suffix, nil
}

// CPUMillis converts a CPU quantity such as 250m or 1.5 to millicores.
func CPUMillis(q string) (int64, error) {
	v, suffix, err := parseQuantity(q)
	if err != nil {
		return 0, err
	}
	if suffix != "" && suffix != "m" {
		return 0, fmt.Errorf("invalid cpu quantity %q", q)
	}
	return int64(math.Round(v * 1000)), nil
}

// MemoryBytes converts a memory quantity such as 256Mi to bytes.
func MemoryBytes(q string) (int64, error) {
	v, suffix, err := parseQuantity(q)
	if err != nil {
		return 0, err
	}
	if suffix == "m" {
		return 0, fmt.Errorf("invalid memory quantity %q", q)
	}
	return int64(math.Round(v)), nil
}
