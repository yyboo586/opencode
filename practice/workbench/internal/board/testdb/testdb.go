// Package testdb 给 store / web 的测试提供隔离的 PostgreSQL 环境。
//
// 每个测试在自己的 schema 里建表，结束后 DROP SCHEMA CASCADE，互不污染，
// 也不会碰到应用自己的 public schema。
package testdb

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"os"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"

	"workbench/internal/board/clock"
	"workbench/internal/board/store"
)

// DefaultDSN 对应 docker-compose.dev.yml 起的本地实例。
const DefaultDSN = "postgres://daily:daily@127.0.0.1:55432/daily?sslmode=disable"

// DSN 返回测试库地址，可用 WORKBENCH_TEST_DSN 覆盖（如指向 CI 的实例）。
func DSN() string {
	if v := os.Getenv("WORKBENCH_TEST_DSN"); v != "" {
		return v
	}
	return DefaultDSN
}

// New 返回一套干净的表 + 跟随系统时间的 Store。
func New(t *testing.T) *store.Store {
	t.Helper()
	return NewWith(t, clock.New())
}

// NewWith 同 New，但使用指定的 Clock（用于冻结/推进时间）。
//
// 连不上库直接 t.Fatalf 而不是 t.Skip：环境缺失是失败信号，
// 跳过的测试对它覆盖的行为提供的保证等于零。
func NewWith(t *testing.T, c *clock.Clock) *store.Store {
	t.Helper()
	st, _ := NewWithDB(t, c)
	return st
}

// NewWithDB 同 NewWith，另外把底层连接交出来，供需要绕过 Store API 做原始断言的用例使用
// （例如验证外键级联是否真的生效）。
func NewWithDB(t *testing.T, c *clock.Clock) (*store.Store, *sql.DB) {
	t.Helper()
	ctx := context.Background()

	admin, err := sql.Open("pgx", DSN())
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	if err := admin.PingContext(ctx); err != nil {
		t.Fatalf("连不上测试库 %s（先执行 docker compose -f docker-compose.dev.yml up -d）: %v", DSN(), err)
	}

	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		t.Fatalf("生成 schema 名失败: %v", err)
	}
	schema := "t_" + hex.EncodeToString(buf)

	if _, err := admin.ExecContext(ctx, `create schema `+schema); err != nil {
		t.Fatalf("创建 schema %s 失败: %v", schema, err)
	}
	t.Cleanup(func() {
		// 先删 schema 再关连接：DDL 需要 admin 连接还活着。
		if _, err := admin.ExecContext(context.Background(), `drop schema `+schema+` cascade`); err != nil {
			t.Errorf("清理 schema %s 失败: %v", schema, err)
		}
	})

	db, err := sql.Open("pgx", DSN()+"&search_path="+schema)
	if err != nil {
		t.Fatalf("打开 schema 连接失败: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("连接 schema %s 失败: %v", schema, err)
	}

	st := store.New(db, c)
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	return st, db
}

// MustCreate 是测试里的 shorthand：建任务失败即终止用例。
func MustCreate(t *testing.T, st *store.Store, title string) store.Task {
	t.Helper()
	task, err := st.CreateTask(context.Background(), title)
	if err != nil {
		t.Fatalf("新建任务 %q 失败: %v", title, err)
	}
	return task
}

// MustUpdate 是测试里的 shorthand：更新失败即终止用例。
func MustUpdate(t *testing.T, st *store.Store, id int64, p store.Patch) store.Task {
	t.Helper()
	task, err := st.UpdateTask(context.Background(), id, p)
	if err != nil {
		t.Fatalf("更新任务 %d 失败: %v", id, err)
	}
	return task
}

// MustSub 是测试里的 shorthand：新建子项失败即终止用例。
func MustSub(t *testing.T, st *store.Store, parentID int64, title string) store.Subtask {
	t.Helper()
	sub, err := st.CreateSubtask(context.Background(), parentID, title)
	if err != nil {
		t.Fatalf("新建子项 %q 失败: %v", title, err)
	}
	return sub
}

// MustSetSub 是测试里的 shorthand：勾选/取消子项失败即终止用例。
func MustSetSub(t *testing.T, st *store.Store, id int64, done bool) store.Subtask {
	t.Helper()
	sub, err := st.UpdateSubtask(context.Background(), id, store.SubtaskPatch{Done: &done})
	if err != nil {
		t.Fatalf("设置子项 %d done=%v 失败: %v", id, done, err)
	}
	return sub
}
