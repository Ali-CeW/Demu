package niimbot

import (
	"context"
	"errors"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/saltosystems/winrt-go/windows/foundation"
	"golang.org/x/sys/windows"
)

// startWinRT makes the Windows Runtime usable from every thread that has no COM
// apartment of its own, for the life of the process.
var startWinRT = sync.OnceValue(func() error {
	p := windows.NewLazySystemDLL("ole32.dll").NewProc("CoIncrementMTAUsage")
	if err := p.Find(); err != nil {
		return err
	}
	var cookie uintptr
	if hr, _, _ := p.Call(uintptr(unsafe.Pointer(&cookie))); hr != 0 {
		return ole.NewError(hr)
	}
	return nil
})

const (
	iidAdapterStatics = "{8B02FB6A-AC4C-4741-8661-8EAB7D17EA9F}"
	iidAdapter        = "{7974F04C-5F7A-4A34-9225-A855F84B1A8B}"
	iidRadio          = "{252118DF-B33E-416A-875F-1CF38AE2D83E}"
)

// Positions in the method tables of the Windows interfaces. The first six
// entries belong to IInspectable.
const (
	slotGetDefaultAsync = 8
	slotIsLowEnergy     = 9
	slotGetRadioAsync   = 13
	slotRadioState      = 9
)

// call invokes one method of a Windows Runtime object.
func call(obj *ole.IUnknown, slot uintptr, out unsafe.Pointer) error {
	method := *(*uintptr)(unsafe.Add(unsafe.Pointer(obj.RawVTable), slot*unsafe.Sizeof(uintptr(0))))
	if hr, _, _ := syscall.SyscallN(method, uintptr(unsafe.Pointer(obj)), uintptr(out)); hr != 0 {
		return ole.NewError(hr)
	}
	return nil
}

func query(obj *ole.IUnknown, iid string) (*ole.IUnknown, error) {
	d, err := obj.QueryInterface(ole.NewGUID(iid))
	if err != nil {
		return nil, err
	}
	return &d.IUnknown, nil
}

// await waits for an asynchronous call and returns its object, which is nil
// when Windows has nothing to return.
func await(ctx context.Context, op *foundation.IAsyncOperation) (*ole.IUnknown, error) {
	u, err := query(&op.IUnknown, foundation.GUIDIAsyncInfo)
	if err != nil {
		return nil, err
	}
	defer u.Release()
	info := (*foundation.IAsyncInfo)(unsafe.Pointer(u))
	for {
		st, err := info.GetStatus()
		if err != nil {
			return nil, err
		}
		if st == foundation.AsyncStatusCompleted {
			r, err := op.GetResults()
			return (*ole.IUnknown)(r), err
		}
		if st != foundation.AsyncStatusStarted {
			return nil, errors.New("asynchronous call failed")
		}
		select {
		case <-ctx.Done():
			_ = info.Cancel()
			return nil, ctx.Err()
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// fetch runs an asynchronous getter and returns the wanted interface.
func fetch(ctx context.Context, obj *ole.IUnknown, slot uintptr, iid string) (*ole.IUnknown, error) {
	var op *foundation.IAsyncOperation
	if err := call(obj, slot, unsafe.Pointer(&op)); err != nil {
		return nil, err
	}
	defer op.Release()
	r, err := await(ctx, op)
	if err != nil || r == nil {
		return nil, err
	}
	defer r.Release()
	return query(r, iid)
}

// checkRadio tells why Bluetooth LE cannot be used, nil when it can. When
// Windows gives no clear answer it returns nil and the scan decides.
func checkRadio(ctx context.Context) error {
	if err := startWinRT(); err != nil {
		return ErrNoAdapter
	}
	ctx, stop := context.WithTimeout(ctx, 3*time.Second)
	defer stop()
	f, err := ole.RoGetActivationFactory("Windows.Devices.Bluetooth.BluetoothAdapter", ole.NewGUID(iidAdapterStatics))
	if err != nil {
		return ErrNoAdapter // Windows without Bluetooth support
	}
	defer f.Release()
	adapter, err := fetch(ctx, &f.IUnknown, slotGetDefaultAsync, iidAdapter)
	if err != nil {
		return ctx.Err()
	}
	if adapter == nil {
		return ErrNoAdapter
	}
	defer adapter.Release()
	radio, err := fetch(ctx, adapter, slotGetRadioAsync, iidRadio)
	if err != nil || radio == nil {
		return ctx.Err()
	}
	defer radio.Release()
	var state int32
	if err := call(radio, slotRadioState, unsafe.Pointer(&state)); err == nil && (state == 2 || state == 3) {
		return ErrBluetoothOff
	}
	var le byte
	if err := call(adapter, slotIsLowEnergy, unsafe.Pointer(&le)); err == nil && le == 0 {
		return ErrNoLowEnergy
	}
	return nil
}
