//go:build !windows

package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

// signalHelperEnv makes the test binary act as a run that hangs after it was
// cancelled, see TestMain.
const signalHelperEnv = "EASYSFTP_TEST_SIGNAL_HELPER"

func TestMain(m *testing.M) {
	if os.Getenv(signalHelperEnv) == "" {
		os.Exit(m.Run())
	}
	ctx, stop := cancelOnSignal()
	defer stop()
	fmt.Println("ready")
	<-ctx.Done()
	// Report only once the cancellation has taken full effect.
	time.Sleep(200 * time.Millisecond)
	fmt.Println("cancelled")
	time.Sleep(30 * time.Second)
}

// TestSecondInterruptEndsAHungRun covers issue #390: the first signal lets the
// run clean up, a second Ctrl-C ends it, and the SIGTERM that GitHub's runner
// sends after its SIGINT does not shorten the cleanup.
func TestSecondInterruptEndsAHungRun(t *testing.T) {
	for _, first := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(first.String(), func(t *testing.T) {
			cmd := exec.Command(os.Args[0])
			cmd.Env = append(os.Environ(), signalHelperEnv+"=1")
			out, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = cmd.Process.Kill() }()
			lines := bufio.NewScanner(out)
			expect := func(want string) {
				t.Helper()
				if !lines.Scan() || lines.Text() != want {
					t.Fatalf("helper said %q, want %q", lines.Text(), want)
				}
			}
			send := func(sig syscall.Signal) {
				t.Helper()
				if err := cmd.Process.Signal(sig); err != nil {
					t.Fatal(err)
				}
			}
			done := make(chan error, 1)

			expect("ready")
			send(first)
			expect("cancelled")
			go func() { done <- cmd.Wait() }()

			send(syscall.SIGTERM)
			select {
			case err := <-done:
				t.Fatalf("SIGTERM ended the cleanup: %v", err)
			case <-time.After(300 * time.Millisecond):
			}

			send(syscall.SIGINT)
			select {
			case err := <-done:
				var exit *exec.ExitError
				if !errors.As(err, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGINT {
					t.Errorf("run ended with %v, want it ended by SIGINT", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("a second Ctrl-C was ignored")
			}
		})
	}
}
