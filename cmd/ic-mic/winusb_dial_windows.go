package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	winUSBLibrary    = windows.NewLazySystemDLL("winusb.dll")
	winUSBInitialize = winUSBLibrary.NewProc("WinUsb_Initialize")
	winUSBFree       = winUSBLibrary.NewProc("WinUsb_Free")
	winUSBInterface  = winUSBLibrary.NewProc("WinUsb_QueryInterfaceSettings")
	winUSBQueryPipe  = winUSBLibrary.NewProc("WinUsb_QueryPipe")
	winUSBSetPolicy  = winUSBLibrary.NewProc("WinUsb_SetPipePolicy")
	winUSBRead       = winUSBLibrary.NewProc("WinUsb_ReadPipe")
	winUSBCfg        = windows.NewLazySystemDLL("cfgmgr32.dll")
	winUSBListSize   = winUSBCfg.NewProc("CM_Get_Device_Interface_List_SizeW")
	winUSBList       = winUSBCfg.NewProc("CM_Get_Device_Interface_ListW")
)

type winUSBPipe struct {
	kind       uint32
	id         byte
	packetSize uint16
	interval   byte
}

func winUSBDialDevicePaths() ([]string, error) {
	devices, err := windows.SetupDiGetClassDevsEx(nil, "USB", 0, windows.DIGCF_PRESENT|windows.DIGCF_ALLCLASSES, 0, "")
	if err != nil {
		return nil, err
	}
	defer devices.Close()
	var paths []string
	var matching, winUSBDevices int
	for i := 0; ; i++ {
		device, err := windows.SetupDiEnumDeviceInfo(devices, i)
		if errors.Is(err, windows.ERROR_NO_MORE_ITEMS) {
			break
		}
		if err != nil {
			return nil, err
		}
		instance, err := devices.DeviceInstanceID(device)
		if err != nil || !strings.HasPrefix(strings.ToUpper(instance), `USB\`+liebeWHMediaInterface+`\`) {
			continue
		}
		matching++
		service, _ := devices.DeviceRegistryProperty(device, windows.SPDRP_SERVICE)
		serviceName, _ := service.(string)
		if !strings.EqualFold(serviceName, "WinUSB") {
			continue
		}
		winUSBDevices++
		guidStrings := []string{"{A5DCBF10-6530-11D2-901F-00C04FB951ED}"}
		key, err := devices.OpenDevRegKey(device, windows.DICS_FLAG_GLOBAL, 0, windows.DIREG_DEV, registry.QUERY_VALUE)
		if err == nil {
			params := registry.Key(key)
			guidList, _, _ := params.GetStringsValue("DeviceInterfaceGUIDs")
			if single, _, err := params.GetStringValue("DeviceInterfaceGUID"); err == nil {
				guidList = append(guidList, single)
			}
			params.Close()
			guidStrings = append(guidList, guidStrings...)
		}
		for _, value := range guidStrings {
			guid, err := windows.GUIDFromString(strings.TrimSpace(value))
			if err == nil {
				paths = append(paths, winUSBPathsForInstance(guid, instance)...)
			}
		}
	}
	switch {
	case matching == 0:
		return nil, errors.New("LiebeWH desconectado")
	case matching > 1:
		return nil, errors.New("Conecta un solo mando LiebeWH para usar WinUSB")
	case winUSBDevices == 0:
		return nil, errors.New("WinUSB pendiente en 1189:8890 · interfaz MI_04")
	case len(paths) == 0:
		return nil, errors.New("Windows no publicó una ruta para la interfaz WinUSB")
	}
	return paths, nil
}

func winUSBPathsForInstance(guid windows.GUID, instance string) []string {
	id, err := windows.UTF16PtrFromString(instance)
	if err != nil {
		return nil
	}
	for i := 0; i < 2; i++ {
		var size uint32
		result, _, _ := winUSBListSize.Call(uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&guid)), uintptr(unsafe.Pointer(id)), 0)
		if result != 0 || size < 2 {
			return nil
		}
		list := make([]uint16, size)
		result, _, _ = winUSBList.Call(uintptr(unsafe.Pointer(&guid)), uintptr(unsafe.Pointer(id)), uintptr(unsafe.Pointer(&list[0])), uintptr(size), 0)
		if result == 0x1a { // CR_BUFFER_SMALL
			continue
		}
		if result != 0 {
			return nil
		}
		var paths []string
		for len(list) > 0 && list[0] != 0 {
			path := windows.UTF16ToString(list)
			paths = append(paths, path)
			for len(list) > 0 {
				value := list[0]
				list = list[1:]
				if value == 0 {
					break
				}
			}
		}
		return paths
	}
	return nil
}

func openWinUSBDial(paths []string) (windows.Handle, uintptr, error) {
	var lastErr error
	for _, path := range paths {
		name, err := windows.UTF16PtrFromString(path)
		if err != nil {
			lastErr = err
			continue
		}
		file, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
		if err != nil {
			lastErr = err
			continue
		}
		var iface uintptr
		ok, _, err := winUSBInitialize.Call(uintptr(file), uintptr(unsafe.Pointer(&iface)))
		if ok != 0 {
			return file, iface, nil
		}
		windows.CloseHandle(file)
		lastErr = err
	}
	return windows.InvalidHandle, 0, fmt.Errorf("No se pudo abrir WinUSB: %w", lastErr)
}

func winUSBDialInputPipe(iface uintptr) (winUSBPipe, error) {
	var descriptor [9]byte
	ok, _, err := winUSBInterface.Call(iface, 0, uintptr(unsafe.Pointer(&descriptor[0])))
	if ok == 0 {
		return winUSBPipe{}, fmt.Errorf("No se pudo consultar la interfaz WinUSB: %w", err)
	}
	for index := byte(0); index < descriptor[4]; index++ {
		var pipe winUSBPipe
		ok, _, _ := winUSBQueryPipe.Call(iface, 0, uintptr(index), uintptr(unsafe.Pointer(&pipe)))
		if ok != 0 && pipe.kind == 3 && pipe.id&0x80 != 0 && pipe.packetSize >= 4 {
			return pipe, nil
		}
	}
	return winUSBPipe{}, errors.New("WinUSB no encontró un endpoint de entrada por interrupciones")
}

func readWinUSBDial(ctx context.Context, session *winUSBDialSession) error {
	paths, err := winUSBDialDevicePaths()
	if err != nil {
		return err
	}
	file, iface, err := openWinUSBDial(paths)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(file)
	defer winUSBFree.Call(iface)
	pipe, err := winUSBDialInputPipe(iface)
	if err != nil {
		return err
	}
	timeout := uint32(200)
	ok, _, err := winUSBSetPolicy.Call(iface, uintptr(pipe.id), 3, 4, uintptr(unsafe.Pointer(&timeout)))
	if ok == 0 {
		return fmt.Errorf("No se pudo configurar la espera de WinUSB: %w", err)
	}

	session.setStatus(winUSBDialStatus{connected: true, message: "LiebeWH conectado por WinUSB · interfaz MI_04"})
	buffer := make([]byte, pipe.packetSize)
	var previous string
	for ctx.Err() == nil {
		var size uint32
		ok, _, err := winUSBRead.Call(iface, uintptr(pipe.id), uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)), uintptr(unsafe.Pointer(&size)), 0)
		if ok == 0 {
			if errors.Is(err, windows.ERROR_SEM_TIMEOUT) || errors.Is(err, windows.ERROR_TIMEOUT) {
				continue
			}
			return fmt.Errorf("Lectura WinUSB interrumpida: %w", err)
		}
		code := winUSBReport(buffer[:size])
		if code != "" {
			select {
			case session.events <- usbInputEvent{usbEvent{winUSBDialPath, code}, code == previous}:
			default:
			}
		}
		previous = code
	}
	return ctx.Err()
}
