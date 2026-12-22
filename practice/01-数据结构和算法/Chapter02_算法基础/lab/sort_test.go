package main

import (
	"math/rand"
	"slices"
	"sort"
	"testing"
	"time"
)

// TestInsertSort_Ascending 验证 insertSort 把切片原地排成升序。
func TestInsertSort_Ascending(t *testing.T) {
	tests := []struct {
		name string
		in   []int
		want []int
	}{
		{name: "空切片", in: nil, want: nil},
		{name: "单元素", in: []int{7}, want: []int{7}},
		{name: "已排序", in: []int{1, 2, 3, 4}, want: []int{1, 2, 3, 4}},
		{name: "逆序", in: []int{4, 3, 2, 1}, want: []int{1, 2, 3, 4}},
		{name: "重复元素", in: []int{2, 1, 2, 1, 2}, want: []int{1, 1, 2, 2, 2}},
		{name: "含负数", in: []int{-1, 3, -5, 0}, want: []int{-5, -1, 0, 3}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := slices.Clone(tt.in)
			insertSort(got)
			if !slices.Equal(got, tt.want) {
				t.Fatalf("insertSort(%v) = %v; want %v", tt.in, got, tt.want)
			}
		})
	}
}

// TestInsertSort_MatchesStdlibOnRandom100 用时间种子的随机 100 个整数，
// 验证 insertSort 的结果与标准库 sort.Ints 完全一致（顺序与元素集合都不丢）。
func TestInsertSort_MatchesStdlibOnRandom100(t *testing.T) {
	const n = 100
	seed := time.Now().UnixNano()
	t.Logf("seed=%d", seed) // 失败时用该数字复现：临时改成 rand.New(rand.NewSource(<上面的 seed>))
	r := rand.New(rand.NewSource(seed))
	in := make([]int, n)
	for i := range in {
		in[i] = r.Intn(2001) - 1000 // [-1000, 1000]，覆盖负数与重复值
	}

	want := slices.Clone(in)
	sort.Ints(want)

	got := slices.Clone(in)
	insertSort(got)

	if !slices.Equal(got, want) {
		t.Fatalf("seed=%d insertSort 与 sort.Ints 结果不一致\ninput: %v\n got: %v\nwant: %v", seed, in, got, want)
	}
}

// TestMergeSort_Ascending 验证 mergeSort 把切片原地排成升序。
func TestMergeSort_Ascending(t *testing.T) {
	tests := []struct {
		name string
		in   []int
		want []int
	}{
		{name: "空切片", in: nil, want: nil},
		{name: "单元素", in: []int{7}, want: []int{7}},
		{name: "已排序", in: []int{1, 2, 3, 4}, want: []int{1, 2, 3, 4}},
		{name: "逆序", in: []int{4, 3, 2, 1}, want: []int{1, 2, 3, 4}},
		{name: "重复元素", in: []int{2, 1, 2, 1, 2}, want: []int{1, 1, 2, 2, 2}},
		{name: "含负数", in: []int{-1, 3, -5, 0}, want: []int{-5, -1, 0, 3}},
		{name: "奇数长度乱序", in: []int{3, 1, 2}, want: []int{1, 2, 3}},
		{name: "偶数长度乱序", in: []int{3, 1, 4, 2}, want: []int{1, 2, 3, 4}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := slices.Clone(tt.in)
			mergeSort(got)
			if !slices.Equal(got, tt.want) {
				t.Fatalf("mergeSort(%v) = %v; want %v", tt.in, got, tt.want)
			}
		})
	}
}

// TestMergeSort_MatchesStdlibOnRandom100 用时间种子的随机 100 个整数，
// 验证 mergeSort 的结果与标准库 sort.Ints 完全一致（顺序与元素集合都不丢）。
func TestMergeSort_MatchesStdlibOnRandom100(t *testing.T) {
	const n = 100
	seed := time.Now().UnixNano()
	t.Logf("seed=%d", seed) // 失败时用该数字复现：临时改成 rand.New(rand.NewSource(<上面的 seed>))
	r := rand.New(rand.NewSource(seed))
	in := make([]int, n)
	for i := range in {
		in[i] = r.Intn(2001) - 1000 // [-1000, 1000]，覆盖负数与重复值
	}

	want := slices.Clone(in)
	sort.Ints(want)

	got := slices.Clone(in)
	mergeSort(got)

	if !slices.Equal(got, want) {
		t.Fatalf("seed=%d mergeSort 与 sort.Ints 结果不一致\ninput: %v\n got: %v\nwant: %v", seed, in, got, want)
	}
}
