# tmux-qs

`tmux-qs`（tmux quick switcher）是一個用 Go 寫的 tmux session 快速切換 TUI。
介面與操作模式對齊 `~/bin/workspace`（fzf popup 流程），但完全以 tmux 原生命令
直接實作，不依賴外部 fzf / sesh 工具，並在它的基礎上額外提供：

- 顯示與切換工作區的 **git branch**
- 偵測並標示 **「等待中的 AI agent」**（claude / opencode / aider / …）
- 將文字 prompt 直接送進指定的 session / pane（`Alt-Enter`）
- 依 pane 前景程式篩選 snippet，直接送出（`Space`／`Ctrl-s`）
- 可為每個 tmux session 儲存筆記，並在清單與預覽中查看（`Ctrl-l`）
- 多重 tmux server 掃描、SSH 主機連線、Command Palette、檔案搜尋、
  版面範本（Template）
- 完整 fuzzy 過濾、**frecency 排序**（頻率 × 最近度）、釘選、標籤 / 群組過濾、滑鼠操作
- **可設定的 keybindings**（`[keybindings]`）、**輸入框歷史**（`Ctrl-↑/↓` 叫回）
- **window 層級導航**（`Ctrl-v` 列出選定 session 的 window 直接跳）
- **砍掉 session 可復原**（`Alt-u` 重建剛砍掉的 session，含 layout）
- **可選把「有等待 agent」的 session 自動置頂**（`[waiting] float_to_top`）
- Waiting 清單逐 pane 顯示 Agent 狀態；可直接進入目標 pane，並恢復 Codex / Claude 對話
- 進階 **Resurrect**：保存 window/pane layout、cwd 與執行中程式，並可週期自動存檔
- 離開時不開 TUI 的 CLI 捷徑（`--last` / `--back` / `--forward`）

依賴外部指令：`tmux`（硬依賴）、`zoxide`（可選，用於 `Ctrl-x` / `Alt-r` 來源）、
`git`（branch 偵測、自動偵測 tag）、`xdg-open`（`Alt-o` 開啟 git remote）。
Terminal 需支援 OSC 52（主流 terminal 都支援）以使用剪貼簿功能。

---

## 安裝

需求：

- Go 1.27+（僅 build 時需要；版本由 `mise.toml` 釘選，執行 `mise install` 即可取得）
- `tmux`（執行時唯一硬依賴）
- `zoxide`（可選；`Ctrl-x` 與 `Alt-r` 來源會用到）
- 支援 OSC 52 的 terminal（iTerm2、Alacritty、kitty、WezTerm、xterm…），用於剪貼簿
- 支援 `xdg-open` 或其他 URL 開啟工具，用於 `Alt-o` 開啟 git remote
- `git`（branch 偵測、自動偵測 tag、版本控制等功能會用到）

建置：

```sh
go build -o ~/bin/tmux-qs .
```

或用 Makefile：

```sh
make build      # 編出 ./tmux-qs
make install    # 編出並安裝到 ~/bin/
make test       # 跑全部單元測試
make version    # 印版本（-ldflags 注入）
make clean      # 清除 ./tmux-qs 與其他 build artifact
```

測試需要 PATH 上的 tmux 3.8 以上：真實 tmux 測試會在私有 socket 上啟動 server，
缺少 tmux 或版本較舊時直接失敗，不會略過。CI 會從官方 release 建置 tmux 3.8。

版本是 build-time 注入的：

```sh
go build -ldflags "-X main.version=v1.2.3" -o tmux-qs .
```

沒注入時 fallback 為 `dev`，所以 `tmux-qs --version` 對 local dev 也有意義。

發行：推送 `v*` tag（例如 `git tag v0.1.0 && git push origin v0.1.0`）後，CI 會先跑完測試，
再建置 linux／darwin 的 amd64／arm64 binary 與 `SHA256SUMS`，並建立 GitHub release。

### tmux 綁定

建議在 `~/.tmux.conf` 加入：

```tmux
# TUI 的色彩、滑鼠與 OSC 52 剪貼簿支援
set -g default-terminal "tmux-256color"
set -as terminal-features ",xterm*:RGB"
set -g mouse on
set -s set-clipboard on

# prefix + s：在 binding 當下保存 caller client/pane/cwd 後開 popup
bind-key s run-shell -b 'TMUX_QS_CLIENT=#{q:client_name} TMUX_QS_CALLER_PANE=#{q:pane_id} TMUX_QS_CALLER_CWD=#{q:pane_current_path} exec tmux-qs --popup=center,80%,70%,border-native'
# 直接開啟目前 pane 的 snippet 清單
bind-key S run-shell -b 'TMUX_QS_CLIENT=#{q:client_name} TMUX_QS_CALLER_PANE=#{q:pane_id} TMUX_QS_CALLER_CWD=#{q:pane_current_path} exec tmux-qs --snippets'
# 不需要 prefix 的 Alt-q。先開 picker，再按一次切回上一個不同工作區。
bind-key -n M-q run-shell -b 'TMUX_QS_CLIENT=#{q:client_name} TMUX_QS_CALLER_PANE=#{q:pane_id} TMUX_QS_CALLER_CWD=#{q:pane_current_path} exec tmux-qs --toggle'
# 取消下一行的註解，讓 Ctrl-q 也能開啟 picker。
# bind-key -n C-q run-shell -b 'TMUX_QS_CLIENT=#{q:client_name} TMUX_QS_CALLER_PANE=#{q:pane_id} TMUX_QS_CALLER_CWD=#{q:pane_current_path} exec tmux-qs --toggle'
```

若要從 tmux pane 按一次就切換，把兩行的 `--toggle` 改成 `--last`。
picker 開啟時使用 [`[keybindings]`](docs/configuration.md#keybindings) 的 `toggle-close` 設定。

如果 terminal 不是 xterm 相容類型，請把 `xterm*` 改成實際的 `$TERM` pattern。
在 shell 直接打 `tmux-qs` 也會自動開 popup（確認 `TMUX` 指向可用 server 時）。
在 tmux 外直接執行且沒有帶 CLI 參數時，會跳過 picker，直接 attach 到最近活動的
tmux client 所使用的 session；如果沒有 attached client，才回退到 `last-session`
記錄中仍存在的 session。若已關掉最後一個 window 而結束該 session，不會自動
重建；沒有可連線的記錄時回到 inline 選單。明確使用
`--no-popup`、`--all-servers` 或其他 CLI 參數時，仍依原本流程開啟 picker。
若 SSH 帶入的是來源主機上的失效 `TMUX` socket，會自動退回目前終端的 inline 選單。

也可以讓 tmux 直接建立 popup；這適合不需要 `--toggle` 的獨立按鍵。此時要把
caller identity 一起傳入，避免 snippet 或多 client 操作失去原始 pane：

```tmux
bind-key p display-popup -E -w 80% -h 70% \
  -d "#{pane_current_path}" -T " tmux-qs " \
  "TMUX_QS_POPUP=1 TMUX_QS_CLIENT=#{q:client_name} TMUX_QS_CALLER_PANE=#{q:pane_id} TMUX_QS_CALLER_CWD=#{q:pane_current_path} exec tmux-qs --no-popup"
```

### 快速連按 M-q（`--toggle`）在系統 lag 下的行為

`--toggle` 設計成「按一次開 picker、再按一次關掉並切回上一個不同工作區」。
一般 session 與它的 `-eink` 配對（例如 `hufu`／`hufu-eink`）視為同一工作區，
不會互相當作快速切換目標。若目前 client 沒有不同工作區的 previous session，
會改用最近活動的其他 client 所在的不同工作區；此備援也會略過目前的配對。
`Ctrl-q` 若綁定相同的 `--toggle` 命令，也遵循此規則。切換時使用已檢查的完整
session 名稱，即使期間 previous session 改變，也不會改跳到目前的 `-eink` 配對；
目標消失時不會以名稱前綴配對到其他 session。
兩者都找不到時則保持 picker 開啟。`run-shell -b` 是非阻塞的，**快速按兩下**會
spawn 兩個 `tmux-qs` 行程同時跑。
在 picker 內按 `Alt-q`（或設定給 `toggle-close` 的按鍵）會先嘗試切換，成功才關閉介面；沒有可切換的工作區或
tmux 切換失敗時，會保留目前清單與輸入並顯示原因，不以 `exit 1` 結束。
在系統 lag 下這個 race window 會被拉大，會看到三種問題：

1. `pgrep -x tmux-qs` 抓到 parent + child 兩個行程，舊版會把 parent 也殺掉
2. 第二次按的行程讀 `~/.cache/tmux-qs/last-session` 時，第一次按的 popup child
   還沒把檔案寫好 → `no last session recorded` → 舊版會 `exit 1`
3. SIGTERM 風暴讓 tmux 的 `display-popup` 機制進入怪狀態

新版本加了四層保護：

| 保護 | 機制 | 解決的問題 |
|------|------|------------|
| 1. flock | `~/.cache/tmux-qs/toggle.lock` 序列化兩次 invocation | 不讓兩個 toggle 同時執行關閉流程 |
| 2. startup marker | 每個 client 一個短生命週期 marker；第二次按在 child 出現前寫入 close request | 首次開啟不用輪詢 PID 等 120ms，快速連按仍會關閉 |
| 3. 精準殺 popup child（Linux） | 透過 `/proc/<pid>/environ` 同時比對 `TMUX_QS_POPUP=1` 與 `TMUX_QS_CLIENT` | 只關閉目前 tmux client 的 popup child，不影響其他 terminal/client |
| 4. graceful fallback | 無 previous session 時找最近活動的其他 client | 找不到不同 session 時保持 picker 開啟，不 `exit 1` |

Linux 上若舊 popup 的終端已被移除，即使程序仍在執行，直接啟動或按 `--toggle` 快捷鍵也能重新開啟清單。無法讀取程序環境時，`--toggle` 會略過該程序。

若是剛 attach 的新 client、尚無 previous session，startup marker 收到 close request
時會切到最近活動的其他 client 所在 session；若不存在，picker 會保持開啟，也不會
顯示 `can't find last session`。

實作細節在 `toggle_lock.go`、`popup_child.go`、`main.go:runToggle`。Layer 1
的 `tryAcquireToggleLock` 用 `syscall.Flock + LOCK_EX | LOCK_NB`，沒拿到
lock 就 early return；startup marker 會在 popup child 啟動時立即移除，若期間收到
第二次 M-q，child 會依上述 fallback 決定切換或保留 picker。既有 child 的關閉流程則最多等
200ms，並 sleep 50ms
（給 OS 收 zombie 的時間），再嘗試 `lastSessionSwitch`。

macOS / BSD 沒有 `/proc`，Layer 3 退回舊行為（殺全部），但在那些平台上
fork-bomb-style 的系統 lag 極少見，不影響日常使用。

驗證：連按 M-q 兩下、三下、四下都不應該出現 `exit 1` 或 zombie popup。
如果想強制重現 lag 場景：`sudo tc qdisc add dev lo root netem delay 200ms`。

---

## TUI 操作總覽

TUI 啟動時是一個由輸入框、提示列、列表組成的畫面。鍵盤輸入即時 fuzzy 過濾
列表。鍵盤 / 滑鼠可自由切換各種模式與來源；每一個鍵都會即時反映在畫面上。

### 模糊比對與排序

- **無輸入時**，Sessions 與 All（`Ctrl-a`）在標題列顯示 `Current: 名稱`。
  清單依序列出釘選、等待回應（啟用 `float_to_top` 時）、其他工作區及目錄。
  目前工作區即使已釘選或正在等待，也會標上 `[current]` 並排在最後。
  只有這一列時仍可選取。開始搜尋後取消這項降權，其他視圖維持各自的排序。
  `Ctrl-w` 依 Agent 狀態與等待時間排序；`Files` 與 `Commands` 保留其來源原始順序
- **開始操作後順序固定**：清單建立後，第一次按鍵或移動滑鼠起，背景更新
  （等待狀態、zoxide／git 補充資料、tmux 變動）不再移動畫面上已有的列；
  新出現的列加在最後，消失的列直接移除。輸入搜尋、切換來源或重新載入時
  才會重新排序
- **有輸入時**：依 fuzzy 分數排序，使用 fzf 的 `FuzzyMatchV2`（`path`
  scheme），所以 word boundary（尤其是 `/` 之後的路徑段第一個字）、連續字元
  會加分，字元跳躍（gap）扣分
  - 多詞查詢以空白分隔，每個詞都必須命中
  - **Smart-case**：查詢全小寫 → 忽略大小寫；查詢含大寫字母 → 該詞改為
    大小寫敏感（想用大寫縮小範圍時很有用）
  - 命中字元在 list 裡會以**反白高亮**顯示（多詞命中位置會去重）
  - 查詢若完整符合路徑最後一段目錄名稱，該項目優先；其餘 fuzzy 分數相同時，較短的路徑優先於 Git、zoxide 與 frecency 等 metadata
- 路徑項目會以 `~` 取代 home prefix
- **效能**：比對重用 fzf 的 slab 並快取每個 entry 的字元表，所以連續打字時
  不會每個按鍵都對整個列表重新配置記憶體；列表很大（≥1500 筆）時比對會跨核心
  平行化

### Frecency 排序

每次按 `Enter` 連線時，session / path 名稱會寫入 `~/.cache/tmux-qs/recent.json`
（`$XDG_CACHE_HOME/tmux-qs/recent.json` 為主），記錄**選取次數**與**最後選取時間**。
同一優先級的執行中 session 先依最近造訪順序排列，再依 tmux 的
`#{session_activity}` 排列。pane 與 window 列沿用所屬 session 的順序。沒有 tmux 活動時間的
設定項目與目錄，才使用 **frecency** 分數：以選取次數為基礎，乘上一個隨「上次選取
多久以前」遞減的權重（<1h ×4、<1d ×2、<1w ×0.5、更舊 ×0.25）。`Files` 與
`Commands` 不套用這個排序，保留原順序。

有輸入查詢時，fuzzy 分數仍是主排序鍵，frecency 只作為同分時的 tie-break。

### 模式（Mode）

TUI 內有多個畫面模式，由 `uiMode` 控制：

| 模式 | 進入 | 用途 |
|------|------|------|
| `modeList` | 預設 | 主列表 |
| `modeBranch` | `Ctrl-b` | 列出選定 repo 的 git branches |
| `modeHelp` | `?` | 可搜尋、分類的[說明頁](docs/keybindings.md#說明頁)（獨立處理按鍵與滑鼠；`?` 或 `Esc` 恢復原畫面） |
| `modeFiles` | `Ctrl-f` | 在選定／目前目錄下 fuzzy 搜尋檔案 |
| `modeAgentSelect` | `Alt-v` / `Alt-t` | 選擇 AI agent / 套用 template |
| `modeTag` | `Ctrl-,` | 依標籤過濾 |
| `modeGroup` | `Ctrl-;` | 依群組過濾（config 內 `group` 欄位） |
| `modeSessionNote` | `Ctrl-l` 或 snippet 首項 | 編輯選定 session 的多行筆記 |

加上 `--vim` 時，清單模式會啟用 vim 雙模態（`vimInsert` / `vimNormal`），由
`Esc` 切換。預設關閉；此時在最外層按 `Esc` 會直接離開 TUI（最外層是啟動時的清單；以 tab 或快捷鍵切到 Panes、Waiting 等其他來源後，`Esc` 先回到啟動清單，再按一次才離開），在子視圖或 modal 中則逐層返回並恢復上一層的來源、搜尋字串、篩選條件、選取身分、清單與預覽位置。

### Vim 子模式

以 `--vim` 啟動時，`modeList` 內可在 vim 風格下操作：

- `Esc` / `i` / `a` / `/`：insert ↔ normal 切換
  - `Esc`：insert 模式按 Esc 進入 normal；normal 模式按 Esc 若有上一層則返回並恢復狀態，在最外層才離開 TUI
  - `/`：進入 normal 之後按 `/` 直接 focus 輸入框並切回 insert
- normal 模式支援：
  - `j` / `k`：下 / 上移動（可加數字 prefix，例如 `5j` 往下 5 行）
  - `gg` / `G`：跳到第一 / 最後一行
  - `dd`：刪除選取 session（同 `Ctrl-d` 的雙按確認流程）；若有標記則批次刪除
  - `yy`：複製選定 entry 目錄（同 `Ctrl-y`）
  - `S`：把輸入框文字批次送到所有標記的 sessions（同 Alt-Enter 的多目標版）
  - `u`：清除所有標記
  - `Space`：開啟選定 pane 的 snippet picker
  - `:q` / `Ctrl-c`：立即離開 TUI；`Esc`：逐層返回上一層，最外層離開 TUI
- normal 模式中輸入框游標會被隱藏、輸入框會以「-- NORMAL --」指示取代
  （若已輸入 count prefix，會顯示 `-- NORMAL 5 --`）
- **normal 模式的快捷鍵 fall-through**：除了上面列的 vim 專屬鍵（`j` / `k` /
  `G` / `gg` / `dd` / `yy` / `S` / `u` / `Space` / `Enter` / `Esc` / `Ctrl-c` /
  `i` / `a` / `/`）以外，**所有 insert mode 的快捷鍵在 normal mode 也有效**——
  例如 `Ctrl-y`（剪貼簿）、`alt+up` / `alt+down`（preview 捲動）、`?`（help）、
  `tab`（cursor 下移）、所有 `Ctrl-` 開頭的 source 切換、以及 `alt+` 開頭的
  操作。設計原則：vim 專屬語意只在會跟 vim 衝突的鍵上保留，其它一律跟 insert
  模式共享同一個 handler（行為、錯誤訊息、history 寫入都一致）。

---

## 文件

| 文件 | 內容 |
| --- | --- |
| [依 tmux client 寬度切換主題](docs/theme.md) | 依 client 寬度切換深淺色主題、電子紙顯示 |
| [命令列介面](docs/cli.md) | 所有命令列旗標與子指令 |
| [完整按鍵一覽](docs/keybindings.md) | 每個模式的完整按鍵表、說明頁 |
| [連線行為（Enter / Alt-l / Alt-Enter / Alt-v）](docs/connect.md) | `Enter`／`Alt-l`／`Alt-Enter`／`Alt-v` 的連線規則 |
| [等待中的 Agent 偵測](docs/waiting.md) | 等待中 Agent 的偵測方式與設定 |
| [功能說明](docs/features.md) | 剪貼簿、Git branch、版面、預覽、Tag／Group、釘選、Command Palette、Panes、SSH、清理、Loop Sessions、多重 Server |
| [設定檔（Configuration）](docs/configuration.md) | `config.toml` 的所有區段，含 `[keybindings]` |
| [資料與架構](docs/internals.md) | 資料檔案位置與程式架構 |
