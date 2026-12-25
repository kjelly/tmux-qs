# 依 tmux client 寬度切換主題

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

## 電子紙顯示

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
