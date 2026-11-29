package main

import (
	"errors"
	"flag"
	"fmt"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/update"
	"golang.org/x/sys/windows"
)

func main() {
	target := flag.String("target", "", "portable installation")
	source := flag.String("source", "", "staged version")
	work := flag.String("work", "", "staging directory")
	pid := flag.Uint("pid", 0, "IC-RADIO process ID")
	flag.Parse()
	err := waitForRadio(uint32(*pid))
	if err == nil {
		err = update.Apply(*target, *source, *work)
	}
	if err != nil {
		message, _ := windows.UTF16PtrFromString(err.Error())
		title, _ := windows.UTF16PtrFromString("IC-RADIO Updater")
		windows.MessageBox(0, message, title, windows.MB_OK|windows.MB_ICONERROR)
	}
}

func waitForRadio(pid uint32) error {
	if pid == 0 {
		return fmt.Errorf("invalid IC-RADIO process ID")
	}
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return nil
	}
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)
	result, err := windows.WaitForSingleObject(handle, uint32((90 * time.Second).Milliseconds()))
	if err != nil {
		return err
	}
	if result != windows.WAIT_OBJECT_0 {
		return fmt.Errorf("IC-RADIO did not close in time")
	}
	return nil
}
