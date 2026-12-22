package main

import (
	"fmt"

	"github.com/sirupsen/logrus"
)

const separateLine = "=================================================="

func TextLoggser() {
	logger := logrus.New()

	logger.Info("hello world")
}

func JsonLogger() {
	logger := logrus.New()
	logger.Formatter = &logrus.JSONFormatter{}

	logger.Info("hello world")
}

func main() {
	TextLoggser()
	fmt.Println(separateLine)
	JsonLogger()
}
