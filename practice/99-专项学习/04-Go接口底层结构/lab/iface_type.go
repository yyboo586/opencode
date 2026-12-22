package main

import (
	"reflect"
	"unsafe"
)

func ifaceOrEface(i interface{}) string {
	t := reflect.TypeOf(i)
	if t.NumMethod() > 0 {
		return "iface"
	}
	return "eface"
}

func ifaceOrEface2(i interface{}) string {
	type eface struct {
		_type uintptr
		data  uintptr
	}

	p := (*eface)(unsafe.Pointer(&i))
	if *(*uintptr)(unsafe.Pointer(p._type)) != 0 {
		return "eface"
	}
	return "iface"
}
