package main

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

// maxSubarrayCases 是各解法共用的测试用例。
// 所有输入都非空，即解一定存在（子数组至少包含一个元素）。
var maxSubarrayCases = []struct {
	name string
	in   []int
	want int
}{
	{name: "单元素正数", in: []int{7}, want: 7},
	{name: "单元素负数", in: []int{-5}, want: -5},
	{name: "单元素零", in: []int{0}, want: 0},
	{name: "全负数", in: []int{-3, -1, -4, -2}, want: -1},
	{name: "全正数", in: []int{1, 2, 3, 4}, want: 10},
	{name: "最优包含末尾元素", in: []int{1, 2, 3, 100}, want: 106},
	{name: "全零", in: []int{0, 0, 0}, want: 0},
	{name: "经典跨中点", in: []int{-2, 1, -3, 4, -1, 2, 1, -5, 4}, want: 6},
	{name: "最小跨中点", in: []int{3, -1, 3}, want: 5},
	{name: "最优在左半", in: []int{4, -1, 2, -10, 1, 1}, want: 5},
	{name: "最优在右半", in: []int{1, 2, 3, -100, 4, 5, 6}, want: 15},
	{name: "整段最优", in: []int{4, -1, 2}, want: 5},
	{name: "并列最优取最短", in: []int{2, -1, 1}, want: 2},
	{name: "正负交替", in: []int{1, -1, 1, -1, 1}, want: 1},
	{name: "负数夹正数", in: []int{-100, 1, 2, 3, -100}, want: 6},
	{name: "含零", in: []int{-1, 0, -1}, want: 0},
	{name: "两元素", in: []int{2, -1}, want: 2},
	{name: "两元素全负", in: []int{-2, -1}, want: -1},
	{name: "局部最优不是整段", in: []int{5, -10, 6}, want: 6},
	{name: "重复值", in: []int{2, 2, -1, 2, 2}, want: 7},
}

// TestMaxSubarraySum_BruteForceMatchesKadane 验证暴力解法与标准 Kadane 解法一致。
func TestMaxSubarraySum_BruteForceMatchesKadane(t *testing.T) {
	for _, tt := range maxSubarrayCases {
		t.Run(tt.name, func(t *testing.T) {
			gotMax, gotStart, gotEnd := maxSubarraySumBruteForce(tt.in)
			wantMax, wantStart, wantEnd := maxSubarraySumKadane(tt.in)
			assertMaxSubarrayResult(t, "maxSubarraySumBruteForce", tt.in, tt.want,
				gotMax, gotStart, gotEnd, wantMax, wantStart, wantEnd)
		})
	}
}

// TestMaxSubarraySum_QuadraticMatchesKadane 验证 O(n²) 解法与标准 Kadane 解法一致。
func TestMaxSubarraySum_QuadraticMatchesKadane(t *testing.T) {
	for _, tt := range maxSubarrayCases {
		t.Run(tt.name, func(t *testing.T) {
			gotMax, gotStart, gotEnd := maxSubarraySumQuadratic(tt.in)
			wantMax, wantStart, wantEnd := maxSubarraySumKadane(tt.in)
			assertMaxSubarrayResult(t, "maxSubarraySumQuadratic", tt.in, tt.want,
				gotMax, gotStart, gotEnd, wantMax, wantStart, wantEnd)
		})
	}
}

// TestMaxSubarraySum_RandomBruteForceMatchesKadane 用随机数据验证暴力解法与 Kadane 一致。
// 随机种子取当前时间，失败时可用日志中的 seed 复现。
func TestMaxSubarraySum_RandomBruteForceMatchesKadane(t *testing.T) {
	const (
		caseCount  = 20
		caseLen    = 100
		valueBound = 100 // 元素范围 [-100, 100]
	)

	seed := time.Now().UnixNano()
	t.Logf("random seed = %d", seed)
	r := rand.New(rand.NewPCG(uint64(seed), uint64(seed>>32)))

	for i := 0; i < caseCount; i++ {
		arr := make([]int, caseLen)
		for j := range arr {
			arr[j] = r.IntN(2*valueBound+1) - valueBound
		}

		t.Run(fmt.Sprintf("case-%02d", i+1), func(t *testing.T) {
			gotMax, gotStart, gotEnd := maxSubarraySumBruteForce(arr)
			wantMax, wantStart, wantEnd := maxSubarraySumKadane(arr)

			if gotMax != wantMax || gotStart != wantStart || gotEnd != wantEnd {
				t.Fatalf("seed=%d 第 %d 组不一致: brute=(%d,[%d,%d)) Kadane=(%d,[%d,%d))\narr=%v",
					seed, i+1, gotMax, gotStart, gotEnd, wantMax, wantStart, wantEnd, arr)
			}
			if sum := sumInts(arr[gotStart:gotEnd]); sum != gotMax {
				t.Fatalf("seed=%d 第 %d 组区间和错误: [%d,%d) 和 = %d, max = %d",
					seed, i+1, gotStart, gotEnd, sum, gotMax)
			}
		})
	}
}

// assertMaxSubarrayResult 断言实现返回的最大和、区间与期望值及 Kadane 参照一致，
// 并比较 start/end 指向的子数组内容。
func assertMaxSubarrayResult(t *testing.T, impl string, in []int, want int,
	gotMax, gotStart, gotEnd, refMax, refStart, refEnd int) {
	t.Helper()

	if gotMax != want {
		t.Fatalf("%s(%v) 最大和 = %d; want %d", impl, in, gotMax, want)
	}
	if gotMax != refMax {
		t.Fatalf("%s(%v) 最大和 = %d; Kadane = %d", impl, in, gotMax, refMax)
	}
	if gotStart < 0 || gotStart >= gotEnd || gotEnd > len(in) {
		t.Fatalf("%s(%v) 返回非法区间 [%d,%d)", impl, in, gotStart, gotEnd)
	}
	if refStart < 0 || refStart >= refEnd || refEnd > len(in) {
		t.Fatalf("Kadane(%v) 返回非法区间 [%d,%d)", in, refStart, refEnd)
	}

	gotSlice := in[gotStart:gotEnd]
	refSlice := in[refStart:refEnd]
	if !slices.Equal(gotSlice, refSlice) {
		t.Fatalf("%s(%v) 子数组 = %v (区间 [%d:%d]); Kadane = %v (区间 [%d:%d])",
			impl, in, gotSlice, gotStart, gotEnd, refSlice, refStart, refEnd)
	}
	if sum := sumInts(gotSlice); sum != gotMax {
		t.Fatalf("%s(%v) 返回区间 [%d:%d) 的和 = %d; 最大和 = %d",
			impl, in, gotStart, gotEnd, sum, gotMax)
	}
}

// sumInts 返回切片元素之和，仅用于测试断言。
func sumInts(arr []int) int {
	sum := 0
	for _, v := range arr {
		sum += v
	}
	return sum
}
