package niimbot

import (
	"errors"
	"fmt"
)

// Errors shown to the user.
var (
	ErrBluetoothOff   = errors.New("Bluetooth is turned off in Windows")
	ErrNoAdapter      = errors.New("this computer has no Bluetooth adapter")
	ErrNoLowEnergy    = errors.New("the Bluetooth adapter does not support Low Energy")
	ErrNotFound       = errors.New("printer not found, switch it on and close the NIIMBOT app on the phone")
	ErrNoSignals      = errors.New("no Bluetooth signals are arriving. If the printer is on, turn Bluetooth off and on again in Windows or use a USB cable")
	ErrNoAnswer       = errors.New("the printer does not answer, close the NIIMBOT app on the phone and try again")
	ErrLost           = errors.New("the connection to the printer was lost")
	ErrNotPrinter     = errors.New("this device is not a NIIMBOT printer")
	ErrRefused        = errors.New("the printer refused the connection")
	ErrLidOpen        = errors.New("the printer lid is open")
	ErrNoPaper        = errors.New("there are no labels in the printer")
	ErrBusy           = errors.New("the printer is busy with another job")
	ErrCancelled      = errors.New("printing was cancelled")
	ErrStalled        = errors.New("the printer stopped reporting progress")
	ErrNoSelection    = errors.New("no printer is selected")
	ErrUnknownPrinter = errors.New("unknown printer")

	errTimeout     = errors.New("no answer")
	errUnsupported = errors.New("not supported by the printer")
)

// printerErrors are the error codes the printer reports.
var printerErrors = map[byte]error{
	0x01: ErrLidOpen,
	0x02: ErrNoPaper,
	0x03: errors.New("the printer battery is low"),
	0x04: errors.New("the printer battery has a fault"),
	0x05: ErrCancelled,
	0x06: errors.New("the printer received damaged data"),
	0x07: errors.New("the printer is too hot, let it cool down"),
	0x08: errors.New("the labels ran out or are stuck"),
	0x09: ErrBusy,
	0x0a: errors.New("the print head is missing"),
	0x0b: errors.New("the printer is too cold"),
	0x0c: errors.New("the print head is loose"),
	0x0d: errors.New("there is no ribbon in the printer"),
	0x0e: errors.New("the ribbon does not fit the labels"),
	0x0f: errors.New("the ribbon is used up"),
	0x10: errors.New("the printer does not accept these labels"),
	0x11: errors.New("the printer does not accept this label type"),
	0x12: errors.New("the printer does not accept this print mode"),
	0x13: errors.New("the printer does not accept this density"),
	0x1c: errors.New("check the labels in the printer"),
	0x34: errors.New("the printer waited too long for data"),
}

// codeError is an error code without a known meaning.
type codeError byte

func printerError(code byte) error {
	if err, ok := printerErrors[code]; ok {
		return err
	}
	return codeError(code)
}
func (c codeError) Error() string { return fmt.Sprintf("the printer reported error %d", byte(c)) }
