package store

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"strings"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Migrate 按文件名顺序执行 migrations/ 下尚未应用的脚本，每个脚本一个事务。
//
// 版本记录在 schema_migration 表；脚本本身必须幂等，因为老库第一次接上这套
// 机制时 001 会被重跑（那时还没有版本表）。
func (s *Store) Migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `
		create table if not exists schema_migration (
			version    text primary key,
			applied_at bigint not null
		)`); err != nil {
		return fmt.Errorf("创建迁移表失败: %w", err)
	}

	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		return fmt.Errorf("读取迁移目录失败: %w", err)
	}

	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".sql") {
			continue
		}
		version := strings.TrimSuffix(name, ".sql")

		var applied bool
		if err := s.db.QueryRowContext(ctx,
			`select exists(select 1 from schema_migration where version = $1)`, version).Scan(&applied); err != nil {
			return fmt.Errorf("查询迁移状态 %s 失败: %w", version, err)
		}
		if applied {
			continue
		}

		body, err := migrationsFS.ReadFile("migrations/" + name)
		if err != nil {
			return fmt.Errorf("读取迁移 %s 失败: %w", name, err)
		}
		if err := s.applyMigration(ctx, version, string(body)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) applyMigration(ctx context.Context, version, body string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("开启迁移事务 %s 失败: %w", version, err)
	}
	defer func() { _ = tx.Rollback() }()

	// 无参数的 Exec 走简单协议，允许一次执行多条语句。
	if _, err := tx.ExecContext(ctx, body); err != nil {
		return fmt.Errorf("执行迁移 %s 失败: %w", version, err)
	}
	if _, err := tx.ExecContext(ctx,
		`insert into schema_migration (version, applied_at) values ($1, $2)`,
		version, s.clock.NowMilli()); err != nil {
		return fmt.Errorf("记录迁移 %s 失败: %w", version, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交迁移 %s 失败: %w", version, err)
	}
	return nil
}
