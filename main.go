package main

import (
	_ "embed"
	"fmt"
	"os"

	"github.com/yhagus/cx/internal/cli"
)

//go:embed THIRD_PARTY_LICENSE
var thirdPartyLicense string

func main() {
	args := os.Args[1:]
	var err error
	if len(args) == 1 && args[0] == "--licenses" {
		_, err = fmt.Print(thirdPartyLicense)
	} else {
		err = cli.Run(args)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "cx:", err)
		os.Exit(1)
	}
}
