//go:build !windows

package main

import "errors"

var errRemoteIPSecret = errors.New("almacenamiento de credenciales de Windows no disponible")

func protectRemoteIPPassword(string, string) ([]byte, error)   { return nil, errRemoteIPSecret }
func unprotectRemoteIPPassword([]byte, string) (string, error) { return "", errRemoteIPSecret }
