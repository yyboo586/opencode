package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"
)

// AppLogger 两种输出模式：
//   - 默认：单行 JSON（机器可解析，适合 jq）
//   - LLM_DEBUG=1：人读格式，body 原样多行输出
//
// 两种模式都会把所有字符串属性里的 secret 替换成 ***。
type AppLogger struct {
	json   *slog.Logger
	debug  bool
	secret string
}

func newAppLogger(debug bool, secret string) *AppLogger {
	handler := slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{
		Level: slog.LevelInfo,
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if len(groups) == 0 && a.Key == slog.MessageKey {
				a.Key = "event"
			}
			return a
		},
	})
	return &AppLogger{json: slog.New(handler), debug: debug, secret: secret}
}

func (a *AppLogger) Info(event string, attrs ...any) {
	a.logAt(slog.LevelInfo, event, attrs)
}

func (a *AppLogger) Error(event string, attrs ...any) {
	a.logAt(slog.LevelError, event, attrs)
}

func (a *AppLogger) logAt(level slog.Level, event string, attrs []any) {
	clean := a.clean(attrs)

	if !a.debug {
		a.json.Log(context.Background(), level, event, clean...)
		return
	}

	// 人读模式：标量属性排成一行，body 单独多行输出。
	var body string
	parts := make([]string, 0, len(clean)/2)
	for i := 0; i+1 < len(clean); i += 2 {
		key, ok := clean[i].(string)
		if !ok {
			continue
		}
		if key == "body" {
			body, _ = clean[i+1].(string)
			continue
		}
		parts = append(parts, fmt.Sprintf("%s=%v", key, clean[i+1]))
	}

	fmt.Fprintf(os.Stderr, "[%s] %-5s %s %s\n",
		time.Now().Format("15:04:05.000"), level, event, strings.Join(parts, " "))
	if body != "" {
		fmt.Fprintf(os.Stderr, "%s\n", body)
	}
}

// clean 逐对处理 key/value，字符串和 error 都过一遍脱敏。
func (a *AppLogger) clean(attrs []any) []any {
	out := make([]any, 0, len(attrs))
	for i := 0; i+1 < len(attrs); i += 2 {
		key, ok := attrs[i].(string)
		if !ok {
			continue
		}
		switch v := attrs[i+1].(type) {
		case string:
			out = append(out, key, a.redact(v))
		case error:
			out = append(out, key, a.redact(v.Error()))
		default:
			out = append(out, key, attrs[i+1])
		}
	}
	return out
}

// redact 用字面替换而不是正则：token 里可能含 . - 等正则元字符。
func (a *AppLogger) redact(s string) string {
	if a.secret == "" {
		return s
	}
	return strings.ReplaceAll(s, a.secret, "***")
}
