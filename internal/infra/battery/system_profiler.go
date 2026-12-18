package battery

import (
	"github.com/vladcuciureanu/betty/internal/domain"
	"github.com/vladcuciureanu/betty/internal/infra/sysprofiler"
)

// systemProfilerSource marks levels read from macOS's system_profiler.
const systemProfilerSource = "macos-system-profiler"

// fillFromSystemProfiler adds the battery levels that system_profiler
// reports for connected devices to observations, without replacing any level
// already observed. macOS 15 and later leave the case of Apple headphones
// out of IOBluetooth, but system_profiler still has it.
func fillFromSystemProfiler(observations []Observation, report sysprofiler.Report) []Observation {
	index := map[string]int{}
	for i, o := range observations {
		if address := domain.NormalizeAddress(o.Address); address != "" {
			index[address] = i
		}
	}
	for _, d := range report.Devices {
		address := domain.NormalizeAddress(d.Address)
		if address == "" {
			continue
		}
		b := d.Battery
		parts := b.Left != nil || b.Right != nil || b.Case != nil
		i, seen := index[address]
		if !seen {
			// A device with no native reading is added only while
			// system_profiler calls it connected, so a stale level isn't.
			if !d.Connected || (!parts && b.Main == nil) {
				continue
			}
			o := Observation{Address: address, Left: b.Left, Right: b.Right, Case: b.Case, Source: systemProfilerSource}
			if !parts {
				o.Percentage = *b.Main
			}
			index[address] = len(observations)
			observations = append(observations, o)
			continue
		}
		// Only a device already read as parts gains parts, so a single
		// battery never turns into a case-only reading. Its connection state
		// isn't checked: system_profiler sometimes lists connected AirPods
		// as not connected while still reporting their levels.
		o := &observations[i]
		if o.Left == nil && o.Right == nil && o.Case == nil {
			continue
		}
		if o.Left == nil {
			o.Left = b.Left
		}
		if o.Right == nil {
			o.Right = b.Right
		}
		if o.Case == nil {
			o.Case = b.Case
		}
	}
	return observations
}
