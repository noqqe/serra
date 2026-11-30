package serra

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// Status lines for the CLI. Each one is a single line with a colored marker
// in front instead of a log level:
//
//	✓ Added 2× Lightning Bolt (common, 0.25$) · now 3 in collection
//	› Downloading bulk data file...
//	! You did not configure SERRA_CURRENCY, assuming USD
//	✗ Cannot remove Lightning Bolt (common, 0.25$) · not in collection
//
// Success and progress go to stdout, warnings and errors to stderr so they
// stay visible when the regular output is piped somewhere.

func printLine(w io.Writer, marker, format string, a ...any) {
	msg := strings.TrimRight(fmt.Sprintf(format, a...), "\n")
	fmt.Fprintf(w, "%s %s\n", marker, msg)
}

// printSuccess reports something that was done.
func printSuccess(format string, a ...any) {
	printLine(os.Stdout, Green("✓"), format, a...)
}

// printInfo reports progress of a longer running command.
func printInfo(format string, a ...any) {
	printLine(os.Stdout, Purple("›"), format, a...)
}

// printWarn reports something odd that did not stop the command.
func printWarn(format string, a ...any) {
	printLine(os.Stderr, Yellow("!"), format, a...)
}

// printError reports something that failed.
func printError(format string, a ...any) {
	printLine(os.Stderr, Red("✗"), format, a...)
}

// exit is os.Exit, swappable so tests can observe a fatal() instead of
// the test binary exiting.
var exit = os.Exit

// fatal reports an error and exits the process.
func fatal(format string, a ...any) {
	printError(format, a...)
	exit(1)
}
