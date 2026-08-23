// Command dxx runs Deno tools from Deno-native or source-backed module specifiers.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"

	"github.com/brandonbloom/dxx/internal/dxx"
)

func main() {
	if err := dxx.Run(context.Background(), os.Args[1:], os.Environ(), os.Stdout); err != nil {
		var exitError *exec.ExitError
		if errors.As(err, &exitError) {
			os.Exit(exitError.ExitCode())
		}
		fmt.Fprintln(os.Stderr, "dxx:", err)
		os.Exit(1)
	}
}
