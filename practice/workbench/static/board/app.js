// 前端只做展示与拖拽。所有时间判断都用服务端给的"今天"和日历日字符串，
// 浏览器本地时区不参与任何计算。
const $ = (sel) => document.querySelector(sel);

const COLUMNS = ['todo', 'doing', 'done'];
const SUB_LIMIT = 5;
const TODO_STALE_DAYS = 7;
const DOING_STALE_DAYS = 3;

const state = {
  tasks: [],
  doneGroups: [],      // 已完成子项的只读分组，按父任务聚合
  today: '',
  showHistory: false,
  expanded: new Set(),       // 展开子项列表的父任务 id
  expandedGroups: new Set(), // 展开已完成分组的父任务 id
  focusAdd: null,            // 刚加完子项，下一轮渲染要聚焦的父任务 id
};

let dragging = null;
let dropLine = null; // 拖拽时的插入指示线（fixed 定位，只改 style，不碰列表 DOM）
let pressTarget = null; // 卡片内按下时的落点：dragstart 的 target 永远是卡片本身，只能靠它判断起点
let dailyDay = '';

// ---------- HTTP ----------

// 工作台把看板挂在 /board/ 下，接口路径统一带前缀。
const API = '/board';

async function request(method, path, body) {
  const init = { method, headers: {} };
  if (body !== undefined) {
    init.headers['Content-Type'] = 'application/json';
    init.body = JSON.stringify(body);
  }
  const res = await fetch(API + path, init);
  if (res.status === 204) return null;

  let data = null;
  try {
    data = await res.json();
  } catch {
    data = null;
  }
  if (!res.ok) {
    let msg = (data && data.error) || `HTTP ${res.status}`;
    // 部署后旧标签页还在跑上一版 JS，会把已删除的字段发给新后端。
    // 把技术错误翻译成能操作的提示，否则只会看到 "unknown field xxx"。
    if (msg.includes('unknown field')) msg = '页面版本过旧，请刷新页面（Ctrl+Shift+R）';
    const err = new Error(msg);
    err.status = res.status;
    err.body = data || {};
    throw err;
  }
  return data;
}

async function api(method, path, body) {
  try {
    return await request(method, path, body);
  } catch (err) {
    if (err.status === 401) location.href = '/login?next=' + encodeURIComponent(location.pathname);
    throw err;
  }
}

// ---------- 启动 ----------

$('#btn-logout').addEventListener('click', async () => {
  try {
    await fetch('/api/auth/logout', { method: 'POST' });
  } finally {
    location.href = '/login';
  }
});

async function boot() {
  try {
    await refresh();
  } catch (err) {
    if (err.status === 503) {
      const note = document.createElement('p');
      note.className = 'board-err';
      note.textContent = err.message;
      document.querySelector('.board').replaceChildren(note);
      return;
    }
    toast(err.message);
  }
}

// ---------- 数据 ----------

async function refresh() {
  const data = await api('GET', '/api/tasks');
  state.tasks = data.tasks || [];
  state.doneGroups = data.done_groups || [];
  state.today = data.today;
  render();
}

function daysBetween(fromDay, toDay) {
  // 两个 YYYY-MM-DD 都按 UTC 零点解析，相减必然是整天。
  return Math.round((Date.parse(toDay) - Date.parse(fromDay)) / 86400000);
}

// 行内编辑：把目标元素原地换成输入框。
// Enter / 失焦保存，Esc 放弃；空标题恢复原值，不发请求。
// settled 守卫是必需的：refresh() 会销毁卡片并触发 blur，没有它会二次提交。
async function startEdit(target, { value, allowEmpty = false, commit }) {
  const input = document.createElement('input');
  input.type = 'text';
  input.className = 'inline-edit';
  input.value = value;
  // 兜底：卡片是 draggable 的，不挡的话在输入框里选词会冒泡成拖卡。
  // 主防线在 renderCard 的 dragstart——dragstart 的 target 是卡片而不是输入框。
  input.addEventListener('dragstart', (e) => e.preventDefault());

  target.replaceWith(input);
  input.focus();
  input.select();

  let settled = false;
  const restore = () => input.replaceWith(target);

  const finish = async (save) => {
    if (settled) return;
    settled = true;

    const next = input.value.trim();
    if (!save || next === value) {
      restore();
      return;
    }
    if (!next && !allowEmpty) {
      toast('标题不能为空');
      restore();
      return;
    }

    try {
      await commit(next);
      await refresh(); // 卡片重建，输入框随之丢弃
    } catch (err) {
      toast(err.message);
      restore();
    }
  };

  input.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') {
      e.preventDefault();
      finish(true);
    } else if (e.key === 'Escape') {
      e.preventDefault();
      finish(false);
    }
  });
  input.addEventListener('blur', () => finish(true));
}

// 停滞口径分两套：待办看"放了多久"，进行中看"多久没动"。
// title 是悬停提示，给的是具体日期而不只是天数。
// 长期任务不按创建时间算"放了 N 天"；没有待办子项时也没有"没动"可言。
function ageInfo(task) {
  if (task.status === 'done') return null;
  if (task.recurring) {
    if (task.status !== 'doing') return null;
    if (task.subtask_total === task.subtask_done) return null;
  }
  if (task.status === 'doing') {
    const days = daysBetween(task.updated_day, state.today);
    if (days <= 0) return null;
    return {
      text: `${days} 天没动`,
      stale: days >= DOING_STALE_DAYS,
      title: `最后变更 ${task.updated_day}`,
    };
  }
  const days = daysBetween(task.created_day, state.today);
  if (days <= 0) return null;
  return {
    text: `放了 ${days} 天`,
    stale: days >= TODO_STALE_DAYS,
    title: `创建于 ${task.created_day}`,
  };
}

// ---------- 渲染 ----------

function render() {
  endDrag(); // 列表要重建，残留的拖拽态一律作废（含打断拖拽留下的 .dragging）
  $('#today').textContent = state.today;

  for (const status of COLUMNS) {
    const list = document.querySelector(`.list[data-status="${status}"]`);
    list.textContent = '';

    let items;
    if (status === 'done') {
      // 真实完成卡和分组卡合在一起按完成时间倒序；服务端各自有序，这里只做归并。
      const real = state.tasks
        .filter((t) => t.status === 'done')
        .filter((t) => state.showHistory || t.done_day === state.today)
        .map((t) => ({ at: t.done_at || 0, task: t }));
      const groups = state.doneGroups
        .filter((g) => state.showHistory || g.done_day === state.today)
        .map((g) => ({ at: g.done_at || 0, group: g }));
      items = [...real, ...groups].sort((a, b) => b.at - a.at);
    } else {
      items = state.tasks
        .filter((t) => t.status === status)
        .map((t) => ({ at: 0, task: t }));
    }

    document.querySelector(`[data-count="${status}"]`).textContent = String(items.length);

    if (items.length === 0) {
      const empty = document.createElement('div');
      empty.className = 'empty';
      empty.textContent = status === 'done' ? '今天还没完成的事' : '空';
      list.appendChild(empty);
      continue;
    }
    for (const item of items) {
      list.appendChild(item.group ? renderDoneGroup(item.group) : renderCard(item.task));
    }
  }

  const historyBtn = $('#toggle-history');
  historyBtn.textContent = state.showHistory ? '收起历史' : '展开历史';
}

function renderCard(task) {
  const el = document.createElement('div');
  el.className = 'card';
  el.draggable = true;
  el.dataset.id = String(task.id);
  el.dataset.sort = String(task.sort_key);

  const titleEl = document.createElement('div');
  titleEl.className = 'card-title';
  titleEl.textContent = task.title;
  // 每张卡都能从悬停读到日期：创建时间必有，完成时间只在已完成列。
  const tips = ['双击编辑', `创建于 ${task.created_day}`];
  if (task.recurring) tips.unshift('长期任务');
  if (task.status === 'done' && task.done_day) tips.push(`完成于 ${task.done_day}`);
  titleEl.title = tips.join(' · ');
  titleEl.addEventListener('dblclick', (e) => {
    e.stopPropagation();
    startEdit(titleEl, {
      value: task.title,
      commit: (next) => api('PATCH', `/api/tasks/${task.id}`, { title: next }),
    });
  });
  el.appendChild(titleEl);

  const meta = document.createElement('div');
  meta.className = 'card-meta';
  const age = ageInfo(task);
  if (age) {
    const span = document.createElement('span');
    span.className = age.stale ? 'age-old' : 'age';
    span.textContent = age.text;
    span.title = age.title;
    meta.appendChild(span);
    el.appendChild(meta);
  }

  if (task.subtask_total > 0) el.appendChild(renderSubtasks(task));

  el.appendChild(renderSubAdd(task));

  const del = document.createElement('button');
  del.className = 'del';
  del.type = 'button';
  del.textContent = '×';
  del.title = '删除';
  del.addEventListener('click', async (e) => {
    e.stopPropagation();
    const hint = task.subtask_total > 0 ? `及其 ${task.subtask_total} 个子项` : '';
    if (!confirm(`删除「${task.title}」${hint}？`)) return;
    try {
      await api('DELETE', `/api/tasks/${task.id}`);
      await refresh();
    } catch (err) {
      toast(err.message);
    }
  });
  el.appendChild(del);

  const flag = document.createElement('button');
  flag.type = 'button';
  flag.className = task.recurring ? 'flag on' : 'flag';
  flag.textContent = '∞';
  flag.title = task.recurring
    ? '长期任务：子项全部完成后仍留在进行中；点一下取消'
    : '设为长期任务：子项全部完成后仍留在进行中';
  flag.addEventListener('click', async (e) => {
    e.stopPropagation();
    try {
      await api('PATCH', `/api/tasks/${task.id}`, { recurring: !task.recurring });
      await refresh();
    } catch (err) {
      toast(err.message);
    }
  });
  el.appendChild(flag);

  el.addEventListener('mousedown', (e) => {
    pressTarget = e.target;
  });

  el.addEventListener('dragstart', (e) => {
    const from = pressTarget;
    pressTarget = null;
    // 从子项区 / 输入框 / 按钮按下时不拖整卡：子元素上的 dragstart 挡不住，
    // 因为 dragstart 的 target 永远是卡片本身（Chrome 实测），只能看落点。
    if (e.defaultPrevented || (from && from.closest('.subwrap, .sub-add, input, button'))) {
      e.preventDefault();
      return;
    }
    dragging = { id: task.id, status: task.status, sortKey: task.sort_key };
    el.classList.add('dragging');
    e.dataTransfer.effectAllowed = 'move';
    e.dataTransfer.setData('text/plain', String(task.id));
  });

  el.addEventListener('dragend', endDrag);

  return el;
}

function renderSubtasks(task) {
  const wrap = document.createElement('div');
  wrap.className = 'subwrap';

  const total = task.subtask_total;
  const done = task.subtask_done;
  const pending = total - done;

  const row = document.createElement('div');
  row.className = 'progress-row';

  if (task.recurring) {
    // 长期任务的完成数会一直涨，进度条会永远像"快完成了"；只报待办和已完成。
    const stat = document.createElement('span');
    stat.className = 'sub-stat';
    stat.textContent = `待办 ${pending} 项 · 已完成 ${done} 项`;
    row.appendChild(stat);
  } else {
    const track = document.createElement('div');
    track.className = 'progress';
    if (done === total) track.classList.add('done');
    const bar = document.createElement('i');
    bar.style.width = `${Math.round((done / total) * 100)}%`;
    track.appendChild(bar);
    row.appendChild(track);

    const label = document.createElement('span');
    label.className = 'progress-label';
    label.textContent = `${done}/${total}`;
    row.appendChild(label);
  }
  wrap.appendChild(row);

  const all = task.subtasks || [];
  // 非完成卡只列未完成项：已完成的在已完成列的同名分组里，避免同一项出现两次。
  const list = task.status === 'done' ? all : all.filter((sub) => !sub.done);
  const expanded = state.expanded.has(task.id);
  const collapsed = !expanded && (task.status === 'done' || list.length > SUB_LIMIT);
  const shown = collapsed ? (task.status === 'done' ? [] : list.slice(0, SUB_LIMIT)) : list;

  if (shown.length > 0) {
    const ul = document.createElement('div');
    ul.className = 'subs';
    for (const sub of shown) ul.appendChild(renderSub(sub));
    wrap.appendChild(ul);
  }

  if (task.status !== 'done' && !task.recurring && list.length === 0 && done > 0) {
    const hint = document.createElement('div');
    hint.className = 'sub-hint';
    hint.textContent = `已完成 ${done} 项，见右侧「已完成」`;
    wrap.appendChild(hint);
  }

  if (task.status === 'done' || list.length > SUB_LIMIT) {
    const toggle = document.createElement('button');
    toggle.type = 'button';
    toggle.className = 'link toggle';
    const hidden = list.length - shown.length;
    toggle.textContent = collapsed ? `展开 ${hidden || list.length} 项` : '收起';
    toggle.addEventListener('click', (e) => {
      e.stopPropagation();
      if (expanded) state.expanded.delete(task.id);
      else state.expanded.add(task.id);
      refresh();
    });
    wrap.appendChild(toggle);
  }

  return wrap;
}

// 已完成分组是只读视图：整卡不可拖拽、不可改名、不能加子项。
// 里面的子项仍是真实子项：取消勾选会回到父卡，改名/删除照常生效。
function renderDoneGroup(group) {
  const el = document.createElement('div');
  el.className = 'card group';

  const title = document.createElement('div');
  title.className = 'card-title';
  title.textContent = group.title;
  title.title = `来自同名任务的已完成子项 · 最近完成 ${group.done_day || '未知'}`;
  el.appendChild(title);

  const meta = document.createElement('div');
  meta.className = 'card-meta';
  const badge = document.createElement('span');
  badge.className = 'group-badge';
  const list = group.subtasks || [];
  badge.textContent = `已完成 ${list.length} 项`;
  meta.appendChild(badge);
  el.appendChild(meta);

  const wrap = document.createElement('div');
  wrap.className = 'subwrap';

  const expanded = state.expandedGroups.has(group.parent_id);
  const collapsed = !expanded && list.length > SUB_LIMIT;
  const shown = collapsed ? list.slice(0, SUB_LIMIT) : list;

  if (shown.length > 0) {
    const ul = document.createElement('div');
    ul.className = 'subs';
    for (const sub of shown) ul.appendChild(renderSub(sub, { showDay: true }));
    wrap.appendChild(ul);
  }

  if (list.length > SUB_LIMIT) {
    const toggle = document.createElement('button');
    toggle.type = 'button';
    toggle.className = 'link toggle';
    toggle.textContent = collapsed ? `展开 ${list.length - shown.length} 项` : '收起';
    toggle.addEventListener('click', (e) => {
      e.stopPropagation();
      if (expanded) state.expandedGroups.delete(group.parent_id);
      else state.expandedGroups.add(group.parent_id);
      refresh();
    });
    wrap.appendChild(toggle);
  }

  el.appendChild(wrap);
  return el;
}

function renderSub(sub, opts = {}) {
  // 用 div 而不是 label：label 会让"点整行"切换勾选，
  // 双击编辑时会先翻两次状态，跟父任务的状态联动规则打架。
  const row = document.createElement('div');
  row.className = sub.done ? 'sub done' : 'sub';
  // 兜底，主防线见 renderCard 的 dragstart 落点判断
  row.addEventListener('dragstart', (e) => e.preventDefault());

  const box = document.createElement('input');
  box.type = 'checkbox';
  box.checked = sub.done;
  box.addEventListener('change', async () => {
    try {
      await api('PATCH', `/api/subtasks/${sub.id}`, { done: box.checked });
    } catch (err) {
      toast(err.message);
    }
    await refresh();
  });
  row.appendChild(box);

  const text = document.createElement('span');
  text.className = 'sub-title';
  text.textContent = sub.title;
  text.title = '双击编辑';
  text.addEventListener('dblclick', (e) => {
    e.stopPropagation();
    startEdit(text, {
      value: sub.title,
      commit: (next) => api('PATCH', `/api/subtasks/${sub.id}`, { title: next }),
    });
  });
  row.appendChild(text);

  if (opts.showDay && sub.done_day) {
    const day = document.createElement('span');
    day.className = 'sub-day';
    day.textContent = sub.done_day.slice(5); // YYYY-MM-DD → MM-DD
    row.appendChild(day);
  }

  const del = document.createElement('button');
  del.type = 'button';
  del.className = 'sub-del';
  del.textContent = '×';
  del.title = '删除子项';
  del.addEventListener('click', async (e) => {
    e.preventDefault();
    e.stopPropagation();
    if (!confirm(`删除子项「${sub.title}」？`)) return;
    try {
      await api('DELETE', `/api/subtasks/${sub.id}`);
      await refresh();
    } catch (err) {
      toast(err.message);
    }
  });
  row.appendChild(del);

  return row;
}

function renderSubAdd(task) {
  const form = document.createElement('form');
  form.className = 'sub-add';

  const input = document.createElement('input');
  input.type = 'text';
  input.placeholder = '+ 添加子项…';
  input.autocomplete = 'off';
  // 输入框在可拖拽的卡片里，禁止它触发卡片拖拽，否则选词会变成拖卡。
  input.addEventListener('dragstart', (e) => e.preventDefault());
  form.appendChild(input);

  if (state.focusAdd === task.id) {
    state.focusAdd = null;
    requestAnimationFrame(() => input.focus());
  }

  form.addEventListener('submit', async (e) => {
    e.preventDefault();
    const title = input.value.trim();
    if (!title) return;
    try {
      await api('POST', '/api/subtasks', { parent_id: task.id, title });
      input.value = '';
      state.focusAdd = task.id;
      await refresh();
    } catch (err) {
      toast(err.message);
    }
  });

  return form;
}

// ---------- 拖拽 ----------

// 拖拽态的唯一收尾口。只挂 dragend 会漏：拖拽被窗口/系统打断时浏览器不发
// dragend，卡片就永久停在 .dragging 的 35% 不透明度上（2026-10-26 线上实例）。
// 所以收尾挂四处：卡片 dragend、列表 drop、窗口失焦、指针抬起，外加每轮 render。
function endDrag() {
  for (const card of document.querySelectorAll('.card.dragging')) card.classList.remove('dragging');
  if (dropLine) dropLine.style.display = 'none';
  dragging = null;
}

// 插入指示线固定在 body 上，拖拽时只改 style.top/left/width。
// 往列表里插占位块是另一条路，但实测会顶动布局，Chrome 丢掉 drop 目标：
// 拖到空列松手，什么都不发生（2026-10-26 用户现场复现）。
function ensureDropLine() {
  if (!dropLine) {
    dropLine = document.createElement('div');
    dropLine.className = 'drop-line';
    document.body.appendChild(dropLine);
  }
  return dropLine;
}

function afterElement(list, y) {
  let closest = null;
  let closestOffset = Number.NEGATIVE_INFINITY;
  for (const card of list.querySelectorAll('.card:not(.dragging)')) {
    const box = card.getBoundingClientRect();
    const offset = y - box.top - box.height / 2;
    if (offset < 0 && offset > closestOffset) {
      closestOffset = offset;
      closest = card;
    }
  }
  return closest;
}

// 松手位置 → 排序键：按 DOM 顺序（= sort_key 升序）找插入点，取前后邻居中点。
// 量的时候列表里没有任何额外节点（指示线是 fixed 的），所以量到的就是卡片真实位置。
function keyAtPoint(list, y) {
  let prev = null;
  let next = null;
  for (const card of list.querySelectorAll('.card:not(.dragging)')) {
    const box = card.getBoundingClientRect();
    if (y > box.top + box.height / 2) prev = Number(card.dataset.sort);
    else {
      next = Number(card.dataset.sort);
      break;
    }
  }
  if (prev === null && next === null) return 0;
  if (prev === null) return next - 1;
  if (next === null) return prev + 1;
  return (prev + next) / 2;
}

// 换列必须发请求；同列且位置没变则一次写库都不做——否则 updated_at 被刷新，
// 「N 天没动」的计时会被白白清零。
async function moveTask(cur, status, key) {
  const moved = status !== cur.status;
  const reordered = key !== null && key !== cur.sortKey;
  if (!moved && !reordered) return;

  const patch = { status };
  if (key !== null) patch.sort_key = key;

  try {
    await api('PATCH', `/api/tasks/${cur.id}`, patch);
  } catch (err) {
    const pending = err.body && err.body.pending_subtasks;
    if (!pending) {
      toast(err.message);
      return;
    }
    if (!confirm(`还有 ${pending} 个子项未完成，一并标记完成？`)) return;
    try {
      await api('PATCH', `/api/tasks/${cur.id}`, { ...patch, complete_subtasks: true });
    } catch (err2) {
      toast(err2.message);
    }
  }
  await refresh();
}

// 挂在整列上：松手落在列头、空行、滚动条边缘也算数（只挂 .list 会漏）。
for (const col of document.querySelectorAll('.col')) {
  const list = col.querySelector('.list');

  col.addEventListener('dragover', (e) => {
    if (!dragging) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = 'move';

    // 已完成列按完成时间排序，拖到哪个位置都一样，不显示插入线。
    if (list.dataset.status === 'done') {
      if (dropLine) dropLine.style.display = 'none';
      return;
    }

    const after = afterElement(list, e.clientY);
    const box = list.getBoundingClientRect();
    const cards = list.querySelectorAll('.card:not(.dragging)');
    let y;
    if (after) y = after.getBoundingClientRect().top - 5;
    else if (cards.length) y = cards[cards.length - 1].getBoundingClientRect().bottom + 5;
    else y = box.top + 8;

    const line = ensureDropLine();
    line.style.display = 'block';
    line.style.top = `${Math.round(y)}px`;
    line.style.left = `${Math.round(box.left)}px`;
    line.style.width = `${Math.round(box.width - 9)}px`;
  });

  col.addEventListener('drop', async (e) => {
    if (!dragging) return;
    e.preventDefault();

    const cur = dragging;
    const status = list.dataset.status;
    endDrag(); // 先清指示线，再按光标位置量排序键
    // 已完成列不写 sort_key：该列按 done_at 排序，分组卡也没有 data-sort。
    const key = status === 'done' ? null : keyAtPoint(list, e.clientY);

    await moveTask(cur, status, key);
  });
}

// 拖拽正常结束时浏览器只发 pointercancel，不发 pointerup，所以这两个监听
// 不会抢在 drop 前面清状态；它们只兜"拖拽被打断"的场。
window.addEventListener('blur', endDrag);
document.addEventListener('pointerup', endDrag);

$('#toggle-history').addEventListener('click', () => {
  state.showHistory = !state.showHistory;
  render();
});

// ---------- 捕获 ----------

$('#capture').addEventListener('submit', async (e) => {
  e.preventDefault();
  const titleEl = $('#new-title');
  const title = titleEl.value.trim();
  if (!title) return;

  try {
    await api('POST', '/api/tasks', { title });
    titleEl.value = '';
    titleEl.focus();
    await refresh();
  } catch (err) {
    toast(err.message);
  }
});

// ---------- 日报 ----------

$('#btn-daily').addEventListener('click', () => openDaily(false));

async function openDaily(fresh) {
  try {
    const rep = await api('GET', `/api/report${fresh ? '?fresh=1' : ''}`);
    dailyDay = rep.day;
    $('#daily-text').value = rep.body;
    $('#daily-state').textContent = rep.saved ? '（已保存）' : '（自动生成，未保存）';
    $('#daily-modal').classList.remove('hidden');
    $('#daily-text').focus();
  } catch (err) {
    toast(err.message);
  }
}

$('#btn-close').addEventListener('click', () => {
  $('#daily-modal').classList.add('hidden');
});

$('#btn-copy').addEventListener('click', async () => {
  const text = $('#daily-text').value;
  try {
    await navigator.clipboard.writeText(text);
    toast('已复制');
    return;
  } catch {
    // 非 https 环境下 clipboard API 不可用，退回选中 + execCommand。
  }
  const ta = $('#daily-text');
  ta.select();
  const ok = document.execCommand('copy');
  toast(ok ? '已复制' : '复制失败，请手动选中');
});

$('#btn-save').addEventListener('click', async () => {
  try {
    await api('PUT', '/api/report', { day: dailyDay, body: $('#daily-text').value });
    $('#daily-state').textContent = '（已保存）';
    toast('已保存');
  } catch (err) {
    toast(err.message);
  }
});

$('#btn-fresh').addEventListener('click', () => {
  if (!confirm('按当前任务状态重新生成？手工改动会丢失。')) return;
  openDaily(true);
});

// ---------- 提示 ----------

let toastTimer = null;
function toast(msg) {
  const el = $('#toast');
  el.textContent = msg;
  el.classList.remove('hidden');
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => el.classList.add('hidden'), 2200);
}

boot();
