package main

import (
	"errors"
	"io"
	"os"
	"testing"
)

func TestIfaceOrEface(t *testing.T) {
	testCase := []struct {
		v    interface{}
		want string
	}{
		{42, "eface"},
		{io.Reader(os.Stdin), "iface"},
		{errors.New(""), "iface"},
	}

	for _, tc := range testCase {
		got := ifaceOrEface(tc.v)
		if got != tc.want {
			t.Fatalf("want: %v, got: %v", tc.want, got)
		}
	}
}
