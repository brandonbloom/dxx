// Command dxx runs Deno tools from Deno-native or source-backed module specifiers.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/brandonbloom/dxx/internal/dxx"
)

func main() {
	if err := dxx.Run(context.Background(), os.Args[1:], os.Environ(), os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "dxx:", err)
		os.Exit(1)
	}
}
