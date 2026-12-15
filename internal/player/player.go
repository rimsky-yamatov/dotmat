// Package player serves a ROM to a WebAssembly emulator in the browser.
package player

import (
	"embed"
	"mime"
	"net/http"
)

//go:embed index.html binjgb.js binjgb.wasm
var files embed.FS

// Handler serves the player page and the ROM as /game.gb.
func Handler(rom []byte) http.Handler {
	_ = mime.AddExtensionType(".wasm", "application/wasm")
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.FS(files)))
	mux.HandleFunc("/game.gb", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(rom)
	})
	return mux
}
