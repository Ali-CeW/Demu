// Package health lists the physical disks of a Windows PC and rates their
// condition from S.M.A.R.T. data. It only sends read commands to disks.
package health

import (
	"strings"
	"time"
)

// Status values of a disk.
const (
	StatusGood     = "good"
	StatusWarning  = "warning"
	StatusCritical = "critical"
	StatusUnknown  = "unknown"
)

// Snapshot is the state of all disks at one moment.
type Snapshot struct {
	Hostname string    `json:"hostname"`
	Elevated bool      `json:"elevated"`
	Time     time.Time `json:"time"`
	Disks    []Disk    `json:"disks"`
	Errors   []string  `json:"errors,omitempty"`
}

// Disk is one physical drive. Nil fields were not reported by the disk.
type Disk struct {
	Index          int       `json:"index"`
	Path           string    `json:"path"`
	Key            string    `json:"key"` // stable identity, normally the serial number
	Model          string    `json:"model"`
	Serial         string    `json:"serial"`
	Firmware       string    `json:"firmware"`
	BusType        string    `json:"busType"`
	MediaType      string    `json:"mediaType"` // SSD, HDD, NVMe or ?
	SizeBytes      int64     `json:"sizeBytes"`
	BytesPerSector uint32    `json:"bytesPerSector"`
	DriveLetters   []string  `json:"driveLetters"`
	IsSystem       bool      `json:"isSystem"`
	Hidden         bool      `json:"hidden"`
	HiddenNote     string    `json:"hiddenNote,omitempty"`
	CollectedAt    time.Time `json:"collectedAt"`
	SmartSource    string    `json:"smartSource"`
	SmartError     string    `json:"smartError,omitempty"`
	Health         int       `json:"health"` // 0-100, -1 when unknown
	Status         string    `json:"status"`
	Problems       []string  `json:"problems,omitempty"`

	TemperatureC         *int    `json:"temperatureC,omitempty"`
	PowerOnHours         *uint64 `json:"powerOnHours,omitempty"`
	PowerCycles          *uint64 `json:"powerCycles,omitempty"`
	BytesWritten         *uint64 `json:"bytesWritten,omitempty"`
	BytesRead            *uint64 `json:"bytesRead,omitempty"`
	WrittenSource        string  `json:"writtenSource,omitempty"`
	LifeRemainingPercent *int    `json:"lifeRemainingPercent,omitempty"`
	ReallocatedSectors   *uint64 `json:"reallocatedSectors,omitempty"`
	PendingSectors       *uint64 `json:"pendingSectors,omitempty"`
	UncorrectableSectors *uint64 `json:"uncorrectableSectors,omitempty"`
	CRCErrors            *uint64 `json:"crcErrors,omitempty"`

	Attributes []Attribute `json:"attributes,omitempty"`
	NVMe       *NVMeHealth `json:"nvme,omitempty"`
	SCSI       *SCSIHealth `json:"scsi,omitempty"`

	aliases []string // other serials this disk is known by, used for the hidden list
}

// Attribute is one row of the ATA S.M.A.R.T. table.
type Attribute struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Current   int    `json:"current"`
	Worst     int    `json:"worst"`
	Threshold int    `json:"threshold"`
	Raw       uint64 `json:"raw"` // 48 bits
	PreFail   bool   `json:"preFail"`
}

// NVMeHealth is the NVMe SMART / Health Information log.
type NVMeHealth struct {
	CriticalWarning         int    `json:"criticalWarning"`
	TemperatureC            int    `json:"temperatureC"`
	AvailableSpare          int    `json:"availableSpare"`
	AvailableSpareThreshold int    `json:"availableSpareThreshold"`
	PercentageUsed          int    `json:"percentageUsed"`
	DataUnitsRead           uint64 `json:"dataUnitsRead"`
	DataUnitsWritten        uint64 `json:"dataUnitsWritten"`
	HostReadCommands        uint64 `json:"hostReadCommands"`
	HostWriteCommands       uint64 `json:"hostWriteCommands"`
	ControllerBusyMinutes   uint64 `json:"controllerBusyMinutes"`
	PowerCycles             uint64 `json:"powerCycles"`
	PowerOnHours            uint64 `json:"powerOnHours"`
	UnsafeShutdowns         uint64 `json:"unsafeShutdowns"`
	MediaErrors             uint64 `json:"mediaErrors"`
	ErrorLogEntries         uint64 `json:"errorLogEntries"`
	WarningTempMinutes      uint32 `json:"warningTempMinutes"`
	CriticalTempMinutes     uint32 `json:"criticalTempMinutes"`
	TemperatureSensorsC     []int  `json:"temperatureSensorsC,omitempty"`
}

// SCSIHealth holds the log page values of a SAS or SCSI disk.
type SCSIHealth struct {
	Vendor                  string   `json:"vendor"`
	Product                 string   `json:"product"`
	Revision                string   `json:"revision"`
	FailurePredicted        bool     `json:"failurePredicted"`
	InfoExceptionASC        int      `json:"infoExceptionASC"`
	InfoExceptionASCQ       int      `json:"infoExceptionASCQ"`
	TemperatureC            *int     `json:"temperatureC,omitempty"`
	ReferenceTemperatureC   *int     `json:"referenceTemperatureC,omitempty"`
	PercentageUsed          *int     `json:"percentageUsed,omitempty"`
	GrownDefects            *uint64  `json:"grownDefects,omitempty"`
	ReadUncorrectedErrors   *uint64  `json:"readUncorrectedErrors,omitempty"`
	WriteUncorrectedErrors  *uint64  `json:"writeUncorrectedErrors,omitempty"`
	VerifyUncorrectedErrors *uint64  `json:"verifyUncorrectedErrors,omitempty"`
	BlocksWritten           *uint64  `json:"blocksWritten,omitempty"`
	BlocksRead              *uint64  `json:"blocksRead,omitempty"`
	PowerOnMinutes          *uint64  `json:"powerOnMinutes,omitempty"`
	StartStopCycles         *uint64  `json:"startStopCycles,omitempty"`
	PagesRead               []string `json:"pagesRead,omitempty"`
}

func ptr[T any](v T) *T { return &v }

// clean turns a fixed width device string into plain text: it stops at the
// first NUL, drops control and non ASCII bytes and trims spaces.
func clean(b []byte) string {
	var sb strings.Builder
	for _, c := range b {
		if c == 0 {
			if sb.Len() == 0 {
				continue
			}
			break
		}
		if c >= 0x20 && c < 0x7f {
			sb.WriteByte(c)
		}
	}
	return strings.TrimSpace(sb.String())
}
