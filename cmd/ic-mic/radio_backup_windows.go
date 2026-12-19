package main

import (
	"fmt"
	"unsafe"

	rl "github.com/gen2brain/raylib-go/raylib"
	"golang.org/x/sys/windows"
)

type backupFileDialog struct {
	size                         uint32
	owner, instance              uintptr
	filter, customFilter         *uint16
	maxCustomFilter, filterIndex uint32
	file                         *uint16
	maxFile                      uint32
	fileTitle                    *uint16
	maxFileTitle                 uint32
	directory, title             *uint16
	flags                        uint32
	fileOffset, extensionOffset  uint16
	defaultExtension             *uint16
	customData, hook             uintptr
	template                     *uint16
	reserved                     uintptr
	reservedFlags, extendedFlags uint32
}

func chooseRadioBackup(save bool) (string, error) {
	dll := windows.NewLazySystemDLL("comdlg32.dll")
	name := "GetOpenFileNameW"
	title := "Abrir copia de la emisora"
	flags := uint32(0x80000 | 0x800 | 0x8 | 0x4) // Explorer, existing path, no directory change, hide read-only.
	var filename [32768]uint16
	if save {
		name, title = "GetSaveFileNameW", "Guardar copia de la emisora"
		flags |= 0x2 // Confirm overwrite.
		copy(filename[:], windows.StringToUTF16("IC-RADIO-copia-emisora.json"))
	} else {
		flags |= 0x1000 // Existing file.
	}
	filter := append(windows.StringToUTF16("Copia de emisora (*.json)"), windows.StringToUTF16("*.json")...)
	filter = append(filter, 0)
	dialog := backupFileDialog{
		owner: uintptr(rl.GetWindowHandle()), filter: &filter[0], filterIndex: 1,
		file: &filename[0], maxFile: uint32(len(filename)), title: windows.StringToUTF16Ptr(title),
		flags: flags, defaultExtension: windows.StringToUTF16Ptr("json"),
	}
	dialog.size = uint32(unsafe.Sizeof(dialog))
	ok, _, _ := dll.NewProc(name).Call(uintptr(unsafe.Pointer(&dialog)))
	if ok != 0 {
		return windows.UTF16ToString(filename[:]), nil
	}
	code, _, _ := dll.NewProc("CommDlgExtendedError").Call()
	if code != 0 {
		return "", fmt.Errorf("no se pudo abrir el selector de archivos (%X)", code)
	}
	return "", nil
}
