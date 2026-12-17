package cli

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestCLIHelpVersionAndUnknownExitCodes(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := Run([]string{"--help"}, strings.NewReader(""), &out, &errOut); code != 0 || !strings.Contains(out.String(), "agent-rewind") {
		t.Fatalf("help code=%d stdout=%q stderr=%q", code, out.String(), errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if code := Run([]string{"--version"}, strings.NewReader(""), &out, &errOut); code != 0 || !strings.Contains(out.String(), "agent-rewind") {
		t.Fatalf("version code=%d stdout=%q stderr=%q", code, out.String(), errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if code := Run([]string{"unknown-command"}, strings.NewReader(""), &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "unknown command") {
		t.Fatalf("unknown command code=%d stderr=%q", code, errOut.String())
	}
}

func TestDocumentedFlagParsing(t *testing.T) {
	f := parseFlags([]string{
		"--interval", "250ms", "--name", "named run", "--from", "r1s1",
		"--out", "bundle.tar.gz", "--exclude", "*.local", "--exclude=secret.txt",
		"--yes", "--dry-run", "--step-only", "--no-log", "--redact-command", "--redact-name",
		"--", "agent", "argument with spaces",
	})
	if f.interval != 250*time.Millisecond || f.name != "named run" || f.from != "r1s1" || f.out != "bundle.tar.gz" {
		t.Fatalf("parsed scalar flags incorrectly: %+v", f)
	}
	if !f.yes || !f.dryRun || !f.stepOnly || !f.noLog || !f.redactCommand || !f.redactName {
		t.Fatalf("parsed boolean flags incorrectly: %+v", f)
	}
	if len(f.exclude) != 2 || f.exclude[0] != "*.local" || f.exclude[1] != "secret.txt" {
		t.Fatalf("parsed repeated exclude flags incorrectly: %#v", f.exclude)
	}
	if len(f.afterDD) != 2 || f.afterDD[0] != "agent" || f.afterDD[1] != "argument with spaces" {
		t.Fatalf("arguments after -- changed: %#v", f.afterDD)
	}
}

func TestBareReferenceFlags(t *testing.T) {
	ref, yes, dryRun, ok := parseBareRef("r2s3", []string{"--yes", "--dry-run"})
	if !ok || ref != "r2s3" || !yes || !dryRun {
		t.Fatalf("parseBareRef returned (%q, %v, %v, %v)", ref, yes, dryRun, ok)
	}
	if _, _, _, ok := parseBareRef("timeline", nil); ok {
		t.Fatal("command name must not be parsed as a step reference")
	}
}
