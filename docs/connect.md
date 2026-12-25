# 連線行為（Enter / Alt-l / Alt-Enter / Alt-v）

`connect()` 是選擇後的核心邏輯，決策樹大致如下：

1. **目標是執行中的 tmux session**：
   - 若有 `paneID`（從 `Ctrl-e` 選 pane 而來），先用 `select-pane` 跳到該 pane
   - 在 tmux 內 → `switch-client`；不在 → `attach-session`
   - 同時把「前一個 session」寫入 `last-session`，並推進 visit stack
2. **目標是設定檔內的 `[[session]]` 名稱**：
   - 解析出對應的 `path`，等同下面的「目錄」分支
3. **目標是 `ssh <host>` 條目**（由 `Ctrl-h` 載入）：
   - 以 `ssh <host>` 為啟動命令建立新 session
4. **目標是檔案 / 目錄路徑**：
   - 若已有 session 落在此路徑 → 切到該 session
   - 否則建立新 session（名稱以目錄 base name 衍生，若衝突自動加 `-N`）
     - 若目錄裡有 config 指定名稱的 layout script（預設 `.tmux-qs.sh` /
       `.tmux.sh`）且 layout scripts 啟用，會把該 script 送到新 session
     - 否則套用第一個匹配的 `[[template]]`（依 `detect_files` 判斷）
     - 若是檔案，會以 `$EDITOR` 開啟（fallback `nvim`）
5. **目標是目錄但仍無 session 對應**：
   - 若目前已 attach session 的 cwd 就是目標路徑 → 在該 session 內找已
     在那個目錄的 shell / editor pane（依 `pane_shells`），或開新 window
   - 否則在 attached session 內同樣地「找現有 pane 或開新 window」

## 唯讀查看 session

選取執行中的 session 後，按 `Alt-l`，或用滑鼠／手把左鍵點選清單上方的
`Read-only`。選到 window 或 pane 時，會顯示所屬 session 目前的畫面。
唯讀 client 會阻擋輸入送進 pane。原本工作區和其他 client 仍可正常輸入。
有一般 client 連線時，tmux 會排除唯讀 client 的尺寸。
唯讀 client 是唯一連線時，tmux 仍可能調整視窗尺寸。

在 tmux 內，按 `Esc`（手把 B）關閉唯讀畫面並回到原工作區。
在 tmux 外可用 `tmux-qs --no-popup` 開啟清單。看完後用 tmux 的 detach 快捷鍵離開
（預設 `Ctrl-b`，再按 `d`）。

## `Alt-v`（AI agent 啟動）

1. 列出已安裝在系統上的所有 `commands` 設定（透過 `lookPath` 偵測）
2. 選定後：
   - 計算目標目錄（先看 config session 對應路徑，再看路徑，否則從 session path）
   - 若無對應 session → 建立新 session 並把 `agentCmd` 送進去
   - 若已有 → 開新 window（命名為 agent 名）並送 `agentCmd`
3. 切到該 session

若選取的是 Git 專案，Agent 清單另有「`(new worktree from HEAD)`」選項。
選擇後會在 repo 的同層建立獨立 worktree 與 `qs/…` branch，再於該目錄
建立新 tmux session 啟動 Agent；原工作目錄中未提交的修改不會複製到新 worktree。

## 排程腳本（Layout Script）

在選定目錄的根目錄若有名稱符合 `layout.script_names`（預設 `.tmux-qs.sh`、
`.tmux.sh`）的檔案：

- 若檔案有執行權限 → 直接 `./<script>`
- 否則用 `bash <script>`

可用 `[layout] enable_scripts = false` 關閉此行為。Template 與 layout script
互斥：若找到 layout script，就不會套用 template；否則會套用第一個 `detect_files`
全部命中的 template。
