package main

import (
	"fmt"
	"math"
	"strconv"
)

var (
	arr = []int{-2, 1, -3, 4, -1, 2, 1, -5, 4}
)

// maxSubarraySumBruteForce 用三重循环枚举所有子数组，时间复杂度 O(n³)。
// 后续版本的命名约定：
//   - maxSubarraySumQuadratic      O(n²)
//   - maxSubarraySumDivideConquer  O(n log n)
//   - maxSubarraySumKadane         O(n)

func main() {
	max, start, end := maxSubarraySumBruteForce(arr)
	fmt.Printf("max=%d, subarray=%v\n", max, arr[start:end])

	max2, start2, end2 := maxSubarraySumQuadratic(arr)
	fmt.Printf("max=%d, subarray=%v\n", max2, arr[start2:end2])
}

// getMax 扫描暴力解法生成的子数组和表，返回最大和及对应区间。
func getMax(result [][]int) (max, start, end int) {
	max = math.MinInt

	for i := 0; i < len(result); i++ {
		for j := i + 1; j < len(result[i]); j++ {
			if result[i][j] > max {
				max = result[i][j]
				start = i
				end = j
			}
		}
	}
	return max, start, end
}

// printResult 以对齐的表格打印二维结果：行下标 i，列下标 j。
func printResult(result [][]int) {
	n := len(result)
	if n == 0 {
		fmt.Println("(empty)")
		return
	}

	// 列数取所有行中最长的一行，兼容 result 扩展到 n+1 列的情况。
	cols := 0
	for _, row := range result {
		if len(row) > cols {
			cols = len(row)
		}
	}

	// 列宽取「表头」和所有已计算数值中最宽的一个，保证右对齐。
	width := len("i\\j")
	for i, row := range result {
		for j := i + 1; j < len(row); j++ {
			if w := len(strconv.Itoa(row[j])); w > width {
				width = w
			}
		}
	}

	fmt.Printf("%-*s", width, "i\\j")
	for j := 0; j < cols; j++ {
		fmt.Printf("  %*d", width, j)
	}
	fmt.Println()

	for i, row := range result {
		fmt.Printf("%*d", width, i)
		for j := 0; j < cols; j++ {
			if j <= i || j >= len(row) {
				fmt.Printf("  %*s", width, ".")
				continue
			}
			fmt.Printf("  %*d", width, row[j])
		}
		fmt.Println()
	}
}
