package main

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strings"
	"syscall"
	"unsafe"

	rl "github.com/gen2brain/raylib-go/raylib"
	"golang.org/x/sys/windows"
)

var (
	rawUser32       = windows.NewLazySystemDLL("user32.dll")
	rawComctl32     = windows.NewLazySystemDLL("comctl32.dll")
	rawDeviceList   = rawUser32.NewProc("GetRawInputDeviceList")
	rawDeviceInfo   = rawUser32.NewProc("GetRawInputDeviceInfoW")
	rawGetInput     = rawUser32.NewProc("GetRawInputData")
	rawRegister     = rawUser32.NewProc("RegisterRawInputDevices")
	rawSetSubclass  = rawComctl32.NewProc("SetWindowSubclass")
	rawDropSubclass = rawComctl32.NewProc("RemoveWindowSubclass")
	rawNextSubclass = rawComctl32.NewProc("DefSubclassProc")
	rawForeground   = rawUser32.NewProc("GetForegroundWindow")
	volumeSetHook   = rawUser32.NewProc("SetWindowsHookExW")
	volumeDropHook  = rawUser32.NewProc("UnhookWindowsHookEx")
	volumeNextHook  = rawUser32.NewProc("CallNextHookEx")
	currentModule   = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW")
)

type rawListEntry struct {
	handle uintptr
	kind   uint32
}

type rawRegistration struct {
	page, usage uint16
	flags       uint32
	window      uintptr
}

type rawUSBInput struct {
	window, callback   uintptr
	devices            map[uintptr]usbInterface
	paths              map[string]bool
	registered         map[[2]uint16]bool
	events             []usbInputEvent
	lastReport         map[uintptr]map[byte]string
	keysDown           map[uintptr]map[uint16]bool
	dirty              bool
	blockVolume        bool
	volumeHook         uintptr
	volumeHookCallback uintptr
	volumeHookError    error
}

func (u *rawUSBInput) open() error {
	u.window = uintptr(rl.GetWindowHandle())
	if u.window == 0 {
		return fmt.Errorf("ventana de Windows no disponible")
	}
	u.callback = syscall.NewCallback(u.windowProc)
	ok, _, err := rawSetSubclass.Call(u.window, u.callback, 1, 0)
	if ok == 0 {
		u.window = 0
		return err
	}
	u.registered = make(map[[2]uint16]bool)
	u.lastReport = make(map[uintptr]map[byte]string)
	u.keysDown = make(map[uintptr]map[uint16]bool)
	return u.refresh()
}

func (u *rawUSBInput) close() {
	u.setVolumeBlock(false)
	if u.window == 0 {
		return
	}
	for pair := range u.registered {
		u.register(rawRegistration{page: pair[0], usage: pair[1], flags: 1})
	}
	rawDropSubclass.Call(u.window, u.callback, 1)
}

func enumerateUSBInput() (map[uintptr]usbInterface, error) {
	entrySize := unsafe.Sizeof(rawListEntry{})
	for attempt := 0; attempt < 3; attempt++ {
		var count uint32
		if result, _, err := rawDeviceList.Call(0, uintptr(unsafe.Pointer(&count)), entrySize); uint32(result) == ^uint32(0) {
			return nil, err
		}
		devices := make(map[uintptr]usbInterface)
		if count == 0 {
			return devices, nil
		}
		entries := make([]rawListEntry, count)
		got, _, err := rawDeviceList.Call(uintptr(unsafe.Pointer(&entries[0])), uintptr(unsafe.Pointer(&count)), entrySize)
		if uint32(got) == ^uint32(0) {
			if err == windows.ERROR_INSUFFICIENT_BUFFER {
				continue
			}
			return nil, err
		}
		for _, entry := range entries[:got] {
			device, ok := readUSBInterface(entry)
			if ok {
				devices[entry.handle] = device
			}
		}
		return devices, nil
	}
	return nil, fmt.Errorf("la lista HID está cambiando")
}

func readUSBInterface(entry rawListEntry) (usbInterface, bool) {
	const deviceName = 0x20000007
	const deviceInfo = 0x2000000b
	var count uint32
	got, _, _ := rawDeviceInfo.Call(entry.handle, deviceName, 0, uintptr(unsafe.Pointer(&count)))
	if uint32(got) == ^uint32(0) || count == 0 {
		return usbInterface{}, false
	}
	name := make([]uint16, count)
	got, _, _ = rawDeviceInfo.Call(entry.handle, deviceName, uintptr(unsafe.Pointer(&name[0])), uintptr(unsafe.Pointer(&count)))
	path := strings.ToUpper(windows.UTF16ToString(name))
	if uint32(got) == ^uint32(0) || !strings.HasPrefix(path, `\\?\HID#`) {
		return usbInterface{}, false
	}
	d := usbInterface{path: path, page: 1, usage: 6}
	switch entry.kind {
	case 0:
		// Mouse registration would also compete with the window toolkit.
		return usbInterface{}, false
	case 1:
		return d, true
	case 2:
		var info [32]byte
		size := uint32(len(info))
		binary.LittleEndian.PutUint32(info[:4], size)
		got, _, _ = rawDeviceInfo.Call(entry.handle, deviceInfo, uintptr(unsafe.Pointer(&info[0])), uintptr(unsafe.Pointer(&size)))
		if uint32(got) == ^uint32(0) {
			return usbInterface{}, false
		}
		d.page = binary.LittleEndian.Uint16(info[20:22])
		d.usage = binary.LittleEndian.Uint16(info[22:24])
		return d, d.page != 0 && d.usage != 0
	}
	return usbInterface{}, false
}

func (u *rawUSBInput) register(reg rawRegistration) error {
	ok, _, err := rawRegister.Call(uintptr(unsafe.Pointer(&reg)), 1, unsafe.Sizeof(reg))
	if ok == 0 {
		return err
	}
	return nil
}

func (u *rawUSBInput) watch(paths map[string]bool) error {
	u.paths = paths
	wanted := make(map[[2]uint16]bool)
	for _, d := range u.devices {
		if paths[d.path] {
			wanted[[2]uint16{d.page, d.usage}] = true
		}
	}
	for pair := range wanted {
		if !u.registered[pair] {
			const deviceNotify = 0x2000
			if err := u.register(rawRegistration{pair[0], pair[1], deviceNotify, u.window}); err != nil {
				return err
			}
			u.registered[pair] = true
		}
	}
	for pair := range u.registered {
		if !wanted[pair] {
			if err := u.register(rawRegistration{page: pair[0], usage: pair[1], flags: 1}); err != nil {
				return err
			}
			delete(u.registered, pair)
		}
	}
	return nil
}

func (u *rawUSBInput) refresh() error {
	devices, err := enumerateUSBInput()
	if err != nil {
		return err
	}
	u.devices = devices
	for handle := range u.lastReport {
		if _, connected := devices[handle]; !connected {
			delete(u.lastReport, handle)
		}
	}
	for handle := range u.keysDown {
		if _, connected := devices[handle]; !connected {
			delete(u.keysDown, handle)
		}
	}
	u.dirty = false
	return nil
}

func (u *rawUSBInput) canBlockVolume() bool { return u.window != 0 }

func (u *rawUSBInput) setVolumeBlock(enabled bool) {
	enabled = enabled && u.canBlockVolume()
	if enabled == u.blockVolume {
		return
	}
	u.blockVolume = enabled
	if !enabled {
		if u.volumeHook != 0 {
			if removed, _, _ := volumeDropHook.Call(u.volumeHook); removed != 0 {
				u.volumeHook = 0
			}
		}
		return
	}
	if u.volumeHook != 0 {
		return
	}
	if u.volumeHookCallback == 0 {
		u.volumeHookCallback = syscall.NewCallback(u.volumeKeyboardProc)
	}
	module, _, _ := currentModule.Call(0)
	hook, _, err := volumeSetHook.Call(13, u.volumeHookCallback, module, 0) // WH_KEYBOARD_LL
	u.volumeHook = hook
	u.volumeHookError = nil
	if hook == 0 {
		u.volumeHookError = err
	}
}

func (u *rawUSBInput) volumeKeyboardProc(code int32, message uintptr, key *uint32) uintptr {
	// KBDLLHOOKSTRUCT starts with vkCode. Raw Input still handles device reports.
	if code == 0 && u.blockVolume && key != nil && isVolumeMessage(message, uintptr(*key), 0) {
		foreground, _, _ := rawForeground.Call()
		if foreground == u.window {
			return 1
		}
	}
	result, _, _ := volumeNextHook.Call(0, uintptr(code), message, uintptr(unsafe.Pointer(key)))
	return result
}

func isVolumeMessage(message, wParam, lParam uintptr) bool {
	switch message {
	case 0x0319: // WM_APPCOMMAND; the high word also contains the input source.
		command := (lParam >> 16) & 0x0fff
		return command >= 8 && command <= 10 // Mute, Volume Down, Volume Up.
	case 0x0100, 0x0101, 0x0104, 0x0105: // WM_KEYDOWN/UP, WM_SYSKEYDOWN/UP.
		return wParam >= 0xad && wParam <= 0xaf // VK_VOLUME_MUTE through VK_VOLUME_UP.
	}
	return false
}

func (u *rawUSBInput) windowProc(window, message, wParam, lParam, _, _ uintptr) uintptr {
	if u.blockVolume && isVolumeMessage(message, wParam, lParam) {
		foreground, _, _ := rawForeground.Call()
		if foreground == window {
			if message == 0x0319 {
				return 1 // WM_APPCOMMAND requires TRUE when handled.
			}
			return 0
		}
	}
	switch message {
	case 0x0008: // WM_KILLFOCUS
		clear(u.keysDown)
		clear(u.lastReport)
	case 0x00fe: // WM_INPUT_DEVICE_CHANGE
		u.dirty = true
		delete(u.lastReport, lParam)
		delete(u.keysDown, lParam)
	case 0x00ff: // WM_INPUT
		u.readInput(lParam)
	}
	result, _, _ := rawNextSubclass.Call(window, message, wParam, lParam)
	return result
}

func (u *rawUSBInput) boundKeyDown(bindings [3]usbEvent) bool {
	for handle, keys := range u.keysDown {
		if len(keys) == 0 {
			continue
		}
		device := u.devices[handle]
		for key := range keys {
			event := usbEvent{device.path, fmt.Sprintf("Tecla %03X", key)}
			for _, binding := range bindings {
				if event == binding {
					return true
				}
			}
		}
	}
	return false
}

func (u *rawUSBInput) emit(d usbInterface, code string, repeat bool) {
	if len(u.events) < 256 {
		u.events = append(u.events, usbInputEvent{usbEvent{d.path, code}, repeat})
	}
}

func (u *rawUSBInput) readInput(message uintptr) {
	const input = 0x10000003
	header := 8 + 2*unsafe.Sizeof(uintptr(0))
	var size uint32
	got, _, _ := rawGetInput.Call(message, input, 0, uintptr(unsafe.Pointer(&size)), header)
	if got != 0 || size < uint32(header) || size > 65536 {
		return
	}
	data := make([]byte, size)
	got, _, _ = rawGetInput.Call(message, input, uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(&size)), header)
	if got != uintptr(len(data)) {
		return
	}
	handle := *(*uintptr)(unsafe.Pointer(&data[8]))
	d, exists := u.devices[handle]
	if !exists || !u.paths[d.path] {
		return
	}
	body := data[header:]
	switch binary.LittleEndian.Uint32(data[:4]) {
	case 1:
		if len(body) < 16 {
			return
		}
		key := binary.LittleEndian.Uint16(body[6:8])
		flags := binary.LittleEndian.Uint16(body[2:4])
		if key == 0 || key == 255 {
			return
		}
		keys := u.keysDown[handle]
		if keys == nil {
			keys = make(map[uint16]bool)
			u.keysDown[handle] = keys
		}
		key |= (flags & 6) << 8
		if flags&1 != 0 {
			delete(keys, key)
		} else if !keys[key] {
			keys[key] = true
			u.emit(d, fmt.Sprintf("Tecla %03X", key), false)
		}
	case 2:
		if len(body) < 8 {
			return
		}
		length := int(binary.LittleEndian.Uint32(body[:4]))
		count := int(binary.LittleEndian.Uint32(body[4:8]))
		reports := body[8:]
		if length < 2 || count < 0 || count > len(reports)/length {
			return
		}
		previous := u.lastReport[handle]
		if previous == nil {
			previous = make(map[byte]string)
			u.lastReport[handle] = previous
		}
		for i := 0; i < count; i++ {
			report := reports[i*length : (i+1)*length]
			active := false
			for _, value := range report[1:] {
				active = active || value != 0
			}
			if !active {
				delete(previous, report[0])
				continue
			}
			code := "HID " + strings.ToUpper(hex.EncodeToString(report))
			u.emit(d, code, code == previous[report[0]])
			previous[report[0]] = code
		}
	}
}
