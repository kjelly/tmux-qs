# 功能說明

## 剪貼簿（OSC 52）

`Ctrl-y`（或 vim normal `yy`）把選取項目的**目錄路徑**複製到系統剪貼簿：

- 目錄型 entry（`~/github/sesh`、`/tmp`）→ 直接複製 expand 後的絕對路徑
- tmux session 名稱（`visionai-deploy5`）→ 透過 `tmux list-sessions` 解析成
  session 的 cwd
- 找不到對應目錄 → 狀態列顯示 `✗ no directory for this entry`
- branch 模式下按 → 無動作（branch 名稱不是路徑）

**實作方式**：使用 [OSC 52](https://invisible-island.net/xterm/ctlseqs/ctlseqs.html#h3-Operating-System-Commands)
escape sequence（`ESC ] 52 ; c ; <base64-encoded-text> BEL`）直接寫到 terminal，
由 terminal 負責更新剪貼簿：

- **零外部相依**：不需要 `pbcopy` / `xclip` / `wl-copy` / `xsel` / `clip.exe`
- **跨平台**：iTerm2、Alacritty、kitty、WezTerm、xterm 等主流 terminal 都支援
- **tmux popup 內**：需要 `tmux.conf` 內有 `set-clipboard on`（否則 OSC 52
  會被 tmux 攔截但無法送到 outer terminal）
- **限制**：無法驗證 terminal 真的有收到；write-to-stdout 成功就當作成功

複製成功後狀態列短暫顯示 `✓ copied <path>`（1.5 秒後自動消失，電子紙為 4 秒）；失敗則
顯示 `✗ copy failed`。

---

## Git Branch 功能

- 列表中凡是目錄項目（含 zoxide、config session、tmux session 對應目錄），
  會在右側以綠色顯示該目錄（含上層 repo）目前的 branch。實作讀 `.git/HEAD`
  直接解（支援 worktree 的 `gitdir:` 間接），不額外 fork process，速度快
- session name 項目也會透過 tmux 的 `#{session_path}` 找出對應資料夾並顯
  示其 branch；session 沒有對應資料夾（或不在 git repo 內）則跳過不標註
- working tree 有未提交的修改（unstaged / staged / untracked）會在 branch
  後加 `*` 警告
- `Ctrl-b` 進入 branch 模式（目錄與 session name 項目皆可用）：
  - 列出 local branches（標記 `*current`）、worktree 已 checkout 的 branch
    （標記 `⇒ 路徑`）、remote-only branches（標記 `(remote)`，自動剝離
    `origin/` 等前綴）
  - 選擇後：
    - branch 已在某個 worktree → 直接連到該 worktree 目錄
    - 是目前 branch → 直接連到 repo
    - 其他 → `git switch <branch>`（remote-only 會自動建立 tracking branch）
      後連到 repo
    - working tree 有衝突的本機修改時 git 會拒絕，錯誤訊息顯示在畫面底部，
      不會動到任何東西

---

## 主畫面版面

- **來源分頁列**：可點擊，並顯示各來源的快捷鍵；放不下時整個分頁換行。
- **頁首列**：`[Read-only]` 只在可能列出執行中 session 的來源出現（Sessions、All、Waiting、
  Panes、Windows），`[Actions]` 在一般來源都可用。後面接目前工作區、Waiting 監看範圍，
  或沒有分頁的來源名稱；All 會另外註明 `same list as Sessions`。太長的名稱以 `…` 截斷。
- **狀態列**：先顯示狀態，再顯示 `3/14 · 20 total`（游標在第 3 列、14 筆匹配、共 20 筆），
  最後是目前來源與模式可用的按鍵，手把送得出的 `Enter`／`Space`／`Esc`／`Tab` 排在最前面，窄畫面優先保留它們。提示不會只顯示一半，放不下的會省略；完整清單按 `?`。
  狀態圖示統一為 `✓` 成功、`⚠` 警告、`✗` 錯誤、`…` 載入中；
  [電子紙顯示](theme.md#電子紙顯示)改用 `[OK]`、`[!]`、`[ERROR]`。
- **工作區清單**會在名稱旁顯示 Git 分支，即使沒有搜尋也看得到。分支後的 `*` 代表有未提交的變更。
  名稱或分支過長時以 `…` 截斷，等待狀態與時間固定在右緣。
- **欄位對齊**：清單欄寬 ≥ 60 欄時，名稱、分支、其他標示（路徑提示、標籤、群組等）各自對齊成欄，
  欄寬依目前清單內容決定，捲動時不會跳動；特別長的名稱只會把自己那一列往右推，不會被截斷。
  清單欄較窄時（例如 80～110 欄的終端，清單與預覽並排）維持以空白相隔的緊湊排法。
  執行中的 session 與其餘列（Config 項目、目錄）各自計算欄寬，長路徑不會把短 session 名稱的分支推遠；
  輸入搜尋字串時兩類會混排，因此改用同一組欄寬。
- **目錄列**的上層路徑（例如 `~/nfs/github/`）以淡色顯示，資料夾名稱維持正常顏色；游標所在列不淡化。
- **路徑提示**在 session 名稱與資料夾名稱不同時顯示，格式為 `上層/資料夾`。
  例如 `foo` 使用 `~/work/foo`、`demo` 使用 `~/personal/foo`，只有 `demo` 會標示 `personal/foo`。
  可在 `[naming]` 設定 `show_path_when_duplicate = false` 關閉。
- **終端標題**：session 列在其他標示之後以 `「…」` 顯示該 session 目前 window 中作用中 pane 的終端標題，
  例如 Agent 設定的任務描述。只在其他欄位排完後還有 12 欄以上時顯示，過長以 `…` 截斷。
  標題是路徑（shell 預設）、主機名稱（tmux 預設）、前景指令或 session 名稱時不顯示；
  開頭的狀態符號（如 Agent 的 spinner）會去掉。標題不納入搜尋。
  可在 `[ui]` 設定 `session_title = false` 關閉。
- **寬畫面（≥ 80 欄）**右側另顯示選取項目的路徑、Git 分支與 window／pane 數，下方是預覽。
- **窄畫面**採單欄顯示，空間足夠時在分支後列出 window／pane 數。
- **沒有結果**：清單會提示用 `Ctrl-u` 清除搜尋，並在工作區來源提示用 `Alt-m` 建立工作區。
  Sessions 與 All 沒有任何項目時顯示相同的 `No sessions, Config entries or directories`。

---

## 預覽面板（Preview Pane）

當 terminal 寬度 ≥ 80 時，右側會出現預覽面板，內容依目前選中 entry 動態決
定：

- **tmux session**：優先顯示**目前作用中 window 的 active pane**畫面尾端；
  預覽打開時先看到最新輸出，使用 `Alt-↑`／`PgUp` 可往前瀏覽較早的 capture
  buffer 內容（擷取範圍為目前 pane 畫面及之前最多 20 行，其他 window / pane
  不顯示）。Git 資訊仍排在 pane 畫面之後，向下捲動可查看。
  預覽固定讀取選取的 session。picker 開啟期間切換 active pane
  或 window，預覽會跟著更新。
- **session note**：顯示該 session 已儲存的完整筆記
- **目錄**：列出 `.git/HEAD` 內容、`git status --short` 摘要、目錄裡
  重要的 metadata 檔（`package.json`、`Cargo.toml`、`go.mod` 等）
- **config session**：顯示展開後路徑、tags、group
- **waiting snapshot**：顯示等待中的 process 詳情

預覽有兩個保護機制：

- **Debounce 80ms**：cursor 停下後 80ms 才載入（電子紙為 300ms），避免快速滾動時對每個 row
  都 fork git / tmux
- **Cache TTL 3s**：同個 entry 在 3 秒內重新造訪會直接用 cache（電子紙為 15 秒）
- pane 輸出與 Git 詳情分開快取：新輸出仍即時更新；同個 repository 的 Git status
  最多重用 4 秒、最近 commits 最多重用 30 秒，下次載入發現 HEAD 改變時立即失效。停在同一列
  時也會定期刷新，Git 查詢失敗會在下次載入重試。
- Git status 與最近 commits 可在 `[preview]` 分別關閉，預設都顯示，也會平行取得；預覽不再額外執行整個 session 的
  CPU／記憶體統計，因此停在一列時能更快顯示 pane snapshot。

預覽可用 `Alt-↑` / `Alt-↓` 捲動、`PgUp` / `PgDn` 翻頁；當內容可捲動時，
面板最底會顯示 `↓ 12/40` 之類的捲動位置指示。

---

## 自動偵測 Tag 與 Group

### Tag

- **config-defined**：`[[session]]` 內 `tags` 欄位
- **自動偵測**：根據目錄裡的標記檔推斷：

  | 檔案 | tag |
  |------|------|
  | `go.mod` | `go` |
  | `Cargo.toml` | `rust` |
  | `package.json` | `js` |
  | `pyproject.toml` / `requirements.txt` / `setup.py` | `python` |
  | `Makefile` | `make` |
  | `CMakeLists.txt` | `cmake` |
  | `Dockerfile` / `docker-compose.yml` / `docker-compose.yaml` | `docker` |
  | `terraform.tf` | `terraform` |
  | `.github` | `ci` |

`Ctrl-,` 進入 tag 過濾模式時，會列出「config-defined + 自動偵測」的聯集。
自動偵測的 tag 預設不會附加在 session list 列尾，避免出現 `[go make ci]`
等標籤；若要顯示，可在設定檔啟用：

```toml
[tags]
show_auto_detected = true
```

這只控制清單列上的顯示；自動偵測 tag 仍可用 `Ctrl-,` 篩選。`[[session]]` 明確
設定的 `tags` 仍會顯示。

自動 tag 在背景依目錄掃描，方向鍵移動、搜尋與重繪不會同步讀取標記檔。
第一次進入 tag 清單時可能短暫顯示 `Detecting tags…`，完成後自動補齊；
`Enter` 選擇 tag，`Esc` 返回原工作區清單。啟用自動顯示或 tag 篩選期間，
背景定期重新檢查標記檔；切換來源、目錄或設定後會重新掃描。

### Group

僅 config-defined session 可設定 `group` 欄位（例如 `"work"`、`"personal"`）。
`Ctrl-;` 進入 group 過濾模式時，會列出所有出現過的 group；清單中也會以
`≡ <group>` 標示每個 entry 屬於哪個 group。

---

## 釘選（Pinned）

`Alt-i` 切換釘選狀態。釘選清單存在：

```
$XDG_CONFIG_HOME/tmux-qs/pinned.txt
```

每行一個 entry。釘選的 entry 會在所有來源的清單中：

- 加上 📌 前綴
- 排到**最前面**（依插入順序）

---

## Command Palette（`Ctrl-o`）

命令面板列出可執行的管理指令：

- **內建**：
  - `Resurrect: Save Workspace State` — 把所有 session 的完整結構（每個
    window 的名稱與 layout、每個 pane 的 cwd 與前景程式）存到
    `~/.local/state/tmux-qs/resurrect.json`
  - `Resurrect: Restore Workspace State` — 讀回並對每個不在線上的 session
    重建：依序建立 windows、依 tiled／floating 類型還原 panes、套用儲存的 layout，並
    重新啟動白名單（`[resurrect] restore_programs`）內的前景程式。可在
    `[resurrect] auto_save_interval` 設定週期自動存檔（TUI 開著時靜默執行）。
    tmux 3.8 JSON layout 會保留一般 floating panes 的位置、大小與 z-order，並排除 tmux-qs picker。pane cwd／允許程式依建立時取得的 pane ID 對應，支援非預設 pane-base-index。3.7 的混合 floating layout 會轉為 JSON 快照；不支援 JSON layout 的 server 會回退為 tiled panes，保留 cwd 與允許程式並提示。浮動與 tiled 交錯或 floating 在第一個 index 時，也會依實際 pane 順序重映射 layout，避免 cwd／指令套錯位置。單一 session 失敗只清理該 session；其他 session 繼續還原，最後彙整錯誤並顯示成功數。缺少 pane 身分與幾何資料的舊 floating 快照會回退成 tiled panes 並提示；舊格式 layout（含 3.7 zoom 過的 floating window）套用失敗時也保留 tiled 結果並提示。Kill 前若無法建立 undo 快照，會顯示錯誤並取消 kill。
    舊版只存 name→path 的 `resurrect.json` 仍可讀入（自動降級還原為空 session）
  - `Tmux: Create Eink Session for Current` — 建立目前 session 的 grouped `-eink` session
  - `Tmux: Toggle Eink Session` — 在目前 session 與其 `-eink` 配對 session 間切換；不存在時建立
  - `Tmux-QS: Open Config File` — 用 `$EDITOR` 開 `~/.config/tmux-qs/config.toml`
  - `Tmux: Detach Client` — 斷開當前 tmux client
  - `Tmux: Detach Other Clients` — 斷開除了當前 client 以外的所有其他 client (`tmux detach-client -a`)
  - `Tmux: Reload Tmux Config` — `tmux source-file ~/.tmux.conf`
  - `Tmux: Kill Server (Danger)` — `tmux kill-server`；`Enter` 後先顯示確認畫面，預設停在 `[Cancel]`
- **使用者自定**：在 config 用 `[[command]]` 定義，`{session}` 與 `{path}`
  會在執行時被替換成目前 attached session 的名稱與 cwd
  - `cmd`：交給 `sh -c` 執行的指令字串，不接終端。佔位符的值會自動加上 shell 引號
    （已寫在 `'…'` 或 `"…"` 內的佔位符則依該引號跳脫），路徑含空白或 `;`、`$( )` 時不會被拆開或當成指令。
  - `argv`：不經 shell 直接啟動程式，適合 `tmux-ai`、`lazygit` 這類互動程式。`open` 決定位置：
    `window`（預設，新 window）、`split`（分割開啟 picker 的 pane）、`popup`、`background`（不接終端，picker 關閉後繼續執行）。
    `cwd` 預設為 `{path}`。程式結束後 window／split／popup 會關閉；設定 `keep = true` 可保留畫面查看輸出。
    picker 本身在 popup 內時，`open = "popup"` 直接在該 popup 執行；`keep = true` 時結束後按 `Enter`（手把 A）關閉。
    直接啟動不會載入 shell 的 rc 檔，程式需在 tmux server 的 `PATH` 上，或寫絕對路徑（支援 `~/`）。

---

## Panes 視圖（`Ctrl-e`／`Ctrl-t`）

跨所有執行中的 session 列出所有 pane（原本分開的 `Tmux` 與 `Panes` 兩個視圖已合併；
`tmux` 與 `panes` 兩個 keymap action 都開啟此視圖），每行格式：

```
session:window.pane [cmd] 「title」
```

清單欄寬 ≥ 60 欄時，每列拆成「位置｜指令｜標題」三欄對齊顯示（省略 `[]` 與 `「」`），
方便一眼找出所有 `claude` 或 `codex` 的 pane；較窄時維持上面的單行格式。

pane 的工作目錄不放在列文字裡，而且規則比 Sessions 清單嚴格：只有清單中不同路徑的
資料夾同名、且 session 名稱與資料夾名稱不同時，才在該列標示 `上層/資料夾`（例如 `personal/foo`）；
`show_path_when_duplicate = false` 會關閉這個標示。完整路徑顯示在寬畫面右側的 `Path:`。

並在內部以 tab 分隔攜帶 session name 與 paneID，Enter 後會直接 `select-pane`
跳到該 pane。

---

## SSH 主機視圖（`Ctrl-h`）

解析 `~/.ssh/config` 的 `Host` 條目，**過濾掉含 `*` 或 `?` 的 pattern**（避免
誤列出動態 host），並去重。每行以 `ssh <host>` 形式顯示，Enter 後會建立新
session 並以 `ssh <host>` 為啟動命令。

---

## 清理模式（`Alt-c`）

列出「路徑已不存在」**或**「超過 7 天未活動」的 sessions，沿用 Loop Sessions 的勾選與確認流程。
每列顯示 `CANDIDATE · <原因>` 或 `KEEP · <保護原因>`。

- `Space`（手把 Y）、`Alt-x` 或 **Mark** 切換目前候選的勾選狀態。`Alt-a` 或 **Mark visible** 僅勾選符合目前搜尋條件的候選（包含畫面外的列）。
- 若有已勾選但被目前搜尋篩選隱藏的項目，標題列會顯示隱藏數量，確認頁也會加上警示並標註 `(hidden by filter)`。
- `Ctrl-d`、Vim normal 模式的 `dd` 或 **Clean** 開啟確認頁。未勾選時僅處理游標所在列；有勾選時僅處理勾選項目，不會擴大到整個清單。
- 確認頁列出每個目標的 `[server]`、名稱、清理原因與總數；按 `Enter` 或再次按 `Ctrl-d` 執行，`Esc` 取消，上下方向鍵／滾輪可捲動。手把可用左鍵選列及點按 `[Mark]`／`[Mark visible]`／`[Clean]`／`[Refresh]`，再用 A（`Enter`）確認或 B（`Esc`）取消。
- 預設保護**當前**、**已連線**、**釘選**及**仍有 Agent 工作中**（含 `node`/`python` 包裝且標題含設定 Agent 名稱的活 pane）的 session；無法判定狀態的 session 亦會保留。
- 執行前會以各自的 socket 與 session ID 重新核對身分、過期條件與保護狀態（並以 tmux `if-shell` 原子檢查），跳過已變動項目，結束後分別回報 `Removed`、`Skipped`、`Failed` 數量（有失敗時附首筆錯誤）。
- `F5` 或 **Refresh** 重查狀態。支援 `--server`、`--socket` 及 `--all-servers`（跨 server 同名 session 以 `[server] name` 區分）。
- `Alt-u` 僅能重建上一次成功刪除的 session 的 window／pane 版面與目錄，**無法復原**原本執行中的程序與記憶體狀態。

---

## Loop Sessions

用 `Ctrl-o` 或點選 **Commands**，再選 **Loop Sessions**。清單會找出
`tmux-ai` 的 PR、Issue 和補充審查 session，包含符合命名格式的舊 session。
每列顯示 `CANDIDATE` 或 `KEEP` 與保留原因，右側可預覽 pane 輸出。

- `Space`（手把 Y）、`Alt-x` 或 **Mark** 切換目前候選的勾選狀態。`Alt-a` 或 **Mark visible** 選取符合目前搜尋條件的所有候選，包含畫面外的列。
- `Ctrl-d`、Vim normal 模式的 `dd` 或 **Clean** 開啟確認清單。有勾選時使用勾選項目，否則使用目前一列。
- 確認清單可用上下方向鍵捲動，按 `Enter` 或再次按 `Ctrl-d` 執行，`Esc` 取消。手把可用左鍵選列及點按操作，再用 A（Enter）確認或 B（Esc）取消。
- `F5` 或 **Refresh** 重查狀態，`Alt-u` 重建上一次成功刪除的 session 版面。從 Loop Sessions 按 `Esc` 返回上一層（例如 Commands）並恢復搜尋、游標與預覽位置；在確認頁按 `Esc` 僅取消確認並留在 Loop Sessions。

候選必須沒有連線中的 client、所有 pane 程序皆已退出，且 runner PID 已不存在。
清理會保留釘選及目前的 session。確認後會以各自的 socket 和 session ID 重新核對狀態，
並在畫面顯示刪除、略過及失敗數量。支援 `--server`、`--socket` 及 `--all-servers`。

---

## 多重 Server 模式（`--all-servers`）

掃描 `/tmp/tmux-<uid>/` 與 `$TMPDIR/tmux-<uid>/` 兩個目錄中的 Unix socket，
以完整 socket path 執行 `tmux -S <path> list-sessions`。成功的 server 會合併顯示，
每個 session 前面加上可辨識的 `[server-name] ` 前綴；不同目錄但同名的 socket
也會維持不同 endpoint。

選定後會使用該 session 所屬的完整 `-S` socket 完成操作。除了 `connect`，snippet、
送出輸入文字、Agent、template、e-ink、rename、kill 與 undo 也都會固定送往原本選取的
server，不會誤送到目前所在的 server。popup 子程序也會保留 `--all-servers` 模式。
