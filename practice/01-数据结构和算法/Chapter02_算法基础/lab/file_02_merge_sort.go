package main

func mergeSort(arr []int) {
	if len(arr) <= 1 {
		return
	}

	mid := len(arr) / 2

	mergeSort(arr[:mid])
	mergeSort(arr[mid:])

	merge(arr, mid)
}

func merge(arr []int, mid int) {
	res := make([]int, 0, len(arr))
	i := 0
	j := mid
	for i < mid && j < len(arr) {
		if arr[i] > arr[j] {
			res = append(res, arr[j])
			j++
		} else {
			res = append(res, arr[i])
			i++
		}
	}
	if len(arr[i:mid]) > 0 {
		res = append(res, arr[i:mid]...)
	}
	if len(arr[j:]) > 0 {
		res = append(res, arr[j:]...)
	}
	copy(arr, res)
}
