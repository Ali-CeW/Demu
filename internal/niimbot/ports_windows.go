package niimbot

import (
	"regexp"
	"slices"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"olfe.tr/disksentinel-pro/internal/printers"
)

const (
	enumBluetooth = `SYSTEM\CurrentControlSet\Enum\BTHENUM`
	pairedDevices = `SYSTEM\CurrentControlSet\Services\BTHPORT\Parameters\Devices\`
)

// The instance name of a Bluetooth port ends with the address of its device.
var portAddress = regexp.MustCompile(`(?i)&([0-9a-f]{12})_[0-9a-f]+$`)

// listPorts returns the serial ports that exist now, with the name of the
// paired Bluetooth device behind them. Ports for incoming connections are left
// out, because no printer answers there.
func listPorts() ([]printers.Device, error) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DEVICEMAP\SERIALCOMM`, registry.QUERY_VALUE)
	if err != nil {
		return nil, nil // the key is missing when there are no ports
	}
	defer k.Close()
	values, err := k.ReadValueNames(-1)
	if err != nil {
		return nil, err
	}
	names := bluetoothPorts()
	var out []printers.Device
	for _, v := range values {
		port, _, err := k.GetStringValue(v)
		if err != nil || !portName.MatchString(port) {
			continue
		}
		name, paired := names[port]
		if paired && name == "" {
			continue
		}
		d := printers.Device{ID: serialPrefix + port, Name: port, Kind: printers.KindSerial}
		if paired {
			d.Name = name + " (" + port + ")"
			d.Model = modelFromName(name)
			d.Likely = d.Model != ""
		}
		out = append(out, d)
	}
	slices.SortFunc(out, func(a, b printers.Device) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

// bluetoothPorts maps port names to device names. The name is empty for ports
// that wait for incoming connections.
func bluetoothPorts() map[string]string {
	out := map[string]string{}
	for _, service := range subKeys(enumBluetooth) {
		if !strings.HasPrefix(strings.ToLower(service), "{00001101-") { // serial port profile
			continue
		}
		for _, instance := range subKeys(enumBluetooth + `\` + service) {
			path := enumBluetooth + `\` + service + `\` + instance
			port := stringValue(path+`\Device Parameters`, "PortName")
			if port == "" {
				continue
			}
			name := ""
			if g := portAddress.FindStringSubmatch(instance); g != nil && strings.Trim(g[1], "0") != "" {
				if name = pairedName(strings.ToLower(g[1])); name == "" {
					name = "Bluetooth"
				}
			}
			if old := out[port]; old == "" {
				out[port] = name
			}
		}
	}
	return out
}

func pairedName(addr string) string {
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, pairedDevices+addr, registry.QUERY_VALUE); err == nil {
		defer k.Close()
		if b, _, err := k.GetBinaryValue("Name"); err == nil {
			if s := windows.ByteSliceToString(b); s != "" {
				return s
			}
		}
	}
	dev := enumBluetooth + `\DEV_` + strings.ToUpper(addr)
	for _, instance := range subKeys(dev) {
		if s := stringValue(dev+`\`+instance, "FriendlyName"); s != "" {
			return s
		}
	}
	return ""
}

func subKeys(path string) []string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	defer k.Close()
	names, _ := k.ReadSubKeyNames(-1)
	return names
}

func stringValue(path, name string) string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	s, _, _ := k.GetStringValue(name)
	return s
}
