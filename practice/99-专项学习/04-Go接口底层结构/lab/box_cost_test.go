package main

import "testing"

func BenchmarkSmallBox(b *testing.B) {
	s := Small{X: 42}

	for i := 0; i < b.N; i++ {
		var x interface{} = s
		_ = x
	}
}

func BenchmarkSmallBoxPtr(b *testing.B) {
	s := &Small{X: 42}

	for i := 0; i < b.N; i++ {
		var x interface{} = s
		_ = x
	}
}
