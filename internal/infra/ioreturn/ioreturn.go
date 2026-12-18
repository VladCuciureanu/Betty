// Package ioreturn names macOS IOKit result codes (IOReturn) and gives each
// the Betty error code a person can act on. The macOS radio and the L2CAP
// and RFCOMM channel hosts share it, so they classify a code the same way.
package ioreturn

import "github.com/vladcuciureanu/betty/internal/domain"

// IOReturn values Betty meets, from IOKit's IOReturn.h.
const (
	Error         uint32 = 0xe00002bc
	NoDevice      uint32 = 0xe00002c0
	NotPrivileged uint32 = 0xe00002c1
	BadArgument   uint32 = 0xe00002c2
	Exclusive     uint32 = 0xe00002c5
	Unsupported   uint32 = 0xe00002c7
	NotOpen       uint32 = 0xe00002cd
	Busy          uint32 = 0xe00002d5
	Timeout       uint32 = 0xe00002d6
	Offline       uint32 = 0xe00002d7
	NotPermitted  uint32 = 0xe00002e2
	Aborted       uint32 = 0xe00002eb
	NotFound      uint32 = 0xe00002f0
)

var names = map[uint32]string{
	Error:         "kIOReturnError",
	NoDevice:      "kIOReturnNoDevice",
	NotPrivileged: "kIOReturnNotPrivileged",
	BadArgument:   "kIOReturnBadArgument",
	Exclusive:     "kIOReturnExclusiveAccess",
	Unsupported:   "kIOReturnUnsupported",
	NotOpen:       "kIOReturnNotOpen",
	Busy:          "kIOReturnBusy",
	Timeout:       "kIOReturnTimeout",
	Offline:       "kIOReturnOffline",
	NotPermitted:  "kIOReturnNotPermitted",
	Aborted:       "kIOReturnAborted",
	NotFound:      "kIOReturnNotFound",
}

// Name returns the IOKit name of value, or "unknown IOReturn".
func Name(value uint32) string {
	if name, ok := names[value]; ok {
		return name
	}
	return "unknown IOReturn"
}

// Code returns the Betty error code for value.
func Code(value uint32) domain.ErrorCode {
	switch value {
	case NoDevice, NotFound:
		return domain.CodeNotFound
	case NotPrivileged, NotPermitted:
		return domain.CodePermission
	case Unsupported:
		return domain.CodeUnsupported
	case Timeout, Aborted:
		return domain.CodeTimeout
	case NotOpen, Offline:
		return domain.CodeDisconnected
	case BadArgument:
		return domain.CodeUsage
	}
	return domain.CodeUnavailable
}

// Failure reports that a macOS operation on subject failed with value.
func Failure(subject, operation string, value uint32) error {
	return domain.NewError(Code(value), "macOS %s %s failed: %s (0x%08x)", subject, operation, Name(value), value)
}
