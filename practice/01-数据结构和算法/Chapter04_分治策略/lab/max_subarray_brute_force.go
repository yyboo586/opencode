package main

import (
	"fmt"
)

func maxSubarraySumBruteForce(arr []int) (max, start, end int) {
	result := buildSubarraySumsBruteForce(arr)

	fmt.Println("arr =", arr)
	fmt.Println(`result[i][j] = sum(arr[i:j]),"." 表示 j <= i(未计算)`)
	printResult(result)

	return getMax(result)
}

// buildSubarraySumsBruteForce 用三重循环计算所有子数组的和，返回 result[i][j] = sum(arr[i:j])。
// 时间复杂度 O(n³)。只负责计算，不打印，便于性能测试。
func buildSubarraySumsBruteForce(arr []int) [][]int {
	var result [][]int
	for i := 0; i < len(arr); i++ {
		result = append(result, make([]int, len(arr)+1))
		for j := i + 1; j <= len(arr); j++ {
			sum := 0
			for k := i; k < j; k++ {
				sum += arr[k]
			}
			result[i][j] = sum
		}
	}
	return result
}
