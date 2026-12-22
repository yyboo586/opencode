package main

import (
	"fmt"
	"math/rand/v2"
	"testing"
)

// benchMax、benchStart、benchEnd 用于承接 benchmark 结果，避免编译器优化掉调用。
var (
	benchMax   int
	benchStart int
	benchEnd   int
)

// generateBenchmarkInts 生成固定种子的随机测试数据，值域 [-100, 100]。
// 两种算法都没有提前退出分支，数据分布不影响操作次数。
func generateBenchmarkInts(n int) []int {
	r := rand.New(rand.NewPCG(42, 1024))
	arr := make([]int, n)
	for i := range arr {
		arr[i] = r.IntN(201) - 100
	}
	return arr
}

// BenchmarkMaxSubarraySum 对比暴力解法 O(n³) 与递推解法 O(n²) 的核心计算耗时。
// 这里直接调用 buildSubarraySums* + getMax，不调用会打印整张结果表的原函数，
// 避免 O(n²) 的格式化输出污染性能数据。
func BenchmarkMaxSubarraySum(b *testing.B) {
	for _, n := range []int{25, 50, 100, 200, 400, 800} {
		data := generateBenchmarkInts(n)
		want, _, _ := maxSubarraySumKadane(data)

		if got, _, _ := getMax(buildSubarraySumsBruteForce(data)); got != want {
			b.Fatalf("brute_force n=%d: got %d, want %d", n, got, want)
		}
		if got, _, _ := getMax(buildSubarraySumsQuadratic(data)); got != want {
			b.Fatalf("quadratic n=%d: got %d, want %d", n, got, want)
		}

		b.Run(fmt.Sprintf("n=%d/brute_force", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				result := buildSubarraySumsBruteForce(data)
				benchMax, benchStart, benchEnd = getMax(result)
			}
		})

		b.Run(fmt.Sprintf("n=%d/quadratic", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				result := buildSubarraySumsQuadratic(data)
				benchMax, benchStart, benchEnd = getMax(result)
			}
		})
	}
}
