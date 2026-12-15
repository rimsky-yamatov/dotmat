# Dotmat

Game Boy 用の小さなプログラミング言語です。コンパイラ(Go製)が `.gb` を直接出力します。

## 使い方

```sh
go install github.com/rimsky-yamatov/dotmat/cmd/dotmat@latest
dotmat new mygame && cd mygame
dotmat run      # ブラウザで実行 (http://localhost:8080)
dotmat build    # build/mygame.gb
dotmat check    # 型チェックのみ
```

`dotmat init` は今のフォルダに雛形を作ります(既存ファイルは上書きしません)。
単体ファイルは `dotmat build examples/ball.dmt` のように指定します。

## 言語 (v0.1)

- 型: `u8` `u16` `bool`、固定長配列 `[5]u8`
- 宣言: `const` `var` `tile` `fn`
- 文: `if` / `else` `while` `loop` `break` `continue` `return`
- `u8` → `u16` は自動変換、`u16` → `u8` は `u8(x)` が必要
- ローカル変数も静的確保。再帰はコンパイルエラー
- 配列の実行時範囲チェックはありません。0除算の商は 65535 です

| 組み込み | 内容 |
|---|---|
| `lcd_on()` `lcd_off()` | 画面の表示・停止 |
| `wait_vblank()` | VBlankを待ち、スプライトとボタンを更新 |
| `load_tile(n, name)` | タイルをVRAMの n 番へ |
| `set_bg(x, y, n)` | 背景にタイルを置く |
| `sprite(i, x, y, n)` | スプライト i (0-39) を画面座標に置く |
| `pad.a` `pad.b` `pad.up` … | ボタン状態 |
| `peek(addr)` `poke(addr, v)` | メモリ直接アクセス |

背景とスプライトはタイルを共有します。タイル0は空白にしておくのがおすすめです。

## 未対応

`i8`、構造体、`asm { }`、音、MBC(32KiBを超えるROM)。

## ライセンス表記

`dotmat run` は [binjgb](https://github.com/binji/binjgb) (MIT, `internal/player/LICENSE.binjgb`) を同梱しています。
