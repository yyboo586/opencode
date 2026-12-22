package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
)

var showLineNumber = flag.Bool("n", false, "display line number")

func mycat() {
	f, err := os.Stdin.Stat()
	if err != nil {
		panic(err)
	}

	if f.Mode()&os.ModeCharDevice != 0 { // tty设备
		flag.Parse()
		if len(flag.Args()) == 0 {
			fmt.Fprintln(os.Stderr, "Usage: mycat [Option] fileName")
			os.Exit(1)
		}

		rowNum := 1
		switch *showLineNumber {
		case true:
			for _, v := range flag.Args() {
				file, err := os.Open(v)
				if err != nil {
					log.Println(err)
					continue
				}
				content, err := ReadFileScanner(file, &rowNum)
				if err != nil {
					log.Println(err)
					err = file.Close()
					if err != nil {
						log.Println(err)
					}
					continue
				}
				err = file.Close()
				if err != nil {
					log.Println(err)
					continue
				}
				fmt.Print(content)
			}
		default:
			for _, v := range flag.Args() {
				file, err := os.Open(v)
				if err != nil {
					log.Println(err)
					continue
				}
				err = ReadFileCopy(file, os.Stdout)
				if err != nil {
					log.Println(err)
					continue
				}
			}
		}
	} else { // 非tty
		flag.Parse()
		rowNum := 1

		switch *showLineNumber {
		case true:
			content, err := ReadFileScanner(os.Stdin, &rowNum)
			if err != nil {
				log.Println(err)
				return
			}
			fmt.Print(content)
		default:
			err := ReadFileCopy(os.Stdin, os.Stdout)
			if err != nil {
				log.Println(err)
			}
		}
	}
}

// ReadFileScanner 从r读数据，并对每行进行编号。
func ReadFileScanner(r io.Reader, rowNum *int) (string, error) {
	sc := bufio.NewScanner(r)
	sb := strings.Builder{}

	for sc.Scan() {
		content := fmt.Sprintf("%6d: %s\n", *rowNum, sc.Text())
		sb.WriteString(content) // 逐行处理用 Scanner 就够了，io.Copy 是整块拷贝，不适合这里
		*rowNum++
	}

	return sb.String(), sc.Err()
}

func ReadFileCopy(r io.Reader, w io.Writer) error {
	_, err := io.Copy(w, r)
	if err != nil {
		return err
	}
	return nil
}
