# 資料與架構

## 資料持久化

TUI 會在 XDG 目錄下維護多份小型 cache / state：

| 檔案 | 用途 |
|------|------|
| `~/.cache/tmux-qs/recent.json` | frecency 排序資料（選取次數 + 最後選取時間，`recordTouch`） |
| `~/.cache/tmux-qs/input-history.txt` | 輸入框歷史（`Ctrl-↑/↓` 叫回），最多 200 筆 |
| `~/.cache/tmux-qs/last-view.json` | 60 秒內重開時還原上次的 TUI list 狀態（`src` / `mode` / 過濾 / `cursor` / `tag` / `group` / `vim mode` / preview scroll / `showDetail`）。`--last` / `--back` / `--forward` / `--toggle` / `--all-servers` / 顯式 `--server` / `--socket` 都會抑制還原。如果 60s 內重開沒還原，先確認 `make build && cp tmux-qs ~/bin/`（或你的 `$PATH` 安裝位置）— popup 模式下是子行程在跑，stale binary 會讓所有新邏輯失效。執行時 stdout 會印 `tmux-qs: restoring last view from ...` 或 `tmux-qs: no last view to restore ...` 來驗證讀寫 |
| `~/.cache/tmux-qs/last-session` | 上一個 attached session 名（`--last` 與 tmux 外無 client 時作 fallback） |
| `~/.cache/tmux-qs/visit-stack.json` | visit stack（`--back` / `--forward` 用），最多 20 筆 |
| `~/.cache/tmux-qs/waiting.json` | waiting snapshot 5 秒 cache |
| `~/.cache/tmux-qs/screen-state.json` | 各 pane 的畫面雜湊與起始時間（不含畫面內容），供重開 picker 時沿用閒置時間 |
| `~/.cache/tmux-qs/notified.json` | 各 pane 最近一次等待通知的時間，picker 與 `agent-event` hook 共用以去除重複通知 |
| `~/.cache/tmux-qs/session-notes.json` | 每個 tmux server/session 的持久化筆記 |
| `~/.config/tmux-qs/config.toml` | 設定檔（搜尋順序見上） |
| `~/.config/tmux-qs/pinned.txt` | 釘選清單 |
| `~/.local/state/tmux-qs/resurrect.json` | Resurrect save/restore 狀態 |

所有 cache 寫入都是 best-effort，I/O 失敗會被忽略（不會打斷 TUI）。

---

## 架構簡介

主要 module 對應的 .go 檔：

| 檔案 | 內容 |
|------|------|
| `main.go` | CLI 解析、模式選擇（`--last` / `--back` / `--toggle`）、popup 啟動、TUI 進入 |
| `ui.go` | Bubble Tea model、Update（依訊息型別分派）、列表 / 預覽 / 輸入框狀態 |
| `update_handlers.go` | 各訊息型別的處理函式（`handle<訊息型別>`），由 Update 呼叫 |
| `view.go` | View 渲染（list、preview、detail）、fuzzy match 高亮 |
| `keybindings.go` | 全部按鍵 dispatch（含 vim normal 模式）、fuzzy 評分 |
| `keymap.go` | `[keybindings]` 重綁：action→key 預設表、pressed→canonical 轉換 |
| `history.go` | 輸入框歷史的讀寫（`input-history.txt`） |
| `help.go` | 說明頁的分類內容（`helpCategories`）、搜尋、按鍵、滑鼠與渲染；按鍵由 `keymap.go` 產生 |
| `sources.go` | 所有 `loadSource` 種類、zoxide / find / panes / ssh / cleanup / commands 載入 |
| `connect.go` | `connect()` 決策樹、session 建立、layout script、template 套用、pane pick |
| `git.go` | branch 解析（讀 `.git/HEAD`，不 fork）、`switchBranch`、`isGitDirty` |
| `watch.go` | pane watcher、waiting 偵測、backoff、prevBuf 比較 |
| `cache.go` | waiting snapshot JSON cache |
| `recent.go` | frecency sort（頻率 × 最近度）與 `recent.json` |
| `pinned.go` | `pinned.txt` 讀寫 |
| `visit_stack.go` | last-session 與 visit stack JSON 持久化 |
| `commands.go` | Command Palette 內建指令、Resurrect save/restore |
| `clipboard.go` | OSC 52 escape sequence 寫剪貼簿 |
| `tmux_server.go` | tmux server spec（`-L` / `-S`）解析、`--all-servers` 掃描 |
| `config.go` | TOML 設定載入、mergeConfig、example config 寫入 |
| `session_meta.go` | session 的 activity / created 時間抓取 |
| `session_notes.go` | session 筆記的編輯器、XDG cache 與持久化 |
| `session_cmd.go` | new session / rename session 命令 |
| `exec.go` | 外部指令執行（含 5 秒 timeout）、`isCommandInstalled` |
| `notify.go` | 桌面通知（`notify-send` / `osascript`）與 bell |
| `popup.go` | `tmux display-popup` 啟動 |
| `styles.go` | lipgloss 樣式（顏色從 config 覆寫） |
| `xdg.go` | XDG 路徑解析 |

### 資料流

1. `main` 決定要 `--last` / `--back` / tmux 外直接 attach 最近活動 client 的 session / 開 popup / 直接開 TUI
2. TUI 啟動時 `newModel()` 會：
   - 載入 recency / pinned / config
   - 抓 `attached session` 的 self-pane id（`selfPaneValueCmd`）
   - 啟動第一個 `watchCmd` ticker
   - 觸發初始 source 載入（`loadSource(srcDefault)`）
3. 預設 source 先在背景取得 tmux/config sessions，再漸進合併 zoxide 目錄；
   每個階段都記錄耗時。結果以 `itemsMsg` 送回 Update；
   每次切換來源都有遞增版本，晚到的舊結果與舊 Git 標註會被丟棄，不會覆蓋目前列表。
4. Items 進來後會觸發：
   - branch 標註（`annotateCmd`，平行讀 `.git/HEAD`）
   - dirty 標註（`dirtyCmd`，平行 `git status --porcelain`）
5. `Enter` 觸發 `choose()` → 寫 recency → 依 entry 種類呼叫 `connect()`

### 為何不依賴 `fzf` / `sesh`

這個程式從早期 wrapper `~/bin/workspace` 演化而來，但完全以 tmux 原生命令直
接實作 connect / branch 偵測 / waiting 偵測 / recency，好處是：

- 沒有 `sesh connect <name>` 的 fork 開銷
- 不需要 `sesh.toml` 維護 session 與路徑對應（直接從 `tmux list-sessions`
  的 `#{session_path}` 抓）
- 能在 popup 內做更精細的 tmux 互動（`select-pane`、`send-keys`、template）
- waiting 偵測需要的 prompt / stuck / idle 訊號都得直接碰 tmux state


### tmux 3.8 Waiting 事件更新

支援 `set-hook -B` 與 `wait-for -E` 的 server 會使用每秒檢查一次的 monitor，監看 pane 輸出 generation、Agent 明確狀態與 pane／window／session 變化。事件合併後喚醒 Waiting／預覽，清單依來源的顯示資料變化刷新：session 清單只看名稱、根目錄與 window／pane 數量，不會因 pane 執行命令或切換目錄而重載；pane 清單則追蹤其顯示欄位，連續更新最多每個 poll interval 重載一次，選取依 pane ID 保留。首次載入會建立基準，背景刷新保留輸入、選取、Git 標記與診斷；zoxide 目錄延遲載入期間保留原目錄列，Git 資訊延遲到達後重新排序也保留選取。並保留 `poll_interval` 定期校正 idle timeout、snooze 到期與漏事件。Monitor 首次採樣與訂閱建立之間的競態由定期校正涵蓋。

等待成員沒有改變時，Sessions／All 不會重做搜尋與排序，通知與 pane 預覽仍照常更新。
`waiting.pinned_only = true` 時，只擷取已釘選 session 的等待偵測畫面；未釘選 pane
的 metadata、輸出變化與手動選取預覽仍保留。

每個 server 的事件接收程序與具唯一名稱的臨時 monitor 由 TUI 擁有，Esc、TERM、HUP 與 tmux 關閉 pane 時取消並清理。Monitor 名稱記錄 boot ID、PID namespace、擁有者 PID 與程序啟動識別；下次啟動只清除同 boot／namespace 中已結束擁有者的 monitor，保留其他執行中 TUI 與自訂 monitor。斷線後重新探測能力並重連。舊版 server 與 `event_updates = false` 保留 polling，不啟用事件觸發的來源刷新；多 server 的 pane ID、capture 與預覽狀態依 endpoint 隔離。OSC 133 命令開始／結束／提示符只觸發重新評估，不表示 Agent 完成或等待批准。手把與鍵盤映射維持原設定。
