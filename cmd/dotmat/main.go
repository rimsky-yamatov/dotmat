// Command dotmat builds Game Boy ROMs from Dotmat source.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/rimsky-yamatov/dotmat/internal/compiler"
)

const usage = `usage:
  dotmat new <name>                 create a project in a new directory
  dotmat init                       create a project here
  dotmat check [file.dmt]           check without writing a ROM
  dotmat build [-o out.gb] [file]   write build/<name>.gb
  dotmat run [-addr host:port] [file]  play in the browser`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "dotmat:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	cmd, args := args[0], args[1:]
	flags := flag.NewFlagSet(cmd, flag.ContinueOnError)
	var out, addr *string
	switch cmd {
	case "new":
		if len(args) != 1 {
			return errors.New(usage)
		}
		return scaffold(args[0], filepath.Base(args[0]))
	case "init":
		wd, err := os.Getwd()
		if err != nil {
			return err
		}
		return scaffold(".", filepath.Base(wd))
	case "build":
		out = flags.String("o", "", "output file")
	case "run":
		addr = flags.String("addr", "localhost:8080", "listen address")
	case "check":
	default:
		return errors.New(usage)
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	name, image, err := compile(flags.Arg(0))
	if err != nil {
		return err
	}
	switch cmd {
	case "build":
		path := *out
		if path == "" {
			path = filepath.Join("build", name+".gb")
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, image, 0o644); err != nil {
			return err
		}
		fmt.Println("wrote", path)
	case "run":
		return serve(*addr, image)
	default:
		fmt.Println("ok")
	}
	return nil
}

// compile builds the given file, or the project in the current directory.
func compile(file string) (string, []byte, error) {
	var name string
	if file == "" {
		file = filepath.Join("src", "main.dmt")
		config, err := os.ReadFile("dotmat.toml")
		if err != nil {
			return "", nil, errors.New("no dotmat.toml here; pass a .dmt file")
		}
		name = projectName(string(config))
	}
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(file), ".dmt")
	}
	src, err := os.ReadFile(file)
	if err != nil {
		return "", nil, err
	}
	image, err := compiler.Compile(name, string(src))
	if err != nil {
		return "", nil, fmt.Errorf("%s: %w", file, err)
	}
	return name, image, nil
}

// projectName reads the `name = "..."` line of dotmat.toml.
func projectName(config string) string {
	for _, line := range strings.Split(config, "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok && strings.TrimSpace(key) == "name" {
			return filepath.Base(strings.Trim(strings.TrimSpace(value), `"`))
		}
	}
	return ""
}
