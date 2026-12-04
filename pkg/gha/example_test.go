package gha_test

import "github.com/eiserv/easySFTP/v3/pkg/gha"

func Example() {
	gha.Group("Deploy")
	gha.Infof("uploading %d files", 3)
	gha.EndGroup()
	gha.Warningf("disk at 95%%\nconsider cleaning up")
	// Output:
	// ::group::Deploy
	// uploading 3 files
	// ::endgroup::
	// ::warning::disk at 95%25%0Aconsider cleaning up
}

// A value interpolated into a plain log line cannot start a workflow command
// of its own: the line break that would have put "::error::" at the start of
// a line is folded into a space.
func ExampleInfof() {
	name := "report.txt\n::error::forged"
	gha.Infof("uploaded %s", name)
	// Output:
	// uploaded report.txt ::error::forged
}
