package main

import (
	"fmt"
	"os"
	"reflect"
)

func printSeperator() {
	fmt.Println("================================================================================")
}

func main() {
	var i interface{} = os.Stdin

	t := reflect.TypeOf(i)
	fmt.Println(t, t.Kind())

	printSeperator()
	task2_1()
}
