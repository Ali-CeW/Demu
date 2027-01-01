package niimbot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/saltosystems/winrt-go"
	winble "github.com/saltosystems/winrt-go/windows/devices/bluetooth"
	"github.com/saltosystems/winrt-go/windows/devices/bluetooth/advertisement"
	"github.com/saltosystems/winrt-go/windows/devices/bluetooth/genericattributeprofile"
	"github.com/saltosystems/winrt-go/windows/foundation"
	"tinygo.org/x/bluetooth"

	"olfe.tr/disksentinel-pro/internal/printers"
)

// printerService is the service most of these printers have. It is only a
// preference: any service with a fitting characteristic will do.
var printerService, _ = bluetooth.ParseUUID("e7810a71-73ae-499d-8c15-faa9aef0c3f2")

// sighting is what the advertisements told about one device so far.
type sighting struct {
	name    string
	rssi    int
	service bool
}

// guard turns a panic of the Windows bindings into an error.
func guard(err *error) {
	if r := recover(); r != nil {
		*err = fmt.Errorf("Bluetooth error: %v", r)
	}
}

// watchBLE calls seen for every advertisement until the context ends. seen runs
// on Windows threads and never after watchBLE has returned.
func watchBLE(ctx context.Context, seen func(addr uint64, s sighting)) (err error) {
	defer guard(&err)
	w, err := advertisement.NewBluetoothLEAdvertisementWatcher()
	if err != nil {
		return fmt.Errorf("Bluetooth error: %w", err)
	}
	defer w.Release()
	// Active scanning also asks for the scan response, which holds the name.
	if err := w.SetScanningMode(advertisement.BluetoothLEScanningModeActive); err != nil {
		return fmt.Errorf("Bluetooth error: %w", err)
	}
	var mu sync.Mutex
	over := false
	defer func() {
		mu.Lock()
		over = true
		mu.Unlock()
	}()
	received := foundation.NewTypedEventHandler(ole.NewGUID(winrt.ParameterizedInstanceGUID(
		foundation.GUIDTypedEventHandler,
		advertisement.SignatureBluetoothLEAdvertisementWatcher,
		advertisement.SignatureBluetoothLEAdvertisementReceivedEventArgs,
	)), func(_ *foundation.TypedEventHandler, _, arg unsafe.Pointer) {
		var ignored error
		defer guard(&ignored)
		addr, s := readAdvertisement((*advertisement.BluetoothLEAdvertisementReceivedEventArgs)(arg))
		mu.Lock()
		defer mu.Unlock()
		if !over && addr != 0 {
			seen(addr, s)
		}
	})
	defer received.Release()
	token, err := w.AddReceived(received)
	if err != nil {
		return fmt.Errorf("Bluetooth error: %w", err)
	}
	defer w.RemoveReceived(token)

	stopped := make(chan winble.BluetoothError, 1)
	ended := foundation.NewTypedEventHandler(ole.NewGUID(winrt.ParameterizedInstanceGUID(
		foundation.GUIDTypedEventHandler,
		advertisement.SignatureBluetoothLEAdvertisementWatcher,
		advertisement.SignatureBluetoothLEAdvertisementWatcherStoppedEventArgs,
	)), func(_ *foundation.TypedEventHandler, _, arg unsafe.Pointer) {
		code, err := (*advertisement.BluetoothLEAdvertisementWatcherStoppedEventArgs)(arg).GetError()
		if err != nil {
			code = winble.BluetoothErrorOtherError
		}
		select {
		case stopped <- code:
		default:
		}
	})
	defer ended.Release()
	token2, err := w.AddStopped(ended)
	if err != nil {
		return fmt.Errorf("Bluetooth error: %w", err)
	}
	defer w.RemoveStopped(token2)

	if err := w.Start(); err != nil {
		return fmt.Errorf("Bluetooth error: %w", err)
	}
	select {
	case <-ctx.Done():
		_ = w.Stop()
		select { // stopping takes a moment
		case <-stopped:
		case <-time.After(2 * time.Second):
		}
		return nil
	case code := <-stopped:
		switch code {
		case winble.BluetoothErrorSuccess:
			return nil
		case winble.BluetoothErrorRadioNotAvailable, winble.BluetoothErrorDisabledByUser:
			return ErrBluetoothOff
		case winble.BluetoothErrorNotSupported, winble.BluetoothErrorTransportNotSupported:
			return ErrNoLowEnergy
		}
		return fmt.Errorf("Bluetooth scan stopped with error %d", code)
	}
}

func readAdvertisement(args *advertisement.BluetoothLEAdvertisementReceivedEventArgs) (uint64, sighting) {
	addr, err := args.GetBluetoothAddress()
	if err != nil {
		return 0, sighting{}
	}
	rssi, _ := args.GetRawSignalStrengthInDBm()
	s := sighting{rssi: int(rssi)}
	adv, err := args.GetAdvertisement()
	if err != nil {
		return addr, s
	}
	defer adv.Release()
	s.name, _ = adv.GetLocalName()
	ids, err := adv.GetServiceUuids()
	if err != nil || ids == nil {
		return addr, s
	}
	defer ids.Release()
	n, _ := ids.GetSize()
	for i := uint32(0); i < n; i++ {
		// The binding has no room for a GUID result, so call the method directly.
		var g syscall.GUID
		hr, _, _ := syscall.SyscallN(ids.VTable().GetAt, uintptr(unsafe.Pointer(ids)), uintptr(i), uintptr(unsafe.Pointer(&g)))
		if hr == 0 && bluetooth.GUIDToUUID(g) == printerService {
			s.service = true
		}
	}
	return addr, s
}

func addrText(a uint64) string {
	parts := make([]string, 6)
	for i := range parts {
		parts[i] = fmt.Sprintf("%02X", byte(a>>(40-8*i)))
	}
	return strings.Join(parts, ":")
}

// scanBLE lists devices that advertise a name, until the context ends.
func scanBLE(ctx context.Context) ([]printers.Device, error) {
	if err := checkRadio(ctx); err != nil {
		if ctx.Err() != nil {
			return nil, nil
		}
		return nil, err
	}
	found := map[uint64]sighting{}
	err := watchBLE(ctx, func(addr uint64, s sighting) {
		old := found[addr]
		if s.name == "" {
			s.name = old.name
		}
		s.service = s.service || old.service
		found[addr] = s
	})
	if err == nil && len(found) == 0 {
		// Some USB adapters stop receiving until they are restarted. There is
		// nearly always some other device around that is heard.
		err = ErrNoSignals
	}
	var out []printers.Device
	for addr, s := range found {
		m := modelFromName(s.name)
		if s.name == "" && !s.service {
			continue
		}
		d := printers.Device{ID: blePrefix + addrText(addr), Name: s.name, Kind: printers.KindBLE,
			Model: m, RSSI: s.rssi, Likely: m != "" || s.service}
		if d.Name == "" {
			d.Name = "NIIMBOT"
		}
		out = append(out, d)
	}
	return out, err
}

// bleLink is an open Bluetooth LE connection as a byte stream.
type bleLink struct {
	dev    bluetooth.Device
	char   bluetooth.DeviceCharacteristic
	in     chan []byte
	rest   []byte
	closed chan struct{}
	once   sync.Once
	mu     sync.RWMutex // held for reading while Windows calls run
	gone   bool
}

// openBLE connects to an address. Pairing is not needed.
func openBLE(ctx context.Context, addr string) (io.ReadWriteCloser, error) {
	mac, err := bluetooth.ParseMAC(addr)
	if err != nil {
		return nil, ErrUnknownPrinter
	}
	if err := checkRadio(ctx); err != nil {
		return nil, err
	}
	// Windows only connects to devices it has heard of lately. A printer that
	// is off, or connected to a phone, does not advertise.
	heard, signals := false, false
	look, stop := context.WithTimeout(ctx, 8*time.Second)
	err = watchBLE(look, func(a uint64, _ sighting) {
		signals = true
		if strings.EqualFold(addrText(a), addr) {
			heard = true
			stop()
		}
	})
	stop()
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if !heard && !signals {
		return nil, ErrNoSignals
	}
	if !heard {
		return nil, ErrNotFound
	}
	type result struct {
		l   *bleLink
		err error
	}
	// The Windows calls cannot be interrupted. When the caller gives up, the
	// goroutine closes what it gets and ends with the Windows timeouts.
	done := make(chan result, 1)
	go func() {
		var r result
		for try := 0; try < 3; try++ {
			r.l, r.err = dialBLE(mac)
			if r.err != nil && r.l != nil { // the bindings failed half way
				r.l.Close()
				r.l = nil
			}
			if r.err == nil || ctx.Err() != nil || errors.Is(r.err, ErrNotPrinter) {
				break
			}
			time.Sleep(500 * time.Millisecond) // the first try after a scan often fails
		}
		done <- r
	}()
	select {
	case r := <-done:
		if r.err != nil {
			return nil, r.err
		}
		return r.l, nil
	case <-ctx.Done():
		go func() {
			if r := <-done; r.l != nil {
				r.l.Close()
			}
		}()
		return nil, ctx.Err()
	}
}

func dialBLE(mac bluetooth.MAC) (l *bleLink, err error) {
	defer guard(&err)
	l = &bleLink{in: make(chan []byte, 256), closed: make(chan struct{})}
	var ready atomic.Bool // l.dev is set
	a := &bluetooth.Adapter{}
	a.SetConnectHandler(func(_ bluetooth.Device, connected bool) {
		if !connected && ready.Load() {
			go l.Close()
		}
	})
	l.dev, err = a.Connect(bluetooth.Address{MACAddress: bluetooth.MACAddress{MAC: mac}}, bluetooth.ConnectionParams{})
	if err != nil {
		return nil, fmt.Errorf("Bluetooth connection failed: %w", err)
	}
	ready.Store(true)
	if l.char, err = findCharacteristic(l.dev); err == nil {
		err = l.char.EnableNotifications(func(b []byte) {
			select {
			case l.in <- slices.Clone(b):
			case <-l.closed:
			default: // nobody reads, which only happens when closing
			}
		})
	}
	if err != nil {
		l.Close()
		if errors.Is(err, ErrNotPrinter) {
			return nil, err
		}
		return nil, fmt.Errorf("Bluetooth connection failed: %w", err)
	}
	speedUp(l.dev)
	// The packet size is agreed on shortly after connecting.
	for i := 0; i < 20 && l.chunk() <= 20; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	return l, nil
}

// speedUp asks for a fast connection. Windows starts with a slow one that saves
// power, and a label has one packet for each row. Windows 10 does not know this
// request; the printer works without it.
func speedUp(dev bluetooth.Device) {
	var ignored error
	defer guard(&ignored) // the binding panics where the interface is missing
	_ = dev.RequestConnectionParams(bluetooth.ConnectionParams{Priority: bluetooth.ConnectionPriorityThroughput})
}

// findCharacteristic looks for the one that takes writes without response and
// sends notifications, in the usual printer service first.
func findCharacteristic(dev bluetooth.Device) (bluetooth.DeviceCharacteristic, error) {
	const need = uint32(genericattributeprofile.GattCharacteristicPropertiesNotify |
		genericattributeprofile.GattCharacteristicPropertiesWriteWithoutResponse)
	services, err := dev.DiscoverServices(nil)
	if err != nil {
		return bluetooth.DeviceCharacteristic{}, err
	}
	slices.SortStableFunc(services, func(a, b bluetooth.DeviceService) int {
		switch {
		case a.UUID() == printerService && b.UUID() != printerService:
			return -1
		case b.UUID() == printerService && a.UUID() != printerService:
			return 1
		}
		return 0
	})
	for _, s := range services {
		if s.UUID().Is16Bit() {
			continue // standard services
		}
		chars, err := s.DiscoverCharacteristics(nil)
		if err != nil {
			continue
		}
		for _, c := range chars {
			if c.Properties()&need == need {
				return c, nil
			}
		}
	}
	return bluetooth.DeviceCharacteristic{}, ErrNotPrinter
}

// chunk is the number of bytes that fit into one write.
func (l *bleLink) chunk() int {
	mtu, err := l.char.GetMTU()
	if err != nil || mtu < 23 {
		return 20
	}
	return int(mtu) - 3
}

func (l *bleLink) Read(b []byte) (int, error) {
	if len(l.rest) == 0 {
		select {
		case l.rest = <-l.in:
		case <-l.closed:
			return 0, io.EOF
		}
	}
	n := copy(b, l.rest)
	l.rest = l.rest[n:]
	return n, nil
}

func (l *bleLink) Write(b []byte) (int, error) {
	done := make(chan error, 1)
	go func() { done <- l.write(b) }()
	t := time.NewTimer(5 * time.Second)
	defer t.Stop()
	select {
	case err := <-done:
		if err != nil {
			return 0, err
		}
		return len(b), nil
	case <-l.closed:
		return 0, io.ErrClosedPipe
	case <-t.C:
		return 0, errTimeout
	}
}

func (l *bleLink) write(b []byte) (err error) {
	defer guard(&err)
	l.mu.RLock()
	defer l.mu.RUnlock()
	if l.gone {
		return io.ErrClosedPipe
	}
	for len(b) > 0 {
		n := min(len(b), l.chunk())
		if _, err := l.char.WriteWithoutResponse(b[:n]); err != nil {
			return err
		}
		b = b[n:]
	}
	return nil
}

// Close ends the connection. The Windows objects go away in the background,
// after the last running call.
func (l *bleLink) Close() error {
	l.once.Do(func() {
		close(l.closed)
		go func() {
			var ignored error
			defer guard(&ignored)
			l.mu.Lock()
			defer l.mu.Unlock()
			l.gone = true
			if ok, _ := l.dev.Connected(); ok && l.char != (bluetooth.DeviceCharacteristic{}) {
				_ = l.char.EnableNotifications(nil)
			}
			_ = l.dev.Disconnect()
		}()
	})
	return nil
}
