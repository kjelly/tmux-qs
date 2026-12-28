# 設定檔（Configuration）

## 搜尋順序

第一次啟動且完全找不到設定檔時，會自動產生範例檔至
`$XDG_CONFIG_HOME/tmux-qs/config.toml`（若 `XDG_CONFIG_HOME` 未設則
`~/.config/tmux-qs/config.toml`）。

搜尋順序（先找到的優先；都不存在才會在 `$HOME/.config/tmux-qs/config.toml`
寫入範例）：

1. `$TMUX_QS_CONFIG`（絕對路徑，環境變數）
2. `$XDG_CONFIG_HOME/tmux-qs/config.toml`
3. `~/.config/tmux-qs/config.toml`
4. `~/.tmux-qs.toml`

TUI 啟動後會週期性檢查 mtime 並在需要時重讀（hot-reload）；因此修改設定後
不需要重啟 tmux-qs，下次來源切換或 reload 行為就會套用新設定。

## 分檔管理 snippets

可把 snippets 拆成多個 TOML 檔，放在
`$XDG_CONFIG_HOME/tmux-qs/snippets/`（預設 `~/.config/tmux-qs/snippets/`）。
所有 `.toml` 檔會依檔名排序載入，並接在主設定檔的 `[[snippet]]` 後面；
新增、修改或刪除檔案都會熱重載。資料夾中的 snippet 使用與主設定相同的
`[[snippet]]` 欄位，包括 `paths`、`commands`、`favorite` 和 `submit`。

例如可按專案分檔：

```text
~/.config/tmux-qs/snippets/
├── api-service.toml
├── tmux-qs.toml
└── writing.toml
```

只要主設定或分檔中至少有一個自訂 snippet，就會以合併後的自訂清單取代
內建 snippet 清單；完全沒有自訂 snippet 時才使用內建項目。`--print-config`
也會輸出合併後的結果，並在 snippet TOML 格式錯誤時回報錯誤。

## 範例檔

```toml
# tmux-qs configuration
# 第一次啟動且完全找不到設定檔時，會自動寫入範例到 XDG 路徑。
# 後續的修改不會被覆蓋。

[waiting]
commands = [
  "claude", "opencode", "aider", "ollama", "codex",
  "cursor", "cody", "continue", "gpt", "copilot", "crush",
]

# 預設為空。加 ["nu", "bash", "zsh", "fish", "sh", "python", "nvim", "vim"]
# 等可讓閒置的 shell / REPL 在 tty 沒動一段時間後也被視為 waiting。
# 不設定的話，nu / bash / nvim 等閒置時不會被視為 waiting，避免「正在跑
# long-running build 的 shell 被誤判」的情況。
idle_shells = []

# 只放結構性的 prompt 訊號（continue?、yes.*no、[Y/n]、human: 等）
# 不放 process 名稱，避免 Claude Code 啟動 banner 含 "claude" 字串時誤判。
prompt_regex = [
  "continue\\?",
  "yes.*no",
  "\\[Y/n\\]|\\[y/N\\]",
  "human:|assistant:",
]

idle_threshold = "30s"
poll_interval  = "5s"
event_updates = true # 支援時以 monitor 喚醒；false 僅使用 polling（例如降低 e-ink 更新頻率）

# Preview panel repository details (both default to true).
[preview]
# git_status = false
# git_log = false

# Optional: Picker 顯示後端設定 (popup | floating)
[ui]
# backend = "popup"
# floating_modal = false
# session_title = false # 不在 session 列顯示作用中 pane 的終端標題（預設顯示）

# Optional: override TUI 顏色（ANSI 16-color 數字；空字串 = 用預設）
[style]
# cursor   = "212"  # 游標所在 row 的標記
# selected = "212"  # 游標所在 entry 的文字
# branch   = "36"   # git branch 標註
# dim      = ""     # headers / 狀態列（淡灰）
# error    = "203"  # 錯誤訊息
# warn     = "214"  # waiting 警告
# success  = "42"   # 複製確認

# Optional: 在新 session 跑 layout script
[layout]
# enable_scripts = true
# script_names = [".tmux-qs.sh", ".tmux.sh"]
# pane_shells = ["nu", "nvim", "fish", "bash", "zsh"]
# agent = "claude"   # Alt-v 預設選的 agent（不選時的 fallback）

# Optional: 使用者自定命名 session（Ctrl-g）
# name = 顯示用的名字；path = 該 session 根目錄（"~" 會展開）
# tags = 標籤；group = 群組（用於 Ctrl-; 過濾）
#
# [[session]]
# name = "docs"
# path = "~/projects/docs"
# tags = ["go", "ci"]
# group = "work"
#
# [[session]]
# name = "scratch"
# path = "/tmp/scratch"
# group = "personal"

# Optional: templates 自動套用 split / 額外命令
# {session}、{path} 會被替換為 session 名稱與路徑
# （值含空白或 shell 特殊字元時會自動加上引號）
# [[template]]
# name = "node-template"
# detect_files = ["package.json"]
# windows = [
#   { name = "editor", command = "nvim ." },
#   { name = "shell", command = "", split = "horizontal" },
#   { name = "dev", command = "npm run dev", split = "vertical" },
# ]
# commands = [
#   "tmux send-keys -t {session}:dev 'npm run dev' Enter",
# ]

# Optional: Command Palette 使用者自定指令
# [[command]]
# name = "Git: Pull current session"
# cmd = "tmux send-keys -t {session} 'git pull' Enter"
#
# cmd 由 sh -c 執行且不接終端。{session}、{path} 會依所在的引號情境自動加上
# shell 引號，路徑含空白或 shell 運算子時仍是單一參數。
#
# argv 不經 shell 直接啟動程式：每個元素是一個參數，佔位符原樣帶入。
# 同時設定 cmd 與 argv 時以 argv 為準。
#   open = "window"（預設）| "split" | "popup" | "background"
#   cwd  = 工作目錄，預設 "{path}"
#   keep = true 時，程式結束後保留 window／split／popup
# [[command]]
# name = "tmux-ai: PR loop"
# argv = ["tmux-ai", "pr-loop"]
# open = "window"

# Optional: pane-aware snippets (Space for current session; Ctrl-s for selected target). commands matches the target pane's
# foreground command; omit it for a snippet available in every pane. The
# built-in defaults mirror fzf-send-keys.nu for nvim, codex, claude, crush,
# opencode, and ollama. `text` sends literal text; `keys` uses tmux notation.
# `paths` optionally limits a snippet to a directory and its descendants,
# matched against the target pane's tmux working directory. Omit it for a
# snippet available from every directory. `~` is expanded to the home directory.
# `name` is optional: it defaults to text, or to the joined key sequence. Set
# it only when the picker should show a shorter or different label. A preview
# is shown before anything is sent.
# Reusable command sets avoid repeating the same foreground programs. A
# snippet may combine command_sets with one-off commands; matching uses their
# union. An unknown set disables that snippet instead of making it global.
# [snippet_command_sets]
# nvim = ["nvim"]
# agent = ["opencode", "ollama", "codex", "claude", "crush", "agy"]
#
# [[snippet]]
# command_sets = ["agent"]
# paths = ["~/src/my-project"]
# text = "/continue"
# submit = true
# favorite = true  # place this action first for controller-friendly use
# Snippets with the same text or tmux key sequence are displayed only once;
# context snippets take precedence over configured/recent duplicates.

# Built-in agent actions (when no custom [[snippet]] entries replace the
# defaults) include Continue, Review changes, Review and fix, Run tests,
# and Run and fix tests. They are marked
# favorite and submit automatically, so a controller can select them with the
# stick and confirm with Enter without opening an on-screen keyboard.
#
# [[snippet]]
# keys = ["C-c"]

# Display label differs from the submitted prompt:
# [[snippet]]
# name = "Review changes"
# command_sets = ["agent"]
# commands = ["cloud"] # optional one-off additions
# text = "review the current changes and report any issues"
# submit = true

# 自訂畫面動態選單規則（支援複數關鍵字與正則捕捉 $1）
# `name` 在 dynamic_snippet 也可省略；預設使用展開 `$1` 後的 `text`。
# [[dynamic_snippet]]
# name = "檢查錯誤: $1"
# command_sets = ["agent"]
# matches = ["錯誤", "error", "FAIL:\\s+(\\w+)"]
# text = "inspect error $1"
# submit = true
# favorite = true

# Optional: Snippet 剪貼簿來源設定
# [clipboard]
# source = "tmux-buffer"  # off | tmux-buffer | terminal
# timeout = "250ms"
# max_bytes = 4096
# 說明：terminal 來源使用 OSC 52 query (refresh-client -l)，為明確 opt-in 的
# best-effort 模式；tmux 底層並未提供 OSC 52 reply correlation ID，若有其他程式同時寫入
# paste buffer 可能發生衝突。預設使用安全的 tmux-buffer。
```

## `commands` 與 `idle_shells` 差異

- `commands`：foreground command 命中任一即視為 AI agent
- `idle_shells`：foreground command 命中任一即視為「閒置的互動式 shell /
  REPL」

兩個列表的 command 都會觸發偵測；`isAllowed` 過濾會擋掉所有不在這兩個列表
內的 cmd。

> 預設 `idle_shells = []` 設計的用意是：避免「正在跑 long-running build 的
> shell 被誤判為 waiting」。把常見的互動式 shell / REPL（如 `nu` / `bash`
> / `nvim`）顯式加入 `idle_shells` 才會被偵測。

## `prompt_regex`

`regexp.MatchString` 對 pane 的 capture buffer 測試；壞 regex 會被略過並
印出警告。**只放結構性 prompt 訊號**，不放 process 名稱。

## `[resurrect]`

控制 Command Palette 的 Resurrect 存 / 還原：

- `restore_programs`：還原時允許重新啟動的前景程式白名單。不在名單內的
  pane 只會還原成空 shell——避免還原時誤跑當初剛好在跑的任意（可能危險的）
  指令。預設含常見編輯器 / 監看工具（`nvim`、`vim`、`htop`、`lazygit`、`ssh`…）
- `auto_save_interval`：設成非零的 Go duration（如 `"15m"`）後，TUI 開著時
  會以該間隔靜默存檔。留空（預設）為關閉

## `[keybindings]`

每個 action 可指定一個按鍵字串或一組按鍵陣列。重新綁定時，把預設鍵也列進陣列就能保留它。
按鍵語法同 Bubble Tea（`ctrl+w`、
`alt+enter`、`ctrl+1`），也接受 `c-` / `m-` / `a-` / `s-` 前綴別名。

```toml
[keybindings]
waiting = "ctrl+1"   # 把「列出等待中 agent」從 Ctrl-w 改到 Ctrl-1
kill    = "ctrl+k"
toggle-close = ["alt+q", "ctrl+q"]  # picker 內兩個鍵都可切回上一個工作區
```

可用 action：`all`、`tmux`、`configs`、`zoxide`、`zoxide-root`、`find`、
`panes`、`windows`、`ssh`、`commands`、`waiting`、`cleanup`、`copy`、`rename`、
`kill`、`branch`、`pin`、`agent`、`template`、`files`、`new-session`、
`open-remote`、`read-only`、`send`、`snippets`、`toggle-close`、`tag-filter`、`group-filter`、`detail`、
`note`、`jump-next`、`jump-prev`、`visit-back`、`visit-fwd`、`preview-up`、
`preview-down`、`undo`。核心導航（上 / 下 / Enter / Esc / 說明 / 離開）刻意不可
重綁，避免設錯讓 picker 無法操作。未知 action 名稱會印警告並忽略。

## `[waiting] notify`

等待通知可使用的管道，預設 `["bell", "status"]`；可另外加入 `osc`、`desktop`，
空清單關閉通知。各管道的內容見 [waiting.md](waiting.md)。

## 設定檔解析失敗

會印出警告並沿用預設值。範例檔只會在「完全找不到任何設定檔」時寫入，後續
的修改不會被覆蓋。
