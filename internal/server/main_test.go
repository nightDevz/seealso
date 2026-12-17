package server_test

import (
	"os"
	"testing"

	"see-also/internal/gitstore"
	"see-also/internal/review"
)

// The git pre-receive hook runs the binary that serves git, which in tests
// is the test binary: it has to act as the hook when git calls it so.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == review.HookArg {
		os.Exit(review.RunHook(os.Args[2:], os.Stdin, os.Stderr))
	}
	gitstore.RemoteProtocols = "https:file" // the sync tests use a repository in a folder
	os.Exit(m.Run())
}
