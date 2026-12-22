package main

import (
	"fmt"
	"log"
	"os"
	"reflect"
)

func myfile() {
	f, err := os.Open("a.txt")
	if err != nil {
		log.Fatalln(err)
	}
	defer func() {
		err = f.Close()
		if err != nil {
			log.Println(err)
		}
	}()

	fmt.Printf("%v\n", reflect.TypeOf(f))
	fmt.Printf("%+v\n", reflect.ValueOf(f))
}
