# tmux-qs 操作指引

這個專案同時服務「通用遊戲手把」與鍵盤使用者。修改操作流程時，必須保留兩種操作方式，不要要求使用者更換作業系統層的手把映射。

## 遊戲手把對應

手把是通用滑鼠替代品；`tmux-qs` 只接收它送出的標準鍵盤／滑鼠事件。

| 手把操作 | 送出的事件 | `tmux-qs` 中的用途 |
| --- | --- | --- |
| 左搖桿上／下 | `Up`／`Down` | 移動清單游標 |
| 左搖桿左／右 | `Left`／`Right` | 送出左右方向鍵；在目標 pane 或其他終端程式中使用 |
| 右搖桿移動 | 滑鼠游標移動 | 移動終端滑鼠游標；游標下的可點選目標加上底線（不改變選取） |
| 滑鼠左鍵 | Mouse left press | 選取清單列；再點一次已選取的列等同 A（主清單與 Actions 選單） |
| 滑鼠滾輪上／下 | Wheel up／down | 上下移動清單；游標在預覽欄上時捲動預覽 |
| X | `Backspace` | 刪除輸入框前一個字元 |
| Y | `Space` | 開啟 snippet；在 snippet 清單中送出並保持清單開啟 |
| A | `Enter` | 連線、確認或送出 snippet 並關閉清單 |
| B | `Esc` | 返回上一層或離開 TUI |
| 額外按鍵 | `Tab` | 在 session 清單與 window／pane 清單間切換；在 snippet 清單中循環切換分類 |

右搖桿與滑鼠按鍵不能被新的功能重新解讀；它們必須維持通用滑鼠操作。新增手把流程應優先使用既有的 `Space`、`Enter`、`Esc`、`Tab` 事件。

頁首的 `[Actions]` 是手把操作選取工作區的入口，也是只有快捷鍵的功能在手把上的入口（`General` 分區：Undo last kill、New session、Filter by tag／group、Cleanup、Help；清單為空時仍可開啟）。新增只有鍵盤快捷鍵的功能時，同時在 Actions 選單提供項目。操作方式：滑鼠左鍵點選開啟選單，以左搖桿上／下或滾輪移動（游標跳過無法使用的項目），A（`Enter`）執行、B（`Esc`）返回；刪除類動作在獨立分區並需確認。確認畫面（含 Commands 的 `Tmux: Kill Server (Danger)`）預設停在 `[Cancel]`，需以左搖桿上／下移到 `[Confirm]` 再按 A，或直接點選按鈕；連按 A 不會刪除任何東西。

## 鍵盤友善操作

基本流程：

- `↑`／`↓` 或 `Ctrl-n`／`Ctrl-p`：移動游標。
- `Tab`：切換 session／window／pane 視圖。
- `Enter`：連線到選取項目；在 snippet 清單中送出並關閉。
- `Esc`：逐層返回並恢復上一層的搜尋、游標與預覽位置；在最外層才離開。最外層是啟動時的清單（`Sessions`／`All` 視為同一個）；從其他 source tab 按 `Esc` 會先回到該清單，避免手把連按 B 直接關閉 picker。
- `Space`：開啟目前工作區的 snippets；在 snippet 清單中送出並保留清單。
- `Ctrl-s`：對選取的 session／pane 開啟 snippets。
- `Alt-Enter`：開啟固定目標 pane 的傳送編輯器；編輯器內 `Enter` 送出文字並按 Enter，`Alt-Enter` 只送入文字，`Esc` 取消。
- `Alt-/`／`Ctrl-/`：進入多詞搜尋編輯模式，此時 `Space` 輸入空白；其他情況下 `Space` 維持手把 Y 的 snippet 操作。
- `?`：開啟說明頁，說明頁內按 `/` 搜尋；關閉後恢復原畫面。
- `Alt-←`／`Alt-→`：在 session visit stack 中後退／前進。
- `Alt-↑`／`Alt-↓`、`PgUp`／`PgDn`：捲動預覽面板。
- 輸入框下方的 source tabs 可用滑鼠左鍵直接切換，並保留快捷鍵提示：`Sessions`、`All ^a`、`Waiting ^w`、`Panes ^e`、`Config ^g`、`Files ^f`、`Commands ^o`。

## Agent 與 snippet 操作

snippet 清單是手把操作 Agent 的主要入口：

- 清單依目標狀態（shell／執行中 Agent／等待中 Agent／等待批准）安排順序；Favorite 項目排在內建狀態動作之前，並依使用次數遞減排序，同頻率維持設定檔順序。
- 目標等待批准時，第一項是不送出任何按鍵的 `Review approval request`；`y`、`allow`、`Enter` 等高風險項目移到後段，必須明確移動游標選取才會送出。
- 從一般 session 列開啟，且目前工作區與游標選取目標不同時，清單顯示 `Target: Current · Selected` 切換列，可用滑鼠左鍵或 `Ctrl-s` 切換；從明確的 pane 列開啟則固定操作該 pane。
- `Tab`（手把額外按鍵）／`Shift-Tab`、`[`／`]` 或滑鼠左鍵切換 snippet 分類；在 snippet 清單中 `Tab` 不移動游標。
- 內建 Agent 動作包括 `Continue`、`Review changes`、`Run tests`、`Explain status`、`Inspect error`。
- 這些 prompt 會自動送出 Enter，無需螢幕鍵盤。
- 最近使用且不重複的 prompt 會顯示為 `Recent: ...`，可直接重送。
- snippet 標記 `favorite = true` 可固定到清單前段：

```toml
[[snippet]]
name = "Continue"
commands = ["claude", "codex"]
text = "continue"
submit = true
favorite = true
```

等待中的 Agent 只列在 Waiting 清單（`Ctrl-w`）；session／all 清單的列不標示等待狀態，也不因此改變排序。等待偵測仍受 `waiting.pinned_only` 設定限制；需要監控所有 session 時明確設定 `pinned_only = false`。

## 修改與驗證

- 修改操作行為時，同時更新 `help.go`、`README.md` 或 `docs/` 下對應的文件（按鍵在 `docs/keybindings.md`、設定在 `docs/configuration.md`）與相關測試。
- 測試環境使用 tmux 3.8（PATH 上的 `tmux -V` 必須是 3.8 以上）；需要真實 tmux 的測試在缺少 tmux 或版本較舊時直接失敗，CI 也從官方 release 建置 3.8。
- 工具鏈由 mise 管理：`mise.toml` 釘選 Go 與 golangci-lint 版本，先執行 `mise install`；升級 Go 時同時更新 `mise.toml` 與 `go.mod` 的 `go` 版本。
- 格式化：`rtk gofmt -w <修改的 Go 檔案>`。
- 靜態檢查：`rtk make lint`（golangci-lint v2，設定在 `.golangci.yml`；CI 會擋下未使用的程式碼與未處理的錯誤）。
- 單元測試：`rtk go test ./... -skip 'PTY|Teatest|VimNormalTabMovesCursor'`。
- 修改前後不要重設或覆蓋工作區中其他未提交變更。
