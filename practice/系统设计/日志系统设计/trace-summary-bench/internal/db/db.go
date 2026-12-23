// Package db 负责 trace-summary-bench 的数据库连接。
//
// 连接串优先级：环境变量 TRACEBENCH_DSN > deploy/.env 的 GS_PASSWORD 拼装。
// 默认连本目录 deploy/docker-compose.yml 起的专用实例（127.0.0.1:15432/trace_bench），
// 不连 run-local 的 opengauss，也不连 rb_log。
package db

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	user = "gaussdb"
	name = "trace_bench"
)

// 允许的 schema：避免把外部输入直接拼进 SET search_path。
var schemas = map[string]bool{
	"r": true, "c": true, "s": true,
	"t_r": true, "t_c": true, "t_s": true,
}

// DSN 返回连接串。TRACEBENCH_DSN 优先，否则从 deploy/.env 读 GS_PASSWORD。
func DSN() (string, error) {
	if v := os.Getenv("TRACEBENCH_DSN"); v != "" {
		return v, nil
	}
	pw, err := password()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=disable",
		envOr("TRACEBENCH_HOST", "127.0.0.1"), envOr("TRACEBENCH_PORT", "15432"), user, pw, name), nil
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// password 从 deploy/.env 读取 GS_PASSWORD（向上最多找 5 层目录）。
func password() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for i := 0; i < 5; i++ {
		p := filepath.Join(dir, "deploy", ".env")
		if f, err := os.Open(p); err == nil {
			defer f.Close()
			sc := bufio.NewScanner(f)
			for sc.Scan() {
				line := strings.TrimSpace(sc.Text())
				if k, v, ok := strings.Cut(line, "="); ok && k == "GS_PASSWORD" {
					return strings.Trim(v, `"'`), nil
				}
			}
			return "", fmt.Errorf("%s 中未找到 GS_PASSWORD", p)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", fmt.Errorf("未找到 deploy/.env，请设置 TRACEBENCH_DSN")
}

// Open 打开连接池。variant 非空时把每个连接的 search_path 指到对应 schema，
// 让业务 SQL 保持生产形态（不带 schema 前缀）。
func Open(ctx context.Context, variant string) (*pgxpool.Pool, error) {
	dsn, err := DSN()
	if err != nil {
		return nil, err
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse dsn: %w", err)
	}
	if variant != "" {
		if !schemas[variant] {
			return nil, fmt.Errorf("未知 schema %q", variant)
		}
		cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
			_, err := conn.Exec(ctx, "SET search_path TO "+variant+", s")
			return err
		}
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping: %w", err)
	}
	return pool, nil
}
