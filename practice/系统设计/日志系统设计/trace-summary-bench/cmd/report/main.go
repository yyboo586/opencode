// report 把 results/ 下的 bench/watch/verify JSON 汇总成 markdown。
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

type benchRow struct {
	WindowDays int     `json:"window_days"`
	ACoarseMs  float64 `json:"a_coarse_ms"`
	BCoarseMs  float64 `json:"b_coarse_ms"`
	DetailMs   float64 `json:"detail_ms"`
	ATotalMs   float64 `json:"a_total_ms"`
	BTotalMs   float64 `json:"b_total_ms"`
	Top10Same  bool    `json:"top10_same"`
}

type benchFile struct {
	Variant string           `json:"variant"`
	WorkMem string           `json:"work_mem"`
	Rows    []benchRow       `json:"rows"`
	Sizes   map[string]int64 `json:"sizes"`
}

type writeFile struct {
	Schema      string  `json:"schema"`
	Batch       int     `json:"batch_spans"`
	Spans       int64   `json:"spans"`
	SpansPerSec float64 `json:"spans_per_sec"`
}

type verifyFile struct {
	Schema string `json:"schema"`
	Checks []struct {
		Name string `json:"name"`
		OK   bool   `json:"ok"`
	} `json:"checks"`
}

func main() {
	dir := flag.String("dir", "results", "结果目录")
	flag.Parse()

	files, _ := filepath.Glob(filepath.Join(*dir, "*.json"))
	sort.Strings(files)

	fmt.Println("## 查询（毫秒，median）")
	fmt.Println()
	fmt.Println("| 文件 | 变体 | work_mem | 窗口 | A 粗排 | B 粗排 | 详情 | A 合计 | B 合计 | Top10 一致 |")
	fmt.Println("|---|---|---|---|---|---|---|---|---|---|")
	for _, f := range files {
		var b benchFile
		if err := readJSON(f, &b); err != nil || len(b.Rows) == 0 {
			continue
		}
		wm := b.WorkMem
		if wm == "" {
			wm = "默认"
		}
		for _, r := range b.Rows {
			fmt.Printf("| %s | %s | %s | %dd | %s | %s | %.2f | %s | %s | %v |\n",
				filepath.Base(f), b.Variant, wm, r.WindowDays,
				ms(r.ACoarseMs), ms(r.BCoarseMs), r.DetailMs, ms(r.ATotalMs), ms(r.BTotalMs), r.Top10Same)
		}
	}

	fmt.Println()
	fmt.Println("## 磁盘")
	fmt.Println()
	fmt.Println("| 文件 | 表 | MB |")
	fmt.Println("|---|---|---|")
	for _, f := range files {
		var b benchFile
		if err := readJSON(f, &b); err != nil || len(b.Sizes) == 0 {
			continue
		}
		keys := make([]string, 0, len(b.Sizes))
		for k := range b.Sizes {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Printf("| %s | %s | %.0f |\n", filepath.Base(f), k, float64(b.Sizes[k])/1024/1024)
		}
	}

	fmt.Println()
	fmt.Println("## 写入")
	fmt.Println()
	fmt.Println("| schema | batch | spans | span/s |")
	fmt.Println("|---|---|---|---|")
	for _, f := range files {
		var w writeFile
		if err := readJSON(f, &w); err != nil || w.SpansPerSec == 0 {
			continue
		}
		fmt.Printf("| %s | %d | %d | %.0f |\n", w.Schema, w.Batch, w.Spans, w.SpansPerSec)
	}

	fmt.Println()
	fmt.Println("## 对账")
	fmt.Println()
	for _, f := range files {
		var v verifyFile
		if err := readJSON(f, &v); err != nil || len(v.Checks) == 0 {
			continue
		}
		pass := 0
		for _, c := range v.Checks {
			if c.OK {
				pass++
			}
		}
		fmt.Printf("- %s: %s %d/%d 通过\n", filepath.Base(f), v.Schema, pass, len(v.Checks))
	}
}

// ms 把负数（超时/失败）显示成 >30m。
func ms(v float64) string {
	if v < 0 {
		return ">30m"
	}
	return fmt.Sprintf("%.1f", v)
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return err
	}
	return nil
}
