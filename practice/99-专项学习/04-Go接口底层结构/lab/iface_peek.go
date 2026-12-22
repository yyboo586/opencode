package main

import (
	"fmt"
	"io"
	"os"
	"reflect"
	"unsafe"
)

func task0_1() {
	var i interface{} = 42

	// 强制类型转换
	type eface struct {
		_type uintptr
		data  uintptr
	}
	p := (*eface)(unsafe.Pointer(&i))
	fmt.Println(p._type)
	fmt.Println(p.data)
	printSeperator()

	// 反射
	fmt.Println(reflect.TypeOf(i))
	fmt.Println(reflect.ValueOf(i))
	fmt.Println(*(*int)(unsafe.Pointer(p.data)))
}

func task0_2() {
	var r io.Reader = &os.File{}

	type iface1 struct {
		tab  uintptr
		data uintptr
	}

	p := (*iface1)(unsafe.Pointer(&r))
	fmt.Println(p.tab)
	fmt.Println(p.data)
	printSeperator()

	type itab struct {
		inter uintptr
		_type uintptr
		hash  uintptr
		fun   [1]uintptr
	}
	type iface2 struct {
		tab  *itab
		data uintptr
	}

	p2 := (*iface2)(unsafe.Pointer(&r))
	fmt.Println(p2.tab)
	fmt.Println(p2.data)
	fmt.Println(reflect.TypeOf(r))
	fmt.Println(p2.tab._type)
}

func task0_3() {
	var i io.Reader = &os.File{}

	type itab struct {
		inter uintptr
		_type uintptr
		hash  uintptr
		fun   [1]uintptr
	}
	type iface struct {
		tab  *itab
		data uintptr
	}

	p := (*iface)(unsafe.Pointer(&i))
	// unsafe.Offsetof(p.tab.fun) 取func字段的偏移
	funcAddr := unsafe.Add(unsafe.Pointer(p.tab), unsafe.Offsetof(p.tab.fun))
	fmt.Println(*((*uintptr)(funcAddr)) != 0)
	// fmt.Println(unsafe.Add(unsafe.Pointer(p), 33) != nil)

	t := reflect.TypeOf(i)
	m, ok := t.MethodByName("Read")
	if !ok {
		fmt.Println("Method not found")
		return
	}
	fmt.Println(m, m.Name)
}
