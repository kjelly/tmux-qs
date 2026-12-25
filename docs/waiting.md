# 等待中的 Agent 偵測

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

## 偵測訊號

所有訊號都只對 `commands ∪ idle_shells` 中的 foreground command 觸發。回報的
`signal` 為以下其一：

| signal | 意義 |
|--------|------|
| `dead` | 前景 process 已結束（`pane_dead=1` 且結束時間在最近 2 分鐘內） |
| `prompt` | capture buffer（取最後 5 行）命中 agent prompt regex（`continue?` / `[Y/n]` / `human:` 等） |
| `stuck` | buffer 跨兩個 tick 完全一樣 **且** 閒置超過 30 秒（疑似停滯，不代表完成） |
| `idle` | 閒置超過 `idle_threshold`（預設 30 秒） |

閒置時間取兩者中較長的一個：距離最後一次輸出的時間（原生輸出時間或 tty mtime），
以及擷取到的畫面文字維持不變的時間。Codex、agy 等 Agent 等待輸入時仍會定期重繪
相同畫面，只看輸出時間永遠不會達到門檻；畫面文字有任何變動（計時器、進度文字）
就會重新計時。各 pane 的畫面雜湊與起始時間存於
`~/.cache/tmux-qs/screen-state.json`（不含畫面內容），重新開啟 picker 時若畫面
相同就沿用先前的起始時間；畫面已改變的 pane 需在 picker 開啟期間維持不變達門檻
才會列入。

清單把 `prompt` 進一步顯示為 `approval needed` 或 `answer needed`，
`stuck` 顯示為 `possibly stalled`，`idle` 顯示為 `quiet`；若畫面仍停在 Codex／
Claude Code 的批准選單，這兩者改顯示為 `approval needed`。這些是從終端
畫面推測的狀態；`quiet` 不表示任務完成。若有下方的 Agent 事件，清單會
優先顯示 Agent 回報的狀態；pane 之後有新輸出時，事件狀態會失效。

## Codex / Claude 事件與對話恢復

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

## 詳情面板（`Ctrl-Space`）

把 cursor 移到某個 waiting row，按 `Ctrl-Space` 展開 per-pane 詳情（窄
terminal 顯示在 row 下方，寬 terminal 顯示在右側預覽）：

```
> work · claude ×2                  ⚠ waiting   3m
    └ claude @ @1.0 · prompt · 3m
    └ claude @ @1.1 · stuck · 5m
```

顯示每個 waiting pane 的 window / pane index、觸發訊號、tty 多久沒動。

## 通知（waiting 狀態變化時）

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

## 規則細節

- 同一個 session / path 內的同名 process 會去重，後面補 `×N`
- 字串超出該行剩餘寬度會被截斷，後面以 `+N` 或 `…` 表示還有更多
- 自己的 popup pane 不會被算進去（第一次 watcher tick 之後自動排除）
- `capture-pane` 只對 foreground command 在 `commands ∪ idle_shells` 內的
  pane 執行——其他 pane 的 buffer 不會被任何訊號用到，跳過可大幅減少每個
  tick 的 fork 數
- 偵測只在你打開 TUI 期間運作；關掉 TUI 偵測也跟著停
- 跨 process 的 waiting 結果有 5 秒 cache：快速關閉再打開 popup 時，
  會先讀 `~/.cache/tmux-qs/waiting.json`，避免等待 watcher 第一次 tick

## 失敗重試（Exponential Backoff）

當 `collectPanes` 失敗（NFS 停滯、tmux 卡住…）時，下一次 tick 會以指數退避
延長間隔，cap 為 60 秒，避免打爆 CPU 與 log。
