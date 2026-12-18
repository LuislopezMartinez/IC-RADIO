package main

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

func protectRemoteIPPassword(password, scope string) ([]byte, error) {
	plain := []byte(password)
	defer clear(plain)
	input := windows.DataBlob{Size: uint32(len(plain)), Data: &plain[0]}
	entropy := []byte(scope)
	binding := windows.DataBlob{Size: uint32(len(entropy)), Data: &entropy[0]}
	var output windows.DataBlob
	if err := windows.CryptProtectData(&input, nil, &binding, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &output); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(output.Data))))
	return append([]byte(nil), unsafe.Slice(output.Data, output.Size)...), nil
}

func unprotectRemoteIPPassword(secret []byte, scope string) (string, error) {
	if len(secret) == 0 {
		return "", errors.New("sin contraseña guardada")
	}
	input := windows.DataBlob{Size: uint32(len(secret)), Data: &secret[0]}
	entropy := []byte(scope)
	binding := windows.DataBlob{Size: uint32(len(entropy)), Data: &entropy[0]}
	var output windows.DataBlob
	if err := windows.CryptUnprotectData(&input, nil, &binding, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &output); err != nil {
		return "", err
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(output.Data))))
	plain := unsafe.Slice(output.Data, output.Size)
	defer clear(plain)
	return string(plain), nil
}
