package client

import "golang.org/x/sys/windows"

func openLib(name string) (uintptr, error) { h, e := windows.LoadLibrary(name); return uintptr(h), e }
