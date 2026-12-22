package main

import "fmt"

type T struct{}

func (t *T) M() {}

type I interface {
	M()
}

func task2_1() {
	var p *T = nil
	var i1 interface{} = p
	var i2 I = p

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

	fmt.Println(p == nil)
	fmt.Println(i1 == nil)
	fmt.Println(i2 == nil)

	// i1 i2 区别是什么呢？
	// 静态类型不一样吗，i1静态类型是interface{}, i2静态类型是I
	// 所以 i1 不能直接调用 M()，必须断言为 I，才能调用M()
	// i2则可以直接调用M()
}
