// Package printers defines what every kind of label printer has in common.
// The manager in internal/niimbot drives any number of these backends.
package printers

import (
	"context"
	"image"
)

// Kinds of connection, used in Device.Kind.
const (
	KindBLE     = "ble"
	KindSerial  = "serial"
	KindSystem  = "system"
	KindNetwork = "network"
	KindRaw     = "raw"
)

// Device is one entry of a scan result. ID is accepted by Backend.Connect and
// must stay the same between runs, because it is stored in the settings.
type Device struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Model  string `json:"model"`
	RSSI   int    `json:"rssi"`
	Likely bool   `json:"likely"`
}

// PaperSize is a label or paper format the printer offers.
type PaperSize struct {
	Name     string  `json:"name"`
	WidthMm  float64 `json:"widthMm"`
	HeightMm float64 `json:"heightMm"`
}

// Info describes a connected printer. Pointers are nil when unknown.
type Info struct {
	Model         string      `json:"model"`
	Serial        string      `json:"serial"`
	Firmware      string      `json:"firmware"`
	Battery       *int        `json:"battery,omitempty"`
	DPI           int         `json:"dpi"`
	PrintheadPx   int         `json:"printheadPx"`
	LidClosed     *bool       `json:"lidClosed,omitempty"`
	PaperInserted *bool       `json:"paperInserted,omitempty"`
	LabelWidthMm  float64     `json:"labelWidthMm,omitempty"`
	LabelHeightMm float64     `json:"labelHeightMm,omitempty"`
	PaperSizes    []PaperSize `json:"paperSizes,omitempty"`
}

// Job is one label design and how to print it. The image covers the whole
// label; its pixel size is free, the backend scales it. Rotate is 0, 90, 180
// or 270 degrees clockwise and is applied by the backend, as are the offsets.
type Job struct {
	Image     image.Image
	WidthMm   float64
	HeightMm  float64
	Copies    int
	Density   int
	LabelType int
	OffsetXMm float64
	OffsetYMm float64
	Rotate    int
}

// Backend drives one family of printers. All methods must be safe for
// concurrent use and must return soon after the context ends.
type Backend interface {
	// Scan lists printers in reach. It may return devices and an error.
	Scan(ctx context.Context) ([]Device, error)
	// Owns tells whether the id belongs to this backend.
	Owns(id string) bool
	// Connect opens the printer. Connecting twice is not an error.
	Connect(ctx context.Context, id string) (Info, error)
	Disconnect(id string)
	// Print connects when needed. Cancelling the context cancels the print.
	// The progress function may be nil.
	Print(ctx context.Context, id string, job Job, progress func(page, total int)) error
}

// Adder is implemented by backends that accept manually entered printers.
// Add validates the address and returns the device to remember; it must be
// repeatable, because remembered printers are added again on start.
type Adder interface {
	Add(address, language string) (Device, error)
}

// Remover is implemented by an Adder that wants to know about removals.
type Remover interface {
	Remove(id string)
}

// Informer is implemented by backends whose live state can change after
// Connect (battery, lid, lost link). ok is false when not connected.
type Informer interface {
	Info(id string) (info Info, ok bool)
}
