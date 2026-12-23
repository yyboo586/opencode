package main

// maxSubarraySumKadane 是最大连续子数组和的标准 O(n) 解法（Kadane）。
// 返回最大和，以及对应子数组的起止下标 [start, end)。
//
// 约定：
//   - 输入非空；
//   - 存在多个最优解时，返回起点最左的解；起点相同则返回终点最左的解。
//     这与 getMax 按 i、j 递增扫描并用严格大于比较得到的结果一致。
func maxSubarraySumKadane(arr []int) (max, start, end int) {
	max, start, end = arr[0], 0, 1
	cur, curStart := arr[0], 0

	for i := 1; i < len(arr); i++ {
		if cur < 0 {
			cur = arr[i]
			curStart = i
		} else {
			cur += arr[i]
		}
		if cur > max {
			max = cur
			start = curStart
			end = i + 1
		}
	}

	return max, start, end
}
