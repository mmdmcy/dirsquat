// dirsquat is a fast, lightweight disk space visualizer: a squarified treemap
// of a folder, coloured by file extension, shown in a browser tab served on
// 127.0.0.1.
package main

import (
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"

	"github.com/mmdmcy/dirsquat/ui"
)

func main() {
	noBrowser := flag.Bool("no-browser", false, "print the address and do not open a browser")
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "Usage: dirsquat [--no-browser]\n\n"+
			"Serves the treemap on 127.0.0.1 and opens it in the default browser.\n"+
			"It ends with Quit in the page, when the page has been closed, or with Ctrl+C.\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() > 0 {
		flag.Usage()
		os.Exit(2)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintln(os.Stderr, "dirsquat:", err)
		os.Exit(1)
	}
	srv, err := ui.New(ln.Addr().(*net.TCPAddr).Port)
	if err != nil {
		fmt.Fprintln(os.Stderr, "dirsquat:", err)
		os.Exit(1)
	}
	fmt.Println("dirsquat:", srv.URL())
	if !*noBrowser {
		if err := ui.OpenBrowser(srv.URL()); err != nil {
			fmt.Fprintln(os.Stderr, "dirsquat: could not open a browser:", err, "- open the address above")
		}
	}

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	go func() { <-sig; srv.Stop() }()

	if err := srv.Run(ln); err != nil {
		fmt.Fprintln(os.Stderr, "dirsquat:", err)
		os.Exit(1)
	}
}
