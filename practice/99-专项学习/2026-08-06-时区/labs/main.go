package main

import (
	"fmt"
	"time"
)

func main() {
	now := time.Now()
	fmt.Println(now)
	fmt.Println(now.Local().Format(time.DateTime))
	fmt.Println(now.UTC().Format(time.DateTime))
}
