package weboptions

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const Usage = `Usage: deepzora web [--port PORT] [--no-open] [--dir PATH] [--ui-dir PATH]

Start the local Web workspace using the desktop UI and real Go backend.
  --port PORT    Listen on 127.0.0.1:PORT (default 0: choose a free port)
  --no-open      Print the access URL without opening a browser
  --dir PATH     Initial project directory (default: current directory)
  --ui-dir PATH  Serve a prebuilt Web UI directory instead of the embedded UI
Stop with Ctrl-C. Closing the browser does not stop running tasks.
`

type Options struct {
	Port   int
	NoOpen bool
	Dir    string
	UIDir  string
	Help   bool
}

func ParseOptions(args []string) (Options, error) {
	var o Options
	fs := flag.NewFlagSet("web", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.IntVar(&o.Port, "port", 0, "loopback port")
	fs.BoolVar(&o.NoOpen, "no-open", false, "do not open browser")
	fs.StringVar(&o.Dir, "dir", ".", "initial project directory")
	fs.StringVar(&o.UIDir, "ui-dir", "", "prebuilt Web UI directory")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			o.Help = true
			return o, nil
		}
		return o, err
	}
	if fs.NArg() != 0 {
		return o, errors.New("unexpected positional arguments; use --dir PATH")
	}
	if o.Port < 0 || o.Port > 65535 {
		return o, errors.New("port must be between 0 and 65535")
	}
	dir, err := absoluteDirectory(o.Dir)
	if err != nil {
		return o, err
	}
	o.Dir = dir
	if o.UIDir != "" {
		uiDir, err := absoluteDirectory(o.UIDir)
		if err != nil {
			return o, err
		}
		o.UIDir = uiDir
	}
	return o, nil
}

func absoluteDirectory(path string) (string, error) {
	dir, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(dir)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("not a directory: %s", dir)
	}
	return dir, nil
}
