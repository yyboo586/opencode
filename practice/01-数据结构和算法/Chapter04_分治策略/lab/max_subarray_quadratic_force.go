package main

import "fmt"

// result[i][j] 代表下标arr[i:j]的和，注意右侧是开区间。
func maxSubarraySumQuadratic(arr []int) (max, start, end int) {
	result := buildSubarraySumsQuadratic(arr)

	fmt.Println("arr =", arr)
	fmt.Println(`result[i][j] = sum(arr[i:j]),"." 表示 j <= i(未计算)`)
	printResult(result)

	return getMax(result)
}

// buildSubarraySumsQuadratic 用递推计算所有子数组的和，返回 result[i][j] = sum(arr[i:j])。
// 时间复杂度 O(n²)。只负责计算，不打印，便于性能测试。
func buildSubarraySumsQuadratic(arr []int) [][]int {
	var result [][]int

	for i := 0; i < len(arr); i++ {
		result = append(result, make([]int, len(arr)+1))
		for j := i + 1; j <= len(arr); j++ {
			result[i][j] = result[i][j-1] + arr[j-1]
		}
	}
	return result
}
