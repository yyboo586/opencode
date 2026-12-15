package main

import (
	"bytes"
	"crypto/cipher"
	"crypto/des"
	"encoding/base64"
	"encoding/json"
	"testing"
)

func encryptDESCBCForTest(plain, key, iv string) string {
	block, err := des.NewCipher([]byte(key))
	if err != nil {
		panic(err)
	}
	padding := block.BlockSize() - len(plain)%block.BlockSize()
	data := append([]byte(plain), bytes.Repeat([]byte{byte(padding)}, padding)...)
	out := make([]byte, len(data))
	cipher.NewCBCEncrypter(block, []byte(iv)).CryptBlocks(out, data)
	return base64.StdEncoding.EncodeToString(out)
}

func TestDecryptDESCBCRoundTrip(t *testing.T) {
	plain := "round-trip-value"
	enc := encryptDESCBCForTest(plain, desKey, desIV)
	got, err := decryptDESCBC(enc)
	if err != nil {
		t.Fatalf("decryptDESCBC() error = %v", err)
	}
	if got != plain {
		t.Fatalf("decryptDESCBC() = %q, want %q", got, plain)
	}
}

func TestDecryptDESCBCInvalid(t *testing.T) {
	tests := []struct {
		name string
		in   string
	}{
		{name: "非 base64", in: "not-base64!!"},
		{name: "空密文", in: ""},
		{name: "长度非法", in: base64.StdEncoding.EncodeToString([]byte("short"))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := decryptDESCBC(tt.in); err == nil {
				t.Fatal("期望返回错误")
			}
		})
	}
}

func TestMakePayload(t *testing.T) {
	payload, err := makePayload("C14482010373/卫生间开关", "id-1", "powerstate_3", "1")
	if err != nil {
		t.Fatalf("makePayload() error = %v", err)
	}
	var got map[string]interface{}
	if err := json.Unmarshal([]byte(payload), &got); err != nil {
		t.Fatalf("payload 不是合法 JSON: %v", err)
	}
	if got["device"] != "C14482010373/卫生间开关" {
		t.Fatalf("device = %v", got["device"])
	}
	if got["id"] != "id-1" {
		t.Fatalf("id = %v", got["id"])
	}
	data, ok := got["data"].(map[string]interface{})
	if !ok {
		t.Fatalf("data 类型 = %T", got["data"])
	}
	if data["powerstate_3"] != float64(1) {
		t.Fatalf("powerstate_3 = %v", data["powerstate_3"])
	}
}

func TestParseValue(t *testing.T) {
	tests := []struct {
		in   string
		want interface{}
	}{
		{in: "1", want: 1},
		{in: "0", want: 0},
		{in: "true", want: true},
		{in: "off", want: "off"},
	}
	for _, tt := range tests {
		got, err := parseValue(tt.in)
		if err != nil {
			t.Fatalf("parseValue(%q) error = %v", tt.in, err)
		}
		if got != tt.want {
			t.Fatalf("parseValue(%q) = %#v, want %#v", tt.in, got, tt.want)
		}
	}
}
