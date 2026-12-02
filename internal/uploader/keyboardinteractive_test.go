package uploader

import (
	"context"
	"strings"
	"testing"

	"github.com/eiserv/easySFTP/v3/internal/config"
	"github.com/eiserv/easySFTP/v3/pkg/sftptest"
)

func TestKeyboardInteractivePasswordUpload(t *testing.T) {
	srv := sftptest.Start(t, sftptest.WithKeyboardInteractiveOnly())
	local := t.TempDir()
	writeTree(t, local, map[string]string{"index.html": "keyboard interactive"})

	cfg := baseConfig(srv)
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}
	stats, err := Run(context.Background(), cfg, testLogger{t})
	if err != nil {
		t.Fatalf("upload through keyboard-interactive authentication failed: %v", err)
	}
	if stats.FilesUploaded != 1 {
		t.Fatalf("uploaded files: got %d, want 1", stats.FilesUploaded)
	}
}

func TestPasswordChallengeDoesNotLeakOrReusePassword(t *testing.T) {
	challenge := passwordChallenge("correct horse battery staple")

	answers, err := challenge("server", "", []string{"Password: ", "Account: "}, []bool{false, true})
	if err != nil {
		t.Fatal(err)
	}
	if len(answers) != 2 || answers[0] != "correct horse battery staple" || answers[1] != "" {
		t.Fatalf("unexpected answers: %#v", answers)
	}

	_, err = challenge("server", "", []string{"Verification code: "}, []bool{false})
	if err == nil || !strings.Contains(err.Error(), "one password prompt only") {
		t.Fatalf("additional secret prompt error: got %v", err)
	}
}

func TestPasswordChallengeRejectsMultipleSecretQuestions(t *testing.T) {
	challenge := passwordChallenge("secret")
	_, err := challenge("server", "", []string{"Password: ", "Token: "}, []bool{false, false})
	if err == nil || !strings.Contains(err.Error(), "one password prompt only") {
		t.Fatalf("multiple secret prompt error: got %v", err)
	}
}

// A wrong password against a server that refuses keyboard-interactive before
// any prompt (Windows OpenSSH does) used to surface as x/crypto's
// "unexpected message type 51 (expected 60)", and to be retried through the
// whole reconnect budget because it did not read as an authentication
// failure. It is one, and must fail on the first attempt with that wording.
func TestRefusedKeyboardInteractiveIsAnAuthFailure(t *testing.T) {
	srv := sftptest.Start(t, sftptest.WithKeyboardInteractiveRefused())
	local := t.TempDir()
	writeTree(t, local, map[string]string{"index.html": "x"})

	cfg := baseConfig(srv)
	cfg.Password = "not the password"
	cfg.Retries = 2
	cfg.Uploads = []config.UploadPair{{Local: local, Remote: "/www"}}
	before := srv.Accepted()
	_, err := Run(context.Background(), cfg, testLogger{t})
	if err == nil {
		t.Fatal("a wrong password was accepted")
	}
	if !strings.Contains(err.Error(), "ssh: unable to authenticate as \"testuser\"") {
		t.Errorf("the error does not say authentication failed: %v", err)
	}
	if got := srv.Accepted() - before; got != 1 {
		t.Errorf("an authentication failure was retried: %d connection(s), want 1", got)
	}

	// The right password still logs in: the refusal only matters once the
	// password has already failed.
	cfg.Password = sftptest.Password
	if _, err := Run(context.Background(), cfg, testLogger{t}); err != nil {
		t.Fatalf("the right password failed: %v", err)
	}
}
