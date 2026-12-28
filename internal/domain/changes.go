package domain

import (
	"maps"
	"slices"
)

// DeviceChange is one change to the devices the OS knows, such as
// "connected" or "renamed".
type DeviceChange struct {
	Event  string
	Device Device
}

// DeviceChanges lists what changed between two sets of devices keyed by ID,
// in device ID order.
func DeviceChanges(previous, current map[string]Device) []DeviceChange {
	var changes []DeviceChange
	add := func(event string, d Device) { changes = append(changes, DeviceChange{Event: event, Device: d}) }
	ids := slices.Sorted(maps.Keys(previous))
	for _, id := range slices.Sorted(maps.Keys(current)) {
		if _, seen := previous[id]; !seen {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		before, was := previous[id]
		after, is := current[id]
		switch {
		case !is:
			add("removed", before)
		case !was:
			add("added", after)
		default:
			if !before.Paired && after.Paired {
				add("paired", after)
			}
			if before.Paired && !after.Paired {
				add("unpaired", after)
			}
			if !before.Connected && after.Connected {
				add("connected", after)
			}
			if before.Connected && !after.Connected {
				add("disconnected", after)
			}
			if before.Name != after.Name {
				add("renamed", after)
			}
		}
	}
	return changes
}
