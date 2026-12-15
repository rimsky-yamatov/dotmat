package main

import (
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"runtime"

	"github.com/rimsky-yamatov/dotmat/internal/player"
)

// serve hosts the player until interrupted.
func serve(addr string, image []byte) error {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	url := "http://" + l.Addr().String()
	fmt.Println("playing at", url, "(Ctrl+C to stop)")
	openBrowser(url)
	return http.Serve(l, player.Handler(image))
}

// openBrowser is best effort; the URL is printed anyway.
func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}
