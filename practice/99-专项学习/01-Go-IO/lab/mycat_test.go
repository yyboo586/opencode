package main

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
)

func TestReadFileScanner(t *testing.T) {
	successCases := []struct {
		name   string
		input  string
		rowNum int
		want   string
	}{
		{
			name:   "should_return_numbered_content_when_input_is_non-empty",
			input:  "Hello World\n123",
			rowNum: 1,
			want:   fmt.Sprintf("%6d: Hello World\n%6d: 123\n", 1, 2),
		},
		{
			name:   "should_return_empty_content_when_input_is_empty",
			input:  "",
			rowNum: 1,
			want:   "",
		},
		{
			name:   "should_start_numbering_from_initial_rownum_when_rownum_is_5",
			input:  "a\nb",
			rowNum: 5,
			want:   fmt.Sprintf("%6d: a\n%6d: b\n", 5, 6),
		},
	}

	for _, c := range successCases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ReadFileScanner(strings.NewReader(c.input), &c.rowNum)
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Fatalf("got: %s, want: %s\n", got, c.want)
			}
		})
	}

	// var readErr error = errors.New("read error")

	errCases := []struct {
		name    string
		reader  io.Reader
		input   string
		rowNow  int
		wantErr error
	}{
		{
			name:    "should_propagate_reader_error_when_underlying_read_fails",
			reader:  &errReader{err: errors.New("read error")},
			input:   "123",
			rowNow:  1,
			wantErr: errors.New("read error"),
		},
	}
	for _, c := range errCases {
		t.Run(c.name, func(t *testing.T) {
			_, err := ReadFileScanner(c.reader, &c.rowNow)
			if !errors.Is(err, c.wantErr) {
				t.Fatalf("got: %v, want: %v", err, c.wantErr)
			}
		})
	}
}

type errReader struct {
	err error
}

func (er *errReader) Read(_ []byte) (int, error) {
	return 0, er.err
}
