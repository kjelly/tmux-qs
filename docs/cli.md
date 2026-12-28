# 命令列介面

```
Usage: tmux-qs [options] [session-name | %pane-id]

  theme apply        依 @eink-widths 套用所有 tmux clients 的終端與 tmux 樣式
  eink               管理 e-ink client 寬度與目前 client 強制標記（force/unforce/status）
  --popup[=OPTS]      在 tmux popup 內開啟（預設行為，與 fzf 語法相容）
  --no-popup          在目前終端直接開 TUI（不開 popup）
  -l, --list          列出所有作用中的 tmux sessions
  -k, --kill NAME     刪除指定的 tmux session
  --toggle            切換：優先回 previous session，否則跟隨最近活動的其他 client
  --last              在 tmux 內切換到上一個或其他 client 的工作區，無可用目標時開啟 picker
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

## Popup 語法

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

## 實驗性 Floating Pane 後端（tmux 3.7+）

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

## 多 server 模式

`--all-servers` 會掃描 `/tmp/tmux-<uid>/` 下的所有 socket（同時納入 `$TMPDIR`
的對應目錄），合併所有有 session 的 server。`tmux-qs --all-servers` 內仍可以
用 `Ctrl-e`、`Ctrl-x` 等快捷鍵切換來源，但只能連回「目前已 attach 的 server」
的 session 之外的 session（會在背景暫時切換 server 完成 connect 後還原）。

預設行為：在 tmux 內執行時，會從 `$TMUX` 環境變數自動推導出對應的 server
的完整 socket path（`tmux -S <path>`），保證自訂 `-S` socket、popup 與外層都對話
到同一個 server。

## 守門檢查

- 偵測到目前 session 名稱為 `popup`（先前殘留的 popup session）→ 自動 `detach-client`
- Linux：偵測到目前 tmux client 已經有另一個 popup child → 自動離開；其他 client 不受影響
- 上述守門在 popup 子進程會跳過（由父進程做完，子進程只跑 UI）
