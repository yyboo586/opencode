// probe 验证连通性、schema 可达性与各表当前体积。
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"tracebench/internal/db"
	"tracebench/internal/store"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	pool, err := db.Open(ctx, "r")
	if err != nil {
		fmt.Fprintln(os.Stderr, "open:", err)
		os.Exit(1)
	}
	defer pool.Close()

	var ver, compat, dbn string
	if err := pool.QueryRow(ctx, "select version(), current_setting('sql_compatibility'), current_database()").Scan(&ver, &compat, &dbn); err != nil {
		fmt.Fprintln(os.Stderr, "version:", err)
		os.Exit(1)
	}
	fmt.Printf("db=%s compat=%s\n%s\n", dbn, compat, ver)

	for _, t := range []struct{ schema, table string }{
		{"r", "rb_trace"}, {"c", "rb_trace"}, {"s", "rb_trace_summary"},
	} {
		n, err := store.TableSize(ctx, pool, t.schema, t.table)
		if err != nil {
			fmt.Printf("%s.%s size: ERR %v\n", t.schema, t.table, err)
			continue
		}
		fmt.Printf("%s.%s total=%d bytes (%.1f MB)\n", t.schema, t.table, n, float64(n)/1024/1024)
	}

	var n int64
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM rb_trace").Scan(&n); err != nil {
		fmt.Println("count r.rb_trace:", err)
	} else {
		fmt.Println("r.rb_trace rows =", n)
	}
}
