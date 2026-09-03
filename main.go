// Command pgix is a read-only Postgres index advisor.
package main

import (
	"os"

	"github.com/pgix/pgix/cmd"
)

func main() {
	os.Exit(cmd.Execute())
}
