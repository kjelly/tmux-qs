# 完整按鍵一覽

## 移動 / 輸入

| 按鍵 | 功能 |
|------|------|
| 任意輸入 | fuzzy 過濾；無輸入保留原順序，有輸入依分數排序 |
| `Tab` | 切換 session mode 與 window mode（每個 pane 一行），新清單載入前清單區暫時清空並顯示 `… Loading`；在 snippet 清單中循環切換分類，其他暫時性選單中等同 `↓` |
| `Shift-Tab` | 上一個（不循環） |
| `Ctrl-n` / `Ctrl-p` | 下 / 上 |
| `↑` / `↓` 或 `Ctrl-j` / `Ctrl-k` | 下 / 上 |
| `Alt-j` / `Alt-k` | **跳到下一個 / 上一個已存在的 tmux session**（循環） |
| `Alt-←` / `Alt-→` | visit stack 上一個 / 下一個 session |
| `Alt-↑` / `Alt-↓` | 預覽面板上 / 下捲一行 |
| `PgUp` / `PgDn` | 預覽面板翻頁 |
| `Esc` | 搜尋編輯模式下先退出搜尋編輯並保留查詢與結果（啟用 `--vim` 時同時回到 normal 模式）；否則逐層返回（snippets、Agent／Template、Files、Git 分支、標籤、群組、筆記、Actions／Loop Sessions、Windows、Cleanup 確認、說明），恢復上一層的來源、搜尋字串、篩選條件、選取身分、清單與預覽位置；最外層離開 TUI。啟用 `--vim` 時，insert 模式先切到 normal，normal 模式再逐層返回或離開。手把 B 鍵映射不變 |
| `Ctrl-c` | 立即離開 TUI |

## 連線 / 編輯 session

| 按鍵 | 功能 |
|------|------|
| `Enter` | 連線：tmux session 直接切換；目錄若有 session 則切換、否則新建（必要時跑 layout script） |
| `Alt-l` / 點選 `Read-only` | 用獨立的唯讀 client 查看所選 tmux session |
| 點選 `[Actions]` | 開啟目前選取目標的 Actions 選單（顯示作用目標、來源與實際快捷鍵）：依來源提供連線、指定目標 snippets、唯讀、釘選／取消釘選、筆記、AI agent、新建 worktree agent、Git 分支、改名、E-ink 切換，Waiting 列另有標記已讀與暫緩十分鐘，session 列另有 Windows 清單與複製路徑；`General` 分區不需要選取目標（清單為空時選單仍可開啟，只顯示此分區）：刪除後的 Undo last kill、New session、Filter by tag／group、Cleanup stale sessions、Help，讓只有手把時也能使用這些原本僅有快捷鍵的功能；破壞性刪除獨立分區並需確認：確認畫面預設停在 `[Cancel]`，以 `↑`/`↓` 移到 `[Confirm]` 再按 `Enter`，或直接點選按鈕，連按 `Enter`（手把 A）不會刪除。游標會跳過無法使用的項目（仍顯示原因）；滑鼠第一次點選只選取項目，再點一次才執行。支援滑鼠左鍵、滾輪、`↑`/`↓`、`Enter`（手把 A）、`Esc`（手把 B），不改變既有鍵盤與右搖桿滑鼠行為 |
| `Alt-Enter` | 開啟獨立傳送編輯器，顯示並固定 server、session 與實際目標 pane（若過濾變成 0/N，相容沿用上次選取並預填輸入文字）。編輯器內 `Enter` 送出文字並按 Enter、`Alt-Enter` 只送入文字、`Esc` 取消 |
| `Space` | Sessions／All 開啟**目前 session** 的 active pane snippets，游標選取其他 session 也一樣。明確的 pane 列則開啟該 pane 的 snippets。Cleanup 與 Loop Sessions 中切換勾選 |
| `Alt-/` / `Ctrl-/` | 進入多詞搜尋編輯模式（`-- SEARCH --`；vim normal 模式按 `/` 亦可進入）：`Space` 輸入空白做多詞 AND 搜尋、支援直接貼上多詞查詢、`Backspace`／`Ctrl-u` 刪字、`Enter` 確認選取、`Esc` 退出搜尋編輯並保留查詢與游標（`--vim` 時回到 normal）；不影響預設 `Space`（手把 Y）與 `Ctrl-Space` 詳情面板，預設清單輸入 `/`（如 `/continue`）亦維持原字元輸入 |
| `Ctrl-s` | 開啟 snippet 清單，目標是游標選定的 session active pane，或 pane/window 清單的精確 pane |

`Ctrl-l` 可編輯目前選定的執行中 tmux session 筆記；`Enter` 儲存、`Esc` 取消，
`Alt-Enter` 在筆記內插入換行。筆記存在 `$XDG_CACHE_HOME/tmux-qs/session-notes.json`
（預設 `~/.cache/tmux-qs/session-notes.json`），有筆記的 session 會在列尾顯示 `📝`，
完整內容會放在右側預覽。

在 snippet 清單中，`Enter` 送出後關閉 tmux-qs；`Space` 送出後保留清單，方便連續送出。
清單會保留既有鍵盤與手把映射（`Space`／Y、`Enter`／A、`Esc`／B、`Tab` 與右搖桿滑鼠操作不變），並依目標狀態安排順序：
- 一般 shell：先列出適用的對話恢復（`Resume`）與錯誤修復建議，再列出最近操作、📝 Edit session note 與終端控制鍵。
- 執行中 Agent：優先提供 `Explain status`、`Inspect error`、`Review changes`、`Run tests`、`Continue` 等動作。
- 等待回答／完成／錯誤 Agent：優先提供 `Continue`、`Review changes`、`Run tests`、`Explain status`、`Inspect error`（錯誤狀態優先 `Inspect error`）及 `Mark agent reviewed`、`Snooze agent 10m`。
- 等待批准或畫面出現 `[y/N]`／`[yes/no]`／`permission`／`approve`／`allow` 提示，或 Codex／Claude Code 的 `1. Yes…` 批准選單時：預設第一項為「`Review approval request (open pane, no send)`」——按 `Space`（Y）只保留清單並重設預覽方便檢視，按 `Enter`（A）只切到該 pane 而不送出任何按鍵。`y`、`yes`、`allow`、`approve`、`always`、`1` 與 `C-c`／`C-d`／`C-z`／`Enter` 等高風險項目會移到清單後段，必須明確移動游標（方向鍵／滑鼠）選取才會送出。若批准提示是在清單開啟後才出現，送出會被擋下，重新開啟清單即可看到受保護的順序。
- 使用者自訂 `favorite = true` 仍排在內建狀態動作之前（高風險項目於批准保護期間例外），並依使用頻率遞減及同頻原始順序排列。`Recent:` 與使用頻率統計依目標目錄＋前景程式隔離，不會跨專案或 shell／Agent 互相污染。
- 在 Sessions／All 由一般 session 列開啟且目前工作區與游標選取目標不同時，分類列下方會顯示可點擊的 `Target: [Current: …] · Selected: …` 切換列（窄螢幕亦會換行並保留真實目標與 foreground 程式）；滑鼠左鍵點選 `Current`／`Selected` 或按 `Ctrl-s` 可切換目標並重新載入 pane、程式、預覽、歷史與適用指令（丟棄舊目標延遲回傳的結果）。明確的 pane 列仍固定操作該 pane，`Space`、`Ctrl-s` 與既有手把映射語意不變。
- `📝 Edit session note` 仍保留在清單中（不再固定佔據第一項），可進入同一個筆記編輯器；既有 snippet 的 Space/Enter 送出語意不變。
`Tab`／`Shift-Tab`（手把額外按鍵）、`[`／`]` 或滑鼠左鍵點選分類列可切換 All、Quick、Blocks、Agent 類別（目前分類會以 `[...]` 標示）；批准保護期間切換到 Quick 或 Agent 仍會保留 `Review approval request` 在第一項。tmux paste buffer 有文字時會提供
`Paste Clipboard` 動態項目，方便沒有文字輸入的手把流程。
系統提供智慧畫面萃取（自動擷取 `[y/N]` 回應、`FAIL:` 錯誤修復與剪貼簿內容；`Quick Response: y/n` 不再自動標為 Favorite）與組合式 Prompt 積木（`Block: ` 搭配 `Space`／`Y` 手把鍵進行無鍵盤 Prompt 拼接）。

`tmux-qs --snippets` 會直接開啟**目前 session active pane**的 snippet 清單，適合綁定遊戲手把按鍵。
| `Alt-m` | 開啟獨立新建 session 名稱編輯器（不影響搜尋與選取；空白自動命名 `qs-<timestamp>`，若 0/N 則預填輸入文字），`Enter` 建立、`Esc` 取消 |
| `Alt-q` | 離開 TUI 並切換到**目前 tmux client**的上一個不同工作區，否則選最近活動的其他 client 工作區；略過目前的 normal／`-eink` 配對（`--toggle` 的第二段） |
| `Ctrl-r` | 開啟獨立改名編輯器，顯示並固定 server、session 與目標 pane（確認前重驗目標，失敗保留文字並提示；`Esc` 取消） |
| `Ctrl-d` | 砍掉選中 tmux session（**需連按兩次確認**）；若有標記則批次刪除；`Alt-c` 清理模式下可一次砍掉所有過期 session |
| `Alt-u` | **復原上一次砍除**：重建剛被 `Ctrl-d` 砍掉的 session（含 window/pane layout、cwd 與白名單內的執行中程式）；批次 / 清理刪除也能一次復原全部；刪除後也可從 `[Actions]` 的 `Undo last kill` 執行 |
| `Ctrl-v` | 列出選定 session 的所有 **window** 並直接跳到選中的那個（跳到該 window 的 active pane） |
| `Ctrl-↑` / `Ctrl-↓` | 叫回**輸入框歷史**上一筆 / 下一筆（搜尋框與傳送／改名／新建編輯器皆可使用） |

## 多重選取

| 按鍵 | 功能 |
|------|------|
| `Space` | 開啟選定 pane 的 snippet picker；多選標記不再有預設按鍵 |
| `Ctrl-d` | 批次砍掉所有標記的 sessions（同樣需雙按確認） |
| `S`（vim normal） | 把輸入框文字批次送進所有標記的 sessions |
| `u`（vim normal） | 清除所有標記 |
| `dd`（vim normal） | vim 版的「砍掉選中 session」 |

## 切換資料來源

每個來源都會切換列表內容，但都會保留 fuzzy 過濾、recency 排序、branch 標註
等共同行為。

| 按鍵 | 來源 |
|------|------|
| `Ctrl-a` | All：與啟動時的 Sessions 相同的清單（tmux sessions + config + zoxide）；fuzzy 同時比對 entry 文字與 git branch（輸入 `main` 會命中所有 main branch 上的 entry） |
| `Ctrl-e`／`Ctrl-t` | Panes 視圖：tmux 全部 session 內的 **每個 window / pane** 一行（顯示該 pane 的指令與 term title），先依 session 最後活動時間、同一 session 內再依 win / pane index 排序；Enter 直接跳到該 pane |
| `Tab` | 在預設 session mode 與 Panes 視圖間切換 |
| `[`／`]` | 在畫面上的來源 tabs 間循環切換；`←`／`→` 不切換來源，保留給輸入框／目標程式 |
| `Ctrl-g` | config 內定義的 `[[session]]` |
| `Ctrl-x` | zoxide 全部目錄（`zoxide query --list`） |
| `Alt-r` | zoxide 中目前 session root 下的子目錄 |
| `Ctrl-f` | 檔案模式：在選定／目前目錄下 fuzzy 搜尋檔案並以 `$EDITOR` 開啟 |
| `Alt-f` | 列出當前 tmux session `cwd` 的子目錄（廣度優先，最多 30 個），選了之後在當前 session 開新 window，cwd 為選定路徑 |
| `Ctrl-w` | 逐 pane 列出等待中的 agent，並顯示監控範圍或空白原因（取自 watcher 快照） |
| `Alt-c` | 清理模式：路徑已不存在 / 7 天以上未活動的 sessions |
| `Ctrl-h` | SSH 主機視圖：解析自 `~/.ssh/config` 的 `Host` 項目 |
| `Ctrl-o` | Command Palette（管理指令） |

### Sessions 與 All 的關係

`Sessions` 是啟動時的預設視圖，`All`（`Ctrl-a`）是它的相容別名，兩者內容永遠相同。
在 All 時，頁首會顯示 `same list as Sessions`。

| 項目 | Sessions 與 All 的共同行為 |
|------|------|
| 執行中 session | 每個 tmux session 一列（隱藏的 `-eink` 配對除外） |
| Config | 列出路徑存在的 `[[session]]`，與執行中 session 同名時只列一次 |
| zoxide | 列出全部目錄，僅隱藏名稱與根路徑都符合現有 session 的目錄 |
| 分支搜尋 | 都會比對 git branch |
| `--all-servers` | 都合併所有 server 的 session，以 `[server] name` 顯示；此模式不使用 zoxide 分數排序目錄 |
| 排序 | 釘選、等待中、其他工作區與目錄，目前工作區最後 |

使用時機：

- 找工作區或目錄：直接使用啟動時的 Sessions，不需要再切到 All。
- 從其他來源回到完整清單：按 `Ctrl-a`，或點選 `Sessions`／`All` 分頁。
- 只看執行中的 session 用 `Ctrl-e`（Panes 視圖，每個 pane 一列），只看設定檔用 `Ctrl-g`，只看 zoxide 用 `Ctrl-x`。

保留別名而不把 Sessions 縮成只有執行中 session，是因為啟動後直接開啟 config 與目錄是既有流程，
而只看執行中 session 已有 Panes 視圖。

所有含 zoxide 的清單都只在同一個 session 的名稱等於目錄最後一段、且根路徑與完整目錄路徑相同時，才隱藏該目錄。
例如，`tmux-ai-pr-160` 使用 `~/nfs/github/hufu2` 時仍會列出該目錄，直到有名為 `hufu2` 的 session 使用這個根路徑。

## 過濾 / 模式

| 按鍵 | 功能 |
|------|------|
| `Ctrl-b` | 進入 branch 模式（列出選定 repo 的 local / worktree / remote-only branches） |
| `Ctrl-,` | 進入 tag 過濾模式（依 config `tags` 與自動偵測 tag 篩選） |
| `Ctrl-;` | 進入 group 過濾模式（依 config `group` 欄位篩選） |
| `Alt-i` | 釘選 / 取消釘選選中項目（釘選的會置頂並加上 📌 前綴） |
| `Alt-v` | 選擇要啟動的 AI agent（從 config `commands` 篩選已安裝者） |
| `Alt-t` | 套用指定的 template（從 config `[[template]]` 列表） |
| `Ctrl-y` | 複製 entry 的目錄路徑到剪貼簿（OSC 52） |
| `Alt-o` | 開啟選定專案的 git remote URL（`xdg-open`） |
| `Alt-e` | 在選定 workspace 與其 `-eink` 配對 session 間切換（不存在時建立） |
| `Ctrl-Space` | 切換 per-pane 詳情面板（顯示哪個 pane 在等、tty 多久沒動） |
| `?` | 開啟[說明頁](#說明頁)，關閉後恢復原模式與狀態 |

## 說明頁

說明分成 `Basics`、`Agent`、`Sessions`、`Git`、`Vim`、`Advanced` 六類。一般清單先開 `Basics`，
首屏列出搜尋、切換、返回，以及目前（Current）與選取（Selected）目標的差異。
從 Waiting、snippet 或 Agent 清單開啟時先顯示 `Agent`，從 branch 清單先顯示 `Git`，
從 Cleanup、Loop Sessions、template、標籤或群組清單先顯示 `Sessions`。

| 操作 | 功能 |
|------|------|
| `Tab`／`Shift-Tab`、`→`／`←`、`]`／`[`，或左鍵點分類 | 切換分類 |
| `/`，或左鍵點 `[/ Search]` | 搜尋所有分類；多個字詞須全部符合，不分大小寫 |
| 搜尋中 `Enter` | 結束輸入並保留結果 |
| `↑`／`↓`、`PgUp`／`PgDn`、`Home`／`End`、滾輪 | 捲動；底部顯示頁碼與行數 |
| `Esc` | 先清除搜尋，再關閉說明 |
| `?` | 關閉說明（輸入搜尋文字時是一般字元） |

手把可用左搖桿捲動與切換分類、額外按鍵（`Tab`）切換分類、B 返回，或用滑鼠點選；輸入搜尋文字仍需鍵盤。

說明頁、來源分頁、狀態列與刪除確認提示都顯示 [`[keybindings]`](configuration.md#keybindings) 生效後的按鍵。
某個動作唯一的按鍵被其他動作占用時，說明頁顯示 `(no key)`，其他提示則省略該按鍵。

## 滑鼠

TUI 啟動時即自動開啟 `tea.WithMouseAllMotion()`，以便在沒有按鍵時也能收到游標移動。

- **左鍵點選**：直接點某個 row 跳 cursor；再點一次已選取的 row 等同 `Enter`（連線／開啟／執行），只靠滑鼠或手把右搖桿也能完成操作。Snippet、分支、tag 等選單以及 Cleanup／Loop Sessions 仍只選取，不會因點擊而送出
- **游標停留提示**：游標移到可點選的目標（row、source tab、`[Read-only]`／`[Actions]`、snippet 分類與 Target、Actions 選單項目與確認按鈕、說明頁分類）時，該目標加上底線，按下前就知道會點到什麼。停留不會移動 cursor 或執行任何動作；電子紙顯示下關閉
- **滾輪上 / 下**：cursor 上 / 下捲一列；寬畫面下游標停在右側預覽欄時，改為捲動預覽（每格 3 行），不移動 cursor
- **source tabs 左鍵點選**：切換 `Sessions`、`All ^a`、`Waiting ^w`、`Panes ^e`、`Config ^g`、`Files ^f`、`Commands ^o`；tab 仍保留鍵盤快捷鍵提示（重新綁定後顯示第一個生效的按鍵），窄畫面會完整換行而非裁掉後段 tab；窄畫面省略各 tab 的 `[ ]`，只保留在目前的 tab 上，不靠顏色也能辨識
- 寬畫面右側的預覽欄沒有清單列，點選預覽欄不會移動 cursor
- 中鍵不處理（terminal 普遍把中鍵當 paste，避免衝突）
