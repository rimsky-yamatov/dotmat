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
単体ファイルは `dotmat build path/to/file.dmt` のように指定します。

## Examples

それぞれ `dotmat new` の構成のプロジェクトです。`cd examples/ball && dotmat run` で実行します。

| 名前 | 内容 |
|---|---|
| `ball` | 十字キーで移動 |
| `checker` | 市松模様とAボタン |
| `bounce` | 跳ねるボール |
| `piano` | 音 |
| `banks` | ROMバンク |
| `map` | ROM内のマップ |
| `save` | セーブ |
| `tetris` | テトリス (Startで開始、左右で移動、Aで回転、下で高速落下) |

## 言語 (v0.1)

- 型: `u8` `i8` `u16` `bool`、構造体、固定長配列 `[5]u8`
- 宣言: `const` `var` `tile` `struct` `fn` `bank N fn`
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

## i8

符号付き8bitです。`u8`/`u16` とは混ぜられないので `i8(x)` などで変換します。`/` は0方向に丸め、`>>` は算術シフトです。

## 構造体

```
struct Ball { x: u8, y: u8, dx: i8 }
var balls: [4]Ball
// balls[i].x += 1
```

構造体は入れ子にできます(内側は先に宣言)。`a = b` の丸ごと代入と、引数の値渡しができます。戻り値にもできます。基本型の配列フィールド(`items: [4]u8`)も使えます。

## インラインアセンブリ

```
asm { "ld a, 5" "ld (score), a" }
```

1文字列に1命令です。変数名と定数名が使えます。`name:` でラベルを定義し、`jr` / `jp`(条件 `nz` `z` `nc` `c` も可)で同じ `asm` ブロック内へ飛べます。`call` はローカルラベルか引数なしの関数、`ret`(条件付きも可)は直前の `call` か関数から戻ります。レジスタは自由に使えますが、`push`/`pop` は対にしてください。

## 音

`tone(NOTE_C4)` … `tone(NOTE_C5)`、`noise()`、`sound_off()`。

## 32KiBを超えるROM (MBC5)

`bank 1 fn name() { ... }` で関数をバンク1〜255に置けます。どこからでも普通に呼べます。
`main`、タイル、ランタイムはバンク0(約16KiB)に置かれます。`bank 2 tile name { ... }` でタイルもバンクに置けます。

## 定数データとセーブ

```
var a: [3]u8 = [1, 2, 3]          // RAMの配列を初期化
data table = [1, 2, 3]            // ROMの読み取り専用テーブル
bank 2 data big: u16 = [1000]     // バンクにも置ける
load_map(room)                    // 360個 (20x18) のu8データを背景へ
save_write(offset, value)         // セーブRAM 8KiB
save_read(offset)
```

初回起動時のセーブRAMの中身は不定なので、目印の値を書いて確認してください。

## ライセンス表記

`dotmat run` は [binjgb](https://github.com/binji/binjgb) (MIT, `internal/player/LICENSE.binjgb`) を同梱しています。
