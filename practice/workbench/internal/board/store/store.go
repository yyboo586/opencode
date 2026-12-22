package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"

	"workbench/internal/board/clock"
)

// 业务错误。web 层据此映射 HTTP 状态码，不解析错误文案。
var (
	ErrNotFound   = errors.New("任务不存在")
	ErrEmptyTitle = errors.New("标题不能为空")
	ErrBadStatus  = errors.New("status 只能是 todo / doing / done")
)

const (
	StatusTodo  = "todo"
	StatusDoing = "doing"
	StatusDone  = "done"
)

// PendingSubtasksError 表示父任务还有未完成子项，不能直接标完成。
// web 层映射成 400，前端据此弹"一并完成"确认。
type PendingSubtasksError struct{ Count int }

func (e *PendingSubtasksError) Error() string {
	return fmt.Sprintf("还有 %d 个子项未完成，确认后带 complete_subtasks=true 一并完成", e.Count)
}

// Subtask 是父卡内的清单项。只有未完成/完成两种状态，没有项目、不进看板列。
type Subtask struct {
	ID        int64   `json:"id"`
	ParentID  int64   `json:"parent_id"`
	Title     string  `json:"title"`
	Done      bool    `json:"done"`
	SortKey   float64 `json:"sort_key"`
	CreatedAt int64   `json:"created_at"`
	DoneAt    *int64  `json:"done_at"`
	DoneDay   string  `json:"done_day"` // DoneAt 的上海日历日，前端不做时区换算
}

// Task 是看板上的一张卡（父任务）。
//
// CreatedDay / UpdatedDay / DoneDay 是给前端算"放了几天"用的上海日历日字符串：
// 前端不做任何时区换算，只比较两个 YYYY-MM-DD。CreatedAt 等原始毫秒仍然保留，
// 作为真相源便于排查。
type Task struct {
	ID           int64     `json:"id"`
	Title        string    `json:"title"`
	Status       string    `json:"status"`
	SortKey      float64   `json:"sort_key"`
	CreatedAt    int64     `json:"created_at"`
	UpdatedAt    int64     `json:"updated_at"`
	DoneAt       *int64    `json:"done_at"`
	Recurring    bool      `json:"recurring"`
	CreatedDay   string    `json:"created_day"`
	UpdatedDay   string    `json:"updated_day"`
	DoneDay      string    `json:"done_day"`
	Subtasks     []Subtask `json:"subtasks"`
	SubtaskTotal int       `json:"subtask_total"`
	SubtaskDone  int       `json:"subtask_done"`
}

// Patch 描述一次部分更新，nil 字段表示"不改"。
type Patch struct {
	Title   *string  `json:"title,omitempty"`
	Status  *string  `json:"status,omitempty"`
	SortKey *float64 `json:"sort_key,omitempty"`

	// Recurring 仅父任务有效：true 表示长期任务，子项全部完成后父任务不自动完成。
	Recurring *bool `json:"recurring,omitempty"`

	// CompleteSubtasks 仅在 status=done 时有意义：带上它表示"未完成的子项一并收尾"。
	// 不带且仍有未完成子项时返回 PendingSubtasksError。
	CompleteSubtasks bool `json:"complete_subtasks,omitempty"`
}

// DoneGroup 是已完成子项的只读分组视图，按父任务聚合；不是真实任务。
//
// 只对未完成的父任务生成：父任务已完成时，它的完成卡本身已经带子项，
// 再生成分组会重复。DoneAt / DoneDay 取分组内最晚完成的子项。
type DoneGroup struct {
	ParentID int64     `json:"parent_id"`
	Title    string    `json:"title"`
	DoneAt   int64     `json:"done_at"`
	DoneDay  string    `json:"done_day"`
	Subtasks []Subtask `json:"subtasks"`
}

// SubtaskPatch 描述一次子项更新。
type SubtaskPatch struct {
	Title *string `json:"title,omitempty"`
	Done  *bool   `json:"done,omitempty"`
}

// ReportLine 是日报里的一行：父任务标题 + 缩进子项。
type ReportLine struct {
	Title string   `json:"title"`
	Subs  []string `json:"subs,omitempty"`
}

// Report 是某一天的日报，Body 是可直接复制的成品文本。
type Report struct {
	Day     string       `json:"day"`
	Header  string       `json:"header"`
	Done    []ReportLine `json:"done"`
	Pending []ReportLine `json:"pending"`
	Body    string       `json:"body"`
	Saved   bool         `json:"saved"`
}

// Store 持有 DB 与唯一时钟。所有时间戳都从这里取，测试可冻结。
type Store struct {
	db    *sql.DB
	clock *clock.Clock
}

func New(db *sql.DB, c *clock.Clock) *Store {
	return &Store{db: db, clock: c}
}

// queryer 让同一个查询函数既能跑在 *sql.DB 上，也能跑在事务里。
type queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

const taskCols = `id, title, status, sort_key, created_at, updated_at, done_at, recurring`

// ListTasks 返回全部父任务及其子项，按列内顺序排好：
// 待办/进行中按 sort_key，已完成按完成时间倒序。前端直接用这个顺序渲染。
func (s *Store) ListTasks(ctx context.Context) ([]Task, error) {
	rows, err := s.db.QueryContext(ctx, `
		select `+taskCols+`
		from task
		where parent_id is null
		order by case status when 'todo' then 0 when 'doing' then 1 else 2 end,
		         case when status = 'done' then null else sort_key end asc nulls last,
		         done_at desc nulls last,
		         id`)
	if err != nil {
		return nil, fmt.Errorf("查询任务失败: %w", err)
	}
	defer rows.Close()

	tasks := make([]Task, 0, 64)
	index := make(map[int64]int, 64)
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		s.decorate(&t)
		t.Subtasks = []Subtask{} // 没有子项时序列化成 [] 而不是 null
		index[t.ID] = len(tasks)
		tasks = append(tasks, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历任务失败: %w", err)
	}

	subs, err := s.allSubtasks(ctx)
	if err != nil {
		return nil, err
	}
	for _, sub := range subs {
		i, ok := index[sub.ParentID]
		if !ok {
			continue
		}
		tasks[i].Subtasks = append(tasks[i].Subtasks, sub)
		tasks[i].SubtaskTotal++
		if sub.Done {
			tasks[i].SubtaskDone++
		}
	}
	return tasks, nil
}

// ListBoard 返回全部父任务和已完成分组。
//
// 分组只由未完成父任务的已完成子项生成；父任务完成时它的完成卡已经带子项，
// 不再生成分组。分组按最晚完成时间倒序，组内子项也按完成时间倒序。
func (s *Store) ListBoard(ctx context.Context) ([]Task, []DoneGroup, error) {
	tasks, err := s.ListTasks(ctx)
	if err != nil {
		return nil, nil, err
	}

	groups := make([]DoneGroup, 0, 8)
	for _, t := range tasks {
		if t.Status == StatusDone {
			continue
		}
		done := make([]Subtask, 0, t.SubtaskDone)
		var latest int64
		for _, sub := range t.Subtasks {
			if !sub.Done {
				continue
			}
			done = append(done, sub)
			if sub.DoneAt != nil && *sub.DoneAt > latest {
				latest = *sub.DoneAt
			}
		}
		if len(done) == 0 {
			continue
		}
		sort.SliceStable(done, func(i, j int) bool {
			ai, aj := int64(0), int64(0)
			if done[i].DoneAt != nil {
				ai = *done[i].DoneAt
			}
			if done[j].DoneAt != nil {
				aj = *done[j].DoneAt
			}
			if ai != aj {
				return ai > aj
			}
			return done[i].ID > done[j].ID
		})
		g := DoneGroup{ParentID: t.ID, Title: t.Title, DoneAt: latest, Subtasks: done}
		if latest > 0 {
			g.DoneDay = s.clock.Day(latest)
		}
		groups = append(groups, g)
	}
	sort.SliceStable(groups, func(i, j int) bool {
		if groups[i].DoneAt != groups[j].DoneAt {
			return groups[i].DoneAt > groups[j].DoneAt
		}
		return groups[i].ParentID < groups[j].ParentID
	})
	return tasks, groups, nil
}

func (s *Store) allSubtasks(ctx context.Context) ([]Subtask, error) {
	rows, err := s.db.QueryContext(ctx, `
		select id, parent_id, title, status, sort_key, created_at, done_at
		from task
		where parent_id is not null
		order by parent_id, sort_key, id`)
	if err != nil {
		return nil, fmt.Errorf("查询子项失败: %w", err)
	}
	defer rows.Close()

	out := make([]Subtask, 0, 32)
	for rows.Next() {
		sub, err := s.scanSubtask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sub)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历子项失败: %w", err)
	}
	return out, nil
}

// CreateTask 新建父任务，状态固定为待办。
// sort_key 取该列当前最小值减一，保证新任务出现在待办列最上面。
func (s *Store) CreateTask(ctx context.Context, title string) (Task, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return Task{}, ErrEmptyTitle
	}
	now := s.clock.NowMilli()

	t, err := scanTask(s.db.QueryRowContext(ctx, `
		insert into task (title, status, sort_key, created_at, updated_at)
		values ($1, $2,
		        (select coalesce(min(sort_key), 0) - 1 from task where status = $2 and parent_id is null),
		        $3, $3)
		returning `+taskCols,
		title, StatusTodo, now))
	if err != nil {
		return Task{}, fmt.Errorf("新建任务失败: %w", err)
	}
	t.Subtasks = []Subtask{}
	s.decorate(&t)
	return t, nil
}

// UpdateTask 部分更新父任务，返回更新后的任务。
//
// 状态迁移规则：
//   - 进入 done：done_at 写当前时刻；若仍有未完成子项，必须带 CompleteSubtasks，
//     否则返回 PendingSubtasksError（由前端弹确认后再发一次）；
//   - 离开 done：done_at 置 null —— 否则任务拖回进行中后仍会出现在那天的日报里；
//   - 本来就在 done 又设成 done：保留原 done_at，不改完成时间。
func (s *Store) UpdateTask(ctx context.Context, id int64, p Patch) (Task, error) {
	if p.Title == nil && p.Status == nil && p.SortKey == nil && p.Recurring == nil {
		return s.getTask(ctx, s.db, id)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, fmt.Errorf("开启事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	cur, err := s.getTask(ctx, tx, id)
	if err != nil {
		return Task{}, err
	}
	now := s.clock.NowMilli()

	var (
		args = make([]any, 0, 6)
		sets = make([]string, 0, 6)
	)
	add := func(col string, v any) {
		args = append(args, v)
		sets = append(sets, fmt.Sprintf("%s = $%d", col, len(args)))
	}

	if p.Title != nil {
		title := strings.TrimSpace(*p.Title)
		if title == "" {
			return Task{}, ErrEmptyTitle
		}
		add("title", title)
	}
	if p.Status != nil && *p.Status != cur.Status {
		switch *p.Status {
		case StatusTodo, StatusDoing, StatusDone:
		default:
			return Task{}, ErrBadStatus
		}
		if *p.Status == StatusDone {
			pending, err := s.countUnfinishedSubtasks(ctx, tx, id)
			if err != nil {
				return Task{}, err
			}
			if pending > 0 {
				if !p.CompleteSubtasks {
					return Task{}, &PendingSubtasksError{Count: pending}
				}
				if _, err := tx.ExecContext(ctx, `
					update task set status = $2, done_at = $3, updated_at = $3
					where parent_id = $1 and status <> $2`,
					id, StatusDone, now); err != nil {
					return Task{}, fmt.Errorf("收尾子项失败: %w", err)
				}
			}
			add("done_at", now)
		} else {
			sets = append(sets, "done_at = null")
		}
		add("status", *p.Status)
	}
	if p.SortKey != nil {
		add("sort_key", *p.SortKey)
	}
	if p.Recurring != nil {
		add("recurring", *p.Recurring)
	}
	add("updated_at", now)

	args = append(args, id)
	t, err := scanTask(tx.QueryRowContext(ctx, `
		update task set `+strings.Join(sets, ", ")+`
		where id = $`+fmt.Sprint(len(args))+`
		returning `+taskCols, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, ErrNotFound
	}
	if err != nil {
		return Task{}, fmt.Errorf("更新任务失败: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Task{}, fmt.Errorf("提交失败: %w", err)
	}
	return s.getTask(ctx, s.db, t.ID)
}

// DeleteTask 删除父任务及其全部子项（外键 on delete cascade）。单用户场景不需要回收站。
func (s *Store) DeleteTask(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `delete from task where id = $1 and parent_id is null`, id)
	if err != nil {
		return fmt.Errorf("删除任务失败: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("删除任务失败: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ---------- 子项 ----------

// CreateSubtask 在父任务末尾追加一个子项。
// 父任务若已完成，会被拉回进行中——给它加活说明这件事又没完。
func (s *Store) CreateSubtask(ctx context.Context, parentID int64, title string) (Subtask, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return Subtask{}, ErrEmptyTitle
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Subtask{}, fmt.Errorf("开启事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var status string
	err = tx.QueryRowContext(ctx,
		`select status from task where id = $1 and parent_id is null`, parentID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return Subtask{}, ErrNotFound
	}
	if err != nil {
		return Subtask{}, fmt.Errorf("查询父任务失败: %w", err)
	}

	now := s.clock.NowMilli()
	if status == StatusDone {
		if _, err := tx.ExecContext(ctx, `
			update task set status = $2, done_at = null, updated_at = $3 where id = $1`,
			parentID, StatusDoing, now); err != nil {
			return Subtask{}, fmt.Errorf("父任务回到进行中失败: %w", err)
		}
	}

	sub, err := s.scanSubtask(tx.QueryRowContext(ctx, `
		insert into task (parent_id, title, status, sort_key, created_at, updated_at)
		values ($1, $2, $3,
		        (select coalesce(max(sort_key), 0) + 1 from task where parent_id = $1),
		        $4, $4)
		returning id, parent_id, title, status, sort_key, created_at, done_at`,
		parentID, title, StatusTodo, now))
	if err != nil {
		return Subtask{}, fmt.Errorf("新建子项失败: %w", err)
	}
	// 加子项也算父任务有进展：长期任务频繁加活时不能误报"N 天没动"。
	// 父任务刚被从已完成拉回进行中时，上面已经写过 updated_at，这里跳过。
	if status != StatusDone {
		if _, err := tx.ExecContext(ctx,
			`update task set updated_at = $2 where id = $1`, parentID, now); err != nil {
			return Subtask{}, fmt.Errorf("刷新父任务时间失败: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return Subtask{}, fmt.Errorf("提交失败: %w", err)
	}
	return sub, nil
}

// UpdateSubtask 更新子项标题或完成态，并联动父任务：
//   - 勾选后父任务的全部子项都完成 → 父任务自动进入已完成（只在"这一刻"触发，
//     之后手工把父任务拖回进行中不会被再推回去）；
//   - 取消勾选且父任务已完成 → 父任务退回进行中。
func (s *Store) UpdateSubtask(ctx context.Context, id int64, p SubtaskPatch) (Subtask, error) {
	if p.Title == nil && p.Done == nil {
		return s.getSubtask(ctx, s.db, id)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Subtask{}, fmt.Errorf("开启事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	cur, err := s.getSubtask(ctx, tx, id)
	if err != nil {
		return Subtask{}, err
	}
	now := s.clock.NowMilli()

	if p.Title != nil {
		title := strings.TrimSpace(*p.Title)
		if title == "" {
			return Subtask{}, ErrEmptyTitle
		}
		if _, err := tx.ExecContext(ctx,
			`update task set title = $2, updated_at = $3 where id = $1`, id, title, now); err != nil {
			return Subtask{}, fmt.Errorf("更新子项标题失败: %w", err)
		}
	}

	if p.Done != nil && *p.Done != cur.Done {
		if *p.Done {
			if _, err := tx.ExecContext(ctx, `
				update task set status = $2, done_at = $3, updated_at = $3 where id = $1`,
				id, StatusDone, now); err != nil {
				return Subtask{}, fmt.Errorf("勾选子项失败: %w", err)
			}
			// 规则：刚好全部完成的那一刻，父任务自动完成。
			// 长期任务不参与：它没有"完成"，只是当前这一批做完了。
			if _, err := tx.ExecContext(ctx, `
				update task set status = $2, done_at = $3, updated_at = $3
				where id = $1 and status <> $2
				  and not recurring
				  and not exists (
				      select 1 from task where parent_id = $1 and status <> $2
				  )`, cur.ParentID, StatusDone, now); err != nil {
				return Subtask{}, fmt.Errorf("父任务自动完成失败: %w", err)
			}
		} else {
			if _, err := tx.ExecContext(ctx, `
				update task set status = $2, done_at = null, updated_at = $3 where id = $1`,
				id, StatusTodo, now); err != nil {
				return Subtask{}, fmt.Errorf("取消勾选子项失败: %w", err)
			}
			if _, err := tx.ExecContext(ctx, `
				update task set status = $2, done_at = null, updated_at = $3
				where id = $1 and status = $4`, cur.ParentID, StatusDoing, now, StatusDone); err != nil {
				return Subtask{}, fmt.Errorf("父任务退回进行中失败: %w", err)
			}
		}
		// 子项勾选/取消都算父任务有进展：长期任务不会因为"父行没改"而误报停滞。
		if _, err := tx.ExecContext(ctx,
			`update task set updated_at = $2 where id = $1`, cur.ParentID, now); err != nil {
			return Subtask{}, fmt.Errorf("刷新父任务时间失败: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return Subtask{}, fmt.Errorf("提交失败: %w", err)
	}
	return s.getSubtask(ctx, s.db, id)
}

// DeleteSubtask 删除一个子项。父任务状态不变——删除不是"完成"。
func (s *Store) DeleteSubtask(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `delete from task where id = $1 and parent_id is not null`, id)
	if err != nil {
		return fmt.Errorf("删除子项失败: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("删除子项失败: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ---------- 日报 ----------

// DayReport 生成某天的日报。
//
// fresh=false 且该日已保存过，直接返回保存版（Saved=true），不覆盖用户的手工修改；
// fresh=true 忽略保存版、按当前任务状态重新生成。day 为空时取今天。
func (s *Store) DayReport(ctx context.Context, day string, fresh bool) (Report, error) {
	if day == "" {
		day = s.clock.Today()
	}
	header, err := s.clock.Header(day)
	if err != nil {
		return Report{}, err
	}
	start, end, err := s.clock.Bounds(day)
	if err != nil {
		return Report{}, err
	}

	rep := Report{Day: day, Header: header, Done: []ReportLine{}, Pending: []ReportLine{}}

	if !fresh {
		body, ok, err := s.GetDaily(ctx, day)
		if err != nil {
			return Report{}, err
		}
		if ok {
			rep.Body = body
			rep.Saved = true
			return rep, nil
		}
	}

	if rep.Done, err = s.doneLines(ctx, start, end); err != nil {
		return Report{}, err
	}
	if rep.Pending, err = s.pendingLines(ctx); err != nil {
		return Report{}, err
	}
	rep.Body = renderReport(header, rep.Done, rep.Pending)
	return rep, nil
}

// doneLines 组装【今日工作内容】：
// 今天完成的父任务只写父行；父任务没完成但有子项今天完成时，父行 + 缩进子项。
func (s *Store) doneLines(ctx context.Context, start, end int64) ([]ReportLine, error) {
	rows, err := s.db.QueryContext(ctx, `
		select id, title from task
		where parent_id is null and status = $3 and done_at >= $1 and done_at < $2
		order by done_at, id`, start, end, StatusDone)
	if err != nil {
		return nil, fmt.Errorf("查询今日完成失败: %w", err)
	}
	defer rows.Close()

	lines := make([]ReportLine, 0, 8)
	closed := make(map[int64]bool, 8)
	for rows.Next() {
		var id int64
		var title string
		if err := rows.Scan(&id, &title); err != nil {
			return nil, fmt.Errorf("读取今日完成失败: %w", err)
		}
		closed[id] = true
		lines = append(lines, ReportLine{Title: title})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历今日完成失败: %w", err)
	}

	subRows, err := s.db.QueryContext(ctx, `
		select c.parent_id, p.title, c.title
		from task c join task p on p.id = c.parent_id
		where c.status = $3 and c.done_at >= $1 and c.done_at < $2
		order by c.done_at, c.id`, start, end, StatusDone)
	if err != nil {
		return nil, fmt.Errorf("查询今日子项失败: %w", err)
	}
	defer subRows.Close()

	index := make(map[int64]int, 8)
	for subRows.Next() {
		var parentID int64
		var parentTitle, subTitle string
		if err := subRows.Scan(&parentID, &parentTitle, &subTitle); err != nil {
			return nil, fmt.Errorf("读取今日子项失败: %w", err)
		}
		if closed[parentID] {
			continue // 父任务今天完成了，子项必然也完成，展开是噪音
		}
		if i, ok := index[parentID]; ok {
			lines[i].Subs = append(lines[i].Subs, subTitle)
			continue
		}
		index[parentID] = len(lines)
		lines = append(lines, ReportLine{Title: parentTitle, Subs: []string{subTitle}})
	}
	if err := subRows.Err(); err != nil {
		return nil, fmt.Errorf("遍历今日子项失败: %w", err)
	}
	return lines, nil
}

// pendingLines 组装【明日待处理】：未完成的父任务全部列出，进行中在前；
// 有未完成子项时父行带进度并缩进列出子项：一次性任务写 (已完成/总数)，
// 长期任务写 (待办 N)——它的历史累计已完成数不该被读成"快完成了"。
func (s *Store) pendingLines(ctx context.Context) ([]ReportLine, error) {
	rows, err := s.db.QueryContext(ctx, `
		select t.id, t.title, t.recurring,
		       (select count(*) from task c where c.parent_id = t.id) as total,
		       (select count(*) from task c where c.parent_id = t.id and c.status = $1) as done
		from task t
		where t.parent_id is null and t.status <> $1
		order by case t.status when $2 then 0 else 1 end, t.sort_key, t.id`,
		StatusDone, StatusDoing)
	if err != nil {
		return nil, fmt.Errorf("查询待处理失败: %w", err)
	}
	defer rows.Close()

	lines := make([]ReportLine, 0, 16)
	index := make(map[int64]int, 16)
	for rows.Next() {
		var (
			id          int64
			title       string
			recurring   bool
			total, done int
		)
		if err := rows.Scan(&id, &title, &recurring, &total, &done); err != nil {
			return nil, fmt.Errorf("读取待处理失败: %w", err)
		}
		// 长期任务当前没有待办子项时，明天没有要做的事，不进"明日待处理"。
		if recurring && total == done {
			continue
		}
		if total > 0 && done < total {
			if recurring {
				title = fmt.Sprintf("%s（待办 %d）", title, total-done)
			} else {
				title = fmt.Sprintf("%s（%d/%d）", title, done, total)
			}
		}
		index[id] = len(lines)
		lines = append(lines, ReportLine{Title: title})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历待处理失败: %w", err)
	}

	subRows, err := s.db.QueryContext(ctx, `
		select parent_id, title from task
		where parent_id is not null and status <> $1
		order by parent_id, sort_key, id`, StatusDone)
	if err != nil {
		return nil, fmt.Errorf("查询待处理子项失败: %w", err)
	}
	defer subRows.Close()

	for subRows.Next() {
		var parentID int64
		var title string
		if err := subRows.Scan(&parentID, &title); err != nil {
			return nil, fmt.Errorf("读取待处理子项失败: %w", err)
		}
		if i, ok := index[parentID]; ok {
			lines[i].Subs = append(lines[i].Subs, title)
		}
	}
	if err := subRows.Err(); err != nil {
		return nil, fmt.Errorf("遍历待处理子项失败: %w", err)
	}
	return lines, nil
}

// GetDaily 取某天保存过的日报正文。found=false 表示还没存过。
func (s *Store) GetDaily(ctx context.Context, day string) (body string, found bool, err error) {
	err = s.db.QueryRowContext(ctx, `select body from daily_log where day = $1`, day).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("读取日报失败: %w", err)
	}
	return body, true, nil
}

// SaveDaily 覆盖保存某天的日报，同一天重复保存以最后一次为准。
func (s *Store) SaveDaily(ctx context.Context, day, body string) error {
	if day == "" {
		day = s.clock.Today()
	}
	if _, _, err := s.clock.Bounds(day); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `
		insert into daily_log (day, body, updated_at) values ($1, $2, $3)
		on conflict (day) do update set body = excluded.body, updated_at = excluded.updated_at`,
		day, body, s.clock.NowMilli()); err != nil {
		return fmt.Errorf("保存日报失败: %w", err)
	}
	return nil
}

// ---------- 内部 ----------

func (s *Store) getTask(ctx context.Context, q queryer, id int64) (Task, error) {
	t, err := scanTask(q.QueryRowContext(ctx,
		`select `+taskCols+` from task where id = $1 and parent_id is null`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, ErrNotFound
	}
	if err != nil {
		return Task{}, fmt.Errorf("查询任务失败: %w", err)
	}
	s.decorate(&t)

	subs, err := s.subtasksOf(ctx, q, id)
	if err != nil {
		return Task{}, err
	}
	t.Subtasks = subs
	t.SubtaskTotal = len(subs)
	for _, sub := range subs {
		if sub.Done {
			t.SubtaskDone++
		}
	}
	return t, nil
}

func (s *Store) getSubtask(ctx context.Context, q queryer, id int64) (Subtask, error) {
	sub, err := s.scanSubtask(q.QueryRowContext(ctx, `
		select id, parent_id, title, status, sort_key, created_at, done_at
		from task where id = $1 and parent_id is not null`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Subtask{}, ErrNotFound
	}
	if err != nil {
		return Subtask{}, fmt.Errorf("查询子项失败: %w", err)
	}
	return sub, nil
}

func (s *Store) subtasksOf(ctx context.Context, q queryer, parentID int64) ([]Subtask, error) {
	rows, err := q.QueryContext(ctx, `
		select id, parent_id, title, status, sort_key, created_at, done_at
		from task where parent_id = $1 order by sort_key, id`, parentID)
	if err != nil {
		return nil, fmt.Errorf("查询子项失败: %w", err)
	}
	defer rows.Close()

	out := make([]Subtask, 0, 8)
	for rows.Next() {
		sub, err := s.scanSubtask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sub)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历子项失败: %w", err)
	}
	return out, nil
}

func (s *Store) countUnfinishedSubtasks(ctx context.Context, q queryer, parentID int64) (int, error) {
	var n int
	if err := q.QueryRowContext(ctx, `
		select count(*) from task where parent_id = $1 and status <> $2`,
		parentID, StatusDone).Scan(&n); err != nil {
		return 0, fmt.Errorf("统计未完成子项失败: %w", err)
	}
	return n, nil
}

// rowScanner 让 *sql.Row 与 *sql.Rows 共用同一个扫描函数。
type rowScanner interface {
	Scan(dest ...any) error
}

func scanTask(r rowScanner) (Task, error) {
	var (
		t      Task
		doneAt sql.NullInt64
	)
	if err := r.Scan(&t.ID, &t.Title, &t.Status, &t.SortKey,
		&t.CreatedAt, &t.UpdatedAt, &doneAt, &t.Recurring); err != nil {
		return Task{}, err
	}
	if doneAt.Valid {
		t.DoneAt = &doneAt.Int64
	}
	return t, nil
}

func (s *Store) scanSubtask(r rowScanner) (Subtask, error) {
	var (
		sub    Subtask
		status string
		doneAt sql.NullInt64
	)
	if err := r.Scan(&sub.ID, &sub.ParentID, &sub.Title, &status, &sub.SortKey,
		&sub.CreatedAt, &doneAt); err != nil {
		return Subtask{}, err
	}
	sub.Done = status == StatusDone
	if doneAt.Valid {
		sub.DoneAt = &doneAt.Int64
		sub.DoneDay = s.clock.Day(doneAt.Int64)
	}
	return sub, nil
}

func (s *Store) decorate(t *Task) {
	t.CreatedDay = s.clock.Day(t.CreatedAt)
	t.UpdatedDay = s.clock.Day(t.UpdatedAt)
	if t.DoneAt != nil {
		t.DoneDay = s.clock.Day(*t.DoneAt)
	}
}

func renderReport(header string, done, pending []ReportLine) string {
	var b strings.Builder
	b.WriteString(header)
	b.WriteString("\n【今日工作内容】\n")
	writeReportLines(&b, done)
	b.WriteString("\n【明日待处理】\n")
	writeReportLines(&b, pending)
	return strings.TrimRight(b.String(), "\n")
}

func writeReportLines(b *strings.Builder, lines []ReportLine) {
	for i, line := range lines {
		fmt.Fprintf(b, "%d. %s\n", i+1, line.Title)
		for j, sub := range line.Subs {
			fmt.Fprintf(b, "   %d. %s\n", j+1, sub)
		}
	}
}
