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
picker 開啟時使用 [`[keybindings]`](#keybindings) 的 `toggle-close` 設定。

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

## 依 tmux client 寬度切換主題

`tmux-qs theme apply` 是供 tmux hook 呼叫的非互動命令；它不會開啟 popup
或 TUI。e-ink 寬度集中設定在 tmux 全域 option，預設是 `167,165`：

```tmux
set-option -g @eink-widths "167,165"
set-hook -g 'client-attached' 'run-shell "tmux-qs theme apply"'
set-hook -g 'client-session-changed' 'run-shell "tmux-qs theme apply"'
set-hook -g 'client-resized' 'run-shell "tmux-qs theme apply"'
set-hook -g 'client-focus-in' 'run-shell "tmux-qs theme apply"'
set-hook -g 'pane-focus-in' 'run-shell "tmux-qs theme apply"'
```

寬度採精確比對：`167` 與 `165` 使用白色主題，未列出的寬度一律使用黑色
主題。未來增加螢幕寬度時只需修改 `@eink-widths` 的逗號分隔清單。
`theme apply` 會將全域 `window-style`、`window-active-style`、`popup-style`
與 `popup-border-style` 設為 `default`，讓 pane、popup 與邊框繼承各 client
的終端前景／背景色。這也會覆蓋 tmux 3.8 的固定深色 popup 預設，讓白底
與深色 client 可同時使用；手動設定的全域 popup 配色也會被重設。
每個 client 的終端輸出使用非阻塞開啟與寫入，期限為 250 毫秒。終端無法
開啟、斷線或逾時時，命令會回報包含 TTY 路徑的錯誤，繼續套用該 session
的 tmux 樣式並處理其餘 clients，最後以非零狀態結束。
在 `tmux-qs theme apply`、tmux-qs TUI 與 Neovim 中，`COLORFGBG`、
`EINK_WIDTH`、`--eink` 與 `*-eink` session 名稱都不參與自動主題判斷；
`--eink` 只保留 grouped session 管理功能。若需要在不符合寬度清單的
terminal 上強制指定目前 client 為 e-ink，可使用：

```sh
tmux-qs eink force       # 只標記目前 client
tmux-qs eink unforce     # 回到寬度自動判斷
tmux-qs eink status      # 顯示 forced 或 auto
```

一般切換與預覽都使用選取的 session。即使寬度符合 `@eink-widths` 或已執行
`tmux-qs eink force`，選擇 `work` 仍會進入 `work`，不會自動建立或切換到 `work-eink`。
`LC_IS_EINK` 不再自動寫入強制標記。舊標記會保留，若要恢復 TUI 依寬度選色，
請在該 client 執行 `tmux-qs eink unforce`。標記以 tmux server 和 client 名稱區分，
重用相同 TTY 名稱的連線可能沿用舊標記。

若兩台裝置需要共用視窗但各自選擇作用中視窗，可用 `Alt-e` 開啟選取工作區的
`-eink` 配對，或用 `tmux-qs --eink` 開啟目前工作區的配對。也可明確指定
`work-eink`。在配對中可用 Commands 的 `Tmux: Toggle Eink Session` 返回一般 session。
配對會從一般 session、pane、waiting 與 cleanup 列表隱藏。位於配對內時，
清單也會隱藏目前工作區的 base session。

也可以透過獨立於 TUI 的命令管理寬度；命令會讀寫目前 tmux server 的
global option，完成後只輸出排序後的寬度清單：

`tmux-qs eink` 與 `tmux-qs eink list` 都只讀取設定，不會將目前寬度加入
清單；新增寬度必須明確使用 `add` 或 `set`。切換 session、縮放終端與
套用主題也不會新增寬度。

```sh
tmux-qs eink                 # 顯示目前設定（不修改）
tmux-qs eink list             # 顯示目前設定
tmux-qs eink set 167,165,140 # 完整取代設定
tmux-qs eink add              # 加入目前 tmux client 寬度
tmux-qs eink add 140          # 加入指定寬度
tmux-qs eink add 140,150,160  # 加入多個寬度，以逗號分隔（自動去重）
tmux-qs eink remove           # 移除目前 tmux client 寬度
tmux-qs eink remove 140       # 移除指定寬度
tmux-qs eink reset           # 回到 167,165
tmux-qs eink force           # 強制標記目前 tmux client 為 e-ink
tmux-qs eink unforce         # 清除目前 tmux client 的強制標記
tmux-qs eink status          # 顯示目前 client 是 forced 還是 auto
```

`add` 的所有寬度都必須是正整數；若有任一無效值，整筆操作不會修改設定。

### 電子紙顯示

目前 client 被判定為 e-ink（寬度符合 `@eink-widths`，或已執行 `tmux-qs eink force`）時，
TUI 會自動改用單色、低刷新的顯示。它沿用上述判定，沒有另外的設定；其他 client 的畫面不變，
鍵盤與手把按鍵在兩種顯示下完全相同。

- **單色**：不使用任何顏色，包含 `[style]` 設定的顏色。游標列以 `>` 加粗體反白顯示，
  搜尋命中的字以粗體底線顯示。
- **文字取代符號**：`[OK]` 成功、`[!]` 警告或等待、`[ERROR]` 錯誤、`[pin]` 釘選、
  `[note]` 筆記、`[x]` 已標記；輸入框前顯示 `Search:`。
- **移動時不更新預覽**：移動期間清單仍顯示 Git 分支，右側留白。游標停下 300ms 後，右側才顯示路徑、分支與預覽。
- **停留時少重畫**：pane 只有新輸出時，預覽至少保留 15 秒才更新（之後約每 5 秒檢查一次）；
  背景清單更新也至少間隔 15 秒。Agent 等待狀態改變時會立即更新。
  一小時內的時間以十分鐘為單位（`<10m`、`10m`…），輸入游標不閃爍，暫時訊息顯示 4 秒。

`TMUX_QS_THEME=light` 或 `dark` 只指定配色，並會停用電子紙顯示。在 tmux 外執行時也不會啟用。

以固定操作序列比較（`go test -run TestEinkRedrawsLess -v .`：逐列造訪 5 列、快速來回 8 列、
停留 5 分鐘且 pane 持續輸出），兩種顯示最後選取同一列：

| 顯示 | 有變化的畫面數 | 有變化的行數 | 停下到載入預覽 |
| --- | --- | --- | --- |
| 一般 | 28 | 168 | 80ms |
| 電子紙 | 20 | 61 | 300ms |

另在隔離的 tmux 3.8（150 欄 client、8 個每 0.5 秒輸出一行的 session）各執行一次，計算 client
收到的輸出：停在同一列 30 秒，一般顯示重畫 20 次、55.8 KB；電子紙顯示重畫 1 次、2.7 KB。

以上是程式輸出的差異，不是面板量測。**尚未在任何實體電子紙裝置上驗證**殘影、單色可辨識性與
手把體驗；300ms 與 15 秒也是依推估選擇的數值。

---

## 命令列介面

```
Usage: tmux-qs [options] [session-name | %pane-id]

  theme apply        依 @eink-widths 套用所有 tmux clients 的終端與 tmux 樣式
  eink               管理 e-ink client 寬度與目前 client 強制標記（force/unforce/status）
  --popup[=OPTS]      在 tmux popup 內開啟（預設行為，與 fzf 語法相容）
  --no-popup          在目前終端直接開 TUI（不開 popup）
  -l, --list          列出所有作用中的 tmux sessions
  -k, --kill NAME     刪除指定的 tmux session
  --toggle            切換：優先回 previous session，否則跟隨最近活動的其他 client
  --last              不開 TUI，直接使用相同的 previous／其他 client fallback
  --back              不開 TUI，回到 visit stack 上一個 session
  --forward           不開 TUI，前進到 visit stack 下一個 session
  --eink              建立／連線目前 session 的 -eink grouped session（不決定主題）
  --server=NAME       指定 tmux server（等同 tmux -L）
  --socket=PATH       指定 tmux socket（等同 tmux -S）
  --all-servers       掃描所有正在執行的 tmux server，合併顯示 sessions
                      （每個 session 前面會加上 "[server] " 前綴）
  -v, --version       印版本後離開
  --vim               啟用 vim 子模式（預設關閉）
  -h, --help          印說明後離開
```

`tmux-qs %2789` 會直接切換到 pane `%2789` 所在的 session 和 window，並聚焦該 pane。
從 tmux 外執行時則直接 attach 到該目標。Pane ID 只在所選的 tmux server 內有效，
可透過 `--server` 或 `--socket` 指定 server。
在 Sessions、All、Panes、Waiting 或 window 清單，也可將 `%2789` 貼到輸入框後按 Enter 直接跳轉。

無參數且在 tmux 外啟動時，程式會直接 attach 到最近活動的 tmux client 所使用的
session；沒有 attached client 時才使用 `last-session` 記錄中仍存在的 session。
已結束的 session（包含關閉最後一個 window）不會自動重建，會回到 picker。
要強制使用 inline picker，可傳入 `--no-popup`。

### Popup 語法

像 `fzf --popup` 一樣：在 tmux 內執行時，程式會自動把自己包進
`tmux display-popup`，預設位置 `top,70%`。OPTS 語法與 fzf 完全相同：

```
--popup=[center|top|bottom|left|right][,SIZE[%]][,SIZE[%]][,border-native]
--no-popup    # 直接在目前終端執行，不開 popup
```

- 一個 SIZE：top/bottom 為高度，left/right 為寬度，center 為兩者
- 兩個 SIZE：固定為「寬,高」
- `border-native`：保留 tmux 原生邊框（`-B` 在 tmux 中代表「無邊框」，不可用來開啟邊框）
- 預設 `top,70%`

Popup 的輸入框固定在最上方，與 `--no-popup` 保持一致；篩選結果改變時
不會造成輸入框或清單垂直位移。

Popup 內執行 OSC 52 寫剪貼簿時，tmux 必須有 `set-clipboard on`，否則 escape
sequence 會被 tmux 攔截而送不到外層 terminal。

### 實驗性 Floating Pane 後端（tmux 3.7+）

在 tmux 3.7+ 環境中，可透過設定檔啟用實驗性的 floating pane 後端：

```toml
[ui]
backend = "floating" # popup | floating (預設 popup)
floating_modal = true # 可選，預設 false；需支援 new-pane -O (tmux 3.8+)
```

限制與注意事項：
- **Modal opt-in**：`floating_modal = true` 會阻擋背景 pane 操作，zoom 下仍可見；取消時由 tmux 恢復原 pane 焦點；選取 pane 時，等 picker 實際關閉後才套用選取，避免被原焦點覆蓋。預設為非 modal，保留既有外觀與 border 設定。
- **操作不變**：Esc 返回子視圖／離開，Space 與 Enter 維持 snippet 行為；不啟用攔截 Esc、prefix 或外部點擊關閉的旗標。滑鼠點擊、滾輪及 source tabs 維持原用途。
- **衝突**：一個 window 只能有一個 modal。其他 client 的 modal 已存在時回報錯誤；modal toggle 僅關閉目前 window 中屬於自己的 picker；非 modal toggle 保留跨 window 關閉自己 picker 的行為。關閉失敗會顯示錯誤，不再建立第二個 picker。
- **Window 範圍**：pane 屬於目前的 window，若多個 client 觀看同一 window 都可看見該 pane，但只有建立該 pane 的 client 的 toggle 操作會關閉它。
- **自動 fallback**：依目標 server 的實際旗標支援判斷；不支援 floating／所要求的 modal 時使用 popup。建立或設定失敗會清理新 pane 後 fallback；`--no-popup` 始終使用 inline。
- `--no-popup` 優先於 config backend，保證 inline 模式不受影響。

### 多 server 模式

`--all-servers` 會掃描 `/tmp/tmux-<uid>/` 下的所有 socket（同時納入 `$TMPDIR`
的對應目錄），合併所有有 session 的 server。`tmux-qs --all-servers` 內仍可以
用 `Ctrl-e`、`Ctrl-x` 等快捷鍵切換來源，但只能連回「目前已 attach 的 server」
的 session 之外的 session（會在背景暫時切換 server 完成 connect 後還原）。

預設行為：在 tmux 內執行時，會從 `$TMUX` 環境變數自動推導出對應的 server
的完整 socket path（`tmux -S <path>`），保證自訂 `-S` socket、popup 與外層都對話
到同一個 server。

### 守門檢查

- 偵測到目前 session 名稱為 `popup`（先前殘留的 popup session）→ 自動 `detach-client`
- Linux：偵測到目前 tmux client 已經有另一個 popup child → 自動離開；其他 client 不受影響
- 上述守門在 popup 子進程會跳過（由父進程做完，子進程只跑 UI）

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
| `modeHelp` | `?` | 可搜尋、分類的[說明頁](#說明頁)（獨立處理按鍵與滑鼠；`?` 或 `Esc` 恢復原畫面） |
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

## 完整按鍵一覽

### 移動 / 輸入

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

### 連線 / 編輯 session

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

### 多重選取

| 按鍵 | 功能 |
|------|------|
| `Space` | 開啟選定 pane 的 snippet picker；多選標記不再有預設按鍵 |
| `Ctrl-d` | 批次砍掉所有標記的 sessions（同樣需雙按確認） |
| `S`（vim normal） | 把輸入框文字批次送進所有標記的 sessions |
| `u`（vim normal） | 清除所有標記 |
| `dd`（vim normal） | vim 版的「砍掉選中 session」 |

### 切換資料來源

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

#### Sessions 與 All 的關係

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

### 過濾 / 模式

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

### 說明頁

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

說明頁、來源分頁、狀態列與刪除確認提示都顯示 [`[keybindings]`](#keybindings) 生效後的按鍵。
某個動作唯一的按鍵被其他動作占用時，說明頁顯示 `(no key)`，其他提示則省略該按鍵。

### 滑鼠

TUI 啟動時即自動開啟 `tea.WithMouseAllMotion()`，以便在沒有按鍵時也能收到游標移動。

- **左鍵點選**：直接點某個 row 跳 cursor；再點一次已選取的 row 等同 `Enter`（連線／開啟／執行），只靠滑鼠或手把右搖桿也能完成操作。Snippet、分支、tag 等選單以及 Cleanup／Loop Sessions 仍只選取，不會因點擊而送出
- **游標停留提示**：游標移到可點選的目標（row、source tab、`[Read-only]`／`[Actions]`、snippet 分類與 Target、Actions 選單項目與確認按鈕、說明頁分類）時，該目標加上底線，按下前就知道會點到什麼。停留不會移動 cursor 或執行任何動作；電子紙顯示下關閉
- **滾輪上 / 下**：cursor 上 / 下捲一列；寬畫面下游標停在右側預覽欄時，改為捲動預覽（每格 3 行），不移動 cursor
- **source tabs 左鍵點選**：切換 `Sessions`、`All ^a`、`Waiting ^w`、`Panes ^e`、`Config ^g`、`Files ^f`、`Commands ^o`；tab 仍保留鍵盤快捷鍵提示（重新綁定後顯示第一個生效的按鍵），窄畫面會完整換行而非裁掉後段 tab；窄畫面省略各 tab 的 `[ ]`，只保留在目前的 tab 上，不靠顏色也能辨識
- 寬畫面右側的預覽欄沒有清單列，點選預覽欄不會移動 cursor
- 中鍵不處理（terminal 普遍把中鍵當 paste，避免衝突）

---

## 連線行為（Enter / Alt-l / Alt-Enter / Alt-v）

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

### 唯讀查看 session

選取執行中的 session 後，按 `Alt-l`，或用滑鼠／手把左鍵點選清單上方的
`Read-only`。選到 window 或 pane 時，會顯示所屬 session 目前的畫面。
唯讀 client 會阻擋輸入送進 pane。原本工作區和其他 client 仍可正常輸入。
有一般 client 連線時，tmux 會排除唯讀 client 的尺寸。
唯讀 client 是唯一連線時，tmux 仍可能調整視窗尺寸。

在 tmux 內，按 `Esc`（手把 B）關閉唯讀畫面並回到原工作區。
在 tmux 外可用 `tmux-qs --no-popup` 開啟清單。看完後用 tmux 的 detach 快捷鍵離開
（預設 `Ctrl-b`，再按 `d`）。

### `Alt-v`（AI agent 啟動）

1. 列出已安裝在系統上的所有 `commands` 設定（透過 `lookPath` 偵測）
2. 選定後：
   - 計算目標目錄（先看 config session 對應路徑，再看路徑，否則從 session path）
   - 若無對應 session → 建立新 session 並把 `agentCmd` 送進去
   - 若已有 → 開新 window（命名為 agent 名）並送 `agentCmd`
3. 切到該 session

若選取的是 Git 專案，Agent 清單另有「`(new worktree from HEAD)`」選項。
選擇後會在 repo 的同層建立獨立 worktree 與 `qs/…` branch，再於該目錄
建立新 tmux session 啟動 Agent；原工作目錄中未提交的修改不會複製到新 worktree。

### 排程腳本（Layout Script）

在選定目錄的根目錄若有名稱符合 `layout.script_names`（預設 `.tmux-qs.sh`、
`.tmux.sh`）的檔案：

- 若檔案有執行權限 → 直接 `./<script>`
- 否則用 `bash <script>`

可用 `[layout] enable_scripts = false` 關閉此行為。Template 與 layout script
互斥：若找到 layout script，就不會套用 template；否則會套用第一個 `detect_files`
全部命中的 template。

---

## 等待中的 Agent 偵測

TUI 開啟期間，背景會以 `poll_interval`（預設 5 秒）對所有 tmux pane 做一次掃
描，偵測「agent 正在等待使用者回應」的 session / pane，並在對應 entry 右側
inline 顯示提示：

`Ctrl-w` 或滑鼠點選 Waiting tab 會列出每個待處理 pane。每列依序顯示狀態、等待
時間、session、Agent、window/pane，以及需要回答的內容摘要（從畫面擷取；沒有時
顯示 Agent 事件提供的任務或最後回覆）。寬度小於 80 欄時，游標列下方會另外顯示
目標 pane 與摘要。
標題列持續顯示監控範圍，例如 `Pinned 2/7 workspaces · 3 agent(s)`：已監控數量、
workspace 總數（不含 E-ink 配對 session）與範圍內的 Agent pane 數；
`pinned_only = false` 時顯示 `All`。清單空白時會說明原因：

| 顯示 | 意義 |
|------|------|
| `Agent detection is not enabled` | `commands` 與 `idle_shells` 沒有任何可用名稱（例如 `commands = [""]`；空陣列會採用預設值） |
| `No pinned workspaces to monitor` | `pinned_only` 啟用，但沒有任何釘選 |
| `No running workspace is pinned` | 有釘選，但都不是執行中的 workspace |
| `Scanning workspaces for agents…` | 第一次掃描尚未完成 |
| `Cannot read tmux panes; retrying` | 讀取失敗，附錯誤訊息並持續重試 |
| `No agents waiting` | 已完成掃描，監控範圍內確實沒有等待中的 Agent |

`Enter` 會連到該列的確切 pane；`Ctrl-s` 或 `Space` 對該 pane 開 snippets。
snippet 清單中的「Mark agent reviewed」可清除這次待處理提示；pane 有新輸出
或 Agent 再次回報事件後，才會重新評估狀態。
「Snooze agent 10m」會暫緩這個 pane 的提示十分鐘。
這兩個動作也可從 Waiting 的 `[Actions]` 選單直接執行，不必開啟 snippet 清單。
背景更新會保留目前選取的 pane。
方向鍵、滑鼠左鍵與滾輪仍使用原有操作方式。狀態排序以需要批准／回答優先，
其次是回合完成／錯誤，再來是疑似停滯與安靜；同狀態依等待時間排序。
all-servers 模式下，每列在狀態之前保留 `[server]` 前綴。

```
>  work            3m   ⚠ ⏳ waiting  · claude[prompt] ×2 · opencode[stuck]
   blog            1d   ⚠ ⏳ waiting  · claude[idle]
   scratch               · claude
   notes
```

每個 process 後面用 `[signal]` 標示觸發原因。session 旁邊的 `3m` / `1d` 是
上次活動的時間（從 `tmux session_activity` 取得，沒有的話 fallback
`session_created`）。

tmux 3.8 提供原生輸出狀態時，watcher 優先使用 `pane_last_output_time`
計算安靜時間，以 `pane_output_generation` 判斷是否需要重新擷取畫面。
舊版、未曾輸出或格式值無效時，對應判斷會退回既有 TTY mtime 方法。
快取同時比對 server／pane 身分、process、尺寸、alternate screen 與 history
狀態；擷取失敗會在下次重試。預覽也會在輸出或畫面狀態改變時更新，
而不因等待時間增加就重複載入。安靜與疑似停滯仍不代表任務完成。

Agent 事件在支援 generation 的 server 上會保存當時的輸出 generation；
使用者的 reviewed／snooze 狀態在任何新輸出後失效；Agent hook 的完成／批准狀態則保留兩秒內對話框與輸入框重繪的容忍，之後的輸出才使其失效。
舊事件與舊版 tmux 保留原有時間容差。這些資料只擴充 pane event option，
既有跨 process waiting cache 格式與手把／鍵盤操作不變。

### 偵測訊號

所有訊號都只對 `commands ∪ idle_shells` 中的 foreground command 觸發。回報的
`signal` 為以下其一：

| signal | 意義 |
|--------|------|
| `dead` | 前景 process 已結束（`pane_dead=1` 且結束時間在最近 2 分鐘內） |
| `prompt` | capture buffer（取最後 5 行）命中 agent prompt regex（`continue?` / `[Y/n]` / `human:` 等） |
| `stuck` | buffer 跨兩個 tick 完全一樣 **且** 輸出安靜超過 30 秒（疑似停滯，不代表完成） |
| `idle` | 原生輸出時間或 tty mtime 超過 `idle_threshold`（預設 30 秒）未更新 |

清單把 `prompt` 進一步顯示為 `approval needed` 或 `answer needed`，
`stuck` 顯示為 `possibly stalled`，`idle` 顯示為 `quiet`；若畫面仍停在 Codex／
Claude Code 的批准選單，這兩者改顯示為 `approval needed`。這些是從終端
畫面推測的狀態；`quiet` 不表示任務完成。若有下方的 Agent 事件，清單會
優先顯示 Agent 回報的狀態；pane 之後有新輸出時，事件狀態會失效。

### Codex / Claude 事件與對話恢復

可選擇把 CLI 事件送進 `tmux-qs`。它把狀態、對話 ID、任務描述與最後回覆
存為來源 pane 的 tmux option；關閉 popup 不會清掉這些資料。事件顯示在 Waiting
清單與該 pane 的預覽中。整合需要在 tmux pane 內啟動 Agent，使 hook 繼承
`TMUX_PANE`。

在使用者層級的 `~/.codex/config.toml` 加入（Codex 的 `notify` 目前回報回合完成）：

```toml
notify = ["tmux-qs", "agent-event", "codex"]
```

在 Claude Code 的使用者層級 `~/.claude/settings.json` 的 `hooks` 物件中加入：

```json
{
  "hooks": {
    "PermissionRequest": [{"hooks": [{"type": "command", "command": "tmux-qs agent-event claude"}]}],
    "Stop": [{"hooks": [{"type": "command", "command": "tmux-qs agent-event claude"}]}]
  }
}
```

若已有 hooks，請合併上述兩個事件。Codex 會把 JSON 當作命令參數傳入；
Claude Code 會從 stdin 傳入。`tmux-qs agent-event` 只接收已知事件，
並限制輸入大小。來源 pane 回到 shell 後，snippet 清單會提供
「Resume this ... conversation」；同一目錄也可選「Resume latest ...」。
前者使用記錄的對話 ID，後者由 Agent CLI 選擇該目錄最近的對話。
工作區的人工任務說明可用 `Ctrl-l` 編輯 session 筆記，並在預覽中查看。
`Recent:` prompt 與 snippet 使用頻率依目標目錄與前景程式（含 shell 與 Agent）隔離；在另一個專案或不同程式開啟 snippet 清單時，不會顯示先前目標的 prompt。

### 詳情面板（`Ctrl-Space`）

把 cursor 移到某個 waiting row，按 `Ctrl-Space` 展開 per-pane 詳情（窄
terminal 顯示在 row 下方，寬 terminal 顯示在右側預覽）：

```
> work · claude ×2                  ⚠ waiting   3m
    └ claude @ @1.0 · prompt · 3m
    └ claude @ @1.1 · stuck · 5m
```

顯示每個 waiting pane 的 window / pane index、觸發訊號、tty 多久沒動。

### 通知（waiting 狀態變化時）

通知以 **pane 與狀態**為單位，有兩個來源：

- **Agent hook**（`tmux-qs agent-event`）：Codex／Claude 回報事件時立即通知，
  popup 關著也會送出。預設每個 attached client 會在 tmux 狀態列看到訊息並收到終端
  bell；啟用 `desktop` 管道時另外嘗試 `notify-send`（Linux/Wayland）或
  `osascript`（macOS）桌面通知。
  你正在看的 pane（attached session 目前 window 的 active pane）不會通知；
  `waiting.pinned_only` 啟用時，未 pin 的 session 也不會通知。
- **picker 開啟期間**：某個 pane 新進入 waiting，或狀態變得更緊急（例如從
  `quiet` 變成 `approval needed`）時，預設送出終端 bell（可另外啟用 OSC 與桌面通知）。同一個
  session 的第二個 pane 開始等待也會通知。你正在看的 pane 同樣不通知。

通知管道由 `[waiting] notify` 決定，預設只用 `bell` 與 `status`，一次事件不會
同時在終端與桌面各跳一則；需要 OSC 或桌面通知時自行加入，空清單代表關閉通知：

```toml
[waiting]
notify = ["bell", "status", "desktop"]   # 預設 ["bell", "status"]
```

| 管道 | 內容 | Agent hook | picker |
| --- | --- | --- | --- |
| `bell` | 終端 bell（`\a`） | ✓ | ✓ |
| `status` | tmux 狀態列訊息 | ✓ | |
| `osc` | 終端通知序列：OSC 9（iTerm2）、OSC 99（kitty）、OSC 777（WezTerm、Ghostty、foot）；在 tmux 內需要 `allow-passthrough` | | ✓ |
| `desktop` | `notify-send`／`osascript` 桌面通知 | ✓ | ✓ |

通知內容會標示 session、Agent 與狀態，例如
`tmux-qs: work · claude approval needed`，並附上 Agent 的提問或最後回覆。

兩個來源共用 `~/.cache/tmux-qs/notified.json` 去重，同一個 pane 不會被重複通知：

| 狀態 | 同一 pane 的靜默時間 |
| --- | --- |
| `approval needed`、`error`、`exited` | 30 秒（只合併同一個請求的重複回報） |
| 其他（`turn complete`、`answer needed`、`quiet`…） | 2 分鐘（避免 pane 反覆進出 waiting 時連續響鈴） |

兩組分開計時，所以狀態升級或批准後的回合完成仍會通知。

picker 剛開啟時的第一個 tick 只建立比較基準、不會通知：開啟前就已在等待的
pane 已顯示在清單上，不算「新進入」。若 5 秒內重新開啟 picker，則沿用上次
的快取作為基準。

> 預設 `idle_shells = []`，所以 `nu` / `bash` / `nvim` 等常見 shell **不會**被
> 自動偵測——避免「正在跑 build 的 shell 誤報」。若想讓閒置的 shell 也被通知，
> 在 config 加入它們即可。

### 規則細節

- 同一個 session / path 內的同名 process 會去重，後面補 `×N`
- 字串超出該行剩餘寬度會被截斷，後面以 `+N` 或 `…` 表示還有更多
- 自己的 popup pane 不會被算進去（第一次 watcher tick 之後自動排除）
- `capture-pane` 只對 foreground command 在 `commands ∪ idle_shells` 內的
  pane 執行——其他 pane 的 buffer 不會被任何訊號用到，跳過可大幅減少每個
  tick 的 fork 數
- 偵測只在你打開 TUI 期間運作；關掉 TUI 偵測也跟著停
- 跨 process 的 waiting 結果有 5 秒 cache：快速關閉再打開 popup 時，
  會先讀 `~/.cache/tmux-qs/waiting.json`，避免等待 watcher 第一次 tick

### 失敗重試（Exponential Backoff）

當 `collectPanes` 失敗（NFS 停滯、tmux 卡住…）時，下一次 tick 會以指數退避
延長間隔，cap 為 60 秒，避免打爆 CPU 與 log。

---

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
  [電子紙顯示](#電子紙顯示)改用 `[OK]`、`[!]`、`[ERROR]`。
- **工作區清單**會在名稱旁顯示 Git 分支，即使沒有搜尋也看得到。分支後的 `*` 代表有未提交的變更。
  名稱或分支過長時以 `…` 截斷，等待狀態與時間固定在右緣。
- **路徑提示**只在不同路徑的資料夾同名，且 session 名稱與資料夾名稱不同時顯示。
  例如 `foo` 使用 `~/work/foo`、`demo` 使用 `~/personal/foo`，只有 `demo` 會標示 `personal/foo`。
  多個 session 共用同一路徑不會觸發提示。可在 `[naming]` 設定 `show_path_when_duplicate = false` 關閉。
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

---

## Panes 視圖（`Ctrl-e`／`Ctrl-t`）

跨所有執行中的 session 列出所有 pane（原本分開的 `Tmux` 與 `Panes` 兩個視圖已合併；
`tmux` 與 `panes` 兩個 keymap action 都開啟此視圖），每行格式：

```
session:window.pane [cmd] 「title」
```

目錄的顯示規則與 Sessions 清單相同：pane 的工作目錄不放在列文字裡，只有清單中不同路徑的
資料夾同名、且 session 名稱與資料夾名稱不同時，才在該列標示 `上層/資料夾`（例如 `personal/foo`）；
`show_path_when_duplicate = false` 會關閉這個標示。完整路徑顯示在寬畫面右側的 `Path:`。

並在內部以 tab 分隔攜帶 session name 與 paneID，Enter 後會直接 `select-pane`
跳到該 pane。

## SSH 主機視圖（`Ctrl-h`）

解析 `~/.ssh/config` 的 `Host` 條目，**過濾掉含 `*` 或 `?` 的 pattern**（避免
誤列出動態 host），並去重。每行以 `ssh <host>` 形式顯示，Enter 後會建立新
session 並以 `ssh <host>` 為啟動命令。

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

## 多重 Server 模式（`--all-servers`）

掃描 `/tmp/tmux-<uid>/` 與 `$TMPDIR/tmux-<uid>/` 兩個目錄中的 Unix socket，
以完整 socket path 執行 `tmux -S <path> list-sessions`。成功的 server 會合併顯示，
每個 session 前面加上可辨識的 `[server-name] ` 前綴；不同目錄但同名的 socket
也會維持不同 endpoint。

選定後會使用該 session 所屬的完整 `-S` socket 完成操作。除了 `connect`，snippet、
送出輸入文字、Agent、template、e-ink、rename、kill 與 undo 也都會固定送往原本選取的
server，不會誤送到目前所在的 server。popup 子程序也會保留 `--all-servers` 模式。

---

## 設定檔（Configuration）

### 搜尋順序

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

### 分檔管理 snippets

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

### 範例檔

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

### `commands` 與 `idle_shells` 差異

- `commands`：foreground command 命中任一即視為 AI agent
- `idle_shells`：foreground command 命中任一即視為「閒置的互動式 shell /
  REPL」

兩個列表的 command 都會觸發偵測；`isAllowed` 過濾會擋掉所有不在這兩個列表
內的 cmd。

> 預設 `idle_shells = []` 設計的用意是：避免「正在跑 long-running build 的
> shell 被誤判為 waiting」。把常見的互動式 shell / REPL（如 `nu` / `bash`
> / `nvim`）顯式加入 `idle_shells` 才會被偵測。

### `prompt_regex`

`regexp.MatchString` 對 pane 的 capture buffer 測試；壞 regex 會被略過並
印出警告。**只放結構性 prompt 訊號**，不放 process 名稱。

### `[resurrect]`

控制 Command Palette 的 Resurrect 存 / 還原：

- `restore_programs`：還原時允許重新啟動的前景程式白名單。不在名單內的
  pane 只會還原成空 shell——避免還原時誤跑當初剛好在跑的任意（可能危險的）
  指令。預設含常見編輯器 / 監看工具（`nvim`、`vim`、`htop`、`lazygit`、`ssh`…）
- `auto_save_interval`：設成非零的 Go duration（如 `"15m"`）後，TUI 開著時
  會以該間隔靜默存檔。留空（預設）為關閉

### `[keybindings]`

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

### `[waiting] float_to_top`

設為 `true` 時，目前「有等待中 agent」的 session 會在預設 / 全部列表中自動
排到釘選項目下方。無搜尋時目前工作區仍排最後。預設 `true`。

### 設定檔解析失敗

會印出警告並沿用預設值。範例檔只會在「完全找不到任何設定檔」時寫入，後續
的修改不會被覆蓋。

---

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
| `ui.go` | Bubble Tea model、Update、訊息處理、列表 / 預覽 / 輸入框狀態 |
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
